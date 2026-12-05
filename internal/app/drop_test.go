package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// printingBed answers a bed of three parts, sent to the fake printer.
func printingBed(t *testing.T, h *harness) (*store.Bed, string) {
	t.Helper()

	done := must(h.submit("alice@example.edu", h.upload("a.stl", "solid a"), h.upload("b.stl", "solid b"), h.upload("c.stl", "solid c")))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	var refs []app.PartRef
	for _, c := range h.svc.Candidates("") {
		refs = append(refs, app.PartRef{RequestID: c.RequestID, PartID: c.Part.ID})
	}

	bed := must(h.svc.SaveBed("", app.BedInput{Name: "Plate", Parts: refs}, "user:staff"))

	staged := filepath.Join(h.dir, "tmp", "plate.gcode")
	gcode := "M486 S0 A\"a.stl id:0 copy 0\"\nM486 S1 A\"b.stl id:1 copy 0\"\nM486 S2 A\"c.stl id:2 copy 0\"\n; printer_model = MK4S\n"
	if err := os.WriteFile(staged, []byte(gcode), 0o600); err != nil {
		t.Fatal(err)
	}

	must(h.svc.AttachGcode(bed.ID, staged, "plate.gcode", "user:staff"))
	bed = must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))

	return bed, done.Request.ID
}

func partOf(t *testing.T, h *harness, requestID, partID string) *store.Part {
	t.Helper()

	request := must(h.svc.Find(requestID))
	part, err := request.Part(partID)
	if err != nil {
		t.Fatal(err)
	}

	return part
}

func TestTakeAPartOffAPrint(t *testing.T) {
	h := newHarness(t, nil)
	bed, requestID := printingBed(t, h)
	ctx := context.Background()

	first, second, third := bed.Parts[0], bed.Parts[1], bed.Parts[2]

	// Not printed at all, and skipped on the printer.
	bed = must(h.svc.DropPrintingPart(ctx, bed.ID, requestID, first.PartID, app.TakenDropped, true, "user:staff"))
	if len(h.fleet.commands) != 1 || h.fleet.commands[0].Verb != app.CancelObjectVerb || h.fleet.commands[0].ID != "mk4-1" ||
		h.fleet.commands[0].Principal != "user:staff" {
		t.Fatalf("commands %+v", h.fleet.commands)
	}

	if bed.Parts[0].Result != app.TakenDropped || !bed.Parts[0].Cancelled || partOf(t, h, requestID, first.PartID).Status != store.PartDropped {
		t.Fatalf("the first part reads %+v", bed.Parts[0])
	}

	// The printer refuses: nothing changes.
	h.fleet.refuse = "printer busy"
	if _, err := h.svc.DropPrintingPart(ctx, bed.ID, requestID, second.PartID, app.TakenAgain, true, "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("a refusal answered %v", err)
	}

	if part := partOf(t, h, requestID, second.PartID); part.Status == store.PartWaiting || part.BedID != bed.ID {
		t.Fatalf("a refused cancel changed the part: %+v", part)
	}

	// Printed again later, the printer left alone.
	h.fleet.refuse = ""
	must(h.svc.DropPrintingPart(ctx, bed.ID, requestID, second.PartID, app.TakenAgain, false, "user:staff"))

	if part := partOf(t, h, requestID, second.PartID); part.Status != store.PartWaiting || part.BedID != "" {
		t.Fatalf("the second part reads %+v", part)
	}

	if _, err := h.svc.DropPrintingPart(ctx, bed.ID, requestID, second.PartID, app.TakenDropped, false, "user:staff"); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("taking a part off twice answered %v", err)
	}

	// Back to prepared: the parts taken off keep their state.
	must(h.svc.ResetBed(bed.ID, "user:staff"))

	if partOf(t, h, requestID, first.PartID).Status != store.PartDropped || partOf(t, h, requestID, second.PartID).Status != store.PartWaiting ||
		partOf(t, h, requestID, third.PartID).BedID != bed.ID {
		t.Fatal("resetting the bed undid what staff took off")
	}
}
