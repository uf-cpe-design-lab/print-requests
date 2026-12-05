package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"

	"github.com/uf-cpe-design-lab/print-requests/internal/gcode"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// BedDraft is a bed with parts and no G-code yet.
const BedDraft = "draft"

// GcodeExtensions are the files a bed may print.
var GcodeExtensions = []string{".bgcode", ".gcode", ".gco", ".g"}

// PartRef names one part of one request.
type PartRef struct {
	RequestID string `json:"request_id"`
	PartID    string `json:"part_id"`
	Object    string `json:"object,omitempty"`
}

// BedInput is what staff send to make or change a bed.
type BedInput struct {
	Name     string    `json:"name"`
	Material string    `json:"material"`
	Note     string    `json:"note"`
	Parts    []PartRef `json:"parts"`
}

// Candidate is a part that waits for a bed.
type Candidate struct {
	RequestID string        `json:"request_id"`
	Label     string        `json:"label"`
	Title     string        `json:"title"`
	Requester string        `json:"requester"`
	NeededBy  string        `json:"needed_by,omitempty"`
	Part      store.Part    `json:"part"`
	Choices   []string      `json:"choices"`
	First     bool          `json:"first"` // the material asked about is the part's first choice
	Options   store.Options `json:"options"`
	// Settings are how the requester asked the part's file printed.
	Settings *store.PrintSettings `json:"settings,omitempty"`
}

// Candidates answers the parts of accepted requests that wait for a bed and
// may print in material, earliest deadline first. An empty material answers
// every waiting part.
func (s *Service) Candidates(material string) []Candidate {
	var rows []Candidate

	s.Store.View(func(st *store.State) {
		for _, request := range st.Requests {
			if request.Status != store.StatusApproved && request.Status != store.StatusPrinting {
				continue
			}

			for i := range request.Parts {
				part := &request.Parts[i]
				if part.Status != store.PartWaiting {
					continue
				}

				ok, first := true, false
				if material != "" {
					ok, first = request.Accepts(part, material)
				}

				if !ok {
					continue
				}

				row := Candidate{
					RequestID: request.ID, Label: request.Label(), Title: request.Title, Requester: request.Name,
					NeededBy: request.Options.NeededBy, Part: *part, Choices: slices.Clone(request.Choices(part)),
					First: first, Options: request.Options,
				}

				if file, err := request.File(part.FileID); err == nil {
					row.Settings = file.Settings
				}

				rows = append(rows, row)
			}
		}
	})

	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.First != b.First {
			return a.First
		}

		switch {
		case a.NeededBy == b.NeededBy:
			return a.Label < b.Label
		case a.NeededBy == "":
			return false
		case b.NeededBy == "":
			return true
		}

		return a.NeededBy < b.NeededBy
	})

	return rows
}

// SaveBed makes a bed, or changes one that has not started, and moves its
// parts onto it.
func (s *Service) SaveBed(bedID string, input BedInput, who string) (*store.Bed, error) {
	input.Name, input.Note, input.Material = clip(input.Name, 80), clip(input.Note, 1000), clip(input.Material, 120)

	if len(input.Parts) == 0 {
		return nil, invalid("a bed needs at least one part")
	}

	if len(input.Parts) > 200 {
		return nil, invalid("a bed holds at most 200 parts")
	}

	var out *store.Bed

	err := s.Store.Update(func(st *store.State) error {
		now := s.now()
		bed := &store.Bed{ID: store.NewID(6), Status: BedDraft, CreatedBy: who, CreatedAt: now}

		if bedID != "" {
			found, err := st.Bed(bedID)
			if err != nil {
				return err
			}

			if found.Status != BedDraft && found.Status != store.BedPrepared {
				return conflict("bed %s is %s and can no longer change", found.Name, found.Status)
			}

			bed = found
			releaseParts(st, bed, store.PartWaiting, "")
		}

		bed.Name, bed.Note, bed.Material, bed.UpdatedAt = input.Name, input.Note, input.Material, now
		if bed.Name == "" {
			bed.Name = fmt.Sprintf("Bed %s", now.Format("Jan 2 15:04"))
		}

		bed.Parts = bed.Parts[:0]
		seen := map[string]bool{}

		for _, ref := range input.Parts {
			key := ref.RequestID + "/" + ref.PartID
			if seen[key] {
				continue
			}

			seen[key] = true

			request, err := st.Request(ref.RequestID)
			if err != nil {
				return err
			}

			if request.Status != store.StatusApproved && request.Status != store.StatusPrinting {
				return conflict("request %s is %s, so its parts cannot go on a bed. Approve it first", request.Label(), request.Status)
			}

			part, err := request.Part(ref.PartID)
			if err != nil {
				return err
			}

			if part.Status != store.PartWaiting {
				return conflict("%s of %s is %s", part.Name, request.Label(), part.Status)
			}

			if bed.Material != "" {
				if ok, _ := request.Accepts(part, bed.Material); !ok {
					return conflict("%s of %s does not accept %s", part.Name, request.Label(), bed.Material)
				}
			}

			part.Status, part.BedID = store.PartPlanned, bed.ID
			bed.Parts = append(bed.Parts, store.BedPart{
				RequestID: request.ID, PartID: part.ID, Object: clip(ref.Object, 128), Material: bed.Material,
			})
		}

		if bed.Gcode != nil {
			bed.Status = store.BedPrepared
			autoMatch(st, bed)
		}

		st.Beds[bed.ID] = bed
		out = bed

		return nil
	})

	return out, err
}

// releaseParts moves every part of a bed to status.
func releaseParts(st *store.State, bed *store.Bed, status, result string) {
	for i := range bed.Parts {
		ref := &bed.Parts[i]
		if takenOff(ref) {
			continue
		}

		if result != "" {
			ref.Result = result
		}

		request, err := st.Request(ref.RequestID)
		if err != nil {
			continue
		}

		part, err := request.Part(ref.PartID)
		if err != nil || part.BedID != bed.ID {
			continue
		}

		part.Status = status
		if status == store.PartWaiting || status == store.PartDropped {
			part.BedID = ""
		}
	}
}

// AttachGcode keeps an uploaded G-code file as the print of a bed. staged is
// the upload's absolute path, which this moves.
func (s *Service) AttachGcode(bedID, staged, name, who string) (*store.Bed, error) {
	name = store.SafeName(name)
	if !slices.Contains(GcodeExtensions, strings.ToLower(filepath.Ext(name))) {
		return nil, invalid("%s is not G-code. Send a %s file", name, strings.Join(GcodeExtensions, ", "))
	}

	info, err := os.Stat(staged)
	if err != nil {
		return nil, fmt.Errorf("the upload is gone: %w", err)
	}

	if info.Size() == 0 {
		return nil, invalid("the file is empty")
	}

	meta, err := gcode.Read(staged)
	if err != nil {
		return nil, fmt.Errorf("read the G-code: %w", err)
	}

	sum, err := fileSHA(staged)
	if err != nil {
		return nil, err
	}

	var out *store.Bed

	types := s.materialTypes()

	err = s.Store.Update(func(st *store.State) error {
		bed, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		if bed.Status != BedDraft && bed.Status != store.BedPrepared {
			return conflict("bed %s is %s and its G-code can no longer change", bed.Name, bed.Status)
		}

		previousModel := bed.Model

		rel := path.Join("print", bed.ID, name)
		if err = os.MkdirAll(filepath.Dir(s.Store.Abs(rel)), 0o750); err != nil {
			return fmt.Errorf("make the bed's folder: %w", err)
		}

		if bed.Gcode != nil && bed.Gcode.Path != rel {
			_ = os.Remove(s.Store.Abs(bed.Gcode.Path))
		}

		if err = os.Rename(staged, s.Store.Abs(rel)); err != nil {
			return fmt.Errorf("keep the G-code: %w", err)
		}

		bed.Gcode = &store.GcodeFile{
			Name: name, Size: info.Size(), SHA256: sum, Path: rel,
			Seconds: meta.Seconds, Grams: meta.Grams, Labels: meta.Labels, Objects: objectsOf(meta), Bed: meta.Bed,
		}
		bed.Model = meta.Model
		bed.Status = store.BedPrepared
		bed.UpdatedAt = s.now()
		autoMatch(st, bed)
		setChecks(bed, FromGcode, gcodeChecks(st, bed, meta.Config, previousModel, types))

		for _, ref := range bed.Parts {
			if request, err := st.Request(ref.RequestID); err == nil {
				request.Log(s.now(), who, store.EntryNote, fmt.Sprintf("Sliced on %s (%s).", bed.Name, name))
			}
		}

		out = bed

		return nil
	})

	return out, err
}

// autoMatch fills in the object of each part that has none, from the labels
// the slicer wrote or the printer reported.
func autoMatch(st *store.State, bed *store.Bed) {
	labels := []string{}

	switch {
	case len(bed.Objects) > 0:
		for _, object := range bed.Objects {
			labels = append(labels, object.Name)
		}
	case bed.Gcode != nil:
		labels = append(labels, bed.Gcode.Labels...)
	}

	if len(labels) == 0 {
		return
	}

	free := slices.Clone(labels)
	var names []string
	var open []int

	for i, ref := range bed.Parts {
		if ref.Object != "" {
			if at := slices.Index(free, ref.Object); at >= 0 {
				free = slices.Delete(free, at, at+1)
			}

			continue
		}

		name := ""
		if bed.Project != nil && bed.Project.Names[ref.RequestID+"/"+ref.PartID] != "" {
			name = bed.Project.Names[ref.RequestID+"/"+ref.PartID]
		} else if request, err := st.Request(ref.RequestID); err == nil {
			if part, err := request.Part(ref.PartID); err == nil {
				name = part.Name
			}
		}

		names = append(names, name)
		open = append(open, i)
	}

	for k, label := range gcode.Match(names, free) {
		bed.Parts[open[k]].Object = label
	}
}

// ArchiveBed gives up a bed that has not started and puts its parts back.
func (s *Service) ArchiveBed(bedID, who string) (*store.Bed, error) {
	var out *store.Bed

	err := s.Store.Update(func(st *store.State) error {
		bed, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		if bed.Status != BedDraft && bed.Status != store.BedPrepared {
			return conflict("bed %s is %s", bed.Name, bed.Status)
		}

		releaseParts(st, bed, store.PartWaiting, "")
		bed.Status, bed.UpdatedAt, bed.ReviewBy = store.BedArchived, s.now(), who

		if bed.Gcode != nil {
			_ = os.RemoveAll(s.Store.Abs(path.Dir(bed.Gcode.Path)))
		}

		out = bed

		return nil
	})

	return out, err
}

// StartBed prints a prepared bed on a printer, for the staff member who
// pressed Start. Nothing else ever starts a bed.
func (s *Service) StartBed(ctx context.Context, bedID, device, principal string) (*store.Bed, error) {
	return s.StartBedOn(ctx, bedID, device, principal, false)
}

// ErrOtherModel is a bed sliced for another printer model than the one it was
// sent to. Staff may send it anyway, knowingly.
var ErrOtherModel = errors.New("sliced for another printer model")

// StartBedOn sends a bed to a printer. It refuses G-code sliced for another
// printer model unless anyModel is set, which staff set once they have seen
// the warning: G-code for the wrong machine can drive its head into the frame.
func (s *Service) StartBedOn(ctx context.Context, bedID, device, principal string, anyModel bool) (*store.Bed, error) {
	var bed store.Bed

	s.Store.View(func(st *store.State) {
		if found, err := st.Bed(bedID); err == nil {
			bed = *found
		}
	})

	switch {
	case bed.ID == "":
		return nil, fmt.Errorf("%w: bed %s", ErrNotFound, bedID)
	case bed.Status != store.BedPrepared || bed.Gcode == nil:
		return nil, conflict("bed %s is %s; only a prepared bed with G-code starts", bed.Name, bed.Status)
	case device == "":
		return nil, invalid("choose a printer")
	}

	busy := ""

	s.Store.View(func(st *store.State) {
		for _, other := range st.Beds {
			if other.Device == device && (other.Status == store.BedSending || other.Status == store.BedPrinting) {
				busy = other.Name
			}
		}
	})

	if busy != "" {
		return nil, conflict("that printer is already printing %s", busy)
	}

	if !anyModel && bed.Model != "" {
		if printer, err := s.Fleet.Get(ctx, deviceapi.GetParams{Principal: principal, ID: device}); err == nil &&
			PrinterFit(bed.Model, printer.Model) == FitOther {
			return nil, fmt.Errorf("%w: %w: %s was sliced for %s, and that printer is %s. Send it anyway only if you are sure",
				ErrConflict, ErrOtherModel, bed.Name, bed.Model, printer.Model)
		}
	}

	landing := "usb/" + store.SafeName(fmt.Sprintf("%s-%s", strings.ReplaceAll(bed.Name, " ", "_"), bed.Gcode.Name))

	started, err := s.Fleet.Print(ctx, deviceapi.PrintParams{
		Principal: principal,
		ID:        device,
		Storage:   deviceapi.ModuleDataStorage,
		Source:    strings.TrimPrefix(bed.Gcode.Path, "print/"),
		Path:      landing,
		KeepBoth:  true,
	})
	if err != nil {
		return nil, printError(err)
	}

	if started.Path != "" {
		landing = started.Path
	}

	var out *store.Bed

	err = s.Store.Update(func(st *store.State) error {
		found, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		now := s.now()
		found.Status, found.Device, found.Landing = store.BedSending, device, landing
		found.StartedBy, found.StartedAt, found.UpdatedAt = principal, &now, now
		found.JobID, found.Outcome, found.Objects, found.EndedAt = "", "", nil, nil

		if started.CommandID != "" {
			found.Status = store.BedPrinting
		}

		releaseParts(st, found, store.PartPrinting, "")
		touchRequests(st, found, now, s.Settings().PickupStep)
		out = found

		return nil
	})

	return out, err
}

func printError(err error) error {
	switch {
	case errors.Is(err, deviceapi.ErrBusy):
		return conflict("the server is busy. Try again in a moment")
	case errors.Is(err, deviceapi.ErrPrintRefused):
		return conflict("the printer refused to start: %v", err)
	case errors.Is(err, deviceapi.ErrDenied):
		return fmt.Errorf("%w: you may not print on that printer", ErrForbidden)
	case errors.Is(err, deviceapi.ErrNoFile):
		return conflict("the bed's G-code is missing on the server. Upload it again")
	}

	return fmt.Errorf("start the print: %w", err)
}

// touchRequests recomputes every request with a part on the bed, and mails
// the ones that just became ready.
func touchRequests(st *store.State, bed *store.Bed, now time.Time, pickup bool) (ready []*store.Request) {
	done := map[string]bool{}

	for _, ref := range bed.Parts {
		if done[ref.RequestID] {
			continue
		}

		done[ref.RequestID] = true

		if request, err := st.Request(ref.RequestID); err == nil && recompute(request, now, pickup) {
			ready = append(ready, request)
		}
	}

	return ready
}

// ResetBed puts a bed that is stuck sending or printing back to prepared, for
// a print that never started or was stopped before the server saw it end.
func (s *Service) ResetBed(bedID, who string) (*store.Bed, error) {
	var out *store.Bed

	err := s.Store.Update(func(st *store.State) error {
		bed, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		if bed.Status != store.BedSending && bed.Status != store.BedPrinting {
			return conflict("bed %s is %s", bed.Name, bed.Status)
		}

		bed.Status, bed.Device, bed.JobID, bed.Landing, bed.UpdatedAt = store.BedPrepared, "", "", "", s.now()
		bed.Note = strings.TrimSpace(bed.Note + "\nReset by " + who + " on " + s.now().Format(time.DateTime))
		releaseParts(st, bed, store.PartPlanned, "")
		touchRequests(st, bed, s.now(), s.Settings().PickupStep)
		out = bed

		return nil
	})

	return out, err
}

// OutcomeMarkedDone is the outcome of a bed staff marked as done while the
// server still saw it printing.
const OutcomeMarkedDone = "marked done by staff"

// FinishBed ends a sending or printing bed by hand, for a print the server
// did not see end, so staff can review its parts. A later end of the
// printer's job finds no printing bed and changes nothing.
func (s *Service) FinishBed(bedID, who string) (*store.Bed, error) {
	var out *store.Bed

	err := s.Store.Update(func(st *store.State) error {
		bed, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		if bed.Status != store.BedSending && bed.Status != store.BedPrinting {
			return conflict("bed %s is %s, not printing", bed.Name, bed.Status)
		}

		now := s.now()
		bed.Status, bed.Outcome, bed.EndedAt, bed.UpdatedAt = store.BedFinished, OutcomeMarkedDone, &now, now
		bed.Note = strings.TrimSpace(bed.Note + "\nMarked done by " + who + " on " + now.Format(time.DateTime))

		for i := range bed.Parts {
			if !takenOff(&bed.Parts[i]) {
				bed.Parts[i].Result = ""
			}
		}

		releaseParts(st, bed, store.PartReview, "")

		seen := map[string]bool{}
		for _, ref := range bed.Parts {
			if request, err := st.Request(ref.RequestID); err == nil && !seen[request.ID] {
				seen[request.ID] = true
				request.Log(now, who, store.EntryNote, fmt.Sprintf("%s was marked done; its parts wait for review.", bed.Name))
			}
		}

		touchRequests(st, bed, now, s.Settings().PickupStep)
		out = bed

		return nil
	})

	return out, err
}

// Review is staff's verdict on the parts of an ended bed.
type Review struct {
	Reprint []string `json:"reprint"` // "request_id/part_id" of the parts to print again
	Note    string   `json:"note"`
}

// ReviewBed records which parts of an ended bed are good. Parts to reprint go
// back to waiting for another bed.
func (s *Service) ReviewBed(bedID string, review Review, who string) (*store.Bed, error) {
	var (
		out     *store.Bed
		ready   []*store.Request
		updates []progressNote
	)

	err := s.Store.Update(func(st *store.State) error {
		updates = nil

		bed, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		if bed.Status != store.BedFinished {
			return conflict("bed %s is %s; only a finished bed is reviewed", bed.Name, bed.Status)
		}

		now := s.now()
		reprint := map[string]bool{}

		for _, key := range review.Reprint {
			reprint[key] = true
		}

		perRequest := map[string][]string{}
		good := map[string][]string{}
		again := map[string][]string{}
		order := []string{}

		for i := range bed.Parts {
			ref := &bed.Parts[i]
			if takenOff(ref) {
				continue
			}

			request, err := st.Request(ref.RequestID)
			if err != nil {
				continue
			}

			part, err := request.Part(ref.PartID)
			if err != nil {
				continue
			}

			part.Prints++

			if _, seen := perRequest[request.ID]; !seen {
				order = append(order, request.ID)
			}

			if reprint[ref.RequestID+"/"+ref.PartID] {
				ref.Result, part.Status, part.BedID = "reprint", store.PartWaiting, ""
				perRequest[request.ID] = append(perRequest[request.ID], part.Name+" will be printed again")
				again[request.ID] = append(again[request.ID], partName(part))
			} else {
				ref.Result, part.Status = "printed", store.PartPrinted
				perRequest[request.ID] = append(perRequest[request.ID], part.Name+" printed")
				good[request.ID] = append(good[request.ID], partName(part))
			}
		}

		for id, lines := range perRequest {
			if request, err := st.Request(id); err == nil {
				request.Log(now, who, store.EntryComment, strings.Join(lines, "; ")+".")
			}
		}

		bed.Status, bed.ReviewBy, bed.UpdatedAt = store.BedReviewed, who, now
		if note := clip(review.Note, 1000); note != "" {
			bed.Note = strings.TrimSpace(bed.Note + "\n" + note)
		}

		if bed.Gcode != nil {
			// The G-code stays, so a bed can be printed again from history.
		}

		ready = touchRequests(st, bed, now, s.Settings().PickupStep)
		out = bed

		for _, id := range order {
			request, err := st.Request(id)
			// A request that just became ready, or completed without a pickup
			// step, gets the ready mail instead.
			if err != nil || request.Status == store.StatusReady || request.Status == store.StatusCompleted {
				continue
			}

			printed, total := request.Progress()
			copied := *request
			updates = append(updates, progressNote{request: &copied, printed: good[id], again: again[id], done: printed, total: total})
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, note := range updates {
		s.tellProgress(note)
	}

	for _, request := range ready {
		s.tellReady(request)
	}

	return out, nil
}

type progressNote struct {
	request     *store.Request
	printed     []string
	again       []string
	done, total int
}

func partName(part *store.Part) string {
	if part.Copy > 1 {
		return fmt.Sprintf("%s (copy %d)", part.Name, part.Copy)
	}

	return part.Name
}

// tellProgress mails a requester which of their parts a bed printed, while
// others still wait.
func (s *Service) tellProgress(note progressNote) {
	var b strings.Builder

	if len(note.printed) > 0 {
		fmt.Fprintf(&b, "These parts are printed:\n  - %s\n\n", strings.Join(note.printed, "\n  - "))
	}

	if len(note.again) > 0 {
		fmt.Fprintf(&b, "These did not come out right and will be printed again:\n  - %s\n\n", strings.Join(note.again, "\n  - "))
	}

	fmt.Fprintf(&b, "%d of %d parts are done. We will write again when everything is ready for pickup.", note.done, note.total)

	subject := fmt.Sprintf("progress: %d of %d parts printed", note.done, note.total)
	s.notifyRequester(note.request, "", subject, b.String())
}

// Beds answers copies of every bed, newest first.
func (s *Service) Beds() []store.Bed {
	var rows []store.Bed

	s.Store.View(func(st *store.State) {
		for _, bed := range st.Beds {
			rows = append(rows, *bed)
		}
	})

	sort.Slice(rows, func(i, j int) bool { return rows[i].CreatedAt.After(rows[j].CreatedAt) })

	return rows
}

func sortBeds(rows []BedView) {
	sort.Slice(rows, func(i, j int) bool { return rows[i].CreatedAt.After(rows[j].CreatedAt) })
}

// FindBed answers a copy of one bed.
func (s *Service) FindBed(id string) (*store.Bed, error) {
	var (
		out *store.Bed
		err error
	)

	s.Store.View(func(st *store.State) {
		var bed *store.Bed
		if bed, err = st.Bed(id); err == nil {
			copied := *bed
			out = &copied
		}
	})

	return out, err
}

// JobStarted ties a print a printer began to the bed that was sent to it.
func (s *Service) JobStarted(device string, started event.JobStarted) {
	_ = s.Store.Update(func(st *store.State) error {
		for _, bed := range st.Beds {
			if bed.Device != device || (bed.Status != store.BedSending && bed.Status != store.BedPrinting) {
				continue
			}

			if bed.JobID != "" && bed.JobID != started.JobID {
				continue
			}

			if bed.StartedAt != nil && started.Started.Before(bed.StartedAt.Add(-time.Minute)) {
				continue
			}

			bed.Status, bed.JobID, bed.UpdatedAt = store.BedPrinting, started.JobID, s.now()

			return nil
		}

		return errNoChange
	})
}

var errNoChange = errors.New("no change")

// startedBefore reports whether a print that ended began, or ended, before a
// bed was sent, with a minute's grace for the clocks of host and printer.
func startedBefore(settled event.JobSettled, sent *time.Time) bool {
	if sent == nil {
		return false
	}

	limit := sent.Add(-time.Minute)

	return (!settled.Started.IsZero() && settled.Started.Before(limit)) ||
		(!settled.Ended.IsZero() && settled.Ended.Before(limit))
}

// JobSettled records the end of a bed's print and what the printer said
// about each object. objects is nil when the printer reported none.
func (s *Service) JobSettled(device string, settled event.JobSettled, objects []deviceapi.JobObject) {
	var (
		bed      *store.Bed
		requests []*store.Request
	)

	err := s.Store.Update(func(st *store.State) error {
		for _, candidate := range st.Beds {
			if candidate.Device != device || (candidate.Status != store.BedSending && candidate.Status != store.BedPrinting) {
				continue
			}

			if candidate.JobID != "" && candidate.JobID != settled.JobID {
				continue
			}

			// A bed that no print has claimed yet takes only the end of a print
			// that began after it was sent. A printer that reconnects repeats
			// the end of its last print, which is not this bed's.
			if candidate.JobID == "" && startedBefore(settled, candidate.StartedAt) {
				continue
			}

			bed = candidate

			break
		}

		if bed == nil {
			return errNoChange
		}

		now := s.now()
		ended := settled.Ended
		if ended.IsZero() {
			ended = now
		}

		bed.Status, bed.Outcome, bed.EndedAt, bed.UpdatedAt = store.BedFinished, settled.Outcome, &ended, now
		if bed.JobID == "" {
			bed.JobID = settled.JobID
		}

		bed.Objects = bed.Objects[:0]
		for _, object := range objects {
			bed.Objects = append(bed.Objects, store.Object{ID: object.ID, Name: object.Name, Cancelled: object.Cancelled})
		}

		autoMatch(st, bed)

		cancelled := map[string]bool{}
		for _, object := range bed.Objects {
			if object.Cancelled {
				cancelled[object.Name] = true
			}
		}

		failed := settled.Outcome != event.JobFinished

		for i := range bed.Parts {
			ref := &bed.Parts[i]
			if takenOff(ref) {
				continue // taken off the print by staff; not reviewed
			}

			ref.Result = ""

			if failed || (ref.Object != "" && cancelled[ref.Object]) {
				ref.Result = "reprint" // a suggestion; staff confirm it in the review
			}
		}

		releaseParts(st, bed, store.PartReview, "")

		seen := map[string]bool{}
		for _, ref := range bed.Parts {
			if request, err := st.Request(ref.RequestID); err == nil && !seen[request.ID] {
				seen[request.ID] = true
				requests = append(requests, request)
			}
		}

		return nil
	})
	if err != nil || bed == nil {
		return
	}

	s.Log("print-requests: bed %s on %s ended %s\n", bed.Name, device, settled.Outcome)
}

// RereadGcode reads again the G-code of every bed that is not archived and
// whose file said nothing of its printer or objects, as a .bgcode did before
// this module read its metadata blocks, and matches its parts.
func (s *Service) RereadGcode() {
	types := s.materialTypes()

	_ = s.Store.Update(func(st *store.State) error {
		for _, bed := range st.Beds {
			addShapes(s, bed)

			if bed.Gcode == nil || bed.Status == store.BedArchived ||
				(bed.Model != "" && len(bed.Gcode.Labels) > 0 && len(bed.Gcode.Objects) > 0 && bed.Checks != nil) {
				continue
			}

			meta, err := gcode.Read(s.Store.Abs(bed.Gcode.Path))
			if err != nil {
				continue
			}

			bed.Model = cmp.Or(bed.Model, meta.Model)
			bed.Gcode.Seconds = cmp.Or(bed.Gcode.Seconds, meta.Seconds)
			bed.Gcode.Grams = cmp.Or(bed.Gcode.Grams, meta.Grams)

			if len(bed.Gcode.Labels) == 0 {
				bed.Gcode.Labels = meta.Labels
			}

			if len(bed.Gcode.Objects) == 0 {
				bed.Gcode.Objects = objectsOf(meta)
			}

			autoMatch(st, bed)
			setChecks(bed, FromGcode, gcodeChecks(st, bed, meta.Config, "", types))

			if bed.Checks == nil {
				bed.Checks = []store.Check{} // read once: not again at the next start
			}
		}

		return nil
	})
}

// addShapes gives a bed's G-code the outlines of its objects and of the bed,
// for a file read before this module kept them. It changes nothing else.
func addShapes(s *Service, bed *store.Bed) {
	if bed.Gcode == nil || bed.Status == store.BedArchived || bed.Gcode.Bed != nil {
		return
	}

	meta, err := gcode.Read(s.Store.Abs(bed.Gcode.Path))
	if err != nil {
		return
	}

	// A file without a bed_shape is read again at the next start: only its
	// metadata, which is quick.
	bed.Gcode.Bed = meta.Bed

	shapes := map[int][][2]float64{}
	for _, object := range meta.Objects {
		shapes[object.ID] = object.Polygon
	}

	for i := range bed.Gcode.Objects {
		if bed.Gcode.Objects[i].Polygon == nil {
			bed.Gcode.Objects[i].Polygon = shapes[bed.Gcode.Objects[i].ID]
		}
	}
}

// objectsOf answers the objects of a G-code with their printer numbers.
func objectsOf(meta gcode.Info) []store.GcodeObject {
	out := make([]store.GcodeObject, 0, len(meta.Objects))
	for _, object := range meta.Objects {
		out = append(out, store.GcodeObject{ID: object.ID, Name: object.Name, Polygon: object.Polygon})
	}

	return out
}

// How the printer model a G-code was sliced for fits a printer.
const (
	FitMatch   = "match"   // the same model, or a variant of it, such as XL5 on an XL
	FitOther   = "other"   // another model
	FitUnknown = "unknown" // one of the two is not known
)

// PrinterFit says how a G-code sliced for one printer model fits a printer
// of another, as the Beds tab says it. PrusaSlicer marks an input-shaper
// profile with IS (XLIS, MINIIS), which is the same machine; a model with
// more heads (XL5) fits its base model. MK4 G-code on an MK4S does not.
func PrinterFit(sliced, printer string) string {
	norm := func(text string) string {
		var out strings.Builder
		for _, r := range strings.ToUpper(text) {
			if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				out.WriteRune(r)
			}
		}

		return out.String()
	}

	a, b := norm(sliced), norm(printer)
	if len(a) > 3 && strings.HasSuffix(a, "IS") {
		a = strings.TrimSuffix(a, "IS")
	}

	if a == "" || b == "" {
		return FitUnknown
	}

	if a == b {
		return FitMatch
	}

	if rest, ok := strings.CutPrefix(a, b); ok && heads.MatchString(rest) {
		return FitMatch
	}

	return FitOther
}

// heads is what a model with more heads adds to its base model: digits, then
// maybe letters, such as the 5 of XL5.
var heads = regexp.MustCompile(`^[0-9]+[A-Z]*$`)
