//go:build test

package database

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
)

func TestNotificationMigrationCopiesSettingsAndBindings(t *testing.T) {
	for _, kind := range []int{0, 1} {
		source, target := deliveryConfig(t, kind), deliveryConfig(t, 1-kind)
		p := deliveryOpen(t, source)
		err := p.ApplyNotificationState(context.Background(), func(s *notifystate.State) (bool, error) {
			notifystate.UpdateSettings(s, true, true, 1, 100)
			s.Emails[1] = notifystate.Email{Address: "owner@example.com", Version: 2, VerifiedAt: 50}
			s.Subscriptions["request1"] = notifystate.Subscription{UserID: 1, EnabledAt: 60}
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		p.Close()
		if err := MigrateChecked(t.Context(), source, target); err != nil {
			t.Fatal(err)
		}
		q := deliveryOpen(t, target)
		state, err := q.ReadNotificationState(context.Background())
		if err != nil || !state.Settings.Enabled || state.Emails[1].Address != "owner@example.com" || state.Emails[1].Version != 2 ||
			state.Subscriptions["request1"].UserID != 1 {
			t.Fatal("migration lost notification state", state, err)
		}
		q.Close()
	}
}

func TestNotificationMigrationRejectsPendingWork(t *testing.T) {
	source, target := deliveryConfig(t, 0), deliveryConfig(t, 1)
	p := deliveryOpen(t, source)
	err := p.ApplyNotificationState(context.Background(), func(s *notifystate.State) (bool, error) {
		s.Events["file1"] = notifystate.Event{RequestID: "request1", UserID: 1, EmailVersion: 1, CreatedAt: 10}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
	if err := MigrateChecked(t.Context(), source, target); !errors.Is(err, uploadquota.ErrConflict) {
		t.Fatal("pending notification work migrated", err)
	}
}

func TestNotificationMigrationFromLegacySchema(t *testing.T) {
	source, target := deliveryConfig(t, 0), deliveryConfig(t, 1)
	p := deliveryOpen(t, source)
	p.SetDbVersion(24)
	p.Close()
	conn, err := sql.Open("sqlite", source.HostUrl)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec("DROP TABLE NotificationState"); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if err := MigrateChecked(t.Context(), source, target); err != nil {
		t.Fatal("legacy schema without notification state rejected", err)
	}
}
