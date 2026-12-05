package notifystate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
)

// Batching, retry and retention rules.
const (
	QuietPeriod       = 120
	MaxBatchWait      = 600
	LeaseDuration     = 120
	PendingRetention  = 24 * hour
	TerminalRetention = 7 * 24 * hour
	MaxAttempts       = 4 // the first attempt plus three retries
)

// RetryDelays are the waits after the first, second and third failed attempt.
var RetryDelays = [MaxAttempts - 1]int64{60, 300, 900}

// ErrNotVerified means the subscriber has no verified address.
var ErrNotVerified = errors.New("notification address not verified")

// Limits bound how many notification emails may start per hour.
type Limits struct {
	PerRequest  int
	PerInstance int
}

// Eligibility reports, for request IDs, whether the request still exists, is
// owned by the given user and that owner may still view it. It is computed
// outside a mutation so the mutation itself stays free of I/O.
type Eligibility map[string]int

// decide reports whether the request is still owned by owner. decided is
// false when the request was not checked, for example because the event was
// recorded after the eligibility snapshot; such work waits for the next run.
func (e Eligibility) decide(requestID string, owner int) (allowed, decided bool) {
	current, checked := e[requestID]
	return checked && current == owner, checked
}

// Subscribe enables notifications for a request owned by userID.
func Subscribe(s *State, requestID string, userID int, now int64) (bool, error) {
	if !validID(requestID) || userID <= 0 {
		return false, ErrInvalid
	}
	if !s.Emails[userID].Verified() {
		return false, ErrNotVerified
	}
	if current, ok := s.Subscriptions[requestID]; ok && current.UserID == userID {
		return false, nil
	}
	if _, ok := s.Subscriptions[requestID]; !ok && len(s.Subscriptions) >= MaxSubscriptions {
		return false, ErrFull
	}
	cancelRequestWork(s, requestID)
	s.Subscriptions[requestID] = Subscription{UserID: userID, EnabledAt: now}
	return true, nil
}

// Unsubscribe disables notifications for a request and cancels unsent mail.
func Unsubscribe(s *State, requestID string) bool {
	_, subscribed := s.Subscriptions[requestID]
	delete(s.Subscriptions, requestID)
	return cancelRequestWork(s, requestID) || subscribed
}

func cancelRequestWork(s *State, requestID string) bool {
	changed := false
	for _, batch := range s.Batches {
		changed = changed || (batch.RequestID == requestID && (batch.State == BatchReady || batch.State == BatchRetry))
	}
	for _, event := range s.Events {
		changed = changed || (event.RequestID == requestID && event.BatchID == "")
	}
	cancelWork(s, func(request string, _ int) bool { return request == requestID })
	return changed
}

// RecordUpload adds the event for a newly persisted file request upload when
// the request is subscribed by its owner and notifications are enabled.
func RecordUpload(s *State, fileID, requestID string, owner int, now int64) bool {
	if !s.Settings.Enabled || !validID(fileID) || !validID(requestID) {
		return false
	}
	sub, ok := s.Subscriptions[requestID]
	email := s.Emails[owner]
	if !ok || sub.UserID != owner || !email.Verified() {
		return false
	}
	if _, exists := s.Events[fileID]; exists {
		return false
	}
	if len(s.Events) >= MaxEvents {
		s.DroppedEvents++
		s.LastDroppedAt = now
		return true
	}
	s.Events[fileID] = Event{RequestID: requestID, UserID: owner, EmailVersion: email.Version, CreatedAt: now}
	return true
}

// ApplyUploadEvent is the upload commit hook. It never fails: when the event
// does not fit, the original document only counts a dropped event, and when
// even that cannot be encoded nothing is written. The upload commits anyway.
func ApplyUploadEvent(s State, fileID, requestID string, owner int, now int64) ([]byte, bool) {
	next := s.Clone()
	if !RecordUpload(&next, fileID, requestID, owner, now) {
		return nil, false
	}
	if encoded, err := Encode(next); err == nil {
		return encoded, true
	}
	dropped := s.Clone()
	dropped.DroppedEvents++
	dropped.LastDroppedAt = now
	encoded, err := Encode(dropped)
	if err != nil {
		return nil, false
	}
	return encoded, true
}

// Recover marks batches whose sender stopped mid-transaction as unknown: the
// server may have accepted them, so they are never resent automatically.
func Recover(s *State, now int64, all bool) bool {
	changed := false
	for id, batch := range s.Batches {
		if batch.State == BatchSending && (all || batch.LeaseUntil <= now) {
			batch.State, batch.LeaseUntil, batch.FinishedAt, batch.ErrorCategory = BatchUnknown, 0, now, "interrupted"
			s.Batches[id] = batch
			changed = true
		}
	}
	return changed
}

// eventStatus applies the in-document checks first; they are authoritative.
// The external eligibility is only decided for requests it has checked.
func (s *State) eventStatus(event Event, eligible Eligibility) (allowed, decided bool) {
	sub, ok := s.Subscriptions[event.RequestID]
	email := s.Emails[event.UserID]
	if !s.Settings.Enabled || !ok || sub.UserID != event.UserID || !email.Verified() || email.Version != event.EmailVersion {
		return false, true
	}
	return eligible.decide(event.RequestID, event.UserID)
}

func (s *State) batchStatus(batch Batch, eligible Eligibility) (allowed, decided bool) {
	return s.eventStatus(Event{RequestID: batch.RequestID, UserID: batch.UserID, EmailVersion: batch.EmailVersion}, eligible)
}

// started counts batches whose first attempt began within the last hour or
// that are queued to start, for the request and the whole instance.
func (s *State) started(requestID string, now int64) (int, int) {
	perRequest, perInstance := 0, 0
	for _, batch := range s.Batches {
		recent := batch.FirstAttemptAt > 0 && now-batch.FirstAttemptAt < hour
		queued := batch.State == BatchReady || (batch.State == BatchRetry && batch.FirstAttemptAt == 0)
		if recent || queued {
			perInstance++
			if batch.RequestID == requestID {
				perRequest++
			}
		}
	}
	return perRequest, perInstance
}

func (s *State) pruneTerminal(now int64, force bool) {
	type candidate struct {
		id string
		at int64
	}
	var candidates []candidate
	for id, batch := range s.Batches {
		at := max(batch.FinishedAt, batch.CreatedAt)
		if batch.Terminal() && (force || now-at >= TerminalRetention) {
			candidates = append(candidates, candidate{id, at})
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].at < candidates[j].at })
	for _, c := range candidates {
		if force && len(s.Batches) < MaxBatches {
			break
		}
		if force {
			batch := s.Batches[c.id]
			if batch.FirstAttemptAt > 0 && now-batch.FirstAttemptAt < hour {
				// A batch that started within the rate limit window is the only
				// proof of that send. Dropping it would let the configured
				// hourly limit be exceeded, so capacity is only reclaimed once
				// the window has passed; new events keep accumulating instead.
				continue
			}
		}
		delete(s.Batches, c.id)
		for fileID, event := range s.Events {
			if event.BatchID == c.id {
				delete(s.Events, fileID)
			}
		}
	}
}

// Seal turns due events into batches. Ineligible events are cancelled; events
// of requests outside the eligibility snapshot wait for the next run; events
// over the rate limit wait and later merge into one batch. Only events older
// than PendingRetention fail explicitly; newer events of the same request keep
// waiting. smtpReady false keeps everything else pending.
func Seal(s *State, now int64, eligible Eligibility, limits Limits, smtpReady bool) bool {
	changed := false
	groups := map[string][]string{}
	for fileID, event := range s.Events {
		if event.BatchID != "" {
			continue
		}
		allowed, decided := s.eventStatus(event, eligible)
		if !decided {
			continue
		}
		if !allowed {
			delete(s.Events, fileID)
			changed = true
			continue
		}
		groups[event.RequestID] = append(groups[event.RequestID], fileID)
	}
	requests := make([]string, 0, len(groups))
	for requestID := range groups {
		requests = append(requests, requestID)
	}
	sort.Strings(requests)
	for _, requestID := range requests {
		files := groups[requestID]
		sort.Slice(files, func(i, j int) bool {
			a, b := s.Events[files[i]], s.Events[files[j]]
			return a.CreatedAt < b.CreatedAt || (a.CreatedAt == b.CreatedAt && files[i] < files[j])
		})
		split := 0
		for split < len(files) && now-s.Events[files[split]].CreatedAt >= PendingRetention {
			split++
		}
		if split > 0 && s.addBatch(requestID, files[:split], BatchExpired, now) {
			changed = true
		}
		fresh := files[split:]
		if len(fresh) == 0 || !smtpReady {
			continue
		}
		first, last := s.Events[fresh[0]], s.Events[fresh[len(fresh)-1]]
		if now < last.CreatedAt+QuietPeriod && now < first.CreatedAt+MaxBatchWait {
			continue
		}
		if perRequest, perInstance := s.started(requestID, now); perRequest >= limits.PerRequest || perInstance >= limits.PerInstance {
			continue
		}
		if s.addBatch(requestID, fresh, BatchReady, now) {
			changed = true
		}
	}
	return changed
}

// addBatch groups the sorted events into one batch in the given state.
func (s *State) addBatch(requestID string, files []string, state string, now int64) bool {
	if len(s.Batches) >= MaxBatches {
		s.pruneTerminal(now, true)
		if len(s.Batches) >= MaxBatches {
			return false
		}
	}
	id := batchID(files[0])
	if _, exists := s.Batches[id]; exists {
		return false
	}
	first, last := s.Events[files[0]], s.Events[files[len(files)-1]]
	batch := Batch{RequestID: requestID, UserID: first.UserID, EmailVersion: first.EmailVersion, FileCount: len(files),
		FirstEventAt: first.CreatedAt, LastEventAt: last.CreatedAt, CreatedAt: now, State: state}
	if state == BatchExpired {
		batch.FinishedAt, batch.ErrorCategory = now, "expired"
	}
	s.Batches[id] = batch
	for _, fileID := range files {
		event := s.Events[fileID]
		event.BatchID = id
		s.Events[fileID] = event
	}
	return true
}

// batchID derives a stable identifier from the batch's first file without
// exposing that file ID, which doubles as a download link, in logs.
func batchID(fileID string) string {
	sum := sha256.Sum256([]byte("notification-batch\x00" + fileID))
	return "b" + hex.EncodeToString(sum[:12])
}

// Claim leases the oldest due batch for sending after re-validating it. It
// returns an empty ID when nothing is due.
func Claim(s *State, now int64, eligible Eligibility) (string, Batch, Email, bool) {
	changed := false
	var ids []string
	for id, batch := range s.Batches {
		if batch.State == BatchReady || (batch.State == BatchRetry && batch.NextAttemptAt <= now) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := s.Batches[ids[i]], s.Batches[ids[j]]
		return a.CreatedAt < b.CreatedAt || (a.CreatedAt == b.CreatedAt && ids[i] < ids[j])
	})
	for _, id := range ids {
		batch := s.Batches[id]
		if now-batch.FirstEventAt >= PendingRetention {
			batch.State, batch.FinishedAt, batch.ErrorCategory = BatchExpired, now, "expired"
			s.Batches[id] = batch
			changed = true
			continue
		}
		allowed, decided := s.batchStatus(batch, eligible)
		if !decided {
			continue
		}
		if !allowed {
			batch.State, batch.FinishedAt, batch.ErrorCategory = BatchCancelled, now, "cancelled"
			s.Batches[id] = batch
			changed = true
			continue
		}
		batch.State, batch.LeaseUntil, batch.LastAttemptAt = BatchSending, now+LeaseDuration, now
		batch.Attempts++
		if batch.FirstAttemptAt == 0 {
			batch.FirstAttemptAt = now
		}
		s.Batches[id] = batch
		return id, batch, s.Emails[batch.UserID], true
	}
	return "", Batch{}, Email{}, changed
}

// Outcomes reported to Finish.
const (
	OutcomeSent = iota
	OutcomeTemporary
	OutcomePermanent
	OutcomeUnknown
)

// Finish records the result of the attempt identified by the batch and its
// attempt number. A stale or recovered lease is left unchanged.
func Finish(s *State, id string, attempt int, outcome int, category string, now int64) bool {
	batch, ok := s.Batches[id]
	if !ok || batch.State != BatchSending || batch.Attempts != attempt {
		return false
	}
	if !validCategory(category) {
		category = "error"
	}
	batch.LeaseUntil = 0
	switch {
	case outcome == OutcomeSent:
		batch.State, batch.FinishedAt, batch.ErrorCategory = BatchSent, now, ""
	case outcome == OutcomeTemporary && batch.Attempts < MaxAttempts:
		batch.State, batch.NextAttemptAt, batch.ErrorCategory = BatchRetry, now+RetryDelays[batch.Attempts-1], category
	case outcome == OutcomeUnknown:
		batch.State, batch.FinishedAt, batch.ErrorCategory = BatchUnknown, now, category
	default:
		batch.State, batch.FinishedAt, batch.ErrorCategory = BatchFailed, now, category
	}
	s.Batches[id] = batch
	return true
}

// CleanupCandidates limits which subscriptions and email bindings may be
// removed as orphans. It lists the records already present in a snapshot read
// before the existence checks: a subscription can only exist after its
// request was created, so a candidate absent from the later existence check
// was genuinely deleted, while records created after the snapshot are never
// mistaken for orphans.
type CleanupCandidates struct {
	Subscriptions map[string]bool
	Emails        map[int]bool
}

// CandidatesFrom snapshot-marks every subscription and email binding in the
// given state as a cleanup candidate.
func CandidatesFrom(s State) CleanupCandidates {
	candidates := CleanupCandidates{Subscriptions: make(map[string]bool, len(s.Subscriptions)), Emails: make(map[int]bool, len(s.Emails))}
	for requestID := range s.Subscriptions {
		candidates.Subscriptions[requestID] = true
	}
	for userID := range s.Emails {
		candidates.Emails[userID] = true
	}
	return candidates
}

// Cleanup removes expired history and records of deleted users or requests.
// users and requests list the IDs that still exist; only candidates are
// removed when their owner is missing, so records created after the candidate
// snapshot survive even when the existence checks predate them.
func Cleanup(s *State, now int64, users map[int]bool, requests map[string]bool, candidates CleanupCandidates) bool {
	before := len(s.Batches) + len(s.Events) + len(s.Subscriptions) + len(s.Emails)
	changed := false
	for id, batch := range s.Batches {
		if (batch.State == BatchReady || batch.State == BatchRetry) && now-batch.FirstEventAt >= PendingRetention {
			batch.State, batch.FinishedAt, batch.ErrorCategory = BatchExpired, now, "expired"
			s.Batches[id] = batch
			changed = true
		}
	}
	s.pruneTerminal(now, false)
	for requestID := range s.Subscriptions {
		if !requests[requestID] && candidates.Subscriptions[requestID] {
			Unsubscribe(s, requestID)
		}
	}
	for userID, email := range s.Emails {
		if !users[userID] && candidates.Emails[userID] {
			RemoveEmail(s, userID)
			delete(s.Emails, userID)
		} else if email.Pending != nil && now > email.Pending.ExpiresAt+hour {
			email.Pending = nil
			s.Emails[userID] = email
			changed = true
		}
	}
	return changed || before != len(s.Batches)+len(s.Events)+len(s.Subscriptions)+len(s.Emails)
}
