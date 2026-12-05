package notification

import (
	"fmt"
	"strings"

	"github.com/Activer007/SupaShare/internal/configuration"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/notification/smtpmail"
)

// mailLanguage selects the stored language, then the instance default.
func mailLanguage(language string) string {
	if language = notifystate.NormalizeLanguage(language); language != "" {
		return language
	}
	if ui := configuration.Get().UI; ui != nil && notifystate.NormalizeLanguage(ui.DefaultLanguage) != "" {
		return ui.DefaultLanguage
	}
	return notifystate.LanguageEnglish
}

func productName() string {
	name := smtpmail.SanitizeLine(configuration.Get().PublicName, 40)
	if name == "" {
		return "SupaShare"
	}
	return name
}

// managementLink returns the trusted file request management URL, keeping a
// reverse proxy base path. It never derives the host from a request.
func managementLink() string {
	base := strings.TrimSpace(configuration.Get().ServerUrl)
	if base == "" || strings.ContainsAny(base, " \r\n\t") {
		return ""
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + "filerequests"
}

func verificationMail(to, language, code string) smtpmail.Message {
	name := productName()
	minutes := notifystate.CodeLifetime / 60
	if mailLanguage(language) == notifystate.LanguageChinese {
		return smtpmail.Message{To: to,
			Subject: fmt.Sprintf("[%s] 邮箱验证码", name),
			Body: fmt.Sprintf("你的 %s 邮件通知验证码是：%s\n\n验证码 %d 分钟内有效。如果不是你本人操作，请忽略本邮件，你的账号不会绑定此地址。\n",
				name, code, minutes)}
	}
	return smtpmail.Message{To: to,
		Subject: fmt.Sprintf("[%s] Email verification code", name),
		Body: fmt.Sprintf("Your %s notification verification code is: %s\n\nThe code is valid for %d minutes. If you did not request it, ignore this message; the address will not be linked to any account.\n",
			name, code, minutes)}
}

func testMail(to, language string) smtpmail.Message {
	name := productName()
	if mailLanguage(language) == notifystate.LanguageChinese {
		return smtpmail.Message{To: to,
			Subject: fmt.Sprintf("[%s] 测试邮件", name),
			Body:    fmt.Sprintf("这是一封来自 %s 的测试邮件，说明邮件服务器已接受投递。\n", name)}
	}
	return smtpmail.Message{To: to,
		Subject: fmt.Sprintf("[%s] Test message", name),
		Body:    fmt.Sprintf("This is a test message from %s. The mail server accepted it for delivery.\n", name)}
}

// uploadMail never includes file names, uploaders, tokens or download links.
// The request name is only passed in when the administrator enabled it.
func uploadMail(to, language string, count int, requestName string) smtpmail.Message {
	name := productName()
	link := managementLink()
	requestName = smtpmail.SanitizeLine(requestName, 80)
	if mailLanguage(language) == notifystate.LanguageChinese {
		subject := fmt.Sprintf("[%s] 收集链接有 %d 个新文件", name, count)
		intro := fmt.Sprintf("你的收集链接刚收到 %d 个文件。", count)
		if requestName != "" {
			subject = fmt.Sprintf("[%s] 收集链接「%s」有 %d 个新文件", name, requestName, count)
			intro = fmt.Sprintf("你的收集链接「%s」刚收到 %d 个文件。", requestName, count)
		}
		return smtpmail.Message{To: to, Subject: subject, Body: intro + fmt.Sprintf("请登录 %s 查看。文件可能因撤回或保留规则而不再可用。\n\n查看收件：%s\n\n管理页面需要使用电脑浏览器，请在电脑上查看。\n\n你收到此邮件，是因为你为该收集链接开启了“收到新文件时发邮件通知我”。可在收集链接设置中关闭。\n", name, link)}
	}
	subject := fmt.Sprintf("[%s] %d new file(s) in your file request", name, count)
	intro := fmt.Sprintf("Your file request just received %d file(s).", count)
	if requestName != "" {
		subject = fmt.Sprintf("[%s] %d new file(s) in file request \"%s\"", name, count, requestName)
		intro = fmt.Sprintf("Your file request \"%s\" just received %d file(s).", requestName, count)
	}
	return smtpmail.Message{To: to, Subject: subject, Body: intro + fmt.Sprintf(" Sign in to %s to review them. Files may no longer be available because of withdrawal or retention rules.\n\nView uploads: %s\n\nThe management pages require a desktop browser; please open the link on a computer.\n\nYou receive this message because you enabled email notifications for new files on this file request. You can turn them off in the file request settings.\n", name, link)}
}
