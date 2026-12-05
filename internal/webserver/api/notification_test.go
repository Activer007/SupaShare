//go:build test

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Activer007/SupaShare/internal/configuration/database"
	"github.com/Activer007/SupaShare/internal/helper"
	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/notification/smtpmail"
)

type recordingSender struct {
	mutex    sync.Mutex
	messages []smtpmail.Message
	fail     error
}

func (s *recordingSender) Send(_ context.Context, _ smtpmail.Config, message smtpmail.Message) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.messages = append(s.messages, message)
	return nil
}

func (s *recordingSender) last(t *testing.T) smtpmail.Message {
	t.Helper()
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if len(s.messages) == 0 {
		t.Fatal("no message sent")
	}
	return s.messages[len(s.messages)-1]
}

var codePattern = regexp.MustCompile(`\b\d{6}\b`)

func notificationUser(t *testing.T, id int, level models.UserRank) (models.User, string) {
	t.Helper()
	user := models.User{Id: id, Name: "notify-" + helper.GenerateRandomString(8), UserLevel: level, Permissions: models.UserPermissionAll}
	database.SaveUser(user, false)
	key := models.ApiKey{Id: helper.GenerateRandomString(LengthApiKey), PublicId: helper.GenerateRandomString(LengthPublicId),
		Permissions: models.ApiPermView, IsSystemKey: true, UserId: id}
	database.SaveApiKey(key)
	t.Cleanup(func() { database.DeleteApiKey(key.Id); database.DeleteUser(id) })
	return user, key.Id
}

func notifyCall(key, url string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api"+url, nil)
	r.Header.Set("apikey", key)
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	Process(w, r)
	return w
}

func setupNotificationTest(t *testing.T) *recordingSender {
	t.Helper()
	config, err := smtpmail.NewConfig("smtp.example.com", 0, "", "mailer", "s3cret-password", "noreply@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	sender := &recordingSender{}
	notification.SetForTesting(config, nil, sender)
	return sender
}

func TestNotificationRoutesRequireBrowserSessionKey(t *testing.T) {
	setupNotificationTest(t)
	user, _ := notificationUser(t, 7301, models.UserLevelUser)
	ordinary := generateNewKey(true, user.Id, "notify ordinary", "")
	t.Cleanup(func() { database.DeleteApiKey(ordinary.Id) })
	for _, url := range []string{"/notifications/me", "/notifications/email/request", "/notifications/admin/status"} {
		if w := notifyCall(ordinary.Id, url, map[string]string{"email": "x@example.com"}); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s accepted an ordinary API key: %d", url, w.Code)
		}
	}
}

func TestNotificationEmailVerificationFlow(t *testing.T) {
	sender := setupNotificationTest(t)
	_, key := notificationUser(t, 7302, models.UserLevelUser)
	if w := notifyCall(key, "/notifications/email/request", map[string]string{"email": "bad address"}); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := notifyCall(key, "/notifications/email/request", map[string]string{"email": "Person@Example.com", "language": "zh-CN"}); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	message := sender.last(t)
	code := codePattern.FindString(message.Body)
	if message.To != "Person@example.com" || code == "" || !strings.Contains(message.Subject, "验证码") {
		t.Fatal(message)
	}
	if w := notifyCall(key, "/notifications/email/request", map[string]string{"email": "Person@Example.com"}); w.Code != http.StatusTooManyRequests {
		t.Fatal("resend limit not enforced", w.Code)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if w := notifyCall(key, "/notifications/email/verify", map[string]string{"code": wrong}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "code-invalid") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := notifyCall(key, "/notifications/email/verify", map[string]string{"code": code}); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	w := notifyCall(key, "/notifications/me", nil)
	var view notification.UserView
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil || !view.Verified || view.Email != "P***@example.com" || view.Language != "zh-CN" {
		t.Fatal(w.Body.String())
	}
	if strings.Contains(w.Body.String(), "Person@") {
		t.Fatal("full address exposed")
	}
	if w := notifyCall(key, "/notifications/email/language", map[string]string{"language": "en"}); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	if w := notifyCall(key, "/notifications/email/delete", nil); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	if view, _ := notification.GetUserView(context.Background(), models.User{Id: 7302}); view.Verified {
		t.Fatal("address not removed")
	}
}

func TestNotificationDeliveryFailureDiscardsCode(t *testing.T) {
	sender := setupNotificationTest(t)
	sender.fail = &smtpmail.SendError{Outcome: smtpmail.Temporary, Category: "connect-connection"}
	user, key := notificationUser(t, 7303, models.UserLevelUser)
	w := notifyCall(key, "/notifications/email/request", map[string]string{"email": "user@example.com"})
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "delivery-failed") {
		t.Fatal(w.Code, w.Body.String())
	}
	if view, _ := notification.GetUserView(context.Background(), user); view.Pending != "" {
		t.Fatal("undeliverable code kept pending")
	}
}

func TestNotificationAdminSettingsAndTest(t *testing.T) {
	sender := setupNotificationTest(t)
	_, userKey := notificationUser(t, 7304, models.UserLevelUser)
	admin, adminKey := notificationUser(t, 7305, models.UserLevelAdmin)
	for _, url := range []string{"/notifications/admin/status", "/notifications/admin/settings", "/notifications/admin/test"} {
		if w := notifyCall(userKey, url, map[string]string{"enabled": "true", "showRequestName": "true"}); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s allowed a regular user: %d", url, w.Code)
		}
	}
	if w := notifyCall(adminKey, "/notifications/admin/settings", map[string]string{"enabled": "true"}); w.Code != http.StatusBadRequest {
		t.Fatal("missing switch accepted", w.Code)
	}
	if w := notifyCall(adminKey, "/notifications/admin/settings", map[string]string{"enabled": "true", "showRequestName": "true"}); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := notifyCall(adminKey, "/notifications/admin/test", nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no-verified-email") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := notifyCall(adminKey, "/notifications/email/request", map[string]string{"email": "admin@example.com"}); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	code := codePattern.FindString(sender.last(t).Body)
	if w := notifyCall(adminKey, "/notifications/email/verify", map[string]string{"code": code}); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	if w := notifyCall(adminKey, "/notifications/admin/test", nil); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if message := sender.last(t); message.To != "admin@example.com" {
		t.Fatal(message.To)
	}
	w := notifyCall(adminKey, "/notifications/admin/status", nil)
	var view notification.AdminView
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil || !view.Enabled || !view.ShowRequestName ||
		view.Capability != notification.CapabilityAvailable || !view.LastTestOK || !view.Authenticated || !view.AdminEmailVerified {
		t.Fatal(w.Body.String())
	}
	if strings.Contains(w.Body.String(), "s3cret") || strings.Contains(w.Body.String(), "mailer") {
		t.Fatal("credentials exposed", w.Body.String())
	}
	if err := notification.UpdateSettings(context.Background(), admin, false, false); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationCannotEnableWithoutSmtp(t *testing.T) {
	setupNotificationTest(t)
	notification.SetForTesting(smtpmail.Config{}, smtpmail.ErrUnconfigured, nil)
	t.Cleanup(func() { setupNotificationTest(t) })
	_, adminKey := notificationUser(t, 7306, models.UserLevelAdmin)
	if w := notifyCall(adminKey, "/notifications/admin/settings", map[string]string{"enabled": "true", "showRequestName": "false"}); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := notifyCall(adminKey, "/notifications/email/request", map[string]string{"email": "a@example.com"}); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	w := notifyCall(adminKey, "/notifications/admin/status", nil)
	var view notification.AdminView
	if json.Unmarshal(w.Body.Bytes(), &view) != nil || view.Capability != notification.CapabilityUnconfigured {
		t.Fatal(w.Body.String())
	}
}

func TestNotificationRecipientRejectedTestIsRecorded(t *testing.T) {
	sender := setupNotificationTest(t)
	// Test mails share an instance-wide limit with other tests.
	clock := time.Now().Unix() + 7*86400
	notification.SetClockForTesting(func() int64 { return clock })
	t.Cleanup(func() { notification.SetClockForTesting(nil) })
	admin, adminKey := notificationUser(t, 7307, models.UserLevelAdmin)
	verifyNotificationEmail(t, sender, adminKey, "admin7307@example.com")
	sender.fail = &smtpmail.SendError{Outcome: smtpmail.Permanent, Category: "recipient-rejected"}
	if w := notifyCall(adminKey, "/notifications/admin/test", nil); w.Code != http.StatusBadGateway {
		t.Fatal(w.Code, w.Body.String())
	}
	view, err := notification.GetAdminView(context.Background(), admin)
	if err != nil || view.LastTestOK || view.LastTestAt == 0 {
		t.Fatal("failed test not recorded", view, err)
	}
}

func TestDeletedUserBindingIsRemoved(t *testing.T) {
	sender := setupNotificationTest(t)
	user, key := notificationUser(t, 7308, models.UserLevelUser)
	verifyNotificationEmail(t, sender, key, "gone7308@example.com")
	database.DeleteUser(user.Id)
	if view, _ := notification.GetUserView(context.Background(), user); view.Verified {
		t.Fatal("deleted account binding kept")
	}
}

func notificationRequest(t *testing.T, id string, owner int, name string) models.FileRequest {
	t.Helper()
	request := models.FileRequest{Id: id, UserId: owner, Name: name, MaxFiles: 10, MaxSize: 10, Expiry: 0, CreationDate: 1, ApiKey: "notify-key-" + id}
	database.SaveFileRequest(request)
	t.Cleanup(func() { database.DeleteFileRequest(request) })
	return request
}

func verifyNotificationEmail(t *testing.T, sender *recordingSender, key, address string) {
	t.Helper()
	if w := notifyCall(key, "/notifications/email/request", map[string]string{"email": address, "language": "zh-CN"}); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	code := codePattern.FindString(sender.last(t).Body)
	if w := notifyCall(key, "/notifications/email/verify", map[string]string{"code": code}); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestNotificationSubscriptionPermissions(t *testing.T) {
	sender := setupNotificationTest(t)
	owner, ownerKey := notificationUser(t, 7310, models.UserLevelUser)
	_, adminKey := notificationUser(t, 7311, models.UserLevelAdmin)
	request := notificationRequest(t, "notifyperm7310", owner.Id, "deck")
	subscribe := func(key string, enabled string) *httptest.ResponseRecorder {
		return notifyCall(key, "/notifications/subscription", map[string]string{"id": request.Id, "enabled": enabled})
	}
	if w := subscribe(ownerKey, "true"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no-verified-email") {
		t.Fatal(w.Code, w.Body.String())
	}
	verifyNotificationEmail(t, sender, ownerKey, "owner7310@example.com")
	verifyNotificationEmail(t, sender, adminKey, "admin7311@example.com")
	if w := subscribe(adminKey, "true"); w.Code != http.StatusForbidden {
		t.Fatal("administrator subscribed to another owner's request", w.Code)
	}
	if w := notifyCall(ownerKey, "/notifications/subscription", map[string]string{"id": "missing-request", "enabled": "true"}); w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
	if w := subscribe(ownerKey, "true"); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	w := notifyCall(adminKey, "/notifications/requests/status", map[string]string{"ids": request.Id + ",unknown"})
	var statuses map[string]notification.RequestStatus
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &statuses) != nil || len(statuses) != 1 || statuses[request.Id].Owner {
		t.Fatal(w.Body.String())
	}
	if statuses[request.Id].Status != notification.StatusPaused || statuses[request.Id].Reason != "disabled" {
		t.Fatal("subscription should be paused while disabled", statuses)
	}
	if w := subscribe(ownerKey, "false"); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
}

func TestNotificationDeliveryEndToEnd(t *testing.T) {
	sender := setupNotificationTest(t)
	clock := int64(2_000_000_000)
	notification.SetClockForTesting(func() int64 { return clock })
	t.Cleanup(func() { notification.SetClockForTesting(nil) })
	owner, ownerKey := notificationUser(t, 7320, models.UserLevelUser)
	admin, _ := notificationUser(t, 7321, models.UserLevelAdmin)
	request := notificationRequest(t, "notifye2e7320", owner.Id, "讲者\r\n演示稿")
	verifyNotificationEmail(t, sender, ownerKey, "owner7320@example.com")
	if err := notification.UpdateSettings(context.Background(), admin, true, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = notification.UpdateSettings(context.Background(), admin, false, false) })
	if w := notifyCall(ownerKey, "/notifications/subscription", map[string]string{"id": request.Id, "enabled": "true"}); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	record := func(fileID string, at int64) {
		if err := database.ApplyNotificationState(context.Background(), func(s *notifystate.State) (bool, error) {
			return notifystate.RecordUpload(s, fileID, request.Id, owner.Id, at), nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	record("secret-filename-a", clock)
	record("secret-filename-b", clock+40)
	before := len(sender.messages)
	clock += 100
	notification.Tick(context.Background())
	if len(sender.messages) != before {
		t.Fatal("sent before the quiet period ended")
	}
	clock += 61
	notification.Tick(context.Background())
	message := sender.last(t)
	if len(sender.messages) != before+1 || message.To != "owner7320@example.com" || !strings.Contains(message.Subject, "2 个新文件") ||
		strings.Contains(message.Subject, "演示稿") || strings.Contains(message.Body, "secret-filename") || !strings.Contains(message.Body, "/filerequests") {
		t.Fatal(message)
	}
	w := notifyCall(ownerKey, "/notifications/requests/status", map[string]string{"ids": request.Id})
	var statuses map[string]notification.RequestStatus
	if json.Unmarshal(w.Body.Bytes(), &statuses) != nil || statuses[request.Id].Status != notification.StatusSent || statuses[request.Id].Files != 2 || !statuses[request.Id].Owner {
		t.Fatal(w.Body.String())
	}
	// The request name appears only when the administrator enabled it, sanitised.
	if err := notification.UpdateSettings(context.Background(), admin, true, true); err != nil {
		t.Fatal(err)
	}
	record("secret-filename-c", clock)
	clock += 121
	notification.Tick(context.Background())
	if message := sender.last(t); !strings.Contains(message.Subject, "「讲者 演示稿」有 1 个新文件") {
		t.Fatal(message.Subject)
	}
	// Temporary failures are retried; a disabled instance cancels pending mail.
	sender.fail = &smtpmail.SendError{Outcome: smtpmail.Temporary, Category: "connect-timeout"}
	record("secret-filename-d", clock)
	clock += 121
	notification.Tick(context.Background())
	if w := notifyCall(ownerKey, "/notifications/requests/status", map[string]string{"ids": request.Id}); !strings.Contains(w.Body.String(), `"reason":"retry"`) {
		t.Fatal(w.Body.String())
	}
	sender.fail = nil
	count := len(sender.messages)
	if err := notification.UpdateSettings(context.Background(), admin, false, false); err != nil {
		t.Fatal(err)
	}
	clock += 120
	notification.Tick(context.Background())
	if len(sender.messages) != count {
		t.Fatal("cancelled batch was sent")
	}
}
