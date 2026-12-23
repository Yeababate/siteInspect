package mailer

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func TestMailerEnabledAndNotConfigured(t *testing.T) {
	var nilMailer *Mailer
	if nilMailer.Enabled() {
		t.Fatal("nil mailer should not be enabled")
	}
	if err := nilMailer.Send("user@example.com", "Test", "Hello"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil mailer Send err = %v, want ErrNotConfigured", err)
	}

	missingFrom := New(Config{Host: "smtp.example.com"})
	if missingFrom.Enabled() {
		t.Fatal("mailer without From should not be enabled")
	}
	if err := missingFrom.Send("user@example.com", "Test", "Hello"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("missingFrom Send err = %v, want ErrNotConfigured", err)
	}

	missingHost := New(Config{From: "noreply@example.com"})
	if missingHost.Enabled() {
		t.Fatal("mailer without Host should not be enabled")
	}

	configured := New(Config{Host: "smtp.example.com", From: "SiteInspect <noreply@example.com>"})
	if !configured.Enabled() {
		t.Fatal("configured mailer should be enabled")
	}
	if configured.cfg.Port != "587" {
		t.Fatalf("default port = %q, want 587", configured.cfg.Port)
	}
}

func TestMailerRejectsHeaderCRLFInjection(t *testing.T) {
	cases := []struct {
		name    string
		from    string
		to      string
		subject string
	}{
		{name: "from LF", from: "a@example.com\nBcc: evil@example.com", to: "b@example.com", subject: "Hi"},
		{name: "from CR", from: "a@example.com\rBcc: evil@example.com", to: "b@example.com", subject: "Hi"},
		{name: "to LF", from: "a@example.com", to: "b@example.com\nBcc: evil@example.com", subject: "Hi"},
		{name: "to CRLF", from: "a@example.com", to: "b@example.com\r\nCc: evil@example.com", subject: "Hi"},
		{name: "subject CRLF", from: "a@example.com", to: "b@example.com", subject: "Hi\r\nBcc: evil@example.com"},
		{name: "subject LF", from: "a@example.com", to: "b@example.com", subject: "Hi\nX-Evil: 1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, err := formatMessage(tc.from, tc.to, tc.subject, "body"); err == nil {
				t.Fatalf("expected error for CRLF injection in %s", tc.name)
			}
			m := New(Config{Host: "127.0.0.1", Port: "587", From: tc.from})
			if err := m.Send(tc.to, tc.subject, "body"); err == nil {
				t.Fatalf("Send should reject CRLF injection in %s", tc.name)
			}
		})
	}
}

func TestFormatMessageRFC5322(t *testing.T) {
	fromEnv, toEnv, raw, err := formatMessage(
		"SiteInspect <noreply@example.com>",
		"contractor@example.com",
		"You're invited to SiteInspect",
		"Line 1\nLine 2\r\nLine 3",
	)
	if err != nil {
		t.Fatalf("formatMessage: %v", err)
	}
	if fromEnv != "noreply@example.com" || toEnv != "contractor@example.com" {
		t.Fatalf("unexpected envelopes: from=%q to=%q", fromEnv, toEnv)
	}
	msg := string(raw)
	for _, want := range []string{
		"From: SiteInspect <noreply@example.com>\r\n",
		"To: contractor@example.com\r\n",
		"Subject: You're invited to SiteInspect\r\n",
		"MIME-Version: 1.0\r\n",
		"Content-Type: text/plain; charset=UTF-8\r\n",
		"\r\n\r\nLine 1\r\nLine 2\r\nLine 3\r\n",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("formatted message missing %q:\n%s", want, msg)
		}
	}
}

func TestMailerSendLocalSMTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var (
		received strings.Builder
		errCh    = make(chan error, 1)
	)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()

		writeLine := func(s string) {
			_, _ = conn.Write([]byte(s + "\r\n"))
		}
		writeLine("220 localhost ESMTP")
		sc := bufio.NewScanner(conn)
		inData := false
		for sc.Scan() {
			line := sc.Text()
			if inData {
				if line == "." {
					inData = false
					writeLine("250 OK")
					continue
				}
				received.WriteString(line + "\n")
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				writeLine("250-localhost")
				writeLine("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				writeLine("250 OK")
			case strings.HasPrefix(upper, "RCPT TO:"):
				writeLine("250 OK")
			case upper == "DATA":
				inData = true
				writeLine("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				writeLine("221 Bye")
				errCh <- nil
				return
			default:
				writeLine("250 OK")
			}
		}
		errCh <- sc.Err()
	}()

	_, port, _ := net.SplitHostPort(ln.Addr().String())
	m := New(Config{
		Host: "127.0.0.1",
		Port: port,
		From: "SiteInspect <noreply@example.com>",
	})
	if err := m.Send("bob@example.com", "Invite", "Accept here: http://localhost/invite?token=abc"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if srvErr := <-errCh; srvErr != nil {
		t.Fatalf("mock smtp error: %v", srvErr)
	}
	body := received.String()
	if !strings.Contains(body, "Subject: Invite") || !strings.Contains(body, "Accept here: http://localhost/invite?token=abc") {
		t.Fatalf("unexpected SMTP payload:\n%s", body)
	}
}

func TestIsLoopbackHost(t *testing.T) {
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"localhost", true},
		{"LOCALHOST", true},
		{"127.0.0.1", true},
		{"127.0.1.1", true},
		{"::1", true},
		{"[::1]", true},
		{"smtp.example.com", false},
		{"10.0.0.5", false},
		{"192.168.1.10", false},
	} {
		if got := isLoopbackHost(tc.host); got != tc.want {
			t.Errorf("isLoopbackHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestMailerRejectsPlaintextOnNonLoopbackHost(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	sawMailFrom := make(chan bool, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			sawMailFrom <- false
			return
		}
		defer conn.Close()
		writeLine := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		writeLine("220 smtp.example.com ESMTP")
		sc := bufio.NewScanner(conn)
		mailed := false
		for sc.Scan() {
			upper := strings.ToUpper(sc.Text())
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				writeLine("250-smtp.example.com")
				writeLine("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				mailed = true
				writeLine("250 OK")
			case upper == "QUIT":
				writeLine("221 Bye")
				sawMailFrom <- mailed
				return
			default:
				writeLine("250 OK")
			}
		}
		sawMailFrom <- mailed
	}()

	m := New(Config{
		Host: "smtp.example.com",
		Port: "587",
		From: "SiteInspect <noreply@example.com>",
	})
	m.dialTimeout = func(network, _ string, timeout time.Duration) (net.Conn, error) {
		return net.DialTimeout(network, ln.Addr().String(), timeout)
	}

	err = m.Send("bob@example.com", "Reset", "Reset link")
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected STARTTLS refusal error, got: %v", err)
	}
	if <-sawMailFrom {
		t.Fatal("mailer must not send MAIL FROM over plaintext to non-loopback host")
	}
}

func TestMailerAcceptsSTARTTLSOnNonLoopbackHost(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "smtp.example.com"},
		DNSNames:     []string{"smtp.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	serverTLS := &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
		MinVersion:   tls.VersionTLS12,
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var (
		received strings.Builder
		upgraded bool
		errCh    = make(chan error, 1)
	)
	go func() {
		rawConn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		var conn net.Conn = rawConn
		defer func() { _ = conn.Close() }()

		writeLine := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		writeLine("220 smtp.example.com ESMTP")
		sc := bufio.NewScanner(conn)
		inData := false
		for sc.Scan() {
			line := sc.Text()
			if inData {
				if line == "." {
					inData = false
					writeLine("250 OK")
					continue
				}
				received.WriteString(line + "\n")
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"):
				writeLine("250-smtp.example.com")
				if !upgraded {
					writeLine("250-STARTTLS")
				}
				writeLine("250 OK")
			case upper == "STARTTLS":
				writeLine("220 Ready to start TLS")
				tlsConn := tls.Server(conn, serverTLS)
				if err := tlsConn.Handshake(); err != nil {
					errCh <- err
					return
				}
				conn = tlsConn
				upgraded = true
				sc = bufio.NewScanner(conn)
			case strings.HasPrefix(upper, "MAIL FROM:"):
				writeLine("250 OK")
			case strings.HasPrefix(upper, "RCPT TO:"):
				writeLine("250 OK")
			case upper == "DATA":
				inData = true
				writeLine("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				writeLine("221 Bye")
				errCh <- nil
				return
			default:
				writeLine("250 OK")
			}
		}
		errCh <- sc.Err()
	}()

	m := New(Config{
		Host: "smtp.example.com",
		Port: "587",
		From: "SiteInspect <noreply@example.com>",
	})
	m.dialTimeout = func(network, _ string, timeout time.Duration) (net.Conn, error) {
		return net.DialTimeout(network, ln.Addr().String(), timeout)
	}
	m.tlsConfig = &tls.Config{
		ServerName: "smtp.example.com",
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	}

	if err := m.Send("bob@example.com", "Secure Invite", "Hello over STARTTLS"); err != nil {
		t.Fatalf("Send over STARTTLS: %v", err)
	}
	if srvErr := <-errCh; srvErr != nil {
		t.Fatalf("mock STARTTLS server error: %v", srvErr)
	}
	if !upgraded || !strings.Contains(received.String(), "Hello over STARTTLS") {
		t.Fatalf("expected upgraded STARTTLS delivery, upgraded=%v body=%q", upgraded, received.String())
	}
}
