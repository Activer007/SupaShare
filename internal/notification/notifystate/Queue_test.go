package notifystate

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

var testLimits = Limits{PerRequest: 10, PerInstance: 100}

func subscribedState(t *testing.T) State {
	t.Helper()
	s := Empty()
	s.Settings.Enabled = true
	s.Emails[1] = Email{Address: "owner@example.com", Version: 1, VerifiedAt: 1}
	if changed, err := Subscribe(&s, "req1", 1, 1); !changed || err != nil {
		t.Fatal(changed, err)
	}
	return s
}

var allowed = Eligibility{"req1": 1, "req2": 1}

func mustEncode(t *testing.T, s State) {
	t.Helper()
	if _, err := Encode(s); err != nil {
		t.Fatal(err)
	}
}

func onlyBatch(t *testing.T, s State) (string, Batch) {
	t.Helper()
	if len(s.Batches) != 1 {
		t.Fatalf("expected one batch, got %v", s.Batches)
	}
	for id, batch := range s.Batches {
		return id, batch
	}
	return "", Batch{}
}

func TestSubscribeRequiresVerifiedAddress(t *testing.T) {
	s := Empty()
	if _, err := Subscribe(&s, "req1", 1, 1); !errors.Is(err, ErrNotVerified) {
		t.Fatal(err)
	}
	s = subscribedState(t)
	if changed, _ := Subscribe(&s, "req1", 1, 2); changed {
		t.Fatal("repeat subscribe reported a change")
	}
	if !Unsubscribe(&s, "req1") || Unsubscribe(&s, "req1") {
		t.Fatal("unsubscribe change reporting wrong")
	}
}

func TestRecordUploadConditions(t *testing.T) {
	s := subscribedState(t)
	if RecordUpload(&s, "fileA", "other", 1, 10) || RecordUpload(&s, "fileA", "req1", 2, 10) {
		t.Fatal("event for unsubscribed request or other owner")
	}
	if !RecordUpload(&s, "fileA", "req1", 1, 10) || RecordUpload(&s, "fileA", "req1", 1, 11) {
		t.Fatal("event recording or deduplication wrong")
	}
	s.Settings.Enabled = false
	if RecordUpload(&s, "fileB", "req1", 1, 12) {
		t.Fatal("event while disabled")
	}
	mustEncode(t, s)
}

// The PRD example: A at 10:00:00, B at 10:00:40, C failed (no event), sealed
// at 10:02:40 with two files; D after sealing goes into the next batch.
func TestPRDBatchingExample(t *testing.T) {
	s := subscribedState(t)
	const base = int64(36000)
	RecordUpload(&s, "fileA", "req1", 1, base)
	RecordUpload(&s, "fileB", "req1", 1, base+40)
	if Seal(&s, base+159, allowed, testLimits, true) {
		t.Fatal("sealed before the quiet period")
	}
	if !Seal(&s, base+160, allowed, testLimits, true) {
		t.Fatal("not sealed after the quiet period")
	}
	id, batch := onlyBatch(t, s)
	if batch.FileCount != 2 || batch.State != BatchReady || batch.FirstEventAt != base || batch.LastEventAt != base+40 {
		t.Fatal(batch)
	}
	RecordUpload(&s, "fileD", "req1", 1, base+170)
	if s.Events["fileD"].BatchID != "" || s.Events["fileA"].BatchID != id {
		t.Fatal("late event joined the sealed batch")
	}
	mustEncode(t, s)
}

func TestMaxWaitWithContinuousUploads(t *testing.T) {
	s := subscribedState(t)
	for i := int64(0); i <= 600; i += 60 {
		RecordUpload(&s, fmt.Sprintf("file%03d", i), "req1", 1, 1000+i)
		if i < 600 && Seal(&s, 1000+i, allowed, testLimits, true) {
			t.Fatal("sealed early at", i)
		}
	}
	if !Seal(&s, 1600, allowed, testLimits, true) {
		t.Fatal("max wait not enforced")
	}
	_, batch := onlyBatch(t, s)
	if batch.FileCount != 11 {
		t.Fatal(batch.FileCount)
	}
}

func TestSealCancelsIneligibleAndWaitsForSmtp(t *testing.T) {
	s := subscribedState(t)
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	if Seal(&s, 2000, allowed, testLimits, false) || len(s.Batches) != 0 || len(s.Events) != 1 {
		t.Fatal("unavailable SMTP must keep events pending")
	}
	// A request outside the eligibility snapshot (an event recorded after the
	// snapshot was taken) is undecided and keeps waiting.
	if Seal(&s, 2000, Eligibility{}, testLimits, true) || len(s.Events) != 1 {
		t.Fatal("undecided event was cancelled")
	}
	if !Seal(&s, 2000, Eligibility{"req1": 0}, testLimits, true) || len(s.Events) != 0 || len(s.Batches) != 0 {
		t.Fatal("event for deleted request not cancelled")
	}
	// An address change makes earlier events ineligible for the new address.
	s = subscribedState(t)
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	email := s.Emails[1]
	email.Version++
	s.Emails[1] = email
	Seal(&s, 2000, allowed, testLimits, true)
	if len(s.Events) != 0 || len(s.Batches) != 0 {
		t.Fatal("event redirected to a new address")
	}
}

func TestPendingRetentionExpires(t *testing.T) {
	s := subscribedState(t)
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	if !Seal(&s, 1000+PendingRetention, allowed, testLimits, false) {
		t.Fatal("expiry not applied")
	}
	if _, batch := onlyBatch(t, s); batch.State != BatchExpired || batch.ErrorCategory != "expired" {
		t.Fatal(batch)
	}
}

func TestExpiryOnlyAffectsOldEvents(t *testing.T) {
	s := subscribedState(t)
	RecordUpload(&s, "fileOld", "req1", 1, 1000)
	RecordUpload(&s, "fileNew", "req1", 1, 1000+PendingRetention-60)
	Seal(&s, 1000+PendingRetention, allowed, testLimits, false)
	if len(s.Batches) != 1 || s.Events["fileNew"].BatchID != "" {
		t.Fatal("fresh event expired together with an old one", s.Batches, s.Events)
	}
	if _, batch := onlyBatch(t, s); batch.State != BatchExpired || batch.FileCount != 1 {
		t.Fatal(batch)
	}
	Seal(&s, 1000+PendingRetention+200, allowed, testLimits, true)
	if s.Events["fileNew"].BatchID == "" || s.Batches[s.Events["fileNew"].BatchID].State != BatchReady {
		t.Fatal("fresh event not batched after SMTP recovered")
	}
}

func TestClaimSkipsUndecidedBatch(t *testing.T) {
	s := subscribedState(t)
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	Seal(&s, 1200, allowed, testLimits, true)
	if id, _, _, changed := Claim(&s, 1200, Eligibility{}); id != "" || changed {
		t.Fatal("undecided batch claimed or cancelled")
	}
	if id, _, _, _ := Claim(&s, 1200, allowed); id == "" {
		t.Fatal("batch lost")
	}
}

func TestRateLimitMergesLaterEvents(t *testing.T) {
	s := subscribedState(t)
	limits := Limits{PerRequest: 1, PerInstance: 100}
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	Seal(&s, 1200, allowed, limits, true)
	id, _, _, _ := Claim(&s, 1200, allowed)
	Finish(&s, id, 1, OutcomeSent, "", 1201)
	RecordUpload(&s, "fileB", "req1", 1, 1300)
	RecordUpload(&s, "fileC", "req1", 1, 2000)
	if Seal(&s, 2200, allowed, limits, true) {
		t.Fatal("rate limit not applied")
	}
	if !Seal(&s, 1200+hour, allowed, limits, true) {
		t.Fatal("not sealed after the window")
	}
	merged := 0
	for _, batch := range s.Batches {
		if batch.State == BatchReady {
			merged = batch.FileCount
		}
	}
	if merged != 2 {
		t.Fatal("waiting events were not merged", s.Batches)
	}
	// A different request has its own budget but shares the instance one.
	s.Subscriptions["req2"] = Subscription{UserID: 1}
	RecordUpload(&s, "fileX", "req2", 1, 5000)
	if !Seal(&s, 5200, allowed, Limits{PerRequest: 1, PerInstance: 100}, true) {
		t.Fatal("independent request blocked")
	}
	mustEncode(t, s)
}

func TestRetryScheduleAndOutcomes(t *testing.T) {
	s := subscribedState(t)
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	Seal(&s, 1200, allowed, testLimits, true)
	now := int64(1200)
	for attempt := 1; attempt <= MaxAttempts; attempt++ {
		id, batch, email, _ := Claim(&s, now, allowed)
		if id == "" || batch.Attempts != attempt || email.Address != "owner@example.com" {
			t.Fatalf("attempt %d not claimed: %q %v", attempt, id, batch)
		}
		if again, _, _, _ := Claim(&s, now, allowed); again != "" {
			t.Fatal("batch claimed twice")
		}
		Finish(&s, id, attempt, OutcomeTemporary, "connect-timeout", now)
		batch = s.Batches[id]
		if attempt < MaxAttempts {
			if batch.State != BatchRetry || batch.NextAttemptAt != now+RetryDelays[attempt-1] {
				t.Fatal(attempt, batch)
			}
			if early, _, _, _ := Claim(&s, batch.NextAttemptAt-1, allowed); early != "" {
				t.Fatal("retried before the delay")
			}
			now = batch.NextAttemptAt
		} else if batch.State != BatchFailed || batch.ErrorCategory != "connect-timeout" {
			t.Fatal(batch)
		}
	}
	for outcome, want := range map[int]string{OutcomePermanent: BatchFailed, OutcomeUnknown: BatchUnknown, OutcomeSent: BatchSent} {
		s := subscribedState(t)
		RecordUpload(&s, "fileA", "req1", 1, 1000)
		Seal(&s, 1200, allowed, testLimits, true)
		id, batch, _, _ := Claim(&s, 1200, allowed)
		if Finish(&s, id, batch.Attempts+1, outcome, "", 1201) {
			t.Fatal("stale attempt accepted")
		}
		Finish(&s, id, batch.Attempts, outcome, "final-rejected", 1201)
		if s.Batches[id].State != want {
			t.Fatal(outcome, s.Batches[id])
		}
		mustEncode(t, s)
	}
}

func TestRecoverInterruptedSendIsUnknown(t *testing.T) {
	s := subscribedState(t)
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	Seal(&s, 1200, allowed, testLimits, true)
	id, _, _, _ := Claim(&s, 1200, allowed)
	if Recover(&s, 1201, false) {
		t.Fatal("active lease recovered")
	}
	if !Recover(&s, 1201, true) || s.Batches[id].State != BatchUnknown {
		t.Fatal("startup recovery must mark unknown, not resend")
	}
	if again, _, _, _ := Claim(&s, 5000, allowed); again != "" {
		t.Fatal("unknown batch resent")
	}
}

func TestCancellationMatrix(t *testing.T) {
	for name, cancel := range map[string]func(*State){
		"unsubscribe":    func(s *State) { Unsubscribe(s, "req1") },
		"global disable": func(s *State) { UpdateSettings(s, false, false, 1, 1300) },
		"remove email":   func(s *State) { RemoveEmail(s, 1) },
		"new address": func(s *State) {
			_ = BeginVerification(s, 1, "new@example.com", "", "123456", testSalt, 1300)
			_, _ = CompleteVerification(s, 1, "123456", 1301)
		},
	} {
		s := subscribedState(t)
		RecordUpload(&s, "fileA", "req1", 1, 1000)
		Seal(&s, 1200, allowed, testLimits, true)
		RecordUpload(&s, "fileB", "req1", 1, 1250)
		cancel(&s)
		if _, ok := s.Events["fileB"]; ok {
			t.Errorf("%s: unbatched event kept", name)
		}
		if id, _, _, _ := Claim(&s, 1400, allowed); id != "" {
			t.Errorf("%s: cancelled batch claimed", name)
		}
		mustEncode(t, s)
	}
	// Revoked permission or deleted request cancels at claim time.
	s := subscribedState(t)
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	Seal(&s, 1200, allowed, testLimits, true)
	if id, _, _, _ := Claim(&s, 1200, Eligibility{"req1": 2}); id != "" {
		t.Fatal("ownership change not detected")
	}
	if _, batch := onlyBatch(t, s); batch.State != BatchCancelled {
		t.Fatal(batch)
	}
}

func TestApplyUploadEventCapacity(t *testing.T) {
	s := subscribedState(t)
	for i := 0; len(s.Events) < MaxEvents; i++ {
		s.Events[fmt.Sprintf("filler%05d", i)] = Event{RequestID: "req1", UserID: 1, EmailVersion: 1, CreatedAt: 1}
	}
	encoded, changed := ApplyUploadEvent(s, "fileA", "req1", 1, 10)
	decoded, err := Decode(encoded)
	if !changed || err != nil || decoded.DroppedEvents != 1 || len(decoded.Events) != MaxEvents {
		t.Fatal(changed, err, decoded.DroppedEvents)
	}
	// A document that cannot be encoded at all is never written; the upload
	// commit proceeds without an event.
	s = subscribedState(t)
	for i := 0; i < MaxSubscriptions; i++ {
		s.Subscriptions[fmt.Sprintf("r%s%05d", strings.Repeat("x", 120), i)] = Subscription{UserID: 1}
	}
	if _, err := Encode(s); err == nil {
		t.Fatal("fixture unexpectedly valid")
	}
	if encoded, changed := ApplyUploadEvent(s, "fileA", "req1", 1, 10); changed || encoded != nil {
		t.Fatal("unencodable document written")
	}
}

func TestCleanup(t *testing.T) {
	s := subscribedState(t)
	RecordUpload(&s, "fileA", "req1", 1, 1000)
	Seal(&s, 1200, allowed, testLimits, true)
	id, _, _, _ := Claim(&s, 1200, allowed)
	Finish(&s, id, 1, OutcomeSent, "", 1201)
	if Cleanup(&s, 1300, map[int]bool{1: true}, map[string]bool{"req1": true}, CandidatesFrom(s)) {
		t.Fatal("cleanup changed fresh state")
	}
	if !Cleanup(&s, 1201+TerminalRetention, map[int]bool{1: true}, map[string]bool{"req1": true}, CandidatesFrom(s)) || len(s.Batches) != 0 || len(s.Events) != 0 {
		t.Fatal("history not pruned")
	}
	if !Cleanup(&s, 1201+TerminalRetention, map[int]bool{}, map[string]bool{}, CandidatesFrom(s)) || len(s.Subscriptions) != 0 || len(s.Emails) != 0 {
		t.Fatal("records of deleted users or requests kept")
	}
	mustEncode(t, s)
}

// A subscription or binding created after the candidate snapshot must survive
// the cleanup even when the user and request existence snapshots predate its
// creation: the worker reads the notification document first, so such records
// are never cleanup candidates.
func TestCleanupKeepsRecordsNewerThanSnapshot(t *testing.T) {
	s := subscribedState(t)
	candidates := CandidatesFrom(s)
	s.Emails[2] = Email{Address: "new@example.com", Version: 1, VerifiedAt: 1}
	s.Subscriptions["req2"] = Subscription{UserID: 2, EnabledAt: 1100}
	if !Cleanup(&s, 1300, map[int]bool{}, map[string]bool{}, candidates) {
		t.Fatal("orphans of the snapshot not cleaned")
	}
	if _, ok := s.Subscriptions["req1"]; ok {
		t.Fatal("candidate subscription of deleted request kept")
	}
	if _, ok := s.Emails[1]; ok {
		t.Fatal("candidate binding of deleted user kept")
	}
	if _, ok := s.Subscriptions["req2"]; !ok {
		t.Fatal("subscription newer than the snapshot removed")
	}
	if _, ok := s.Emails[2]; !ok {
		t.Fatal("binding newer than the snapshot removed")
	}
	mustEncode(t, s)
}

// A terminal batch whose first attempt is inside the hourly rate limit window
// is the only proof of that send. Forced pruning must keep it even at capacity;
// otherwise a limit above MaxBatches could be exceeded because the evidence of
// earlier sends is gone. Capacity is reclaimed once the window has passed.
func TestPruneKeepsRateLimitEvidence(t *testing.T) {
	s := subscribedState(t)
	const now = int64(100000)
	for i := 0; i < MaxBatches; i++ {
		id := fmt.Sprintf("batch%04d", i)
		s.Batches[id] = Batch{RequestID: "req1", UserID: 1, EmailVersion: 1, State: BatchSent,
			FirstAttemptAt: now - 100, FinishedAt: now - 90, CreatedAt: now - 200, FirstEventAt: now - 200}
	}
	s.pruneTerminal(now, true)
	if len(s.Batches) != MaxBatches {
		t.Fatalf("rate limit evidence pruned inside the window: %d", len(s.Batches))
	}
	// A batch whose window has passed is the only one reclaimed.
	old := s.Batches["batch0000"]
	old.FirstAttemptAt, old.FinishedAt, old.CreatedAt = now-hour-100, now-hour-90, now-hour-200
	s.Batches["batch0000"] = old
	s.pruneTerminal(now, true)
	if len(s.Batches) != MaxBatches-1 {
		t.Fatalf("batch outside the window not reclaimed: %d", len(s.Batches))
	}
	if _, ok := s.Batches["batch0000"]; ok {
		t.Fatal("oldest batch outside the window kept")
	}
	// Sealing into a full document whose terminal batches are all inside the
	// window fails, so events accumulate for a later batch instead of the
	// send statistics being destroyed.
	full := subscribedState(t)
	RecordUpload(&full, "fileX", "req1", 1, now-10)
	for i := 0; i < MaxBatches; i++ {
		id := fmt.Sprintf("fill%04d", i)
		full.Batches[id] = Batch{RequestID: "req1", UserID: 1, EmailVersion: 1, State: BatchSent,
			FirstAttemptAt: now - 100, FinishedAt: now - 90, CreatedAt: now - 200, FirstEventAt: now - 200}
	}
	if full.addBatch("req1", []string{"fileX"}, BatchReady, now) {
		t.Fatal("batch added although no capacity could be reclaimed")
	}
	if full.Events["fileX"].BatchID != "" {
		t.Fatal("event consumed although its batch was not created")
	}
	mustEncode(t, s)
}
