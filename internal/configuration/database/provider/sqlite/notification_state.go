package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strings"

	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
)

func (p DatabaseProvider) initNotificationState() error {
	encoded, err := notifystate.Encode(notifystate.Empty())
	if err != nil {
		return err
	}
	if err = p.rawSqlite(`CREATE TABLE IF NOT EXISTS NotificationState (
		Id INTEGER NOT NULL PRIMARY KEY CHECK (Id = 1),
		State BLOB NOT NULL
	)`); err != nil {
		return err
	}
	_, err = p.sqliteDb.Exec("INSERT OR IGNORE INTO NotificationState (Id, State) VALUES (1, ?)", encoded)
	return err
}

func readNotificationState(ctx context.Context, query quotaRowQuerier) (notifystate.State, error) {
	var length int64
	var encoded []byte
	err := query.QueryRowContext(ctx, `SELECT length(CAST(State AS BLOB)),
		CASE WHEN length(CAST(State AS BLOB)) <= ? THEN CAST(State AS BLOB) ELSE NULL END
		FROM NotificationState WHERE Id = 1`, notifystate.MaxStateBytes).Scan(&length, &encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return notifystate.State{}, uploadquota.ErrSchema
	}
	if err != nil {
		if strings.Contains(err.Error(), "no such table: NotificationState") {
			return notifystate.State{}, errors.Join(uploadquota.ErrSchema, uploadquota.ErrNotFound)
		}
		return notifystate.State{}, err
	}
	if length <= 0 || length > notifystate.MaxStateBytes {
		return notifystate.State{}, notifystate.ErrInvalid
	}
	return notifystate.Decode(encoded)
}

func writeNotificationState(ctx context.Context, conn *sql.Conn, state notifystate.State) error {
	encoded, err := notifystate.Encode(state)
	if err != nil {
		return err
	}
	result, err := conn.ExecContext(ctx, "UPDATE NotificationState SET State = ? WHERE Id = 1", encoded)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return uploadquota.ErrSchema
	}
	return nil
}

// recordNotificationEvent adds the upload event inside the commit transaction.
// Notification problems never fail the upload commit: SQLite rolls back only
// the failed statement, and the event is skipped.
func recordNotificationEvent(ctx context.Context, conn *sql.Conn, file models.File, now int64) {
	state, err := readNotificationState(ctx, conn)
	if err != nil {
		log.Print("Upload notification state unavailable; event skipped")
		return
	}
	encoded, changed := notifystate.ApplyUploadEvent(state, file.Id, file.UploadRequestId, file.UserId, now)
	if !changed {
		return
	}
	if _, err = conn.ExecContext(ctx, "UPDATE NotificationState SET State = ? WHERE Id = 1", encoded); err != nil {
		log.Print("Upload notification event could not be stored; event skipped")
	}
}

// ReadNotificationState returns the persisted notification document.
func (p DatabaseProvider) ReadNotificationState(ctx context.Context) (notifystate.State, error) {
	if ctx == nil {
		return notifystate.State{}, uploadquota.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return notifystate.State{}, err
	}
	if p.sqliteDb == nil {
		return notifystate.State{}, uploadquota.ErrSchema
	}
	return readNotificationState(ctx, p.sqliteDb)
}

// ApplyNotificationState runs mutate on a private copy inside one immediate
// transaction and persists the result if mutate reports a change.
func (p DatabaseProvider) ApplyNotificationState(ctx context.Context, mutate func(*notifystate.State) (bool, error)) error {
	if mutate == nil {
		return uploadquota.ErrInvalid
	}
	return p.withUploadQuotaTransaction(ctx, func(conn *sql.Conn) error {
		state, err := readNotificationState(ctx, conn)
		if err != nil {
			return err
		}
		changed, err := mutate(&state)
		if err != nil || !changed {
			return err
		}
		return writeNotificationState(ctx, conn, state)
	})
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
