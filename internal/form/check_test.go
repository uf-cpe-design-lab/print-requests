package form

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// custom answers the default form with one more question.
func custom(field Field) Spec {
	spec := Default("")
	spec.Fields = append(spec.Fields, field)

	return spec
}

func TestCleanRefusesMore(t *testing.T) {
	many := Default("")
	for i := len(many.Fields); i <= 60; i++ {
		many.Fields = append(many.Fields, Field{ID: fmt.Sprintf("q%d", i), Type: TypeText, Label: "Q"})
	}

	cases := map[string]Spec{
		"more than 60 questions":     many,
		"no label":                   custom(Field{ID: "course", Type: TypeText}),
		"an unknown type":            custom(Field{ID: "course", Type: "colour", Label: "Course"}),
		"a material question":        custom(Field{ID: "second", Type: TypeMaterial, Label: "Second material"}),
		"made up built-in":           custom(Field{ID: "course", Type: TypeText, Label: "Course", Builtin: true}),
		"the files key":              custom(Field{ID: "files", Type: TypeText, Label: "Files"}),
		"the name key":               custom(Field{ID: "name", Type: TypeText, Label: "Name"}),
		"a key with a capital":       custom(Field{ID: "Course", Type: TypeText, Label: "Course"}),
		"a key too long":             custom(Field{ID: "a" + strings.Repeat("b", 40), Type: TypeText, Label: "Long"}),
		"a negative longest answer":  custom(Field{ID: "c", Type: TypeText, Label: "C", MaxLength: -1}),
		"a too long longest answer":  custom(Field{ID: "c", Type: TypeText, Label: "C", MaxLength: 10001}),
		"an empty choice":            custom(Field{ID: "c", Type: TypeSelect, Label: "C", Options: []Option{{"", ""}}}),
		"a choice twice":             custom(Field{ID: "c", Type: TypeSelect, Label: "C", Options: []Option{{"a", "A"}, {"a", "Again"}}}),
		"more than 100 choices":      custom(Field{ID: "c", Type: TypeMulti, Label: "C", Options: hundredAndOne()}),
		"a default not offered":      custom(Field{ID: "c", Type: TypeSelect, Label: "C", Options: []Option{{"a", "A"}}, Default: "b"}),
		"a multi default not offer":  custom(Field{ID: "c", Type: TypeMulti, Label: "C", Options: []Option{{"a", "A"}}, Default: "a\nb"}),
		"a number default not a num": custom(Field{ID: "n", Type: TypeNumber, Label: "N", Default: "many"}),
		"a number default too small": custom(Field{ID: "n", Type: TypeNumber, Label: "N", Min: ptr(2), Default: "1"}),
		"a step of 0":                custom(Field{ID: "n", Type: TypeNumber, Label: "N", Step: ptr(0)}),
		"a date default not a date":  custom(Field{ID: "d", Type: TypeDate, Label: "D", Default: "next week"}),
		"an infill above 100":        withOption(FieldInfill, "150"),
	}

	for name, spec := range cases {
		if _, err := Clean(spec); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func hundredAndOne() []Option {
	out := make([]Option, 101)
	for i := range out {
		out[i] = Option{Value: fmt.Sprint(i)}
	}

	return out
}

func withOption(id, value string) Spec {
	spec := Default("")

	for i := range spec.Fields {
		if spec.Fields[i].ID == id {
			spec.Fields[i].Options = append(spec.Fields[i].Options, Option{Value: value, Label: value})
		}
	}

	return spec
}

func TestCleanTidies(t *testing.T) {
	spec := Default("")
	spec.Title = "  Request a print  "
	spec.Fields = append(spec.Fields,
		Field{ID: "size", Type: TypeSelect, Label: "Size", Options: []Option{{Value: "s"}, {Label: "Large"}}, Scope: "everywhere"},
		Field{ID: "parts_note", Type: TypeText, Scope: ScopePart, Label: "Note", Off: true, Min: ptr(1), Options: []Option{{"x", "X"}}},
		Field{ID: "agree", Type: TypeCheckbox, Label: "Agree", Default: "yes", Pattern: "x+", Backups: 2, Any: "Any"},
		Field{ID: "tags", Type: TypeMulti, Label: "Tags", Options: []Option{{"a", "A"}, {"b", "B"}}, Default: "a\nb"},
		Field{ID: "start", Type: TypeDate, Label: "Start", Default: "2026-12-24"},
	)

	for i := range spec.Fields {
		switch spec.Fields[i].ID {
		case FieldCopies:
			spec.Fields[i].Min, spec.Fields[i].Max, spec.Fields[i].Step, spec.Fields[i].Required = ptr(0), ptr(500), ptr(0.5), false
		case FieldMaterial:
			spec.Fields[i].Backups, spec.Fields[i].Any = 9, "  Anything  "
		}
	}

	clean, err := Clean(spec)
	if err != nil {
		t.Fatal(err)
	}

	if clean.Title != "Request a print" {
		t.Errorf("title %q", clean.Title)
	}

	size, _ := clean.Field("size")
	if size.Scope != ScopeRequest || size.Options[0] != (Option{"s", "s"}) || size.Options[1] != (Option{"Large", "Large"}) {
		t.Errorf("size %+v", size)
	}

	note, _ := clean.Field("parts_note")
	if note.Off || note.Scope != ScopePart || note.Min != nil || note.Options != nil {
		t.Errorf("a staff question cannot be off, keeps its scope and drops what it cannot use: %+v", note)
	}

	agree, _ := clean.Field("agree")
	if agree.Default != "" || agree.Pattern != "" || agree.Backups != 0 || agree.Any != "" {
		t.Errorf("agree %+v", agree)
	}

	copies, _ := clean.Field(FieldCopies)
	if *copies.Min != 1 || *copies.Max != 50 || *copies.Step != 1 || !copies.Required {
		t.Errorf("copies %v %v %v %v", *copies.Min, *copies.Max, *copies.Step, copies.Required)
	}

	material, _ := clean.Field(FieldMaterial)
	if material.Backups != 3 || material.Any != "Anything" {
		t.Errorf("material %+v", material)
	}
}

func TestLabelOnAndMerge(t *testing.T) {
	spec, _ := Clean(Default(""))

	if spec.Label(FieldLayer, "0.20") != "0.20 mm (draft)" || spec.Label(FieldLayer, "0.33") != "0.33" || spec.Label("nope", "x") != "x" {
		t.Error("labels")
	}

	if _, ok := spec.Field("nope"); ok {
		t.Error("an unknown field was found")
	}

	for _, field := range spec.On(ScopeRequest) {
		if field.Scope != ScopeRequest || field.Off {
			t.Errorf("On answered %+v", field)
		}
	}

	all := map[string]any{"a": 1, "b": 2}
	merged := Merge(all, map[string]any{"b": 3, "c": 4})

	if len(merged) != 3 || merged["a"] != 1 || merged["b"] != 3 || merged["c"] != 4 || all["b"] != 2 {
		t.Errorf("merged %v, all %v", merged, all)
	}

	if len(Merge(nil, nil)) != 0 {
		t.Error("merging nothing")
	}
}

func TestCheckEachType(t *testing.T) {
	ctx := Context{Today: time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC), AnyKey: "*",
		Material: func(name string) bool { return name == "PLA Black" || name == "PETG Clear" }}

	cases := []struct {
		name  string
		field Field
		raw   any
		value any
		text  string
		ok    bool
	}{
		{"text", Field{Type: TypeText, Label: "T"}, "  hello  ", "hello", "hello", true},
		{"empty text", Field{Type: TypeText, Label: "T"}, "", nil, "", true},
		{"a required text left empty", Field{Type: TypeText, Label: "T", Required: true}, " ", nil, "", false},
		{"text not a string", Field{Type: TypeText, Label: "T"}, 12.0, nil, "", true},
		{"text too long by default", Field{Type: TypeText, Label: "T"}, strings.Repeat("x", 301), nil, "", false},
		{"a textarea takes more", Field{Type: TypeTextarea, Label: "T"}, strings.Repeat("x", 301), strings.Repeat("x", 301), strings.Repeat("x", 301), true},
		{"its own longest", Field{Type: TypeText, Label: "T", MaxLength: 3}, "abcd", nil, "", false},
		{"a pattern", Field{Type: TypeText, Label: "Code", Pattern: `[A-Z]{3}\d{4}`}, "ABC1234", "ABC1234", "ABC1234", true},
		{"a pattern without a hint", Field{Type: TypeText, Label: "Code", Pattern: `\d+`}, "12a", nil, "", false},
		{"email", Field{Type: TypeEmail, Label: "E"}, "alice@example.edu", "alice@example.edu", "alice@example.edu", true},
		{"email without a host", Field{Type: TypeEmail, Label: "E"}, "alice@", nil, "", false},
		{"email without a name", Field{Type: TypeEmail, Label: "E"}, "@example.edu", nil, "", false},
		{"email with a space", Field{Type: TypeEmail, Label: "E"}, "alice example@example.edu", nil, "", false},
		{"url", Field{Type: TypeURL, Label: "U"}, "https://example.com/model", "https://example.com/model", "https://example.com/model", true},
		{"url without a scheme", Field{Type: TypeURL, Label: "U"}, "example.com", nil, "", false},
		{"date", Field{Type: TypeDate, Label: "D"}, "2027-01-15", "2027-01-15", "Fri, Jan 15, 2027", true},
		{"not a date", Field{Type: TypeDate, Label: "D"}, "15/01/2027", nil, "", false},
		{"needed by yesterday", Field{ID: FieldNeededBy, Type: TypeDate, Label: "D"}, "2026-12-02", "2026-12-02", "Wed, Dec 2, 2026", true},
		{"needed by last week", Field{ID: FieldNeededBy, Type: TypeDate, Label: "D"}, "2026-11-26", nil, "", false},
		{"another date in the past", Field{ID: "started", Type: TypeDate, Label: "D"}, "2020-01-01", "2020-01-01", "Wed, Jan 1, 2020", true},
		{"select", Field{Type: TypeSelect, Label: "S", Options: []Option{{"a", "Alpha"}}}, "a", "a", "Alpha", true},
		{"select off the list", Field{Type: TypeSelect, Label: "S", Options: []Option{{"a", "Alpha"}}}, "b", nil, "", false},
		{"checkbox ticked", Field{Type: TypeCheckbox, Label: "C"}, true, true, "Yes", true},
		{"checkbox as text", Field{Type: TypeCheckbox, Label: "C"}, "true", true, "Yes", true},
		{"checkbox left", Field{Type: TypeCheckbox, Label: "C"}, false, false, "No", true},
		{"a required checkbox left", Field{Type: TypeCheckbox, Label: "C", Required: true}, false, nil, "", false},
		{"number", Field{Type: TypeNumber, Label: "N"}, 2.5, 2.5, "2.5", true},
		{"number as text", Field{Type: TypeNumber, Label: "N"}, " 7 ", 7.0, "7", true},
		{"no number", Field{Type: TypeNumber, Label: "N"}, "", nil, "", true},
		{"a required number", Field{Type: TypeNumber, Label: "N", Required: true}, "", nil, "", false},
		{"not a number", Field{Type: TypeNumber, Label: "N"}, "NaN", nil, "", false},
		{"infinity", Field{Type: TypeNumber, Label: "N"}, "Inf", nil, "", false},
		{"below the smallest", Field{Type: TypeNumber, Label: "N", Min: ptr(1)}, 0.0, nil, "", false},
		{"off the steps", Field{Type: TypeNumber, Label: "N", Min: ptr(1), Step: ptr(0.5)}, 1.75, nil, "", false},
		{"on the steps", Field{Type: TypeNumber, Label: "N", Min: ptr(1), Step: ptr(0.5)}, 2.5, 2.5, "2.5", true},
		{"multi", Field{Type: TypeMulti, Label: "M", Options: []Option{{"a", "A"}, {"b", "B"}}}, []any{"b", " a ", "b", ""}, []string{"b", "a"}, "B, A", true},
		{"multi as lines", Field{Type: TypeMulti, Label: "M", Options: []Option{{"a", "A"}, {"b", "B"}}}, "a\nb", []string{"a", "b"}, "A, B", true},
		{"multi off the list", Field{Type: TypeMulti, Label: "M", Options: []Option{{"a", "A"}}}, []string{"z"}, nil, "", false},
		{"multi of blanks", Field{Type: TypeMulti, Label: "M", Options: []Option{{"a", "A"}}}, []any{" ", ""}, nil, "", true},
		{"a required multi", Field{Type: TypeMulti, Label: "M", Required: true, Options: []Option{{"a", "A"}}}, nil, nil, "", false},
		{"multi of something else", Field{Type: TypeMulti, Label: "M", Options: []Option{{"a", "A"}}}, 3.0, nil, "", true},
		{"material with backups", Field{Type: TypeMaterial, Label: "Material", Backups: 2, Any: "No preference"}, []any{"PLA Black", "PETG Clear", "*"},
			[]string{"PLA Black", "PETG Clear", "*"}, "PLA Black, or else PETG Clear, then No preference", true},
		{"too many backups", Field{Type: TypeMaterial, Label: "Material", Backups: 1}, []any{"PLA Black", "PETG Clear", "*"}, nil, "", false},
		{"no preference not offered", Field{Type: TypeMaterial, Label: "Material", Backups: 3}, []any{"*"}, nil, "", false},
		{"a material not in stock", Field{Type: TypeMaterial, Label: "Material", Backups: 3}, []any{"Unobtainium"}, nil, "", false},
		{"no material", Field{Type: TypeMaterial, Label: "Material", Backups: 3}, []any{}, nil, "", true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			value, text, err := c.field.check(c.raw, ctx)
			if (err == nil) != c.ok {
				t.Fatalf("err %v, want ok %v", err, c.ok)
			}

			if err != nil && !errors.Is(err, ErrInvalid) {
				t.Fatalf("an error that is not ErrInvalid: %v", err)
			}

			if fmt.Sprint(value) != fmt.Sprint(c.value) || text != c.text {
				t.Fatalf("got %#v %q, want %#v %q", value, text, c.value, c.text)
			}
		})
	}
}

func TestPatternHintIsSaid(t *testing.T) {
	field := Field{Type: TypeText, Label: "Course code", Pattern: `[A-Z]{3}\d{4}`, PatternHint: "Like ABC1234"}

	_, _, err := field.check("abc", Context{})
	if err == nil || Message(err) != `"Course code": Like ABC1234` {
		t.Fatalf("got %v", err)
	}
}

// Questions left out take their defaults, and a question an off built-in
// asks is not read at all.
func TestCheckTakesDefaultsAndSkipsOffQuestions(t *testing.T) {
	spec := Default("")
	spec.Fields = append(spec.Fields,
		Field{ID: "tags", Type: TypeMulti, Label: "Tags", Options: []Option{{"a", "A"}, {"b", "B"}}, Default: "a\nb"},
		Field{ID: "agree", Type: TypeCheckbox, Label: "Agree", Default: "true", Board: true},
	)

	for i := range spec.Fields {
		if spec.Fields[i].ID == FieldNotes {
			spec.Fields[i].Off = true
		}
	}

	clean, err := Clean(spec)
	if err != nil {
		t.Fatal(err)
	}

	answers, typed, err := clean.Check(ScopeRequest, map[string]any{FieldNotes: "ignored", "tags": nil}, Context{})
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := typed[FieldNotes]; ok {
		t.Error("an off question was read")
	}

	if fmt.Sprint(typed["tags"]) != "[a b]" || typed["agree"] != true {
		t.Errorf("typed %v", typed)
	}

	for _, answer := range answers {
		if answer.ID == "agree" && (!answer.Board || answer.Text != "Yes" || answer.Label != "Agree") {
			t.Errorf("agree answered %+v", answer)
		}
	}

	_, part, err := clean.Check(ScopePart, nil, Context{})
	if err != nil {
		t.Fatal(err)
	}

	if part[FieldLayer] != "0.15" || part[FieldInfill] != "15" || part[FieldSupports] != SupportsNone || part[FieldCopies] != 1.0 {
		t.Errorf("part defaults %v", part)
	}

	if _, _, err = clean.Check(ScopePart, map[string]any{FieldCopies: 51.0}, Context{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("51 copies: %v", err)
	}
}
