package estimate

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// MaxTriangles bounds one model, so a hostile or huge file cannot take the
// module's memory. Two million triangles is a large, finely meshed part.
const MaxTriangles = 3_000_000

// ErrTooLarge reports a model with more triangles than MaxTriangles.
var ErrTooLarge = errors.New("estimate: the model has too many triangles")

// ErrTooBig reports a part larger than the printer's bed.
var ErrTooBig = errors.New("estimate: the part is larger than the bed")

// ErrBadModel reports a file that is not a model the package reads.
var ErrBadModel = errors.New("estimate: the file is not a model this module reads")

// Mesh is one object: shared vertices and the triangles that index them.
type Mesh struct {
	Name      string
	Vertices  [][3]float32
	Triangles [][3]uint32
}

// builder deduplicates vertices while triangles are added.
type builder struct {
	mesh  Mesh
	index map[[3]float32]uint32
	total *int // triangles of every mesh of the file, against MaxTriangles
}

func newBuilder(name string, total *int) *builder {
	return &builder{mesh: Mesh{Name: name}, index: map[[3]float32]uint32{}, total: total}
}

func (b *builder) vertex(v [3]float32) uint32 {
	// -0 and 0 are one point.
	for i := range v {
		if v[i] == 0 {
			v[i] = 0
		}
	}

	if at, ok := b.index[v]; ok {
		return at
	}

	at := uint32(len(b.mesh.Vertices)) //nolint:gosec // bounded by MaxTriangles*3
	b.index[v] = at
	b.mesh.Vertices = append(b.mesh.Vertices, v)

	return at
}

func (b *builder) triangle(a, c, d [3]float32) error {
	for _, v := range [][3]float32{a, c, d} {
		for _, x := range v {
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
				return fmt.Errorf("%w: a vertex is not a number", ErrBadModel)
			}
		}
	}

	i, j, k := b.vertex(a), b.vertex(c), b.vertex(d)
	if i == j || j == k || i == k {
		return nil // a degenerate triangle adds nothing to print
	}

	*b.total++
	if *b.total > MaxTriangles {
		return fmt.Errorf("%w: more than %d", ErrTooLarge, MaxTriangles)
	}

	b.mesh.Triangles = append(b.mesh.Triangles, [3]uint32{i, j, k})

	return nil
}

func (b *builder) done() Mesh {
	b.index = nil

	return b.mesh
}

// ReadSTL reads a binary or ASCII STL file into one mesh.
func ReadSTL(path, name string) (Mesh, error) {
	file, err := os.Open(path)
	if err != nil {
		return Mesh{}, fmt.Errorf("estimate: open the model: %w", err)
	}

	defer func() { _ = file.Close() }() // read-only

	info, err := file.Stat()
	if err != nil {
		return Mesh{}, fmt.Errorf("estimate: open the model: %w", err)
	}

	total := 0
	b := newBuilder(name, &total)
	reader := bufio.NewReaderSize(file, 1<<16)

	head, err := reader.Peek(84)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return Mesh{}, fmt.Errorf("estimate: read the model: %w", err)
	}

	// A binary STL may begin with "solid" too, so its size decides first.
	if len(head) == 84 {
		count := int64(binary.LittleEndian.Uint32(head[80:84]))
		if 84+50*count == info.Size() {
			return readBinarySTL(reader, count, b)
		}
	}

	if !bytes.HasPrefix(bytes.TrimLeft(head, " \t\r\n"), []byte("solid")) {
		return Mesh{}, fmt.Errorf("%w: it is neither a binary nor an ASCII STL", ErrBadModel)
	}

	return readASCIISTL(reader, b)
}

func readBinarySTL(reader io.Reader, count int64, b *builder) (Mesh, error) {
	if count > MaxTriangles {
		return Mesh{}, fmt.Errorf("%w: the file holds %d", ErrTooLarge, count)
	}

	if _, err := io.CopyN(io.Discard, reader, 84); err != nil {
		return Mesh{}, fmt.Errorf("estimate: read the model: %w", err)
	}

	var record [50]byte

	for range count {
		if _, err := io.ReadFull(reader, record[:]); err != nil {
			return Mesh{}, fmt.Errorf("%w: the file ends early", ErrBadModel)
		}

		var v [3][3]float32

		for corner := range 3 {
			for axis := range 3 {
				at := 12 + corner*12 + axis*4
				v[corner][axis] = math.Float32frombits(binary.LittleEndian.Uint32(record[at : at+4]))
			}
		}

		if err := b.triangle(v[0], v[1], v[2]); err != nil {
			return Mesh{}, err
		}
	}

	return b.done(), nil
}

func readASCIISTL(reader io.Reader, b *builder) (Mesh, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 1<<16), 1<<20)

	var corners [][3]float32

	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}

		switch strings.ToLower(fields[0]) {
		case "vertex":
			if len(fields) < 4 {
				return Mesh{}, fmt.Errorf("%w: a vertex line has fewer than three numbers", ErrBadModel)
			}

			v, err := parseVector(fields[1:4])
			if err != nil {
				return Mesh{}, err
			}

			corners = append(corners, v)
		case "endloop":
			// A facet is a triangle; a polygon a few writers emit is fanned.
			for i := 1; i+1 < len(corners); i++ {
				if err := b.triangle(corners[0], corners[i], corners[i+1]); err != nil {
					return Mesh{}, err
				}
			}

			corners = corners[:0]
		}
	}

	if err := scanner.Err(); err != nil {
		return Mesh{}, fmt.Errorf("%w: %w", ErrBadModel, err)
	}

	mesh := b.done()
	if len(mesh.Triangles) == 0 {
		return Mesh{}, fmt.Errorf("%w: the STL holds no triangles", ErrBadModel)
	}

	return mesh, nil
}

func parseVector(fields []string) ([3]float32, error) {
	var v [3]float32

	for i := range 3 {
		x, err := strconv.ParseFloat(fields[i], 32)
		if err != nil {
			return v, fmt.Errorf("%w: %q is not a number", ErrBadModel, fields[i])
		}

		v[i] = float32(x)
	}

	return v, nil
}

// ReadOBJ reads a Wavefront OBJ file. Each "o" statement starts an object;
// a file without one is one object. Polygons are fanned into triangles.
func ReadOBJ(path, name string) ([]Mesh, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("estimate: open the model: %w", err)
	}

	defer func() { _ = file.Close() }() // read-only

	total := 0
	current := newBuilder(name, &total)

	var (
		meshes   []Mesh
		vertices [][3]float32
	)

	finish := func() {
		if mesh := current.done(); len(mesh.Triangles) > 0 {
			meshes = append(meshes, mesh)
		}
	}

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 1<<16), 1<<20)

	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}

		switch fields[0] {
		case "v":
			if len(fields) < 4 {
				return nil, fmt.Errorf("%w: a vertex line has fewer than three numbers", ErrBadModel)
			}

			v, err := parseVector(fields[1:4])
			if err != nil {
				return nil, err
			}

			if len(vertices) >= MaxTriangles*3 {
				return nil, fmt.Errorf("%w: too many vertices", ErrTooLarge)
			}

			vertices = append(vertices, v)
		case "o":
			finish()

			objectName := name
			if len(fields) > 1 {
				objectName = strings.Join(fields[1:], " ")
			}

			current = newBuilder(objectName, &total)
		case "f":
			if len(fields) < 4 {
				continue
			}

			corners := make([][3]float32, 0, len(fields)-1)

			for _, field := range fields[1:] {
				at, err := objIndex(field, len(vertices))
				if err != nil {
					return nil, err
				}

				corners = append(corners, vertices[at])
			}

			for i := 1; i+1 < len(corners); i++ {
				if err := current.triangle(corners[0], corners[i], corners[i+1]); err != nil {
					return nil, err
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadModel, err)
	}

	finish()

	if len(meshes) == 0 {
		return nil, fmt.Errorf("%w: the OBJ holds no faces", ErrBadModel)
	}

	return meshes, nil
}

// objIndex reads the vertex of one face corner, such as "3", "3/1" or
// "-1//2", as an index from 0.
func objIndex(field string, count int) (int, error) {
	text, _, _ := strings.Cut(field, "/")

	n, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("%w: %q is not a vertex index", ErrBadModel, field)
	}

	switch {
	case n > 0 && n <= count:
		return n - 1, nil
	case n < 0 && -n <= count:
		return count + n, nil
	default:
		return 0, fmt.Errorf("%w: the vertex %d is not in the file", ErrBadModel, n)
	}
}

// bounds is an axis-aligned box.
type bounds struct {
	min, max [3]float64
	empty    bool
}

func emptyBounds() bounds {
	return bounds{
		min:   [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)},
		max:   [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)},
		empty: true,
	}
}

func (b *bounds) add(v [3]float32) {
	b.empty = false

	for i := range 3 {
		b.min[i] = math.Min(b.min[i], float64(v[i]))
		b.max[i] = math.Max(b.max[i], float64(v[i]))
	}
}

func (b *bounds) merge(o bounds) {
	if o.empty {
		return
	}

	b.empty = false

	for i := range 3 {
		b.min[i] = math.Min(b.min[i], o.min[i])
		b.max[i] = math.Max(b.max[i], o.max[i])
	}
}

func meshBounds(m Mesh) bounds {
	b := emptyBounds()

	for _, v := range m.Vertices {
		b.add(v)
	}

	return b
}
