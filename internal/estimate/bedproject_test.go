package estimate

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"testing"
)

func readZipEntry(t *testing.T, data []byte, name string) []byte {
	t.Helper()

	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}

	for _, f := range r.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}

			defer rc.Close()

			raw, err := io.ReadAll(rc)
			if err != nil {
				t.Fatal(err)
			}

			return raw
		}
	}

	t.Fatalf("the project has no %s", name)

	return nil
}

func TestWriteBedProject(t *testing.T) {
	cube := binarySTL("cube", cubeTriangles([3]float32{}))
	far := asciiSTL(cubeTriangles([3]float32{500, 500, 30}))

	objects := []BedObject{
		{Name: "#0001 bracket", File: "bracket.stl", Path: writeTemp(t, "bracket.stl", cube),
			Settings: Settings{LayerHeightMM: 0.15, InfillPercent: 20, Supports: SupportsNone}},
		{Name: "#0001 bracket #2", File: "bracket.stl", Path: writeTemp(t, "bracket2.stl", cube),
			Settings: Settings{LayerHeightMM: 0.15, InfillPercent: 20, Supports: SupportsNone}},
		{Name: "#0002 knob", File: "knob.stl", Path: writeTemp(t, "knob.stl", []byte(far)),
			Settings: Settings{LayerHeightMM: 0.2, InfillPercent: 100, Supports: SupportsBuildplate}},
		{Name: "#0003 housing", File: "housing.step", Path: writeTemp(t, "housing.step", []byte("ISO-10303-21;")),
			Settings: Keep()},
	}

	project, err := WriteBedProject(objects, nil, "print-requests test")
	if err != nil {
		t.Fatal(err)
	}

	if len(project.Skipped) != 1 || !strings.HasPrefix(project.Skipped[0], "#0003 housing:") {
		t.Errorf("skipped: %v", project.Skipped)
	}

	if len(project.Outside) != 0 {
		t.Errorf("small parts were put beside the bed: %v", project.Outside)
	}

	var config struct {
		Objects []struct {
			ID       int `xml:"id,attr"`
			Metadata []struct {
				Key   string `xml:"key,attr"`
				Value string `xml:"value,attr"`
			} `xml:"metadata"`
			Volume struct {
				Last int `xml:"lastid,attr"`
			} `xml:"volume"`
		} `xml:"object"`
	}

	if err := xml.Unmarshal(readZipEntry(t, project.Data, ps2ModelEntry), &config); err != nil {
		t.Fatal(err)
	}

	if len(config.Objects) != 3 {
		t.Fatalf("objects: %d", len(config.Objects))
	}

	got := map[string]map[string]string{}

	for _, o := range config.Objects {
		values := map[string]string{}
		for _, m := range o.Metadata {
			values[m.Key] = m.Value
		}

		got[values["name"]] = values

		if o.Volume.Last != 11 {
			t.Errorf("%s: the volume ends at triangle %d, not 11", values["name"], o.Volume.Last)
		}
	}

	knob := got["#0002 knob"]
	if knob == nil || knob["layer_height"] != "0.2" || knob["fill_density"] != "100%" || knob["fill_pattern"] != "rectilinear" ||
		knob["support_material_buildplate_only"] != "1" {
		t.Errorf("knob settings: %v", knob)
	}

	if b := got["#0001 bracket #2"]; b == nil || b["fill_density"] != "20%" || b["support_material"] != "0" {
		t.Errorf("bracket #2 settings: %v", b)
	}

	model := string(readZipEntry(t, project.Data, modelEntry))
	if !strings.Contains(model, `slic3rpe:Version3mf">1<`) || !strings.Contains(model, `name="#0002 knob"`) {
		t.Error("the model is not marked as a PrusaSlicer project or lacks the object names")
	}

	// No printer, print or filament settings: PrusaSlicer keeps its presets.
	if hasZipEntry(t, project.Data, ps2ConfigEntry) {
		t.Error("the project carries a print configuration")
	}

	// Every object stands inside the built-in bed, 0..250 × 0..210, on Z = 0.
	var doc struct {
		Objects []struct {
			ID       string `xml:"id,attr"`
			Vertices []struct {
				X float64 `xml:"x,attr"`
				Y float64 `xml:"y,attr"`
				Z float64 `xml:"z,attr"`
			} `xml:"mesh>vertices>vertex"`
		} `xml:"resources>object"`
		Items []struct {
			Object    string `xml:"objectid,attr"`
			Transform string `xml:"transform,attr"`
		} `xml:"build>item"`
	}

	if err := xml.Unmarshal([]byte(model), &doc); err != nil {
		t.Fatal(err)
	}

	for _, item := range doc.Items {
		f := strings.Fields(item.Transform)
		if len(f) != 12 {
			t.Fatalf("transform %q", item.Transform)
		}

		m := make([]float64, 12)
		for k := range f {
			m[k], _ = strconv.ParseFloat(f[k], 64)
		}

		for _, o := range doc.Objects {
			if o.ID != item.Object {
				continue
			}

			for _, v := range o.Vertices {
				x := v.X*m[0] + v.Y*m[3] + v.Z*m[6] + m[9]
				y := v.X*m[1] + v.Y*m[4] + v.Z*m[7] + m[10]
				z := v.X*m[2] + v.Y*m[5] + v.Z*m[8] + m[11]

				if x < -1e-6 || x > 250 || y < -1e-6 || y > 210 || z < -1e-6 {
					t.Fatalf("object %s has a vertex at %.1f, %.1f, %.1f, off the bed", o.ID, x, y, z)
				}
			}
		}
	}

	parts := map[string]bool{}
	for name := range got {
		parts[name] = true
	}

	for _, name := range []string{"#0001 bracket", "#0001 bracket #2", "#0002 knob"} {
		if !parts[name] {
			t.Errorf("%s is missing", name)
		}
	}
}

func TestWriteBedProjectLaysTheOverflowBeside(t *testing.T) {
	// A 200 mm block twice cannot share a 250 × 210 bed.
	big := make([][3][3]float32, 0, 12)
	for _, tri := range cubeTriangles([3]float32{}) {
		var scaled [3][3]float32

		for i, v := range tri {
			scaled[i] = [3]float32{v[0] * 20, v[1] * 15, v[2]}
		}

		big = append(big, scaled)
	}

	data := binarySTL("big", big)

	project, err := WriteBedProject([]BedObject{
		{Name: "a", File: "a.stl", Path: writeTemp(t, "a.stl", data), Settings: Keep()},
		{Name: "b", File: "b.stl", Path: writeTemp(t, "b.stl", data), Settings: Keep()},
	}, nil, "test")
	if err != nil {
		t.Fatal(err)
	}

	if len(project.Outside) != 1 {
		t.Errorf("outside: %v", project.Outside)
	}
}

func TestWriteBedProjectNeedsOnePart(t *testing.T) {
	_, err := WriteBedProject([]BedObject{{Name: "x", File: "x.step", Path: "/nowhere"}}, nil, "test")
	if err == nil {
		t.Fatal("a project with no readable part was written")
	}
}

func hasZipEntry(t *testing.T, data []byte, name string) bool {
	t.Helper()

	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}

	for _, f := range r.File {
		if f.Name == name {
			return true
		}
	}

	return false
}
