package mail

// SMTPTransport against an in-process fake SMTP server: plain, STARTTLS and implicit TLS
// (self-signed certificate trusted via SMTPTransport.TLSConfig), with AUTH PLAIN.

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type smtpServer struct {
	t        *testing.T
	ln       net.Listener
	tlsConf  *tls.Config
	mu       sync.Mutex
	from, to string
	data     string
	auth     string // decoded AUTH PLAIN payload
	tlsUsed  bool
}

func (s *smtpServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func startSMTP(t *testing.T, implicitTLS bool, cert tls.Certificate) *smtpServer {
	t.Helper()
	s := &smtpServer{t: t, tlsConf: &tls.Config{Certificates: []tls.Certificate{cert}}}
	var err error
	if implicitTLS {
		s.ln, err = tls.Listen("tcp", "127.0.0.1:0", s.tlsConf)
	} else {
		s.ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	go func() {
		for {
			c, err := s.ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c, implicitTLS)
		}
	}()
	return s
}

func (s *smtpServer) serve(c net.Conn, isTLS bool) {
	defer c.Close()
	r, w := bufio.NewReader(c), bufio.NewWriter(c)
	say := func(line string) { w.WriteString(line + "\r\n"); w.Flush() }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		switch cmd {
		case "EHLO", "HELO":
			if isTLS {
				say("250-fake\r\n250 AUTH PLAIN")
			} else {
				say("250-fake\r\n250-STARTTLS\r\n250 AUTH PLAIN")
			}
		case "STARTTLS":
			say("220 go ahead")
			tc := tls.Server(c, s.tlsConf)
			if err := tc.Handshake(); err != nil {
				return
			}
			c, isTLS = tc, true
			r, w = bufio.NewReader(c), bufio.NewWriter(c)
			s.mu.Lock()
			s.tlsUsed = true
			s.mu.Unlock()
		case "AUTH":
			parts := strings.Fields(line)
			if len(parts) == 3 {
				b, _ := base64.StdEncoding.DecodeString(parts[2])
				s.mu.Lock()
				s.auth = string(b)
				s.mu.Unlock()
			}
			say("235 ok")
		case "MAIL":
			s.mu.Lock()
			s.from = line
			s.mu.Unlock()
			say("250 ok")
		case "RCPT":
			s.mu.Lock()
			s.to = line
			s.mu.Unlock()
			say("250 ok")
		case "DATA":
			say("354 send")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = b.String()
			s.mu.Unlock()
			say("250 queued")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("502 unknown")
		}
	}
}

func selfSigned(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

func TestSMTPTransportModes(t *testing.T) {
	cert, pool := selfSigned(t)
	tr := SMTPTransport{TLSConfig: func(host string) *tls.Config {
		return &tls.Config{ServerName: host, RootCAs: pool, MinVersion: tls.VersionTLS12}
	}}
	for _, c := range []struct {
		security string
		implicit bool
		wantTLS  bool
	}{
		{SecurityNone, false, false},
		{SecuritySTARTTLS, false, true},
		{SecurityTLS, true, true},
	} {
		t.Run(c.security, func(t *testing.T) {
			srv := startSMTP(t, c.implicit, cert)
			m := newMailer(func() Settings {
				return Settings{Host: "127.0.0.1", Port: srv.port(), Security: c.security, User: "u", Password: "p", From: "Kanban <k@example.com>", AppName: "Kanban"}
			}, tr, 1)
			if err := m.Deliver(Message{To: "anna@example.com", Subject: "Grüße", Body: "Hallo ✓"}); err != nil {
				t.Fatal(err)
			}
			srv.mu.Lock()
			defer srv.mu.Unlock()
			if !strings.Contains(srv.from, "<k@example.com>") || !strings.Contains(srv.to, "<anna@example.com>") {
				t.Errorf("envelope from %q to %q", srv.from, srv.to)
			}
			if srv.auth != "\x00u\x00p" {
				t.Errorf("auth payload %q", srv.auth)
			}
			if c.security == SecuritySTARTTLS && !srv.tlsUsed {
				t.Error("STARTTLS not used")
			}
			if !strings.Contains(srv.data, "Subject: =?utf-8?q?Gr=C3=BC=C3=9Fe?=") || !strings.Contains(srv.data, "Hallo =E2=9C=93") {
				t.Errorf("data:\n%s", srv.data)
			}
		})
	}
}

func TestSMTPTransportRejectsUntrustedCert(t *testing.T) {
	cert, _ := selfSigned(t)
	srv := startSMTP(t, false, cert)
	m := newMailer(func() Settings {
		return Settings{Host: "127.0.0.1", Port: srv.port(), Security: SecuritySTARTTLS, From: "k@example.com"}
	}, SMTPTransport{DialTimeout: 2 * time.Second, Timeout: 5 * time.Second}, 1)
	if err := m.Deliver(Message{To: "a@example.com"}); err == nil || !strings.Contains(err.Error(), "starttls") {
		t.Fatalf("self-signed certificate accepted with system roots: %v", err)
	}
}

func TestSMTPTransportUnreachable(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	m := newMailer(func() Settings {
		return Settings{Host: "127.0.0.1", Port: port, Security: SecurityNone, From: "k@example.com"}
	}, SMTPTransport{DialTimeout: time.Second}, 1)
	if err := m.Deliver(Message{To: "a@example.com"}); err == nil {
		t.Fatal("delivery to a closed port succeeded")
	}
}
