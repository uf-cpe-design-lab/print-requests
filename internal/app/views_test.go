package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/event"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func TestTheTrackingPageShowsNothingOfOthersOrOfTheDisk(t *testing.T) {
	h := newHarness(t, nil)

	// An earlier bed waits for a printer before the shared one.
	earlier := approved(t, h, h.upload("first.stl", "x"))
	attach(t, h, must(h.svc.SaveBed("", app.BedInput{Name: "Earlier", Parts: refsOf(earlier)}, "user:staff")), "; printer_model = MK4S\n")

	h.clock = h.clock.Add(time.Minute)

	alice := approved(t, h, h.upload("bracket.stl", "solid bracket"), h.upload("spare.stl", "solid spare"))
	bob := must(h.submit("bob@example.edu", h.upload("gear.stl", "solid gear"))).Request
	must(h.svc.Decide(bob.ID, store.StatusApproved, "", "user:staff"))
	bob = must(h.svc.Find(bob.ID))

	shared := must(h.svc.SaveBed("", app.BedInput{Name: "Shared", Parts: append(refsOf(alice)[:1], refsOf(bob)...)}, "user:staff"))
	attach(t, h, shared, "M486 S0 A\"bracket.stl\"\nM486 S1 A\"gear.stl\"\n; estimated printing time (normal mode) = 1h 0m 0s\n; filament used [g] = 20\n")

	yes := true
	must(h.svc.EditParts(alice.ID, nil, []app.PartChange{{ID: alice.Parts[1].ID, Dropped: &yes}}, "user:staff"))
	must(h.svc.Comment(alice.ID, "Printing it on Monday", true, "user:operator-7"))
	must(h.svc.Comment(alice.ID, "Bob's gear shares the plate", false, "user:operator-7"))

	err := h.svc.Store.Update(func(st *store.State) error {
		request, _ := st.Request(alice.ID)
		request.Estimate = &store.Estimate{State: store.EstimateFailed, Detail: "slicer crashed at /var/data", By: "slicer"}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	view := h.svc.PublicView(must(h.svc.Find(alice.ID)), false)

	raw, _ := json.Marshal(view)
	for _, leak := range []string{"bob@example.edu", "Bob", "gear", "files/", "print/", "operator-7", "sha256", "added_by", "slicer crashed"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the tracking page holds %q:\n%s", leak, raw)
		}
	}

	if view.Estimate.Detail != "Staff will estimate it." || view.Estimate.By != "" {
		t.Errorf("the failed estimate reads %+v", view.Estimate)
	}

	if view.Parts[0].Status != "scheduled" || view.Parts[1].Status != "not printed" {
		t.Errorf("the parts read %s and %s", view.Parts[0].Status, view.Parts[1].Status)
	}

	bed := view.Parts[0].Bed
	if bed == nil || bed.Status != store.BedPrepared || bed.Parts != 2 || bed.Ahead != 1 || bed.Seconds != 3600 || bed.Grams != 20 {
		t.Fatalf("the bed reads %+v", bed)
	}

	if view.Parts[1].Bed != nil {
		t.Error("a dropped part names a bed")
	}

	if view.CanCancel {
		t.Error("a request with a planned part can be canceled")
	}

	if !slices.Equal(view.Parts[0].Materials, []string{"Prusament PLA Jet Black", "Prusament PLA Pristine White"}) {
		t.Errorf("the materials read %v", view.Parts[0].Materials)
	}

	var comment *app.PublicEntry
	for i := range view.Timeline {
		if view.Timeline[i].Text == "Printing it on Monday" {
			comment = &view.Timeline[i]
		}
	}

	if comment == nil || comment.From == "user:operator-7" || comment.From == "you" || comment.From == "system" {
		t.Fatalf("the staff comment reads %+v", comment)
	}

	// Once the bed prints and ends, the part is being checked.
	must(h.svc.StartBed(context.Background(), shared.ID, "mk4-1", "user:staff"))
	h.svc.JobSettled("mk4-1", event.JobSettled{JobID: "j", Outcome: event.JobFinished, Ended: h.clock}, nil)

	view = h.svc.PublicView(must(h.svc.Find(alice.ID)), false)
	if view.Parts[0].Status != "checking" || view.Parts[0].Bed.Status != store.BedFinished {
		t.Errorf("after the print the part reads %+v %+v", view.Parts[0], view.Parts[0].Bed)
	}

	// A reviewed bed is no longer shown.
	must(h.svc.ReviewBed(shared.ID, app.Review{}, "user:staff"))

	if view = h.svc.PublicView(must(h.svc.Find(alice.ID)), false); view.Parts[0].Bed != nil || view.Parts[0].Status != store.PartPrinted {
		t.Errorf("after the review the part reads %+v", view.Parts[0])
	}
}

func TestTheRequesterReadsTheTimeline(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "Looks good", "user:staff"))
	must(h.svc.RequesterComment(done.Request.ID, "Thanks"))

	view := app.RequesterView(must(h.svc.Find(done.Request.ID)), false, "")
	if !view.CanCancel || view.StatusLabel != "Approved, waiting for a printer" {
		t.Errorf("the view reads %v %q", view.CanCancel, view.StatusLabel)
	}

	texts := []string{}
	froms := []string{}

	for _, entry := range view.Timeline {
		texts = append(texts, entry.Text)
		froms = append(froms, entry.From)
	}

	want := []string{"Request received.", "Approved, waiting for a printer: Looks good", "Thanks"}
	if !slices.Equal(texts, want) || froms[0] != "you" || froms[1] == "you" || froms[1] == "user:staff" || froms[2] != "you" {
		t.Fatalf("the timeline reads %q from %q", texts, froms)
	}

	if view.Parts[0].Materials[0] != "Prusament PLA Jet Black" {
		t.Errorf("materials %v", view.Parts[0].Materials)
	}

	// A status line with no text reads as the status; no preference reads
	// as the form's label.
	request := &store.Request{Status: store.StatusPrinting, Options: store.Options{Materials: []string{store.AnyMaterial}},
		Parts:    []store.Part{{ID: "p", Name: "lid", Status: store.PartPrinting}},
		Timeline: []store.Entry{{Who: "system", Kind: store.EntryStatus, Status: store.StatusPrinting}}}

	view = app.RequesterView(request, true, "Anything in stock")
	if view.Timeline[0].Text != "Printing." || view.Timeline[0].From != "system" || view.Parts[0].Materials[0] != "Anything in stock" ||
		view.CanCancel || !view.Camera || view.Answers == nil {
		t.Errorf("the view reads %+v", view)
	}

	if view = app.RequesterView(request, false, ""); view.Parts[0].Materials[0] != "No preference" {
		t.Errorf("an unnamed no preference reads %q", view.Parts[0].Materials[0])
	}
}

func TestTheStaffViewAndTheBoard(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x"), h.upload("b.stl", "y")))
	id := done.Request.ID

	view := app.StaffView(must(h.svc.Find(id)))
	if view.Label != "#0001" || view.Total != 2 || len(view.Files) != 2 || view.Files[0].AddedBy != "requester" {
		t.Errorf("the staff view reads %+v", view)
	}

	empty := app.StaffView(&store.Request{Status: "unknown"})
	if empty.Parts == nil || empty.Answers == nil || empty.Next == nil || empty.StatusLabel != "unknown" {
		t.Errorf("an empty request reads %+v", empty)
	}

	lastComment := func() string {
		for _, row := range h.svc.Summaries() {
			if row.ID == id {
				return row.LastComment
			}
		}

		return "missing"
	}

	must(h.svc.RequesterComment(id, "Can it be blue?"))

	if got := lastComment(); got != "Can it be blue?" {
		t.Errorf("the board shows %q", got)
	}

	must(h.svc.Comment(id, "internal note", false, "user:staff"))

	if got := lastComment(); got != "Can it be blue?" {
		t.Errorf("a staff note hid the question: %q", got)
	}

	must(h.svc.Comment(id, "Blue is out of stock", true, "user:staff"))

	if got := lastComment(); got != "" {
		t.Errorf("an answered question still shows: %q", got)
	}

	must(h.svc.RequesterComment(id, strings.Repeat("long ", 60)))

	if got := lastComment(); len([]rune(got)) != 140 {
		t.Errorf("the board shows %d characters", len([]rune(got)))
	}

	must(h.svc.Decide(id, store.StatusApproved, "", "user:staff"))
	must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(must(h.svc.Find(id)))[:1]}, "user:staff"))

	for _, row := range h.svc.Summaries() {
		if row.Waiting != 1 || row.Files != 2 || row.Total != 2 {
			t.Errorf("the row reads %+v", row)
		}
	}
}

func TestAPartWhoseRequestMovedOnStandsOutOnItsBed(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))
	bed := must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff"))

	if view := must(h.svc.BedViewOf(bed.ID)); view.Parts[0].RequestStatus != store.StatusApproved {
		t.Fatalf("the part's request reads %q", view.Parts[0].RequestStatus)
	}

	// Staff mark the request ready by hand while its part still waits on
	// the bed: the bed shows it, so staff check before printing.
	must(h.svc.Decide(request.ID, store.StatusReady, "", "user:staff"))

	view := must(h.svc.BedViewOf(bed.ID))
	if view.Parts[0].RequestStatus != store.StatusReady || view.Parts[0].Status != store.PartPlanned || view.Parts[0].Label != "#0001" {
		t.Fatalf("the stale part reads %+v", view.Parts[0])
	}

	// A part whose request is gone still shows on the bed by its id.
	err := h.svc.Store.Update(func(st *store.State) error {
		delete(st.Requests, request.ID)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if view = must(h.svc.BedViewOf(bed.ID)); view.Parts[0].Name != view.Parts[0].PartID || view.Parts[0].Choices == nil {
		t.Fatalf("an orphan part reads %+v", view.Parts[0])
	}
}
