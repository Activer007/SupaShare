// Package notifystate contains the bounded, backend-neutral notification state
// document. Providers persist it atomically; every rule that changes it is a
// side-effect free function so optimistic backends may safely retry it.
package notifystate

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
)

// Limits of the persisted document. The encoded size bound matches the upload
// quota ledger; the record limits keep the worst case well below it.
const (
	FormatVersion    = 1
	MaxStateBytes    = 4 * 1024 * 1024
	MaxEmails        = 4096
	MaxSubscriptions = 10000
	MaxEvents        = 4096
	MaxBatches       = 2048
	maxLogEntries    = 64
	maxIDLength      = 128
	maxCategoryLen   = 32
)

var (
	// ErrInvalid reports malformed input or a corrupt document.
	ErrInvalid = errors.New("invalid notification state")
	// ErrFull reports that a bounded collection has no free capacity.
	ErrFull = errors.New("notification state capacity exhausted")
	// ErrRateLimited reports a send attempt rejected by a frequency limit.
	ErrRateLimited = errors.New("notification rate limit exceeded")
	// ErrNotFound reports a missing record.
	ErrNotFound = errors.New("notification record not found")
	// ErrCodeInvalid reports a wrong verification code; the attempt is counted.
	ErrCodeInvalid = errors.New("verification code invalid")
	// ErrCodeExpired reports an expired or exhausted verification code.
	ErrCodeExpired = errors.New("verification code expired")
)

// Settings are the instance-wide switches and non-secret SMTP diagnostics.
type Settings struct {
	Enabled         bool  `json:"enabled"`
	ShowRequestName bool  `json:"showRequestName"`
	UpdatedBy       int   `json:"updatedBy"`
	UpdatedAt       int64 `json:"updatedAt"`
	// VerifiedFingerprint identifies the non-secret SMTP configuration that
	// last delivered a message successfully.
	VerifiedFingerprint string `json:"verifiedFingerprint"`
	LastTestAt          int64  `json:"lastTestAt"`
	LastTestOK          bool   `json:"lastTestOk"`
	LastSuccessAt       int64  `json:"lastSuccessAt"`
	LastFailureAt       int64  `json:"lastFailureAt"`
	LastFailureCategory string `json:"lastFailureCategory"`
}

// PendingEmail is an address awaiting confirmation. Only a salted HMAC of the
// code is stored.
type PendingEmail struct {
	Address   string `json:"address"`
	Language  string `json:"language"`
	CodeHash  string `json:"codeHash"`
	Salt      string `json:"salt"`
	ExpiresAt int64  `json:"expiresAt"`
	Attempts  int    `json:"attempts"`
}

// Email is a user's notification address binding. Version increases whenever
// the effective address changes or is removed and is never reused.
type Email struct {
	Address    string        `json:"address"`
	Language   string        `json:"language"`
	Version    int64         `json:"version"`
	VerifiedAt int64         `json:"verifiedAt"`
	Pending    *PendingEmail `json:"pending,omitempty"`
	// Verification mail frequency for this user.
	SendWindowStart int64 `json:"sendWindowStart"`
	SendCount       int   `json:"sendCount"`
	LastSentAt      int64 `json:"lastSentAt"`
}

// Verified reports whether the binding currently has a confirmed address.
func (e Email) Verified() bool { return e.Address != "" && e.VerifiedAt > 0 && e.Version > 0 }

// Subscription is a file request owner's opt-in for upload notifications.
type Subscription struct {
	UserID    int   `json:"userId"`
	EnabledAt int64 `json:"enabledAt"`
}

// Event records one persisted file request upload.
type Event struct {
	RequestID    string `json:"requestId"`
	UserID       int    `json:"userId"`
	EmailVersion int64  `json:"emailVersion"`
	CreatedAt    int64  `json:"createdAt"`
	BatchID      string `json:"batchId"`
}

// Batch states.
const (
	BatchReady     = "ready"
	BatchSending   = "sending"
	BatchRetry     = "retry"
	BatchSent      = "sent"
	BatchFailed    = "failed"
	BatchUnknown   = "unknown"
	BatchCancelled = "cancelled"
	BatchExpired   = "expired"
)

// Batch represents one notification email.
type Batch struct {
	RequestID      string `json:"requestId"`
	UserID         int    `json:"userId"`
	EmailVersion   int64  `json:"emailVersion"`
	FileCount      int    `json:"fileCount"`
	FirstEventAt   int64  `json:"firstEventAt"`
	LastEventAt    int64  `json:"lastEventAt"`
	CreatedAt      int64  `json:"createdAt"`
	State          string `json:"state"`
	Attempts       int    `json:"attempts"`
	FirstAttemptAt int64  `json:"firstAttemptAt"`
	LastAttemptAt  int64  `json:"lastAttemptAt"`
	NextAttemptAt  int64  `json:"nextAttemptAt"`
	LeaseUntil     int64  `json:"leaseUntil"`
	FinishedAt     int64  `json:"finishedAt"`
	ErrorCategory  string `json:"errorCategory"`
}

// Terminal reports whether no further delivery attempt will be made.
func (b Batch) Terminal() bool {
	switch b.State {
	case BatchSent, BatchFailed, BatchUnknown, BatchCancelled, BatchExpired:
		return true
	}
	return false
}

// State is the complete persisted notification document.
type State struct {
	Format        int                     `json:"format"`
	Settings      Settings                `json:"settings"`
	Emails        map[int]Email           `json:"emails"`
	Subscriptions map[string]Subscription `json:"subscriptions"`
	Events        map[string]Event        `json:"events"`
	Batches       map[string]Batch        `json:"batches"`
	DroppedEvents int64                   `json:"droppedEvents"`
	LastDroppedAt int64                   `json:"lastDroppedAt"`
	// Recent instance-wide verification and test mail timestamps.
	VerifySends []int64 `json:"verifySends"`
	TestSends   []int64 `json:"testSends"`
}

// Empty returns a valid document with every feature disabled.
func Empty() State {
	return State{
		Format:        FormatVersion,
		Emails:        map[int]Email{},
		Subscriptions: map[string]Subscription{},
		Events:        map[string]Event{},
		Batches:       map[string]Batch{},
		VerifySends:   []int64{},
		TestSends:     []int64{},
	}
}

// Clone returns a deep copy, so a rejected mutation never leaks into a caller.
func (s State) Clone() State {
	result := s
	result.Emails = make(map[int]Email, len(s.Emails))
	for id, email := range s.Emails {
		if email.Pending != nil {
			pending := *email.Pending
			email.Pending = &pending
		}
		result.Emails[id] = email
	}
	result.Subscriptions = make(map[string]Subscription, len(s.Subscriptions))
	for id, sub := range s.Subscriptions {
		result.Subscriptions[id] = sub
	}
	result.Events = make(map[string]Event, len(s.Events))
	for id, event := range s.Events {
		result.Events[id] = event
	}
	result.Batches = make(map[string]Batch, len(s.Batches))
	for id, batch := range s.Batches {
		result.Batches[id] = batch
	}
	result.VerifySends = append([]int64{}, s.VerifySends...)
	result.TestSends = append([]int64{}, s.TestSends...)
	return result
}

// IsEmpty reports whether a document holds no settings, bindings or work.
func IsEmpty(s State) bool {
	return s.Settings == (Settings{}) && len(s.Emails) == 0 && len(s.Subscriptions) == 0 && len(s.Events) == 0 &&
		len(s.Batches) == 0 && s.DroppedEvents == 0 && s.LastDroppedAt == 0 && len(s.VerifySends) == 0 && len(s.TestSends) == 0
}

// HasOutstanding reports whether events or batches still await a final
// outcome. Offline migration refuses to move such work.
func (s State) HasOutstanding() bool {
	for _, event := range s.Events {
		if event.BatchID == "" {
			return true
		}
	}
	for _, batch := range s.Batches {
		if !batch.Terminal() {
			return true
		}
	}
	return false
}

// Encode validates and serialises a document.
func Encode(s State) ([]byte, error) {
	normalize(&s)
	if err := Validate(s); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	if len(encoded) > MaxStateBytes {
		return nil, ErrFull
	}
	return encoded, nil
}

// Decode parses and validates a persisted document.
func Decode(encoded []byte) (State, error) {
	if len(encoded) == 0 || len(encoded) > MaxStateBytes {
		return State{}, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var s State
	if err := decoder.Decode(&s); err != nil || decoder.More() {
		return State{}, ErrInvalid
	}
	normalize(&s)
	if err := Validate(s); err != nil {
		return State{}, err
	}
	return s, nil
}

func normalize(s *State) {
	if s.Emails == nil {
		s.Emails = map[int]Email{}
	}
	if s.Subscriptions == nil {
		s.Subscriptions = map[string]Subscription{}
	}
	if s.Events == nil {
		s.Events = map[string]Event{}
	}
	if s.Batches == nil {
		s.Batches = map[string]Batch{}
	}
	if s.VerifySends == nil {
		s.VerifySends = []int64{}
	}
	if s.TestSends == nil {
		s.TestSends = []int64{}
	}
}

func validID(id string) bool {
	if id == "" || len(id) > maxIDLength {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func validTime(t int64) bool { return t >= 0 && t < math.MaxInt64/2 }

func validCategory(c string) bool {
	if len(c) > maxCategoryLen {
		return false
	}
	for _, r := range c {
		if !(r >= 'a' && r <= 'z' || r == '-') {
			return false
		}
	}
	return true
}

// Validate checks structural invariants of a document.
func Validate(s State) error {
	if s.Format != FormatVersion || len(s.Emails) > MaxEmails || len(s.Subscriptions) > MaxSubscriptions ||
		len(s.Events) > MaxEvents || len(s.Batches) > MaxBatches || len(s.VerifySends) > maxLogEntries || len(s.TestSends) > maxLogEntries ||
		s.DroppedEvents < 0 || !validTime(s.LastDroppedAt) {
		return ErrInvalid
	}
	set := s.Settings
	if set.UpdatedBy < 0 || !validTime(set.UpdatedAt) || !validTime(set.LastTestAt) || !validTime(set.LastSuccessAt) ||
		!validTime(set.LastFailureAt) || !validCategory(set.LastFailureCategory) || len(set.VerifiedFingerprint) > 64 {
		return ErrInvalid
	}
	for userID, email := range s.Emails {
		if userID <= 0 || email.Version < 0 || !validTime(email.VerifiedAt) || !validTime(email.SendWindowStart) ||
			!validTime(email.LastSentAt) || email.SendCount < 0 || email.SendCount > maxLogEntries || !validLanguage(email.Language) {
			return ErrInvalid
		}
		if email.Address != "" {
			if normalized, err := NormalizeAddress(email.Address); err != nil || normalized != email.Address || email.VerifiedAt == 0 || email.Version == 0 {
				return ErrInvalid
			}
		}
		if p := email.Pending; p != nil {
			if normalized, err := NormalizeAddress(p.Address); err != nil || normalized != p.Address || !validLanguage(p.Language) ||
				len(p.CodeHash) != 64 || len(p.Salt) != 32 || !validTime(p.ExpiresAt) || p.Attempts < 0 || p.Attempts > CodeMaxAttempts {
				return ErrInvalid
			}
		}
	}
	for requestID, sub := range s.Subscriptions {
		if !validID(requestID) || sub.UserID <= 0 || !validTime(sub.EnabledAt) {
			return ErrInvalid
		}
	}
	for batchID, batch := range s.Batches {
		if !validID(batchID) || !validID(batch.RequestID) || batch.UserID <= 0 || batch.EmailVersion < 0 || batch.FileCount < 0 ||
			batch.FileCount > MaxEvents || batch.Attempts < 0 || batch.Attempts > 16 || !validCategory(batch.ErrorCategory) {
			return ErrInvalid
		}
		for _, t := range []int64{batch.FirstEventAt, batch.LastEventAt, batch.CreatedAt, batch.FirstAttemptAt, batch.LastAttemptAt, batch.NextAttemptAt, batch.LeaseUntil, batch.FinishedAt} {
			if !validTime(t) {
				return ErrInvalid
			}
		}
		switch batch.State {
		case BatchReady, BatchSending, BatchRetry, BatchSent, BatchFailed, BatchUnknown, BatchCancelled, BatchExpired:
		default:
			return ErrInvalid
		}
	}
	for fileID, event := range s.Events {
		if !validID(fileID) || !validID(event.RequestID) || event.UserID <= 0 || event.EmailVersion <= 0 || !validTime(event.CreatedAt) {
			return ErrInvalid
		}
		if event.BatchID != "" {
			batch, ok := s.Batches[event.BatchID]
			if !ok || batch.RequestID != event.RequestID {
				return ErrInvalid
			}
		}
	}
	for _, list := range [][]int64{s.VerifySends, s.TestSends} {
		for _, t := range list {
			if !validTime(t) {
				return ErrInvalid
			}
		}
	}
	return nil
}
