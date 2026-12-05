package app_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakesmtp"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

const mailWait = 5 * time.Second

var signinLink = regexp.MustCompile(`/signin/([A-Za-z0-9_-]+)`)

func TestAConfirmedAddressPutsTheRequestOnTheBoard(t *testing.T) {
	h, server := mailHarness(t, nil)

	done := must(h.submit("alice@example.edu", h.upload("bracket.stl", "solid bracket")))
	if done.Request.Status != store.StatusUnconfirmed || !done.Mailed {
		t.Fatalf("got status %s, mailed %v", done.Request.Status, done.Mailed)
	}

	thread := "<request-" + done.Request.ID + "@example.edu>"

	first := server.Next(t, mailWait)
	if first.To[0] != "alice@example.edu" || first.Header("Message-ID") != thread || first.Header("Subject") != "[Test service] #0001 bracket" {
		t.Fatalf("the first mail is %v %q %q", first.To, first.Header("Message-ID"), first.Header("Subject"))
	}

	if body := first.Body(); !strings.Contains(body, done.Link) || !strings.Contains(body, "confirm your e-mail") || !strings.Contains(body, "Hi Alice") {
		t.Fatalf("the first mail says:\n%s", body)
	}

	if kept := must(h.svc.Find(done.Request.ID)); kept.Thread != thread || kept.ThreadSubject != "[Test service] #0001 bracket" {
		t.Fatalf("the thread is not kept: %q %q", kept.Thread, kept.ThreadSubject)
	}

	// Staff hear of it only once the address is confirmed.
	server.None(t, 100*time.Millisecond)

	if got := h.svc.Candidates(""); len(got) != 0 {
		t.Fatal("an unconfirmed request offers parts")
	}

	tracked := must(h.svc.Track(done.Track))
	if tracked.Status != store.StatusSubmitted {
		t.Fatalf("the link left the request %s", tracked.Status)
	}

	announce := server.Next(t, mailWait)
	if announce.To[0] != "staff@example.edu" || !strings.Contains(announce.Header("Subject"), "New request #0001: bracket") ||
		!strings.Contains(announce.Body(), "Alice Example <alice@example.edu> (EEL4924) asked for 1 part(s)") {
		t.Fatalf("the announcement is %q:\n%s", announce.Header("Subject"), announce.Body())
	}

	// A second visit confirms nothing new.
	must(h.svc.Track(done.Track))
	server.None(t, 100*time.Millisecond)

	// Later news answers the first mail.
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	news := server.Next(t, mailWait)
	if news.Header("Subject") != "Re: [Test service] #0001 bracket" || news.Header("In-Reply-To") != thread || news.Header("References") != thread {
		t.Fatalf("the news is not in the thread: %q %q", news.Header("Subject"), news.Header("In-Reply-To"))
	}

	if body := news.Body(); !strings.HasPrefix(body, "#0001 is approved") || !strings.Contains(body, "http://portal.test/my") {
		t.Fatalf("the news says:\n%s", body)
	}
}

func TestSigningInConfirmsAndTheLinkIsMailed(t *testing.T) {
	h, server := mailHarness(t, nil)

	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	server.Next(t, mailWait)

	link, mailed, err := h.svc.StartSignIn("alice@example.edu", "http://portal.test")
	if err != nil || !mailed || link != "" {
		t.Fatalf("got link %q, mailed %v, %v: a mailed link is not shown on the page", link, mailed, err)
	}

	msg := server.Next(t, mailWait)
	match := signinLink.FindStringSubmatch(msg.Body())

	if msg.Header("Subject") != "[Test service] Your sign-in link" || match == nil {
		t.Fatalf("the sign-in mail is %q:\n%s", msg.Header("Subject"), msg.Body())
	}

	if _, email, err := h.svc.FinishSignIn(match[1]); err != nil || email != "alice@example.edu" {
		t.Fatalf("signing in answered %q %v", email, err)
	}

	if got := must(h.svc.Find(done.Request.ID)); got.Status != store.StatusSubmitted {
		t.Fatalf("signing in left the request %s", got.Status)
	}

	// The sign-in link expires after 20 minutes.
	h.svc.StartSignIn("alice@example.edu", "")
	late := signinLink.FindStringSubmatch(server.Next(t, mailWait).Body())
	h.clock = h.clock.Add(21 * time.Minute)

	if _, _, err := h.svc.FinishSignIn(late[1]); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("a late sign-in answered %v", err)
	}
}

func TestSignInIsOpenToTheAllowedDomainsAndTheirSubdomains(t *testing.T) {
	h := newHarness(t, func(s *settings.Sent) { s.AllowedDomains = []string{"@Example.EDU ", "example.org"} })

	for _, email := range []string{"alice@example.edu", "bob@cise.example.edu", "carol@example.org"} {
		if _, _, err := h.svc.StartSignIn(email, ""); err != nil {
			t.Errorf("%s was refused: %v", email, err)
		}
	}

	for _, email := range []string{"mallory@example.com", "mallory@notexample.edu", "mallory@example.edu.evil.test", "not an address"} {
		if _, _, err := h.svc.StartSignIn(email, ""); !errors.Is(err, app.ErrInvalid) {
			t.Errorf("%s answered %v", email, err)
		}
	}

	open := newHarness(t, func(s *settings.Sent) { s.AllowedDomains = nil })
	if _, _, err := open.svc.StartSignIn("anyone@example.com", ""); err != nil {
		t.Errorf("an empty list refused an address: %v", err)
	}
}

func TestWithoutConfirmationStaffHearAtOnce(t *testing.T) {
	h, server := mailHarness(t, func(s *settings.Sent) { s.RequireConfirmation = false })

	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	if done.Request.Status != store.StatusSubmitted {
		t.Fatalf("the request is %s", done.Request.Status)
	}

	if body := server.Next(t, mailWait).Body(); !strings.Contains(body, "Track it here") {
		t.Fatalf("the requester's mail says:\n%s", body)
	}

	if msg := server.Next(t, mailWait); msg.To[0] != "staff@example.edu" {
		t.Fatalf("the second mail went to %v", msg.To)
	}
}

// drain takes the mails a step sends and answers them.
func drain(t *testing.T, server *fakesmtp.Server, n int) []fakesmtp.Message {
	t.Helper()

	out := make([]fakesmtp.Message, 0, n)
	for range n {
		out = append(out, server.Next(t, mailWait))
	}

	server.None(t, 50*time.Millisecond)

	return out
}

func TestEveryDecisionIsMailedToTheRequester(t *testing.T) {
	h, server := mailHarness(t, func(s *settings.Sent) { s.RequireConfirmation = false })

	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	id := done.Request.ID
	drain(t, server, 2)

	decide := func(status, message string) func() error {
		return func() error {
			_, err := h.svc.Decide(id, status, message, "user:staff")

			return err
		}
	}

	steps := []struct {
		do      func() error
		refused bool
		to      string
		subject string // the news at the start of the body, after the label
		says    string
	}{
		{do: decide(store.StatusChanges, "Scale it to millimetres"), to: "alice@example.edu", subject: "needs a change", says: "Scale it to millimetres"},
		{do: func() error { _, err := h.svc.RequesterComment(id, "Done, scaled"); return err }, to: "staff@example.edu", says: "Done, scaled"},
		{do: decide(store.StatusApproved, "Looks good"), to: "alice@example.edu", subject: "is approved", says: "Looks good"},
		{do: func() error { _, err := h.svc.Comment(id, "We print it tomorrow", true, "user:staff"); return err }, to: "alice@example.edu", subject: "has a new comment", says: "We print it tomorrow"},
		{do: decide(store.StatusReady, ""), to: "alice@example.edu", subject: "is ready for pickup", says: "ready for pickup"},
		{do: decide(store.StatusRejected, "Out of scope"), refused: true},
		{do: decide(store.StatusApproved, "")}, // back from ready: no mail
		{do: decide(store.StatusRejected, "Out of scope"), to: "alice@example.edu", subject: "was not accepted", says: "Out of scope"},
		{do: decide(store.StatusSubmitted, "")},
		{do: decide(store.StatusCanceled, ""), to: "alice@example.edu", subject: "was canceled", says: "canceled by staff"},
	}

	for i, step := range steps {
		err := step.do()
		if step.refused {
			if !errors.Is(err, app.ErrConflict) {
				t.Fatalf("step %d answered %v, want a conflict", i, err)
			}

			continue
		}

		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}

		if step.to == "" {
			server.None(t, 100*time.Millisecond)

			continue
		}

		msg := server.Next(t, mailWait)
		if msg.To[0] != step.to || !strings.Contains(msg.Body(), step.says) {
			t.Fatalf("step %d mailed %v:\n%s", i, msg.To, msg.Body())
		}

		if step.subject != "" && !strings.HasPrefix(msg.Body(), "#0001 "+step.subject) {
			t.Fatalf("step %d starts:\n%s", i, msg.Body())
		}
	}

	// A staff note is mailed to no one and never reaches the requester's view.
	must(h.svc.Comment(id, "internal: check the wall thickness", false, "user:staff"))
	server.None(t, 100*time.Millisecond)

	for _, entry := range app.RequesterView(must(h.svc.Find(id)), false, "").Timeline {
		if strings.Contains(entry.Text, "wall thickness") {
			t.Fatal("a staff note reached the requester")
		}
	}
}

func TestStaffEmailsAreOptional(t *testing.T) {
	h, server := mailHarness(t, func(s *settings.Sent) { s.RequireConfirmation = false; s.StaffEmails = nil })

	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	drain(t, server, 1)

	must(h.svc.RequesterComment(done.Request.ID, "hello"))
	server.None(t, 100*time.Millisecond)
}
