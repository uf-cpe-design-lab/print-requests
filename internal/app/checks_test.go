package app_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// preparedBed answers a bed of a.stl, b.stl and c.stl, each asking for 0.15 mm,
// 15% infill and no supports, in Prusament PLA Jet Black (a PLA), or with no
// preference.
func preparedBed(t *testing.T, h *harness, material string) *store.Bed {
	t.Helper()

	done := must(h.svc.Submit(app.Submission{
		Name: "A", Email: "a@example.edu", Accepted: true, Base: "http://portal.test",
		All:   map[string]any{"material": []any{material}, "layer_height": "0.15", "infill": "15", "supports": "none"},
		Files: []app.Upload{h.upload("a.stl", "solid a"), h.upload("b.stl", "solid b"), h.upload("c.stl", "solid c")},
	}))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	var refs []app.PartRef
	for _, c := range h.svc.Candidates("") {
		refs = append(refs, app.PartRef{RequestID: c.RequestID, PartID: c.Part.ID})
	}

	return must(h.svc.SaveBed("", app.BedInput{Name: "Plate", Parts: refs}, "user:staff"))
}

func attach(t *testing.T, h *harness, bed *store.Bed, text string) *store.Bed {
	t.Helper()

	staged := filepath.Join(h.dir, "tmp", "plate.gcode")
	if err := os.WriteFile(staged, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return must(h.svc.AttachGcode(bed.ID, staged, "plate.gcode", "user:staff"))
}

const labels = "M486 S0 A\"a.stl\"\nM486 S1 A\"b.stl\"\nM486 S2 A\"c.stl\"\n"

func texts(checks []store.Check) string {
	var out []string
	for _, c := range checks {
		out = append(out, c.Level+": "+c.Text)
	}

	return strings.Join(out, "\n")
}

func TestGcodeThatMatchesRaisesNothing(t *testing.T) {
	h := newHarness(t, nil)
	bed := attach(t, h, preparedBed(t, h, "Prusament PLA Jet Black"), labels+
		"; layer_height = 0.15\n; fill_density = 15%\n; support_material = 0\n; filament_type = PLA\n; printer_model = MK4S\n")

	if len(bed.Checks) != 0 {
		t.Fatalf("checks:\n%s", texts(bed.Checks))
	}
}

func TestGcodeChecksWarn(t *testing.T) {
	h := newHarness(t, nil)
	bed := attach(t, h, preparedBed(t, h, "Prusament PLA Jet Black"),
		"M486 S0 A\"a.stl\"\nM486 S1 A\"b.stl\"\nM486 S3 A\"spare.stl\"\n"+
			"; layer_height = 0.2\n; fill_density = 15%\n; support_material = 1\n; filament_type = PETG\n")

	all := texts(bed.Checks)
	for _, want := range []string{
		"Not found in the G-code: #0001 c",
		"not a part of this bed: spare.stl",
		"The print's layer height is 0.2 mm; #0001 a, #0001 b, #0001 c asked for 0.15 mm",
		"The print uses supports everywhere",
		"Sliced for PETG; #0001 a, #0001 b, #0001 c asked for PLA",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}

	if strings.Contains(all, "infill") {
		t.Errorf("a matching infill warned:\n%s", all)
	}
}

func TestNoPreferenceSkipsTheFilamentCheck(t *testing.T) {
	h := newHarness(t, nil)
	bed := attach(t, h, preparedBed(t, h, "*"), labels+"; layer_height = 0.15\n; fill_density = 15%\n; support_material = 0\n; filament_type = PETG\n")

	if len(bed.Checks) != 0 {
		t.Fatalf("checks:\n%s", texts(bed.Checks))
	}
}

func TestProjectChecksEachObject(t *testing.T) {
	h := newHarness(t, nil)
	bed := preparedBed(t, h, "Prusament PLA Jet Black")

	path := filepath.Join(h.dir, "tmp", "saved.3mf")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	z := zip.NewWriter(f)
	w, _ := z.Create("Metadata/Slic3r_PE.config")
	_, _ = w.Write([]byte("; layer_height = 0.2\n; fill_density = 15%\n; support_material = 0\n; filament_type = PLA\n"))
	w, _ = z.Create("Metadata/Slic3r_PE_model.config")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><config>` +
		`<object id="1"><metadata type="object" key="name" value="#0001 a"/><metadata type="object" key="layer_height" value="0.15"/></object>` +
		`<object id="2"><metadata type="object" key="name" value="#0001 b"/></object>` +
		`</config>`))
	_ = z.Close()
	_ = f.Close()

	bed = must(h.svc.AttachProject(bed.ID, path, "saved.3mf", "user:staff"))
	all := texts(bed.Checks)

	if !strings.Contains(all, "No object of the project is named for #0001 c") {
		t.Errorf("the missing object is not named:\n%s", all)
	}

	if !strings.Contains(all, "#0001 b is sliced with layer height 0.2 mm, but asked for 0.15 mm") || strings.Contains(all, "#0001 a is sliced") {
		t.Errorf("the per-object layer height is not checked right:\n%q", all)
	}
}
