//go:build test && !integration

package webserver

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Activer007/SupaShare/internal/configuration"
	"github.com/Activer007/SupaShare/internal/models"
)

func TestNotificationsPageRendering(t *testing.T) {
	render := func(page string, user models.User, view int) string {
		t.Helper()
		response := httptest.NewRecorder()
		model := (&AdminView{}).convertGlobalConfig(view, user)
		if err := renderPage(response, httptest.NewRequest("GET", "/"+page+"?lang=en", nil), page, model); err != nil {
			t.Fatal(err)
		}
		return response.Body.String()
	}
	user := models.User{Id: 9801, Name: "Notification user", UserLevel: models.UserLevelUser, Permissions: models.UserPermGuestUploads}
	admin := models.User{Id: 9802, Name: "Notification admin", UserLevel: models.UserLevelAdmin, Permissions: models.UserPermissionAll}
	body := render("notifications", user, ViewNotifications)
	if !strings.Contains(body, `id="notifyEmailForm"`) || strings.Contains(body, `id="notifySettingsSave"`) || !strings.Contains(body, `href="./notifications"`) {
		t.Fatal("regular user page wrong")
	}
	if body = render("notifications", admin, ViewNotifications); !strings.Contains(body, `id="notifySettingsSave"`) || !strings.Contains(body, `id="notifyShowName"`) {
		t.Fatal("administrator settings missing")
	}
	if body = render("uploadreq", user, ViewFileRequests); !strings.Contains(body, `id="mc_notify"`) || !strings.Contains(body, "initRequestNotifications()") {
		t.Fatal("file request notification checkbox missing")
	}
	saved := configuration.Get().Authentication.Method
	configuration.Get().Authentication.Method = models.AuthenticationDisabled
	t.Cleanup(func() { configuration.Get().Authentication.Method = saved })
	if body = render("uploadreq", user, ViewFileRequests); strings.Contains(body, `id="mc_notify"`) || strings.Contains(body, `href="./notifications"`) {
		t.Fatal("notifications offered without distinguishable accounts")
	}
}
