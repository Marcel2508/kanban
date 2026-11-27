// Package mail sends plain-text e-mails over SMTP.
//
// Layout:
//   - settings.go   SMTP configuration (admin menu → E-Mail)
//   - message.go    RFC 5322 rendering (encoded subject, quoted-printable body,
//     header-injection protection)
//   - transport.go  Transport interface and the SMTP implementation
//     (STARTTLS, implicit TLS or plain)
//   - mailer.go     Mailer: background queue with retries, synchronous delivery, Outbox
//
// What to send and to whom (and the per-language templates) is decided by the notification
// code in the app package.
package mail

// Security modes for the SMTP connection.
const (
	SecuritySTARTTLS = "starttls" // plain connection upgraded with STARTTLS (port 587)
	SecurityTLS      = "tls"      // implicit TLS (port 465)
	SecurityNone     = "none"     // unencrypted (local relays only)
)

// Settings is the SMTP configuration (admin menu → E-Mail).
type Settings struct {
	Host, Security, User, Password, From, AppName string
	Port                                          int
}

// Configured reports whether host and sender are set.
func (s Settings) Configured() bool { return s.Host != "" && s.From != "" }
