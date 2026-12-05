package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// AttachRequestFile keeps a model staff upload to a request, such as a fixed
// or turned STL, and adds copies parts of it that wait for a bed. The file
// takes the request's settings: its materials, and the layer height, infill
// and supports of the requester's first file, so estimates, previews and bed
// projects treat it like the others.
func (s *Service) AttachRequestFile(requestID, staged, name string, copies int, who string) (*store.Request, error) {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if name == "" || name == "." {
		return nil, invalid("name the file, such as bracket.stl")
	}

	if !slices.Contains(ModelExtensions, strings.ToLower(filepath.Ext(name))) {
		return nil, invalid("%s is not a model file. Send %s files", name, strings.Join(ModelExtensions, ", "))
	}

	if copies < 1 || copies > 50 {
		return nil, invalid("copies are from 1 to 50")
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

	var out *store.Request

	err = s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		switch request.Status {
		case store.StatusPickedUp, store.StatusRejected, store.StatusCanceled:
			return conflict("request %s is closed", request.Label())
		}

		settings := store.PrintSettings{Copies: copies}

		for _, other := range request.Files {
			if other.Settings != nil && other.AddedBy == "requester" {
				settings.LayerHeight, settings.Infill, settings.Supports = other.Settings.LayerHeight, other.Settings.Infill, other.Settings.Supports

				break
			}
		}

		now := s.now()
		file := store.File{
			ID: store.NewID(6), Name: clip(name, 200), Size: info.Size(), SHA256: sum,
			AddedBy: who, AddedAt: now, Settings: &settings,
		}
		dir := filepath.Join("files", request.ID)
		file.Path = filepath.ToSlash(filepath.Join(dir, file.ID+"-"+store.SafeName(name)))

		if err := os.MkdirAll(s.Store.Abs(dir), 0o750); err != nil {
			return fmt.Errorf("make the request's folder: %w", err)
		}

		if err := os.Rename(staged, s.Store.Abs(file.Path)); err != nil {
			return fmt.Errorf("keep %s: %w", name, err)
		}

		request.Files = append(request.Files, file)

		for copy := 1; copy <= copies; copy++ {
			request.Parts = append(request.Parts, store.Part{
				ID: store.NewID(6), FileID: file.ID, Name: store.Stem(name), Copy: copy, Status: store.PartWaiting,
			})
		}

		request.Log(now, who, store.EntryNote, fmt.Sprintf("Added %s (%d %s).", file.Name, copies, plural(copies, "copy", "copies")))
		request.UpdatedAt = now
		out = request

		return nil
	})
	if err != nil {
		return nil, err
	}

	if s.Estimator != nil {
		_ = s.AutoEstimate(requestID)
	}

	return out, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}

	return many
}
