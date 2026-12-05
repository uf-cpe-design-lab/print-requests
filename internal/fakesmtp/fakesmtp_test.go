package fakesmtp_test

import (
	"net/smtp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/fakesmtp"
)

func TestTheServerTakesAMessage(t *testing.T) {
	s := fakesmtp.Start(t)
	s.Reject["nobody@example.com"] = true

	address := s.Host + ":" + strconv.Itoa(s.Port)
	body := "Subject: Hello\r\nX-Test: yes\r\n\r\nLine one\r\n.dotted\r\n"

	if err := smtp.SendMail(address, nil, "service@example.com", []string{"alice@example.edu"}, []byte(body)); err != nil {
		t.Fatal(err)
	}

	msg := s.Next(t, 5*time.Second)
	if msg.From != "service@example.com" || len(msg.To) != 1 || msg.To[0] != "alice@example.edu" {
		t.Fatalf("got %+v", msg)
	}

	if msg.Header("subject") != "Hello" || msg.Header("Missing") != "" || !strings.Contains(msg.Body(), ".dotted") {
		t.Fatalf("got headers %q body %q", msg.Header("Subject"), msg.Body())
	}

	if err := smtp.SendMail(address, nil, "service@example.com", []string{"nobody@example.com"}, []byte(body)); err == nil {
		t.Fatal("a rejected recipient was taken")
	}

	s.None(t, 50*time.Millisecond)
}
