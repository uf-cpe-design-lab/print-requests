package app_test

import (
	"testing"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func TestABedSaysWhatToSlice(t *testing.T) {
	h := newHarness(t, nil)

	spec := h.svc.Form()
	spec.Fields = append(spec.Fields, form.Field{ID: "colour_note", Type: form.TypeText, Scope: form.ScopePart, Label: "Colour note"})
	must(h.svc.SetForm(spec))

	upload := h.upload("lid.stl", "solid lid")
	upload.Own = map[string]any{"description": "Flat side down", "colour_note": "match the box", "material": []any{"Prusament PLA Galaxy Black", "*"}}

	done := must(h.svc.Submit(app.Submission{
		Name: "A", Email: "a@example.edu", Accepted: true, Base: "http://portal.test", Files: []app.Upload{upload},
	}))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	var refs []app.PartRef
	for _, c := range h.svc.Candidates("") {
		refs = append(refs, app.PartRef{RequestID: c.RequestID, PartID: c.Part.ID})
	}

	bed := must(h.svc.SaveBed("", app.BedInput{Name: "Plate", Parts: refs}, "user:staff"))
	view := must(h.svc.BedViewOf(bed.ID))

	part := view.Parts[0]
	if part.Description != "Flat side down" || len(part.Choices) != 2 || part.Choices[0] != "Prusament PLA Galaxy Black" {
		t.Fatalf("the part reads %+v", part)
	}

	if len(part.Answers) != 1 || part.Answers[0].ID != "colour_note" || part.Answers[0].Text != "match the box" {
		t.Fatalf("answers: %+v", part.Answers)
	}

	if part.Settings == nil || part.Settings.LayerHeight == "" {
		t.Fatalf("settings: %+v", part.Settings)
	}
}
