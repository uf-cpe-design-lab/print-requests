package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func TestPrinterFit(t *testing.T) {
	for _, c := range []struct{ sliced, printer, want string }{
		{"XLIS", "XL", app.FitMatch},
		{"XL5IS", "XL", app.FitMatch},
		{"MK4S", "MK4S", app.FitMatch},
		{"MK4SIS", "MK4S", app.FitMatch},
		{"COREONE", "CORE One", app.FitMatch},
		{"MINIIS", "MINI", app.FitMatch},
		{"MK4", "MK4S", app.FitOther},
		{"MK4S", "MK4", app.FitOther},
		{"XLIS", "MK4S", app.FitOther},
		{"", "XL", app.FitUnknown},
		{"XLIS", "", app.FitUnknown},
	} {
		if got := app.PrinterFit(c.sliced, c.printer); got != c.want {
			t.Errorf("PrinterFit(%q, %q) = %s, want %s", c.sliced, c.printer, got, c.want)
		}
	}
}

// G-code for another machine can drive its head into the frame, so the
// server refuses it however the bed was sent, until staff say they mean it.
func TestABedSlicedForAnotherPrinterIsRefusedUnlessMeant(t *testing.T) {
	h := newHarness(t, nil)
	request := approved(t, h, h.upload("a.stl", "x"))
	bed := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff")), "G28\n; printer_model = XLIS\n")
	ctx := context.Background()

	h.fleet.model = "MK4S"

	_, err := h.svc.StartBed(ctx, bed.ID, "mk4-1", "user:staff")
	if !errors.Is(err, app.ErrOtherModel) || !errors.Is(err, app.ErrConflict) {
		t.Fatalf("XL G-code on an MK4S started: %v", err)
	}

	if got := must(h.svc.FindBed(bed.ID)); got.Status != store.BedPrepared || len(h.fleet.printed) != 0 {
		t.Fatalf("the refused bed is %s and %d prints were sent", got.Status, len(h.fleet.printed))
	}

	if got := must(h.svc.StartBedOn(ctx, bed.ID, "mk4-1", "user:staff", true)); got.Status != store.BedSending {
		t.Fatalf("sent anyway, the bed is %s", got.Status)
	}
}

func TestABedForTheSamePrinterOrAnUnknownOneStarts(t *testing.T) {
	for _, model := range []string{"XL", ""} {
		h := newHarness(t, nil)
		request := approved(t, h, h.upload("a.stl", "x"))
		bed := attach(t, h, must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff")), "G28\n; printer_model = XLIS\n")
		h.fleet.model = model

		if _, err := h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"); err != nil {
			t.Errorf("a printer reading %q refused XLIS G-code: %v", model, err)
		}
	}
}
