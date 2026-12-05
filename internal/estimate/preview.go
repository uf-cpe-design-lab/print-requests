package estimate

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"math"
)

// Preview is a model shaped for a browser to turn in 3D: few enough
// triangles to send and draw quickly, centred on the bed's middle, standing
// on z = 0, coordinates rounded to a hundredth of a millimetre.
type Preview struct {
	Vertices   []float64     `json:"vertices"`  // x, y, z in mm, z up
	Triangles  []uint32      `json:"triangles"` // three vertex indices a triangle
	Parts      []PreviewPart `json:"parts"`     // in order, how many triangles each part has
	Bounds     Size          `json:"bounds"`    // the model's size in mm
	Simplified bool          `json:"simplified"`
	Total      int           `json:"triangles_total"` // the triangles of the file itself
}

// PreviewPart is one part of a preview: one object of a 3MF or OBJ, or the
// whole of an STL.
type PreviewPart struct {
	Name      string `json:"name,omitempty"`
	Triangles int    `json:"triangles"`
}

// Size is a model's extent in millimetres.
type Size struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// Preview limits.
const (
	PreviewTriangles = 15000     // the most triangles a preview sends
	PreviewBytes     = 900 << 10 // the most bytes its JSON takes
)

// ReadModel reads the meshes of a model file: one for an STL, one an object
// for an OBJ or a 3MF. STEP, STP and AMF answer ErrUnsupported.
func ReadModel(path, name string) ([]Mesh, error) {
	switch extension(name) {
	case ".stl":
		mesh, err := ReadSTL(path, stem(name))
		if err != nil {
			return nil, err
		}

		return []Mesh{mesh}, nil
	case ".obj":
		return ReadOBJ(path, stem(name))
	case ".3mf":
		r, err := zip.OpenReader(path)
		if err != nil {
			return nil, fmt.Errorf("%w: %s is not a 3MF: %w", ErrBadModel, name, err)
		}

		defer func() { _ = r.Close() }() // read-only

		return readMeshes(&r.Reader, stem(name))
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupported, name)
	}
}

// PreviewOf shapes meshes into a preview of at most PreviewTriangles
// triangles whose JSON is at most PreviewBytes.
func PreviewOf(meshes []Mesh) (Preview, []byte, error) {
	total := 0
	for _, m := range meshes {
		total += len(m.Triangles)
	}

	if total == 0 {
		return Preview{}, nil, fmt.Errorf("%w: the model has no triangles", ErrBadModel)
	}

	for budget := PreviewTriangles; budget >= 500; budget = budget * 2 / 3 {
		preview := build(meshes, budget)
		preview.Total = total

		raw, err := json.Marshal(preview)
		if err != nil {
			return Preview{}, nil, fmt.Errorf("estimate: encode the preview: %w", err)
		}

		if len(raw) <= PreviewBytes {
			return preview, raw, nil
		}
	}

	return Preview{}, nil, fmt.Errorf("%w: the preview stays too large", ErrTooLarge)
}

// build merges the meshes, simplifies the ones over their share of the
// budget, and moves the whole onto the bed's middle.
func build(meshes []Mesh, budget int) Preview {
	all := emptyBounds()
	total := 0

	for _, m := range meshes {
		all.merge(meshBounds(m))
		total += len(m.Triangles)
	}

	cx, cy, z0 := (all.min[0]+all.max[0])/2, (all.min[1]+all.max[1])/2, all.min[2]
	out := Preview{
		Bounds: Size{X: round2(all.max[0] - all.min[0]), Y: round2(all.max[1] - all.min[1]), Z: round2(all.max[2] - all.min[2])},
	}

	for _, m := range meshes {
		share := len(m.Triangles)
		if total > budget {
			share = max(12, int(float64(budget)*float64(len(m.Triangles))/float64(total)))
		}

		vertices, triangles := m.Vertices, m.Triangles
		if len(triangles) > share {
			vertices, triangles = cluster(m, share)
			out.Simplified = true
		}

		base := uint32(len(out.Vertices) / 3)

		for _, v := range vertices {
			out.Vertices = append(out.Vertices, round2(float64(v[0])-cx), round2(float64(v[1])-cy), round2(float64(v[2])-z0))
		}

		for _, t := range triangles {
			out.Triangles = append(out.Triangles, t[0]+base, t[1]+base, t[2]+base)
		}

		out.Parts = append(out.Parts, PreviewPart{Name: m.Name, Triangles: len(triangles)})
	}

	return out
}

// cluster simplifies a mesh by snapping its vertices to a grid and merging
// the vertices of each cell into their average. It coarsens the grid until
// at most target triangles are left. The same mesh always gives the same
// answer: cells are numbered in the order their first vertex appears.
func cluster(m Mesh, target int) ([][3]float32, [][3]uint32) {
	box := meshBounds(m)
	size := [3]float64{box.max[0] - box.min[0], box.max[1] - box.min[1], box.max[2] - box.min[2]}
	longest := math.Max(size[0], math.Max(size[1], size[2]))

	if longest <= 0 {
		return m.Vertices, m.Triangles[:min(len(m.Triangles), target)]
	}

	// About target/2 vertices make about target triangles on a surface, and
	// a surface of n cells a side holds about 6·n² of them.
	cells := math.Max(4, math.Sqrt(float64(target)/12)*1.6)

	for {
		step := longest / cells
		ids := make(map[[3]int32]uint32, len(m.Vertices)/2)
		cellOf := make([]uint32, len(m.Vertices))

		var sums [][4]float64

		for i, v := range m.Vertices {
			key := [3]int32{
				int32((float64(v[0]) - box.min[0]) / step),
				int32((float64(v[1]) - box.min[1]) / step),
				int32((float64(v[2]) - box.min[2]) / step),
			}

			id, ok := ids[key]
			if !ok {
				id = uint32(len(sums))
				ids[key] = id
				sums = append(sums, [4]float64{})
			}

			cellOf[i] = id
			sums[id][0] += float64(v[0])
			sums[id][1] += float64(v[1])
			sums[id][2] += float64(v[2])
			sums[id][3]++
		}

		seen := make(map[[3]uint32]bool, target)

		var triangles [][3]uint32

		for _, t := range m.Triangles {
			a, b, c := cellOf[t[0]], cellOf[t[1]], cellOf[t[2]]
			if a == b || b == c || a == c {
				continue
			}

			key := sorted3(a, b, c)
			if seen[key] {
				continue
			}

			seen[key] = true
			triangles = append(triangles, [3]uint32{a, b, c})
		}

		if len(triangles) <= target || cells <= 4 {
			vertices := make([][3]float32, len(sums))
			for i, s := range sums {
				vertices[i] = [3]float32{float32(s[0] / s[3]), float32(s[1] / s[3]), float32(s[2] / s[3])}
			}

			return vertices, triangles
		}

		cells = math.Max(4, cells*math.Sqrt(float64(target)/float64(len(triangles)))*0.95)
	}
}

func sorted3(a, b, c uint32) [3]uint32 {
	if a > b {
		a, b = b, a
	}

	if b > c {
		b, c = c, b
	}

	if a > b {
		a, b = b, a
	}

	return [3]uint32{a, b, c}
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }
