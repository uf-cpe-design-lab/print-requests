package app

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// A draft is a model uploaded while the form is still being filled in, so the
// form can estimate it and the submission only names it. Drafts live in
// memory and under tmp/drafts; a restart forgets them and the form uploads
// again.
type draft struct {
	Upload
	expires time.Time
}

type drafts struct {
	mu    sync.Mutex
	byKey map[string]*draft // by the hash of the secret
}

const draftTTL = 3 * time.Hour

// Draft is what the portal answers about a kept draft.
type Draft struct {
	ID     string `json:"id"` // the secret that names it
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func hashOf(secret string) string {
	sum := sha256.Sum256([]byte(secret))

	return hex.EncodeToString(sum[:])
}

// KeepDraft writes one uploaded model under tmp/drafts, refusing more than
// limit bytes.
func (s *Service) KeepDraft(name string, body io.Reader, limit int64) (Draft, error) {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || name == "/" {
		return Draft{}, invalid("the file has no name")
	}

	if !slices.Contains(ModelExtensions, strings.ToLower(filepath.Ext(name))) {
		return Draft{}, invalid("%s is not a model file. Send %s files", name, strings.Join(ModelExtensions, ", "))
	}

	dir := s.Store.Abs(filepath.Join("tmp", "drafts"))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Draft{}, err
	}

	tmp, err := os.CreateTemp(dir, "draft-*")
	if err != nil {
		return Draft{}, err
	}

	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(body, limit+1))

	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}

	if err == nil && size > limit {
		err = invalid("%s is larger than %d MiB", name, limit>>20)
	}

	if err == nil && size == 0 {
		err = invalid("%s is empty", name)
	}

	if err != nil {
		_ = os.Remove(tmp.Name())

		return Draft{}, err
	}

	secret, key := store.Secret()
	kept := &draft{
		Upload:  Upload{Name: clip(name, 200), Temp: tmp.Name(), Size: size, SHA256: hex.EncodeToString(hash.Sum(nil))},
		expires: s.now().Add(draftTTL),
	}

	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()

	if s.drafts.byKey == nil {
		s.drafts.byKey = map[string]*draft{}
	}

	s.sweepDraftsLocked()
	s.drafts.byKey[key] = kept

	return Draft{ID: secret, Name: kept.Name, Size: size, SHA256: kept.SHA256}, nil
}

// draft answers a kept draft by its secret.
func (s *Service) draft(secret string) (Upload, bool) {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()

	kept, ok := s.drafts.byKey[hashOf(secret)]
	if !ok || s.now().After(kept.expires) {
		return Upload{}, false
	}

	return kept.Upload, true
}

// takeDraft removes a draft from the list once a request owns its file.
func (s *Service) takeDraft(secret string) {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()

	delete(s.drafts.byKey, hashOf(secret))
}

// DropDraft forgets a draft the requester removed from the form.
func (s *Service) DropDraft(secret string) {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()

	key := hashOf(secret)
	if kept, ok := s.drafts.byKey[key]; ok {
		_ = os.Remove(kept.Temp)
		delete(s.drafts.byKey, key)
	}
}

func (s *Service) sweepDraftsLocked() {
	now := s.now()

	for key, kept := range s.drafts.byKey {
		if now.After(kept.expires) {
			_ = os.Remove(kept.Temp)
			delete(s.drafts.byKey, key)
		}
	}
}
