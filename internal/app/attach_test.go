package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func TestStaffAttachAFileToARequest(t *testing.T) {
	h := newHarness(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("bracket.stl", "solid bracket")))

	staged := filepath.Join(h.dir, "tmp", "staged-lid")
	if err := os.WriteFile(staged, []byte("solid lid"), 0o600); err != nil {
		t.Fatal(err)
	}

	request, err := h.svc.AttachRequestFile(done.Request.ID, staged, "lid.stl", 2, "user:staff")
	if err != nil {
		t.Fatal(err)
	}

	if len(request.Files) != 2 || len(request.Parts) != 3 {
		t.Fatalf("got %d files and %d parts", len(request.Files), len(request.Parts))
	}

	file := request.Files[1]
	if file.AddedBy != "user:staff" || file.Settings == nil || file.Settings.Copies != 2 || file.Settings.LayerHeight != request.Files[0].Settings.LayerHeight {
		t.Fatalf("the file came in as %+v", file)
	}

	if _, err := os.Stat(h.svc.Store.Abs(file.Path)); err != nil {
		t.Fatalf("the file is not kept: %v", err)
	}

	if last := request.Parts[2]; last.Name != "lid" || last.Copy != 2 || last.Status != store.PartWaiting {
		t.Fatalf("the parts are %+v", request.Parts)
	}

	if _, err := h.svc.AttachRequestFile(done.Request.ID, staged, "virus.exe", 1, "user:staff"); !errors.Is(err, app.ErrInvalid) {
		t.Fatalf("an .exe answered %v", err)
	}

	must(h.svc.Decide(done.Request.ID, store.StatusCanceled, "no longer needed", "user:staff"))

	if err := os.WriteFile(staged, []byte("solid lid"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := h.svc.AttachRequestFile(done.Request.ID, staged, "lid.stl", 1, "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("a canceled request answered %v", err)
	}
}
