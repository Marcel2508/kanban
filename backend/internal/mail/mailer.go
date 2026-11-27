package mail

import (
	"errors"
	"fmt"
	"log"
	"net/mail"
	"sync"
	"time"
)

// Outbox accepts messages for background delivery. *Mailer implements it; tests record.
type Outbox interface {
	Enqueue(Message)
}

// Mailer delivers messages. Enqueued messages are sent by Run in the background (with
// retries); Deliver sends synchronously (test e-mails). Settings are read on every
// delivery, so changes in the admin menu apply without a restart.
type Mailer struct {
	conf      func() Settings
	transport Transport
	queue     chan Message

	attempts    int                             // delivery attempts per queued message
	retryDelay  func(attempt int) time.Duration // wait after a failed attempt (0-based)
	stopTimeout time.Duration                   // how long Stop waits for the queue to drain
	now         func() time.Time

	wg     sync.WaitGroup
	mu     sync.RWMutex // guards closed; Enqueue must never send on a closed queue
	closed bool
}

var _ Outbox = (*Mailer)(nil)

// New returns a mailer that sends over SMTP and reads its settings from conf on every delivery.
func New(conf func() Settings) *Mailer {
	return newMailer(conf, SMTPTransport{}, 500)
}

func newMailer(conf func() Settings, t Transport, queueSize int) *Mailer {
	return &Mailer{
		conf:        conf,
		transport:   t,
		queue:       make(chan Message, queueSize),
		attempts:    3,
		retryDelay:  func(attempt int) time.Duration { return time.Duration(attempt+1) * 5 * time.Second },
		stopTimeout: 10 * time.Second,
		now:         time.Now,
	}
}

// Configured reports whether SMTP host and sender are set.
func (m *Mailer) Configured() bool { return m.conf().Configured() }

// Start runs the delivery loop in a new goroutine. Prefer it over `go m.Run()`: the loop is
// registered before Start returns, so a later Stop reliably waits for queued messages.
func (m *Mailer) Start() {
	m.wg.Add(1)
	go m.loop()
}

// Run delivers queued messages until Stop is called (blocking). Deprecated in favour of
// Start: with `go m.Run()` a Stop issued before the goroutine runs may not wait.
func (m *Mailer) Run() {
	m.wg.Add(1)
	m.loop()
}

func (m *Mailer) loop() {
	defer m.wg.Done()
	for msg := range m.queue {
		var err error
		for attempt := 0; attempt < m.attempts; attempt++ {
			if err = m.Deliver(msg); err == nil {
				break
			}
			if attempt < m.attempts-1 {
				time.Sleep(m.retryDelay(attempt))
			}
		}
		if err != nil {
			log.Printf("mail to %s failed: %v", msg.To, err)
		}
	}
}

// Stop closes the queue and waits (bounded) until queued messages are delivered.
func (m *Mailer) Stop() {
	m.mu.Lock()
	if !m.closed {
		m.closed = true
		close(m.queue)
	}
	m.mu.Unlock()
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(m.stopTimeout):
	}
}

// Enqueue queues a message for background delivery. It is dropped (and logged) when SMTP
// is not configured, the mailer is stopped or the queue is full; it never blocks.
func (m *Mailer) Enqueue(msg Message) {
	if !m.Configured() {
		log.Printf("smtp not configured, skipping mail to %s: %s", msg.To, msg.Subject)
		return
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		log.Printf("mailer stopped, dropping mail to %s", msg.To)
		return
	}
	select {
	case m.queue <- msg:
	default:
		log.Printf("mail queue full, dropping mail to %s", msg.To)
	}
}

// Deliver sends a message synchronously with the current settings.
func (m *Mailer) Deliver(msg Message) error {
	return m.DeliverWith(m.conf(), msg)
}

// DeliverWith sends a message synchronously with explicit settings.
func (m *Mailer) DeliverWith(s Settings, msg Message) error {
	if !s.Configured() {
		return errors.New("SMTP is not configured")
	}
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return fmt.Errorf("invalid sender address: %w", err)
	}
	to, err := mail.ParseAddress(msg.To)
	if err != nil {
		return fmt.Errorf("invalid recipient address: %w", err)
	}
	msg.To = to.Address
	return m.transport.Send(s, from.Address, to.Address, render(s.AppName, from, msg, m.now()))
}

// Build renders msg with the current settings' app name (see BuildWith).
func (m *Mailer) Build(from *mail.Address, msg Message) []byte {
	return m.BuildWith(m.conf().AppName, from, msg)
}

// BuildWith renders the RFC 5322 message; appName is the From display name when the
// address has none.
func (m *Mailer) BuildWith(appName string, from *mail.Address, msg Message) []byte {
	return render(appName, from, msg, m.now())
}
