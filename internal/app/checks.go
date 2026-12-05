package app

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// Checks compare what was sliced with what a bed's parts asked for. They are
// warnings for staff before a print starts: an upload is never refused.

// Check levels and sources.
const (
	CheckWarning = "warning"
	CheckInfo    = "info"
	FromGcode    = "gcode"
	FromProject  = "project"
)

// sliced is what a G-code or project says about one part, or the print.
type sliced struct {
	layer, infill, supports, buildplate, filament string
}

// want is what one part of the bed asked for.
type want struct {
	name     string // as staff read it, "#0001 lid #2"
	object   string // its object name in the project or G-code
	settings store.PrintSettings
	material string // the first choice; "" or AnyMaterial for no preference
}

// materialTypes answers the type of each material the Materials extension
// knows, by name, such as PLA.
func (s *Service) materialTypes() map[string]string {
	out := map[string]string{}

	for _, choice := range s.Materials(context.Background()).Choices {
		if choice.Type != "" {
			out[choice.Name] = strings.ToUpper(choice.Type)
		}
	}

	return out
}

// wants answers what each part of a bed asked for.
func wants(st *store.State, bed *store.Bed) []want {
	out := make([]want, 0, len(bed.Parts))

	for _, ref := range bed.Parts {
		if takenOff(&ref) {
			continue
		}

		request, err := st.Request(ref.RequestID)
		if err != nil {
			continue
		}

		part, err := request.Part(ref.PartID)
		if err != nil {
			continue
		}

		w := want{name: request.Label() + " " + partName(part), object: ref.Object}

		if bed.Project != nil && bed.Project.Names != nil {
			if name := bed.Project.Names[ref.RequestID+"/"+ref.PartID]; name != "" && w.object == "" {
				w.object = name
			}
		}

		if w.object == "" {
			w.object = w.name
		}

		if file, err := request.File(part.FileID); err == nil && file.Settings != nil {
			w.settings = *file.Settings
		}

		if choices := request.Choices(part); len(choices) > 0 {
			w.material = choices[0]
		}

		out = append(out, w)
	}

	return out
}

// number reads "0.15", "15%" or "15" as a number.
func number(text string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(text), "%"), 64)

	return value, err == nil
}

func same(a, b string) bool {
	x, okA := number(a)
	y, okB := number(b)

	return okA && okB && x-y < 1e-6 && y-x < 1e-6
}

// supportsOf answers the supports setting a part asked for as the slicer's
// two keys, and whether it asked for one at all (blockers leave it to staff).
func supportsOf(value string) (on, buildplate string, asked bool) {
	switch value {
	case form.SupportsNone, "":
		return "0", "", true
	case form.SupportsEverywhere:
		return "1", "0", true
	case form.SupportsBuildplate:
		return "1", "1", true
	}

	return "", "", false
}

// compare answers the checks of what was sliced for the parts. global is
// the print's main settings; per answers an object's own, nil when the source
// cannot tell (G-code metadata holds no per-object settings).
func compare(source string, global sliced, per func(object string) *sliced, parts []want, types map[string]string, bedMaterial string) []store.Check {
	var out []store.Check

	phrase := func(what string, value string, names []string, asked string) store.Check {
		list := strings.Join(names, ", ")

		// A G-code tells only the print's main setting; a project tells each
		// object's own.
		text := fmt.Sprintf("The print's %s is %s; %s asked for %s. Check they have their own setting.", what, value, list, asked)
		if what == "supports" {
			text = fmt.Sprintf("The print uses %s; %s asked for %s. Check they have their own setting.", value, list, asked)
		}
		if per != nil {
			verb := "are"
			if len(names) == 1 {
				verb = "is"
			}

			text = fmt.Sprintf("%s %s sliced with %s %s, but asked for %s.", list, verb, what, value, asked)
		}

		return store.Check{Level: CheckWarning, Source: source, Text: text, Parts: names}
	}

	byAsked := func(get func(w want, s sliced) (have, asked string, ok bool), what string, show func(string) string) {
		groups := map[string][]string{}
		haves := map[string]string{}
		order := []string{}

		for _, w := range parts {
			s := global
			if per != nil {
				own := per(w.object)
				if own == nil {
					continue // not in the project: named once as missing
				}

				s = *own
			}

			have, asked, ok := get(w, s)
			if !ok || have == "" {
				continue
			}

			key := have + "→" + asked
			if _, seen := groups[key]; !seen {
				order = append(order, key)
			}

			groups[key] = append(groups[key], w.name)
			haves[key] = have
		}

		for _, key := range order {
			asked := strings.SplitN(key, "→", 2)[1]
			out = append(out, phrase(what, show(haves[key]), groups[key], show(asked)))
		}
	}

	byAsked(func(w want, s sliced) (string, string, bool) {
		if w.settings.LayerHeight == "" || s.layer == "" || same(s.layer, w.settings.LayerHeight) {
			return "", "", false
		}

		return s.layer, w.settings.LayerHeight, true
	}, "layer height", func(v string) string { return strings.TrimSuffix(v, " mm") + " mm" })

	byAsked(func(w want, s sliced) (string, string, bool) {
		if w.settings.Infill == "" || s.infill == "" || same(s.infill, w.settings.Infill) {
			return "", "", false
		}

		return s.infill, w.settings.Infill, true
	}, "infill", func(v string) string { return strings.TrimSuffix(v, "%") + "%" })

	byAsked(func(w want, s sliced) (string, string, bool) {
		on, plate, asked := supportsOf(w.settings.Supports)
		if !asked || s.supports == "" {
			return "", "", false
		}

		haveOn := s.supports == "1"
		if haveOn == (on == "1") && (!haveOn || plate == "" || (s.buildplate == "1") == (plate == "1")) {
			return "", "", false
		}

		have := form.SupportsNone
		if haveOn {
			have = form.SupportsEverywhere
			if s.buildplate == "1" {
				have = form.SupportsBuildplate
			}
		}

		return have, w.settings.Supports, true
	}, "supports", func(v string) string {
		switch v {
		case form.SupportsNone:
			return "no supports"
		case form.SupportsEverywhere:
			return "supports everywhere"
		case form.SupportsBuildplate:
			return "supports from the build plate"
		}

		return v
	})

	// Filament: the types the print is sliced for against the parts' first
	// choices and the bed's material. No preference asks for nothing.
	if global.filament != "" {
		have := map[string]bool{}
		for _, t := range strings.FieldsFunc(strings.ToUpper(global.filament), func(r rune) bool { return r == ';' || r == ',' }) {
			have[strings.TrimSpace(t)] = true
		}

		mismatch := map[string][]string{}
		order := []string{}

		for _, w := range parts {
			kind := types[w.material]
			if w.material == "" || w.material == store.AnyMaterial || kind == "" || have[kind] {
				continue
			}

			if _, seen := mismatch[kind]; !seen {
				order = append(order, kind)
			}

			mismatch[kind] = append(mismatch[kind], w.name)
		}

		for _, kind := range order {
			out = append(out, store.Check{Level: CheckWarning, Source: source, Parts: mismatch[kind],
				Text: fmt.Sprintf("Sliced for %s; %s asked for %s.", global.filament, strings.Join(mismatch[kind], ", "), kind)})
		}

		if kind := types[bedMaterial]; kind != "" && !have[kind] {
			out = append(out, store.Check{Level: CheckWarning, Source: source,
				Text: fmt.Sprintf("Sliced for %s, and the bed's material %s is %s.", global.filament, bedMaterial, kind)})
		}
	}

	return out
}

// gcodeChecks compares a bed's G-code with its parts: which parts it holds,
// and its main settings against each part's.
func gcodeChecks(st *store.State, bed *store.Bed, config map[string]string, previousModel string, types map[string]string) []store.Check {
	if bed.Gcode == nil {
		return nil
	}

	parts := wants(st, bed)

	var out []store.Check

	var missing []string

	matched := map[string]bool{}
	for i, ref := range bed.Parts {
		if takenOff(&bed.Parts[i]) {
			continue
		}

		if ref.Object == "" {
			missing = append(missing, partNameOf(st, ref))
		} else {
			matched[ref.Object] = true
		}
	}

	if len(missing) > 0 && (len(bed.Gcode.Labels) > 0 || len(bed.Gcode.Objects) > 0) {
		out = append(out, store.Check{Level: CheckWarning, Source: FromGcode, Parts: missing,
			Text: "Not found in the G-code: " + strings.Join(missing, ", ") + "."})
	} else if len(missing) > 0 {
		out = append(out, store.Check{Level: CheckInfo, Source: FromGcode,
			Text: "The G-code names no objects, so which parts it holds cannot be checked."})
	}

	var extra []string

	for _, label := range bed.Gcode.Labels {
		if !matched[label] {
			extra = append(extra, label)
		}
	}

	if len(extra) > 0 {
		out = append(out, store.Check{Level: CheckInfo, Source: FromGcode,
			Text: "In the G-code but not a part of this bed: " + strings.Join(extra, ", ") + "."})
	}

	if previousModel != "" && bed.Model != "" && !strings.EqualFold(previousModel, bed.Model) {
		out = append(out, store.Check{Level: CheckInfo, Source: FromGcode,
			Text: fmt.Sprintf("Sliced for %s now; the G-code before was for %s.", bed.Model, previousModel)})
	}

	global := sliced{
		layer: config["layer_height"], infill: config["fill_density"], supports: config["support_material"],
		buildplate: config["support_material_buildplate_only"], filament: config["filament_type"],
	}

	return append(out, compare(FromGcode, global, nil, parts, types, bed.Material)...)
}

func partNameOf(st *store.State, ref store.BedPart) string {
	request, err := st.Request(ref.RequestID)
	if err != nil {
		return ref.PartID
	}

	part, err := request.Part(ref.PartID)
	if err != nil {
		return ref.PartID
	}

	return request.Label() + " " + partName(part)
}

// projectSettings are a PrusaSlicer project's main settings and each
// object's own, by object name.
type projectSettings struct {
	global  map[string]string
	objects map[string]map[string]string
}

// readProject reads Metadata/Slic3r_PE.config and Slic3r_PE_model.config of
// a saved project.
func readProject(path string) (projectSettings, error) {
	out := projectSettings{global: map[string]string{}, objects: map[string]map[string]string{}}

	z, err := zip.OpenReader(path)
	if err != nil {
		return out, err
	}
	defer z.Close()

	for _, f := range z.File {
		switch f.Name {
		case "Metadata/Slic3r_PE.config":
			raw, err := readEntry(f)
			if err != nil {
				return out, err
			}

			for _, line := range strings.Split(string(raw), "\n") {
				line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), ";"))
				if key, value, ok := strings.Cut(line, "="); ok {
					out.global[strings.TrimSpace(key)] = strings.TrimSpace(value)
				}
			}
		case "Metadata/Slic3r_PE_model.config":
			raw, err := readEntry(f)
			if err != nil {
				return out, err
			}

			var doc struct {
				Objects []struct {
					Metadata []struct {
						Type  string `xml:"type,attr"`
						Key   string `xml:"key,attr"`
						Value string `xml:"value,attr"`
					} `xml:"metadata"`
				} `xml:"object"`
			}

			if err := xml.Unmarshal(raw, &doc); err != nil {
				return out, fmt.Errorf("read the objects of the project: %w", err)
			}

			for _, object := range doc.Objects {
				own := map[string]string{}
				name := ""

				for _, m := range object.Metadata {
					if m.Type != "object" {
						continue
					}

					if m.Key == "name" {
						name = m.Value
					} else {
						own[m.Key] = m.Value
					}
				}

				if name != "" {
					out.objects[name] = own
				}
			}
		}
	}

	return out, nil
}

func readEntry(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()

	return io.ReadAll(io.LimitReader(r, 16<<20))
}

// projectChecks compares a saved project with a bed's parts, object by
// object, with each object's own settings or else the project's.
func projectChecks(st *store.State, bed *store.Bed, project projectSettings, types map[string]string) []store.Check {
	parts := wants(st, bed)

	var (
		out     []store.Check
		missing []string
	)

	names := make([]string, 0, len(project.objects))
	for name := range project.objects {
		names = append(names, name)
	}

	for _, w := range parts {
		if _, ok := project.objects[w.object]; !ok && !slices.Contains(names, w.name) {
			missing = append(missing, w.name)
		}
	}

	if len(missing) > 0 && len(project.objects) > 0 {
		out = append(out, store.Check{Level: CheckWarning, Source: FromProject, Parts: missing,
			Text: "No object of the project is named for " + strings.Join(missing, ", ") + "."})
	}

	globalOf := func(config map[string]string) sliced {
		return sliced{
			layer: config["layer_height"], infill: config["fill_density"], supports: config["support_material"],
			buildplate: config["support_material_buildplate_only"], filament: config["filament_type"],
		}
	}

	global := globalOf(project.global)

	per := func(object string) *sliced {
		own, ok := project.objects[object]
		if !ok {
			return nil
		}

		s := global
		if v := own["layer_height"]; v != "" {
			s.layer = v
		}

		if v := own["fill_density"]; v != "" {
			s.infill = v
		}

		if v := own["support_material"]; v != "" {
			s.supports = v
		}

		if v := own["support_material_buildplate_only"]; v != "" {
			s.buildplate = v
		}

		return &s
	}

	return append(out, compare(FromProject, global, per, parts, types, bed.Material)...)
}

// setChecks replaces the checks of one source on a bed.
func setChecks(bed *store.Bed, source string, checks []store.Check) {
	kept := bed.Checks[:0:0]
	for _, check := range bed.Checks {
		if check.Source != source {
			kept = append(kept, check)
		}
	}

	bed.Checks = append(kept, checks...)
}

// projectFindings reads a bed's uploaded project and answers its checks, or
// an info check when the project cannot be read.
func projectFindings(st *store.State, bed *store.Bed, abs string, types map[string]string) []store.Check {
	project, err := readProject(abs)
	if err != nil {
		return []store.Check{{Level: CheckInfo, Source: FromProject, Text: "The project could not be read to check it: " + err.Error()}}
	}

	return projectChecks(st, bed, project, types)
}
