package redis

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
	"github.com/alicebob/miniredis/v2"
)

func notificationProvider(t *testing.T, server *miniredis.Miniredis) DatabaseProvider {
	t.Helper()
	p, err := New(models.DbConnection{HostUrl: server.Addr(), RedisPrefix: "notify_"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestRedisNotificationStateLifecycle(t *testing.T) {
	server := miniredis.RunT(t)
	a := notificationProvider(t, server)
	b := notificationProvider(t, server)
	ctx := context.Background()
	if state, err := a.ReadNotificationState(ctx); err != nil || !notifystate.IsEmpty(state) {
		t.Fatal(state, err)
	}
	if a.GetDbVersion() != 17 {
		t.Fatal(a.GetDbVersion())
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := a
			if i%2 == 1 {
				p = b
			}
			if err := p.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
				s.DroppedEvents++
				return true, nil
			}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	state, err := b.ReadNotificationState(ctx)
	if err != nil || state.DroppedEvents != 20 {
		t.Fatal(state.DroppedEvents, err)
	}
	if err := a.CheckEmptyForMigration(ctx); !errors.Is(err, uploadquota.ErrConflict) {
		t.Fatal("non-empty notification state accepted as migration target", err)
	}
}

func TestRedisNotificationStateUpgradeAndImport(t *testing.T) {
	server := miniredis.RunT(t)
	p := notificationProvider(t, server)
	ctx := context.Background()
	server.Del("notify_" + keyNotificationState)
	server.Del("notify_" + keyNotificationVersion)
	if _, err := p.ReadNotificationState(ctx); !errors.Is(err, uploadquota.ErrNotFound) {
		t.Fatal(err)
	}
	p.SetDbVersion(16)
	p.Upgrade(16)
	p.SetDbVersion(DatabaseSchemeVersion)
	if state, err := p.ReadNotificationState(ctx); err != nil || !notifystate.IsEmpty(state) {
		t.Fatal(state, err)
	}
	if err := p.CheckEmptyForMigration(ctx); err != nil {
		t.Fatal(err)
	}
	imported := notifystate.Empty()
	imported.Settings.ShowRequestName = true
	if err := p.ImportNotificationState(ctx, imported); err != nil {
		t.Fatal(err)
	}
	if err := p.ImportNotificationState(ctx, imported); !errors.Is(err, uploadquota.ErrConflict) {
		t.Fatal(err)
	}
	if err := server.Set("notify_"+keyNotificationState, `{"format":9}`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ReadNotificationState(ctx); !errors.Is(err, notifystate.ErrInvalid) {
		t.Fatal(err)
	}
}
