package mail

import (
	"context"
	"mime"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/fakesmtp"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
)

func valuesFor(server *fakesmtp.Server) settings.Values {
	return settings.Values{Sent: settings.Sent{
		ServiceName: "Print service", SMTPHost: server.Host, SMTPPort: server.Port, SMTPFrom: "Print service <print@example.edu>",
	}}
}

func TestRenderHeaders(t *testing.T) {
	from, _ := mail.ParseAddress("Print service <print@example.edu>")

	raw := string(render(from, Message{
		To: []string{"alice@example.edu", "bob@example.edu"}, Subject: "Ihre Anfrage ist fertig – #0001",
		Body: "Line one\nLine two\r\nLine three",
	}))

	head, body, ok := strings.Cut(raw, "\r\n\r\n")
	if !ok {
		t.Fatalf("no blank line between the headers and the body:\n%q", raw)
	}

	for _, want := range []string{
		"From: \"Print service\" <print@example.edu>",
		"To: alice@example.edu, bob@example.edu",
		"Subject: =?utf-8?q?",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: 8bit",
		"Auto-Submitted: auto-generated",
		"Date: ",
	} {
		if !strings.Contains(head, want) {
			t.Errorf("missing %q in:\n%s", want, head)
		}
	}

	// A Message-ID is made up at the sender's domain, and nothing answers.
	if !strings.Contains(head, ".pr@example.edu>") || strings.Contains(head, "In-Reply-To") || strings.Contains(head, "References") {
		t.Errorf("headers:\n%s", head)
	}

	subject := ""
	for _, line := range strings.Split(head, "\r\n") {
		if value, ok := strings.CutPrefix(line, "Subject: "); ok {
			subject = value
		}
	}

	decoded, err := new(mime.WordDecoder).DecodeHeader(subject)
	if err != nil || decoded != "Ihre Anfrage ist fertig – #0001" {
		t.Errorf("the subject reads %q (%v)", decoded, err)
	}

	if body != "Line one\r\nLine two\r\nLine three\r\n" {
		t.Errorf("the body is %q", body)
	}

	for _, line := range strings.Split(strings.TrimSuffix(raw, "\r\n"), "\r\n") {
		if strings.Contains(line, "\n") {
			t.Fatalf("a bare LF in %q", line)
		}
	}
}

func TestAMessageThatIsTheThreadDoesNotAnswerItself(t *testing.T) {
	from, _ := mail.ParseAddress("print@example.edu")
	thread := "<request-r1@example.edu>"

	cases := []struct {
		name   string
		msg    Message
		answer bool
	}{
		{"the first message", Message{ID: thread, Thread: thread}, false},
		{"a reply", Message{ID: "<reply@example.edu>", Thread: thread}, true},
		{"a reply with a made-up id", Message{Thread: thread}, true},
		{"no thread", Message{ID: "<x@example.edu>"}, false},
	}

	for _, c := range cases {
		c.msg.To = []string{"alice@example.edu"}
		raw := string(render(from, c.msg))

		if got := strings.Contains(raw, "In-Reply-To: "+thread+"\r\n") && strings.Contains(raw, "References: "+thread+"\r\n"); got != c.answer {
			t.Errorf("%s: answers the thread %v, want %v:\n%s", c.name, got, c.answer, raw)
		}
	}
}

func TestThreadIDAndDomain(t *testing.T) {
	cases := map[string]string{
		"Print service <print@example.edu>": "<request-r1@example.edu>",
		"print@dept.example.com":            "<request-r1@dept.example.com>",
		"not an address":                    "<request-r1@localhost>",
		"":                                  "<request-r1@localhost>",
	}

	for from, want := range cases {
		if got := ThreadID("r1", from); got != want {
			t.Errorf("ThreadID(%q) = %q, want %q", from, got, want)
		}
	}

	if domainOf("nobody") != "localhost" || domainOf("a@b.example") != "b.example" {
		t.Fatal("domainOf")
	}
}

func TestValidAddressTable(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"alice@example.edu", "alice@example.edu", true},
		{"  Alice.Example+print@Dept.Example.EDU ", "alice.example+print@dept.example.edu", true},
		{"", "", false},
		{"alice", "", false},
		{"alice@localhost", "", false},
		{"Alice Example <alice@example.edu>", "", false},
		{"alice@example.edu\nBcc: mallory@example.com", "", false},
		{"alice@example.edu;bob@example.edu", "", false},
		{"alice@@example.edu", "", false},
		{strings.Repeat("a", 250) + "@example.edu", "", false},
	}

	for _, c := range cases {
		got, err := ValidAddress(c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("ValidAddress(%q) = %q, %v", c.in, got, err)
		}
	}
}

func TestSendRefusesWithoutAServerOrRecipients(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var nilMailer *Mailer
	if nilMailer.Enabled() || nilMailer.Send(Message{To: []string{"a@example.edu"}}) {
		t.Fatal("a nil mailer sends")
	}

	off := New(ctx, func() settings.Values { return settings.Defaults() }, t.Logf)
	if off.Enabled() || off.Send(Message{To: []string{"alice@example.edu"}, Subject: "S"}) {
		t.Fatal("a mailer with no server takes a message")
	}

	server := fakesmtp.Start(t)
	on := New(ctx, func() settings.Values { return valuesFor(server) }, t.Logf)

	if !on.Enabled() || on.Send(Message{Subject: "nobody"}) {
		t.Fatal("a message with no recipient was taken")
	}

	server.None(t, 100*time.Millisecond)
}

func TestAFullQueueDropsTheMessage(t *testing.T) {
	server := fakesmtp.Start(t)

	var (
		mu     sync.Mutex
		logged []string
	)

	// No goroutine reads this queue, so it is always full.
	m := &Mailer{
		settings: func() settings.Values { return valuesFor(server) },
		log: func(format string, args ...any) {
			mu.Lock()
			defer mu.Unlock()

			logged = append(logged, format)
		},
		queue: make(chan Message),
	}

	if m.Send(Message{To: []string{"alice@example.edu"}}) {
		t.Fatal("a full queue took a message")
	}

	if len(logged) != 1 || !strings.Contains(logged[0], "queue is full") {
		t.Fatalf("logged %v", logged)
	}
}

func TestTheMailerDeliversThroughTheServer(t *testing.T) {
	server := fakesmtp.Start(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	m := New(ctx, func() settings.Values { return valuesFor(server) }, t.Logf)

	if !m.Send(Message{To: []string{"alice@example.edu"}, Subject: "[Print service] #0001 bracket", Body: "Hi Alice,\n\nIt is ready.", ID: "<request-r1@example.edu>"}) {
		t.Fatal("the message was not queued")
	}

	msg := server.Next(t, 10*time.Second)
	if msg.From != "print@example.edu" || len(msg.To) != 1 || msg.To[0] != "alice@example.edu" {
		t.Fatalf("envelope %+v", msg)
	}

	if msg.Header("Message-ID") != "<request-r1@example.edu>" || !strings.Contains(msg.Header("Subject"), "#0001") ||
		!strings.Contains(msg.Body(), "Hi Alice,\r\n\r\nIt is ready.") {
		t.Fatalf("message %q", msg.Data)
	}
}

func TestDeliverRefuses(t *testing.T) {
	server := fakesmtp.Start(t)
	server.Reject["nobody@example.edu"] = true

	bad := valuesFor(server)
	bad.SMTPFrom = "not an address"

	if err := deliver(bad, Message{To: []string{"alice@example.edu"}}); err == nil || !strings.Contains(err.Error(), "smtp_from") {
		t.Fatalf("a bad smtp_from answered %v", err)
	}

	err := deliver(valuesFor(server), Message{To: []string{"alice@example.edu", "nobody@example.edu"}})
	if err == nil || !strings.Contains(err.Error(), "RCPT TO nobody@example.edu") {
		t.Fatalf("a rejected recipient answered %v", err)
	}

	server.None(t, 100*time.Millisecond)

	if err = deliver(valuesFor(server), Message{To: []string{"alice@example.edu"}, Thread: "<request-r1@example.edu>"}); err != nil {
		t.Fatal(err)
	}

	if msg := server.Next(t, 5*time.Second); msg.Header("In-Reply-To") != "<request-r1@example.edu>" {
		t.Fatalf("the reply is %q", msg.Data)
	}
}

func TestCheck(t *testing.T) {
	server := fakesmtp.Start(t)

	if err := Check(valuesFor(server)); err != nil {
		t.Fatalf("a working server answered %v", err)
	}

	// A password is never sent over a connection without STARTTLS.
	withUser := valuesFor(server)
	withUser.SMTPUsername, withUser.SMTPPassword = "print", "secret"

	if err := Check(withUser); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("a password in the clear answered %v", err)
	}

	// A port nobody listens on.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	closed := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	gone := valuesFor(server)
	gone.SMTPPort = closed

	if err = Check(gone); err == nil || !strings.Contains(err.Error(), "connect to") {
		t.Fatalf("a closed port answered %v", err)
	}
}

// A server that does not speak SMTP fails the greeting.
func TestCheckRefusesAServerThatDoesNotGreet(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}

		_, _ = conn.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
		_ = conn.Close()
	}()

	values := settings.Values{Sent: settings.Sent{SMTPHost: "127.0.0.1", SMTPPort: listener.Addr().(*net.TCPAddr).Port, SMTPFrom: "print@example.edu"}}
	if err = Check(values); err == nil || !strings.Contains(err.Error(), "greet") {
		t.Fatalf("a server that does not greet answered %v", err)
	}
}

// A message that cannot be delivered does not keep the mailer past its end.
func TestAFailingMessageStopsWithTheMailer(t *testing.T) {
	bad := settings.Values{Sent: settings.Sent{SMTPHost: "127.0.0.1", SMTPPort: 1, SMTPFrom: "not an address"}}
	m := &Mailer{settings: func() settings.Values { return bad }, log: t.Logf, queue: make(chan Message, 1)}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		m.run(ctx)
		close(done)
	}()

	m.queue <- Message{To: []string{"alice@example.edu"}}

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the mailer kept retrying after its end")
	}
}
