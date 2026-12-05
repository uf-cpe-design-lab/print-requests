package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/uf-cpe-design-lab/print-requests/internal/estimate"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// A model's 3D preview is built once from its file and kept as JSON in
// previews/<sha256>.json under the data directory, so a second look costs
// one read. At most two are built at once.

var previewSlots = make(chan struct{}, 2)

var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// preview answers the preview JSON of a model file.
func (s *Service) preview(path, name, sum string) ([]byte, error) {
	cache := ""
	if hashPattern.MatchString(sum) {
		cache = s.Store.Abs(filepath.Join("previews", sum+".json"))
		if raw, err := os.ReadFile(cache); err == nil {
			return raw, nil
		}
	}

	previewSlots <- struct{}{}
	defer func() { <-previewSlots }()

	meshes, err := estimate.ReadModel(path, name)
	if err != nil {
		return nil, previewError(name, err)
	}

	_, raw, err := estimate.PreviewOf(meshes)
	if err != nil {
		return nil, previewError(name, err)
	}

	if cache != "" {
		if err = os.MkdirAll(filepath.Dir(cache), 0o750); err == nil {
			_ = os.WriteFile(cache, raw, 0o600) // a preview that is not kept is built again
		}
	}

	return raw, nil
}

func previewError(name string, err error) error {
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), "."))

	switch {
	case errors.Is(err, estimate.ErrUnsupported):
		return fmt.Errorf("%w: no 3D preview for %s files", ErrNotFound, ext)
	case errors.Is(err, estimate.ErrBadModel), errors.Is(err, estimate.ErrTooLarge):
		return fmt.Errorf("%w: no 3D preview: %s", ErrNotFound, strings.TrimPrefix(err.Error(), "estimate: "))
	default:
		return err
	}
}

// DraftPreview answers the 3D preview of a model the form uploaded.
func (s *Service) DraftPreview(secret string) ([]byte, error) {
	upload, ok := s.draft(secret)
	if !ok {
		return nil, fmt.Errorf("%w: that file is gone. Add it again", ErrNotFound)
	}

	return s.preview(upload.Temp, upload.Name, upload.SHA256)
}

// FilePreview answers the 3D preview of one file of a request.
func (s *Service) FilePreview(requestID, fileID string) ([]byte, error) {
	var file store.File

	var err error

	s.Store.View(func(st *store.State) {
		var request *store.Request
		if request, err = st.Request(requestID); err != nil {
			return
		}

		var found *store.File
		if found, err = request.File(fileID); err == nil {
			file = *found
		}
	})
	if err != nil {
		return nil, err
	}

	return s.preview(s.Store.Abs(file.Path), file.Name, file.SHA256)
}
