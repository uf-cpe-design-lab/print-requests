package app_test

import (
	"context"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakematerials"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

type fakeFleet struct {
	mu       sync.Mutex
	printed  []deviceapi.PrintParams
	objects  []deviceapi.JobObject
	commands []deviceapi.CommandParams
	refuse   string // a machine reason the next commands answer with
	model    string // the printer model Get answers
}

func (f *fakeFleet) Print(_ context.Context, params deviceapi.PrintParams) (deviceapi.Started, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.printed = append(f.printed, params)

	return deviceapi.Started{TransferID: "t1", Path: params.Path}, nil
}

func (f *fakeFleet) Jobs(context.Context, deviceapi.JobsParams) (deviceapi.Jobs, error) {
	return deviceapi.Jobs{Last: &deviceapi.Job{ID: "job-1", Objects: f.objects}}, nil
}

func (f *fakeFleet) Command(_ context.Context, params deviceapi.CommandParams) (deviceapi.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.commands = append(f.commands, params)
	if f.refuse != "" {
		return deviceapi.Result{OK: false, MachineReason: f.refuse}, nil
	}

	return deviceapi.Result{OK: true}, nil
}

func (f *fakeFleet) Get(context.Context, deviceapi.GetParams) (deviceapi.Device, error) {
	return deviceapi.Device{ID: "mk4-1", Connected: true, Model: f.model}, nil
}

type harness struct {
	t     *testing.T
	svc   *app.Service
	fleet *fakeFleet
	dir   string
	clock time.Time
}

func newHarness(t *testing.T, mutate func(*settings.Sent)) *harness {
	t.Helper()

	dir := t.TempDir()
	h := &harness{t: t, dir: dir, fleet: &fakeFleet{}, clock: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}

	st, err := store.Open(dir, func() time.Time { return h.clock })
	if err != nil {
		t.Fatal(err)
	}

	sent := settings.Sent{
		ServiceName: "Test service", AllowedDomains: []string{"example.edu"}, RequireConfirmation: true, PickupStep: true,
		MaxUploadMiB: 10, MaxFiles: 5,
		SMTPPort: 587,
	}
	if mutate != nil {
		mutate(&sent)
	}

	values, err := settings.Read(sent)
	if err != nil {
		t.Fatal(err)
	}

	live := &settings.Live{}
	live.Set(values)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	h.svc = &app.Service{
		Store: st, Mail: mail.New(ctx, live.Get, t.Logf), Settings: live.Get, Fleet: h.fleet, Calls: fakematerials.Stock(),
		Log: t.Logf, PortalBase: func() string { return "http://portal.test" },
	}

	return h
}

func (h *harness) upload(name, body string) app.Upload {
	h.t.Helper()

	path := filepath.Join(h.dir, "tmp", "u-"+name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		h.t.Fatal(err)
	}

	return app.Upload{Name: name, Temp: path, Size: int64(len(body))}
}

func (h *harness) submit(email string, files ...app.Upload) (app.Submitted, error) {
	return h.svc.Submit(app.Submission{
		Name: "Alice Example", Email: email, Accepted: true, Files: files, Base: "http://portal.test",
		Answers: map[string]any{"group": "EEL4924"},
		All:     map[string]any{"material": []any{"Prusament PLA Jet Black", "Prusament PLA Pristine White"}},
	})
}

// must answers value, and fails the test with a panic when err is set.
func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}

	return value
}

func TestADomainOutsideTheListIsRefused(t *testing.T) {
	h := newHarness(t, nil)

	_, err := h.submit("mallory@gmail.com", h.upload("a.stl", "solid a"))
	if err == nil || !strings.Contains(err.Error(), "example.edu") {
		t.Fatalf("got %v, want a refusal naming example.edu", err)
	}

	if _, err = h.submit("bob@cise.example.edu", h.upload("b.stl", "solid b")); err != nil {
		t.Fatalf("a subdomain is refused: %v", err)
	}
}

func TestANonModelFileIsRefused(t *testing.T) {
	h := newHarness(t, nil)

	if _, err := h.submit("alice@example.edu", h.upload("virus.exe", "MZ")); err == nil {
		t.Fatal("an .exe was taken")
	}
}

func TestAMaterialTheLabDoesNotOfferIsRefused(t *testing.T) {
	h := newHarness(t, nil)

	_, err := h.svc.Submit(app.Submission{
		Name: "A", Email: "a@example.edu", Accepted: true, Files: []app.Upload{h.upload("a.stl", "x")},
		All: map[string]any{"material": []any{"Unobtainium"}},
	})
	if err == nil {
		t.Fatal("an unknown material was taken")
	}
}

// Without a mail server the request skips confirmation, and the link is
// answered so the portal can show it.
func TestWithoutMailTheRequestGoesStraightToTheBoard(t *testing.T) {
	h := newHarness(t, nil)

	done := must(h.submit("alice@example.edu", h.upload("bracket.stl", "solid bracket")))
	if done.Request.Status != store.StatusSubmitted || done.Mailed || !strings.HasPrefix(done.Link, "http://portal.test/r/") {
		t.Fatalf("got status %s mailed %v link %q", done.Request.Status, done.Mailed, done.Link)
	}

	tracked := must(h.svc.Track(done.Track))
	if tracked.ID != done.Request.ID {
		t.Fatal("the tracking link found another request")
	}

	if _, err := h.svc.Track("wrong"); err == nil {
		t.Fatal("a wrong secret found a request")
	}
}

func TestTheStateFileHoldsNoSecret(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))

	link, _, err := h.svc.StartSignIn("alice@example.edu", "http://portal.test")
	if err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(h.dir, "print-requests.json"))
	if err != nil {
		t.Fatal(err)
	}

	secret := link[strings.LastIndex(link, "/")+1:]
	if strings.Contains(string(raw), done.Track) || strings.Contains(string(raw), secret) {
		t.Fatal("the state file holds a usable secret")
	}
}

func TestSignInConfirmsAndListsTheRequests(t *testing.T) {
	h := newHarness(t, nil)
	must(h.submit("alice@example.edu", h.upload("a.stl", "x")))

	link, mailed, err := h.svc.StartSignIn("Alice@Example.EDU", "http://portal.test")
	if err != nil || mailed || link == "" {
		t.Fatalf("got %q %v %v", link, mailed, err)
	}

	session, email, err := h.svc.FinishSignIn(link[strings.LastIndex(link, "/")+1:])
	if err != nil || email != "alice@example.edu" {
		t.Fatalf("got %q %v", email, err)
	}

	if got, ok := h.svc.Session(session); !ok || got != "alice@example.edu" {
		t.Fatal("the session is not known")
	}

	if len(h.svc.Mine("alice@example.edu")) != 1 {
		t.Fatal("the request is not listed")
	}

	if _, _, err = h.svc.FinishSignIn(link[strings.LastIndex(link, "/")+1:]); err == nil {
		t.Fatal("a sign-in link worked twice")
	}

	h.clock = h.clock.Add(31 * 24 * time.Hour)
	if _, ok := h.svc.Session(session); ok {
		t.Fatal("a session outlived 30 days")
	}
}

// The whole life of two requests sharing one bed: one part is cancelled on
// the printer, so its request waits for a reprint while the other is ready.
func TestTwoRequestsShareABedAndACancelledObjectIsReprinted(t *testing.T) {
	h := newHarness(t, nil)

	alice := must(h.submit("alice@example.edu", h.upload("bracket.stl", "solid bracket"), h.upload("knob.stl", "solid knob")))
	bob := must(h.submit("bob@example.edu", h.upload("gear.stl", "solid gear")))

	for _, id := range []string{alice.Request.ID, bob.Request.ID} {
		must(h.svc.Decide(id, store.StatusApproved, "", "user:staff"))
	}

	candidates := h.svc.Candidates("Prusament PLA Pristine White")
	if len(candidates) != 3 {
		t.Fatalf("got %d candidates for the backup material, want 3", len(candidates))
	}

	if len(h.svc.Candidates("Prusament PETG Clear")) != 0 {
		t.Fatal("a part that does not accept PETG is offered for it")
	}

	var refs []app.PartRef
	for _, c := range candidates {
		refs = append(refs, app.PartRef{RequestID: c.RequestID, PartID: c.Part.ID})
	}

	bed := must(h.svc.SaveBed("", app.BedInput{Name: "Plate 1", Material: "Prusament PLA Pristine White", Parts: refs}, "user:staff"))
	if bed.Status != app.BedDraft {
		t.Fatalf("a bed with no G-code is %s", bed.Status)
	}

	if _, err := h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"); err == nil {
		t.Fatal("a bed with no G-code started")
	}

	gcode := "; generated by PrusaSlicer\nM486 S0 A\"bracket.stl id:0 copy 0\"\nM486 S1 A\"knob.stl id:1 copy 0\"\nM486 S2 A\"gear.stl id:2 copy 0\"\n" +
		"; estimated printing time (normal mode) = 2h 5m 3s\n; filament used [g] = 41.2\n; printer_model = MK4S\n"
	staged := filepath.Join(h.dir, "tmp", "plate.gcode")
	if err := os.WriteFile(staged, []byte(gcode), 0o600); err != nil {
		t.Fatal(err)
	}

	bed = must(h.svc.AttachGcode(bed.ID, staged, "plate 1.gcode", "user:staff"))
	if bed.Status != store.BedPrepared || bed.Gcode.Seconds != 2*3600+5*60+3 || bed.Gcode.Grams != 41.2 || bed.Model != "MK4S" {
		t.Fatalf("got %+v %+v", bed, bed.Gcode)
	}

	for _, ref := range bed.Parts {
		if ref.Object == "" {
			t.Fatalf("part %s matched no object of %v", ref.PartID, bed.Gcode.Labels)
		}
	}

	bed = must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))
	if bed.Status != store.BedSending || len(h.fleet.printed) != 1 {
		t.Fatalf("got %s and %d prints", bed.Status, len(h.fleet.printed))
	}

	if p := h.fleet.printed[0]; p.Storage != deviceapi.ModuleDataStorage || p.Principal != "user:staff" || !strings.HasPrefix(p.Source, bed.ID+"/") {
		t.Fatalf("printed %+v", p)
	}

	if _, err := h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"); err == nil {
		t.Fatal("a started bed started again")
	}

	request := must(h.svc.Find(alice.Request.ID))
	if request.Status != store.StatusPrinting {
		t.Fatalf("alice's request is %s while printing", request.Status)
	}

	if device := h.svc.PrintingDevice(alice.Request.ID); device != "" {
		t.Fatal("a bed still on its way counts as printing")
	}

	h.svc.JobStarted("mk4-1", event.JobStarted{JobID: "job-1", Started: h.clock})

	if h.svc.PrintingDevice(alice.Request.ID) != "mk4-1" {
		t.Fatal("the printing bed is not found for the camera")
	}

	// The knob fails mid-print and is cancelled on the printer's screen.
	h.fleet.objects = []deviceapi.JobObject{
		{ID: 0, Name: "bracket.stl id:0 copy 0"}, {ID: 1, Name: "knob.stl", Cancelled: true}, {ID: 2, Name: "gear.stl"},
	}
	h.svc.JobSettled("mk4-1", event.JobSettled{JobID: "job-1", Outcome: event.JobFinished, Ended: h.clock}, h.fleet.objects)

	bed = must(h.svc.FindBed(bed.ID))
	if bed.Status != store.BedFinished {
		t.Fatalf("the bed is %s after its job ended", bed.Status)
	}

	var reprint []string

	for _, ref := range bed.Parts {
		if ref.Result == "reprint" {
			reprint = append(reprint, ref.RequestID+"/"+ref.PartID)
		}
	}

	if len(reprint) != 1 {
		t.Fatalf("got %d parts suggested for reprint, want the cancelled knob alone: %+v", len(reprint), bed.Parts)
	}

	must(h.svc.ReviewBed(bed.ID, app.Review{Reprint: reprint}, "user:staff"))

	if got := must(h.svc.Find(bob.Request.ID)); got.Status != store.StatusReady {
		t.Fatalf("bob's request is %s, want ready", got.Status)
	}

	got := must(h.svc.Find(alice.Request.ID))
	if got.Status != store.StatusApproved {
		t.Fatalf("alice's request is %s, want approved while the knob waits", got.Status)
	}

	if printed, total := got.Progress(); printed != 1 || total != 2 {
		t.Fatalf("alice has %d of %d printed", printed, total)
	}

	again := h.svc.Candidates("Prusament PLA Jet Black")
	if len(again) != 1 || again[0].Part.Name != "knob" || !again[0].First {
		t.Fatalf("the knob is not offered again in its first choice: %+v", again)
	}

	// A second bed prints the knob and the request becomes ready.
	bed2 := must(h.svc.SaveBed("", app.BedInput{Material: "Prusament PLA Jet Black", Parts: []app.PartRef{{RequestID: again[0].RequestID, PartID: again[0].Part.ID}}}, "user:staff"))
	staged2 := filepath.Join(h.dir, "tmp", "knob.gcode")
	_ = os.WriteFile(staged2, []byte("; printing object knob.stl\n"), 0o600)
	must(h.svc.AttachGcode(bed2.ID, staged2, "knob.gcode", "user:staff"))
	must(h.svc.StartBed(context.Background(), bed2.ID, "mk4-1", "user:staff"))
	h.svc.JobStarted("mk4-1", event.JobStarted{JobID: "job-2", Started: h.clock})
	h.svc.JobSettled("mk4-1", event.JobSettled{JobID: "job-2", Outcome: event.JobFinished, Ended: h.clock}, nil)
	must(h.svc.ReviewBed(bed2.ID, app.Review{}, "user:staff"))

	if got := must(h.svc.Find(alice.Request.ID)); got.Status != store.StatusReady {
		t.Fatalf("alice's request is %s after the reprint, want ready", got.Status)
	}

	must(h.svc.Decide(alice.Request.ID, store.StatusPickedUp, "", "user:staff"))

	view := app.RequesterView(must(h.svc.Find(alice.Request.ID)), false, "No preference")
	for _, entry := range view.Timeline {
		if entry.Kind == store.EntryNote {
			t.Fatal("a staff note reached the requester's view")
		}
	}
}

func TestAFailedPrintSuggestsEveryPartForReprint(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	c := h.svc.Candidates("")
	bed := must(h.svc.SaveBed("", app.BedInput{Parts: []app.PartRef{{RequestID: c[0].RequestID, PartID: c[0].Part.ID}}}, "user:staff"))
	staged := filepath.Join(h.dir, "tmp", "a.bgcode")
	_ = os.WriteFile(staged, []byte("GCDE"), 0o600)
	must(h.svc.AttachGcode(bed.ID, staged, "a.bgcode", "user:staff"))
	must(h.svc.StartBed(context.Background(), bed.ID, "p1", "user:staff"))
	h.svc.JobSettled("p1", event.JobSettled{JobID: "j", Outcome: event.JobCancelled, Ended: h.clock}, nil)

	bed = must(h.svc.FindBed(bed.ID))
	if bed.Parts[0].Result != "reprint" {
		t.Fatal("a cancelled print does not suggest a reprint")
	}
}

func TestStaffDecisionsFollowTheRules(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))

	if _, err := h.svc.Decide(done.Request.ID, store.StatusRejected, "", "user:staff"); err == nil {
		t.Fatal("a rejection without a reason was taken")
	}

	if _, err := h.svc.Decide(done.Request.ID, store.StatusPickedUp, "", "user:staff"); err == nil {
		t.Fatal("a submitted request was picked up")
	}

	must(h.svc.Decide(done.Request.ID, store.StatusChanges, "Scale it to millimetres", "user:staff"))
	must(h.svc.RequesterComment(done.Request.ID, "Fixed, thanks"))

	if got := must(h.svc.Find(done.Request.ID)); got.Status != store.StatusSubmitted {
		t.Fatalf("an answer to a change request leaves it %s", got.Status)
	}

	must(h.svc.RequesterCancel(done.Request.ID))

	if _, err := h.svc.RequesterCancel(done.Request.ID); err == nil {
		t.Fatal("a canceled request was canceled again")
	}
}

func TestPartsCanBeAddedDroppedAndGivenTheirOwnMaterial(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	tpu := []string{"Prusament TPU 95A Jet Black"}
	dropped := true
	request := must(h.svc.EditParts(done.Request.ID, nil, []app.PartChange{
		{Name: "gasket", Copies: 2, Materials: &tpu},
		{ID: done.Request.Parts[0].ID, Dropped: &dropped},
	}, "user:staff"))

	if len(request.Parts) != 3 || request.Parts[0].Status != store.PartDropped {
		t.Fatalf("got parts %+v", request.Parts)
	}

	if c := h.svc.Candidates("Prusament TPU 95A Jet Black"); len(c) != 2 {
		t.Fatalf("got %d TPU candidates, want the two gaskets", len(c))
	}
}

func TestADownloadLinkExpires(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x"), h.upload("b.stl", "y")))

	link := must(h.svc.DownloadLink(done.Request.ID, ""))
	secret := link[strings.LastIndex(link, "/")+1:]

	_, files, err := h.svc.Download(secret)
	if err != nil || len(files) != 2 {
		t.Fatalf("got %d files and %v", len(files), err)
	}

	h.clock = h.clock.Add(16 * time.Minute)
	if _, _, err = h.svc.Download(secret); err == nil {
		t.Fatal("a download link outlived 15 minutes")
	}
}

func TestTheStoreSurvivesARestart(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))

	again, err := store.Open(h.dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}

	var found bool

	again.View(func(st *store.State) {
		request, err := st.Request(done.Request.ID)
		found = err == nil && len(request.Files) == 1 && request.Files[0].Path != ""
	})

	if !found {
		t.Fatal("the request or its file path was lost on reopening")
	}
}

func TestStaffMarkAPrintingBedDone(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	c := h.svc.Candidates("")
	bed := must(h.svc.SaveBed("", app.BedInput{Parts: []app.PartRef{{RequestID: c[0].RequestID, PartID: c[0].Part.ID}}}, "user:staff"))

	if _, err := h.svc.FinishBed(bed.ID, "user:staff"); err == nil {
		t.Fatal("a bed that never started was marked done")
	}

	staged := filepath.Join(h.dir, "tmp", "a.bgcode")
	_ = os.WriteFile(staged, []byte("GCDE"), 0o600)
	must(h.svc.AttachGcode(bed.ID, staged, "a.bgcode", "user:staff"))
	must(h.svc.StartBed(context.Background(), bed.ID, "p1", "user:staff"))

	finished := must(h.svc.FinishBed(bed.ID, "user:staff"))
	if finished.Status != store.BedFinished || finished.Outcome != app.OutcomeMarkedDone || finished.EndedAt == nil {
		t.Fatalf("got %s / %s", finished.Status, finished.Outcome)
	}

	request := must(h.svc.Find(done.Request.ID))
	if request.Parts[0].Status != store.PartReview {
		t.Fatalf("the part is %s, not waiting for review", request.Parts[0].Status)
	}

	// The printer's own end, seen later, changes nothing.
	h.svc.JobSettled("p1", event.JobSettled{JobID: "j", Outcome: event.JobCancelled, Ended: h.clock}, nil)

	if again := must(h.svc.FindBed(bed.ID)); again.Outcome != app.OutcomeMarkedDone || again.Parts[0].Result != "" {
		t.Fatalf("the late end changed the bed: %s / %q", again.Outcome, again.Parts[0].Result)
	}

	must(h.svc.ReviewBed(bed.ID, app.Review{}, "user:staff"))

	if request = must(h.svc.Find(done.Request.ID)); request.Parts[0].Status != store.PartPrinted {
		t.Fatalf("after the review the part is %s", request.Parts[0].Status)
	}
}

func TestWithoutAPickupStepAPrintedRequestIsCompleted(t *testing.T) {
	h := newHarness(t, func(s *settings.Sent) { s.PickupStep = false })

	done := must(h.submit("alice@example.edu", h.upload("gear.stl", "solid gear")))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	var refs []app.PartRef
	for _, c := range h.svc.Candidates("") {
		refs = append(refs, app.PartRef{RequestID: c.RequestID, PartID: c.Part.ID})
	}

	bed := must(h.svc.SaveBed("", app.BedInput{Parts: refs}, "user:staff"))
	staged := filepath.Join(h.dir, "tmp", "gear.gcode")

	if err := os.WriteFile(staged, []byte("M486 S0 A\"gear.stl id:0 copy 0\"\n; printer_model = MK4S\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	bed = must(h.svc.AttachGcode(bed.ID, staged, "gear.gcode", "user:staff"))
	bed = must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))
	h.svc.JobStarted("mk4-1", event.JobStarted{JobID: "job-1", Started: h.clock})
	h.svc.JobSettled("mk4-1", event.JobSettled{JobID: "job-1", Outcome: event.JobFinished, Ended: h.clock}, nil)
	must(h.svc.ReviewBed(bed.ID, app.Review{}, "user:staff"))

	got := must(h.svc.Find(done.Request.ID))
	if got.Status != store.StatusCompleted {
		t.Fatalf("the request is %s, want completed without a pickup step", got.Status)
	}

	if app.StatusLabel(got.Status) != "Completed" {
		t.Fatalf("it reads %q", app.StatusLabel(got.Status))
	}
}
