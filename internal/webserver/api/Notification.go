package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/webserver/errorHandling/errorcodes"
)

// sendNotificationError maps service errors to stable, non-sensitive reason
// tokens that the Web UI translates. Server replies are never forwarded.
func sendNotificationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, notification.ErrUnavailable):
		sendError(w, http.StatusConflict, errorcodes.ResourceCanNotBeEdited, "unavailable")
	case errors.Is(err, notification.ErrForbidden):
		sendError(w, http.StatusForbidden, errorcodes.NoPermission, "forbidden")
	case errors.Is(err, notification.ErrRequestNotFound):
		sendError(w, http.StatusNotFound, errorcodes.NotFound, "not-found")
	case errors.Is(err, notification.ErrNoVerifiedEmail):
		sendError(w, http.StatusConflict, errorcodes.ResourceCanNotBeEdited, "no-verified-email")
	case errors.Is(err, notification.ErrDelivery):
		sendError(w, http.StatusBadGateway, errorcodes.InternalServer, "delivery-failed")
	case errors.Is(err, notifystate.ErrRateLimited):
		w.Header().Set("Retry-After", "60")
		sendError(w, http.StatusTooManyRequests, errorcodes.RateLimited, "rate-limited")
	case errors.Is(err, notifystate.ErrFull):
		sendError(w, http.StatusInsufficientStorage, errorcodes.InternalServer, "full")
	case errors.Is(err, notifystate.ErrUnchanged):
		sendError(w, http.StatusConflict, errorcodes.AlreadyExists, "unchanged")
	case errors.Is(err, notifystate.ErrCodeInvalid):
		sendError(w, http.StatusBadRequest, errorcodes.InvalidUserInput, "code-invalid")
	case errors.Is(err, notifystate.ErrCodeExpired):
		sendError(w, http.StatusBadRequest, errorcodes.RequestExpired, "code-expired")
	case errors.Is(err, notifystate.ErrNotFound):
		sendError(w, http.StatusNotFound, errorcodes.NotFound, "not-found")
	case errors.Is(err, notifystate.ErrInvalid):
		sendError(w, http.StatusBadRequest, errorcodes.InvalidUserInput, "invalid")
	default:
		sendError(w, http.StatusServiceUnavailable, errorcodes.InternalServer, "internal")
	}
}

func writeNotificationJson(w http.ResponseWriter, value any) {
	result, err := json.Marshal(value)
	if err != nil {
		sendNotificationError(w, err)
		return
	}
	_, _ = w.Write(result)
}

func writeNotificationResult(w http.ResponseWriter, err error) {
	if err != nil {
		sendNotificationError(w, err)
		return
	}
	_, _ = w.Write([]byte(`{"Result":"OK"}`))
}

func apiNotifyMe(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	view, err := notification.GetUserView(plainContext(r), user)
	if err != nil {
		sendNotificationError(w, err)
		return
	}
	writeNotificationJson(w, view)
}

func apiNotifyEmailRequest(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	request, ok := r.(*paramNotifyEmailRequest)
	if !ok {
		panic("invalid parameter passed")
	}
	writeNotificationResult(w, notification.RequestVerification(chunkRequestContext(request.Request), user, request.Email, request.Language))
}

func apiNotifyEmailVerify(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	request, ok := r.(*paramNotifyEmailVerify)
	if !ok {
		panic("invalid parameter passed")
	}
	writeNotificationResult(w, notification.ConfirmVerification(chunkRequestContext(request.Request), user, request.Code))
}

func apiNotifyEmailCancel(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	writeNotificationResult(w, notification.CancelVerification(plainContext(r), user))
}

func apiNotifyEmailLanguage(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	request, ok := r.(*paramNotifyEmailLanguage)
	if !ok {
		panic("invalid parameter passed")
	}
	writeNotificationResult(w, notification.SetLanguage(chunkRequestContext(request.Request), user, request.Language))
}

func apiNotifyEmailDelete(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	writeNotificationResult(w, notification.RemoveEmail(plainContext(r), user))
}

func apiNotifySubscription(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	request, ok := r.(*paramNotifySubscription)
	if !ok {
		panic("invalid parameter passed")
	}
	writeNotificationResult(w, notification.SetSubscription(chunkRequestContext(request.Request), user, request.Id, request.Enabled))
}

func apiNotifyRequestStatus(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	request, ok := r.(*paramNotifyRequestStatus)
	if !ok {
		panic("invalid parameter passed")
	}
	statuses, err := notification.GetRequestStatuses(chunkRequestContext(request.Request), user, request.IdList)
	if err != nil {
		sendNotificationError(w, err)
		return
	}
	writeNotificationJson(w, statuses)
}

func apiNotifyAdminStatus(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	view, err := notification.GetAdminView(plainContext(r), user)
	if err != nil {
		sendNotificationError(w, err)
		return
	}
	writeNotificationJson(w, view)
}

func apiNotifyAdminSettings(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	request, ok := r.(*paramNotifyAdminSettings)
	if !ok {
		panic("invalid parameter passed")
	}
	writeNotificationResult(w, notification.UpdateSettings(chunkRequestContext(request.Request), user, request.Enabled, request.ShowRequestName))
}

func apiNotifyAdminTest(w http.ResponseWriter, r requestParser, user models.User, _ models.ApiKey) {
	writeNotificationResult(w, notification.SendTest(plainContext(r), user))
}

func plainContext(r requestParser) context.Context {
	if request, ok := r.(*paramNotifyPlain); ok {
		return chunkRequestContext(request.Request)
	}
	return context.Background()
}
