// Package notification implements upload email notifications: SMTP
// capability, address verification and instance settings. Addresses, codes,
// credentials and message bodies are never logged.
package notification

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/Activer007/SupaShare/internal/configuration"
	"github.com/Activer007/SupaShare/internal/configuration/database"
	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/notification/smtpmail"
)

var (
	// ErrUnavailable means email features cannot be used on this instance.
	ErrUnavailable = errors.New("email notifications are unavailable")
	// ErrDelivery means the mail server did not accept the message.
	ErrDelivery = errors.New("email could not be delivered")
	// ErrNoVerifiedEmail means the user has no confirmed address.
	ErrNoVerifiedEmail = errors.New("no verified email address")
)

// Capability values reported to administrators.
const (
	CapabilityUnconfigured = "unconfigured"
	CapabilityInvalid      = "invalid"
	CapabilityUnverified   = "unverified"
	CapabilityAvailable    = "available"
	CapabilityError        = "error"
)

const operationTimeout = smtpmail.TotalTimeout + 10*time.Second

var (
	configMutex  sync.Mutex
	configLoaded bool
	smtpConfig   smtpmail.Config
	smtpErr      error

	sender smtpmail.Sender = smtpmail.Client{}
	now                    = func() int64 { return time.Now().Unix() }
)

// currentConfig loads the SMTP settings once; the environment is immutable
// for the life of the process.
func currentConfig() (smtpmail.Config, error) {
	configMutex.Lock()
	defer configMutex.Unlock()
	if !configLoaded {
		smtpConfig, smtpErr = smtpmail.Load()
		configLoaded = true
		if smtpErr != nil && !errors.Is(smtpErr, smtpmail.ErrUnconfigured) {
			log.Printf("Email notifications disabled: %v", smtpErr)
		}
	}
	return smtpConfig, smtpErr
}

// SetForTesting replaces the SMTP configuration and sender.
func SetForTesting(config smtpmail.Config, err error, testSender smtpmail.Sender) {
	configMutex.Lock()
	defer configMutex.Unlock()
	smtpConfig, smtpErr, configLoaded = config, err, true
	if testSender != nil {
		sender = testSender
	}
}

// SetClockForTesting replaces the clock; nil restores the system clock.
func SetClockForTesting(clock func() int64) {
	if clock == nil {
		clock = func() int64 { return time.Now().Unix() }
	}
	now = clock
}

// accountsAvailable is false when authentication is disabled: such
// deployments cannot attribute addresses to distinguishable accounts.
func accountsAvailable() bool {
	return configuration.Get().Authentication.Method != models.AuthenticationDisabled
}

// Available reports whether verified addresses can receive mail.
func Available() bool {
	_, err := currentConfig()
	return err == nil && accountsAvailable()
}

func capability(state notifystate.State, config smtpmail.Config, err error) string {
	switch {
	case errors.Is(err, smtpmail.ErrUnconfigured):
		return CapabilityUnconfigured
	case err != nil:
		return CapabilityInvalid
	case state.Settings.LastFailureAt > state.Settings.LastSuccessAt:
		return CapabilityError
	case state.Settings.VerifiedFingerprint != config.Fingerprint():
		return CapabilityUnverified
	}
	return CapabilityAvailable
}

func generateCode() (string, []byte, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", nil, err
	}
	salt := make([]byte, 16)
	if _, err = rand.Read(salt); err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("%06d", value.Int64()), salt, nil
}

// deliver sends one message and records its non-sensitive outcome.
func deliver(ctx context.Context, config smtpmail.Config, message smtpmail.Message, test bool, purpose string) error {
	err := sender.Send(ctx, config, message)
	category := ""
	if err != nil {
		_, category = smtpmail.Classify(err)
		log.Printf("Notification %s mail failed: %s", purpose, category)
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = database.ApplyNotificationState(recordCtx, func(s *notifystate.State) (bool, error) {
		notifystate.RecordDelivery(s, config.Fingerprint(), err == nil, category, test, now())
		return true, nil
	})
	if err != nil {
		return ErrDelivery
	}
	return nil
}

// RequestVerification stores a pending address and mails a code to it.
func RequestVerification(ctx context.Context, user models.User, address, language string) error {
	config, err := currentConfig()
	if err != nil || !accountsAvailable() || user.Id <= 0 {
		return ErrUnavailable
	}
	normalized, err := notifystate.NormalizeAddress(address)
	if err != nil {
		return notifystate.ErrInvalid
	}
	language = notifystate.NormalizeLanguage(language)
	code, salt, err := generateCode()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	timestamp := now()
	err = database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		return true, notifystate.BeginVerification(s, user.Id, normalized, language, code, salt, timestamp)
	})
	if err != nil {
		return err
	}
	if err = deliver(ctx, config, verificationMail(normalized, language, code), false, "verification"); err != nil {
		hash := notifystate.HashCode(salt, user.Id, normalized, code)
		abortCtx, abortCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer abortCancel()
		_ = database.ApplyNotificationState(abortCtx, func(s *notifystate.State) (bool, error) {
			return notifystate.AbortVerification(s, user.Id, hash), nil
		})
		return err
	}
	return nil
}

// ConfirmVerification checks a code and activates the pending address.
func ConfirmVerification(ctx context.Context, user models.User, code string) error {
	if !accountsAvailable() || user.Id <= 0 {
		return ErrUnavailable
	}
	code = strings.TrimSpace(code)
	timestamp := now()
	var outcome error
	err := database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		changed, result := notifystate.CompleteVerification(s, user.Id, code, timestamp)
		outcome = result
		return changed, nil
	})
	if err != nil {
		return err
	}
	return outcome
}

// CancelVerification discards the user's pending address.
func CancelVerification(ctx context.Context, user models.User) error {
	return database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		return notifystate.CancelVerification(s, user.Id), nil
	})
}

// RemoveEmail unbinds the user's address and cancels unsent notifications.
func RemoveEmail(ctx context.Context, user models.User) error {
	return database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		return notifystate.RemoveEmail(s, user.Id), nil
	})
}

// SetLanguage changes the mail language of the user's verified address.
func SetLanguage(ctx context.Context, user models.User, language string) error {
	if language != "" && notifystate.NormalizeLanguage(language) == "" {
		return notifystate.ErrInvalid
	}
	return database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		return notifystate.SetLanguage(s, user.Id, language)
	})
}

// UserView is the caller's own notification status. Addresses are masked.
type UserView struct {
	Available        bool   `json:"available"`
	GlobalEnabled    bool   `json:"globalEnabled"`
	Email            string `json:"email"`
	Verified         bool   `json:"verified"`
	Language         string `json:"language"`
	Pending          string `json:"pending"`
	PendingExpiresAt int64  `json:"pendingExpiresAt"`
	ResendAfter      int64  `json:"resendAfter"`
}

// GetUserView returns the caller's status.
func GetUserView(ctx context.Context, user models.User) (UserView, error) {
	state, err := database.ReadNotificationState(ctx)
	if err != nil {
		return UserView{}, err
	}
	view := UserView{Available: Available(), GlobalEnabled: state.Settings.Enabled}
	if email, ok := state.Emails[user.Id]; ok {
		if email.Verified() {
			view.Email, view.Verified, view.Language = notifystate.MaskAddress(email.Address), true, email.Language
		}
		if email.Pending != nil && email.Pending.ExpiresAt >= now() {
			view.Pending, view.PendingExpiresAt = notifystate.MaskAddress(email.Pending.Address), email.Pending.ExpiresAt
		}
		if email.LastSentAt > 0 {
			view.ResendAfter = email.LastSentAt + notifystate.CodeResendInterval
		}
	}
	return view, nil
}

// AdminView contains instance diagnostics. It never includes credentials.
type AdminView struct {
	Capability          string `json:"capability"`
	ConfigProblem       string `json:"configProblem"`
	Server              string `json:"server"`
	Security            string `json:"security"`
	From                string `json:"from"`
	Authenticated       bool   `json:"authenticated"`
	Enabled             bool   `json:"enabled"`
	ShowRequestName     bool   `json:"showRequestName"`
	UpdatedAt           int64  `json:"updatedAt"`
	LastTestAt          int64  `json:"lastTestAt"`
	LastTestOK          bool   `json:"lastTestOk"`
	LastSuccessAt       int64  `json:"lastSuccessAt"`
	LastFailureAt       int64  `json:"lastFailureAt"`
	LastFailureCategory string `json:"lastFailureCategory"`
	DroppedEvents       int64  `json:"droppedEvents"`
	AccountsAvailable   bool   `json:"accountsAvailable"`
	AdminEmailVerified  bool   `json:"adminEmailVerified"`
}

// GetAdminView returns the instance diagnostics for an administrator.
func GetAdminView(ctx context.Context, admin models.User) (AdminView, error) {
	state, err := database.ReadNotificationState(ctx)
	if err != nil {
		return AdminView{}, err
	}
	config, configErr := currentConfig()
	set := state.Settings
	view := AdminView{Capability: capability(state, config, configErr), Enabled: set.Enabled, ShowRequestName: set.ShowRequestName,
		UpdatedAt: set.UpdatedAt, LastTestAt: set.LastTestAt, LastTestOK: set.LastTestOK, LastSuccessAt: set.LastSuccessAt,
		LastFailureAt: set.LastFailureAt, LastFailureCategory: set.LastFailureCategory, DroppedEvents: state.DroppedEvents,
		AccountsAvailable: accountsAvailable(), AdminEmailVerified: state.Emails[admin.Id].Verified()}
	if configErr == nil {
		view.Server, view.Security, view.From, view.Authenticated = config.Address(), config.Security, config.FromAddress, config.Username != ""
	} else if !errors.Is(configErr, smtpmail.ErrUnconfigured) {
		view.ConfigProblem = strings.TrimPrefix(configErr.Error(), smtpmail.ErrInvalidConfig.Error()+": ")
	}
	return view, nil
}

// UpdateSettings changes the instance switches.
func UpdateSettings(ctx context.Context, admin models.User, enabled, showRequestName bool) error {
	// Enabling requires a usable SMTP configuration; disabling is always allowed.
	if !admin.IsAdmin() || (enabled && !Available()) {
		return ErrUnavailable
	}
	timestamp := now()
	return database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		return notifystate.UpdateSettings(s, enabled, showRequestName, admin.Id, timestamp), nil
	})
}

// SendTest mails a test message to the administrator's own verified address.
func SendTest(ctx context.Context, admin models.User) error {
	config, err := currentConfig()
	if err != nil || !admin.IsAdmin() || !accountsAvailable() {
		return ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	timestamp := now()
	var email notifystate.Email
	err = database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		email = s.Emails[admin.Id]
		if !email.Verified() {
			return false, ErrNoVerifiedEmail
		}
		return true, notifystate.ReserveTest(s, timestamp)
	})
	if err != nil {
		return err
	}
	return deliver(ctx, config, testMail(email.Address, email.Language), true, "test")
}
