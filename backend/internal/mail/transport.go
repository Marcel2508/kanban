package mail

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"time"
)

// Transport delivers one rendered message. SMTPTransport is the production
// implementation; tests use a fake.
type Transport interface {
	Send(s Settings, from, to string, msg []byte) error
}

// SMTPTransport sends over SMTP with the security mode from the settings
// (SecuritySTARTTLS, SecurityTLS or SecurityNone).
type SMTPTransport struct {
	// DialTimeout bounds connecting (default 20 s); Timeout bounds the whole conversation
	// (default 60 s).
	DialTimeout, Timeout time.Duration
	// TLSConfig returns the TLS configuration for a host. nil means system roots with
	// TLS 1.2 or newer (tests inject their own CA here).
	TLSConfig func(host string) *tls.Config
}

func (t SMTPTransport) tlsConfig(host string) *tls.Config {
	if t.TLSConfig != nil {
		return t.TLSConfig(host)
	}
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

// Send connects, optionally upgrades/authenticates and delivers msg to a single recipient.
func (t SMTPTransport) Send(s Settings, from, to string, msg []byte) error {
	dialTimeout, timeout := t.DialTimeout, t.Timeout
	if dialTimeout <= 0 {
		dialTimeout = 20 * time.Second
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	host := s.Host
	addr := net.JoinHostPort(host, strconv.Itoa(s.Port))
	dialer := &net.Dialer{Timeout: dialTimeout}

	var conn net.Conn
	var err error
	if s.Security == SecurityTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, t.tlsConfig(host))
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if s.Security == SecuritySTARTTLS {
		if err := c.StartTLS(t.tlsConfig(host)); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if s.User != "" {
		// PlainAuth refuses to send credentials over an unencrypted non-localhost connection.
		if err := c.Auth(smtp.PlainAuth("", s.User, s.Password, host)); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(msg); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}
