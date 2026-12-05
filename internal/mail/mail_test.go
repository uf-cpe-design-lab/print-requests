package mail

import (
	"net/mail"
	"strings"
	"testing"
)

func TestARepliesCarriesTheThread(t *testing.T) {
	from, _ := mail.ParseAddress("Print service <print@example.edu>")
	thread := ThreadID("abc", "Print service <print@example.edu>")

	if thread != "<request-abc@example.edu>" {
		t.Fatalf("got %s", thread)
	}

	first := string(render(from, Message{To: []string{"a@example.edu"}, Subject: "S", Body: "B", ID: thread}))
	if !strings.Contains(first, "Message-ID: "+thread) || strings.Contains(first, "In-Reply-To") {
		t.Fatalf("the first message is wrong:\n%s", first)
	}

	reply := string(render(from, Message{To: []string{"a@example.edu"}, Subject: "Re: S", Body: "B", Thread: thread}))
	if !strings.Contains(reply, "In-Reply-To: "+thread) || !strings.Contains(reply, "References: "+thread) {
		t.Fatalf("the reply is not in the thread:\n%s", reply)
	}
}

func TestValidAddress(t *testing.T) {
	for _, bad := range []string{"", "a", "a@b", "a@b.c\r\nBcc: x@y.z", "<a@b.c>", "a b@c.d", "a@b.c, d@e.f"} {
		if _, err := ValidAddress(bad); err == nil {
			t.Fatalf("%q was taken", bad)
		}
	}

	if got, err := ValidAddress("Alice@Example.EDU"); err != nil || got != "alice@example.edu" {
		t.Fatalf("got %q %v", got, err)
	}
}
