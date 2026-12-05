// Package mail sends the module's e-mail over SMTP, one message at a time in
// the background, so a slow mail server never holds up a page.
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
)

// Message is one e-mail.
type Message struct {
	To      []string
	Subject string
	Body    string
	// ID is this message's Message-ID, such as <pr-abc@print.example>. Empty
	// makes one up.
	ID string
	// Thread is the Message-ID this message answers, so a mail program
	// files it under the first message of the request.
	Thread string
}

// Mailer sends messages with the current settings.
type Mailer struct {
	settings func() settings.Values
	log      func(format string, args ...any)
	queue    chan Message
}

// New starts a mailer. It stops when ctx ends.
func New(ctx context.Context, current func() settings.Values, log func(string, ...any)) *Mailer {
	m := &Mailer{settings: current, log: log, queue: make(chan Message, 256)}

	go m.run(ctx)

	return m
}

// Enabled is whether a mail server is set.
func (m *Mailer) Enabled() bool { return m != nil && m.settings().MailEnabled() }

// Send queues a message. It answers false when no mail server is set or the
// queue is full.
func (m *Mailer) Send(msg Message) bool {
	if !m.Enabled() || len(msg.To) == 0 {
		return false
	}

	select {
	case m.queue <- msg:
		return true
	default:
		m.log("print-requests: the mail queue is full, a message to %v is dropped\n", msg.To)

		return false
	}
}

func (m *Mailer) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-m.queue:
			var err error

			for attempt := range 3 {
				if err = deliver(m.settings(), msg); err == nil {
					break
				}

				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Duration(attempt+1) * 10 * time.Second):
				}
			}

			if err != nil {
				m.log("print-requests: mail to %v failed: %v\n", msg.To, err)
			}
		}
	}
}

// Check connects to the mail server and signs in, without sending anything.
func Check(values settings.Values) error {
	client, err := dial(values)
	if err != nil {
		return err
	}

	defer client.Close()

	return client.Quit()
}

func deliver(values settings.Values, msg Message) error {
	from, err := mail.ParseAddress(values.SMTPFrom)
	if err != nil {
		return fmt.Errorf("smtp_from %q is not an address: %w", values.SMTPFrom, err)
	}

	client, err := dial(values)
	if err != nil {
		return err
	}

	defer client.Close()

	if err = client.Mail(from.Address); err != nil {
		return fmt.Errorf("MAIL FROM: %w", err)
	}

	for _, to := range msg.To {
		if err = client.Rcpt(to); err != nil {
			return fmt.Errorf("RCPT TO %s: %w", to, err)
		}
	}

	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("DATA: %w", err)
	}

	if _, err = writer.Write(render(from, msg)); err != nil {
		return fmt.Errorf("write the message: %w", err)
	}

	if err = writer.Close(); err != nil {
		return fmt.Errorf("end the message: %w", err)
	}

	return client.Quit()
}

func dial(values settings.Values) (*smtp.Client, error) {
	address := net.JoinHostPort(values.SMTPHost, strconv.Itoa(values.SMTPPort))
	config := &tls.Config{ServerName: values.SMTPHost, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{Timeout: 20 * time.Second}

	var (
		conn net.Conn
		err  error
	)

	if values.SMTPPort == 465 {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, config)
	} else {
		conn, err = dialer.Dial("tcp", address)
	}

	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", address, err)
	}

	_ = conn.SetDeadline(time.Now().Add(time.Minute))

	client, err := smtp.NewClient(conn, values.SMTPHost)
	if err != nil {
		conn.Close()

		return nil, fmt.Errorf("greet %s: %w", address, err)
	}

	if values.SMTPPort != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err = client.StartTLS(config); err != nil {
				client.Close()

				return nil, fmt.Errorf("STARTTLS: %w", err)
			}
		} else if values.SMTPUsername != "" {
			client.Close()

			return nil, errors.New("the server offers no STARTTLS, and the module does not send a password in the clear")
		}
	}

	if values.SMTPUsername != "" {
		if err = client.Auth(smtp.PlainAuth("", values.SMTPUsername, values.SMTPPassword, values.SMTPHost)); err != nil {
			client.Close()

			return nil, fmt.Errorf("sign in as %s: %w", values.SMTPUsername, err)
		}
	}

	return client, nil
}

func render(from *mail.Address, msg Message) []byte {
	var b strings.Builder

	header := func(key, value string) { fmt.Fprintf(&b, "%s: %s\r\n", key, value) }

	header("From", from.String())
	header("To", strings.Join(msg.To, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	header("Date", time.Now().Format(time.RFC1123Z))
	id := msg.ID
	if id == "" {
		id = fmt.Sprintf("<%d.pr@%s>", time.Now().UnixNano(), domainOf(from.Address))
	}

	header("Message-ID", id)

	if msg.Thread != "" && msg.Thread != id {
		header("In-Reply-To", msg.Thread)
		header("References", msg.Thread)
	}
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "8bit")
	header("Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(msg.Body, "\r\n", "\n"), "\n", "\r\n"))
	b.WriteString("\r\n")

	return []byte(b.String())
}

func domainOf(address string) string {
	if at := strings.LastIndexByte(address, '@'); at >= 0 {
		return address[at+1:]
	}

	return "localhost"
}

// ThreadID answers a Message-ID for the first message about a request.
func ThreadID(requestID, from string) string {
	domain := "localhost"
	if parsed, err := mail.ParseAddress(from); err == nil {
		domain = domainOf(parsed.Address)
	}

	return fmt.Sprintf("<request-%s@%s>", requestID, domain)
}

// ValidAddress answers the address in its plain form, or an error.
func ValidAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 254 || strings.ContainsAny(raw, "\r\n<>,; ") {
		return "", errors.New("that is not an e-mail address")
	}

	parsed, err := mail.ParseAddress(raw)
	if err != nil || parsed.Address != raw || !strings.Contains(raw[strings.LastIndexByte(raw, '@')+1:], ".") {
		return "", errors.New("that is not an e-mail address")
	}

	return strings.ToLower(raw), nil
}
