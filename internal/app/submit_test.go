package app_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// withQuestions saves the default form with a required request question
// shown on the board and an optional part question.
func withQuestions(t *testing.T, h *harness) {
	t.Helper()

	spec := h.svc.DefaultForm()
	spec.Fields = append(spec.Fields,
		form.Field{ID: "department", Type: form.TypeSelect, Scope: form.ScopeRequest, Label: "Department", Required: true, Board: true,
			Options: []form.Option{{Value: "mech", Label: "Mechanical"}, {Value: "elec", Label: "Electrical"}}},
		form.Field{ID: "finish", Type: form.TypeSelect, Scope: form.ScopePart, Label: "Finish",
			Options: []form.Option{{Value: "matte", Label: "Matte"}, {Value: "glossy", Label: "Glossy"}}},
	)
	must(h.svc.SetForm(spec))
}

func TestASubmissionKeepsEachFilesOwnSettings(t *testing.T) {
	h := newHarness(t, nil)
	withQuestions(t, h)

	bracket := h.upload("bracket.stl", "solid bracket")
	bracket.Own = map[string]any{"copies": 3.0, "layer_height": "0.20", "material": []any{"Prusament PETG Clear"}, "finish": "glossy"}
	knob := h.upload("knob.stl", "solid knob")

	done := must(h.svc.Submit(app.Submission{
		Name: "  Alice Example  ", Email: "Alice@Example.EDU", Accepted: true, Base: "http://portal.test",
		Answers: map[string]any{"group": "Team 7", "department": "mech", "title": "Camera mount", "needed_by": "2026-12-20"},
		All:     map[string]any{"material": []any{"Prusament PLA Jet Black"}, "infill": "40", "copies": "2", "finish": "matte"},
		Files:   []app.Upload{bracket, knob},
	}))

	request := done.Request
	if request.Email != "alice@example.edu" || request.Name != "Alice Example" || request.Title != "Camera mount" {
		t.Fatalf("the request reads %q %q %q", request.Email, request.Name, request.Title)
	}

	if request.Group != "Team 7 · Mechanical" {
		t.Errorf("the board text is %q", request.Group)
	}

	if request.Options.NeededBy != "2026-12-20" || len(request.Options.Materials) != 1 || request.Options.Materials[0] != "Prusament PLA Jet Black" {
		t.Errorf("options %+v", request.Options)
	}

	if len(request.Files) != 2 || len(request.Parts) != 5 {
		t.Fatalf("got %d files and %d parts, want 2 and 3+2", len(request.Files), len(request.Parts))
	}

	own, shared := request.Files[0].Settings, request.Files[1].Settings
	if own.Copies != 3 || own.LayerHeight != "0.20" || own.Infill != "40" || !own.Own || len(own.Materials) != 1 || own.Materials[0] != "Prusament PETG Clear" {
		t.Errorf("the bracket's settings are %+v", own)
	}

	if shared.Copies != 2 || shared.LayerHeight != "0.15" || shared.Infill != "40" || shared.Own || shared.Materials != nil {
		t.Errorf("the knob's settings are %+v", shared)
	}

	finish := func(settings *store.PrintSettings) string {
		for _, answer := range settings.Answers {
			if answer.ID == "finish" {
				return answer.Text
			}
		}

		return ""
	}

	if finish(own) != "Glossy" || finish(shared) != "Matte" {
		t.Errorf("the part question reads %q and %q", finish(own), finish(shared))
	}

	for _, part := range request.Parts {
		want := "Prusament PLA Jet Black"
		if part.FileID == request.Files[0].ID {
			want = "Prusament PETG Clear"
		}

		if choices := request.Choices(&part); len(choices) != 1 || choices[0] != want {
			t.Errorf("part %s copy %d takes %v, want %s", part.Name, part.Copy, choices, want)
		}
	}

	if copies := request.Parts[2]; copies.Name != "bracket" || copies.Copy != 3 {
		t.Errorf("the third part is %+v", copies)
	}

	for _, file := range request.Files {
		if _, err := os.Stat(h.svc.Store.Abs(file.Path)); err != nil {
			t.Errorf("%s is not kept: %v", file.Name, err)
		}
	}
}

func TestASubmissionWithoutTitleOrMaterialTakesDefaults(t *testing.T) {
	h := newHarness(t, nil)

	done := must(h.svc.Submit(app.Submission{
		Name: "Alice Example", Email: "alice@example.edu", Accepted: true,
		Files: []app.Upload{h.upload("Gear Box.3mf", "PK"), h.upload("b.stl", "x")},
	}))

	if done.Request.Title != "Gear Box" {
		t.Errorf("the title is %q, want the first file's stem", done.Request.Title)
	}

	if m := done.Request.Options.Materials; len(m) != 1 || m[0] != store.AnyMaterial {
		t.Errorf("the materials are %v, want no preference", m)
	}

	if done.Request.Files[0].Settings.Copies != 1 {
		t.Errorf("copies default to %d", done.Request.Files[0].Settings.Copies)
	}
}

func TestASubmissionIsRefused(t *testing.T) {
	h := newHarness(t, func(s *settings.Sent) { s.MaxUploadMiB = 1; s.MaxFiles = 2 })
	withQuestions(t, h)

	good := map[string]any{"department": "elec"}

	cases := []struct {
		name string
		sub  func() app.Submission
		want string
	}{
		{"bad address", func() app.Submission {
			return app.Submission{Name: "A", Email: "not-an-address", Accepted: true, Answers: good, Files: []app.Upload{h.upload("a.stl", "x")}}
		}, "e-mail"},
		{"other domain", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.com", Accepted: true, Answers: good, Files: []app.Upload{h.upload("a.stl", "x")}}
		}, "example.edu"},
		{"no name", func() app.Submission {
			return app.Submission{Name: "   ", Email: "a@example.edu", Accepted: true, Answers: good, Files: []app.Upload{h.upload("a.stl", "x")}}
		}, "name"},
		{"terms", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.edu", Answers: good, Files: []app.Upload{h.upload("a.stl", "x")}}
		}, "terms"},
		{"no files", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Answers: good}
		}, "at least one"},
		{"too many files", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Answers: good,
				Files: []app.Upload{h.upload("a.stl", "x"), h.upload("b.stl", "x"), h.upload("c.stl", "x")}}
		}, "at most 2 files"},
		{"too large", func() app.Submission {
			big := h.upload("big.stl", "x")
			big.Size = 2 << 20

			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Answers: good, Files: []app.Upload{big}}
		}, "larger than 1 MiB"},
		{"required question", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Files: []app.Upload{h.upload("a.stl", "x")}}
		}, "Department"},
		{"choice not offered", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Answers: map[string]any{"department": "law"},
				Files: []app.Upload{h.upload("a.stl", "x")}}
		}, "Department"},
		{"part question", func() app.Submission {
			upload := h.upload("a.stl", "x")
			upload.Own = map[string]any{"finish": "sparkly"}

			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Answers: good, Files: []app.Upload{upload}}
		}, "a.stl: "},
		{"copies out of range", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Answers: good,
				All: map[string]any{"copies": 51.0}, Files: []app.Upload{h.upload("a.stl", "x")}}
		}, "at most 50"},
		{"not a model", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Answers: good, Files: []app.Upload{h.upload("notes.txt", "x")}}
		}, "not a model file"},
		{"expired draft", func() app.Submission {
			return app.Submission{Name: "A", Email: "a@example.edu", Accepted: true, Answers: good, Parts: []app.DraftPart{{Draft: "gone"}}}
		}, "expired"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := h.svc.Submit(c.sub())
			if !errors.Is(err, app.ErrInvalid) || !strings.Contains(app.Message(err), c.want) {
				t.Fatalf("got %v, want an invalid answer saying %q", err, c.want)
			}
		})
	}

	if rows := h.svc.Summaries(); len(rows) != 0 {
		t.Fatalf("a refused submission was kept: %+v", rows)
	}
}

func TestADraftIsKeptChecked(t *testing.T) {
	h := newHarness(t, nil)

	body := "solid draft"
	kept := must(h.svc.KeepDraft(`C:\Users\alice\lid.STL`, strings.NewReader(body), 1<<20))

	sum := sha256.Sum256([]byte(body))
	if kept.Name != "lid.STL" || kept.Size != int64(len(body)) || kept.SHA256 != hex.EncodeToString(sum[:]) || kept.ID == "" {
		t.Fatalf("kept %+v", kept)
	}

	cases := []struct {
		name, file, body string
		limit            int64
		want             string
	}{
		{"too large", "a.stl", strings.Repeat("x", 11), 10, "larger than"},
		{"empty", "a.stl", "", 10, "empty"},
		{"not a model", "a.exe", "MZ", 10, "not a model file"},
		{"no name", "", "x", 10, "no name"},
		{"a folder", "dir/", "x", 10, "not a model file"},
	}

	for _, c := range cases {
		if _, err := h.svc.KeepDraft(c.file, strings.NewReader(c.body), c.limit); !errors.Is(err, app.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}

	// Only the good draft is on disk; the refused ones were removed.
	files, _ := filepath.Glob(filepath.Join(h.dir, "tmp", "drafts", "*"))
	if len(files) != 1 {
		t.Fatalf("drafts on disk: %v", files)
	}
}

func TestADraftIsUsedOnceDroppedOrExpires(t *testing.T) {
	h := newHarness(t, nil)

	sub := func(id string) error {
		_, err := h.svc.Submit(app.Submission{Name: "Alice Example", Email: "alice@example.edu", Accepted: true,
			Parts: []app.DraftPart{{Draft: id, Own: map[string]any{"copies": 2.0}}}})

		return err
	}

	used := must(h.svc.KeepDraft("a.stl", strings.NewReader("solid a"), 1<<20))
	if err := sub(used.ID); err != nil {
		t.Fatal(err)
	}

	request := h.svc.Mine("alice@example.edu")[0]
	if len(request.Parts) != 2 || request.Files[0].SHA256 != used.SHA256 {
		t.Fatalf("the draft came in as %+v", request.Files)
	}

	if err := sub(used.ID); !errors.Is(err, app.ErrInvalid) {
		t.Fatalf("a used draft answered %v", err)
	}

	dropped := must(h.svc.KeepDraft("b.stl", strings.NewReader("solid b"), 1<<20))
	h.svc.DropDraft(dropped.ID)
	h.svc.DropDraft("never-kept")

	if err := sub(dropped.ID); !errors.Is(err, app.ErrInvalid) {
		t.Fatalf("a dropped draft answered %v", err)
	}

	old := must(h.svc.KeepDraft("c.stl", strings.NewReader("solid c"), 1<<20))
	h.clock = h.clock.Add(3*time.Hour + time.Minute)

	if err := sub(old.ID); !errors.Is(err, app.ErrInvalid) {
		t.Fatalf("an expired draft answered %v", err)
	}

	// The next upload sweeps the expired one off the disk.
	must(h.svc.KeepDraft("d.stl", strings.NewReader("solid d"), 1<<20))

	files, _ := filepath.Glob(filepath.Join(h.dir, "tmp", "drafts", "*"))
	if len(files) != 1 {
		t.Fatalf("drafts left on disk: %v", files)
	}
}

func TestPreviewsOfDraftsAndFiles(t *testing.T) {
	h := newHarness(t, nil)

	cube := must(h.svc.KeepDraft("cube.stl", strings.NewReader(cubeSTL), 1<<20))
	raw := must(h.svc.DraftPreview(cube.ID))

	if !bytes.Contains(raw, []byte("triangles")) {
		t.Fatalf("the preview is %s", raw)
	}

	if _, err := os.Stat(h.svc.Store.Abs(filepath.Join("previews", cube.SHA256+".json"))); err != nil {
		t.Fatalf("the preview is not kept: %v", err)
	}

	if again := must(h.svc.DraftPreview(cube.ID)); !bytes.Equal(again, raw) {
		t.Fatal("the kept preview differs")
	}

	if _, err := h.svc.DraftPreview("unknown"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown draft answered %v", err)
	}

	step := must(h.svc.KeepDraft("box.step", strings.NewReader("ISO-10303-21;"), 1<<20))
	if _, err := h.svc.DraftPreview(step.ID); !errors.Is(err, app.ErrNotFound) || !strings.Contains(err.Error(), "STEP") {
		t.Errorf("a STEP draft answered %v", err)
	}

	broken := must(h.svc.KeepDraft("broken.stl", strings.NewReader("solid nothing\nendsolid nothing\n"), 1<<20))
	if _, err := h.svc.DraftPreview(broken.ID); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("a model with no triangles answered %v", err)
	}

	done := must(h.submit("alice@example.edu", h.upload("cube.stl", cubeSTL)))
	if raw := must(h.svc.FilePreview(done.Request.ID, done.Request.Files[0].ID)); !bytes.Contains(raw, []byte("triangles")) {
		t.Fatalf("the file preview is %s", raw)
	}

	if _, err := h.svc.FilePreview(done.Request.ID, "nope"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown file answered %v", err)
	}

	if _, err := h.svc.FilePreview("nope", "nope"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown request answered %v", err)
	}
}
