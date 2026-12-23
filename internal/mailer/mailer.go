package mailer

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// ErrNotConfigured is returned when Send is called without an SMTP host and sender address.
var ErrNotConfigured = errors.New("smtp mailer is not configured")

// Config holds SMTP connection and sender settings.
type Config struct {
	Host     string
	Port     string
	Username string
	Password string
	From     string
}

// Mailer sends plain-text transactional emails over SMTP using only the Go standard library.
type Mailer struct {
	cfg         Config
	dialTimeout func(network, addr string, timeout time.Duration) (net.Conn, error)
	tlsConfig   *tls.Config
}

// New constructs a Mailer from cfg, defaulting Port to "587" when omitted.
func New(cfg Config) *Mailer {
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.Port = strings.TrimSpace(cfg.Port)
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.From = strings.TrimSpace(cfg.From)
	if cfg.Port == "" {
		cfg.Port = "587"
	}
	return &Mailer{
		cfg:         cfg,
		dialTimeout: net.DialTimeout,
	}
}

// Enabled reports whether SMTP host and sender address are configured.
func (m *Mailer) Enabled() bool {
	return m != nil && m.cfg.Host != "" && m.cfg.From != ""
}

// Send delivers a plain-text email to the specified recipient via SMTP.
func (m *Mailer) Send(to, subject, body string) error {
	if !m.Enabled() {
		return ErrNotConfigured
	}
	fromAddr, toAddr, msg, err := formatMessage(m.cfg.From, to, subject, body)
	if err != nil {
		return err
	}

	addr := net.JoinHostPort(m.cfg.Host, m.cfg.Port)
	tlsCfg := &tls.Config{
		ServerName: m.cfg.Host,
		MinVersion: tls.VersionTLS12,
	}
	if m.tlsConfig != nil {
		tlsCfg = m.tlsConfig.Clone()
		if tlsCfg.ServerName == "" {
			tlsCfg.ServerName = m.cfg.Host
		}
		if tlsCfg.MinVersion < tls.VersionTLS12 {
			tlsCfg.MinVersion = tls.VersionTLS12
		}
	}
	var client *smtp.Client
	if m.cfg.Port == "465" {
		dialer := &net.Dialer{Timeout: 10 * time.Second}
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
		if err != nil {
			return fmt.Errorf("smtp tls dial: %w", err)
		}
		client, err = smtp.NewClient(conn, m.cfg.Host)
		if err != nil {
			conn.Close()
			return fmt.Errorf("smtp client: %w", err)
		}
	} else {
		dialFn := m.dialTimeout
		if dialFn == nil {
			dialFn = net.DialTimeout
		}
		conn, err := dialFn("tcp", addr, 10*time.Second)
		if err != nil {
			return fmt.Errorf("smtp dial: %w", err)
		}
		client, err = smtp.NewClient(conn, m.cfg.Host)
		if err != nil {
			conn.Close()
			return fmt.Errorf("smtp client: %w", err)
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				client.Close()
				return fmt.Errorf("smtp starttls: %w", err)
			}
		} else if !isLoopbackHost(m.cfg.Host) {
			client.Close()
			return fmt.Errorf("smtp server %s does not advertise STARTTLS; refusing plaintext connection", m.cfg.Host)
		}
	}
	defer client.Close()

	if m.cfg.Username != "" {
		auth := smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(fromAddr); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := client.Rcpt(toAddr); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		w.Close()
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}
	return nil
}

func formatMessage(from, to, subject, body string) (fromEnvelope string, toEnvelope string, msg []byte, err error) {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	subject = strings.TrimSpace(subject)

	if hasCRLF(from) || hasCRLF(to) || hasCRLF(subject) {
		return "", "", nil, errors.New("smtp header fields must not contain CR or LF characters")
	}
	if from == "" || to == "" {
		return "", "", nil, errors.New("smtp from and to addresses are required")
	}
	parsedFrom, err := mail.ParseAddress(from)
	if err != nil {
		return "", "", nil, fmt.Errorf("invalid smtp from address: %w", err)
	}
	parsedTo, err := mail.ParseAddress(to)
	if err != nil {
		return "", "", nil, fmt.Errorf("invalid smtp to address: %w", err)
	}

	normalizedBody := strings.ReplaceAll(body, "\r\n", "\n")
	normalizedBody = strings.ReplaceAll(normalizedBody, "\r", "\n")
	normalizedBody = strings.ReplaceAll(normalizedBody, "\n", "\r\n")

	var b strings.Builder
	b.WriteString("From: ")
	b.WriteString(from)
	b.WriteString("\r\nTo: ")
	b.WriteString(parsedTo.Address)
	b.WriteString("\r\nSubject: ")
	b.WriteString(subject)
	b.WriteString("\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n")
	b.WriteString(normalizedBody)
	if !strings.HasSuffix(normalizedBody, "\r\n") {
		b.WriteString("\r\n")
	}
	return parsedFrom.Address, parsedTo.Address, []byte(b.String()), nil
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func hasCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}
