package smtpmail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"mime"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Activer007/SupaShare/internal/notification/notifystate"
)

// Timeouts of one SMTP transaction.
const (
	DialTimeout  = 10 * time.Second
	TotalTimeout = 30 * time.Second
	maxSubject   = 200
	maxBody      = 16 * 1024
)

// Outcome classifies a failed delivery for retry decisions.
type Outcome int

const (
	// Temporary failures were definitely not accepted and may be retried.
	Temporary Outcome = iota + 1
	// Permanent failures will not succeed by retrying unchanged.
	Permanent
	// Unknown failures happened after the message was submitted; the server
	// may have accepted it, so it must not be resent automatically.
	Unknown
)

// SendError is a classified delivery failure. Category is a short,
// non-sensitive label safe for logs and diagnostics; server text is dropped.
type SendError struct {
	Outcome  Outcome
	Category string
}

func (e *SendError) Error() string { return "smtp delivery failed: " + e.Category }

// Classify returns the outcome and category of an error returned by Send.
func Classify(err error) (Outcome, string) {
	var sendErr *SendError
	if errors.As(err, &sendErr) {
		return sendErr.Outcome, sendErr.Category
	}
	return Temporary, "error"
}

// Message is a single plain-text message to one validated recipient.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Sender delivers messages; it is replaceable in tests.
type Sender interface {
	Send(ctx context.Context, config Config, message Message) error
}

// Client is the production SMTP sender.
type Client struct{}

// Send delivers the message within TotalTimeout.
func (Client) Send(ctx context.Context, config Config, message Message) error {
	return Send(ctx, config, message)
}

func fail(outcome Outcome, category string) error {
	return &SendError{Outcome: outcome, Category: category}
}

// reply classifies an SMTP reply or connection error at a stage at which the
// message cannot have been accepted yet.
func reply(err error, stage string) error {
	var protocolErr *textproto.Error
	if errors.As(err, &protocolErr) {
		if protocolErr.Code >= 500 {
			return fail(Permanent, stage+"-rejected")
		}
		return fail(Temporary, stage+"-deferred")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fail(Temporary, stage+"-timeout")
	}
	return fail(Temporary, stage+"-connection")
}

// Send performs one SMTP transaction. TLS certificates are always verified.
func Send(parent context.Context, config Config, message Message) error {
	if config.Host == "" || config.FromAddress == "" {
		return fail(Permanent, "config")
	}
	to, err := notifystate.NormalizeAddress(message.To)
	if err != nil {
		return fail(Permanent, "recipient-invalid")
	}
	payload, err := buildMessage(config, to, message)
	if err != nil {
		return fail(Permanent, "message-invalid")
	}
	ctx, cancel := context.WithTimeout(parent, TotalTimeout)
	defer cancel()
	tlsConfig := &tls.Config{ServerName: config.Host, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{Timeout: DialTimeout}
	var conn net.Conn
	if config.Security == SecurityTLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConfig}).DialContext(ctx, "tcp", config.Address())
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", config.Address())
	}
	if err != nil {
		var certErr *tls.CertificateVerificationError
		if errors.As(err, &certErr) {
			return fail(Permanent, "tls-certificate")
		}
		return reply(err, "connect")
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	client, err := smtp.NewClient(conn, config.Host)
	if err != nil {
		_ = conn.Close()
		return reply(err, "greeting")
	}
	defer client.Close()
	if err = client.Hello(heloName(config)); err != nil {
		return reply(err, "hello")
	}
	if config.Security == SecurityStartTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fail(Permanent, "starttls-unsupported")
		}
		if err = client.StartTLS(tlsConfig); err != nil {
			var certErr *tls.CertificateVerificationError
			if errors.As(err, &certErr) {
				return fail(Permanent, "tls-certificate")
			}
			return reply(err, "starttls")
		}
	}
	if config.Username != "" {
		if ok, _ := client.Extension("AUTH"); !ok {
			return fail(Permanent, "auth-unsupported")
		}
		if err = client.Auth(smtp.PlainAuth("", config.Username, config.password, config.Host)); err != nil {
			var protocolErr *textproto.Error
			if errors.As(err, &protocolErr) && protocolErr.Code < 500 {
				return fail(Temporary, "auth-deferred")
			}
			if errors.As(err, &protocolErr) {
				return fail(Permanent, "auth-rejected")
			}
			return reply(err, "auth")
		}
	}
	if err = client.Mail(config.FromAddress); err != nil {
		return reply(err, "sender")
	}
	if err = client.Rcpt(to); err != nil {
		return reply(err, "recipient")
	}
	writer, err := client.Data()
	if err != nil {
		return reply(err, "data")
	}
	if _, err = writer.Write(payload); err != nil {
		// Without the terminating dot the server cannot accept the message.
		return reply(err, "payload")
	}
	if err = writer.Close(); err != nil {
		var protocolErr *textproto.Error
		if errors.As(err, &protocolErr) {
			return reply(err, "final")
		}
		return fail(Unknown, "final-unknown")
	}
	_ = client.Quit()
	return nil
}

func heloName(config Config) string {
	at := strings.LastIndexByte(config.FromAddress, '@')
	return config.FromAddress[at+1:]
}

// SanitizeLine removes control characters and collapses whitespace so text
// can never break out of a header line, and truncates it to limit runes.
func SanitizeLine(value string, limit int) string {
	var builder strings.Builder
	space, count := false, 0
	for _, r := range value {
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			space = builder.Len() > 0
			continue
		}
		if count >= limit {
			break
		}
		if space {
			builder.WriteByte(' ')
			count++
			space = false
			if count >= limit {
				break
			}
		}
		builder.WriteRune(r)
		count++
	}
	return builder.String()
}

func buildMessage(config Config, to string, message Message) ([]byte, error) {
	subject := SanitizeLine(message.Subject, maxSubject)
	if subject == "" || len(message.Body) > maxBody || !utf8.ValidString(message.Body) {
		return nil, notifystate.ErrInvalid
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	body := strings.ReplaceAll(strings.ReplaceAll(message.Body, "\r\n", "\n"), "\n", "\r\n")
	var buffer bytes.Buffer
	header := func(name, value string) { buffer.WriteString(name + ": " + value + "\r\n") }
	header("From", config.FromHeader)
	header("To", to)
	header("Subject", mime.BEncoding.Encode("UTF-8", subject))
	header("Date", time.Now().Format(time.RFC1123Z))
	header("Message-ID", "<"+base64.RawURLEncoding.EncodeToString(id)+"@"+heloName(config)+">")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=UTF-8")
	header("Content-Transfer-Encoding", "base64")
	header("Auto-Submitted", "auto-generated")
	buffer.WriteString("\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	for len(encoded) > 76 {
		buffer.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	buffer.WriteString(encoded + "\r\n")
	return buffer.Bytes(), nil
}
