package notification

import (
	"context"
	"log"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/Activer007/SupaShare/internal/authorization"
	"github.com/Activer007/SupaShare/internal/configuration/database"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/notification/smtpmail"
)

// Worker timing and bounds.
const (
	tickInterval    = 5 * time.Second
	cleanupInterval = time.Hour
	maxSendsPerTick = 10
	stateTimeout    = 10 * time.Second
)

// Environment variables for the hourly send limits.
const (
	EnvRequestHourly  = "GOKAPI_NOTIFY_REQUEST_HOURLY"
	EnvInstanceHourly = "GOKAPI_NOTIFY_INSTANCE_HOURLY"
)

var worker struct {
	mutex       sync.Mutex
	cancel      context.CancelFunc
	done        chan struct{}
	lastCleanup int64
}

func hourlyLimit(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil || value < 1 || value > 10000 {
		return fallback
	}
	return value
}

func limits() notifystate.Limits {
	return notifystate.Limits{PerRequest: hourlyLimit(EnvRequestHourly, 10), PerInstance: hourlyLimit(EnvInstanceHourly, 100)}
}

// Start recovers interrupted deliveries and runs the notification worker.
// It must be called after the database is connected and upgraded.
func Start() {
	worker.mutex.Lock()
	defer worker.mutex.Unlock()
	if worker.cancel != nil {
		return
	}
	_, _ = currentConfig()
	ctx, cancel := context.WithCancel(context.Background())
	worker.cancel, worker.done = cancel, make(chan struct{})
	recoverCtx, recoverCancel := context.WithTimeout(ctx, stateTimeout)
	if err := database.ApplyNotificationState(recoverCtx, func(s *notifystate.State) (bool, error) {
		return notifystate.Recover(s, now(), true), nil
	}); err != nil {
		log.Print("Upload notification recovery failed; will retry on the next run")
	}
	recoverCancel()
	go run(ctx, worker.done)
}

// Stop ends the worker and waits for an in-flight delivery to finish or abort.
func Stop() {
	worker.mutex.Lock()
	cancel, done := worker.cancel, worker.done
	worker.cancel, worker.done = nil, nil
	worker.mutex.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

func run(ctx context.Context, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			safeTick(ctx)
		}
	}
}

func safeTick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Upload notification worker recovered from panic: %v", r)
		}
	}()
	Tick(ctx)
}

// eligibility checks every request referenced by pending work: it must still
// exist and its owner must still exist and be allowed to manage requests.
func eligibility(state notifystate.State) notifystate.Eligibility {
	result := notifystate.Eligibility{}
	check := func(requestID string) {
		if _, done := result[requestID]; done {
			return
		}
		result[requestID] = 0
		request, ok := database.GetFileRequest(requestID)
		if !ok {
			return
		}
		owner, ok := database.GetUser(request.UserId)
		if ok && authorization.Authorize(owner, authorization.ManageFileRequests, 0) && authorization.Authorize(owner, authorization.ReadFile, request.UserId) {
			result[requestID] = owner.Id
		}
	}
	for _, event := range state.Events {
		if event.BatchID == "" {
			check(event.RequestID)
		}
	}
	for _, batch := range state.Batches {
		if !batch.Terminal() {
			check(batch.RequestID)
		}
	}
	return result
}

func hasWork(state notifystate.State) bool {
	for _, event := range state.Events {
		if event.BatchID == "" {
			return true
		}
	}
	for _, batch := range state.Batches {
		if !batch.Terminal() {
			return true
		}
	}
	return false
}

// Tick runs one bounded worker iteration. It is exported for tests.
func Tick(ctx context.Context) {
	readCtx, cancel := context.WithTimeout(ctx, stateTimeout)
	state, err := database.ReadNotificationState(readCtx)
	cancel()
	if err != nil {
		log.Print("Upload notification state unavailable")
		return
	}
	timestamp := now()
	if timestamp-worker.lastCleanup >= int64(cleanupInterval/time.Second) {
		worker.lastCleanup = timestamp
		cleanup(ctx)
	}
	if !hasWork(state) {
		return
	}
	config, configErr := currentConfig()
	smtpReady := configErr == nil && accountsAvailable()
	eligible := eligibility(state)
	applyCtx, cancel := context.WithTimeout(ctx, stateTimeout)
	err = database.ApplyNotificationState(applyCtx, func(s *notifystate.State) (bool, error) {
		recovered := notifystate.Recover(s, timestamp, false)
		return notifystate.Seal(s, timestamp, eligible, limits(), smtpReady) || recovered, nil
	})
	cancel()
	if err != nil {
		log.Print("Upload notification batching failed")
		return
	}
	if !smtpReady {
		return
	}
	for i := 0; i < maxSendsPerTick && ctx.Err() == nil; i++ {
		if !sendNext(ctx, config) {
			return
		}
	}
}

func sendNext(ctx context.Context, config smtpmail.Config) bool {
	// The delivery eligibility is refreshed before every claim: a permission
	// revoked while a previous SMTP transaction of this tick was still running
	// must already be reflected here, so no snapshot is reused across sends.
	readCtx, cancel := context.WithTimeout(ctx, stateTimeout)
	state, err := database.ReadNotificationState(readCtx)
	cancel()
	if err != nil {
		return false
	}
	eligible := eligibility(state)
	var id string
	var batch notifystate.Batch
	var email notifystate.Email
	var showName bool
	claimCtx, cancel := context.WithTimeout(ctx, stateTimeout)
	timestamp := now()
	err = database.ApplyNotificationState(claimCtx, func(s *notifystate.State) (bool, error) {
		var changed bool
		id, batch, email, changed = notifystate.Claim(s, timestamp, eligible)
		showName = s.Settings.ShowRequestName
		return changed, nil
	})
	cancel()
	if err != nil || id == "" {
		return false
	}
	requestName := ""
	if showName {
		if request, ok := database.GetFileRequest(batch.RequestID); ok {
			requestName = request.Name
		}
	}
	sendErr := sender.Send(ctx, config, uploadMail(email.Address, email.Language, batch.FileCount, requestName))
	outcome, category := notifystate.OutcomeSent, ""
	if sendErr != nil {
		var kind smtpmail.Outcome
		kind, category = smtpmail.Classify(sendErr)
		outcome = map[smtpmail.Outcome]int{smtpmail.Temporary: notifystate.OutcomeTemporary, smtpmail.Permanent: notifystate.OutcomePermanent,
			smtpmail.Unknown: notifystate.OutcomeUnknown}[kind]
		log.Printf("Upload notification %s attempt %d failed: %s", id, batch.Attempts, category)
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stateTimeout)
	defer cancel()
	finished := now()
	err = database.ApplyNotificationState(finishCtx, func(s *notifystate.State) (bool, error) {
		notifystate.Finish(s, id, batch.Attempts, outcome, category, finished)
		notifystate.RecordDelivery(s, config.Fingerprint(), sendErr == nil, category, false, finished)
		return true, nil
	})
	if err != nil {
		log.Printf("Upload notification %s result could not be stored", id)
	}
	return true
}

func cleanup(ctx context.Context) {
	// The notification document is read before the existence snapshots. Only
	// records already present here may be removed as orphans: a subscription
	// or binding created after this read belongs to a request or user that
	// cannot be part of the stale existence snapshots either, so it is left
	// untouched for the next run.
	readCtx, cancel := context.WithTimeout(ctx, stateTimeout)
	snapshot, err := database.ReadNotificationState(readCtx)
	cancel()
	if err != nil {
		log.Print("Upload notification cleanup failed")
		return
	}
	candidates := notifystate.CandidatesFrom(snapshot)
	users := map[int]bool{}
	for _, user := range database.GetAllUsers() {
		users[user.Id] = true
	}
	requests := map[string]bool{}
	for _, request := range database.GetAllFileRequests() {
		requests[request.Id] = true
	}
	cleanupCtx, cancel := context.WithTimeout(ctx, stateTimeout)
	defer cancel()
	timestamp := now()
	if err := database.ApplyNotificationState(cleanupCtx, func(s *notifystate.State) (bool, error) {
		return notifystate.Cleanup(s, timestamp, users, requests, candidates), nil
	}); err != nil {
		log.Print("Upload notification cleanup failed")
	}
}
