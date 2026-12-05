package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// ModelExtensions are the files a request may carry.
var ModelExtensions = []string{".stl", ".3mf", ".obj", ".step", ".stp", ".amf"}

// Upload is one model file on disk that a submission brings: a draft the form
// uploaded, or a file a tool or test wrote.
type Upload struct {
	Name   string
	Temp   string // absolute path
	Size   int64
	SHA256 string
	Own    map[string]any // the file's own answers to the part questions
}

// Submission is what the form sent.
type Submission struct {
	Name     string
	Email    string
	Answers  map[string]any // the request questions, by key
	All      map[string]any // the part questions, the answers for all parts
	Parts    []DraftPart    // the drafts the form uploaded, in order
	Files    []Upload       // files already on disk, for tools and tests
	Accepted bool
}

// Submitted is the answer to a submission.
type Submitted struct {
	Request *store.Request
	Track   string // the secret of the tracking link
	Link    string // the tracking link, shown on the page when no mail is sent
	Mailed  bool
}

func clip(text string, limit int) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))
	if utf8.RuneCountInString(text) <= limit {
		return text
	}

	return string([]rune(text)[:limit])
}

// Submit checks a submission against the form and keeps it.
func (s *Service) Submit(sub Submission) (Submitted, error) {
	values := s.Settings()
	spec, ctx := s.Form(), s.formContext()

	email, err := mail.ValidAddress(sub.Email)
	if err != nil {
		return Submitted{}, invalid("%s", err.Error())
	}

	if !values.DomainAllowed(email) {
		return Submitted{}, invalid("requests are taken from %s addresses only", strings.Join(values.AllowedDomains, ", "))
	}

	sub.Name = clip(sub.Name, 100)

	uploads := slices.Clone(sub.Files)
	drafts := make([]string, 0, len(sub.Parts))

	for _, part := range sub.Parts {
		upload, ok := s.draft(part.Draft)
		if !ok {
			return Submitted{}, invalid("a file of the form expired. Remove it and add it again")
		}

		upload.Own = part.Own
		uploads = append(uploads, upload)
		drafts = append(drafts, part.Draft)
	}

	switch {
	case sub.Name == "":
		return Submitted{}, invalid("your name is missing")
	case spec.Terms != "" && !sub.Accepted:
		return Submitted{}, invalid("the terms were not accepted")
	case len(uploads) == 0:
		return Submitted{}, invalid("attach at least one model file")
	case len(uploads) > values.MaxFiles:
		return Submitted{}, invalid("a request carries at most %d files", values.MaxFiles)
	}

	answers, typed, err := spec.Check(form.ScopeRequest, sub.Answers, ctx)
	if err != nil {
		return Submitted{}, invalid("%s", form.Message(err))
	}

	opts := store.Options{}
	opts.NeededBy, _ = typed[form.FieldNeededBy].(string)
	opts.Notes, _ = typed[form.FieldNotes].(string)
	title, _ := typed[form.FieldTitle].(string)

	var (
		total    int64
		settings = make([]store.PrintSettings, len(uploads))
	)

	for i, upload := range uploads {
		total += upload.Size

		if !slices.Contains(ModelExtensions, strings.ToLower(filepath.Ext(upload.Name))) {
			return Submitted{}, invalid("%s is not a model file. Send %s files", upload.Name, strings.Join(ModelExtensions, ", "))
		}

		if settings[i], err = settingsOf(spec, sub.All, upload.Own, ctx); err != nil {
			return Submitted{}, invalid("%s: %s", upload.Name, form.Message(err))
		}
	}

	if total > int64(values.MaxUploadMiB)<<20 {
		return Submitted{}, invalid("the files together are larger than %d MiB", values.MaxUploadMiB)
	}

	// The materials for all parts are the request's; a file with others
	// keeps its own.
	if _, all, err := spec.Check(form.ScopePart, sub.All, ctx); err == nil {
		opts.Materials, _ = all[form.FieldMaterial].([]string)
	}

	if len(opts.Materials) == 0 {
		opts.Materials = []string{store.AnyMaterial}
	}

	secret, hash := store.Secret()
	now := s.now()
	confirming := values.Confirming()

	var request *store.Request

	err = s.Store.Update(func(st *store.State) error {
		number := st.NextNumber()
		request = &store.Request{
			ID: store.NewID(9), Number: number, TrackHash: hash,
			Email: email, Name: sub.Name, Group: boardText(answers), Title: title,
			Options: opts, Answers: answers, CreatedAt: now, UpdatedAt: now,
		}

		if request.Title == "" {
			request.Title = store.Stem(uploads[0].Name)
		}

		dir := filepath.Join("files", request.ID)
		if err := os.MkdirAll(s.Store.Abs(dir), 0o750); err != nil {
			return fmt.Errorf("make the request's folder: %w", err)
		}

		for i, upload := range uploads {
			kept := settings[i]
			file := store.File{
				ID: store.NewID(6), Name: clip(upload.Name, 200), Size: upload.Size, SHA256: upload.SHA256,
				AddedBy: "requester", AddedAt: now, Settings: &kept,
			}
			file.Path = filepath.ToSlash(filepath.Join(dir, file.ID+"-"+store.SafeName(upload.Name)))

			if err := os.Rename(upload.Temp, s.Store.Abs(file.Path)); err != nil {
				return fmt.Errorf("keep %s: %w", upload.Name, err)
			}

			request.Files = append(request.Files, file)

			for copy := 1; copy <= kept.Copies; copy++ {
				part := store.Part{
					ID: store.NewID(6), FileID: file.ID, Name: store.Stem(upload.Name), Copy: copy,
					Status: store.PartWaiting, Note: kept.Description,
				}
				request.Parts = append(request.Parts, part)
			}
		}

		if confirming {
			request.SetStatus(now, "requester", store.StatusUnconfirmed, "Request received. Waiting for the e-mail address to be confirmed.")
		} else {
			request.SetStatus(now, "requester", store.StatusSubmitted, "Request received.")
		}

		st.Requests[request.ID] = request

		return nil
	})
	if err != nil {
		return Submitted{}, err
	}

	for _, draft := range drafts {
		s.takeDraft(draft)
	}

	if s.Estimator != nil {
		_ = s.AutoEstimate(request.ID)
	}

	link := s.base() + "/r/" + secret
	out := Submitted{Request: request, Track: secret, Link: link}
	values = s.Settings()

	if values.LinkMail() {
		action := "Track it here"
		if confirming {
			action = "Open this link to confirm your e-mail address and send the request. It is also your tracking link"
		}

		subject := fmt.Sprintf("[%s] %s %s", values.ServiceName, request.Label(), request.Title)
		thread := mail.ThreadID(request.ID, values.SMTPFrom)

		_ = s.Store.Update(func(st *store.State) error {
			if kept, err := st.Request(request.ID); err == nil {
				kept.Thread, kept.ThreadSubject = thread, subject
			}

			return nil
		})

		out.Mailed = s.Mail.Send(mail.Message{
			To:      []string{email},
			ID:      thread,
			Subject: subject,
			Body: fmt.Sprintf("Hi %s,\n\nWe got your print request %s \"%s\" with %d file(s).\n\n%s%s:\n%s\n\nAnyone with this link can see the request, so keep it to yourself.\n\n%s",
				firstName(request.Name), request.Label(), request.Title, len(request.Files), summaryText(request), action, link, values.ServiceName),
		})
	}

	if !confirming {
		s.announce(request)
	}

	return out, nil
}

// boardText joins the answers the form shows on the board.
func boardText(answers []form.Answer) string {
	var parts []string

	for _, answer := range answers {
		if answer.Board && answer.Text != "" {
			parts = append(parts, answer.Text)
		}
	}

	return clip(strings.Join(parts, " · "), 200)
}

// summaryText lists the answers and files of a request for an e-mail.
func summaryText(request *store.Request) string {
	var b strings.Builder

	for _, answer := range request.Answers {
		fmt.Fprintf(&b, "%s: %s\n", answer.Label, answer.Text)
	}

	for _, file := range request.Files {
		if file.Settings == nil {
			continue
		}

		fmt.Fprintf(&b, "\n%s\n", file.Name)

		for _, answer := range file.Settings.Answers {
			fmt.Fprintf(&b, "  %s: %s\n", answer.Label, answer.Text)
		}
	}

	if b.Len() > 0 {
		b.WriteString("\n")
	}

	return b.String()
}

// cleanChoices keeps the material choices the form offers, in order, without
// repeats, at most four.
func (s *Service) cleanChoices(choices []string) ([]string, error) {
	offered := map[string]bool{store.AnyMaterial: true}
	for _, choice := range s.MaterialNames() {
		offered[choice] = true
	}

	var out []string

	for _, choice := range choices {
		choice = strings.TrimSpace(choice)
		if choice == "" || slices.Contains(out, choice) {
			continue
		}

		if !offered[choice] {
			return nil, invalid("%q is not offered now. Choose another material", choice)
		}

		out = append(out, choice)
	}

	if len(out) > 4 {
		return nil, invalid("choose at most one material and three backups")
	}

	return out, nil
}

func (s *Service) announce(request *store.Request) {
	s.notifyStaff(fmt.Sprintf("New request %s: %s", request.Label(), request.Title),
		fmt.Sprintf("%s <%s>%s asked for %d part(s).\n\n%s",
			request.Name, request.Email, groupSuffix(request.Group), len(request.Parts), summaryText(request)))
}

func groupSuffix(group string) string {
	if group == "" {
		return ""
	}

	return " (" + group + ")"
}

func orDash(text string) string {
	if strings.TrimSpace(text) == "" {
		return "-"
	}

	return text
}

// Track answers the request behind a tracking secret. Opening the link
// confirms an unconfirmed request.
func (s *Service) Track(secret string) (*store.Request, error) {
	hash := store.Hash(secret)

	var (
		found     *store.Request
		confirmed bool
	)

	err := s.Store.Update(func(st *store.State) error {
		request, ok := st.ByTrack(hash)
		if !ok {
			return fmt.Errorf("%w: no request has that link", ErrNotFound)
		}

		if request.Status == store.StatusUnconfirmed {
			request.SetStatus(s.now(), "requester", store.StatusSubmitted, "E-mail address confirmed. Staff can see the request now.")
			confirmed = true
		}

		found = request

		return nil
	})
	if err != nil {
		return nil, err
	}

	if confirmed {
		s.announce(found)
	}

	return found, nil
}

// RequesterComment adds the requester's comment.
func (s *Service) RequesterComment(requestID, text string) (*store.Request, error) {
	text = clip(text, 4000)
	if text == "" {
		return nil, invalid("the comment is empty")
	}

	var out *store.Request

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		request.Log(s.now(), "requester", store.EntryComment, text)

		if request.Status == store.StatusChanges {
			request.SetStatus(s.now(), "requester", store.StatusSubmitted, "The requester answered.")
		}

		out = request

		return nil
	})
	if err == nil {
		s.notifyStaff(fmt.Sprintf("%s %s: comment from %s", out.Label(), out.Title, out.Name), text)
	}

	return out, err
}

// RequesterCancel cancels a request that has not started printing.
func (s *Service) RequesterCancel(requestID string) (*store.Request, error) {
	var out *store.Request

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		switch request.Status {
		case store.StatusUnconfirmed, store.StatusSubmitted, store.StatusChanges, store.StatusApproved:
		default:
			return conflict("a request that is %s cannot be canceled here. Write a comment instead", StatusLabel(request.Status))
		}

		for i := range request.Parts {
			if request.Parts[i].Status == store.PartPlanned {
				return conflict("some parts are already on a bed. Write a comment instead")
			}
		}

		request.SetStatus(s.now(), "requester", store.StatusCanceled, "Canceled by the requester.")
		out = request

		return nil
	})

	return out, err
}

// StartSignIn e-mails a sign-in link. The link goes to the address and nowhere
// else, never back to the caller, since whoever asks could be anyone. With no
// mail server or no portal_url there is no sign-in; tracking links still work.
func (s *Service) StartSignIn(email string) (mailed bool, err error) {
	values := s.Settings()

	if !values.LinkMail() {
		return false, invalid("signing in by e-mail is not set up here. Use the tracking link of your request")
	}

	email, err = mail.ValidAddress(email)
	if err != nil {
		return false, invalid("%s", err.Error())
	}

	if !values.DomainAllowed(email) {
		return false, invalid("sign-in is open to %s addresses only", strings.Join(values.AllowedDomains, ", "))
	}

	secret, hash := store.Secret()

	err = s.Store.Update(func(st *store.State) error {
		st.Logins[hash] = &store.Token{Email: email, Expires: s.now().Add(20 * time.Minute)}

		return nil
	})
	if err != nil {
		return false, err
	}

	return s.Mail.Send(mail.Message{
		To:      []string{email},
		Subject: fmt.Sprintf("[%s] Your sign-in link", values.ServiceName),
		Body:    fmt.Sprintf("Open this link within 20 minutes to see your print requests:\n\n%s\n\nIf you did not ask for it, ignore this e-mail.\n\n%s", s.base()+"/signin/"+secret, values.ServiceName),
	}), nil
}

// FinishSignIn spends a sign-in link and answers a session secret.
func (s *Service) FinishSignIn(secret string) (session, email string, err error) {
	hash := store.Hash(secret)
	session, sessionHash := store.Secret()

	err = s.Store.Update(func(st *store.State) error {
		login, ok := st.Logins[hash]
		if !ok || s.now().After(login.Expires) {
			return fmt.Errorf("%w: the sign-in link is used or expired. Ask for a new one", ErrNotFound)
		}

		delete(st.Logins, hash)
		email = login.Email
		st.Sessions[sessionHash] = &store.Token{Email: email, Expires: s.now().Add(30 * 24 * time.Hour)}

		// Signing in proves the address, so its unconfirmed requests are confirmed.
		for _, request := range st.ByEmail(email) {
			if request.Status == store.StatusUnconfirmed {
				request.SetStatus(s.now(), "requester", store.StatusSubmitted, "E-mail address confirmed by signing in.")
			}
		}

		return nil
	})

	return session, email, err
}

// Session answers the address a session secret belongs to.
func (s *Service) Session(secret string) (string, bool) {
	if secret == "" {
		return "", false
	}

	hash := store.Hash(secret)

	var email string

	s.Store.View(func(st *store.State) {
		if token, ok := st.Sessions[hash]; ok && s.now().Before(token.Expires) {
			email = token.Email
		}
	})

	return email, email != ""
}

// EndSession signs a session out.
func (s *Service) EndSession(secret string) {
	hash := store.Hash(secret)

	_ = s.Store.Update(func(st *store.State) error {
		delete(st.Sessions, hash)

		return nil
	})
}

// Mine answers the requests of one address.
func (s *Service) Mine(email string) []*store.Request {
	var rows []*store.Request

	s.Store.View(func(st *store.State) {
		for _, request := range st.ByEmail(email) {
			copied := *request
			rows = append(rows, &copied)
		}
	})

	return rows
}

// Find answers a copy of one request.
func (s *Service) Find(id string) (*store.Request, error) {
	var (
		out *store.Request
		err error
	)

	s.Store.View(func(st *store.State) {
		var request *store.Request
		if request, err = st.Request(id); err == nil {
			copied := *request
			out = &copied
		}
	})

	return out, err
}

// NewTrackLink makes a new tracking secret for a request, for its owner who
// signed in. The old link stops working.
func (s *Service) NewTrackLink(requestID, email string) (string, error) {
	secret, hash := store.Secret()

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		if !strings.EqualFold(request.Email, email) {
			return fmt.Errorf("%w: request %s", ErrNotFound, requestID)
		}

		request.TrackHash = hash

		return nil
	})

	return s.base() + "/r/" + secret, err
}
