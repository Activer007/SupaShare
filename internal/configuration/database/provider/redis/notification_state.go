package redis

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"time"

	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
	redigo "github.com/gomodule/redigo/redis"
)

const (
	keyNotificationState   = "notify:state"
	keyNotificationVersion = "notify:version"
	notificationAttempts   = 64
)

func (p DatabaseProvider) initNotificationState() error {
	encoded, err := notifystate.Encode(notifystate.Empty())
	if err != nil {
		return err
	}
	conn := p.pool.Get()
	defer conn.Close()
	if _, err = conn.Do("MULTI"); err != nil {
		return err
	}
	if _, err = conn.Do("SETNX", p.dbPrefix+keyNotificationVersion, 1); err != nil {
		_, _ = conn.Do("DISCARD")
		return err
	}
	if _, err = conn.Do("SETNX", p.dbPrefix+keyNotificationState, encoded); err != nil {
		_, _ = conn.Do("DISCARD")
		return err
	}
	reply, err := conn.Do("EXEC")
	if err != nil {
		return err
	}
	if err = checkQuotaExec(reply, 2); err != nil {
		return err
	}
	_, err = p.readNotificationState(context.Background(), conn)
	return err
}

func (p DatabaseProvider) readNotificationState(ctx context.Context, conn redigo.Conn) (notifystate.State, error) {
	version, err := redigo.Int(redigo.DoContext(conn, ctx, "GET", p.dbPrefix+keyNotificationVersion))
	if errors.Is(err, redigo.ErrNil) {
		exists, readErr := redigo.Bool(redigo.DoContext(conn, ctx, "EXISTS", p.dbPrefix+keyNotificationState))
		if readErr != nil {
			return notifystate.State{}, readErr
		}
		if exists {
			return notifystate.State{}, uploadquota.ErrSchema
		}
		return notifystate.State{}, errors.Join(uploadquota.ErrSchema, uploadquota.ErrNotFound)
	}
	if err != nil {
		return notifystate.State{}, err
	}
	if version != 1 {
		return notifystate.State{}, uploadquota.ErrSchema
	}
	kind, err := redigo.String(redigo.DoContext(conn, ctx, "TYPE", p.dbPrefix+keyNotificationState))
	if err != nil {
		return notifystate.State{}, err
	}
	if kind != "string" {
		return notifystate.State{}, uploadquota.ErrSchema
	}
	length, err := redigo.Int(redigo.DoContext(conn, ctx, "STRLEN", p.dbPrefix+keyNotificationState))
	if err != nil {
		return notifystate.State{}, err
	}
	if length <= 0 || length > notifystate.MaxStateBytes {
		return notifystate.State{}, notifystate.ErrInvalid
	}
	encoded, err := redigo.Bytes(redigo.DoContext(conn, ctx, "GET", p.dbPrefix+keyNotificationState))
	if err != nil {
		return notifystate.State{}, err
	}
	return notifystate.Decode(encoded)
}

func (p DatabaseProvider) notificationConnection(ctx context.Context) (redigo.Conn, error) {
	if ctx == nil {
		return nil, uploadquota.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.pool == nil {
		return nil, uploadquota.ErrSchema
	}
	return p.pool.GetContext(ctx)
}

// ReadNotificationState returns the persisted notification document.
func (p DatabaseProvider) ReadNotificationState(ctx context.Context) (notifystate.State, error) {
	conn, err := p.notificationConnection(ctx)
	if err != nil {
		return notifystate.State{}, err
	}
	defer conn.Close()
	return p.readNotificationState(ctx, conn)
}

// ApplyNotificationState runs mutate under WATCH and retries on contention.
// mutate must be free of side effects because it may run more than once.
func (p DatabaseProvider) ApplyNotificationState(ctx context.Context, mutate func(*notifystate.State) (bool, error)) error {
	if mutate == nil {
		return uploadquota.ErrInvalid
	}
	for attempt := 0; attempt < notificationAttempts; attempt++ {
		retry, err := p.notificationAttempt(ctx, mutate)
		if err != nil || !retry {
			return err
		}
		timer := time.NewTimer(time.Duration(1+rand.IntN(10)) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return uploadquota.ErrRetry
}

func (p DatabaseProvider) notificationAttempt(ctx context.Context, mutate func(*notifystate.State) (bool, error)) (bool, error) {
	conn, err := p.notificationConnection(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	multi := false
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		command := "UNWATCH"
		if multi {
			command = "DISCARD"
		}
		_, _ = redigo.DoContext(conn, cleanup, command)
	}()
	if _, err = redigo.DoContext(conn, ctx, "WATCH", p.dbPrefix+keyNotificationState, p.dbPrefix+keyNotificationVersion); err != nil {
		return false, err
	}
	state, err := p.readNotificationState(ctx, conn)
	if err != nil {
		return false, err
	}
	changed, err := mutate(&state)
	if err != nil || !changed {
		return false, err
	}
	encoded, err := notifystate.Encode(state)
	if err != nil {
		return false, err
	}
	if _, err = redigo.DoContext(conn, ctx, "MULTI"); err != nil {
		return false, err
	}
	multi = true
	if _, err = redigo.DoContext(conn, ctx, "SET", p.dbPrefix+keyNotificationState, encoded); err != nil {
		return false, err
	}
	reply, err := redigo.DoContext(conn, ctx, "EXEC")
	if err != nil {
		return false, err
	}
	multi = false
	if reply == nil {
		return true, nil
	}
	return false, checkQuotaExec(reply, 1)
}

// prepareNotificationEvent WATCHes the notification document and returns its
// replacement including the upload event, or nil when nothing is recorded.
// Notification problems never fail the upload commit.
func (p DatabaseProvider) prepareNotificationEvent(ctx context.Context, conn redigo.Conn, file models.File, now int64) []byte {
	if _, err := redigo.DoContext(conn, ctx, "WATCH", p.dbPrefix+keyNotificationState, p.dbPrefix+keyNotificationVersion); err != nil {
		log.Print("Upload notification state unavailable; event skipped")
		return nil
	}
	state, err := p.readNotificationState(ctx, conn)
	if err != nil {
		log.Print("Upload notification state unavailable; event skipped")
		return nil
	}
	encoded, changed := notifystate.ApplyUploadEvent(state, file.Id, file.UploadRequestId, file.UserId, now)
	if !changed {
		return nil
	}
	return encoded
}

// ImportNotificationState copies an offline document into an empty destination.
func (p DatabaseProvider) ImportNotificationState(ctx context.Context, state notifystate.State) error {
	if state.HasOutstanding() {
		return uploadquota.ErrConflict
	}
	if _, err := notifystate.Encode(state); err != nil {
		return err
	}
	return p.ApplyNotificationState(ctx, func(current *notifystate.State) (bool, error) {
		if !notifystate.IsEmpty(*current) {
			return false, uploadquota.ErrConflict
		}
		*current = state.Clone()
		return true, nil
	})
}
