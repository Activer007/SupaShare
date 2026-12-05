package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
)

func notificationProviders(t *testing.T) (DatabaseProvider, DatabaseProvider) {
	t.Helper()
	cfg := models.DbConnection{HostUrl: filepath.Join(t.TempDir(), "notify.sqlite")}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

func TestNotificationStateNewDatabaseIsEmpty(t *testing.T) {
	p, _ := notificationProviders(t)
	state, err := p.ReadNotificationState(context.Background())
	if err != nil || !notifystate.IsEmpty(state) || state.Settings.Enabled {
		t.Fatal(state, err)
	}
	if p.GetDbVersion() != 25 {
		t.Fatal(p.GetDbVersion())
	}
}

func TestNotificationStateConcurrentApply(t *testing.T) {
	a, b := notificationProviders(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := a
			if i%2 == 1 {
				p = b
			}
			err := p.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
				s.DroppedEvents++
				return true, nil
			})
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	state, err := a.ReadNotificationState(ctx)
	if err != nil || state.DroppedEvents != 20 {
		t.Fatal(state.DroppedEvents, err)
	}
	// A failed mutation never persists partial changes.
	failure := errors.New("rejected")
	err = a.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		s.DroppedEvents = 1000
		return true, failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if state, _ = a.ReadNotificationState(ctx); state.DroppedEvents != 20 {
		t.Fatal("rejected mutation persisted")
	}
}

func TestNotificationStateUpgradeAndMigrationChecks(t *testing.T) {
	p, _ := notificationProviders(t)
	ctx := context.Background()
	if err := p.rawSqlite("DROP TABLE NotificationState"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ReadNotificationState(ctx); !errors.Is(err, uploadquota.ErrNotFound) {
		t.Fatal(err)
	}
	p.SetDbVersion(24)
	p.Upgrade(24)
	p.SetDbVersion(DatabaseSchemeVersion)
	if state, err := p.ReadNotificationState(ctx); err != nil || !notifystate.IsEmpty(state) {
		t.Fatal(state, err)
	}
	if err := p.CheckEmptyForMigration(ctx); err != nil {
		t.Fatal(err)
	}
	imported := notifystate.Empty()
	imported.Settings.Enabled = true
	imported.Subscriptions["request1"] = notifystate.Subscription{UserID: 1, EnabledAt: 10}
	if err := p.ImportNotificationState(ctx, imported); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckEmptyForMigration(ctx); !errors.Is(err, uploadquota.ErrConflict) {
		t.Fatal("non-empty notification state accepted as migration target", err)
	}
	if err := p.ImportNotificationState(ctx, imported); !errors.Is(err, uploadquota.ErrConflict) {
		t.Fatal("import overwrote existing state", err)
	}
	outstanding := notifystate.Empty()
	outstanding.Events["file1"] = notifystate.Event{RequestID: "request1", UserID: 1, EmailVersion: 1, CreatedAt: 1}
	if err := p.ImportNotificationState(ctx, outstanding); !errors.Is(err, uploadquota.ErrConflict) {
		t.Fatal("outstanding work imported", err)
	}
}

func TestNotificationStateRejectsCorruptDocument(t *testing.T) {
	p, _ := notificationProviders(t)
	if _, err := p.sqliteDb.Exec("UPDATE NotificationState SET State = ? WHERE Id = 1", []byte(`{"format":1,"emails":{"1":{"address":"bad"}}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ReadNotificationState(context.Background()); !errors.Is(err, notifystate.ErrInvalid) {
		t.Fatal(err)
	}
}
