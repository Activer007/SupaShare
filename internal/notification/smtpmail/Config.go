// Package smtpmail reads the deployment SMTP settings and delivers single
// plain-text messages. Settings come only from the environment; secrets are
// never exposed through errors, logs or diagnostics.
package smtpmail

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/Activer007/SupaShare/internal/notification/notifystate"
)

// Security modes.
const (
	SecurityStartTLS = "starttls"
	SecurityTLS      = "tls"
	SecurityNone     = "none"
)

// Environment variable names.
const (
	EnvHost          = "GOKAPI_SMTP_HOST"
	EnvPort          = "GOKAPI_SMTP_PORT"
	EnvSecurity      = "GOKAPI_SMTP_SECURITY"
	EnvAllowInsecure = "GOKAPI_SMTP_ALLOW_INSECURE"
	EnvUsername      = "GOKAPI_SMTP_USERNAME"
	EnvPassword      = "GOKAPI_SMTP_PASSWORD"
	EnvPasswordFile  = "GOKAPI_SMTP_PASSWORD_FILE"
	EnvFrom          = "GOKAPI_SMTP_FROM"
)

const maxSecretBytes = 4096

var (
	// ErrUnconfigured means no SMTP host has been configured.
	ErrUnconfigured = errors.New("smtp is not configured")
	// ErrInvalidConfig means the SMTP configuration cannot be used. Its
	// message names the offending variable but never includes a value.
	ErrInvalidConfig = errors.New("invalid smtp configuration")
)

// Config is a validated SMTP configuration.
type Config struct {
	Host     string
	Port     int
	Security string
	Username string
	password string
	// FromAddress is the bare envelope sender; FromHeader is the encoded header value.
	FromAddress string
	FromHeader  string
}

// NewConfig validates explicit settings, mainly for tests and Load.
func NewConfig(host string, port int, security, username, password, from string, allowInsecure bool) (Config, error) {
	invalid := func(name string) (Config, error) {
		return Config{}, fmt.Errorf("%w: %s", ErrInvalidConfig, name)
	}
	if host == "" {
		return Config{}, ErrUnconfigured
	}
	if !validHost(host) {
		return invalid(EnvHost)
	}
	security = strings.ToLower(security)
	if security == "" {
		security = SecurityStartTLS
	}
	switch security {
	case SecurityStartTLS, SecurityTLS:
	case SecurityNone:
		if !allowInsecure {
			return invalid(EnvAllowInsecure)
		}
		if username != "" || password != "" {
			return invalid(EnvUsername)
		}
	default:
		return invalid(EnvSecurity)
	}
	if port == 0 {
		port = map[string]int{SecurityStartTLS: 587, SecurityTLS: 465, SecurityNone: 25}[security]
	}
	if port < 1 || port > 65535 {
		return invalid(EnvPort)
	}
	if !printable(username) || len(username) > 512 {
		return invalid(EnvUsername)
	}
	if !printable(password) || len(password) > maxSecretBytes || (password != "" && username == "") {
		return invalid(EnvPassword)
	}
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return invalid(EnvFrom)
	}
	address, err := notifystate.NormalizeAddress(sender.Address)
	if err != nil || len(sender.Name) > 128 || strings.IndexFunc(sender.Name, unicode.IsControl) >= 0 {
		return invalid(EnvFrom)
	}
	header := (&mail.Address{Name: sender.Name, Address: address}).String()
	return Config{Host: strings.ToLower(host), Port: port, Security: security, Username: username, password: password,
		FromAddress: address, FromHeader: header}, nil
}

// Load reads the configuration from the environment.
func Load() (Config, error) {
	host := os.Getenv(EnvHost)
	if host == "" {
		return Config{}, ErrUnconfigured
	}
	port := 0
	if raw := os.Getenv(EnvPort); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return Config{}, fmt.Errorf("%w: %s", ErrInvalidConfig, EnvPort)
		}
		port = value
	}
	allowInsecure := false
	if raw := os.Getenv(EnvAllowInsecure); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("%w: %s", ErrInvalidConfig, EnvAllowInsecure)
		}
		allowInsecure = value
	}
	password := os.Getenv(EnvPassword)
	if file := os.Getenv(EnvPasswordFile); file != "" {
		if password != "" {
			return Config{}, fmt.Errorf("%w: %s", ErrInvalidConfig, EnvPasswordFile)
		}
		content, err := readSecretFile(file)
		if err != nil {
			return Config{}, fmt.Errorf("%w: %s", ErrInvalidConfig, EnvPasswordFile)
		}
		password = content
	}
	return NewConfig(host, port, os.Getenv(EnvSecurity), os.Getenv(EnvUsername), password, os.Getenv(EnvFrom), allowInsecure)
}

func readSecretFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxSecretBytes+1))
	if err != nil || len(content) > maxSecretBytes {
		return "", ErrInvalidConfig
	}
	return strings.TrimRight(string(content), "\r\n"), nil
}

// Fingerprint identifies the non-secret parts of the configuration, so a
// changed server, port, mode, sender or account requires a new verification.
func (c Config) Fingerprint() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{c.Host, strconv.Itoa(c.Port), c.Security, c.FromAddress, c.Username}, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// Address returns the host:port dial target.
func (c Config) Address() string { return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) }

func printable(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validHost(host string) bool {
	if len(host) > 253 || strings.ContainsAny(host, "/@[]%") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for _, label := range strings.Split(strings.ToLower(host), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
