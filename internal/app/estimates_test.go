package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func estimating(t *testing.T, mutate func(*settings.Sent)) (*harness, *fakeEstimator) {
	t.Helper()

	h := newHarness(t, mutate)
	estimator := &fakeEstimator{ready: true}
	h.svc.Estimator = estimator

	return h, estimator
}

func draftOf(t *testing.T, h *harness, name, body string) string {
	t.Helper()

	return must(h.svc.KeepDraft(name, strings.NewReader(body), 1<<20)).ID
}

func TestTheFormEstimatesItsDrafts(t *testing.T) {
	h, estimator := estimating(t, nil)

	ask := app.EstimateAsk{
		All: map[string]any{"layer_height": "0.20", "infill": "40", "supports": "buildplate"},
		Parts: []app.DraftPart{
			{Draft: draftOf(t, h, "bracket.stl", "solid bracket"), Own: map[string]any{"copies": 2.0}},
			{Draft: draftOf(t, h, "fail.stl", "solid fail")},
			{Draft: draftOf(t, h, "box.step", "ISO-10303-21;")},
		},
	}

	id := must(h.svc.StartFormEstimate(ask))

	var got app.FormEstimate
	waitFor(t, "the form estimate", func() bool {
		got = must(h.svc.FormEstimateOf(id))

		return got.Done
	})

	if got.Seconds != 1200 || got.Grams != 20 || !got.Partial || len(got.Parts) != 3 {
		t.Fatalf("the estimate reads %+v", got)
	}

	if p := got.Parts[0]; p.State != store.EstimateDone || p.Name != "bracket.stl" || p.Detail != "sliced" {
		t.Errorf("the bracket reads %+v", p)
	}

	if p := got.Parts[1]; p.State != store.EstimateFailed || p.Detail != "No automatic estimate: the slicer could not read the model" {
		t.Errorf("the failed part reads %+v", p)
	}

	if p := got.Parts[2]; p.State != store.EstimateUnsupported || !strings.Contains(p.Detail, "Staff will estimate it") {
		t.Errorf("the STEP part reads %+v", p)
	}

	jobs := estimator.seen()
	if len(jobs) != 2 || jobs[0].LayerMM != 0.2 || jobs[0].InfillPercent != 40 || jobs[0].Supports != "buildplate" || jobs[0].Copies != 2 {
		t.Errorf("the slicer was asked %+v", jobs)
	}

	if _, err := h.svc.FormEstimateOf("unknown"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown estimate answered %v", err)
	}
}

func TestAFormEstimateIsRefused(t *testing.T) {
	h, estimator := estimating(t, func(s *settings.Sent) { s.MaxFiles = 2 })
	a := draftOf(t, h, "a.stl", "x")

	cases := []struct {
		name string
		ask  app.EstimateAsk
		want error
	}{
		{"no parts", app.EstimateAsk{}, app.ErrInvalid},
		{"too many", app.EstimateAsk{Parts: []app.DraftPart{{Draft: a}, {Draft: a}, {Draft: a}}}, app.ErrInvalid},
		{"expired", app.EstimateAsk{Parts: []app.DraftPart{{Draft: "gone"}}}, app.ErrInvalid},
		{"a bad answer", app.EstimateAsk{All: map[string]any{"layer_height": "0.99"}, Parts: []app.DraftPart{{Draft: a}}}, app.ErrInvalid},
	}

	for _, c := range cases {
		if _, err := h.svc.StartFormEstimate(c.ask); !errors.Is(err, c.want) {
			t.Errorf("%s answered %v", c.name, err)
		}
	}

	estimator.mu.Lock()
	estimator.ready, estimator.why = false, "The slicer is not installed."
	estimator.mu.Unlock()

	_, err := h.svc.StartFormEstimate(app.EstimateAsk{Parts: []app.DraftPart{{Draft: a}}})
	if !errors.Is(err, app.ErrConflict) || app.Message(err) != "The slicer is not installed." {
		t.Errorf("a slicer that is not ready answered %v", err)
	}

	off := newHarness(t, nil)
	if ready, why := off.svc.EstimatesReady(context.Background()); ready || why != "Automatic estimates are off." {
		t.Errorf("without an estimator: %v %q", ready, why)
	}

	if _, err := off.svc.StartFormEstimate(app.EstimateAsk{}); !errors.Is(err, app.ErrConflict) {
		t.Errorf("without an estimator the form estimate answered %v", err)
	}

	if err := off.svc.AutoEstimate("any"); !errors.Is(err, app.ErrConflict) {
		t.Errorf("without an estimator the request estimate answered %v", err)
	}
}

// settled waits until no estimate of the request is pending and answers it.
func settled(t *testing.T, h *harness, id string) *store.Request {
	t.Helper()

	var request *store.Request

	waitFor(t, "the estimates", func() bool {
		request = must(h.svc.Find(id))
		if request.Estimate == nil || request.Estimate.State == store.EstimatePending {
			return false
		}

		for _, file := range request.Files {
			if file.Estimate != nil && file.Estimate.State == store.EstimatePending {
				return false
			}
		}

		return true
	})

	return request
}

func TestASubmittedRequestIsEstimated(t *testing.T) {
	h, _ := estimating(t, nil)

	done := must(h.svc.Submit(app.Submission{Name: "Alice Example", Email: "alice@example.edu", Accepted: true,
		All:   map[string]any{"copies": "3"},
		Files: []app.Upload{h.upload("bracket.stl", "x"), h.upload("box.step", "y"), h.upload("fail.stl", "z")}}))

	request := settled(t, h, done.Request.ID)

	total := request.Estimate
	if total.State != store.EstimateDone || total.Seconds != 1800 || total.Grams != 30 || total.By != "slicer" ||
		total.Detail != "Without box.step, fail.stl." {
		t.Fatalf("the total reads %+v", total)
	}

	states := []string{}
	for _, file := range request.Files {
		states = append(states, file.Estimate.State)
	}

	if strings.Join(states, ",") != "done,unsupported,failed" || !strings.Contains(request.Files[2].Estimate.Detail, "could not read") {
		t.Fatalf("the files read %v / %q", states, request.Files[2].Estimate.Detail)
	}

	// A total staff typed stays when the slicer runs again.
	must(h.svc.SetEstimate(done.Request.ID, 7200, 50, "by hand", "user:staff"))

	if err := h.svc.AutoEstimate(done.Request.ID); err != nil {
		t.Fatal(err)
	}

	request = settled(t, h, done.Request.ID)
	if request.Estimate.State != store.EstimateManual || request.Estimate.Seconds != 7200 {
		t.Fatalf("the typed estimate became %+v", request.Estimate)
	}

	if err := h.svc.AutoEstimate("nope"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("an unknown request answered %v", err)
	}
}

func TestARequestTheSlicerCannotReadHasAFailedEstimate(t *testing.T) {
	for _, name := range []string{"fail.stl", "box.step"} {
		t.Run(name, func(t *testing.T) {
			h, _ := estimating(t, nil)
			done := must(h.submit("alice@example.edu", h.upload(name, "x")))

			request := settled(t, h, done.Request.ID)
			if request.Estimate.State != store.EstimateFailed || request.Estimate.Detail != "Without "+name+"." {
				t.Fatalf("the total reads %+v", request.Estimate)
			}

			// Its requester reads that staff will estimate it.
			if view := app.RequesterView(request, false, ""); view.Estimate.Detail != "Staff will estimate it." {
				t.Fatalf("the requester reads %q", view.Estimate.Detail)
			}
		})
	}
}

func TestAFileStaffAttachIsEstimatedToo(t *testing.T) {
	h, estimator := estimating(t, nil)
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))
	settled(t, h, done.Request.ID)

	must(h.svc.AttachRequestFile(done.Request.ID, h.stage("lid", "solid lid"), "lid.stl", 2, "user:staff"))

	request := settled(t, h, done.Request.ID)
	if request.Estimate.Seconds != 600+1200 || len(estimator.seen()) != 3 {
		t.Fatalf("the total reads %+v after %d slices", request.Estimate, len(estimator.seen()))
	}
}
