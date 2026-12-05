package form

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDefaultIsClean(t *testing.T) {
	spec, err := Clean(Default("Print service"))
	if err != nil {
		t.Fatal(err)
	}

	if len(spec.On(ScopePart)) != 6 || len(spec.On(ScopeRequest)) != 4 {
		t.Fatalf("scopes: %d part, %d request", len(spec.On(ScopePart)), len(spec.On(ScopeRequest)))
	}
}

func TestCleanRefuses(t *testing.T) {
	cases := map[string]func(*Spec){
		"no title":      func(s *Spec) { s.Title = "" },
		"bad key":       func(s *Spec) { s.Fields[1].ID = "Group!" },
		"twice":         func(s *Spec) { s.Fields[1].ID = FieldTitle },
		"reserved":      func(s *Spec) { s.Fields[1].ID = "email" },
		"layer value":   func(s *Spec) { s.Fields[5].Options[0].Value = "fine" },
		"support value": func(s *Spec) { s.Fields[7].Options[0].Value = "lots" },
		"empty select": func(s *Spec) {
			s.Fields = append(s.Fields, Field{ID: "course", Type: TypeSelect, Label: "Course"})
		},
		"min above max": func(s *Spec) {
			s.Fields = append(s.Fields, Field{ID: "n", Type: TypeNumber, Label: "N", Min: ptr(5), Max: ptr(1)})
		},
		"bad pattern": func(s *Spec) {
			s.Fields = append(s.Fields, Field{ID: "c", Type: TypeText, Label: "C", Pattern: "("})
		},
	}

	for name, change := range cases {
		spec := Default("Print service")
		change(&spec)

		if _, err := Clean(spec); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestCleanKeepsBuiltinsFixed(t *testing.T) {
	spec := Default("Print service")
	spec.Fields = spec.Fields[1:]  // drop the title question
	spec.Fields[4].Type = TypeText // try to retype layer height
	spec.Fields[4].Scope = ScopeRequest

	clean, err := Clean(spec)
	if err != nil {
		t.Fatal(err)
	}

	title, _ := clean.Field(FieldTitle)
	if !title.Off || !title.Builtin {
		t.Errorf("title came back as %+v", title)
	}

	layer, _ := clean.Field(FieldLayer)
	if layer.Type != TypeSelect || layer.Scope != ScopePart {
		t.Errorf("layer became %s/%s", layer.Type, layer.Scope)
	}
}

func TestCheckAnswers(t *testing.T) {
	spec := Default("Print service")
	spec.Fields = append(spec.Fields,
		Field{ID: "course", Type: TypeSelect, Scope: ScopeRequest, Label: "Course", Required: true,
			Options: []Option{{"eel4924", "EEL4924C"}, {"eel4914", "EEL4914C"}}},
		Field{ID: "team", Type: TypeNumber, Scope: ScopeRequest, Label: "Team", Min: ptr(1), Max: ptr(30), Step: ptr(1)},
		Field{ID: "code", Type: TypeText, Scope: ScopeRequest, Label: "Code", Pattern: `[A-Z]{3}\d{4}`, PatternHint: "Like EEL4924"},
	)

	spec, err := Clean(spec)
	if err != nil {
		t.Fatal(err)
	}

	ctx := Context{Today: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), AnyKey: "*",
		Material: func(name string) bool { return name == "PLA Black" }}

	answers, typed, err := spec.Check(ScopeRequest, map[string]any{"course": "eel4924", "team": 7.0, "code": "EEL4924"}, ctx)
	if err != nil {
		t.Fatal(err)
	}

	if typed["course"] != "eel4924" || typed["team"] != 7.0 {
		t.Errorf("typed: %v", typed)
	}

	for _, answer := range answers {
		if answer.ID == "course" && answer.Text != "EEL4924C" {
			t.Errorf("course reads %q", answer.Text)
		}
	}

	refused := []map[string]any{
		{},
		{"course": "nope"},
		{"course": "eel4924", "team": 7.5},
		{"course": "eel4924", "team": "40"},
		{"course": "eel4924", "code": "eel4924"},
		{"course": "eel4924", "needed_by": "2026-11-01"},
	}

	for _, values := range refused {
		if _, _, err := spec.Check(ScopeRequest, values, ctx); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: got %v", values, err)
		}
	}

	_, part, err := spec.Check(ScopePart, Merge(map[string]any{"material": []any{"PLA Black", "*"}}, map[string]any{"copies": "3"}), ctx)
	if err != nil {
		t.Fatal(err)
	}

	if part[FieldLayer] != "0.15" || part[FieldCopies] != 3.0 || len(part[FieldMaterial].([]string)) != 2 {
		t.Errorf("part: %v", part)
	}

	if _, _, err := spec.Check(ScopePart, map[string]any{"material": []any{"Unobtainium"}}, ctx); err == nil ||
		!strings.Contains(err.Error(), "Unobtainium") {
		t.Errorf("unknown material: %v", err)
	}
}
