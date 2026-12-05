package estimate

import (
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cubeTriangles is a 10 mm cube from (0,0,0), twelve triangles over eight
// corners.
func cubeTriangles(offset [3]float32) [][3][3]float32 {
	c := func(x, y, z float32) [3]float32 {
		return [3]float32{x*10 + offset[0], y*10 + offset[1], z*10 + offset[2]}
	}

	quads := [][4][3]float32{
		{c(0, 0, 0), c(1, 0, 0), c(1, 1, 0), c(0, 1, 0)},
		{c(0, 0, 1), c(1, 0, 1), c(1, 1, 1), c(0, 1, 1)},
		{c(0, 0, 0), c(1, 0, 0), c(1, 0, 1), c(0, 0, 1)},
		{c(0, 1, 0), c(1, 1, 0), c(1, 1, 1), c(0, 1, 1)},
		{c(0, 0, 0), c(0, 1, 0), c(0, 1, 1), c(0, 0, 1)},
		{c(1, 0, 0), c(1, 1, 0), c(1, 1, 1), c(1, 0, 1)},
	}

	var out [][3][3]float32
	for _, q := range quads {
		out = append(out, [3][3]float32{q[0], q[1], q[2]}, [3][3]float32{q[0], q[2], q[3]})
	}

	return out
}

func binarySTL(header string, tris [][3][3]float32) []byte {
	data := make([]byte, 84+50*len(tris))
	copy(data, header)
	binary.LittleEndian.PutUint32(data[80:], uint32(len(tris))) //nolint:gosec // test sizes

	for i, t := range tris {
		at := 84 + 50*i + 12

		for _, v := range t {
			for _, x := range v {
				binary.LittleEndian.PutUint32(data[at:], math.Float32bits(x))
				at += 4
			}
		}
	}

	return data
}

func asciiSTL(tris [][3][3]float32) string {
	var b strings.Builder

	b.WriteString("solid cube\n")

	for _, t := range tris {
		b.WriteString(" facet normal 0 0 0\n  outer loop\n")

		for _, v := range t {
			b.WriteString("   vertex ")
			b.WriteString(formatNumber(float64(v[0])) + " " + formatNumber(float64(v[1])) + " " + formatNumber(float64(v[2])))
			b.WriteString("\n")
		}

		b.WriteString("  endloop\n endfacet\n")
	}

	b.WriteString("endsolid cube\n")

	return b.String()
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestReadSTL(t *testing.T) {
	tris := cubeTriangles([3]float32{})

	cases := map[string][]byte{
		"binary":                 binarySTL("binary cube", tris),
		"binary that says solid": binarySTL("solid but binary", tris),
		"ascii":                  []byte(asciiSTL(tris)),
	}

	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			mesh, err := ReadSTL(writeTemp(t, "cube.stl", data), "cube")
			if err != nil {
				t.Fatal(err)
			}

			if len(mesh.Vertices) != 8 || len(mesh.Triangles) != 12 {
				t.Fatalf("got %d vertices and %d triangles, want 8 and 12", len(mesh.Vertices), len(mesh.Triangles))
			}

			if mesh.Name != "cube" {
				t.Fatalf("name %q", mesh.Name)
			}
		})
	}
}

func TestReadSTLRefuses(t *testing.T) {
	tris := cubeTriangles([3]float32{})
	truncated := binarySTL("x", tris)
	truncated = truncated[:len(truncated)-10]

	nan := cubeTriangles([3]float32{})
	nan[0][0][0] = float32(math.NaN())

	cases := map[string][]byte{
		"not a model":      []byte("hello, this is not a model at all, just some text that goes on for a while......."),
		"truncated binary": truncated,
		"not a number":     binarySTL("x", nan),
		"empty ascii":      []byte("solid nothing\nendsolid nothing\n"),
	}

	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadSTL(writeTemp(t, "bad.stl", data), "bad"); !errors.Is(err, ErrBadModel) {
				t.Fatalf("got %v, want ErrBadModel", err)
			}
		})
	}
}

func TestReadSTLDropsDegenerate(t *testing.T) {
	tris := append(cubeTriangles([3]float32{}), [3][3]float32{{1, 1, 1}, {1, 1, 1}, {2, 2, 2}})

	mesh, err := ReadSTL(writeTemp(t, "cube.stl", binarySTL("x", tris)), "cube")
	if err != nil {
		t.Fatal(err)
	}

	if len(mesh.Triangles) != 12 {
		t.Fatalf("got %d triangles, want the degenerate one dropped", len(mesh.Triangles))
	}
}

func TestReadOBJ(t *testing.T) {
	obj := `# two objects
o first
v 0 0 0
v 10 0 0
v 10 10 0
v 0 10 0
f 1 2 3 4
o second
v 0 0 5
v 10 0 5
v 10 10 5
f -3/1/1 -2/2/2 -1/3/3
`

	meshes, err := ReadOBJ(writeTemp(t, "two.obj", []byte(obj)), "two")
	if err != nil {
		t.Fatal(err)
	}

	if len(meshes) != 2 {
		t.Fatalf("got %d objects, want 2", len(meshes))
	}

	if meshes[0].Name != "first" || len(meshes[0].Triangles) != 2 || len(meshes[0].Vertices) != 4 {
		t.Fatalf("first: %+v", meshes[0])
	}

	if meshes[1].Name != "second" || len(meshes[1].Triangles) != 1 || meshes[1].Vertices[0][2] != 5 {
		t.Fatalf("second: %+v", meshes[1])
	}
}

func TestReadOBJRefuses(t *testing.T) {
	for name, obj := range map[string]string{
		"no faces":     "v 0 0 0\nv 1 0 0\nv 1 1 0\n",
		"bad index":    "v 0 0 0\nv 1 0 0\nv 1 1 0\nf 1 2 9\n",
		"bad vertex":   "v 0 zero 0\n",
		"short vertex": "v 0 0\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadOBJ(writeTemp(t, "bad.obj", []byte(obj)), "bad"); !errors.Is(err, ErrBadModel) {
				t.Fatalf("got %v, want ErrBadModel", err)
			}
		})
	}
}
