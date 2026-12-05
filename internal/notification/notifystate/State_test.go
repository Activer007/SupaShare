package notifystate

import (
	"errors"
	"strings"
	"testing"
)

var testSalt = []byte("0123456789abcdef")

func TestEmptyRoundTrip(t *testing.T) {
	encoded, err := Encode(Empty())
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(encoded)
	if err != nil || !IsEmpty(decoded) || decoded.HasOutstanding() {
		t.Fatal(decoded, err)
	}
	if _, err := Decode([]byte(`{"format":1,"unknown":true}`)); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown fields must be rejected", err)
	}
	if _, err := Decode([]byte(`{"format":2}`)); !errors.Is(err, ErrInvalid) {
		t.Fatal("unsupported format accepted", err)
	}
	if _, err := Decode(nil); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty document accepted")
	}
}

func TestValidateRejectsCorruption(t *testing.T) {
	for name, mutate := range map[string]func(*State){
		"orphan batch reference": func(s *State) {
			s.Events["file1"] = Event{RequestID: "req1", UserID: 1, EmailVersion: 1, CreatedAt: 10, BatchID: "missing"}
		},
		"bad address": func(s *State) {
			s.Emails[1] = Email{Address: "a@b.c\r\nBcc: x@y.z", Version: 1, VerifiedAt: 1}
		},
		"unverified address": func(s *State) { s.Emails[1] = Email{Address: "user@example.com", Version: 1} },
		"bad batch state":    func(s *State) { s.Batches["b1"] = Batch{RequestID: "req1", UserID: 1, State: "weird"} },
		"bad request id":     func(s *State) { s.Subscriptions["../x"] = Subscription{UserID: 1} },
		"bad category":       func(s *State) { s.Settings.LastFailureCategory = "Server said: secret" },
	} {
		s := Empty()
		mutate(&s)
		if _, err := Encode(s); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: expected rejection, got %v", name, err)
		}
	}
}

func TestNormalizeAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"User@Example.COM":        "User@example.com",
		" person@mail.test ":      "person@mail.test",
		"a.b+tag@sub.example.org": "a.b+tag@sub.example.org",
	} {
		if got, err := NormalizeAddress(raw); err != nil || got != want {
			t.Errorf("%q => %q, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"", "plain", "a@b", "Name <a@b.com>", "a@b.com, c@d.com", "a@b.com\r\nBcc: x@y.z",
		"\"quoted\"@b.com", "a@@b.com", "a@b..com", "a@-b.com", "用户@example.com", "a@exa mple.com", "(c)a@b.com",
		strings.Repeat("a", 65) + "@example.com", "a@" + strings.Repeat("b", 250) + ".com"} {
		if got, err := NormalizeAddress(raw); err == nil {
			t.Errorf("accepted %q as %q", raw, got)
		}
	}
	if MaskAddress("person@example.com") != "p***@example.com" {
		t.Fatal(MaskAddress("person@example.com"))
	}
}

func TestVerificationFlow(t *testing.T) {
	s := Empty()
	if err := BeginVerification(&s, 1, "user@example.com", "zh-CN", "123456", testSalt, 1000); err != nil {
		t.Fatal(err)
	}
	if s.Emails[1].Verified() || s.Emails[1].Pending == nil || strings.Contains(s.Emails[1].Pending.CodeHash, "123456") {
		t.Fatal("pending state wrong", s.Emails[1])
	}
	if changed, err := CompleteVerification(&s, 1, "000000", 1001); !changed || !errors.Is(err, ErrCodeInvalid) {
		t.Fatal(changed, err)
	}
	if s.Emails[1].Pending.Attempts != 1 {
		t.Fatal("attempt not counted")
	}
	if changed, err := CompleteVerification(&s, 1, "123456", 1002); !changed || err != nil {
		t.Fatal(changed, err)
	}
	email := s.Emails[1]
	if !email.Verified() || email.Address != "user@example.com" || email.Language != "zh-CN" || email.Version != 1 || email.Pending != nil {
		t.Fatal(email)
	}
	if err := BeginVerification(&s, 1, "user@example.com", "", "111111", testSalt, 2000); !errors.Is(err, ErrUnchanged) {
		t.Fatal(err)
	}
	if _, err := Encode(s); err != nil {
		t.Fatal(err)
	}
	// Changing the address keeps the old one until the new one is verified.
	if err := BeginVerification(&s, 1, "new@example.com", "en", "222222", testSalt, 2000); err != nil {
		t.Fatal(err)
	}
	if s.Emails[1].Address != "user@example.com" {
		t.Fatal("old address dropped before verification")
	}
	if _, err := CompleteVerification(&s, 1, "222222", 2001); err != nil {
		t.Fatal(err)
	}
	if s.Emails[1].Address != "new@example.com" || s.Emails[1].Version != 2 {
		t.Fatal(s.Emails[1])
	}
	if !RemoveEmail(&s, 1) || s.Emails[1].Verified() || s.Emails[1].Version != 3 {
		t.Fatal("remove failed", s.Emails[1])
	}
	if RemoveEmail(&s, 1) {
		t.Fatal("second remove reported a change")
	}
}

func TestVerificationLimits(t *testing.T) {
	s := Empty()
	if err := BeginVerification(&s, 1, "user@example.com", "", "123456", testSalt, 1000); err != nil {
		t.Fatal(err)
	}
	if err := BeginVerification(&s, 1, "user@example.com", "", "123456", testSalt, 1030); !errors.Is(err, ErrRateLimited) {
		t.Fatal("resend interval not enforced", err)
	}
	for i := 1; i < CodeUserHourly; i++ {
		if err := BeginVerification(&s, 1, "user@example.com", "", "123456", testSalt, 1000+int64(i)*CodeResendInterval); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := BeginVerification(&s, 1, "user@example.com", "", "123456", testSalt, 1000+int64(CodeUserHourly)*CodeResendInterval); !errors.Is(err, ErrRateLimited) {
		t.Fatal("hourly limit not enforced", err)
	}
	if err := BeginVerification(&s, 1, "user@example.com", "", "123456", testSalt, 1000+hour); err != nil {
		t.Fatal("window did not reset", err)
	}
	// Exhausted attempts discard the code.
	for i := 0; i < CodeMaxAttempts; i++ {
		if _, err := CompleteVerification(&s, 1, "999999", 1000+hour+1); !errors.Is(err, ErrCodeInvalid) {
			t.Fatal(i, err)
		}
	}
	if _, err := CompleteVerification(&s, 1, "123456", 1000+hour+2); !errors.Is(err, ErrNotFound) {
		t.Fatal("code survived exhausted attempts", err)
	}
	// Expiry.
	if err := BeginVerification(&s, 1, "user@example.com", "", "123456", testSalt, 1000+2*hour); err != nil {
		t.Fatal(err)
	}
	if changed, err := CompleteVerification(&s, 1, "123456", 1000+2*hour+CodeLifetime+1); !changed || !errors.Is(err, ErrCodeExpired) {
		t.Fatal(changed, err)
	}
	// Instance-wide limit.
	s = Empty()
	for i := 0; i < CodeInstanceHourly; i++ {
		if err := BeginVerification(&s, 100+i, "user@example.com", "", "123456", testSalt, 5000); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := BeginVerification(&s, 999, "user@example.com", "", "123456", testSalt, 5000); !errors.Is(err, ErrRateLimited) {
		t.Fatal("instance limit not enforced", err)
	}
	if _, err := Encode(s); err != nil {
		t.Fatal(err)
	}
}

func TestAbortVerificationOnlyMatchingCode(t *testing.T) {
	s := Empty()
	_ = BeginVerification(&s, 1, "user@example.com", "", "123456", testSalt, 1000)
	if AbortVerification(&s, 1, "other") {
		t.Fatal("aborted a different code")
	}
	if !AbortVerification(&s, 1, HashCode(testSalt, 1, "user@example.com", "123456")) || s.Emails[1].Pending != nil {
		t.Fatal("abort failed")
	}
	if s.Emails[1].SendCount != 1 {
		t.Fatal("abort must keep rate counters")
	}
}

func TestSettingsDisableCancelsWork(t *testing.T) {
	s := Empty()
	s.Batches["b1"] = Batch{RequestID: "req1", UserID: 1, EmailVersion: 1, State: BatchReady}
	s.Batches["b2"] = Batch{RequestID: "req1", UserID: 1, EmailVersion: 1, State: BatchSending}
	s.Events["f1"] = Event{RequestID: "req1", UserID: 1, EmailVersion: 1, CreatedAt: 1}
	s.Events["f2"] = Event{RequestID: "req1", UserID: 1, EmailVersion: 1, CreatedAt: 1, BatchID: "b1"}
	if !UpdateSettings(&s, true, true, 1, 10) || !s.Settings.Enabled || !s.Settings.ShowRequestName {
		t.Fatal("enable failed")
	}
	if UpdateSettings(&s, true, true, 1, 11) {
		t.Fatal("no-op reported a change")
	}
	UpdateSettings(&s, false, false, 1, 12)
	if _, ok := s.Events["f1"]; ok || s.Batches["b1"].State != BatchCancelled || s.Batches["b2"].State != BatchSending {
		t.Fatal("cancellation wrong", s.Events, s.Batches)
	}
	if _, err := Encode(s); err != nil {
		t.Fatal(err)
	}
}

func TestReserveTestLimits(t *testing.T) {
	s := Empty()
	if err := ReserveTest(&s, 1000); err != nil {
		t.Fatal(err)
	}
	if err := ReserveTest(&s, 1010); !errors.Is(err, ErrRateLimited) {
		t.Fatal("interval not enforced")
	}
	for i := 1; i < TestHourly; i++ {
		if err := ReserveTest(&s, 1000+int64(i)*TestInterval); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := ReserveTest(&s, 1000+int64(TestHourly)*TestInterval); !errors.Is(err, ErrRateLimited) {
		t.Fatal("hourly limit not enforced")
	}
	RecordDelivery(&s, "fingerprint", true, "", true, 2000)
	if !s.Settings.LastTestOK || s.Settings.VerifiedFingerprint != "fingerprint" {
		t.Fatal(s.Settings)
	}
	RecordDelivery(&s, "fingerprint", false, "Bad Category!", false, 2001)
	if s.Settings.LastFailureCategory != "error" {
		t.Fatal("unsafe category stored")
	}
}

func TestCapacity(t *testing.T) {
	s := Empty()
	for i := 1; i <= MaxEmails; i++ {
		s.Emails[i] = Email{}
	}
	if err := BeginVerification(&s, MaxEmails+1, "user@example.com", "", "123456", testSalt, 1000); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}

func TestDeleteUserForgetsBinding(t *testing.T) {
	s := Empty()
	s.Emails[1] = Email{Address: "one@example.com", Version: 4, VerifiedAt: 1}
	s.Emails[2] = Email{Address: "two@example.com", Version: 1, VerifiedAt: 1}
	s.Subscriptions["req1"] = Subscription{UserID: 1}
	s.Subscriptions["req2"] = Subscription{UserID: 2}
	s.Events["file1"] = Event{RequestID: "req1", UserID: 1, EmailVersion: 4, CreatedAt: 1}
	if !DeleteUser(&s, 1) {
		t.Fatal("no change reported")
	}
	if _, ok := s.Emails[1]; ok || len(s.Subscriptions) != 1 || len(s.Events) != 0 {
		t.Fatal(s)
	}
	if DeleteUser(&s, 1) {
		t.Fatal("repeat delete reported a change")
	}
	s.Subscriptions["req3"] = Subscription{UserID: 9}
	if !ForgetMissingUsers(&s, map[int]bool{2: true}) || len(s.Subscriptions) != 1 || len(s.Emails) != 1 {
		t.Fatal(s)
	}
}

func TestRecipientFailureKeepsServerHealthButRecordsTest(t *testing.T) {
	s := Empty()
	RecordDelivery(&s, "fp", true, "", true, 10)
	RecordDelivery(&s, "fp", false, "recipient-rejected", true, 20)
	if s.Settings.LastTestAt != 20 || s.Settings.LastTestOK || s.Settings.LastFailureAt != 0 {
		t.Fatal(s.Settings)
	}
	RecordDelivery(&s, "fp", false, "recipient-timeout", false, 30)
	if s.Settings.LastFailureAt != 30 || s.Settings.LastFailureCategory != "recipient-timeout" {
		t.Fatal("connection problem during RCPT must count as a server failure", s.Settings)
	}
}
