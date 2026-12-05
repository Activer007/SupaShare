package notifystate

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"strconv"
	"strings"
)

// Verification and test mail limits.
const (
	CodeLength         = 6
	CodeLifetime       = 15 * 60
	CodeMaxAttempts    = 5
	CodeResendInterval = 60
	CodeUserHourly     = 5
	CodeInstanceHourly = 50
	TestInterval       = 60
	TestHourly         = 5
	MaxAddressLength   = 254
	hour               = 3600
)

// ErrUnchanged reports that the requested address is already verified.
var ErrUnchanged = errors.New("notification address unchanged")

// Supported mail languages. An empty language selects the instance default.
const (
	LanguageEnglish = "en"
	LanguageChinese = "zh-CN"
)

func validLanguage(language string) bool {
	return language == "" || language == LanguageEnglish || language == LanguageChinese
}

// NormalizeLanguage returns a supported language or the empty default.
func NormalizeLanguage(language string) string {
	if language == LanguageEnglish || language == LanguageChinese {
		return language
	}
	return ""
}

// NormalizeAddress accepts exactly one bare ASCII address and returns it with a
// lower-case domain. Display names, comments, quoting and control characters
// are rejected, so the result is safe to place in a mail header.
func NormalizeAddress(raw string) (string, error) {
	address := strings.TrimSpace(raw)
	if address == "" || len(address) > MaxAddressLength {
		return "", ErrInvalid
	}
	for i := 0; i < len(address); i++ {
		c := address[i]
		if c < 0x21 || c > 0x7e || strings.IndexByte("\"(),:;<>[\\]", c) >= 0 {
			return "", ErrInvalid
		}
	}
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Name != "" || parsed.Address != address {
		return "", ErrInvalid
	}
	at := strings.LastIndexByte(address, '@')
	if at <= 0 || at != strings.IndexByte(address, '@') || at == len(address)-1 || at > 64 {
		return "", ErrInvalid
	}
	domain := strings.ToLower(address[at+1:])
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", ErrInvalid
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", ErrInvalid
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", ErrInvalid
			}
		}
	}
	return address[:at+1] + domain, nil
}

// MaskAddress hides most of the local part for display.
func MaskAddress(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at <= 0 {
		return ""
	}
	return address[:1] + "***" + address[at:]
}

// HashCode derives the stored verifier of a code bound to a user and address.
func HashCode(salt []byte, userID int, address, code string) string {
	mac := hmac.New(sha256.New, salt)
	mac.Write([]byte(strconv.Itoa(userID) + "\x00" + address + "\x00" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

func validCode(code string) bool {
	if len(code) != CodeLength {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}

func recent(list []int64, now, window int64) []int64 {
	result := make([]int64, 0, len(list))
	for _, t := range list {
		if t <= now && now-t < window {
			result = append(result, t)
		}
	}
	return result
}

// BeginVerification stores a pending address with a fresh code. The caller
// generates the code and salt outside the mutation so a retry is identical.
func BeginVerification(s *State, userID int, rawAddress, language, code string, salt []byte, now int64) error {
	address, err := NormalizeAddress(rawAddress)
	if err != nil || userID <= 0 || now <= 0 || !validCode(code) || len(salt) != 16 {
		return ErrInvalid
	}
	language = NormalizeLanguage(language)
	email, exists := s.Emails[userID]
	if !exists && len(s.Emails) >= MaxEmails {
		return ErrFull
	}
	if email.Verified() && email.Address == address {
		return ErrUnchanged
	}
	if email.LastSentAt > 0 && now-email.LastSentAt < CodeResendInterval {
		return ErrRateLimited
	}
	if now-email.SendWindowStart >= hour {
		email.SendWindowStart, email.SendCount = now, 0
	}
	if email.SendCount >= CodeUserHourly {
		return ErrRateLimited
	}
	instance := recent(s.VerifySends, now, hour)
	if len(instance) >= CodeInstanceHourly {
		return ErrRateLimited
	}
	email.SendCount++
	email.LastSentAt = now
	email.Pending = &PendingEmail{
		Address:   address,
		Language:  language,
		CodeHash:  HashCode(salt, userID, address, code),
		Salt:      hex.EncodeToString(salt),
		ExpiresAt: now + CodeLifetime,
	}
	s.Emails[userID] = email
	s.VerifySends = append(instance, now)
	return nil
}

// AbortVerification discards a pending code that could not be delivered. Rate
// counters are kept so failed deliveries cannot be used to bypass limits.
func AbortVerification(s *State, userID int, codeHash string) bool {
	email, ok := s.Emails[userID]
	if !ok || email.Pending == nil || email.Pending.CodeHash != codeHash {
		return false
	}
	email.Pending = nil
	s.Emails[userID] = email
	return true
}

// CancelVerification discards a pending code on the user's request.
func CancelVerification(s *State, userID int) bool {
	email, ok := s.Emails[userID]
	if !ok || email.Pending == nil {
		return false
	}
	email.Pending = nil
	s.Emails[userID] = email
	return true
}

// CompleteVerification checks a code. It returns whether the document changed
// and the outcome; failed attempts change the document and must be persisted.
func CompleteVerification(s *State, userID int, code string, now int64) (bool, error) {
	email, ok := s.Emails[userID]
	if !ok || email.Pending == nil {
		return false, ErrNotFound
	}
	pending := *email.Pending
	if now > pending.ExpiresAt || pending.Attempts >= CodeMaxAttempts {
		email.Pending = nil
		s.Emails[userID] = email
		return true, ErrCodeExpired
	}
	salt, err := hex.DecodeString(pending.Salt)
	if err != nil {
		return false, ErrInvalid
	}
	expected, _ := hex.DecodeString(pending.CodeHash)
	actual, _ := hex.DecodeString(HashCode(salt, userID, pending.Address, code))
	if !validCode(code) || !hmac.Equal(expected, actual) {
		pending.Attempts++
		email.Pending = &pending
		if pending.Attempts >= CodeMaxAttempts {
			email.Pending = nil
		}
		s.Emails[userID] = email
		return true, ErrCodeInvalid
	}
	cancelUserWork(s, userID)
	email.Address, email.Language, email.VerifiedAt = pending.Address, pending.Language, now
	email.Version++
	email.Pending = nil
	s.Emails[userID] = email
	return true, nil
}

// RemoveEmail unbinds the address and cancels all unsent notifications for it.
func RemoveEmail(s *State, userID int) bool {
	email, ok := s.Emails[userID]
	if !ok || (email.Address == "" && email.Pending == nil) {
		return false
	}
	if email.Address != "" {
		email.Address, email.VerifiedAt = "", 0
		email.Version++
	}
	email.Pending = nil
	s.Emails[userID] = email
	cancelUserWork(s, userID)
	return true
}

// SetLanguage changes the mail language of a verified address.
func SetLanguage(s *State, userID int, language string) (bool, error) {
	email, ok := s.Emails[userID]
	if !ok || !email.Verified() {
		return false, ErrNotFound
	}
	if !validLanguage(language) {
		return false, ErrInvalid
	}
	if email.Language == language {
		return false, nil
	}
	email.Language = language
	s.Emails[userID] = email
	return true, nil
}

// DeleteUser forgets a deleted account: its binding, its subscriptions and
// its unsent notifications. A later account reusing the ID starts unbound.
func DeleteUser(s *State, userID int) bool {
	_, bound := s.Emails[userID]
	changed := bound
	for requestID, sub := range s.Subscriptions {
		if sub.UserID == userID {
			delete(s.Subscriptions, requestID)
			changed = true
		}
	}
	for _, event := range s.Events {
		changed = changed || (event.UserID == userID && event.BatchID == "")
	}
	for _, batch := range s.Batches {
		changed = changed || (batch.UserID == userID && (batch.State == BatchReady || batch.State == BatchRetry))
	}
	cancelUserWork(s, userID)
	delete(s.Emails, userID)
	return changed
}

// ForgetMissingUsers keeps only bindings and subscriptions of existing
// accounts, for example before an offline migration that does not preserve
// user ID sequences.
func ForgetMissingUsers(s *State, existing map[int]bool) bool {
	changed := false
	for userID := range s.Emails {
		if !existing[userID] {
			changed = DeleteUser(s, userID) || changed
		}
	}
	for _, sub := range s.Subscriptions {
		if !existing[sub.UserID] {
			changed = DeleteUser(s, sub.UserID) || changed
		}
	}
	return changed
}

// cancelUserWork drops unbatched events and cancels batches that have not
// been handed to SMTP. A batch already being sent cannot be recalled.
func cancelUserWork(s *State, userID int) {
	cancelWork(s, func(requestID string, owner int) bool { return owner == userID })
}

func cancelWork(s *State, match func(requestID string, owner int) bool) {
	for fileID, event := range s.Events {
		if event.BatchID == "" && match(event.RequestID, event.UserID) {
			delete(s.Events, fileID)
		}
	}
	for id, batch := range s.Batches {
		if (batch.State == BatchReady || batch.State == BatchRetry) && match(batch.RequestID, batch.UserID) {
			batch.State, batch.NextAttemptAt, batch.ErrorCategory = BatchCancelled, 0, "cancelled"
			s.Batches[id] = batch
		}
	}
}
