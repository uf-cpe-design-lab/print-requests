// Package app is what the module does, apart from how a request reaches it:
// the portal and the staff routes both call it.
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// Fleet is the part of the server's device API the module uses.
type Fleet interface {
	Print(ctx context.Context, params deviceapi.PrintParams) (deviceapi.Started, error)
	Jobs(ctx context.Context, params deviceapi.JobsParams) (deviceapi.Jobs, error)
	Get(ctx context.Context, params deviceapi.GetParams) (deviceapi.Device, error)
	Command(ctx context.Context, params deviceapi.CommandParams) (deviceapi.Result, error)
}

// Service holds what every operation needs.
type Service struct {
	Store    *store.Store
	Mail     *mail.Mailer
	Settings func() settings.Values
	Fleet    Fleet
	Calls    Caller // nil when the module may call no other module
	Log      func(format string, args ...any)
	// Estimator slices models for automatic estimates; nil turns them off.
	Estimator Estimator
	// WriteProject writes a bed's PrusaSlicer project; nil offers none.
	WriteProject ProjectWriter

	stock     stock
	cams      cameras
	drafts    drafts
	estimates formEstimates

	// PortalBase answers the local portal's address for the links staff open
	// themselves when portal_url is empty. No e-mailed link uses it.
	PortalBase func() string
}

// Errors the routes turn into answers.
var (
	ErrInvalid   = errors.New("invalid")
	ErrForbidden = errors.New("forbidden")
	ErrNotFound  = store.ErrNotFound
	ErrConflict  = store.ErrConflict
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func conflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, args...))
}

// Message strips the sentinel prefix from an error for a person to read.
func Message(err error) string {
	text := err.Error()
	for _, sentinel := range []error{ErrInvalid, ErrForbidden, ErrNotFound, ErrConflict} {
		text = strings.TrimPrefix(text, sentinel.Error()+": ")
	}

	return text
}

func (s *Service) now() time.Time { return s.Store.Now() }

// base answers the portal address for links that leave the server, which is
// the operator's portal_url and nothing else. A request's Host header is
// whatever the sender wrote, so no link is built from it.
func (s *Service) base() string { return s.Settings().PortalURL }

// staffBase answers the portal address for links a signed-in staff member
// opens at once, such as a download: portal_url, else the local portal.
func (s *Service) staffBase() string {
	if url := s.base(); url != "" {
		return url
	}

	if s.PortalBase != nil {
		return s.PortalBase()
	}

	return ""
}

// StatusLabel is how a requester reads a status.
func StatusLabel(status string) string {
	switch status {
	case store.StatusUnconfirmed:
		return "Waiting for you to confirm your e-mail"
	case store.StatusSubmitted:
		return "Submitted, waiting for review"
	case store.StatusChanges:
		return "Changes requested"
	case store.StatusApproved:
		return "Approved, waiting for a printer"
	case store.StatusPrinting:
		return "Printing"
	case store.StatusReady:
		return "Ready for pickup"
	case store.StatusPickedUp:
		return "Picked up"
	case store.StatusCompleted:
		return "Completed"
	case store.StatusRejected:
		return "Not accepted"
	case store.StatusCanceled:
		return "Canceled"
	}

	return status
}

// notifyRequester mails the requester about a change, with the tracking link
// when the caller still holds its secret, and a sign-in hint otherwise.
func (s *Service) notifyRequester(request *store.Request, subject, body string) {
	values := s.Settings()

	var footer string
	if link := s.base(); values.LinkMail() {
		footer = fmt.Sprintf("\n\nSee your requests: %s/my\n(Sign in with this e-mail address. You get a link, no password.)", link)
	}

	msg := mail.Message{
		To:      []string{request.Email},
		Subject: fmt.Sprintf("[%s] %s %s", values.ServiceName, request.Label(), subject),
		Body:    fmt.Sprintf("Hi %s,\n\n%s%s\n\n%s", firstName(request.Name), body, footer, values.ServiceName),
	}

	if request.Thread != "" {
		// One thread per request: the subject stays the first one's, and the
		// news goes first in the body.
		msg.Thread, msg.Subject = request.Thread, "Re: "+request.ThreadSubject
		msg.Body = fmt.Sprintf("%s %s\n\n%s", request.Label(), subject, msg.Body)
	}

	s.Mail.Send(msg)
}

func (s *Service) notifyStaff(subject, body string) {
	values := s.Settings()
	if len(values.StaffEmails) == 0 {
		return
	}

	s.Mail.Send(mail.Message{
		To:      values.StaffEmails,
		Subject: fmt.Sprintf("[%s] %s", values.ServiceName, subject),
		Body:    body,
	})
}

func firstName(name string) string {
	if fields := strings.Fields(name); len(fields) > 0 {
		return fields[0]
	}

	return "there"
}

// FormatDuration writes seconds as 3h 05m.
func FormatDuration(seconds int64) string {
	if seconds <= 0 {
		return "unknown"
	}

	h, m := seconds/3600, (seconds%3600)/60
	if h == 0 {
		return fmt.Sprintf("%dm", max(m, 1))
	}

	return fmt.Sprintf("%dh %02dm", h, m)
}
