package smtpmail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer is a minimal plain-text SMTP server for classification tests.
type fakeServer struct {
	listener net.Listener
	// reply returns the response for a command; "" selects the default.
	reply func(command string) string
	// afterData controls the final reply: "" accepts, "drop" closes without
	// replying, "hang" never replies, anything else is sent verbatim.
	afterData string
	mutex     sync.Mutex
	messages  []string
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeServer{listener: listener}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(conn)
		}
	}()
	return server
}

func (s *fakeServer) config(t *testing.T) Config {
	t.Helper()
	_, port, _ := net.SplitHostPort(s.listener.Addr().String())
	number, _ := strconv.Atoi(port)
	config, err := NewConfig("127.0.0.1", number, SecurityNone, "", "", "SupaShare <noreply@example.com>", true)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func (s *fakeServer) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	write := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
	write("220 fake ESMTP")
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		command := strings.ToUpper(strings.TrimSpace(line))
		if s.reply != nil {
			if response := s.reply(command); response != "" {
				write(response)
				continue
			}
		}
		switch {
		case strings.HasPrefix(command, "EHLO"):
			write("250-fake")
			write("250 8BITMIME")
		case strings.HasPrefix(command, "DATA"):
			write("354 go ahead")
			var body strings.Builder
			for {
				dataLine, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if dataLine == ".\r\n" {
					break
				}
				body.WriteString(dataLine)
			}
			switch s.afterData {
			case "":
				s.mutex.Lock()
				s.messages = append(s.messages, body.String())
				s.mutex.Unlock()
				write("250 queued")
			case "drop":
				return
			case "hang":
				time.Sleep(time.Hour)
			default:
				write(s.afterData)
			}
		case strings.HasPrefix(command, "QUIT"):
			write("221 bye")
			return
		default:
			write("250 ok")
		}
	}
}

func testMessage() Message {
	return Message{To: "user@example.com", Subject: "[SupaShare] 收集链接有 3 个新文件", Body: "第一行\n第二行"}
}

func TestSendSuccess(t *testing.T) {
	server := newFakeServer(t)
	if err := Send(context.Background(), server.config(t), testMessage()); err != nil {
		t.Fatal(err)
	}
	server.mutex.Lock()
	defer server.mutex.Unlock()
	if len(server.messages) != 1 {
		t.Fatal(server.messages)
	}
	message := server.messages[0]
	for _, want := range []string{"From: \"SupaShare\" <noreply@example.com>\r\n", "To: user@example.com\r\n",
		"Subject: =?UTF-8?b?", "Content-Transfer-Encoding: base64\r\n", "Auto-Submitted: auto-generated\r\n"} {
		if !strings.Contains(message, want) {
			t.Errorf("missing %q in %q", want, message)
		}
	}
	parts := strings.SplitN(message, "\r\n\r\n", 2)
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(parts[1], "\r\n", ""))
	if err != nil || string(decoded) != "第一行\r\n第二行" {
		t.Fatal(string(decoded), err)
	}
}

func TestSendClassification(t *testing.T) {
	for name, tc := range map[string]struct {
		reply     func(string) string
		afterData string
		outcome   Outcome
		category  string
	}{
		"sender temporary": {reply: prefixReply("MAIL", "451 try later"), outcome: Temporary, category: "sender-deferred"},
		"recipient reject": {reply: prefixReply("RCPT", "550 no such user"), outcome: Permanent, category: "recipient-rejected"},
		"data temporary":   {reply: prefixReply("DATA", "421 closing"), outcome: Temporary, category: "data-deferred"},
		"final temporary":  {afterData: "452 full", outcome: Temporary, category: "final-deferred"},
		"final permanent":  {afterData: "554 spam", outcome: Permanent, category: "final-rejected"},
		"final dropped":    {afterData: "drop", outcome: Unknown, category: "final-unknown"},
		"hello rejected": {reply: func(c string) string {
			if strings.HasPrefix(c, "EHLO") || strings.HasPrefix(c, "HELO") {
				return "554 go away"
			}
			return ""
		}, outcome: Permanent, category: "hello-rejected"},
	} {
		t.Run(name, func(t *testing.T) {
			server := newFakeServer(t)
			server.reply, server.afterData = tc.reply, tc.afterData
			err := Send(context.Background(), server.config(t), testMessage())
			outcome, category := Classify(err)
			if err == nil || outcome != tc.outcome || category != tc.category {
				t.Fatalf("got %v %v %q", err, outcome, category)
			}
			if strings.Contains(err.Error(), "spam") || strings.Contains(err.Error(), "no such user") {
				t.Fatal("server text leaked into error")
			}
		})
	}
}

func prefixReply(prefix, response string) func(string) string {
	return func(command string) string {
		if strings.HasPrefix(command, prefix) {
			return response
		}
		return ""
	}
}

func TestSendTimeoutAfterDataIsUnknown(t *testing.T) {
	server := newFakeServer(t)
	server.afterData = "hang"
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	outcome, category := Classify(Send(ctx, server.config(t), testMessage()))
	if outcome != Unknown || category != "final-unknown" {
		t.Fatal(outcome, category)
	}
}

func TestSendConnectFailureIsTemporary(t *testing.T) {
	listener, _ := net.Listen("tcp", "127.0.0.1:0")
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	_ = listener.Close()
	number, _ := strconv.Atoi(port)
	config, err := NewConfig("127.0.0.1", number, SecurityNone, "", "", "noreply@example.com", true)
	if err != nil {
		t.Fatal(err)
	}
	if outcome, _ := Classify(Send(context.Background(), config, testMessage())); outcome != Temporary {
		t.Fatal(outcome)
	}
}

func TestStartTLSRequired(t *testing.T) {
	server := newFakeServer(t)
	config := server.config(t)
	config.Security = SecurityStartTLS
	if outcome, category := Classify(Send(context.Background(), config, testMessage())); outcome != Permanent || category != "starttls-unsupported" {
		t.Fatal(outcome, category)
	}
}

func TestSendRejectsUnsafeInput(t *testing.T) {
	server := newFakeServer(t)
	config := server.config(t)
	if _, category := Classify(Send(context.Background(), config, Message{To: "a@b.com\r\nBcc: x@y.com", Subject: "x", Body: "y"})); category != "recipient-invalid" {
		t.Fatal(category)
	}
	if err := Send(context.Background(), config, Message{To: "user@example.com", Subject: "Hi\r\nBcc: x@y.com", Body: "y"}); err != nil {
		t.Fatal(err)
	}
	server.mutex.Lock()
	defer server.mutex.Unlock()
	if strings.Contains(server.messages[0], "\r\nBcc:") {
		t.Fatal("header injection", server.messages[0])
	}
}

func TestSanitizeLine(t *testing.T) {
	if got := SanitizeLine("  讲者\r\n演示稿\t\u202eabc  ", 80); got != "讲者 演示稿 abc" {
		t.Fatalf("%q", got)
	}
	if got := SanitizeLine(strings.Repeat("长", 100), 80); len([]rune(got)) != 80 {
		t.Fatal(len([]rune(got)))
	}
}

func TestConfigValidation(t *testing.T) {
	if _, err := NewConfig("", 0, "", "", "", "a@b.com", false); !errors.Is(err, ErrUnconfigured) {
		t.Fatal(err)
	}
	config, err := NewConfig("smtp.example.com", 0, "", "user", "secret", "Ops <ops@Example.com>", false)
	if err != nil || config.Port != 587 || config.Security != SecurityStartTLS || config.FromAddress != "ops@example.com" {
		t.Fatal(config, err)
	}
	if tls, _ := NewConfig("smtp.example.com", 0, "tls", "", "", "ops@example.com", false); tls.Port != 465 {
		t.Fatal(tls.Port)
	}
	other, _ := NewConfig("smtp.example.com", 0, "", "user2", "secret", "ops@example.com", false)
	if config.Fingerprint() == other.Fingerprint() {
		t.Fatal("fingerprint ignores account")
	}
	same, _ := NewConfig("smtp.example.com", 0, "", "user", "changed", "ops@example.com", false)
	if config.Fingerprint() != same.Fingerprint() {
		t.Fatal("fingerprint must not depend on the secret")
	}
	for name, args := range map[string][]any{
		"insecure without opt-in": {"smtp.example.com", 25, "none", "", "", "a@b.com", false},
		"insecure credentials":    {"smtp.example.com", 25, "none", "u", "p", "a@b.com", true},
		"bad security":            {"smtp.example.com", 25, "ssl", "", "", "a@b.com", false},
		"bad port":                {"smtp.example.com", 70000, "", "", "", "a@b.com", false},
		"bad host":                {"smtp.example.com/x", 0, "", "", "", "a@b.com", false},
		"bad from":                {"smtp.example.com", 0, "", "", "", "a@b.com, c@d.com", false},
		"password without user":   {"smtp.example.com", 0, "", "", "p", "a@b.com", false},
		"control in username":     {"smtp.example.com", 0, "", "u\r\n", "p", "a@b.com", false},
	} {
		_, err := NewConfig(args[0].(string), args[1].(int), args[2].(string), args[3].(string), args[4].(string), args[5].(string), args[6].(bool))
		if !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && (strings.Contains(err.Error(), "p\"") || strings.Contains(err.Error(), "secret")) {
			t.Errorf("%s: value leaked", name)
		}
	}
}

func TestLoadFromEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(file, []byte("from-file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvHost, "smtp.example.com")
	t.Setenv(EnvPort, "2525")
	t.Setenv(EnvSecurity, "STARTTLS")
	t.Setenv(EnvUsername, "user")
	t.Setenv(EnvPasswordFile, file)
	t.Setenv(EnvFrom, "noreply@example.com")
	config, err := Load()
	if err != nil || config.password != "from-file" || config.Port != 2525 || config.Security != SecurityStartTLS {
		t.Fatal(config.Port, config.Security, err)
	}
	t.Setenv(EnvPassword, "inline")
	if _, err := Load(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("password and password file both accepted", err)
	}
	t.Setenv(EnvPassword, "")
	t.Setenv(EnvPort, "abc")
	if _, err := Load(); !errors.Is(err, ErrInvalidConfig) || strings.Contains(err.Error(), "abc") {
		t.Fatal(err)
	}
	t.Setenv(EnvHost, "")
	if _, err := Load(); !errors.Is(err, ErrUnconfigured) {
		t.Fatal(err)
	}
}

func TestTLSCertificateIsVerified(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_ = conn.(*tls.Conn).Handshake()
				_, _ = conn.Write([]byte("220 fake\r\n"))
				time.Sleep(time.Second)
			}()
		}
	}()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	number, _ := strconv.Atoi(port)
	config, err := NewConfig("127.0.0.1", number, SecurityTLS, "", "", "noreply@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	if outcome, category := Classify(Send(context.Background(), config, testMessage())); outcome != Permanent || category != "tls-certificate" {
		t.Fatal(outcome, category)
	}
}
