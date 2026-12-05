package notification

import (
	"testing"

	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/notification/smtpmail"
)

func TestCapability(t *testing.T) {
	config, err := smtpmail.NewConfig("smtp.example.com", 0, "", "", "", "noreply@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	state := notifystate.Empty()
	if got := capability(state, smtpmail.Config{}, smtpmail.ErrUnconfigured); got != CapabilityUnconfigured {
		t.Fatal(got)
	}
	if got := capability(state, smtpmail.Config{}, smtpmail.ErrInvalidConfig); got != CapabilityInvalid {
		t.Fatal(got)
	}
	if got := capability(state, config, nil); got != CapabilityUnverified {
		t.Fatal(got)
	}
	notifystate.RecordDelivery(&state, config.Fingerprint(), true, "", true, 10)
	if got := capability(state, config, nil); got != CapabilityAvailable {
		t.Fatal(got)
	}
	notifystate.RecordDelivery(&state, config.Fingerprint(), false, "connect-timeout", false, 20)
	if got := capability(state, config, nil); got != CapabilityError {
		t.Fatal(got)
	}
	notifystate.RecordDelivery(&state, config.Fingerprint(), true, "", false, 30)
	changed, _ := smtpmail.NewConfig("smtp2.example.com", 0, "", "", "", "noreply@example.com", false)
	if got := capability(state, changed, nil); got != CapabilityUnverified {
		t.Fatal("changed configuration still reported verified", got)
	}
}

func TestGenerateCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		code, salt, err := generateCode()
		if err != nil || len(code) != notifystate.CodeLength || len(salt) != 16 {
			t.Fatal(code, err)
		}
		seen[code] = true
	}
	if len(seen) < 15 {
		t.Fatal("codes are not random")
	}
}
