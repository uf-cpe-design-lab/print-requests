package app_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func TestCandidatesComeFirstChoiceThenByDeadline(t *testing.T) {
	h := newHarness(t, nil)

	ask := func(name, email, neededBy string, materials ...any) string {
		answers := map[string]any{}
		if neededBy != "" {
			answers["needed_by"] = neededBy
		}

		done := must(h.svc.Submit(app.Submission{Name: name, Email: email, Accepted: true, Answers: answers,
			All: map[string]any{"material": materials}, Files: []app.Upload{h.upload(name+".stl", "x")}}))
		must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

		return done.Request.Label()
	}

	alice := ask("alice", "alice@example.edu", "", "Prusament PLA Jet Black")
	bob := ask("bob", "bob@example.edu", "2026-12-20", "Prusament PLA Pristine White", "Prusament PLA Jet Black")
	carol := ask("carol", "carol@example.edu", "2026-12-10", "Prusament PLA Jet Black")
	ask("dave", "dave@example.edu", "", "Prusament PLA Pristine White")

	order := func(material string) (labels []string, first []bool) {
		for _, c := range h.svc.Candidates(material) {
			labels = append(labels, c.Label)
			first = append(first, c.First)

			if c.Settings == nil || len(c.Choices) == 0 {
				t.Errorf("candidate %s carries no settings or choices", c.Label)
			}
		}

		return labels, first
	}

	labels, first := order("Prusament PLA Jet Black")
	if !slices.Equal(labels, []string{carol, alice, bob}) || !slices.Equal(first, []bool{true, true, false}) {
		t.Errorf("for jet black got %v %v", labels, first)
	}

	if labels, _ = order(""); !slices.Equal(labels[:2], []string{carol, bob}) || len(labels) != 4 {
		t.Errorf("for any material got %v", labels)
	}

	if labels, _ = order("Prusament PETG Clear"); len(labels) != 0 {
		t.Errorf("for PETG got %v", labels)
	}
}

func TestABedIsRefused(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	refs := refsOf(request)

	submitted := must(h.submit("bob@example.edu", h.upload("c.stl", "z"))).Request
	planned := must(h.svc.SaveBed("", app.BedInput{Parts: refs[1:]}, "user:staff"))

	many := make([]app.PartRef, 201)
	for i := range many {
		many[i] = refs[0]
	}

	cases := []struct {
		name  string
		bed   string
		input app.BedInput
		want  error
	}{
		{"no parts", "", app.BedInput{}, app.ErrInvalid},
		{"too many parts", "", app.BedInput{Parts: many}, app.ErrInvalid},
		{"an unknown bed", "nope", app.BedInput{Parts: refs[:1]}, app.ErrNotFound},
		{"an unknown request", "", app.BedInput{Parts: []app.PartRef{{RequestID: "nope", PartID: "x"}}}, app.ErrNotFound},
		{"an unknown part", "", app.BedInput{Parts: []app.PartRef{{RequestID: request.ID, PartID: "x"}}}, app.ErrNotFound},
		{"a request not approved", "", app.BedInput{Parts: refsOf(submitted)}, app.ErrConflict},
		{"a part on another bed", "", app.BedInput{Parts: refs[1:]}, app.ErrConflict},
		{"a material the part does not take", "", app.BedInput{Material: "Prusament PETG Clear", Parts: refs[:1]}, app.ErrConflict},
	}

	for _, c := range cases {
		if _, err := h.svc.SaveBed(c.bed, c.input, "user:staff"); !errors.Is(err, c.want) {
			t.Errorf("%s answered %v, want %v", c.name, err, c.want)
		}
	}

	// A bed that started can no longer change.
	attach(t, h, planned, "M486 S0 A\"b.stl\"\n")
	must(h.svc.StartBed(context.Background(), planned.ID, "mk4-1", "user:staff"))

	if _, err := h.svc.SaveBed(planned.ID, app.BedInput{Parts: refs[:1]}, "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Errorf("changing a started bed answered %v", err)
	}
}

func TestChangingABedPutsItsOtherPartsBack(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	refs := refsOf(request)

	bed := must(h.svc.SaveBed("", app.BedInput{Parts: append(refs, refs[0])}, "user:staff"))
	if bed.Name != "Bed Dec 3 10:00" || len(bed.Parts) != 2 || bed.Status != app.BedDraft {
		t.Fatalf("the bed reads %q with %d parts, %s", bed.Name, len(bed.Parts), bed.Status)
	}

	attach(t, h, bed, "M486 S0 A\"a.stl\"\nM486 S1 A\"b.stl\"\n")

	bed = must(h.svc.SaveBed(bed.ID, app.BedInput{Name: "Plate", Material: "Prusament PLA Jet Black", Parts: refs[:1]}, "user:staff"))
	if bed.Status != store.BedPrepared || len(bed.Parts) != 1 || bed.Parts[0].Object != "a.stl" || bed.Parts[0].Material != "Prusament PLA Jet Black" {
		t.Fatalf("the changed bed reads %s %+v", bed.Status, bed.Parts)
	}

	got := must(h.svc.Find(request.ID))
	if got.Parts[1].Status != store.PartWaiting || got.Parts[1].BedID != "" || got.Parts[0].BedID != bed.ID {
		t.Fatalf("the parts read %+v", got.Parts)
	}
}

func TestGivingUpABedPutsItsPartsBack(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))
	bed := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff")), "M486 S0 A\"a.stl\"\n")
	folder := filepath.Join(h.dir, "print", bed.ID)

	if _, err := os.Stat(folder); err != nil {
		t.Fatalf("the G-code is not kept: %v", err)
	}

	bed = must(h.svc.ArchiveBed(bed.ID, "user:staff"))
	if bed.Status != store.BedArchived || bed.ReviewBy != "user:staff" {
		t.Fatalf("the bed reads %s", bed.Status)
	}

	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("the bed's folder is left: %v", err)
	}

	if got := must(h.svc.Find(request.ID)); got.Parts[0].Status != store.PartWaiting || got.Parts[0].BedID != "" {
		t.Errorf("the part reads %+v", got.Parts[0])
	}

	if len(h.svc.BedViews(false)) != 0 || len(h.svc.BedViews(true)) != 1 || len(h.svc.Beds()) != 1 {
		t.Error("an archived bed is listed without being asked for")
	}

	staged := h.stage("again.gcode", "G28\n")
	saved := h.stage("saved.3mf", "PK")
	h.svc.WriteProject = writeProject

	for name, err := range map[string]error{
		"archive again":  second(h.svc.ArchiveBed(bed.ID, "user:staff")),
		"attach G-code":  second(h.svc.AttachGcode(bed.ID, staged, "again.gcode", "user:staff")),
		"attach project": second(h.svc.AttachProject(bed.ID, saved, "saved.3mf", "user:staff")),
		"write project":  func() error { _, _, err := h.svc.WriteBedProject(bed.ID, false, "user:staff"); return err }(),
		"upload by name": second(h.svc.BedOfUpload("bed-" + bed.ID + ".gcode")),
		"reset":          second(h.svc.ResetBed(bed.ID, "user:staff")),
		"finish":         second(h.svc.FinishBed(bed.ID, "user:staff")),
		"review":         second(h.svc.ReviewBed(bed.ID, app.Review{}, "user:staff")),
	} {
		if !errors.Is(err, app.ErrConflict) {
			t.Errorf("%s on an archived bed answered %v", name, err)
		}
	}

	for name, err := range map[string]error{
		"archive": second(h.svc.ArchiveBed("nope", "")),
		"reset":   second(h.svc.ResetBed("nope", "")),
		"finish":  second(h.svc.FinishBed("nope", "")),
		"review":  second(h.svc.ReviewBed("nope", app.Review{}, "")),
		"view":    second(h.svc.BedViewOf("nope")),
		"find":    second(h.svc.FindBed("nope")),
		"link":    second(h.svc.ProjectLink("nope")),
	} {
		if !errors.Is(err, app.ErrNotFound) {
			t.Errorf("%s of an unknown bed answered %v", name, err)
		}
	}
}

// second answers the error of a call that answers a value and an error.
func second[T any](_ T, err error) error { return err }

func TestABinaryGcodeNamesItsObjectsAndTheirNumbers(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("bracket.stl", "x"), h.upload("knob.stl", "y"))
	bed := must(h.svc.SaveBed("", app.BedInput{Name: "Plate", Parts: refsOf(request)}, "user:staff"))

	raw := bgcode("Producer=PrusaSlicer 2.9.2\n",
		"printer_model=MK4S\nfilament used [g]=12.5\nestimated printing time (normal mode)=1h 2m 3s\n"+
			`objects_info={"objects":[{"name":"knob.stl id:0 copy 0"},{"name":"bracket.stl id:1 copy 0"}]}`+"\n")
	staged := h.stage("plate.bgcode", string(raw))

	bed = must(h.svc.AttachGcode(bed.ID, staged, "plate.bgcode", "user:staff"))
	if bed.Gcode.Seconds != 3723 || bed.Gcode.Grams != 12.5 || bed.Model != "MK4S" || len(bed.Gcode.Objects) != 2 || bed.Gcode.Path != "" && bed.Gcode.SHA256 == "" {
		t.Fatalf("the G-code reads %+v, model %q", bed.Gcode, bed.Model)
	}

	view := must(h.svc.BedViewOf(bed.ID))
	if view.Gcode.Path != "" {
		t.Error("the bed view tells where the G-code is on disk")
	}

	ids := map[string]int{}
	for _, part := range view.Parts {
		if part.ObjectID == nil {
			t.Fatalf("%s has no printer number: %+v", part.Name, part)
		}

		ids[part.Name] = *part.ObjectID
	}

	if ids["knob"] != 0 || ids["bracket"] != 1 {
		t.Fatalf("the printer numbers are %v", ids)
	}

	// The printer skips the knob by its number.
	must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))
	must(h.svc.DropPrintingPart(context.Background(), bed.ID, request.ID, request.Parts[1].ID, app.TakenAgain, true, "user:staff"))

	if cmd := h.fleet.commands[0]; cmd.Verb != "core.command.cancel_object" || cmd.Args["id"] != "0" {
		t.Fatalf("the printer was told %+v", cmd)
	}
}

func TestAGcodeUploadIsRefused(t *testing.T) {
	h := newHarness(t, nil)
	bed := must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(approved(t, h, h.upload("a.stl", "x")))}, "user:staff"))
	gcode := h.stage("plate.gcode", "G28\n")

	cases := []struct {
		name, bed, staged, file string
		want                    error
	}{
		{"not G-code", bed.ID, gcode, "plate.txt", app.ErrInvalid},
		{"empty", bed.ID, h.stage("empty.gcode", ""), "plate.gcode", app.ErrInvalid},
		{"an unknown bed", "nope", gcode, "plate.gcode", app.ErrNotFound},
	}

	for _, c := range cases {
		if _, err := h.svc.AttachGcode(c.bed, c.staged, c.file, "user:staff"); !errors.Is(err, c.want) {
			t.Errorf("%s answered %v", c.name, err)
		}
	}

	if _, err := h.svc.AttachGcode(bed.ID, filepath.Join(h.dir, "tmp", "missing"), "plate.gcode", "user:staff"); err == nil {
		t.Error("a missing upload was taken")
	}
}

func checkTexts(bed *store.Bed) string {
	var out []string
	for _, c := range bed.Checks {
		out = append(out, c.Level+"/"+c.Source+": "+c.Text)
	}

	return strings.Join(out, "\n")
}

func TestGcodeChecksNameWhatDiffers(t *testing.T) {
	h := newHarness(t, nil)
	bed := attach(t, h, preparedBed(t, h, "*"), labels+"; printer_model = MK4S\n")

	if len(bed.Checks) != 0 {
		t.Fatalf("a matching G-code raised:\n%s", checkTexts(bed))
	}

	bed = attach(t, h, bed, labels+"M486 S3 A\"spare.stl\"\n; printer_model = COREONE\n; fill_density = 40%\n; support_material = 1\n; support_material_buildplate_only = 1\n")
	all := checkTexts(bed)

	for _, want := range []string{
		"info/gcode: Sliced for COREONE now; the G-code before was for MK4S.",
		"info/gcode: In the G-code but not a part of this bed: spare.stl.",
		"warning/gcode: The print's infill is 40%; #0001 a, #0001 b, #0001 c asked for 15%.",
		"warning/gcode: The print uses supports from the build plate; #0001 a, #0001 b, #0001 c asked for no supports.",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}

	h2 := newHarness(t, nil)
	if all = checkTexts(attach(t, h2, preparedBed(t, h2, "*"), "; printer_model = MK4S\n")); !strings.Contains(all, "info/gcode: The G-code names no objects") {
		t.Errorf("a G-code without objects raised:\n%s", all)
	}
}

func TestASupportsAndMaterialMismatchIsNamed(t *testing.T) {
	h := newHarness(t, nil)

	done := must(h.svc.Submit(app.Submission{Name: "Alice Example", Email: "alice@example.edu", Accepted: true,
		All:   map[string]any{"supports": "buildplate", "material": []any{"*"}},
		Files: []app.Upload{h.upload("a.stl", "x")}}))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	bed := must(h.svc.SaveBed("", app.BedInput{Material: "Prusament PETG Clear", Parts: refsOf(must(h.svc.Find(done.Request.ID)))}, "user:staff"))
	bed = attach(t, h, bed, "M486 S0 A\"a.stl\"\n; support_material = 1\n; support_material_buildplate_only = 0\n; filament_type = PLA\n")
	all := checkTexts(bed)

	for _, want := range []string{
		"The print uses supports everywhere; #0001 a asked for supports from the build plate.",
		"Sliced for PLA, and the bed's material Prusament PETG Clear is PETG.",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}

func TestAProjectThatCannotBeReadIsNamed(t *testing.T) {
	h := newHarness(t, nil)
	bed := preparedBed(t, h, "*")

	bed = must(h.svc.AttachProject(bed.ID, h.stage("broken.3mf", "PK not a zip"), "broken.3mf", "user:staff"))
	if all := checkTexts(bed); !strings.HasPrefix(all, "info/project: The project could not be read to check it") {
		t.Fatalf("the checks read:\n%s", all)
	}

	if _, err := h.svc.AttachProject(bed.ID, h.stage("empty.3mf", ""), "empty.3mf", "user:staff"); !errors.Is(err, app.ErrInvalid) {
		t.Errorf("an empty project answered %v", err)
	}

	if _, err := h.svc.AttachProject(bed.ID, filepath.Join(h.dir, "tmp", "missing"), "x.3mf", "user:staff"); err == nil {
		t.Error("a missing upload was taken")
	}

	if _, err := h.svc.AttachProject("nope", h.stage("x.3mf", "PK"), "x.3mf", "user:staff"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown bed answered %v", err)
	}

	// The same name again replaces the file in place.
	bed = must(h.svc.AttachProject(bed.ID, h.stage("broken2.3mf", "PK again"), "broken.3mf", "user:staff"))
	if raw, _ := os.ReadFile(filepath.Join(h.dir, "print", bed.ID, "project", "broken.3mf")); string(raw) != "PK again" {
		t.Errorf("the project holds %q", raw)
	}
}

func TestABedProjectCarriesEachPartsSettings(t *testing.T) {
	h := newHarness(t, nil)

	var asked []app.ProjectObject
	h.svc.WriteProject = func(objects []app.ProjectObject, profile []byte) (app.ProjectResult, error) {
		asked = objects

		return app.ProjectResult{Data: []byte("PK project"), Skipped: []string{"none"}}, nil
	}

	done := must(h.svc.Submit(app.Submission{Name: "Alice Example", Email: "alice@example.edu", Accepted: true,
		All:   map[string]any{"layer_height": "0.20", "infill": "40", "supports": "buildplate", "copies": "2"},
		Files: []app.Upload{h.upload("bracket.stl", "x"), h.upload("Set.3mf", "PK")}}))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	request := must(h.svc.Find(done.Request.ID))
	lid := request.Parts[2].ID
	request = must(h.svc.EditParts(request.ID, nil, []app.PartChange{{ID: lid, Name: "lid"}, {Name: "spacer"}}, "user:staff"))

	bed := must(h.svc.SaveBed("", app.BedInput{Name: `Plate: "A/B"`, Parts: refsOf(request)}, "user:staff"))

	link, project, err := h.svc.WriteBedProject(bed.ID, false, "user:staff")
	if err != nil {
		t.Fatal(err)
	}

	if project.Name != "bed-"+bed.ID+" Plate A B.3mf" || !project.Generated || !strings.HasPrefix(link, "http://portal.test/dl/") ||
		project.Skipped[0] != "none" {
		t.Fatalf("the project reads %+v, link %q", project, link)
	}

	names := []string{}
	for _, object := range asked {
		names = append(names, object.Name)

		if object.LayerMM != 0.2 || object.InfillPercent != 40 || object.Supports != "buildplate" {
			t.Errorf("%s asks %+v", object.Name, object)
		}

		if _, err := os.Stat(object.Path); err != nil {
			t.Errorf("%s points at %q: %v", object.Name, object.Path, err)
		}
	}

	// The fileless spacer has no model to lay; the renamed 3MF part names
	// the object of its file it is.
	if strings.Join(names, "|") != "#0001 bracket|#0001 bracket #2|#0001 lid|#0001 Set #2" {
		t.Fatalf("the objects are %v", names)
	}

	if asked[2].Object != "lid" || asked[3].Object != "" {
		t.Errorf("the 3MF objects are %q and %q", asked[2].Object, asked[3].Object)
	}

	if project.Names[request.ID+"/"+lid] != "#0001 lid" || len(project.Names) != 4 {
		t.Errorf("the names are %v", project.Names)
	}

	if view := must(h.svc.BedViewOf(bed.ID)); view.Project.Path != "" || view.Project.Name != project.Name {
		t.Errorf("the bed view's project reads %+v", view.Project)
	}

	// An uploaded project is handed out again unless a fresh one is asked.
	must(h.svc.AttachProject(bed.ID, h.stage("edited.3mf", "PK edited"), "edited.3mf", "user:staff"))

	if _, kept, _ := h.svc.WriteBedProject(bed.ID, false, "user:staff"); kept.Generated || kept.Name != "edited.3mf" {
		t.Errorf("the kept project is %+v", kept)
	}

	_, fresh, err := h.svc.WriteBedProject(bed.ID, true, "user:staff")
	if err != nil || !fresh.Generated {
		t.Fatalf("a fresh project is %+v %v", fresh, err)
	}

	if _, err := os.Stat(filepath.Join(h.dir, "print", bed.ID, "project", "edited.3mf")); !os.IsNotExist(err) {
		t.Errorf("the replaced upload is left: %v", err)
	}
}

func TestABedProjectIsRefused(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))
	bed := must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff"))

	if _, _, err := h.svc.WriteBedProject(bed.ID, false, "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Errorf("without a writer got %v", err)
	}

	h.svc.WriteProject = func([]app.ProjectObject, []byte) (app.ProjectResult, error) {
		return app.ProjectResult{}, errors.New("the part is larger than the bed")
	}

	if _, _, err := h.svc.WriteBedProject(bed.ID, false, "user:staff"); !errors.Is(err, app.ErrInvalid) || !strings.Contains(err.Error(), "larger than the bed") {
		t.Errorf("a failing writer answered %v", err)
	}

	if _, _, err := h.svc.WriteBedProject("nope", false, "user:staff"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown bed answered %v", err)
	}

	if _, err := h.svc.ProjectLink(bed.ID); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("a link to a missing project answered %v", err)
	}

	request = must(h.svc.EditParts(request.ID, nil, []app.PartChange{{Name: "spacer"}}, "user:staff"))
	fileless := must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff"))

	if _, _, err := h.svc.WriteBedProject(fileless.ID, false, "user:staff"); !errors.Is(err, app.ErrInvalid) {
		t.Errorf("a bed of fileless parts answered %v", err)
	}

	if name := app.ProjectName(&store.Bed{ID: "abcdefgh", Name: "\x01*"}); name != "bed-abcdefgh.3mf" {
		t.Errorf("an unprintable name gives %q", name)
	}
}

func TestStartingABed(t *testing.T) {
	h := newHarness(t, nil)
	fleet := &scriptFleet{commandID: "cmd-1"}
	h.svc.Fleet = fleet

	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	refs := refsOf(request)
	bed := must(h.svc.SaveBed("", app.BedInput{Name: "Plate 1", Parts: refs[:1]}, "user:staff"))
	other := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Name: "Plate 2", Parts: refs[1:]}, "user:staff")), "G28\n")
	ctx := context.Background()

	if _, err := h.svc.StartBed(ctx, bed.ID, "mk4-1", "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Errorf("a bed with no G-code answered %v", err)
	}

	attach(t, h, bed, "M486 S0 A\"a.stl\"\n")

	if _, err := h.svc.StartBed(ctx, bed.ID, "", "user:staff"); !errors.Is(err, app.ErrInvalid) {
		t.Errorf("no printer answered %v", err)
	}

	if _, err := h.svc.StartBed(ctx, "nope", "mk4-1", "user:staff"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown bed answered %v", err)
	}

	for _, c := range []struct {
		err  error
		want error
	}{
		{deviceapi.ErrBusy, app.ErrConflict},
		{deviceapi.ErrPrintRefused, app.ErrConflict},
		{deviceapi.ErrDenied, app.ErrForbidden},
		{deviceapi.ErrNoFile, app.ErrConflict},
	} {
		fleet.mu.Lock()
		fleet.printErr = fmt.Errorf("deviceapi: print: %w", c.err)
		fleet.mu.Unlock()

		if _, err := h.svc.StartBed(ctx, bed.ID, "mk4-1", "user:staff"); !errors.Is(err, c.want) {
			t.Errorf("%v answered %v, want %v", c.err, err, c.want)
		}
	}

	fleet.mu.Lock()
	fleet.printErr = errors.New("the connection dropped")
	fleet.mu.Unlock()

	if _, err := h.svc.StartBed(ctx, bed.ID, "mk4-1", "user:staff"); err == nil || errors.Is(err, app.ErrConflict) ||
		!strings.Contains(err.Error(), "start the print") {
		t.Errorf("another error answered %v", err)
	}

	if got := must(h.svc.FindBed(bed.ID)); got.Status != store.BedPrepared {
		t.Fatalf("a failed start left the bed %s", got.Status)
	}

	fleet.mu.Lock()
	fleet.printErr = nil
	fleet.mu.Unlock()

	started := must(h.svc.StartBed(ctx, bed.ID, "mk4-1", "user:operator"))
	if started.Status != store.BedPrinting || started.Device != "mk4-1" || started.StartedBy != "user:operator" ||
		started.Landing != "usb/Plate_1-plate.gcode.landed" || started.StartedAt == nil {
		t.Fatalf("the started bed reads %+v", started)
	}

	if p := fleet.printed[0]; p.Source != bed.ID+"/plate.gcode" || p.Path != "usb/Plate_1-plate.gcode" || !p.KeepBoth ||
		p.Storage != deviceapi.ModuleDataStorage || p.ID != "mk4-1" {
		t.Fatalf("the printer was asked %+v", p)
	}

	if got := must(h.svc.Find(request.ID)); got.Status != store.StatusPrinting || got.Parts[0].Status != store.PartPrinting {
		t.Fatalf("the request reads %s / %s", got.Status, got.Parts[0].Status)
	}

	if _, err := h.svc.StartBed(ctx, other.ID, "mk4-1", "user:staff"); !errors.Is(err, app.ErrConflict) || !strings.Contains(err.Error(), "Plate 1") {
		t.Errorf("a busy printer answered %v", err)
	}

	must(h.svc.StartBed(ctx, other.ID, "xl-1", "user:staff"))
}

func TestTakingAPartOffIsRefused(t *testing.T) {
	h := newHarness(t, nil)
	fleet := &scriptFleet{}
	h.svc.Fleet = fleet
	ctx := context.Background()

	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	refs := refsOf(request)
	bed := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Parts: refs}, "user:staff")), "M486 S7 A\"a.stl\"\n")

	if _, err := h.svc.DropPrintingPart(ctx, bed.ID, request.ID, refs[0].PartID, app.TakenDropped, false, ""); !errors.Is(err, app.ErrConflict) {
		t.Errorf("a prepared bed answered %v", err)
	}

	must(h.svc.StartBed(ctx, bed.ID, "mk4-1", "user:staff"))

	cases := []struct {
		name, bed, part, outcome string
		cancel                   bool
		want                     error
	}{
		{"an unknown outcome", bed.ID, refs[0].PartID, "later", false, app.ErrInvalid},
		{"an unknown bed", "nope", refs[0].PartID, app.TakenDropped, false, app.ErrNotFound},
		{"a part not on the bed", bed.ID, "nope", app.TakenDropped, false, app.ErrNotFound},
		{"an object the G-code does not name", bed.ID, refs[1].PartID, app.TakenDropped, true, app.ErrConflict},
	}

	for _, c := range cases {
		if _, err := h.svc.DropPrintingPart(ctx, c.bed, request.ID, c.part, c.outcome, c.cancel, "user:staff"); !errors.Is(err, c.want) {
			t.Errorf("%s answered %v, want %v", c.name, err, c.want)
		}
	}

	fleet.mu.Lock()
	fleet.commandErr = errors.New("the printer is offline")
	fleet.mu.Unlock()

	if _, err := h.svc.DropPrintingPart(ctx, bed.ID, request.ID, refs[0].PartID, app.TakenDropped, true, "user:staff"); !errors.Is(err, app.ErrConflict) ||
		!strings.Contains(err.Error(), "offline") {
		t.Errorf("a failed command answered %v", err)
	}

	if cmd := fleet.commands[0]; cmd.Args["id"] != "7" || cmd.ID != "mk4-1" {
		t.Errorf("the printer was told %+v", cmd)
	}

	h.svc.Fleet = nil

	if _, err := h.svc.DropPrintingPart(ctx, bed.ID, request.ID, refs[0].PartID, app.TakenDropped, true, "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Errorf("without a fleet got %v", err)
	}

	// Without the printer, the part still comes off; the timeline names who.
	must(h.svc.DropPrintingPart(ctx, bed.ID, request.ID, refs[1].PartID, app.TakenDropped, false, ""))

	got := must(h.svc.Find(request.ID))
	if last := got.Timeline[len(got.Timeline)-1]; last.Who != "staff" || !strings.Contains(last.Text, "b was taken off the print") {
		t.Errorf("the timeline ends %+v", last)
	}
}

func TestAStuckBedIsResetOrMarkedDone(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))
	bed := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff")), "M486 S0 A\"a.stl\"\n")

	for name, err := range map[string]error{
		"reset":  second(h.svc.ResetBed(bed.ID, "user:staff")),
		"finish": second(h.svc.FinishBed(bed.ID, "user:staff")),
		"review": second(h.svc.ReviewBed(bed.ID, app.Review{}, "user:staff")),
	} {
		if !errors.Is(err, app.ErrConflict) {
			t.Errorf("%s of a prepared bed answered %v", name, err)
		}
	}

	must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))

	reset := must(h.svc.ResetBed(bed.ID, "user:staff"))
	if reset.Status != store.BedPrepared || reset.Device != "" || !strings.Contains(reset.Note, "Reset by user:staff") {
		t.Fatalf("the reset bed reads %+v", reset)
	}

	if got := must(h.svc.Find(request.ID)); got.Status != store.StatusApproved || got.Parts[0].Status != store.PartPlanned {
		t.Fatalf("after the reset the request reads %s / %s", got.Status, got.Parts[0].Status)
	}

	must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))
	must(h.svc.FinishBed(bed.ID, "user:staff"))

	got := must(h.svc.Find(request.ID))
	if got.Status != store.StatusPrinting || !strings.Contains(got.Timeline[len(got.Timeline)-1].Text, "marked done") {
		t.Fatalf("a part waiting for review leaves the request %s", got.Status)
	}
}

func TestPrinterEventsFindTheirBed(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"), h.upload("b.stl", "y"))
	bed := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff")), "G28\n")
	must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))

	status := func() (string, string) {
		got := must(h.svc.FindBed(bed.ID))

		return got.Status, got.JobID
	}

	h.svc.JobStarted("xl-1", event.JobStarted{JobID: "job-1", Started: h.clock})
	h.svc.JobStarted("mk4-1", event.JobStarted{JobID: "old", Started: h.clock.Add(-time.Hour)})

	if s, job := status(); s != store.BedSending || job != "" {
		t.Fatalf("another printer's or an older job moved the bed: %s %s", s, job)
	}

	h.svc.JobStarted("mk4-1", event.JobStarted{JobID: "job-1", Started: h.clock})
	h.svc.JobStarted("mk4-1", event.JobStarted{JobID: "job-2", Started: h.clock})

	if s, job := status(); s != store.BedPrinting || job != "job-1" {
		t.Fatalf("the bed reads %s %s", s, job)
	}

	h.svc.JobSettled("mk4-1", event.JobSettled{JobID: "job-2", Outcome: event.JobFinished}, nil)
	h.svc.JobSettled("xl-1", event.JobSettled{JobID: "job-1", Outcome: event.JobFinished}, nil)

	if s, _ := status(); s != store.BedPrinting {
		t.Fatalf("another job ended the bed: %s", s)
	}

	// The G-code named no objects; the printer's report does, and the
	// cancelled one is suggested for a reprint.
	h.svc.JobSettled("mk4-1", event.JobSettled{JobID: "job-1", Outcome: event.JobFinished}, []deviceapi.JobObject{
		{ID: 0, Name: "a.stl"}, {ID: 1, Name: "b.stl", Cancelled: true},
	})

	got := must(h.svc.FindBed(bed.ID))
	if got.Status != store.BedFinished || got.EndedAt == nil || !got.EndedAt.Equal(h.clock) || len(got.Objects) != 2 {
		t.Fatalf("the ended bed reads %+v", got)
	}

	results := map[string]string{}
	for _, ref := range got.Parts {
		results[ref.Object] = ref.Result
	}

	if results["a.stl"] != "" || results["b.stl"] != "reprint" {
		t.Fatalf("the suggestions are %v", results)
	}
}

func TestOldGcodeIsReadAgain(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))
	bed := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff")), "G28\n")

	if bed.Model != "" || len(bed.Gcode.Labels) != 0 {
		t.Fatalf("the bare G-code reads %+v", bed.Gcode)
	}

	// The file on disk says more than was read when it came.
	raw := "M486 S4 A\"a.stl\"\n; printer_model = MK4S\n; estimated printing time (normal mode) = 10m\n; filament used [g] = 3\n"
	if err := os.WriteFile(filepath.Join(h.dir, "print", bed.ID, "plate.gcode"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	h.svc.RereadGcode()

	got := must(h.svc.FindBed(bed.ID))
	if got.Model != "MK4S" || got.Gcode.Seconds != 600 || got.Gcode.Grams != 3 || len(got.Gcode.Objects) != 1 || got.Gcode.Objects[0].ID != 4 ||
		got.Parts[0].Object != "a.stl" || got.Checks == nil {
		t.Fatalf("after reading again the bed reads %+v %+v", got, got.Gcode)
	}

	if len(got.Checks) != 0 {
		t.Errorf("the checks read:\n%s", checkTexts(got))
	}
}

// A printer that reconnects repeats the end of its last print. A bed just
// sent to it, which no print has claimed yet, must not take that end.
func TestTheEndOfAnEarlierPrintDoesNotEndANewBed(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))
	bed := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff")), "G28\n")
	must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))

	earlier := event.JobSettled{JobID: "old", Outcome: event.JobUnknown,
		Started: h.clock.Add(-2 * time.Hour), Ended: h.clock.Add(-5 * time.Minute)}
	h.svc.JobSettled("mk4-1", earlier, []deviceapi.JobObject{{ID: 0}, {ID: 1}})

	got := must(h.svc.FindBed(bed.ID))
	if got.Status != store.BedSending || got.JobID != "" || len(got.Objects) != 0 {
		t.Fatalf("the earlier print ended the new bed: %s, job %q, objects %v", got.Status, got.JobID, got.Objects)
	}

	// The bed's own print, begun after it was sent, still ends it.
	h.svc.JobSettled("mk4-1", event.JobSettled{JobID: "new", Outcome: event.JobFinished, Started: h.clock, Ended: h.clock}, nil)

	if got := must(h.svc.FindBed(bed.ID)); got.Status != store.BedFinished || got.JobID != "new" {
		t.Fatalf("the bed's own print left it %s, job %q", got.Status, got.JobID)
	}
}
