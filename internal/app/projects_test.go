package app_test

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/estimate"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

const cubeSTL = `solid cube
facet normal 0 0 -1
outer loop
vertex 0 0 0
vertex 10 10 0
vertex 10 0 0
endloop
endfacet
facet normal 0 0 -1
outer loop
vertex 0 0 0
vertex 0 10 0
vertex 10 10 0
endloop
endfacet
facet normal 0 0 1
outer loop
vertex 0 0 10
vertex 10 0 10
vertex 10 10 10
endloop
endfacet
endsolid cube
`

// writeProject is main's writer, through the estimate package.
func writeProject(objects []app.ProjectObject, profile []byte) (app.ProjectResult, error) {
	parts := make([]estimate.BedObject, len(objects))
	for i, o := range objects {
		parts[i] = estimate.BedObject{Name: o.Name, File: o.File, Path: o.Path, Object: o.Object,
			Settings: estimate.Settings{LayerHeightMM: o.LayerMM, InfillPercent: o.InfillPercent, Supports: o.Supports, Copies: 1}}
	}

	project, err := estimate.WriteBedProject(parts, profile, "test")

	return app.ProjectResult{Data: project.Data, Skipped: project.Skipped, Outside: project.Outside}, err
}

func TestABedProjectRoundTrips(t *testing.T) {
	h := newHarness(t, nil)
	h.svc.WriteProject = writeProject

	done := must(h.svc.Submit(app.Submission{
		Name: "Alice Example", Email: "alice@example.edu", Accepted: true, Base: "http://portal.test",
		All:   map[string]any{"copies": "2", "infill": "40"},
		Files: []app.Upload{h.upload("cube.stl", cubeSTL), h.upload("part.step", "ISO-10303-21;")},
	}))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	var refs []app.PartRef
	for _, c := range h.svc.Candidates("") {
		refs = append(refs, app.PartRef{RequestID: c.RequestID, PartID: c.Part.ID})
	}

	bed := must(h.svc.SaveBed("", app.BedInput{Name: "Plate 1", Parts: refs}, "user:staff"))

	link, project, err := h.svc.WriteBedProject(bed.ID, false, "user:staff")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(link, "http://portal.test/dl/") || project.Name != "bed-"+bed.ID+" Plate 1.3mf" || !project.Generated {
		t.Fatalf("link %q, project %+v", link, project)
	}

	if len(project.Skipped) != 2 {
		t.Errorf("the two STEP copies should be skipped: %v", project.Skipped)
	}

	names := map[string]bool{}
	for _, name := range project.Names {
		names[name] = true
	}

	if !names["#0001 cube"] || !names["#0001 cube #2"] {
		t.Errorf("object names: %v", project.Names)
	}

	// The link downloads the project.
	_, files, err := h.svc.Download(link[strings.LastIndex(link, "/")+1:])
	if err != nil || len(files) != 1 || files[0].Name != project.Name {
		t.Fatalf("download: %v %v", files, err)
	}

	r, err := zip.OpenReader(h.svc.Store.Abs(files[0].Path))
	if err != nil {
		t.Fatalf("the project is not a zip: %v", err)
	}
	r.Close()

	// PrusaSlicer names the G-code after the project; the upload finds the bed.
	gcodeName := "bed-" + bed.ID + " Plate 1_0.4n_0.15mm_PLA_MK4S_1h2m.bgcode"
	if id, err := h.svc.BedOfUpload(gcodeName); err != nil || id != bed.ID {
		t.Fatalf("bed of %q: %q %v", gcodeName, id, err)
	}

	if _, err := h.svc.BedOfUpload("benchy.gcode"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("a file naming no bed: %v", err)
	}

	if _, err := h.svc.BedOfUpload("bed-AAAAAAAA x.gcode"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown bed: %v", err)
	}

	// The labels the G-code repeats match each copy exactly.
	staged := filepath.Join(h.dir, "tmp", "upload.gcode")
	_ = os.WriteFile(staged, []byte("; printing object #0001 cube #2 id:1 copy 0\n; printing object #0001 cube id:0 copy 0\n"), 0o600)
	bed = must(h.svc.AttachGcode(bed.ID, staged, gcodeName, "user:staff"))

	request := must(h.svc.Find(done.Request.ID))
	for _, ref := range bed.Parts {
		part, _ := request.Part(ref.PartID)
		if part.Name != "cube" {
			continue
		}

		want := "#0001 cube"
		if part.Copy == 2 {
			want = "#0001 cube #2"
		}

		if ref.Object != want {
			t.Errorf("copy %d matched %q, want %q", part.Copy, ref.Object, want)
		}
	}

	// A project saved from PrusaSlicer replaces the written one and keeps its names.
	saved := filepath.Join(h.dir, "tmp", "saved.3mf")
	_ = os.WriteFile(saved, []byte("PK edited"), 0o600)
	bed = must(h.svc.AttachProject(bed.ID, saved, "Plate 1 edited.3mf", "user:staff"))

	if bed.Project.Generated || bed.Project.Name != "Plate_1_edited.3mf" || len(bed.Project.Names) == 0 {
		t.Errorf("uploaded project: %+v", bed.Project)
	}

	if _, err := os.Stat(h.svc.Store.Abs(project.Path)); !os.IsNotExist(err) {
		t.Error("the written project was not removed")
	}

	// Opening it again hands out the edited one, unless a fresh one is asked.
	_, kept, err := h.svc.WriteBedProject(bed.ID, false, "user:staff")
	if err != nil || kept.Name != "Plate_1_edited.3mf" {
		t.Errorf("kept project: %+v %v", kept, err)
	}

	if _, err := h.svc.AttachProject(bed.ID, saved, "notes.txt", "user:staff"); !errors.Is(err, app.ErrInvalid) {
		t.Errorf("a non-3MF project: %v", err)
	}
}
