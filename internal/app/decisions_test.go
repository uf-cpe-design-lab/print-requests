package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/event"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// allowed is every move staff may make, as the board offers it.
var allowed = map[string][]string{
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

// force puts a request in a status without the rules.
func force(t *testing.T, h *harness, id, status string) {
	t.Helper()

	err := h.svc.Store.Update(func(st *store.State) error {
		request, err := st.Request(id)
		if err == nil {
			request.Status = status
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEveryStatusMoveFollowsTheRules(t *testing.T) {
	h := newHarness(t, nil)
	id := must(h.submit("alice@example.edu", h.upload("a.stl", "x"))).Request.ID

	for _, from := range store.Statuses {
		for _, to := range store.Statuses {
			force(t, h, id, from)

			got, err := h.svc.Decide(id, to, "A reason", "user:staff")
			want := slices.Contains(allowed[from], to)

			switch {
			case want && err != nil:
				t.Errorf("%s → %s was refused: %v", from, to, err)
			case !want && !errors.Is(err, app.ErrConflict):
				t.Errorf("%s → %s answered %v, want a conflict", from, to, err)
			case want && got.Status != to:
				t.Errorf("%s → %s left it %s", from, to, got.Status)
			}
		}

		force(t, h, id, from)

		if next := app.StaffView(must(h.svc.Find(id))).Next; !slices.Equal(next, allowed[from]) {
			t.Errorf("the board offers %v from %s, want %v", next, from, allowed[from])
		}
	}

	if _, err := h.svc.Decide(id, "lost", "", "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Errorf("an unknown status answered %v", err)
	}

	if _, err := h.svc.Decide("nope", store.StatusApproved, "", "user:staff"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown request answered %v", err)
	}
}

func TestADecisionThatNeedsAReasonIsRefusedWithoutOne(t *testing.T) {
	h := newHarness(t, nil)
	id := must(h.submit("alice@example.edu", h.upload("a.stl", "x"))).Request.ID

	for _, status := range []string{store.StatusChanges, store.StatusRejected} {
		if _, err := h.svc.Decide(id, status, "   ", "user:staff"); !errors.Is(err, app.ErrInvalid) {
			t.Errorf("%s without a reason answered %v", status, err)
		}
	}

	got := must(h.svc.Decide(id, store.StatusCanceled, "", "user:staff"))
	if last := got.Timeline[len(got.Timeline)-1]; last.Who != "user:staff" || last.Status != store.StatusCanceled {
		t.Errorf("the timeline ends %+v", last)
	}
}

func TestARequestOnABedCannotBeCanceledOrRejected(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))
	bed := must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff"))

	for _, status := range []string{store.StatusCanceled, store.StatusRejected} {
		if _, err := h.svc.Decide(request.ID, status, "reason", "user:staff"); !errors.Is(err, app.ErrConflict) {
			t.Errorf("%s with a planned part answered %v", status, err)
		}
	}

	if _, err := h.svc.RequesterCancel(request.ID); !errors.Is(err, app.ErrConflict) {
		t.Errorf("the requester canceled with a planned part: %v", err)
	}

	if view := app.RequesterView(must(h.svc.Find(request.ID)), false, ""); view.CanCancel {
		t.Error("the page offers to cancel a request on a bed")
	}

	attach(t, h, bed, "M486 S0 A\"a.stl\"\n")
	must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))

	if _, err := h.svc.Decide(request.ID, store.StatusCanceled, "", "user:staff"); !errors.Is(err, app.ErrConflict) ||
		!strings.Contains(err.Error(), "printing") {
		t.Errorf("canceling a printing request answered %v", err)
	}

	if _, err := h.svc.RequesterCancel(request.ID); !errors.Is(err, app.ErrConflict) {
		t.Errorf("the requester canceled a printing request: %v", err)
	}
}

// printAll prints every waiting part of the request on one bed and reviews
// it, with reprint naming parts to print again.
func printAll(t *testing.T, h *harness, request *store.Request, reprint ...string) *store.Bed {
	t.Helper()

	bed := must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff"))
	attach(t, h, bed, "; printer_model = MK4S\n")
	must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))
	h.svc.JobStarted("mk4-1", event.JobStarted{JobID: "job-" + bed.ID, Started: h.clock})
	h.svc.JobSettled("mk4-1", event.JobSettled{JobID: "job-" + bed.ID, Outcome: event.JobFinished, Ended: h.clock}, nil)

	return must(h.svc.ReviewBed(bed.ID, app.Review{Reprint: reprint, Note: "Clean prints"}, "user:staff"))
}

func TestWithAPickupStepAReadyRequestIsPickedUp(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))

	bed := printAll(t, h, request)
	if bed.Status != store.BedReviewed || !strings.Contains(bed.Note, "Clean prints") || bed.ReviewBy != "user:staff" {
		t.Fatalf("the reviewed bed reads %s %q %q", bed.Status, bed.Note, bed.ReviewBy)
	}

	if got := must(h.svc.Find(request.ID)); got.Status != store.StatusReady || got.Parts[0].Prints != 1 {
		t.Fatalf("the request is %s with %d prints", got.Status, got.Parts[0].Prints)
	}

	must(h.svc.Decide(request.ID, store.StatusPickedUp, "", "user:staff"))

	if _, err := h.svc.EditParts(request.ID, nil, nil, "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Errorf("a picked-up request's parts changed: %v", err)
	}

	// Picked up by mistake: back to ready.
	if got := must(h.svc.Decide(request.ID, store.StatusReady, "", "user:staff")); got.Status != store.StatusReady {
		t.Fatalf("the request is %s", got.Status)
	}
}

func TestWithoutAPickupStepReadyMeansCompleted(t *testing.T) {
	h, server := mailHarness(t, func(s *settings.Sent) { s.PickupStep = false; s.RequireConfirmation = false })

	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	drain(t, server, 3) // received, staff, approved

	// The review that prints the last part mails once: the parts are ready.
	printAll(t, h, request)

	msg := server.Next(t, mailWait)
	if !strings.Contains(msg.Body(), "is printed and ready") || !strings.Contains(msg.Body(), "  - a\r\n  - b") {
		t.Fatalf("the mail says:\n%s", msg.Body())
	}

	server.None(t, 200*time.Millisecond)

	got := must(h.svc.Find(request.ID))
	if got.Status != store.StatusCompleted {
		t.Fatalf("the request is %s, want completed", got.Status)
	}

	// Staff marking a request ready by hand complete it too.
	other := must(h.submit("bob@example.edu", h.upload("c.stl", "z")))
	drain(t, server, 2)
	must(h.svc.Decide(other.Request.ID, store.StatusApproved, "", "user:staff"))
	drain(t, server, 1)

	marked := must(h.svc.Decide(other.Request.ID, store.StatusReady, "", "user:staff"))
	if marked.Status != store.StatusCompleted {
		t.Fatalf("a request marked ready without a pickup step is %s", marked.Status)
	}

	if !strings.Contains(server.Next(t, mailWait).Body(), "ready") {
		t.Fatal("the requester is not told the parts are ready")
	}

	if got := must(h.svc.Decide(other.Request.ID, store.StatusApproved, "", "user:staff")); got.Status != store.StatusApproved {
		t.Fatalf("a completed request reopened as %s", got.Status)
	}
}

func TestAPartialReviewMailsTheProgress(t *testing.T) {
	h, server := mailHarness(t, func(s *settings.Sent) { s.RequireConfirmation = false })

	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	drain(t, server, 3)

	printAll(t, h, request, request.ID+"/"+request.Parts[1].ID)

	body := server.Next(t, mailWait).Body()
	if !strings.Contains(body, "These parts are printed:\r\n  - a") || !strings.Contains(body, "printed again:\r\n  - b") ||
		!strings.Contains(body, "1 of 2 parts are done") {
		t.Fatalf("the progress mail says:\n%s", body)
	}

	server.None(t, 100*time.Millisecond)

	if got := must(h.svc.Find(request.ID)); got.Status != store.StatusApproved || got.Parts[1].Status != store.PartWaiting {
		t.Fatalf("the request is %s and b is %s", got.Status, got.Parts[1].Status)
	}
}

func TestStaffEditTheParts(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	a, b := request.Parts[0], request.Parts[1]

	note, yes, no := "Print it hollow", true, false
	tooMany := []string{"Prusament PLA Jet Black", "Prusament PETG Clear", "Prusament PLA Galaxy Black", "Prusament PLA Prusa Orange", "*"}
	unknown := []string{"Unobtainium"}
	cleaned := []string{" Prusament PETG Clear ", "", "Prusament PETG Clear", "*"}
	none := []string{}

	got := must(h.svc.EditParts(request.ID, &none, []app.PartChange{
		{ID: a.ID, Name: "a-fixed", Note: &note, Materials: &cleaned},
		{ID: b.ID, Dropped: &yes},
		{FileID: request.Files[0].ID, Copies: 2},
	}, "user:staff"))

	if got.Options.Materials[0] != store.AnyMaterial {
		t.Errorf("emptied request materials are %v, want no preference", got.Options.Materials)
	}

	if p := got.Parts[0]; p.Name != "a-fixed" || p.Note != note || !slices.Equal(p.Materials, []string{"Prusament PETG Clear", "*"}) {
		t.Errorf("the edited part reads %+v", p)
	}

	if got.Parts[1].Status != store.PartDropped {
		t.Errorf("b is %s", got.Parts[1].Status)
	}

	if len(got.Parts) != 4 || got.Parts[2].Name != "a" || got.Parts[2].Copy != 1 || got.Parts[3].Copy != 2 || got.Parts[3].FileID != request.Files[0].ID {
		t.Errorf("the added parts are %+v", got.Parts[2:])
	}

	if last := got.Timeline[len(got.Timeline)-1]; last.Kind != store.EntryNote || !strings.Contains(last.Text, "dropped b") || !strings.Contains(last.Text, "added 2 × ") {
		t.Errorf("the log reads %+v", last)
	}

	got = must(h.svc.EditParts(request.ID, nil, []app.PartChange{{ID: b.ID, Dropped: &no}, {Name: "a", Copies: 1}}, "user:staff"))
	if got.Parts[1].Status != store.PartWaiting || got.Parts[4].Copy != 3 {
		t.Errorf("restored %s, numbered %d", got.Parts[1].Status, got.Parts[4].Copy)
	}

	must(h.svc.SaveBed("", app.BedInput{Parts: []app.PartRef{{RequestID: request.ID, PartID: a.ID}}}, "user:staff"))

	refusals := []struct {
		name      string
		materials *[]string
		changes   []app.PartChange
		want      error
	}{
		{"drop a planned part", nil, []app.PartChange{{ID: a.ID, Dropped: &yes}}, app.ErrConflict},
		{"a material not offered", &unknown, nil, app.ErrInvalid},
		{"a part material not offered", nil, []app.PartChange{{ID: b.ID, Materials: &unknown}}, app.ErrInvalid},
		{"five choices", &tooMany, nil, app.ErrInvalid},
		{"an unknown part", nil, []app.PartChange{{ID: "nope", Note: &note}}, app.ErrNotFound},
		{"an unknown file", nil, []app.PartChange{{FileID: "nope"}}, app.ErrNotFound},
		{"an added part with no name", nil, []app.PartChange{{Copies: 1}}, app.ErrInvalid},
		{"too many copies", nil, []app.PartChange{{Name: "x", Copies: 51}}, app.ErrInvalid},
	}

	for _, r := range refusals {
		if _, err := h.svc.EditParts(request.ID, r.materials, r.changes, "user:staff"); !errors.Is(err, r.want) {
			t.Errorf("%s answered %v, want %v", r.name, err, r.want)
		}
	}

	if _, err := h.svc.EditParts("nope", nil, nil, "user:staff"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown request answered %v", err)
	}
}

func TestDroppingTheLastWaitingPartMakesTheRequestReady(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	printAll(t, h, request, request.ID+"/"+request.Parts[1].ID)

	yes := true
	got := must(h.svc.EditParts(request.ID, nil, []app.PartChange{{ID: request.Parts[1].ID, Dropped: &yes}}, "user:staff"))

	if got.Status != store.StatusReady {
		t.Fatalf("with every other part printed the request is %s", got.Status)
	}
}

func TestEstimatesAssigneesCommentsAndDownloads(t *testing.T) {
	h := newHarness(t, nil)
	request := must(h.submit("alice@example.edu", h.upload("a.stl", "x"), h.upload("b.stl", "y"))).Request

	for _, bad := range []struct {
		seconds int64
		grams   float64
	}{{-1, 1}, {1, -1}, {91 * 24 * 3600, 1}, {1, 100001}} {
		if _, err := h.svc.SetEstimate(request.ID, bad.seconds, bad.grams, "", "user:staff"); !errors.Is(err, app.ErrInvalid) {
			t.Errorf("%d s and %g g answered %v", bad.seconds, bad.grams, err)
		}
	}

	got := must(h.svc.SetEstimate(request.ID, 3900, 12.4, "by hand", "user:staff"))
	if got.Estimate.State != store.EstimateManual || got.Estimate.By != "user:staff" ||
		got.Timeline[len(got.Timeline)-1].Text != "Estimate: about 1h 05m and 12 g of filament." {
		t.Errorf("the estimate reads %+v / %q", got.Estimate, got.Timeline[len(got.Timeline)-1].Text)
	}

	if _, err := h.svc.SetEstimate("nope", 1, 1, "", "user:staff"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown request answered %v", err)
	}

	if got = must(h.svc.Assign(request.ID, strings.Repeat("é", 130))); len([]rune(got.Assignee)) != 120 {
		t.Errorf("the assignee is %d characters", len([]rune(got.Assignee)))
	}

	if _, err := h.svc.Assign("nope", "x"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("assigning an unknown request answered %v", err)
	}

	for _, empty := range []string{"", "  \n "} {
		if _, err := h.svc.Comment(request.ID, empty, true, "user:staff"); !errors.Is(err, app.ErrInvalid) {
			t.Errorf("an empty staff comment answered %v", err)
		}

		if _, err := h.svc.RequesterComment(request.ID, empty); !errors.Is(err, app.ErrInvalid) {
			t.Errorf("an empty requester comment answered %v", err)
		}
	}

	if _, err := h.svc.Comment("nope", "x", false, "user:staff"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("a comment on an unknown request answered %v", err)
	}

	if _, err := h.svc.RequesterComment("nope", "x"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("a requester comment on an unknown request answered %v", err)
	}

	if _, err := h.svc.RequesterCancel("nope"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("canceling an unknown request answered %v", err)
	}

	link := must(h.svc.DownloadLink(request.ID, request.Files[1].ID))
	if !strings.HasPrefix(link, "http://portal.test/dl/") {
		t.Fatalf("the link is %q", link)
	}

	owner, files, err := h.svc.Download(link[strings.LastIndex(link, "/")+1:])
	if err != nil || owner.ID != request.ID || len(files) != 1 || files[0].Name != "b.stl" {
		t.Fatalf("the download answered %v %v", files, err)
	}

	if _, err := h.svc.DownloadLink(request.ID, "nope"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("a link to an unknown file answered %v", err)
	}

	if _, err := h.svc.DownloadLink("nope", ""); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("a link to an unknown request answered %v", err)
	}

	if _, _, err := h.svc.Download("never-made"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown link answered %v", err)
	}
}

func TestATrackingLinkCanBeReplacedByItsOwner(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))

	if _, err := h.svc.NewTrackLink(done.Request.ID, "bob@example.edu", ""); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("a stranger made a link: %v", err)
	}

	if _, err := h.svc.NewTrackLink("nope", "alice@example.edu", ""); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("a link to an unknown request answered %v", err)
	}

	link := must(h.svc.NewTrackLink(done.Request.ID, "ALICE@example.edu", "http://portal.test"))
	if _, err := h.svc.Track(done.Track); !errors.Is(err, app.ErrNotFound) {
		t.Fatal("the old link still works")
	}

	if got := must(h.svc.Track(link[strings.LastIndex(link, "/")+1:])); got.ID != done.Request.ID {
		t.Fatal("the new link finds another request")
	}

	if _, _, err := h.svc.FinishSignIn("nope"); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("an unknown sign-in link answered %v", err)
	}

	if _, ok := h.svc.Session(""); ok {
		t.Fatal("an empty session is known")
	}

	link, _, _ = h.svc.StartSignIn("alice@example.edu", "")
	session, _ := must2(h.svc.FinishSignIn(link[strings.LastIndex(link, "/")+1:]))
	h.svc.EndSession(session)

	if _, ok := h.svc.Session(session); ok {
		t.Fatal("a session outlived signing out")
	}
}

// must2 answers the first two values, and panics when err is set.
func must2[A, B any](a A, b B, err error) (A, B) {
	if err != nil {
		panic(err)
	}

	return a, b
}
