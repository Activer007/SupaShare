//go:build test

package database

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
)

func TestNotificationMigrationCopiesSettingsAndBindings(t *testing.T) {
	for _, kind := range []int{0, 1} {
		source, target := deliveryConfig(t, kind), deliveryConfig(t, 1-kind)
		p := deliveryOpen(t, source)
		p.SaveUser(models.User{Id: 1, Name: "owner@example.test", UserLevel: models.UserLevelSuperAdmin}, false)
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

func TestNotificationMigrationDropsDeletedAccounts(t *testing.T) {
	source, target := deliveryConfig(t, 0), deliveryConfig(t, 1)
	p := deliveryOpen(t, source)
	p.SaveUser(models.User{Id: 1, Name: "kept@example.test", UserLevel: models.UserLevelSuperAdmin}, false)
	err := p.ApplyNotificationState(context.Background(), func(s *notifystate.State) (bool, error) {
		s.Emails[1] = notifystate.Email{Address: "kept@example.com", Version: 1, VerifiedAt: 5}
		s.Emails[2] = notifystate.Email{Address: "deleted@example.com", Version: 1, VerifiedAt: 5}
		s.Subscriptions["request2"] = notifystate.Subscription{UserID: 2}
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
	defer q.Close()
	state, err := q.ReadNotificationState(context.Background())
	if _, deleted := state.Emails[2]; err != nil || deleted || len(state.Subscriptions) != 0 || state.Emails[1].Address != "kept@example.com" {
		t.Fatal("binding of a deleted account migrated", state, err)
	}
}
