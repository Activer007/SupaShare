package notification

import (
	"context"
	"errors"

	"github.com/Activer007/SupaShare/internal/authorization"
	"github.com/Activer007/SupaShare/internal/configuration/database"
	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
)

var (
	// ErrForbidden means the caller may not change this request's notification.
	ErrForbidden = errors.New("not allowed to change this notification")
	// ErrRequestNotFound means the file request does not exist.
	ErrRequestNotFound = errors.New("file request not found")
)

// SetSubscription enables or disables notifications for a file request. Only
// its owner may change it, and only for their own verified address.
func SetSubscription(ctx context.Context, user models.User, requestID string, enabled bool) error {
	if !accountsAvailable() {
		return ErrUnavailable
	}
	request, ok := database.GetFileRequest(requestID)
	if !ok {
		return ErrRequestNotFound
	}
	if request.UserId != user.Id || !authorization.Authorize(user, authorization.ManageFileRequests, 0) {
		return ErrForbidden
	}
	timestamp := now()
	return database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		if !enabled {
			return notifystate.Unsubscribe(s, requestID), nil
		}
		changed, err := notifystate.Subscribe(s, requestID, user.Id, timestamp)
		if errors.Is(err, notifystate.ErrNotVerified) {
			return false, ErrNoVerifiedEmail
		}
		return changed, err
	})
}

// CancelRequest drops the subscription and unsent mail of a deleted request.
func CancelRequest(ctx context.Context, requestID string) {
	_ = database.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		return notifystate.Unsubscribe(s, requestID), nil
	})
}

// Request notification states shown in the management list.
const (
	StatusOff     = "off"
	StatusOn      = "on"
	StatusPaused  = "paused"
	StatusPending = "pending"
	StatusSent    = "sent"
	StatusError   = "error"
)

// RequestStatus is the notification state of one file request.
type RequestStatus struct {
	Status string `json:"status"`
	// Reason explains paused or error states with a stable token.
	Reason string `json:"reason,omitempty"`
	At     int64  `json:"at,omitempty"`
	Files  int    `json:"files,omitempty"`
	Owner  bool   `json:"owner"`
}

// GetRequestStatuses returns the states of the requests the user may view.
// Unknown or unauthorised IDs are omitted.
func GetRequestStatuses(ctx context.Context, user models.User, requestIDs []string) (map[string]RequestStatus, error) {
	state, err := database.ReadNotificationState(ctx)
	if err != nil {
		return nil, err
	}
	smtpReady := Available()
	result := map[string]RequestStatus{}
	for _, id := range requestIDs {
		if _, done := result[id]; done {
			continue
		}
		request, ok := database.GetFileRequest(id)
		if !ok || !authorization.Authorize(user, authorization.ReadFile, request.UserId) {
			continue
		}
		result[id] = requestStatus(state, request, user.Id == request.UserId, smtpReady)
	}
	return result, nil
}

func requestStatus(state notifystate.State, request models.FileRequest, owner bool, smtpReady bool) RequestStatus {
	status := RequestStatus{Status: StatusOff, Owner: owner}
	sub, subscribed := state.Subscriptions[request.Id]
	if !subscribed || sub.UserID != request.UserId {
		return status
	}
	status.Status = StatusOn
	var latest notifystate.Batch
	pending := 0
	for _, event := range state.Events {
		if event.RequestID == request.Id && event.BatchID == "" {
			pending++
		}
	}
	for _, batch := range state.Batches {
		if batch.RequestID != request.Id {
			continue
		}
		if !batch.Terminal() {
			pending += batch.FileCount
		}
		if batch.CreatedAt > latest.CreatedAt || (batch.CreatedAt == latest.CreatedAt && batch.LastAttemptAt > latest.LastAttemptAt) {
			latest = batch
		}
	}
	switch latest.State {
	case notifystate.BatchSent:
		status.Status, status.At, status.Files = StatusSent, latest.FinishedAt, latest.FileCount
	case notifystate.BatchFailed, notifystate.BatchUnknown, notifystate.BatchExpired:
		status.Status, status.Reason, status.At, status.Files = StatusError, latest.State, latest.FinishedAt, latest.FileCount
	case notifystate.BatchRetry:
		status.Status, status.Reason, status.At = StatusError, notifystate.BatchRetry, latest.NextAttemptAt
	}
	switch {
	case !state.Settings.Enabled:
		status.Status, status.Reason = StatusPaused, "disabled"
	case !state.Emails[request.UserId].Verified():
		status.Status, status.Reason = StatusPaused, "no-verified-email"
	case !smtpReady:
		status.Status, status.Reason = StatusPaused, "smtp-unavailable"
	case pending > 0 && status.Status != StatusError:
		status.Status, status.Files = StatusPending, pending
	}
	return status
}
