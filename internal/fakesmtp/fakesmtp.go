// Package fakesmtp is a small SMTP server on 127.0.0.1 for tests: it takes
// every message and hands it to the test. It speaks plain SMTP without TLS
// or sign-in, as net/smtp needs it.
package fakesmtp

import (
	"bufio"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Message is one message the server took.
type Message struct {
	From string
	To   []string
	Data string // the headers and the body, with CRLF line ends
}

// Header answers the value of one header of the message, or "".
func (m Message) Header(key string) string {
	head, _, _ := strings.Cut(m.Data, "\r\n\r\n")
	for _, line := range strings.Split(head, "\r\n") {
		if name, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(name, key) {
			return strings.TrimSpace(value)
		}
	}

	return ""
}

// Body answers the message after its headers.
func (m Message) Body() string {
	_, body, _ := strings.Cut(m.Data, "\r\n\r\n")

	return body
}

// Server is a running fake.
type Server struct {
	Host string
	Port int

	// Reject answers RCPT TO with 550 for these addresses.
	Reject map[string]bool

	listener net.Listener
	messages chan Message
	wg       sync.WaitGroup
}

// Start runs a server until the test ends.
func Start(t testing.TB) *Server {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	host, port, _ := net.SplitHostPort(listener.Addr().String())
	n, _ := strconv.Atoi(port)
	s := &Server{Host: host, Port: n, listener: listener, messages: make(chan Message, 64), Reject: map[string]bool{}}

	s.wg.Add(1)

	go s.accept()

	t.Cleanup(func() {
		_ = listener.Close()
		s.wg.Wait()
	})

	return s
}

// Next answers the next message the server took, or fails the test after
// wait.
func (s *Server) Next(t testing.TB, wait time.Duration) Message {
	t.Helper()

	select {
	case msg := <-s.messages:
		return msg
	case <-time.After(wait):
		t.Fatalf("no message reached the mail server within %s", wait)

		return Message{}
	}
}

// None fails the test when a message arrives within wait.
func (s *Server) None(t testing.TB, wait time.Duration) {
	t.Helper()

	select {
	case msg := <-s.messages:
		t.Fatalf("an unexpected message reached the mail server: %q to %v", msg.Header("Subject"), msg.To)
	case <-time.After(wait):
	}
}

func (s *Server) accept() {
	defer s.wg.Done()

	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}

		s.wg.Add(1)

		go func() {
			defer s.wg.Done()
			s.serve(conn)
		}()
	}
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	in := bufio.NewReader(conn)
	reply := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }

	reply("220 fake.example.com ESMTP")

	var msg Message

	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}

		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(line)

		switch {
		case strings.HasPrefix(verb, "EHLO"):
			reply("250-fake.example.com")
			reply("250 8BITMIME")
		case strings.HasPrefix(verb, "HELO"):
			reply("250 fake.example.com")
		case strings.HasPrefix(verb, "MAIL FROM:"):
			msg = Message{From: address(line[len("MAIL FROM:"):])}
			reply("250 OK")
		case strings.HasPrefix(verb, "RCPT TO:"):
			to := address(line[len("RCPT TO:"):])
			if s.Reject[to] {
				reply("550 no such user")

				continue
			}

			msg.To = append(msg.To, to)
			reply("250 OK")
		case verb == "DATA":
			reply("354 go ahead")

			var data strings.Builder

			for {
				part, err := in.ReadString('\n')
				if err != nil {
					return
				}

				if part == ".\r\n" {
					break
				}

				data.WriteString(strings.TrimPrefix(part, "."))
			}

			msg.Data = data.String()
			s.messages <- msg

			reply("250 OK queued")
		case verb == "RSET":
			msg = Message{}
			reply("250 OK")
		case verb == "NOOP":
			reply("250 OK")
		case verb == "QUIT":
			reply("221 bye")

			return
		default:
			reply("502 not implemented")
		}
	}
}

// address answers the address between the angle brackets of a MAIL or RCPT
// argument, without the parameters after it.
func address(arg string) string {
	if start := strings.IndexByte(arg, '<'); start >= 0 {
		if end := strings.IndexByte(arg[start:], '>'); end > 0 {
			return arg[start+1 : start+end]
		}
	}

	return strings.TrimSpace(arg)
}
