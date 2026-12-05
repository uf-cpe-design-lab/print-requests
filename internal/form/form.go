// Package form describes the request form staff set up: its title, intro and
// terms, the questions it asks once per request, and the questions it asks for
// every part, the print settings among them. It checks the description staff
// save and the answers a requester sends.
package form

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Field types.
const (
	TypeText     = "text"
	TypeTextarea = "textarea"
	TypeNumber   = "number"
	TypeSelect   = "select"
	TypeMulti    = "multiselect"
	TypeCheckbox = "checkbox"
	TypeDate     = "date"
	TypeEmail    = "email"
	TypeURL      = "url"
	TypeMaterial = "material" // the material choices of a part, built in only
)

// Types lists the types a staff-made question may take.
var Types = []string{TypeText, TypeTextarea, TypeNumber, TypeSelect, TypeMulti, TypeCheckbox, TypeDate, TypeEmail, TypeURL}

// Scopes: a request question is asked once, a part question for every part,
// with one answer for all parts that each part may change.
const (
	ScopeRequest = "request"
	ScopePart    = "part"
)

// Built-in field IDs. The module reads their answers itself.
const (
	FieldTitle       = "title"
	FieldNeededBy    = "needed_by"
	FieldNotes       = "notes"
	FieldMaterial    = "material"
	FieldLayer       = "layer_height"
	FieldInfill      = "infill"
	FieldSupports    = "supports"
	FieldCopies      = "copies"
	FieldDescription = "description"
)

// Support values the slicer understands. A supports option carries one.
const (
	SupportsNone       = "none"
	SupportsEverywhere = "everywhere"
	SupportsBuildplate = "buildplate"
	SupportsBlockers   = "blockers" // the requester leaves a note; slicing keeps the profile's
)

// SupportValues lists them in the order the form builder offers them.
var SupportValues = []string{SupportsNone, SupportsEverywhere, SupportsBuildplate, SupportsBlockers}

// Option is one choice of a select. Value is what is kept and what the
// slicer reads for the built-in print settings; Label is what people see.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Field is one question.
type Field struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Scope       string   `json:"scope"`
	Builtin     bool     `json:"builtin,omitempty"`
	Off         bool     `json:"off,omitempty"` // a built-in question the form leaves out
	Label       string   `json:"label"`
	Help        string   `json:"help,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Options     []Option `json:"options,omitempty"`
	// Default is the first answer: an option value, a number or date as
	// text, "true" for a ticked box. A multi-choice joins values with "\n".
	Default     string   `json:"default,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Step        *float64 `json:"step,omitempty"`
	MaxLength   int      `json:"max_length,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`      // a regular expression the whole answer matches
	PatternHint string   `json:"pattern_hint,omitempty"` // said when it does not, such as "Like ABC1234"
	Backups     int      `json:"backups,omitempty"`      // material: how many backups after the first choice
	Any         string   `json:"any,omitempty"`          // material: the label of the choice that leaves it to staff; empty offers none
	Board       bool     `json:"board,omitempty"`        // staff see the answer on the request board
}

// Spec is the whole form.
type Spec struct {
	Title  string  `json:"title"`
	Intro  string  `json:"intro,omitempty"`
	Terms  string  `json:"terms,omitempty"`
	Fields []Field `json:"fields"`
}

// Answer is one answered question, kept with the label it had so a request
// reads the same after the form changes.
type Answer struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Type  string `json:"type"`
	Value any    `json:"value"` // string, float64, bool or []string
	Text  string `json:"text"`  // how people read it
	Board bool   `json:"board,omitempty"`
}

// ErrInvalid reports a form or an answer that is not accepted. The text after
// it is meant for people.
var ErrInvalid = errors.New("form")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Message is the part of an ErrInvalid meant for people.
func Message(err error) string {
	return strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
}

func ptr(v float64) *float64 { return &v }

// Default is the form a new install starts with.
func Default(_ string) Spec {
	return Spec{
		Title: "Request a 3D print",
		Intro: "Send us the models you want printed. We check every request, print it as soon as a printer is free and e-mail you along the way.",
		Terms: "Requests are usually resolved within 5 business days. Estimates are automatic and may be revised. " +
			"A delayed or refused request does not release you from your own project milestones.",
		Fields: []Field{
			{ID: FieldTitle, Type: TypeText, Scope: ScopeRequest, Builtin: true, Label: "Project title",
				Placeholder: "Camera mount", Help: "Left empty, the name of the first file is used.", MaxLength: 120},
			{ID: "group", Type: TypeText, Scope: ScopeRequest, Label: "Course, team or project",
				Placeholder: "ABC 1234, team 7", MaxLength: 100, Board: true},
			{ID: FieldNeededBy, Type: TypeDate, Scope: ScopeRequest, Builtin: true, Label: "Needed by",
				Help: "Leave empty when there is no rush."},
			{ID: FieldNotes, Type: TypeTextarea, Scope: ScopeRequest, Builtin: true, Label: "Comments",
				Help:      "Anything staff should know about this request.",
				MaxLength: 4000},
			{ID: FieldMaterial, Type: TypeMaterial, Scope: ScopePart, Builtin: true, Label: "Material",
				Help: "Your first choice, then backups staff may use when it runs out.", Backups: 3, Any: "No preference"},
			{ID: FieldLayer, Type: TypeSelect, Scope: ScopePart, Builtin: true, Label: "Layer height", Default: "0.15",
				Options: []Option{{"0.12", "0.12 mm (fine)"}, {"0.15", "0.15 mm (standard)"}, {"0.20", "0.20 mm (draft)"}}},
			{ID: FieldInfill, Type: TypeSelect, Scope: ScopePart, Builtin: true, Label: "Infill", Default: "15",
				Options: []Option{{"10", "10%"}, {"15", "15%"}, {"20", "20%"}, {"40", "40%"}, {"100", "100%"}}},
			{ID: FieldSupports, Type: TypeSelect, Scope: ScopePart, Builtin: true, Label: "Supports", Default: SupportsNone,
				Options: []Option{{SupportsNone, "No supports"}, {SupportsEverywhere, "Everywhere"},
					{SupportsBuildplate, "Build plate only"}, {SupportsBlockers, "Support blockers (leave a note)"}}},
			{ID: FieldCopies, Type: TypeNumber, Scope: ScopePart, Builtin: true, Label: "Copies", Default: "1",
				Min: ptr(1), Max: ptr(50), Step: ptr(1), Required: true},
			{ID: FieldDescription, Type: TypeTextarea, Scope: ScopePart, Builtin: true, Label: "Description",
				Placeholder: "What it is, which side faces up, anything we should know", MaxLength: 1000},
		},
	}
}

// builtins answers the fixed type and scope of each built-in question.
func builtins() map[string]Field {
	out := map[string]Field{}
	for _, field := range Default("").Fields {
		if field.Builtin {
			out[field.ID] = field
		}
	}

	return out
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

func clip(text string, limit int) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))
	if utf8.RuneCountInString(text) <= limit {
		return text
	}

	return string([]rune(text)[:limit])
}

// Clean checks a form staff saved and answers it tidied: texts trimmed, every
// built-in question present once with its fixed type and scope.
func Clean(spec Spec) (Spec, error) {
	fixed := builtins()
	out := Spec{Title: clip(spec.Title, 120), Intro: clip(spec.Intro, 4000), Terms: clip(spec.Terms, 4000)}

	if out.Title == "" {
		return Spec{}, invalid("the form needs a title")
	}

	if len(spec.Fields) > 60 {
		return Spec{}, invalid("a form holds at most 60 questions")
	}

	seen := map[string]bool{}

	for i, field := range spec.Fields {
		field.ID = strings.TrimSpace(field.ID)
		field.Label = clip(field.Label, 120)
		field.Help = clip(field.Help, 500)
		field.Placeholder = clip(field.Placeholder, 120)
		field.PatternHint = clip(field.PatternHint, 120)
		field.Default = clip(field.Default, 1000)

		name := field.Label
		if name == "" {
			name = fmt.Sprintf("question %d", i+1)
		}

		switch {
		case field.Label == "":
			return Spec{}, invalid("%s needs a label", name)
		case !idPattern.MatchString(field.ID):
			return Spec{}, invalid("%q: its key %q is lower-case letters, digits and _, starting with a letter", name, field.ID)
		case seen[field.ID]:
			return Spec{}, invalid("two questions share the key %q", field.ID)
		case field.ID == "name" || field.ID == "email" || field.ID == "files":
			return Spec{}, invalid("the key %q is the form's own", field.ID)
		}

		seen[field.ID] = true

		if base, ok := fixed[field.ID]; ok {
			field.Builtin, field.Type, field.Scope = true, base.Type, base.Scope
		} else {
			if field.Builtin {
				return Spec{}, invalid("%q is not a built-in question", field.ID)
			}

			field.Off = false

			if !slices.Contains(Types, field.Type) {
				return Spec{}, invalid("%q has no known type", name)
			}

			if field.Scope != ScopePart {
				field.Scope = ScopeRequest
			}
		}

		if err := cleanField(&field, name); err != nil {
			return Spec{}, err
		}

		out.Fields = append(out.Fields, field)
	}

	for _, base := range Default("").Fields {
		if base.Builtin && !seen[base.ID] {
			base.Off = true
			out.Fields = append(out.Fields, base)
		}
	}

	return out, nil
}

func cleanField(field *Field, name string) error {
	if field.MaxLength < 0 || field.MaxLength > 10000 {
		return invalid("%q: the longest answer is up to 10000 characters", name)
	}

	switch field.Type {
	case TypeSelect, TypeMulti:
		if len(field.Options) == 0 {
			return invalid("%q needs at least one choice", name)
		}

		if len(field.Options) > 100 {
			return invalid("%q offers at most 100 choices", name)
		}

		values := map[string]bool{}

		for i := range field.Options {
			option := &field.Options[i]
			option.Label = clip(option.Label, 120)
			option.Value = clip(option.Value, 120)

			if option.Value == "" {
				option.Value = option.Label
			}

			if option.Label == "" {
				option.Label = option.Value
			}

			if option.Value == "" {
				return invalid("%q has an empty choice", name)
			}

			if values[option.Value] {
				return invalid("%q offers %q twice", name, option.Value)
			}

			values[option.Value] = true

			if err := builtinValue(field.ID, option.Value, name); err != nil {
				return err
			}
		}

		for _, value := range splitDefault(field) {
			if !values[value] {
				return invalid("%q starts on %q, which is not one of its choices", name, value)
			}
		}
	default:
		field.Options = nil
	}

	if field.Type == TypeNumber {
		if field.Min != nil && field.Max != nil && *field.Min > *field.Max {
			return invalid("%q: its smallest answer is above its largest", name)
		}

		if field.Step != nil && *field.Step <= 0 {
			return invalid("%q: its step is above 0", name)
		}

		if field.Default != "" {
			if _, err := field.number(field.Default); err != nil {
				return invalid("%q starts on %s", name, Message(err))
			}
		}
	} else {
		field.Min, field.Max, field.Step = nil, nil, nil
	}

	if field.ID == FieldCopies {
		low, high := 1.0, 50.0
		if field.Min == nil || *field.Min < low {
			field.Min = &low
		}

		if field.Max == nil || *field.Max > high {
			field.Max = &high
		}

		field.Step, field.Required = ptr(1), true
	}

	if field.Pattern != "" {
		if field.Type != TypeText && field.Type != TypeTextarea {
			field.Pattern, field.PatternHint = "", ""
		} else if _, err := regexp.Compile("^(?:" + field.Pattern + ")$"); err != nil {
			return invalid("%q: its pattern is not a regular expression: %v", name, err)
		}
	}

	if field.Type == TypeMaterial {
		field.Backups = min(max(field.Backups, 0), 3)
		field.Any = clip(field.Any, 60)
	} else {
		field.Backups, field.Any = 0, ""
	}

	if field.Type == TypeCheckbox && field.Default != "" && field.Default != "true" {
		field.Default = ""
	}

	if field.Type == TypeDate && field.Default != "" {
		if _, err := time.Parse(time.DateOnly, field.Default); err != nil {
			return invalid("%q starts on a date written YYYY-MM-DD", name)
		}
	}

	return nil
}

// builtinValue checks the option values the slicer reads.
func builtinValue(id, value, name string) error {
	switch id {
	case FieldLayer:
		mm, err := strconv.ParseFloat(value, 64)
		if err != nil || mm < 0.03 || mm > 1.2 {
			return invalid("%q: each choice's value is a layer height in mm, such as 0.15, not %q", name, value)
		}
	case FieldInfill:
		percent, err := strconv.ParseFloat(strings.TrimSuffix(value, "%"), 64)
		if err != nil || percent < 0 || percent > 100 {
			return invalid("%q: each choice's value is a percentage from 0 to 100, not %q", name, value)
		}
	case FieldSupports:
		if !slices.Contains(SupportValues, value) {
			return invalid("%q: each choice's value is one of %s, not %q", name, strings.Join(SupportValues, ", "), value)
		}
	}

	return nil
}

func splitDefault(field *Field) []string {
	if field.Default == "" {
		return nil
	}

	if field.Type == TypeMulti {
		return strings.Split(field.Default, "\n")
	}

	return []string{field.Default}
}

// Field answers the question with the key, enabled or not.
func (s Spec) Field(id string) (Field, bool) {
	for _, field := range s.Fields {
		if field.ID == id {
			return field, true
		}
	}

	return Field{}, false
}

// On answers the questions of one scope the form asks.
func (s Spec) On(scope string) []Field {
	var out []Field

	for _, field := range s.Fields {
		if field.Scope == scope && !field.Off {
			out = append(out, field)
		}
	}

	return out
}

// Label answers how people read an option value of a select question.
func (s Spec) Label(id, value string) string {
	field, ok := s.Field(id)
	if !ok {
		return value
	}

	for _, option := range field.Options {
		if option.Value == value {
			return option.Label
		}
	}

	return value
}

// Context is what checking answers needs from the module.
type Context struct {
	Today    time.Time
	Material func(name string) bool // whether a material is offered
	AnyKey   string                 // the kept value of the material choice that leaves it to staff
}

// Check reads the answers to one scope's questions. values holds what the
// browser sent by key; questions it does not answer take their default. It
// answers the kept answers, in the form's order, and the typed values by key.
func (s Spec) Check(scope string, values map[string]any, ctx Context) ([]Answer, map[string]any, error) {
	var answers []Answer

	typed := map[string]any{}

	for _, field := range s.On(scope) {
		raw, given := values[field.ID]
		if !given || raw == nil {
			raw = field.defaultValue()
		}

		value, text, err := field.check(raw, ctx)
		if err != nil {
			return nil, nil, err
		}

		if value == nil {
			continue
		}

		typed[field.ID] = value
		answers = append(answers, Answer{
			ID: field.ID, Label: field.Label, Type: field.Type, Value: value, Text: text, Board: field.Board,
		})
	}

	return answers, typed, nil
}

func (f Field) defaultValue() any {
	switch f.Type {
	case TypeMulti:
		return splitDefault(&f)
	case TypeCheckbox:
		return f.Default == "true"
	default:
		return f.Default
	}
}

func (f Field) number(text string) (float64, error) {
	value, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, invalid("%q is a number", f.Label)
	}

	if f.Min != nil && value < *f.Min {
		return 0, invalid("%q is at least %s", f.Label, format(*f.Min))
	}

	if f.Max != nil && value > *f.Max {
		return 0, invalid("%q is at most %s", f.Label, format(*f.Max))
	}

	if f.Step != nil {
		base := 0.0
		if f.Min != nil {
			base = *f.Min
		}

		steps := (value - base) / *f.Step
		if math.Abs(steps-math.Round(steps)) > 1e-6 {
			return 0, invalid("%q goes in steps of %s", f.Label, format(*f.Step))
		}
	}

	return value, nil
}

func format(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }

// check reads one answer. A nil value means the question was left empty.
func (f Field) check(raw any, ctx Context) (any, string, error) {
	switch f.Type {
	case TypeCheckbox:
		on, _ := raw.(bool)
		if text, ok := raw.(string); ok {
			on = text == "true"
		}

		if f.Required && !on {
			return nil, "", invalid("%q must be ticked", f.Label)
		}

		if on {
			return true, "Yes", nil
		}

		return false, "No", nil
	case TypeMulti, TypeMaterial:
		list := strings_(raw)
		if f.Required && len(list) == 0 {
			return nil, "", invalid("%q needs an answer", f.Label)
		}

		if len(list) == 0 {
			return nil, "", nil
		}

		return f.checkList(list, ctx)
	case TypeNumber:
		var text string

		switch v := raw.(type) {
		case float64:
			text = format(v)
		case string:
			text = strings.TrimSpace(v)
		}

		if text == "" {
			if f.Required {
				return nil, "", invalid("%q needs an answer", f.Label)
			}

			return nil, "", nil
		}

		value, err := f.number(text)
		if err != nil {
			return nil, "", err
		}

		return value, format(value), nil
	}

	text, _ := raw.(string)
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))

	if text == "" {
		if f.Required {
			return nil, "", invalid("%q needs an answer", f.Label)
		}

		return nil, "", nil
	}

	limit := f.MaxLength
	if limit == 0 {
		limit = 4000
		if f.Type != TypeTextarea {
			limit = 300
		}
	}

	if utf8.RuneCountInString(text) > limit {
		return nil, "", invalid("%q is at most %d characters", f.Label, limit)
	}

	switch f.Type {
	case TypeSelect:
		for _, option := range f.Options {
			if option.Value == text {
				return text, option.Label, nil
			}
		}

		return nil, "", invalid("choose %q from the list", f.Label)
	case TypeDate:
		day, err := time.Parse(time.DateOnly, text)
		if err != nil {
			return nil, "", invalid("%q is a date", f.Label)
		}

		if f.ID == FieldNeededBy && !ctx.Today.IsZero() && day.Before(ctx.Today.Truncate(24*time.Hour).AddDate(0, 0, -1)) {
			return nil, "", invalid("%q is not a past date", f.Label)
		}

		return text, day.Format("Mon, Jan 2, 2006"), nil
	case TypeEmail:
		if at := strings.LastIndexByte(text, '@'); at < 1 || at == len(text)-1 || strings.ContainsAny(text, " <>,;") {
			return nil, "", invalid("%q is an e-mail address", f.Label)
		}
	case TypeURL:
		if !strings.HasPrefix(text, "https://") && !strings.HasPrefix(text, "http://") {
			return nil, "", invalid("%q is a link starting with https://", f.Label)
		}
	}

	if f.Pattern != "" && !regexp.MustCompile("^(?:"+f.Pattern+")$").MatchString(text) {
		hint := f.PatternHint
		if hint == "" {
			hint = "it does not have the expected form"
		}

		return nil, "", invalid("%q: %s", f.Label, hint)
	}

	return text, text, nil
}

func (f Field) checkList(list []string, ctx Context) (any, string, error) {
	var out []string

	for _, item := range list {
		item = strings.TrimSpace(item)
		if item == "" || slices.Contains(out, item) {
			continue
		}

		out = append(out, item)
	}

	if f.Type == TypeMaterial {
		if len(out) > f.Backups+1 {
			return nil, "", invalid("%q: choose one material and at most %d backups", f.Label, f.Backups)
		}

		names := make([]string, len(out))

		for i, name := range out {
			switch {
			case name == ctx.AnyKey && ctx.AnyKey != "":
				if f.Any == "" {
					return nil, "", invalid("%q: choose a material", f.Label)
				}

				names[i] = f.Any
			case ctx.Material != nil && !ctx.Material(name):
				return nil, "", invalid("%q is not offered now. Choose another material", name)
			default:
				names[i] = name
			}
		}

		if len(out) == 0 {
			return nil, "", nil
		}

		text := names[0]
		if len(names) > 1 {
			text += ", or else " + strings.Join(names[1:], ", then ")
		}

		return out, text, nil
	}

	labels := make([]string, 0, len(out))

	for _, value := range out {
		found := false

		for _, option := range f.Options {
			if option.Value == value {
				labels = append(labels, option.Label)
				found = true
			}
		}

		if !found {
			return nil, "", invalid("choose %q from the list", f.Label)
		}
	}

	if len(out) == 0 {
		return nil, "", nil
	}

	return out, strings.Join(labels, ", "), nil
}

func strings_(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))

		for _, item := range v {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}

		return out
	case string:
		if v == "" {
			return nil
		}

		return strings.Split(v, "\n")
	}

	return nil
}

// Merge lays a part's own answers over the answers for all parts.
func Merge(all, own map[string]any) map[string]any {
	out := make(map[string]any, len(all)+len(own))
	for key, value := range all {
		out[key] = value
	}

	for key, value := range own {
		out[key] = value
	}

	return out
}
