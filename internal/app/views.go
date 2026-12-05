package app

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// FileView is a file without its place on disk.
type FileView struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	SHA256  string    `json:"sha256,omitempty"`
	AddedBy string    `json:"added_by,omitempty"`
	AddedAt time.Time `json:"added_at"`
	// Settings are how the requester asked the file printed; nil for a
	// file staff attached.
	Settings *store.PrintSettings `json:"settings,omitempty"`
	Estimate *store.Estimate      `json:"estimate,omitempty"`
	Color    string               `json:"color,omitempty"` // of its first material, #rrggbbaa
}

// RequestView is a request as staff read it.
type RequestView struct {
	ID          string          `json:"id"`
	Label       string          `json:"label"`
	Number      int             `json:"number"`
	Email       string          `json:"email"`
	Name        string          `json:"name"`
	Group       string          `json:"group"`
	Title       string          `json:"title"`
	Status      string          `json:"status"`
	StatusLabel string          `json:"status_label"`
	Options     store.Options   `json:"options"`
	Answers     []form.Answer   `json:"answers"`
	Files       []FileView      `json:"files"`
	Parts       []store.Part    `json:"parts"`
	Printed     int             `json:"printed"`
	Total       int             `json:"total"`
	Estimate    *store.Estimate `json:"estimate,omitempty"`
	Timeline    []store.Entry   `json:"timeline"`
	Assignee    string          `json:"assignee,omitempty"`
	Next        []string        `json:"next"` // the statuses staff may move it to
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// StaffView turns a request into what the staff routes answer.
func StaffView(request *store.Request) RequestView {
	printed, total := request.Progress()

	view := RequestView{
		ID: request.ID, Label: request.Label(), Number: request.Number, Email: request.Email, Name: request.Name,
		Group: request.Group, Title: request.Title, Status: request.Status, StatusLabel: StatusLabel(request.Status),
		Options: request.Options, Answers: request.Answers, Parts: request.Parts, Printed: printed, Total: total, Estimate: request.Estimate,
		Timeline: request.Timeline, Assignee: request.Assignee, Next: transitions[request.Status],
		CreatedAt: request.CreatedAt, UpdatedAt: request.UpdatedAt,
	}

	if view.Parts == nil {
		view.Parts = []store.Part{}
	}

	if view.Answers == nil {
		view.Answers = []form.Answer{}
	}

	if view.Next == nil {
		view.Next = []string{}
	}

	for _, file := range request.Files {
		view.Files = append(view.Files, FileView{
			ID: file.ID, Name: file.Name, Size: file.Size, SHA256: file.SHA256, AddedBy: file.AddedBy, AddedAt: file.AddedAt,
			Settings: file.Settings, Estimate: file.Estimate,
		})
	}

	return view
}

// SummaryView is one row of the board.
type SummaryView struct {
	ID          string          `json:"id"`
	Label       string          `json:"label"`
	Name        string          `json:"name"`
	Email       string          `json:"email"`
	Group       string          `json:"group"`
	Title       string          `json:"title"`
	Status      string          `json:"status"`
	Materials   []string        `json:"materials"`
	NeededBy    string          `json:"needed_by,omitempty"`
	Files       int             `json:"files"`
	Printed     int             `json:"printed"`
	Total       int             `json:"total"`
	Waiting     int             `json:"waiting"` // parts with no bed
	Estimate    *store.Estimate `json:"estimate,omitempty"`
	Assignee    string          `json:"assignee,omitempty"`
	LastComment string          `json:"last_comment,omitempty"` // the requester's newest comment
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// Summaries answers every request as a board row.
func (s *Service) Summaries() []SummaryView {
	rows := []SummaryView{}

	s.Store.View(func(st *store.State) {
		for _, request := range st.Requests {
			printed, total := request.Progress()
			row := SummaryView{
				ID: request.ID, Label: request.Label(), Name: request.Name, Email: request.Email, Group: request.Group,
				Title: request.Title, Status: request.Status, Materials: request.Options.Materials,
				NeededBy: request.Options.NeededBy, Files: len(request.Files), Printed: printed, Total: total,
				Estimate: request.Estimate, Assignee: request.Assignee,
				CreatedAt: request.CreatedAt, UpdatedAt: request.UpdatedAt,
			}

			for _, part := range request.Parts {
				if part.Status == store.PartWaiting {
					row.Waiting++
				}
			}

			for i := len(request.Timeline) - 1; i >= 0; i-- {
				entry := request.Timeline[i]
				if entry.Who == "requester" && entry.Kind == store.EntryComment {
					row.LastComment = clip(entry.Text, 140)

					break
				}

				if entry.Who != "requester" && entry.Kind == store.EntryComment {
					break // staff answered after it
				}
			}

			rows = append(rows, row)
		}
	})

	return rows
}

// PublicPart is a part as its requester reads it.
type PublicPart struct {
	Name      string     `json:"name"`
	Copy      int        `json:"copy"`
	Status    string     `json:"status"`
	Materials []string   `json:"materials"`
	Bed       *PublicBed `json:"bed,omitempty"` // the bed it is on, once staff sliced one
}

// PublicBed is what a requester learns of the bed a part is on: the time and
// filament of the whole bed as sliced, and how many beds wait before it.
type PublicBed struct {
	Status  string  `json:"status"` // prepared, printing, finished
	Seconds int64   `json:"seconds,omitempty"`
	Grams   float64 `json:"grams,omitempty"`
	Parts   int     `json:"parts"` // parts on the bed, the requester's and others'
	Ahead   int     `json:"ahead"` // prepared beds before it that wait for a printer
}

// PublicEntry is a timeline line as the requester reads it.
type PublicEntry struct {
	At     time.Time `json:"at"`
	From   string    `json:"from"` // "you", "staff" or "system"
	Kind   string    `json:"kind"`
	Text   string    `json:"text"`
	Status string    `json:"status,omitempty"`
}

// PublicView is a request as its requester reads it.
type PublicView struct {
	ID          string          `json:"id"`
	Label       string          `json:"label"`
	Title       string          `json:"title"`
	Name        string          `json:"name"`
	Email       string          `json:"email"`
	Group       string          `json:"group"`
	Status      string          `json:"status"`
	StatusLabel string          `json:"status_label"`
	Options     store.Options   `json:"options"`
	Answers     []form.Answer   `json:"answers"`
	Files       []FileView      `json:"files"`
	Parts       []PublicPart    `json:"parts"`
	Printed     int             `json:"printed"`
	Total       int             `json:"total"`
	Estimate    *store.Estimate `json:"estimate,omitempty"`
	Timeline    []PublicEntry   `json:"timeline"`
	CanCancel   bool            `json:"can_cancel"`
	Camera      bool            `json:"camera"`            // a camera snapshot is offered now
	Printer     string          `json:"printer,omitempty"` // the printer the snapshot comes from
	CreatedAt   time.Time       `json:"created_at"`
}

// RequesterView turns a request into what its requester reads.
func RequesterView(request *store.Request, camera bool, anyLabel string) PublicView {
	printed, total := request.Progress()

	view := PublicView{
		ID: request.ID, Label: request.Label(), Title: request.Title, Name: request.Name, Email: request.Email,
		Group: request.Group, Status: request.Status, StatusLabel: StatusLabel(request.Status), Options: request.Options,
		Printed: printed, Total: total, Camera: camera, CreatedAt: request.CreatedAt,
		Answers: request.Answers, Files: []FileView{}, Parts: []PublicPart{}, Timeline: []PublicEntry{},
	}

	if view.Answers == nil {
		view.Answers = []form.Answer{}
	}

	view.Estimate = publicEstimate(request.Estimate)

	switch request.Status {
	case store.StatusUnconfirmed, store.StatusSubmitted, store.StatusChanges, store.StatusApproved:
		view.CanCancel = true

		for _, part := range request.Parts {
			if part.Status == store.PartPlanned {
				view.CanCancel = false
			}
		}
	}

	for _, file := range request.Files {
		view.Files = append(view.Files, FileView{ID: file.ID, Name: file.Name, Size: file.Size, AddedAt: file.AddedAt,
			Settings: file.Settings, Estimate: publicEstimate(file.Estimate)})
	}

	for i := range request.Parts {
		part := &request.Parts[i]
		status := part.Status

		switch status {
		case store.PartPlanned:
			status = "scheduled"
		case store.PartReview:
			status = "checking"
		case store.PartDropped:
			status = "not printed"
		}

		choices := slices.Clone(request.Choices(part))
		for i, choice := range choices {
			if choice == store.AnyMaterial {
				choices[i] = cmp.Or(anyLabel, "No preference")
			}
		}

		view.Parts = append(view.Parts, PublicPart{Name: part.Name, Copy: part.Copy, Status: status, Materials: choices})
	}

	for _, entry := range request.Timeline {
		if !entry.Public() {
			continue
		}

		text := entry.Text
		if entry.Kind == store.EntryStatus {
			if text == "" {
				text = StatusLabel(entry.Status) + "."
			} else if entry.Who != "requester" && entry.Who != "system" {
				text = StatusLabel(entry.Status) + ": " + text
			}
		}

		from := "staff"
		switch entry.Who {
		case "requester":
			from = "you"
		case "system":
			from = "system"
		}

		view.Timeline = append(view.Timeline, PublicEntry{At: entry.At, From: from, Kind: entry.Kind, Text: text, Status: entry.Status})
	}

	return view
}

// PublicView is a request as its requester reads it, with the colour of each
// file's material and the bed each part is on.
func (s *Service) PublicView(request *store.Request, camera bool) PublicView {
	view := RequesterView(request, camera, s.AnyLabel())

	if camera && s.Fleet != nil {
		if device := s.PrintingDevice(request.ID); device != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if found, err := s.Fleet.Get(ctx, deviceapi.GetParams{ID: device}); err == nil {
				view.Printer = found.Name
			}
			cancel()
		}
	}

	colors := map[string]string{}
	for _, choice := range s.Materials(context.Background()).Choices {
		colors[choice.Name] = choice.Color
	}

	for i := range view.Files {
		file, err := request.File(view.Files[i].ID)
		if err != nil {
			continue
		}

		choices := request.Options.Materials
		if file.Settings != nil && len(file.Settings.Materials) > 0 {
			choices = file.Settings.Materials
		}

		if len(choices) > 0 {
			view.Files[i].Color = colors[choices[0]]
		}
	}

	s.Store.View(func(st *store.State) {
		var waiting []*store.Bed

		for _, bed := range st.Beds {
			if bed.Status == store.BedPrepared {
				waiting = append(waiting, bed)
			}
		}

		sort.Slice(waiting, func(i, j int) bool { return waiting[i].CreatedAt.Before(waiting[j].CreatedAt) })

		for i := range request.Parts {
			part := &request.Parts[i]
			bed, err := st.Bed(part.BedID)

			if part.BedID == "" || err != nil || i >= len(view.Parts) || bed.Gcode == nil {
				continue
			}

			switch bed.Status {
			case store.BedPrepared, store.BedSending, store.BedPrinting, store.BedFinished:
			default:
				continue
			}

			info := &PublicBed{Status: bed.Status, Seconds: bed.Gcode.Seconds, Grams: bed.Gcode.Grams, Parts: len(bed.Parts)}

			for _, other := range waiting {
				if other.ID == bed.ID {
					break
				}

				info.Ahead++
			}

			view.Parts[i].Bed = info
		}
	})

	return view
}

// publicEstimate is an estimate as a requester reads it: without who made it,
// and without the slicer's error.
func publicEstimate(estimate *store.Estimate) *store.Estimate {
	if estimate == nil {
		return nil
	}

	out := *estimate
	out.By = ""

	if out.State == store.EstimateFailed {
		out.Detail = "Staff will estimate it."
	}

	return &out
}

// PrintingDevice answers a printer that prints one of the request's parts
// now, or "".
func (s *Service) PrintingDevice(requestID string) string {
	device := ""

	s.Store.View(func(st *store.State) {
		for _, bed := range st.Beds {
			if bed.Status != store.BedPrinting {
				continue
			}

			for _, ref := range bed.Parts {
				if ref.RequestID == requestID {
					device = bed.Device

					return
				}
			}
		}
	})

	return device
}

// BedPartView is a part on a bed with what a person needs to recognise it.
type BedPartView struct {
	store.BedPart
	Label     string `json:"label"`
	Title     string `json:"title"`
	Requester string `json:"requester"`
	Name      string `json:"name"`
	Copy      int    `json:"copy"`
	NeededBy  string `json:"needed_by,omitempty"`
	Status    string `json:"status"`
	// RequestStatus is the status of the part's request, so a part whose
	// request is already done stands out on a bed that still waits.
	RequestStatus string `json:"request_status,omitempty"`
	Notes         string `json:"notes,omitempty"`
	// Settings are how the requester asked the part's file printed.
	Settings *store.PrintSettings `json:"settings,omitempty"`
	// Choices are the materials the part may print in: its own, its
	// file's, or the request's, first choice first.
	Choices []string `json:"choices"`
	// Description is what the requester wrote about the part's file.
	Description string `json:"description,omitempty"`
	// Answers are the requester's answers to the part questions staff
	// added, without the print settings the slice line already shows.
	Answers []form.Answer `json:"answers,omitempty"`
	// ObjectID is the printer's number for the part's object, when the
	// G-code names it; a printing part can be skipped on the printer by it.
	ObjectID *int `json:"object_id,omitempty"`
	// FileID is the part's file, for its 3D preview.
	FileID string `json:"file_id,omitempty"`
}

// PublicProject is a bed's project without its place on disk.
func PublicProject(project *store.Project) *store.Project {
	if project == nil {
		return nil
	}

	out := *project
	out.Path = ""

	return &out
}

// builtinPart are the part questions the slice line of a bed already shows.
var builtinPart = map[string]bool{
	form.FieldMaterial: true, form.FieldLayer: true, form.FieldInfill: true,
	form.FieldSupports: true, form.FieldCopies: true, form.FieldDescription: true,
}

// BedView is a bed as staff read it.
type BedView struct {
	store.Bed
	Parts []BedPartView `json:"parts"`
}

func bedView(st *store.State, bed *store.Bed) BedView {
	view := BedView{Bed: *bed, Parts: make([]BedPartView, 0, len(bed.Parts))}

	// Where a file lies in the data directory never leaves the module.
	if bed.Gcode != nil {
		gcode := *bed.Gcode
		gcode.Path = ""
		view.Gcode = &gcode
	}

	view.Project = PublicProject(bed.Project)

	for _, ref := range bed.Parts {
		row := BedPartView{BedPart: ref, Name: ref.PartID, Choices: []string{}}

		if id, ok := objectID(bed, &ref); ok {
			row.ObjectID = &id
		}

		if request, err := st.Request(ref.RequestID); err == nil {
			row.Label, row.Title, row.Requester = request.Label(), request.Title, request.Name
			row.RequestStatus = request.Status
			row.NeededBy, row.Notes = request.Options.NeededBy, request.Options.Notes

			if part, err := request.Part(ref.PartID); err == nil {
				row.Name, row.Copy, row.Status, row.FileID = part.Name, part.Copy, part.Status, part.FileID

				row.Choices = slices.Clone(request.Choices(part))

				if file, err := request.File(part.FileID); err == nil {
					row.Settings = file.Settings

					if file.Settings != nil {
						row.Description = file.Settings.Description

						for _, answer := range file.Settings.Answers {
							if !builtinPart[answer.ID] {
								row.Answers = append(row.Answers, answer)
							}
						}
					}
				}
			}
		}

		view.Parts = append(view.Parts, row)
	}

	return view
}

// BedViews answers every bed that is not archived, newest first, with its
// parts named.
func (s *Service) BedViews(withArchived bool) []BedView {
	rows := []BedView{}

	s.Store.View(func(st *store.State) {
		for _, bed := range st.Beds {
			if bed.Status == store.BedArchived && !withArchived {
				continue
			}

			rows = append(rows, bedView(st, bed))
		}
	})

	sortBeds(rows)

	return rows
}

// BedViewOf answers one bed with its parts named.
func (s *Service) BedViewOf(id string) (BedView, error) {
	var (
		out BedView
		err error
	)

	s.Store.View(func(st *store.State) {
		var bed *store.Bed
		if bed, err = st.Bed(id); err == nil {
			out = bedView(st, bed)
		}
	})

	return out, err
}
