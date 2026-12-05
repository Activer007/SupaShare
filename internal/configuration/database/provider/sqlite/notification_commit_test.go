//go:build test

package sqlite

import (
	"context"
	"testing"

	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
)

func subscribeForCommit(t *testing.T, db DatabaseProvider, enabled bool) {
	t.Helper()
	err := db.ApplyNotificationState(context.Background(), func(s *notifystate.State) (bool, error) {
		s.Settings.Enabled = enabled
		s.Emails[1] = notifystate.Email{Address: "owner@example.com", Version: 3, VerifiedAt: 10}
		s.Subscriptions["request"] = notifystate.Subscription{UserID: 1, EnabledAt: 10}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNotificationEventRecordedAtomicallyOnCommit(t *testing.T) {
	db, change, _ := sec030RequestPolicyFixture(t, uploadquota.Commit)
	subscribeForCommit(t, db, true)
	if _, err := db.ApplyUploadQuota(context.Background(), change); err != nil {
		t.Fatal(err)
	}
	state, err := db.ReadNotificationState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	event, ok := state.Events["request-file"]
	if !ok || event.RequestID != "request" || event.UserID != 1 || event.EmailVersion != 3 || event.CreatedAt != change.Now || len(state.Events) != 1 {
		t.Fatal(state.Events)
	}
	// A replayed commit is idempotent and records no second event.
	if _, err := db.ApplyUploadQuota(context.Background(), change); err != nil {
		t.Fatal(err)
	}
	if state, _ = db.ReadNotificationState(context.Background()); len(state.Events) != 1 {
		t.Fatal("replayed commit duplicated the event", state.Events)
	}
}

func TestNotificationEventSkippedWhenDisabled(t *testing.T) {
	db, change, _ := sec030RequestPolicyFixture(t, uploadquota.Commit)
	subscribeForCommit(t, db, false)
	if _, err := db.ApplyUploadQuota(context.Background(), change); err != nil {
		t.Fatal(err)
	}
	if state, _ := db.ReadNotificationState(context.Background()); len(state.Events) != 0 {
		t.Fatal("disabled instance recorded an event")
	}
}

func TestNotificationCapacityNeverFailsCommit(t *testing.T) {
	db, change, _ := sec030RequestPolicyFixture(t, uploadquota.Commit)
	subscribeForCommit(t, db, true)
	err := db.ApplyNotificationState(context.Background(), func(s *notifystate.State) (bool, error) {
		for i := 0; len(s.Events) < notifystate.MaxEvents; i++ {
			s.Events["filler"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676))] = notifystate.Event{RequestID: "other", UserID: 1, EmailVersion: 3, CreatedAt: 1}
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ApplyUploadQuota(context.Background(), change); err != nil {
		t.Fatal("full notification queue failed the upload", err)
	}
	state, _ := db.ReadNotificationState(context.Background())
	if _, ok := state.Events["request-file"]; ok || state.DroppedEvents != 1 {
		t.Fatal("dropped event not counted", state.DroppedEvents)
	}
	if _, ok := db.GetMetaDataById("request-file"); !ok {
		t.Fatal("upload metadata missing")
	}
}
