package estimate

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// BedObject is one part to lay on a bed project.
type BedObject struct {
	// Name is the object's name in the project. PrusaSlicer repeats it in the
	// G-code's object labels, so a part is found again by it.
	Name string
	// File is the model's file name; its extension says what it is.
	File string
	// Path is where the model is on disk.
	Path string
	// Object, for a 3MF, takes only the objects of that name; empty takes
	// every object of the file as one part.
	Object string
	// Settings are laid over the profile for this object only.
	Settings Settings
}

// BedProject is a PrusaSlicer project of one bed.
type BedProject struct {
	Data []byte
	// Skipped names the parts left out, each with why.
	Skipped []string
	// Outside names the parts that did not fit on the bed. They stand beside
	// it, where PrusaSlicer shows them for staff to move or to slice on a
	// bed of their own.
	Outside []string
}

// bedSpacing is the gap between the bed and the parts beside it.
const bedSpacing = 20.0

// WriteBedProject writes the parts of a bed as one 3MF for PrusaSlicer:
// every part an object named as asked, packed on the bed, with the part's
// layer height, infill and supports as the object's own settings. It holds no
// printer, print or filament settings: without Metadata/Slic3r_PE.config and
// without a PrusaSlicer stamp, PrusaSlicer opens it as geometry and keeps the
// presets the person has selected, then lays each object's settings over
// them. The profile only gives the bed the parts are packed on; rawProfile
// empty takes the built-in one. A part whose file the package cannot read is left out and
// named in Skipped; a project with no part at all is refused.
func WriteBedProject(objects []BedObject, rawProfile []byte, application string) (BedProject, error) {
	profile, err := profileOf(rawProfile)
	if err != nil {
		return BedProject{}, err
	}

	var (
		out      BedProject
		meshes   []Mesh
		settings []Settings
	)

	for _, object := range objects {
		mesh, err := partMesh(object)
		if err != nil {
			out.Skipped = append(out.Skipped, object.Name+": "+reason(err))

			continue
		}

		mesh.Name = object.Name
		meshes = append(meshes, mesh)
		settings = append(settings, object.Settings)
	}

	if len(meshes) == 0 {
		return out, fmt.Errorf("%w: no part of the bed could be read", ErrBadModel)
	}

	beds, err := arrange(meshes, profile, false)
	if err != nil {
		return out, err
	}

	// The parts of a second bed and on stand beside the first.
	box := profile.bedBox()
	step := box.max[0] - box.min[0] + bedSpacing

	var all []placed

	for k, bed := range beds {
		for _, p := range bed {
			if k > 0 {
				p.dx += float64(k) * step
				out.Outside = append(out.Outside, meshes[p.mesh].Name)
			}

			all = append(all, p)
		}
	}

	var buf bytes.Buffer

	z := zip.NewWriter(&buf)

	if err = writeEntry(z, contentTypesEntry, []byte(contentTypes)); err != nil {
		return out, err
	}

	if err = writeEntry(z, relsEntry, []byte(rootRels)); err != nil {
		return out, err
	}

	model, err := z.Create(modelEntry)
	if err != nil {
		return out, fmt.Errorf("estimate: write the project: %w", err)
	}

	if err = writeModelAs(model, meshes, all, application, true); err != nil {
		return out, err
	}

	if err = writeEntry(z, ps2ModelEntry, modelConfig(meshes, settings, all)); err != nil {
		return out, err
	}

	if err = z.Close(); err != nil {
		return out, fmt.Errorf("estimate: write the project: %w", err)
	}

	out.Data = buf.Bytes()

	return out, nil
}

func profileOf(raw []byte) (Profile, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = defaultProfile
	}

	profile, err := ParseProfile(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("estimate: read the profile: %w", err)
	}

	return profile, nil
}

func reason(err error) string {
	switch {
	case errors.Is(err, ErrUnsupported):
		return "PrusaSlicer opens this kind of file, but the server cannot read it. Add it to the project by hand"
	case errors.Is(err, ErrTooBig):
		return strings.TrimPrefix(err.Error(), "estimate: ")
	case errors.Is(err, ErrTooLarge):
		return "the model has too many triangles for the server to read"
	default:
		return strings.TrimPrefix(err.Error(), "estimate: ")
	}
}

// partMesh reads one part as a single mesh.
func partMesh(object BedObject) (Mesh, error) {
	var meshes []Mesh

	switch extension(object.File) {
	case ".stl":
		mesh, err := ReadSTL(object.Path, object.Name)
		if err != nil {
			return Mesh{}, err
		}

		meshes = []Mesh{mesh}
	case ".obj":
		read, err := ReadOBJ(object.Path, object.Name)
		if err != nil {
			return Mesh{}, err
		}

		meshes = read
	case ".3mf":
		r, err := zip.OpenReader(object.Path)
		if err != nil {
			return Mesh{}, fmt.Errorf("%w: %s is not a 3MF: %w", ErrBadModel, object.File, err)
		}

		defer func() { _ = r.Close() }() // read-only

		read, err := readMeshes(&r.Reader, stem(object.File))
		if err != nil {
			return Mesh{}, err
		}

		meshes = pick(read, object.Object)
	default:
		return Mesh{}, fmt.Errorf("%w: %s", ErrUnsupported, object.File)
	}

	return merge(object.Name, meshes), nil
}

// pick keeps the meshes named like the object, or all of them when none is.
func pick(meshes []Mesh, name string) []Mesh {
	if name == "" {
		return meshes
	}

	want := fold(name)

	var out []Mesh

	for _, mesh := range meshes {
		if fold(mesh.Name) == want {
			out = append(out, mesh)
		}
	}

	if len(out) == 0 {
		return meshes
	}

	return out
}

func fold(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// merge joins meshes into one, keeping where each is.
func merge(name string, meshes []Mesh) Mesh {
	if len(meshes) == 1 {
		meshes[0].Name = name

		return meshes[0]
	}

	out := Mesh{Name: name}

	for _, mesh := range meshes {
		base := uint32(len(out.Vertices))
		out.Vertices = append(out.Vertices, mesh.Vertices...)

		for _, t := range mesh.Triangles {
			out.Triangles = append(out.Triangles, [3]uint32{t[0] + base, t[1] + base, t[2] + base})
		}
	}

	return out
}

// modelConfig writes Metadata/Slic3r_PE_model.config: each object's name, its
// one volume over all its triangles, and its own settings, as PrusaSlicer 2
// writes them.
func modelConfig(meshes []Mesh, settings []Settings, bed []placed) []byte {
	var b strings.Builder

	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<config>\n")

	for i, p := range bed {
		mesh := meshes[p.mesh]
		id := strconv.Itoa(i + 1)

		b.WriteString(` <object id="` + id + `" instances_count="1">` + "\n")
		meta(&b, "object", "name", mesh.Name)

		for _, kv := range objectSettings(settings[p.mesh]) {
			meta(&b, "object", kv[0], kv[1])
		}

		b.WriteString(`  <volume firstid="0" lastid="` + strconv.Itoa(len(mesh.Triangles)-1) + `">` + "\n")
		meta(&b, "volume", "name", mesh.Name)
		meta(&b, "volume", "volume_type", "ModelPart")
		b.WriteString("  </volume>\n </object>\n")
	}

	b.WriteString("</config>\n")

	return []byte(b.String())
}

func meta(b *strings.Builder, kind, key, value string) {
	pad := "  "
	if kind == "volume" {
		pad = "   "
	}

	b.WriteString(pad + `<metadata type="` + kind + `" key="` + escape(key) + `" value="` + escape(value) + `"/>` + "\n")
}

// objectSettings are the keys Profile.Apply would set, as an object's own.
func objectSettings(s Settings) [][2]string {
	var out [][2]string

	if s.LayerHeightMM > 0 {
		out = append(out, [2]string{"layer_height", formatNumber(s.LayerHeightMM)})
	}

	if s.InfillPercent >= 0 {
		out = append(out, [2]string{"fill_density", formatNumber(min(s.InfillPercent, 100)) + "%"})

		if s.InfillPercent >= 100 {
			out = append(out, [2]string{"fill_pattern", "rectilinear"})
		}
	}

	switch s.Supports {
	case SupportsNone:
		out = append(out, [2]string{"support_material", "0"})
	case SupportsEverywhere:
		out = append(out, [2]string{"support_material", "1"}, [2]string{"support_material_auto", "1"},
			[2]string{"support_material_buildplate_only", "0"})
	case SupportsBuildplate:
		out = append(out, [2]string{"support_material", "1"}, [2]string{"support_material_auto", "1"},
			[2]string{"support_material_buildplate_only", "1"})
	}

	return out
}
