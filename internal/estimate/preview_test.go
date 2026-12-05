package estimate

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

// sphereMesh is a UV sphere of radius r with about 2·n² triangles.
func sphereMesh(name string, r float64, n int) Mesh {
	m := Mesh{Name: name}

	for i := 0; i <= n; i++ {
		theta := math.Pi * float64(i) / float64(n)
		for j := 0; j < 2*n; j++ {
			phi := 2 * math.Pi * float64(j) / float64(2*n)
			m.Vertices = append(m.Vertices, [3]float32{
				float32(r * math.Sin(theta) * math.Cos(phi)),
				float32(r * math.Sin(theta) * math.Sin(phi)),
				float32(r*math.Cos(theta) + r),
			})
		}
	}

	ring := uint32(2 * n)

	for i := 0; i < n; i++ {
		for j := 0; j < 2*n; j++ {
			a := uint32(i)*ring + uint32(j)
			b := uint32(i)*ring + (uint32(j)+1)%ring
			c := a + ring
			d := b + ring
			m.Triangles = append(m.Triangles, [3]uint32{a, c, b}, [3]uint32{b, c, d})
		}
	}

	return m
}

func TestPreviewOfAnSTLStandsCentredOnTheBed(t *testing.T) {
	for name, data := range map[string][]byte{
		"ascii.stl":  []byte(asciiSTL(cubeTriangles([3]float32{100, 50, 7}))),
		"binary.stl": binarySTL("cube", cubeTriangles([3]float32{100, 50, 7})),
	} {
		meshes, err := ReadModel(writeTemp(t, name, data), name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		preview, raw, err := PreviewOf(meshes)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if preview.Simplified || preview.Total != 12 || len(preview.Triangles) != 36 || len(preview.Parts) != 1 {
			t.Fatalf("%s: %+v", name, preview)
		}

		lo, hi := extent(preview.Vertices)
		if lo[2] != 0 || math.Abs(lo[0]+hi[0]) > 0.01 || math.Abs(lo[1]+hi[1]) > 0.01 {
			t.Fatalf("%s: from %v to %v, not centred on z = 0", name, lo, hi)
		}

		if preview.Bounds != (Size{X: 10, Y: 10, Z: 10}) || len(raw) == 0 {
			t.Fatalf("%s: bounds %+v", name, preview.Bounds)
		}
	}
}

func TestPreviewOfAnOBJKeepsEachObjectAsAPart(t *testing.T) {
	obj := "o first\nv 0 0 0\nv 10 0 0\nv 0 10 0\nf 1 2 3\no second\nv 0 0 5\nv 10 0 5\nv 0 10 5\nf 4 5 6\n"

	meshes, err := ReadModel(writeTemp(t, "two.obj", []byte(obj)), "two.obj")
	if err != nil {
		t.Fatal(err)
	}

	preview, _, err := PreviewOf(meshes)
	if err != nil {
		t.Fatal(err)
	}

	if len(preview.Parts) != 2 || preview.Parts[0].Triangles != 1 || preview.Bounds.Z != 5 {
		t.Fatalf("got %+v", preview)
	}
}

func TestPreviewOfA3MF(t *testing.T) {
	profile, _ := ParseProfile(defaultProfile)

	projects, err := writeProjects([]Mesh{cubeMesh(t, "knob", 20, [3]float32{})}, profile, "test")
	if err != nil {
		t.Fatal(err)
	}

	meshes, err := ReadModel(writeTemp(t, "knob.3mf", projects[0]), "knob.3mf")
	if err != nil {
		t.Fatal(err)
	}

	preview, _, err := PreviewOf(meshes)
	if err != nil {
		t.Fatal(err)
	}

	if preview.Total != 12 || preview.Bounds.X != 20 {
		t.Fatalf("got %+v", preview)
	}
}

func TestPreviewSimplifiesALargeModelTheSameWayEachTime(t *testing.T) {
	sphere := sphereMesh("ball", 30, 160) // about 51 000 triangles

	first, raw, err := PreviewOf([]Mesh{sphere})
	if err != nil {
		t.Fatal(err)
	}

	if !first.Simplified || len(first.Triangles)/3 > PreviewTriangles || len(first.Triangles)/3 < PreviewTriangles/10 {
		t.Fatalf("kept %d of %d triangles", len(first.Triangles)/3, first.Total)
	}

	if len(raw) > PreviewBytes {
		t.Fatalf("the preview takes %d bytes", len(raw))
	}

	if math.Abs(first.Bounds.X-60) > 0.5 || math.Abs(first.Bounds.Z-60) > 0.5 {
		t.Fatalf("the simplified ball is %+v", first.Bounds)
	}

	second, _, _ := PreviewOf([]Mesh{sphere})
	if !reflect.DeepEqual(first, second) {
		t.Fatal("two previews of one model differ")
	}
}

func TestPreviewRefusesWhatItCannotShow(t *testing.T) {
	if _, err := ReadModel("enclosure.step", "enclosure.step"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("STEP: %v", err)
	}

	if _, _, err := PreviewOf([]Mesh{{Name: "empty"}}); !errors.Is(err, ErrBadModel) {
		t.Fatalf("empty: %v", err)
	}
}

func extent(vertices []float64) (lo, hi [3]float64) {
	lo = [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi = [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}

	for i, v := range vertices {
		lo[i%3] = math.Min(lo[i%3], v)
		hi[i%3] = math.Max(hi[i%3], v)
	}

	return lo, hi
}
