// Package store keeps the module's records in one JSON file in the module's
// data directory, and the uploaded files beside it.
//
// A print service handles a few thousand requests a year, so the whole state fits in
// memory. Every change is written to a temporary file and renamed over the
// old one, so a crash leaves either the old state or the new one.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const stateFile = "print-requests.json"

// ErrNotFound reports a record that does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict reports a change the record's current state does not allow.
var ErrConflict = errors.New("conflict")

// Store is the module's records.
type Store struct {
	mu    sync.Mutex
	dir   string
	state *State
	now   func() time.Time
}

// Open reads the state in dir, or starts an empty one.
func Open(dir string, now func() time.Time) (*Store, error) {
	if dir == "" {
		return nil, errors.New("store: no data directory")
	}

	for _, sub := range []string{"files", "print", "tmp"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil {
			return nil, fmt.Errorf("store: make %s: %w", sub, err)
		}
	}

	s := &Store{dir: dir, now: now, state: &State{}}

	raw, err := os.ReadFile(filepath.Join(dir, stateFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("store: read: %w", err)
	default:
		if err = json.Unmarshal(raw, s.state); err != nil {
			return nil, fmt.Errorf("store: %s is not readable: %w", stateFile, err)
		}
	}

	s.state.init()

	if !s.state.Seeded {
		s.state.Seeded = true

		if err = s.save(); err != nil {
			return nil, err
		}
	}

	return s, nil
}

func (st *State) init() {
	if st.Requests == nil {
		st.Requests = map[string]*Request{}
	}

	if st.Beds == nil {
		st.Beds = map[string]*Bed{}
	}

	if st.Logins == nil {
		st.Logins = map[string]*Token{}
	}

	if st.Sessions == nil {
		st.Sessions = map[string]*Token{}
	}

	if st.Downloads == nil {
		st.Downloads = map[string]*Token{}
	}

	st.Version = 1
}

// Dir is the data directory.
func (s *Store) Dir() string { return s.dir }

// Abs answers the absolute path of a path relative to the data directory.
func (s *Store) Abs(rel string) string { return filepath.Join(s.dir, filepath.FromSlash(rel)) }

// Now is the store's clock.
func (s *Store) Now() time.Time { return s.now() }

// View runs read on the state. read must not keep references past its return.
func (s *Store) View(read func(*State)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	read(s.state)
}

// Update runs change on a copy of the state and keeps the copy when change
// returns nil and the copy was written.
func (s *Store) Update(change func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	working, err := clone(s.state)
	if err != nil {
		return err
	}

	if err = change(working); err != nil {
		return err
	}

	previous := s.state
	s.state = working

	if err = s.save(); err != nil {
		s.state = previous

		return err
	}

	return nil
}

func clone(state *State) (*State, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("store: copy: %w", err)
	}

	var copied State
	if err = json.Unmarshal(raw, &copied); err != nil {
		return nil, fmt.Errorf("store: copy: %w", err)
	}

	copied.init()

	return &copied, nil
}

// save writes the state. The caller holds mu.
func (s *Store) save() error {
	s.prune()

	raw, err := json.MarshalIndent(s.state, "", " ")
	if err != nil {
		return fmt.Errorf("store: encode: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Join(s.dir, "tmp"), "state-*")
	if err != nil {
		return fmt.Errorf("store: write: %w", err)
	}

	if _, err = tmp.Write(raw); err == nil {
		err = tmp.Sync()
	}

	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		_ = os.Remove(tmp.Name())

		return fmt.Errorf("store: write: %w", err)
	}

	if err = os.Rename(tmp.Name(), filepath.Join(s.dir, stateFile)); err != nil {
		_ = os.Remove(tmp.Name())

		return fmt.Errorf("store: write: %w", err)
	}

	return nil
}

// prune drops expired tokens. The caller holds mu.
func (s *Store) prune() {
	now := s.now()

	for _, tokens := range []map[string]*Token{s.state.Logins, s.state.Sessions, s.state.Downloads} {
		for key, token := range tokens {
			if now.After(token.Expires) {
				delete(tokens, key)
			}
		}
	}
}

// NewID answers a random identifier of n bytes, URL-safe.
func NewID(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("store: the system has no randomness: %v", err))
	}

	return base64.RawURLEncoding.EncodeToString(buf)
}

// Secret answers a new secret and the hash the store keeps of it.
func Secret() (secret, hash string) {
	secret = NewID(24)

	return secret, Hash(secret)
}

// Hash answers the hash the store keeps of a secret.
func Hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))

	return hex.EncodeToString(sum[:])
}

// NextNumber answers the next request number and counts it.
func (st *State) NextNumber() int {
	st.Next++

	return st.Next
}

// Request answers a request by id.
func (st *State) Request(id string) (*Request, error) {
	request, ok := st.Requests[id]
	if !ok {
		return nil, fmt.Errorf("%w: request %s", ErrNotFound, id)
	}

	return request, nil
}

// Bed answers a bed by id.
func (st *State) Bed(id string) (*Bed, error) {
	bed, ok := st.Beds[id]
	if !ok {
		return nil, fmt.Errorf("%w: bed %s", ErrNotFound, id)
	}

	return bed, nil
}

// ByTrack answers the request whose tracking secret hashes to hash.
func (st *State) ByTrack(hash string) (*Request, bool) {
	for _, request := range st.Requests {
		if request.TrackHash == hash {
			return request, true
		}
	}

	return nil, false
}

// ByEmail answers the requests of one address, newest first.
func (st *State) ByEmail(email string) []*Request {
	var rows []*Request

	for _, request := range st.Requests {
		if strings.EqualFold(request.Email, email) {
			rows = append(rows, request)
		}
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].CreatedAt.After(rows[j].CreatedAt) })

	return rows
}

// Part answers one part of a request.
func (r *Request) Part(id string) (*Part, error) {
	for i := range r.Parts {
		if r.Parts[i].ID == id {
			return &r.Parts[i], nil
		}
	}

	return nil, fmt.Errorf("%w: part %s of request %s", ErrNotFound, id, r.ID)
}

// File answers one file of a request.
func (r *Request) File(id string) (*File, error) {
	for i := range r.Files {
		if r.Files[i].ID == id {
			return &r.Files[i], nil
		}
	}

	return nil, fmt.Errorf("%w: file %s of request %s", ErrNotFound, id, r.ID)
}

// Log adds a line to the request's history.
func (r *Request) Log(at time.Time, who, kind, text string) {
	r.Timeline = append(r.Timeline, Entry{At: at, Who: who, Kind: kind, Text: text})
	r.UpdatedAt = at
}

// SetStatus moves the request and logs it.
func (r *Request) SetStatus(at time.Time, who, status, text string) {
	if r.Status == status && text == "" {
		return
	}

	r.Status = status
	r.Timeline = append(r.Timeline, Entry{At: at, Who: who, Kind: EntryStatus, Status: status, Text: text})
	r.UpdatedAt = at
}

// Label is the request's short name, such as #0042.
func (r *Request) Label() string { return fmt.Sprintf("#%04d", r.Number) }

// Open is whether staff may still change the request's parts.
func (r *Request) Open() bool {
	switch r.Status {
	case StatusRejected, StatusCanceled, StatusPickedUp, StatusUnconfirmed:
		return false
	}

	return true
}

// Progress counts the request's parts by status, leaving out dropped ones.
func (r *Request) Progress() (printed, total int) {
	for _, part := range r.Parts {
		if part.Status == PartDropped {
			continue
		}

		total++

		if part.Status == PartPrinted {
			printed++
		}
	}

	return printed, total
}

// SafeName turns an uploaded file name into one safe on every disk.
func SafeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))

	var b strings.Builder

	for _, r := range name {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '.', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('_')
		}
	}

	safe := strings.TrimLeft(b.String(), ".")
	if safe == "" {
		safe = "file"
	}

	if len(safe) > 100 {
		ext := filepath.Ext(safe)
		if len(ext) > 10 {
			ext = ""
		}

		cut := 100 - len(ext)
		for cut > 0 && !utf8.RuneStart(safe[cut]) {
			cut-- // never in the middle of a letter
		}

		safe = safe[:cut] + ext
	}

	return safe
}

// Stem is a file name without its folder and extension.
func Stem(name string) string {
	base := filepath.Base(name)

	return strings.TrimSuffix(base, filepath.Ext(base))
}
