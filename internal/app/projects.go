package app

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// A bed's PrusaSlicer project: the module writes one with every part of the
// bed laid out and named, staff open it in PrusaSlicer, slice it and send the
// G-code back through the PrusaLink routes, and may upload the project they
// saved, which the bed keeps for a reprint.

// ProjectObject is one part to lay on a bed project.
type ProjectObject struct {
	Name          string // the object's name, which the G-code's labels repeat
	File          string // the model's file name
	Path          string // where the model is on disk
	Object        string // for a 3MF, the object of the file the part is
	LayerMM       float64
	InfillPercent float64 // below 0 keeps the profile's
	Supports      string  // form.Supports*; blockers or "" keep the profile's
}

// ProjectResult is a written bed project.
type ProjectResult struct {
	Data    []byte
	Skipped []string
	Outside []string
}

// ProjectWriter writes a PrusaSlicer project of the parts with the uploaded
// profile. main wires it to the estimate package.
type ProjectWriter func(objects []ProjectObject, profile []byte) (ProjectResult, error)

// projectBase is the start of every bed project's name; a G-code's name
// starts with it too, since PrusaSlicer names the output after the project.
const projectBase = "bed-"

// bedInName finds the bed a file is named after: "bed-<id> …".
var bedInName = regexp.MustCompile(`(?:^|[^A-Za-z0-9])bed-([A-Za-z0-9_-]{8})`)

// ProjectName answers the file name of a bed's project.
func ProjectName(bed *store.Bed) string {
	name := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return ' '
		}

		return r
	}, bed.Name)), " ")

	if name = clip(name, 80); name == "" {
		return projectBase + bed.ID + ".3mf"
	}

	return projectBase + bed.ID + " " + name + ".3mf"
}

// objectName is what a part is called in a bed project, such as
// "#0012 bracket #2", unique on the bed.
func objectName(request *store.Request, part *store.Part) string {
	name := request.Label() + " " + part.Name
	if part.Copy > 1 {
		name += fmt.Sprintf(" #%d", part.Copy)
	}

	return name
}

// WriteBedProject writes the PrusaSlicer project of a bed, keeps it with the
// bed and answers a link to download it. A project staff uploaded is kept
// unless fresh asks for a new one.
func (s *Service) WriteBedProject(bedID string, fresh bool, who string) (string, *store.Project, error) {
	if s.WriteProject == nil {
		return "", nil, conflict("this server writes no PrusaSlicer projects")
	}

	var (
		bed     store.Bed
		objects []ProjectObject
		names   = map[string]string{}
		kept    bool
	)

	err := s.Store.Update(func(st *store.State) error {
		found, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		if found.Status == store.BedArchived {
			return conflict("bed %s was given up", found.Name)
		}

		bed = *found

		if found.Project != nil && !found.Project.Generated && !fresh {
			kept = true

			return nil
		}

		used := map[string]int{}

		for _, ref := range found.Parts {
			request, err := st.Request(ref.RequestID)
			if err != nil {
				continue
			}

			part, err := request.Part(ref.PartID)
			if err != nil {
				continue
			}

			file, err := request.File(part.FileID)
			if err != nil {
				continue
			}

			name := objectName(request, part)
			if used[name]++; used[name] > 1 {
				name = fmt.Sprintf("%s (%d)", name, used[name])
			}

			object := ProjectObject{Name: name, File: file.Name, Path: s.Store.Abs(file.Path), InfillPercent: -1}

			if strings.EqualFold(filepath.Ext(file.Name), ".3mf") && part.Name != store.Stem(file.Name) {
				object.Object = part.Name
			}

			if file.Settings != nil {
				job := jobOf(file.Name, "", "", *file.Settings)
				object.LayerMM, object.InfillPercent, object.Supports = job.LayerMM, job.InfillPercent, job.Supports
			}

			objects = append(objects, object)
			names[ref.RequestID+"/"+ref.PartID] = name
		}

		return nil
	})
	if err != nil {
		return "", nil, err
	}

	if kept {
		link, err := s.projectLink(bedID)

		return link, bed.Project, err
	}

	if len(objects) == 0 {
		return "", nil, invalid("bed %s has no part to put in a project", bed.Name)
	}

	result, err := s.WriteProject(objects, s.SlicerProfile())
	if err != nil {
		return "", nil, invalid("the project could not be written: %v", err)
	}

	name := ProjectName(&bed)
	rel := path.Join("print", bed.ID, "project", name)

	if err = os.MkdirAll(filepath.Dir(s.Store.Abs(rel)), 0o750); err != nil {
		return "", nil, fmt.Errorf("make the bed's folder: %w", err)
	}

	if err = os.WriteFile(s.Store.Abs(rel), result.Data, 0o600); err != nil {
		return "", nil, fmt.Errorf("keep the project: %w", err)
	}

	sum, err := fileSHA(s.Store.Abs(rel))
	if err != nil {
		return "", nil, err
	}

	project := &store.Project{
		Name: name, Size: int64(len(result.Data)), SHA256: sum, Path: rel, Generated: true, By: who, At: s.now(),
		Names: names, Skipped: result.Skipped, Outside: result.Outside,
	}

	err = s.Store.Update(func(st *store.State) error {
		found, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		s.replaceProject(found, project)
		setChecks(found, FromProject, nil) // a written project holds the parts as asked
		found.UpdatedAt = s.now()

		return nil
	})
	if err != nil {
		return "", nil, err
	}

	link, err := s.projectLink(bedID)

	return link, project, err
}

// replaceProject puts a project on the bed and removes the file of the one
// it replaces.
func (s *Service) replaceProject(bed *store.Bed, project *store.Project) {
	if bed.Project != nil && bed.Project.Path != project.Path {
		_ = os.Remove(s.Store.Abs(bed.Project.Path))
	}

	// An uploaded project keeps the object names of the one it was saved from.
	if project.Names == nil && bed.Project != nil {
		project.Names = bed.Project.Names
	}

	bed.Project = project
}

// AttachProject keeps the project staff saved from PrusaSlicer on a bed. The
// file was staged by the host at staged, or written there by the route.
func (s *Service) AttachProject(bedID, staged, name, who string) (*store.Bed, error) {
	name = store.SafeName(name)
	if !strings.EqualFold(filepath.Ext(name), ".3mf") {
		return nil, invalid("%s is not a PrusaSlicer project. Send the .3mf you saved", name)
	}

	info, err := os.Stat(staged)
	if err != nil {
		return nil, fmt.Errorf("the upload is gone: %w", err)
	}

	if info.Size() == 0 {
		return nil, invalid("the file is empty")
	}

	sum, err := fileSHA(staged)
	if err != nil {
		return nil, err
	}

	var out *store.Bed

	types := s.materialTypes()

	err = s.Store.Update(func(st *store.State) error {
		bed, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		if bed.Status == store.BedArchived {
			return conflict("bed %s was given up", bed.Name)
		}

		rel := path.Join("print", bed.ID, "project", name)
		if err = os.MkdirAll(filepath.Dir(s.Store.Abs(rel)), 0o750); err != nil {
			return fmt.Errorf("make the bed's folder: %w", err)
		}

		if bed.Project != nil && bed.Project.Path == rel {
			_ = os.Remove(s.Store.Abs(rel))
		}

		if err = os.Rename(staged, s.Store.Abs(rel)); err != nil {
			return fmt.Errorf("keep the project: %w", err)
		}

		s.replaceProject(bed, &store.Project{Name: name, Size: info.Size(), SHA256: sum, Path: rel, By: who, At: s.now()})
		setChecks(bed, FromProject, projectFindings(st, bed, s.Store.Abs(rel), types))
		bed.UpdatedAt = s.now()
		out = bed

		return nil
	})

	return out, err
}

// ProjectLink answers a short-lived link to download a bed's project.
func (s *Service) ProjectLink(bedID string) (string, error) {
	return s.projectLink(bedID)
}

func (s *Service) projectLink(bedID string) (string, error) {
	base, err := s.downloadBase()
	if err != nil {
		return "", err
	}

	secret, hash := store.Secret()

	err = s.Store.Update(func(st *store.State) error {
		bed, err := st.Bed(bedID)
		if err != nil {
			return err
		}

		if bed.Project == nil {
			return fmt.Errorf("%w: bed %s has no project yet", ErrNotFound, bed.Name)
		}

		st.Downloads[hash] = &store.Token{BedID: bedID, Expires: s.now().Add(15 * time.Minute)}

		return nil
	})

	return base + "/dl/" + secret, err
}

// BedOfUpload answers the bed a file from PrusaSlicer is named after, which
// must wait for its G-code.
func (s *Service) BedOfUpload(name string) (string, error) {
	match := bedInName.FindStringSubmatch(name)
	if match == nil {
		return "", fmt.Errorf("%w: %s names no bed. Slice a project from the Beds tab and keep the bed-… start of its name", ErrNotFound, name)
	}

	var (
		id  string
		err error
	)

	s.Store.View(func(st *store.State) {
		bed, findErr := st.Bed(match[1])
		if findErr != nil {
			err = fmt.Errorf("%w: bed %s is not on this server. Open its project again from the Beds tab", ErrNotFound, match[1])

			return
		}

		if bed.Status != BedDraft && bed.Status != store.BedPrepared {
			err = conflict("bed %s is %s and its G-code can no longer change", bed.Name, bed.Status)

			return
		}

		id = bed.ID
	})

	return id, err
}
