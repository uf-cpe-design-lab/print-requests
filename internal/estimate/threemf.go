package estimate

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// The entries of a 3MF this package reads or writes.
const (
	contentTypesEntry = "[Content_Types].xml"
	relsEntry         = "_rels/.rels"
	modelEntry        = "3D/3dmodel.model"
	ps2ConfigEntry    = "Metadata/Slic3r_PE.config"
	ps2ModelEntry     = "Metadata/Slic3r_PE_model.config"
	ps3ProjectEntry   = "Metadata/PrusaSlicer3_project.json"
	modelType         = "http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"
	coreNamespace     = "http://schemas.microsoft.com/3dmanufacturing/core/2015/02"
	slic3rpeNamespace = "http://schemas.slic3r.org/3mf/2017/06"
)

const contentTypes = `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
	`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
	`<Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/>` +
	`<Default Extension="config" ContentType="text/plain"/>` +
	`<Default Extension="png" ContentType="image/png"/>` +
	`</Types>`

const rootRels = `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Target="/3D/3dmodel.model" Id="rel-1" Type="` + modelType + `"/>` +
	`</Relationships>`

// writeProjects writes meshes as 3MF projects for PrusaSlicer, one per bed,
// with the profile as their configuration. Each mesh stands on the bed at
// Z = 0.
//
// Meshes that fit on the bed together keep their places relative to one
// another, centred on the bed: a requester's own arrangement is kept. Meshes
// that do not are packed in rows, a mesh turned a quarter when only that fits,
// over as many beds as they need. A mesh larger than the bed is refused.
func writeProjects(meshes []Mesh, profile Profile, application string) ([][]byte, error) {
	beds, err := layout(meshes, profile)
	if err != nil {
		return nil, err
	}

	projects := make([][]byte, 0, len(beds))

	for _, bed := range beds {
		var out bytes.Buffer

		z := zip.NewWriter(&out)

		if err := writeEntry(z, contentTypesEntry, []byte(contentTypes)); err != nil {
			return nil, err
		}

		if err := writeEntry(z, relsEntry, []byte(rootRels)); err != nil {
			return nil, err
		}

		model, err := z.Create(modelEntry)
		if err != nil {
			return nil, fmt.Errorf("estimate: write the project: %w", err)
		}

		if err = writeModel(model, meshes, bed, application); err != nil {
			return nil, err
		}

		if err = writeEntry(z, ps2ConfigEntry, profile.ThreeMFConfig(application)); err != nil {
			return nil, err
		}

		if err = z.Close(); err != nil {
			return nil, fmt.Errorf("estimate: write the project: %w", err)
		}

		projects = append(projects, out.Bytes())
	}

	return projects, nil
}

// placed is one mesh on a bed: turned a quarter or not, then moved.
type placed struct {
	mesh       int
	turned     bool
	dx, dy, dz float64
}

// The room kept around objects when they are packed, and from the bed's edge.
const (
	packGap   = 5.0
	packInset = 3.0
	// bedSlack lets a part as large as the bed itself stand on it alone, as
	// PrusaSlicer does for a part touching the edges.
	bedSlack = 0.5
)

// layout places the meshes on one or more beds, keeping a requester's own
// arrangement when it fits.
func layout(meshes []Mesh, profile Profile) ([][]placed, error) {
	return arrange(meshes, profile, true)
}

// arrange places the meshes on one or more beds. together keeps meshes that
// fit on the bed as one group in the places they have; otherwise every mesh
// is packed on its own.
func arrange(meshes []Mesh, profile Profile, together bool) ([][]placed, error) {
	if len(meshes) == 0 {
		return nil, fmt.Errorf("%w: nothing to print", ErrBadModel)
	}

	bed := profile.bedBox()
	width := bed.max[0] - bed.min[0] - 2*packInset
	depth := bed.max[1] - bed.min[1] - 2*packInset

	all := emptyBounds()
	boxes := make([]bounds, len(meshes))

	for i, mesh := range meshes {
		boxes[i] = meshBounds(mesh)
		all.merge(boxes[i])
	}

	// Together, as the requester placed them.
	if together && all.max[0]-all.min[0] <= width && all.max[1]-all.min[1] <= depth {
		cx, cy := (bed.min[0]+bed.max[0])/2, (bed.min[1]+bed.max[1])/2
		dx := cx - (all.min[0]+all.max[0])/2
		dy := cy - (all.min[1]+all.max[1])/2
		one := make([]placed, len(meshes))

		for i := range meshes {
			one[i] = placed{mesh: i, dx: dx, dy: dy, dz: -boxes[i].min[2]}
		}

		return [][]placed{one}, nil
	}

	// Packed in rows, the deepest first.
	type piece struct {
		mesh   int
		w, d   float64
		turned bool
	}

	pieces := make([]piece, 0, len(meshes))

	var alone [][]placed // parts that fill a bed on their own, without the margin

	fullW, fullD := bed.max[0]-bed.min[0]+bedSlack, bed.max[1]-bed.min[1]+bedSlack

	for i, box := range boxes {
		w, d := box.max[0]-box.min[0], box.max[1]-box.min[1]

		switch {
		case w <= width && d <= depth:
			pieces = append(pieces, piece{mesh: i, w: w, d: d})
		case d <= width && w <= depth:
			pieces = append(pieces, piece{mesh: i, w: d, d: w, turned: true})
		case w <= fullW && d <= fullD:
			alone = append(alone, []placed{centred(i, box, bed, false)})
		case d <= fullW && w <= fullD:
			alone = append(alone, []placed{centred(i, box, bed, true)})
		default:
			return nil, fmt.Errorf("%w: %s is %.0f × %.0f mm and the bed is %.0f × %.0f mm", ErrTooBig,
				meshes[i].Name, w, d, bed.max[0]-bed.min[0], bed.max[1]-bed.min[1])
		}
	}

	if len(pieces) == 0 {
		return alone, nil
	}

	sortStable(pieces, func(a, b piece) bool { return a.d > b.d })

	var (
		beds        [][]placed
		current     []placed
		x, y, shelf float64
	)

	for _, p := range pieces {
		if x > 0 && x+p.w > width {
			x, y, shelf = 0, y+shelf+packGap, 0
		}

		if y > 0 && y+p.d > depth {
			beds = append(beds, current)
			current, x, y, shelf = nil, 0, 0, 0
		}

		box := boxes[p.mesh]
		minX, minY := box.min[0], box.min[1]

		if p.turned {
			// A quarter turn maps (x, y) to (-y, x).
			minX, minY = -box.max[1], box.min[0]
		}

		current = append(current, placed{
			mesh: p.mesh, turned: p.turned,
			dx: bed.min[0] + packInset + x - minX,
			dy: bed.min[1] + packInset + y - minY,
			dz: -box.min[2],
		})

		x += p.w + packGap
		shelf = max(shelf, p.d)
	}

	return append(append(beds, current), alone...), nil
}

// centred places one part in the middle of the bed, turned a quarter when it
// fits only that way.
func centred(mesh int, box bounds, bed bounds, turned bool) placed {
	cx, cy := (bed.min[0]+bed.max[0])/2, (bed.min[1]+bed.max[1])/2
	midX, midY := (box.min[0]+box.max[0])/2, (box.min[1]+box.max[1])/2

	if turned {
		// A quarter turn maps (x, y) to (-y, x).
		midX, midY = -midY, midX
	}

	return placed{mesh: mesh, turned: turned, dx: cx - midX, dy: cy - midY, dz: -box.min[2]}
}

func sortStable[T any](items []T, less func(a, b T) bool) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && less(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func writeEntry(z *zip.Writer, name string, data []byte) error {
	w, err := z.Create(name)
	if err == nil {
		_, err = w.Write(data)
	}

	if err != nil {
		return fmt.Errorf("estimate: write %s: %w", name, err)
	}

	return nil
}

// writeModel streams the 3D/3dmodel.model of one bed, so a large mesh is
// never held twice.
func writeModel(w io.Writer, meshes []Mesh, bed []placed, application string) error {
	return writeModelAs(w, meshes, bed, application, false)
}

// writeModelAs is writeModel; prusa marks the model as PrusaSlicer's own
// project format, version 1, which reads Metadata/Slic3r_PE_model.config.
func writeModelAs(w io.Writer, meshes []Mesh, bed []placed, application string, prusa bool) error {
	buf := make([]byte, 0, 256)
	out := &errWriter{w: w}

	out.str(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")

	if prusa {
		out.str(`<model unit="millimeter" xml:lang="en-US" xmlns="` + coreNamespace + `" xmlns:slic3rpe="` + slic3rpeNamespace + `">` + "\n")
		out.str(` <metadata name="slic3rpe:Version3mf">1</metadata>` + "\n")
	} else {
		out.str(`<model unit="millimeter" xml:lang="en-US" xmlns="` + coreNamespace + `">` + "\n")
	}

	out.str(` <metadata name="Application">` + escape(application) + "</metadata>\n")
	out.str(" <resources>\n")

	for i, p := range bed {
		mesh := meshes[p.mesh]
		out.str(`  <object id="` + strconv.Itoa(i+1) + `" type="model" name="` + escape(mesh.Name) + `">` + "\n")
		out.str("   <mesh>\n    <vertices>\n")

		for _, v := range mesh.Vertices {
			buf = append(buf[:0], `     <vertex x="`...)
			buf = strconv.AppendFloat(buf, float64(v[0]), 'g', -1, 32)
			buf = append(buf, `" y="`...)
			buf = strconv.AppendFloat(buf, float64(v[1]), 'g', -1, 32)
			buf = append(buf, `" z="`...)
			buf = strconv.AppendFloat(buf, float64(v[2]), 'g', -1, 32)
			buf = append(buf, "\"/>\n"...)
			out.write(buf)
		}

		out.str("    </vertices>\n    <triangles>\n")

		for _, t := range mesh.Triangles {
			buf = append(buf[:0], `     <triangle v1="`...)
			buf = strconv.AppendUint(buf, uint64(t[0]), 10)
			buf = append(buf, `" v2="`...)
			buf = strconv.AppendUint(buf, uint64(t[1]), 10)
			buf = append(buf, `" v3="`...)
			buf = strconv.AppendUint(buf, uint64(t[2]), 10)
			buf = append(buf, "\"/>\n"...)
			out.write(buf)
		}

		out.str("    </triangles>\n   </mesh>\n  </object>\n")
	}

	out.str(" </resources>\n <build>\n")

	for i, p := range bed {
		out.str(`  <item objectid="` + strconv.Itoa(i+1) + `" transform="` + placement(p) + `" printable="1"/>` + "\n")
	}

	out.str(" </build>\n</model>\n")

	if out.err != nil {
		return fmt.Errorf("estimate: write the model: %w", out.err)
	}

	return nil
}

// placement is the 3MF transform of one placed mesh: the 3x3 rotation, a
// quarter turn about Z or none, then the offset, row by row.
func placement(p placed) string {
	rotation := "1 0 0 0 1 0 0 0 1 "
	if p.turned {
		rotation = "0 1 0 -1 0 0 0 0 1 "
	}

	return rotation + formatNumber(round6(p.dx)) + " " + formatNumber(round6(p.dy)) + " " + formatNumber(round6(p.dz))
}

func round6(x float64) float64 {
	const scale = 1e6

	r := float64(int64(x*scale+copySign(0.5, x))) / scale
	if r == 0 {
		return 0
	}

	return r
}

func copySign(m, x float64) float64 {
	if x < 0 {
		return -m
	}

	return m
}

func escape(text string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(text))

	return b.String()
}

type errWriter struct {
	w   io.Writer
	err error
}

func (e *errWriter) write(p []byte) {
	if e.err == nil {
		_, e.err = e.w.Write(p)
	}
}

func (e *errWriter) str(s string) { e.write([]byte(s)) }

// isPrusaSlicer2 reports a project PrusaSlicer 2 saved: it carries the
// PrusaSlicer 2 configuration and not the PrusaSlicer 3 project file. Such a
// project keeps its modifiers, painted supports and per-object settings, so
// it is re-profiled in place rather than rebuilt from its meshes.
func isPrusaSlicer2(r *zip.Reader) bool {
	return entry(r, ps2ConfigEntry) != nil && entry(r, ps3ProjectEntry) == nil
}

func entry(r *zip.Reader, name string) *zip.File {
	for _, f := range r.File {
		if strings.EqualFold(strings.TrimPrefix(f.Name, "/"), name) {
			return f
		}
	}

	return nil
}

// reprofile copies a PrusaSlicer 2 project with the profile in place of its
// configuration.
//
// Metadata/Slic3r_PE_model.config is kept: it says which triangles of an
// object are a modifier, a support blocker or an enforcer, and without it
// PrusaSlicer would print every one of them as a solid part. Only the
// object-level settings it holds for the keys this part's settings override
// are dropped, so the request's layer height, infill and supports win over
// what the requester saved; a modifier's own settings stay.
func reprofile(w io.Writer, r *zip.Reader, profile Profile, s Settings, application string) error {
	z := zip.NewWriter(w)
	drop := overridden(s)
	wrote := false

	for _, f := range r.File {
		name := strings.TrimPrefix(f.Name, "/")

		switch {
		case strings.EqualFold(name, ps2ConfigEntry):
			if err := writeEntry(z, f.Name, profile.ThreeMFConfig(application)); err != nil {
				return err
			}

			wrote = true
		case strings.EqualFold(name, ps2ModelEntry) && len(drop) > 0:
			data, err := readEntry(f, 64<<20)
			if err != nil {
				return err
			}

			if err = writeEntry(z, f.Name, stripObjectSettings(data, drop)); err != nil {
				return err
			}
		default:
			if err := z.Copy(f); err != nil {
				return fmt.Errorf("estimate: copy %s: %w", f.Name, err)
			}
		}
	}

	if !wrote {
		if err := writeEntry(z, ps2ConfigEntry, profile.ThreeMFConfig(application)); err != nil {
			return err
		}
	}

	if err := z.Close(); err != nil {
		return fmt.Errorf("estimate: write the project: %w", err)
	}

	return nil
}

var objectSetting = regexp.MustCompile(`[ \t]*<metadata\s+type="object"\s+key="([a-z0-9_]+)"[^>]*/>[ \t]*\r?\n?`)

// stripObjectSettings drops the object-level settings of the keys in drop
// from a Slic3r_PE_model.config.
func stripObjectSettings(data []byte, drop map[string]bool) []byte {
	return objectSetting.ReplaceAllFunc(data, func(match []byte) []byte {
		key := objectSetting.FindSubmatch(match)[1]
		if drop[string(key)] {
			return nil
		}

		return match
	})
}

func readEntry(f *zip.File, limit int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) { //nolint:gosec // limit is positive
		return nil, fmt.Errorf("%w: %s is too large", ErrTooLarge, f.Name)
	}

	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrBadModel, f.Name, err)
	}

	defer func() { _ = rc.Close() }() // read-only

	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrBadModel, f.Name, err)
	}

	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: %s is too large", ErrTooLarge, f.Name)
	}

	return data, nil
}

// matrix is a 3MF transform: x' = x*m[0] + y*m[3] + z*m[6] + m[9], and so on.
type matrix [12]float64

var identity = matrix{1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0}

func parseMatrix(text string) (matrix, error) {
	if strings.TrimSpace(text) == "" {
		return identity, nil
	}

	fields := strings.Fields(text)
	if len(fields) != 12 {
		return matrix{}, fmt.Errorf("%w: a transform has %d numbers, not 12", ErrBadModel, len(fields))
	}

	var m matrix

	for i, field := range fields {
		x, err := strconv.ParseFloat(field, 64)
		if err != nil {
			return matrix{}, fmt.Errorf("%w: %q in a transform is not a number", ErrBadModel, field)
		}

		m[i] = x
	}

	return m, nil
}

func (m matrix) apply(v [3]float32) [3]float32 {
	x, y, z := float64(v[0]), float64(v[1]), float64(v[2])

	return [3]float32{
		float32(x*m[0] + y*m[3] + z*m[6] + m[9]),
		float32(x*m[1] + y*m[4] + z*m[7] + m[10]),
		float32(x*m[2] + y*m[5] + z*m[8] + m[11]),
	}
}

// then is the transform that applies m, then o.
func (m matrix) then(o matrix) matrix {
	var out matrix

	for row := range 4 {
		for col := range 3 {
			sum := 0.0

			for k := range 3 {
				sum += m[row*3+k] * o[k*3+col]
			}

			if row == 3 {
				sum += o[9+col]
			}

			out[row*3+col] = sum
		}
	}

	return out
}

// modelObject is one object of a 3MF model part: a mesh, or components.
type modelObject struct {
	name       string
	mesh       *Mesh
	components []component
}

type component struct {
	objectID  string
	transform matrix
	path      string // the model part, empty for the same part
}

type modelPart struct {
	objects map[string]*modelObject
	items   []component
}

// maxParts bounds the model parts one project may reference.
const maxParts = 64

// readMeshes flattens a 3MF from any program into one mesh per build item,
// in the coordinates of the build. Components, also in other model parts
// (the production extension other slicers write), are followed.
func readMeshes(r *zip.Reader, name string) ([]Mesh, error) {
	root := rootModel(r)
	parts := map[string]*modelPart{}
	total := 0

	var load func(at string) (*modelPart, error)

	load = func(at string) (*modelPart, error) {
		at = strings.TrimPrefix(at, "/")
		if part, ok := parts[at]; ok {
			return part, nil
		}

		if len(parts) >= maxParts {
			return nil, fmt.Errorf("%w: the project references more than %d model parts", ErrTooLarge, maxParts)
		}

		f := entry(r, at)
		if f == nil {
			return nil, fmt.Errorf("%w: the project has no model part %s", ErrBadModel, at)
		}

		part, err := parseModelPart(f, &total)
		if err != nil {
			return nil, err
		}

		parts[at] = part

		return part, nil
	}

	top, err := load(root)
	if err != nil {
		return nil, err
	}

	var meshes []Mesh

	// Instanced components can repeat a mesh, so the flattened triangles are
	// bounded again, apart from those the parts held.
	flat := 0

	for i, item := range top.items {
		b := newBuilder(name, &flat)

		label, err := flatten(load, root, item, identity, b, 0)
		if err != nil {
			return nil, err
		}

		mesh := b.done()
		if len(mesh.Triangles) == 0 {
			continue
		}

		mesh.Name = label
		if mesh.Name == "" {
			mesh.Name = name + " " + strconv.Itoa(i+1)
		}

		meshes = append(meshes, mesh)
	}

	if len(meshes) == 0 {
		return nil, fmt.Errorf("%w: the project holds nothing to print", ErrBadModel)
	}

	return meshes, nil
}

// maxDepth bounds how deep components nest, so a cycle ends.
const maxDepth = 8

func flatten(
	load func(string) (*modelPart, error), at string, ref component, outer matrix, b *builder, depth int,
) (string, error) {
	if depth > maxDepth {
		return "", fmt.Errorf("%w: components nest deeper than %d", ErrBadModel, maxDepth)
	}

	if ref.path != "" {
		at = strings.TrimPrefix(ref.path, "/")
	}

	part, err := load(at)
	if err != nil {
		return "", err
	}

	object, ok := part.objects[ref.objectID]
	if !ok {
		return "", fmt.Errorf("%w: the object %s is not in %s", ErrBadModel, ref.objectID, at)
	}

	m := ref.transform.then(outer)

	if object.mesh != nil {
		vs := object.mesh.Vertices

		for _, t := range object.mesh.Triangles {
			if int(t[0]) >= len(vs) || int(t[1]) >= len(vs) || int(t[2]) >= len(vs) {
				return "", fmt.Errorf("%w: a triangle names a vertex the mesh lacks", ErrBadModel)
			}

			if err := b.triangle(m.apply(vs[t[0]]), m.apply(vs[t[1]]), m.apply(vs[t[2]])); err != nil {
				return "", err
			}
		}
	}

	// An object that only groups components takes the name of its first
	// named part, as other slicers name the mesh and not the group.
	label := object.name

	for _, child := range object.components {
		name, err := flatten(load, at, child, m, b, depth+1)
		if err != nil {
			return "", err
		}

		if label == "" {
			label = name
		}
	}

	return label, nil
}

// rootModel is the model part _rels/.rels names, or the usual one.
func rootModel(r *zip.Reader) string {
	f := entry(r, relsEntry)
	if f == nil {
		return modelEntry
	}

	data, err := readEntry(f, 1<<20)
	if err != nil {
		return modelEntry
	}

	var rels struct {
		Items []struct {
			Target string `xml:"Target,attr"`
			Type   string `xml:"Type,attr"`
		} `xml:"Relationship"`
	}

	if xml.Unmarshal(data, &rels) != nil {
		return modelEntry
	}

	for _, rel := range rels.Items {
		if rel.Type == modelType && rel.Target != "" {
			return path.Clean(strings.TrimPrefix(rel.Target, "/"))
		}
	}

	return modelEntry
}

// parseModelPart reads the objects and the build of one model part as a
// stream of tokens, so a large mesh is read once.
func parseModelPart(f *zip.File, total *int) (*modelPart, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrBadModel, f.Name, err)
	}

	defer func() { _ = rc.Close() }() // read-only

	part := &modelPart{objects: map[string]*modelObject{}}
	decoder := xml.NewDecoder(io.LimitReader(rc, 2<<30))

	var (
		object *modelObject
		id     string
		mesh   *Mesh
	)

	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrBadModel, f.Name, err)
		}

		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "object":
				id = attr(t, "id")
				object = &modelObject{name: attr(t, "name")}
				part.objects[id] = object
			case "mesh":
				if object != nil {
					mesh = &Mesh{}
					object.mesh = mesh
				}
			case "vertex":
				if mesh == nil {
					continue
				}

				v, err := parseVector([]string{attr(t, "x"), attr(t, "y"), attr(t, "z")})
				if err != nil {
					return nil, err
				}

				if len(mesh.Vertices) >= MaxTriangles*3 {
					return nil, fmt.Errorf("%w: too many vertices", ErrTooLarge)
				}

				mesh.Vertices = append(mesh.Vertices, v)
			case "triangle":
				if mesh == nil {
					continue
				}

				var tri [3]uint32

				for i, key := range []string{"v1", "v2", "v3"} {
					n, err := strconv.ParseUint(attr(t, key), 10, 32)
					if err != nil {
						return nil, fmt.Errorf("%w: a triangle's %s is not an index", ErrBadModel, key)
					}

					tri[i] = uint32(n)
				}

				*total++
				if *total > MaxTriangles {
					return nil, fmt.Errorf("%w: more than %d", ErrTooLarge, MaxTriangles)
				}

				mesh.Triangles = append(mesh.Triangles, tri)
			case "component", "item":
				m, err := parseMatrix(attr(t, "transform"))
				if err != nil {
					return nil, err
				}

				ref := component{objectID: attr(t, "objectid"), transform: m, path: attr(t, "path")}

				if t.Name.Local == "item" {
					if attr(t, "printable") != "0" {
						part.items = append(part.items, ref)
					}
				} else if object != nil {
					object.components = append(object.components, ref)
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "object":
				object, mesh = nil, nil
			case "mesh":
				mesh = nil
			}
		}
	}

	return part, nil
}

// attr reads an attribute by its local name, whatever its namespace, so the
// production extension's p:path reads as path.
func attr(e xml.StartElement, local string) string {
	for _, a := range e.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}

	return ""
}

// project is one 3MF the slicer is given. probeBeds says it is a
// PrusaSlicer 2 project whose other beds, if it has any, are sliced too.
type project struct {
	data      []byte
	probeBeds bool
}

// projectsOf builds the projects the slicer is given for one model, with
// the profile applied to its settings.
func projectsOf(in Input, profile Profile, application string) ([]project, error) {
	applied := profile.Apply(in.Settings)

	var meshes []Mesh

	switch extension(in.Name) {
	case ".stl":
		mesh, err := ReadSTL(in.Path, stem(in.Name))
		if err != nil {
			return nil, err
		}

		meshes = []Mesh{mesh}
	case ".obj":
		read, err := ReadOBJ(in.Path, stem(in.Name))
		if err != nil {
			return nil, err
		}

		meshes = read
	case ".3mf":
		r, err := zip.OpenReader(in.Path)
		if err != nil {
			return nil, fmt.Errorf("%w: %s is not a 3MF: %w", ErrBadModel, in.Name, err)
		}

		defer func() { _ = r.Close() }() // read-only

		if isPrusaSlicer2(&r.Reader) {
			var out bytes.Buffer
			if err := reprofile(&out, &r.Reader, applied, in.Settings, application); err != nil {
				return nil, err
			}

			return []project{{data: out.Bytes(), probeBeds: true}}, nil
		}

		if meshes, err = readMeshes(&r.Reader, stem(in.Name)); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupported, in.Name)
	}

	beds, err := writeProjects(meshes, applied, application)
	if err != nil {
		return nil, err
	}

	out := make([]project, len(beds))
	for i, data := range beds {
		out[i] = project{data: data}
	}

	return out, nil
}

func extension(name string) string {
	return strings.ToLower(path.Ext(strings.ReplaceAll(name, "\\", "/")))
}

func stem(name string) string {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))

	return strings.TrimSuffix(base, path.Ext(base))
}
