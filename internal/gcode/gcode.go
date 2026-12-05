// Package gcode reads what a sliced file says about its print: the time, the
// filament, the printer model and the names of its objects.
//
// PrusaSlicer writes these as comments in a .gcode file, scanned in its head
// and tail, and as key=value metadata blocks in a .bgcode file, read block by
// block. The object names come from objects_info when the slicer wrote it,
// otherwise from the M486 labels. Anything it cannot find stays empty: the
// reader never refuses a file.
package gcode

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Info is what the file says.
type Info struct {
	Seconds int64
	Grams   float64
	Model   string
	Labels  []string
	// Objects are the objects with the number the printer knows them by,
	// the M486 S<id> number and the index in objects_info.
	Objects []Object
	// Config are the print's main settings, as the slicer wrote them, by
	// key: the ones in ConfigKeys that the file holds.
	Config map[string]string
	// Bed is the printable area's outline, in millimetres, from bed_shape.
	Bed [][2]float64
}

// ConfigKeys are the settings Config reads. Per-object settings are not in a
// G-code's metadata: these are the print's main ones.
var ConfigKeys = []string{
	"layer_height", "first_layer_height", "fill_density", "support_material", "support_material_buildplate_only",
	"filament_type", "filament_settings_id", "nozzle_diameter", "printer_model", "printer_settings_id",
}

var configRes = func() map[string]*regexp.Regexp {
	out := map[string]*regexp.Regexp{}
	for _, key := range ConfigKeys {
		out[key] = regexp.MustCompile(`(?m)^;? ?` + regexp.QuoteMeta(key) + ` ?= ?(.*?)\s*$`)
	}

	return out
}()

// Object is one object of the print and its number on the printer.
type Object struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Polygon is the object's outline on the bed, in millimetres, as the
	// slicer's objects_info gives it. Empty when the file has none.
	Polygon [][2]float64 `json:"polygon,omitempty"`
}

const window = 2 << 20

var (
	timeRe   = regexp.MustCompile(`estimated printing time \(normal mode\) ?= ?([0-9dhms ]+)`)
	gramsRe  = regexp.MustCompile(`(?:total )?filament used \[g\] ?= ?([0-9.]+)`)
	modelRe  = regexp.MustCompile(`(?m)^;? ?printer_model ?= ?([A-Za-z0-9_.+-]+)`)
	m486Re   = regexp.MustCompile(`M486 S(\d+) A"?([^"\r\n]+)"?`)
	infoRe   = regexp.MustCompile(`(?m)^;? ?objects_info ?= ?(\{.*\})\s*$`)
	bedRe    = regexp.MustCompile(`(?m)^;? ?bed_shape ?= ?([0-9.,x -]+?)\s*$`)
	objectRe = regexp.MustCompile(`(?m)^; printing object ([^\r\n]+)`)
	unitRe   = regexp.MustCompile(`(\d+)([dhms])`)
	copyRe   = regexp.MustCompile(` id:\d+ copy \d+$`)
)

// Read scans the file at path.
func Read(path string) (Info, error) {
	file, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return Info{}, err
	}

	if text, err := readBgcode(file); err == nil {
		return parse(text), nil
	}

	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return Info{}, err
	}

	head := make([]byte, min(stat.Size(), window))
	if _, err = io.ReadFull(file, head); err != nil {
		return Info{}, err
	}

	text := string(head)

	if stat.Size() > window {
		tail := make([]byte, min(stat.Size()-window, window))
		if _, err = file.ReadAt(tail, stat.Size()-int64(len(tail))); err != nil && err != io.EOF {
			return Info{}, err
		}

		text += "\n" + string(tail)
	}

	return parse(text), nil
}

func parse(text string) Info {
	var info Info

	if match := timeRe.FindStringSubmatch(text); match != nil {
		info.Seconds = duration(match[1])
	}

	if match := gramsRe.FindStringSubmatch(text); match != nil {
		info.Grams, _ = strconv.ParseFloat(match[1], 64)
	}

	if match := modelRe.FindStringSubmatch(text); match != nil {
		info.Model = match[1]
	}

	for key, re := range configRes {
		if match := re.FindStringSubmatch(text); match != nil {
			if info.Config == nil {
				info.Config = map[string]string{}
			}

			info.Config[key] = strings.Trim(match[1], `"`)
		}
	}

	if match := bedRe.FindStringSubmatch(text); match != nil {
		info.Bed = bedShape(match[1])
	}

	seen := map[string]bool{}
	ids := map[int]string{}
	shapes := map[int][][2]float64{}

	if match := infoRe.FindStringSubmatch(text); match != nil {
		var doc struct {
			Objects []struct {
				Name    string       `json:"name"`
				Polygon [][2]float64 `json:"polygon"`
			} `json:"objects"`
		}

		if json.Unmarshal([]byte(match[1]), &doc) == nil {
			for i, object := range doc.Objects {
				seen[clean(object.Name)] = true
				ids[i] = clean(object.Name)

				if len(object.Polygon) >= 3 {
					shapes[i] = object.Polygon
				}
			}
		}
	}

	for _, match := range m486Re.FindAllStringSubmatch(text, -1) {
		seen[clean(match[2])] = true

		if id, err := strconv.Atoi(match[1]); err == nil {
			if _, known := ids[id]; !known {
				ids[id] = clean(match[2])
			}
		}
	}

	if len(seen) == 0 {
		for _, match := range objectRe.FindAllStringSubmatch(text, -1) {
			seen[clean(match[1])] = true
		}
	}

	for name := range seen {
		if name != "" {
			info.Labels = append(info.Labels, name)
		}
	}

	sort.Strings(info.Labels)

	for id, name := range ids {
		if name != "" {
			info.Objects = append(info.Objects, Object{ID: id, Name: name, Polygon: shapes[id]})
		}
	}

	sort.Slice(info.Objects, func(i, j int) bool { return info.Objects[i].ID < info.Objects[j].ID })

	return info
}

func clean(name string) string {
	return strings.TrimSpace(copyRe.ReplaceAllString(strings.TrimSpace(name), ""))
}

func duration(text string) int64 {
	var total int64

	for _, match := range unitRe.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.ParseInt(match[1], 10, 64)

		switch match[2] {
		case "d":
			total += n * 86400
		case "h":
			total += n * 3600
		case "m":
			total += n * 60
		case "s":
			total += n
		}
	}

	return total
}

// Match pairs part names with object labels. It answers, for each part name,
// the label that best fits it, or "" when none fits. Each label is used once
// for each time it appears in labels.
func Match(parts []string, labels []string) []string {
	out := make([]string, len(parts))
	used := make([]bool, len(labels))

	for pass := range 2 {
		for i, part := range parts {
			if out[i] != "" {
				continue
			}

			want := norm(part)

			for j, label := range labels {
				if used[j] {
					continue
				}

				got := norm(label)
				if (pass == 0 && got == want) || (pass == 1 && want != "" && (strings.Contains(got, want) || strings.Contains(want, got))) {
					out[i], used[j] = label, true

					break
				}
			}
		}
	}

	return out
}

func norm(name string) string {
	name = strings.ToLower(name)
	for _, ext := range []string{".stl", ".3mf", ".obj", ".step", ".stp"} {
		name = strings.TrimSuffix(name, ext)
	}

	var b strings.Builder

	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}

	return b.String()
}

// bedShape reads a bed_shape such as "0x0,250x0,250x210,0x210". A shape that
// does not read as at least three points answers nil.
func bedShape(text string) [][2]float64 {
	var out [][2]float64

	for _, point := range strings.Split(text, ",") {
		x, y, ok := strings.Cut(strings.TrimSpace(point), "x")
		if !ok {
			return nil
		}

		fx, errX := strconv.ParseFloat(x, 64)
		fy, errY := strconv.ParseFloat(y, 64)

		if errX != nil || errY != nil {
			return nil
		}

		out = append(out, [2]float64{fx, fy})
	}

	if len(out) < 3 {
		return nil
	}

	return out
}
