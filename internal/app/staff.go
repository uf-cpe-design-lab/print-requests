package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// transitions lists the statuses staff may move a request to from each status.
var transitions = map[string][]string{
	store.StatusUnconfirmed: {store.StatusSubmitted, store.StatusRejected, store.StatusCanceled},
	store.StatusSubmitted:   {store.StatusApproved, store.StatusChanges, store.StatusRejected, store.StatusCanceled},
	store.StatusChanges:     {store.StatusApproved, store.StatusSubmitted, store.StatusRejected, store.StatusCanceled},
	store.StatusApproved:    {store.StatusChanges, store.StatusRejected, store.StatusCanceled, store.StatusReady},
	store.StatusPrinting:    {store.StatusReady, store.StatusCanceled},
	store.StatusReady:       {store.StatusPickedUp, store.StatusApproved},
	store.StatusPickedUp:    {store.StatusReady},
	store.StatusCompleted:   {store.StatusApproved},
	store.StatusRejected:    {store.StatusSubmitted},
	store.StatusCanceled:    {store.StatusSubmitted},
}

// Decide moves a request to another status for a staff member, with a message
// the requester reads.
func (s *Service) Decide(requestID, status, message, who string) (*store.Request, error) {
	message = clip(message, 4000)

	var (
		out      *store.Request
		previous string
	)

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		if !slices.Contains(transitions[request.Status], status) {
			return conflict("a request that is %s cannot become %s", request.Status, status)
		}

		if status == store.StatusChanges && message == "" {
			return invalid("say what the requester should change")
		}

		if status == store.StatusRejected && message == "" {
			return invalid("say why the request is not accepted")
		}

		if status == store.StatusCanceled || status == store.StatusRejected {
			for i := range request.Parts {
				switch request.Parts[i].Status {
				case store.PartPrinting, store.PartReview:
					return conflict("part %s is on a bed that is printing or waits for review", request.Parts[i].Name)
				case store.PartPlanned:
					return conflict("part %s is on a bed. Take it off the bed first", request.Parts[i].Name)
				}
			}
		}

		previous = request.Status
		request.SetStatus(s.now(), who, status, message)

		// Without a pickup step a request staff mark ready is done, as one
		// whose last part printed is.
		if status == store.StatusReady && !s.Settings().PickupStep {
			request.SetStatus(s.now(), "system", store.StatusCompleted, "")
		}

		out = request

		return nil
	})
	if err != nil {
		return nil, err
	}

	s.tellDecision(out, previous, status, message)

	return out, nil
}

func (s *Service) tellDecision(request *store.Request, previous, status, message string) {
	quote := ""
	if message != "" {
		quote = "\n\nFrom " + s.Settings().ServiceName + ":\n" + message
	}

	switch status {
	case store.StatusApproved:
		if previous == store.StatusReady {
			return
		}

		s.notifyRequester(request, "is approved", fmt.Sprintf("Your request %s \"%s\" is approved and waits for a printer.%s", request.Label(), request.Title, quote))
	case store.StatusChanges:
		s.notifyRequester(request, "needs a change", fmt.Sprintf("%s looked at your request %s \"%s\" and needs a change before printing.%s\n\nAnswer on the request's page.", s.Settings().ServiceName, request.Label(), request.Title, quote))
	case store.StatusRejected:
		s.notifyRequester(request, "was not accepted", fmt.Sprintf("Your request %s \"%s\" was not accepted.%s", request.Label(), request.Title, quote))
	case store.StatusReady:
		s.tellReady(request)
	case store.StatusCanceled:
		s.notifyRequester(request, "was canceled", fmt.Sprintf("Your request %s \"%s\" was canceled by staff.%s", request.Label(), request.Title, quote))
	}
}

func (s *Service) tellReady(request *store.Request) {
	var names []string

	for i := range request.Parts {
		if request.Parts[i].Status == store.PartPrinted {
			names = append(names, partName(&request.Parts[i]))
		}
	}

	list := ""
	if len(names) > 0 {
		list = "\n\n  - " + strings.Join(names, "\n  - ")
	}

	s.notifyRequester(request, "is ready for pickup",
		fmt.Sprintf("Good news: every part of your request %s \"%s\" is printed and ready for pickup.%s", request.Label(), request.Title, list))
}

// Comment adds a staff comment. A public one is mailed to the requester.
func (s *Service) Comment(requestID, text string, public bool, who string) (*store.Request, error) {
	text = clip(text, 4000)
	if text == "" {
		return nil, invalid("the comment is empty")
	}

	kind := store.EntryNote
	if public {
		kind = store.EntryComment
	}

	var out *store.Request

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		request.Log(s.now(), who, kind, text)
		out = request

		return nil
	})
	if err == nil && public {
		s.notifyRequester(out, "has a new comment", fmt.Sprintf("%s wrote about your request %s \"%s\":\n\n%s", s.Settings().ServiceName, out.Label(), out.Title, text))
	}

	return out, err
}

// PartChange is one staff edit of a request's parts.
type PartChange struct {
	ID        string    `json:"id,omitempty"` // empty adds parts
	FileID    string    `json:"file_id,omitempty"`
	Name      string    `json:"name,omitempty"`
	Copies    int       `json:"copies,omitempty"` // for an added part
	Materials *[]string `json:"materials,omitempty"`
	Dropped   *bool     `json:"dropped,omitempty"`
	Note      *string   `json:"note,omitempty"`
}

// EditParts changes, adds or drops parts of a request, and may replace the
// request's own material choices.
func (s *Service) EditParts(requestID string, materials *[]string, changes []PartChange, who string) (*store.Request, error) {
	var cleaned []string

	if materials != nil {
		var err error
		if cleaned, err = s.cleanChoices(*materials); err != nil {
			return nil, err
		}
	}

	cleanedParts := make([][]string, len(changes))

	for i, change := range changes {
		if change.Materials != nil {
			var err error
			if cleanedParts[i], err = s.cleanChoices(*change.Materials); err != nil {
				return nil, err
			}
		}
	}

	var out *store.Request

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		if !request.Open() {
			return conflict("the request is %s", request.Status)
		}

		if materials != nil {
			if len(cleaned) == 0 {
				cleaned = []string{store.AnyMaterial}
			}

			request.Options.Materials = cleaned
		}

		var log []string

		for i, change := range changes {
			if change.ID == "" {
				if err = addParts(request, change, cleanedParts[i]); err != nil {
					return err
				}

				log = append(log, fmt.Sprintf("added %d × %s", max(change.Copies, 1), change.Name))

				continue
			}

			part, err := request.Part(change.ID)
			if err != nil {
				return err
			}

			if change.Name != "" {
				part.Name = clip(change.Name, 100)
			}

			if change.Materials != nil {
				part.Materials = cleanedParts[i]
			}

			if change.Note != nil {
				part.Note = clip(*change.Note, 500)
			}

			if change.Dropped != nil {
				switch {
				case *change.Dropped && part.Status == store.PartWaiting:
					part.Status = store.PartDropped
					log = append(log, "dropped "+part.Name)
				case !*change.Dropped && part.Status == store.PartDropped:
					part.Status = store.PartWaiting
					log = append(log, "restored "+part.Name)
				case *change.Dropped && part.Status != store.PartDropped:
					return conflict("part %s is %s; only a waiting part can be dropped", part.Name, part.Status)
				}
			}
		}

		if len(log) > 0 {
			request.Log(s.now(), who, store.EntryNote, "Parts: "+strings.Join(log, ", "))
		}

		request.UpdatedAt = s.now()
		recompute(request, s.now(), s.Settings().PickupStep)
		out = request

		return nil
	})

	return out, err
}

func addParts(request *store.Request, change PartChange, materials []string) error {
	name := clip(change.Name, 100)
	if change.FileID != "" {
		file, err := request.File(change.FileID)
		if err != nil {
			return err
		}

		if name == "" {
			name = store.Stem(file.Name)
		}
	}

	if name == "" {
		return invalid("an added part needs a name")
	}

	copies := max(change.Copies, 1)
	if copies > 50 || len(request.Parts)+copies > 500 {
		return invalid("too many parts")
	}

	first := 1

	for _, part := range request.Parts {
		if part.Name == name && part.Copy >= first {
			first = part.Copy + 1
		}
	}

	for i := range copies {
		request.Parts = append(request.Parts, store.Part{
			ID: store.NewID(6), FileID: change.FileID, Name: name, Copy: first + i,
			Status: store.PartWaiting, Materials: materials,
		})
	}

	return nil
}

// SetEstimate records an estimate staff worked out.
func (s *Service) SetEstimate(requestID string, seconds int64, grams float64, detail, who string) (*store.Request, error) {
	if seconds < 0 || grams < 0 || seconds > 90*24*3600 || grams > 100000 {
		return nil, invalid("the estimate is out of range")
	}

	var out *store.Request

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		request.Estimate = &store.Estimate{State: "manual", Seconds: seconds, Grams: grams, Detail: clip(detail, 300), By: who, At: s.now()}
		request.Log(s.now(), who, store.EntryComment,
			fmt.Sprintf("Estimate: about %s and %.0f g of filament.", FormatDuration(seconds), grams))
		out = request

		return nil
	})

	return out, err
}

// Assign names the staff member looking after a request.
func (s *Service) Assign(requestID, assignee string) (*store.Request, error) {
	var out *store.Request

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		request.Assignee = clip(assignee, 120)
		request.UpdatedAt = s.now()
		out = request

		return nil
	})

	return out, err
}

// DownloadLink answers a portal link for one file of a request, or for all of
// them as a zip when fileID is empty. The link works for 15 minutes, as often
// as the browser asks, and needs portal_url.
func (s *Service) DownloadLink(requestID, fileID string) (string, error) {
	base, err := s.downloadBase()
	if err != nil {
		return "", err
	}

	secret, hash := store.Secret()

	err = s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		if fileID != "" {
			if _, err = request.File(fileID); err != nil {
				return err
			}
		}

		st.Downloads[hash] = &store.Token{RequestID: requestID, FileID: fileID, Expires: s.now().Add(15 * time.Minute)}

		return nil
	})

	return base + "/dl/" + secret, err
}

// Download spends nothing: a download link works until it expires, so a
// browser may retry. It answers the request and the files to send.
func (s *Service) Download(secret string) (*store.Request, []store.File, error) {
	hash := store.Hash(secret)

	var (
		request *store.Request
		files   []store.File
		err     error
	)

	s.Store.View(func(st *store.State) {
		token, ok := st.Downloads[hash]
		if !ok || s.now().After(token.Expires) {
			err = fmt.Errorf("%w: the download link expired. Open it again from the board", ErrNotFound)

			return
		}

		if token.BedID != "" {
			bed, findErr := st.Bed(token.BedID)
			if findErr != nil || bed.Project == nil {
				err = fmt.Errorf("%w: the bed has no project any more", ErrNotFound)

				return
			}

			files = []store.File{{ID: bed.ID, Name: bed.Project.Name, Size: bed.Project.Size, Path: bed.Project.Path, AddedAt: bed.Project.At}}

			return
		}

		var found *store.Request
		if found, err = st.Request(token.RequestID); err != nil {
			return
		}

		copied := *found
		request = &copied

		for _, file := range found.Files {
			if token.FileID == "" || file.ID == token.FileID {
				files = append(files, file)
			}
		}
	})

	return request, files, err
}

// recompute moves an accepted request with its parts: printing while any part
// is on a started bed, ready when every part is printed. It answers whether
// the request just became ready.
func recompute(request *store.Request, now time.Time, pickup bool) bool {
	switch request.Status {
	case store.StatusApproved, store.StatusPrinting, store.StatusReady:
	default:
		return false
	}

	printed, total := request.Progress()
	active := false

	for _, part := range request.Parts {
		if part.Status == store.PartPrinting || part.Status == store.PartReview {
			active = true
		}
	}

	switch {
	case total > 0 && printed == total:
		if request.Status != store.StatusReady {
			request.SetStatus(now, "system", store.StatusReady, "Every part is printed.")

			// Without a pickup step the request is done once ready.
			if !pickup {
				request.SetStatus(now, "system", store.StatusCompleted, "")
			}

			return true
		}
	case active:
		if request.Status != store.StatusPrinting {
			request.SetStatus(now, "system", store.StatusPrinting, "")
		}
	default:
		if request.Status != store.StatusApproved {
			request.SetStatus(now, "system", store.StatusApproved, "Waiting for a printer.")
		}
	}

	return false
}
