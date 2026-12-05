package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

var epoch = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func open(t *testing.T, dir string, now func() time.Time) *Store {
	t.Helper()

	s, err := Open(dir, now)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func fixed() func() time.Time { return func() time.Time { return epoch } }

func TestOpenMakesTheFoldersAndAnEmptyState(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, fixed())

	for _, sub := range []string{"files", "print", "tmp"} {
		if info, err := os.Stat(filepath.Join(dir, sub)); err != nil || !info.IsDir() {
			t.Errorf("%s is not a folder: %v", sub, err)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, stateFile)); err != nil {
		t.Fatalf("a new store wrote no state file: %v", err)
	}

	s.View(func(st *State) {
		if st.Version != 1 || !st.Seeded || st.Requests == nil || st.Beds == nil || st.Logins == nil || st.Sessions == nil || st.Downloads == nil {
			t.Fatalf("the empty state is %+v", st)
		}
	})

	if s.Dir() != dir || s.Abs("files/a/b.stl") != filepath.Join(dir, "files", "a", "b.stl") || !s.Now().Equal(epoch) {
		t.Fatalf("dir %q abs %q now %v", s.Dir(), s.Abs("files/a/b.stl"), s.Now())
	}
}

func TestOpenRefusesNoDirectoryAndAnUnreadableFile(t *testing.T) {
	if _, err := Open("", time.Now); err == nil {
		t.Fatal("an empty data directory was taken")
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Open(dir, time.Now); err == nil || !strings.Contains(err.Error(), stateFile) {
		t.Fatalf("a corrupted state file answered %v", err)
	}

	// A data directory that is a file cannot hold the folders.
	file := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Open(file, time.Now); err == nil {
		t.Fatal("a file as the data directory was taken")
	}
}

func TestTheStateSurvivesReopening(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, fixed())

	err := s.Update(func(st *State) error {
		n := st.NextNumber()
		st.Requests["r1"] = &Request{
			ID: "r1", Number: n, Email: "alice@example.edu", Name: "Alice Example", Status: StatusSubmitted,
			Files: []File{{ID: "f1", Name: "bracket.stl", Path: "files/r1/f1-bracket.stl", Settings: &PrintSettings{Copies: 2}}},
			Parts: []Part{{ID: "p1", FileID: "f1", Name: "bracket", Copy: 1, Status: PartWaiting}},
		}
		st.Beds["b1"] = &Bed{ID: "b1", Name: "Plate", Status: BedPrepared, Parts: []BedPart{{RequestID: "r1", PartID: "p1"}}}
		st.Profile = &Profile{Name: "profile.ini", Summary: "MK4S 0.4"}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	again := open(t, dir, fixed())
	again.View(func(st *State) {
		request, err := st.Request("r1")
		if err != nil || request.Label() != "#0001" || request.Files[0].Settings.Copies != 2 || request.Files[0].Path == "" {
			t.Fatalf("the request came back as %+v %v", request, err)
		}

		if bed, err := st.Bed("b1"); err != nil || bed.Parts[0].PartID != "p1" {
			t.Fatalf("the bed came back as %+v %v", bed, err)
		}

		if st.Profile == nil || st.Profile.Summary != "MK4S 0.4" || st.Next != 1 {
			t.Fatalf("profile %+v next %d", st.Profile, st.Next)
		}
	})
}

func TestAFailedChangeLeavesTheStateAsItWas(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, fixed())

	refused := errors.New("refused")

	err := s.Update(func(st *State) error {
		st.Requests["r1"] = &Request{ID: "r1"}
		st.NextNumber()

		return refused
	})
	if !errors.Is(err, refused) {
		t.Fatalf("got %v", err)
	}

	s.View(func(st *State) {
		if len(st.Requests) != 0 || st.Next != 0 {
			t.Fatalf("a refused change was kept: %d requests, next %d", len(st.Requests), st.Next)
		}
	})

	raw, _ := os.ReadFile(filepath.Join(dir, stateFile))
	if strings.Contains(string(raw), "r1") {
		t.Fatal("a refused change reached the file")
	}
}

func TestAFailedWriteLeavesTheStateAsItWas(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, fixed())

	// Without its tmp folder the store cannot write the state.
	if err := os.RemoveAll(filepath.Join(dir, "tmp")); err != nil {
		t.Fatal(err)
	}

	err := s.Update(func(st *State) error {
		st.Requests["r1"] = &Request{ID: "r1"}

		return nil
	})
	if err == nil {
		t.Fatal("a write with no tmp folder succeeded")
	}

	s.View(func(st *State) {
		if len(st.Requests) != 0 {
			t.Fatal("a change that was not written is in memory")
		}
	})
}

func TestNotFoundIsWrapped(t *testing.T) {
	s := open(t, t.TempDir(), fixed())

	s.View(func(st *State) {
		if _, err := st.Request("nope"); !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "request nope") {
			t.Errorf("request: %v", err)
		}

		if _, err := st.Bed("nope"); !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "bed nope") {
			t.Errorf("bed: %v", err)
		}
	})

	request := &Request{ID: "r1"}
	if _, err := request.Part("p"); !errors.Is(err, ErrNotFound) {
		t.Errorf("part: %v", err)
	}

	if _, err := request.File("f"); !errors.Is(err, ErrNotFound) {
		t.Errorf("file: %v", err)
	}

	// A change answering a wrapped conflict hands it back as it is.
	err := s.Update(func(*State) error { return fmt.Errorf("%w: the bed is printing", ErrConflict) })
	if !errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
		t.Errorf("conflict: %v", err)
	}
}

func TestExpiredTokensArePrunedOnSave(t *testing.T) {
	dir := t.TempDir()
	now := epoch
	s := open(t, dir, func() time.Time { return now })

	_ = s.Update(func(st *State) error {
		st.Logins["old"] = &Token{Email: "a@example.edu", Expires: now.Add(time.Minute)}
		st.Sessions["live"] = &Token{Email: "a@example.edu", Expires: now.Add(time.Hour)}
		st.Downloads["dl"] = &Token{RequestID: "r1", Expires: now.Add(time.Minute)}

		return nil
	})

	now = now.Add(10 * time.Minute)
	_ = s.Update(func(*State) error { return nil })

	s.View(func(st *State) {
		if _, ok := st.Logins["old"]; ok {
			t.Error("an expired sign-in link was kept")
		}

		if _, ok := st.Downloads["dl"]; ok {
			t.Error("an expired download link was kept")
		}

		if _, ok := st.Sessions["live"]; !ok {
			t.Error("a live session was dropped")
		}
	})
}

func TestSecretsAndIDs(t *testing.T) {
	secret, hash := Secret()
	if secret == "" || hash != Hash(secret) || len(hash) != 64 || strings.Contains(hash, secret) {
		t.Fatalf("secret %q hash %q", secret, hash)
	}

	other, _ := Secret()
	if other == secret {
		t.Fatal("two secrets are the same")
	}

	if id := NewID(6); len(id) != 8 || strings.ContainsAny(id, "+/=") {
		t.Fatalf("an id of 6 bytes is %q", id)
	}
}

func TestLookupsByTrackAndEmail(t *testing.T) {
	st := &State{}
	st.init()

	st.Requests["old"] = &Request{ID: "old", Email: "Alice@Example.EDU", TrackHash: Hash("s1"), CreatedAt: epoch}
	st.Requests["new"] = &Request{ID: "new", Email: "alice@example.edu", TrackHash: Hash("s2"), CreatedAt: epoch.Add(time.Hour)}
	st.Requests["bob"] = &Request{ID: "bob", Email: "bob@example.edu", CreatedAt: epoch}

	if found, ok := st.ByTrack(Hash("s2")); !ok || found.ID != "new" {
		t.Fatalf("by track: %v %v", found, ok)
	}

	if _, ok := st.ByTrack(Hash("wrong")); ok {
		t.Fatal("a wrong hash found a request")
	}

	rows := st.ByEmail("ALICE@example.edu")
	if len(rows) != 2 || rows[0].ID != "new" || rows[1].ID != "old" {
		t.Fatalf("by email: %v", rows)
	}

	if rows := st.ByEmail("carol@example.edu"); len(rows) != 0 {
		t.Fatalf("an unknown address found %d", len(rows))
	}

	if st.NextNumber() != 1 || st.NextNumber() != 2 {
		t.Fatal("numbers do not count up")
	}
}

func TestChoicesAndAccepts(t *testing.T) {
	request := &Request{
		Options: Options{Materials: []string{"PLA Black", "PLA White"}},
		Files: []File{
			{ID: "own", Settings: &PrintSettings{Materials: []string{"PETG Clear"}}},
			{ID: "plain", Settings: &PrintSettings{}},
		},
	}

	cases := []struct {
		name      string
		part      Part
		material  string
		choices   []string
		ok, first bool
	}{
		{"the request's first", Part{FileID: "plain"}, "PLA Black", []string{"PLA Black", "PLA White"}, true, true},
		{"the request's backup", Part{FileID: "plain"}, "PLA White", []string{"PLA Black", "PLA White"}, true, false},
		{"not asked for", Part{FileID: "plain"}, "TPU", []string{"PLA Black", "PLA White"}, false, false},
		{"the file's own", Part{FileID: "own"}, "PETG Clear", []string{"PETG Clear"}, true, true},
		{"the file's own refuses the request's", Part{FileID: "own"}, "PLA Black", []string{"PETG Clear"}, false, false},
		{"the part's own wins", Part{FileID: "own", Materials: []string{"TPU"}}, "TPU", []string{"TPU"}, true, true},
		{"no preference takes anything", Part{FileID: "plain", Materials: []string{AnyMaterial}}, "ASA", []string{AnyMaterial}, true, true},
		{"a backup of no preference", Part{Materials: []string{"PLA Black", AnyMaterial}}, "ASA", []string{"PLA Black", AnyMaterial}, true, false},
		{"an unknown file takes the request's", Part{FileID: "gone"}, "PLA Black", []string{"PLA Black", "PLA White"}, true, true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := request.Choices(&c.part)
			if strings.Join(got, "|") != strings.Join(c.choices, "|") {
				t.Fatalf("choices %v, want %v", got, c.choices)
			}

			if ok, first := request.Accepts(&c.part, c.material); ok != c.ok || first != c.first {
				t.Fatalf("accepts %v first %v, want %v %v", ok, first, c.ok, c.first)
			}
		})
	}

	empty := &Request{}
	if ok, first := empty.Accepts(&Part{}, "anything"); !ok || first {
		t.Fatalf("no choices at all: %v %v", ok, first)
	}
}

func TestRequestHistoryAndProgress(t *testing.T) {
	request := &Request{Number: 42, Status: StatusSubmitted, Parts: []Part{
		{Status: PartPrinted}, {Status: PartWaiting}, {Status: PartDropped}, {Status: PartPrinted},
	}}

	if request.Label() != "#0042" {
		t.Fatalf("label %q", request.Label())
	}

	if printed, total := request.Progress(); printed != 2 || total != 3 {
		t.Fatalf("progress %d of %d", printed, total)
	}

	request.SetStatus(epoch, "staff", StatusSubmitted, "")
	if len(request.Timeline) != 0 {
		t.Fatal("setting the same status with no text logged a line")
	}

	request.SetStatus(epoch, "staff", StatusSubmitted, "Looked at it again.")
	request.SetStatus(epoch.Add(time.Minute), "staff", StatusApproved, "")
	request.Log(epoch.Add(2*time.Minute), "staff", EntryNote, "Check the wall thickness")

	if len(request.Timeline) != 3 || request.Status != StatusApproved || !request.UpdatedAt.Equal(epoch.Add(2*time.Minute)) {
		t.Fatalf("timeline %+v", request.Timeline)
	}

	if request.Timeline[1].Kind != EntryStatus || request.Timeline[1].Status != StatusApproved {
		t.Fatalf("status entry %+v", request.Timeline[1])
	}

	if request.Timeline[2].Public() || !request.Timeline[1].Public() {
		t.Fatal("a staff note reads as public, or a status as private")
	}
}

func TestOpenSaysWhetherStaffMayChangeParts(t *testing.T) {
	open := map[string]bool{
		StatusUnconfirmed: false, StatusSubmitted: true, StatusChanges: true, StatusApproved: true,
		StatusPrinting: true, StatusReady: true, StatusPickedUp: false, StatusCompleted: true,
		StatusRejected: false, StatusCanceled: false,
	}

	if len(open) != len(Statuses) {
		t.Fatalf("the table covers %d of %d statuses", len(open), len(Statuses))
	}

	for status, want := range open {
		if got := (&Request{Status: status}).Open(); got != want {
			t.Errorf("%s: open is %v", status, got)
		}
	}
}

func TestSafeName(t *testing.T) {
	long := strings.Repeat("a", 150) + ".stl"
	cases := []struct{ in, want string }{
		{"bracket v2.stl", "bracket_v2.stl"},
		{"../../etc/passwd", "passwd"},
		{`C:\Users\alice\lid.3mf`, "lid.3mf"},
		{".hidden.stl", "hidden.stl"},
		{"...", "file"},
		{"", "file"},
		{"a<b>c|d?.stl", "abcd.stl"},
		{"Zahnrad_für_Gehäuse.stl", "Zahnrad_für_Gehäuse.stl"},
		{long, strings.Repeat("a", 96) + ".stl"},
		{strings.Repeat("b", 120) + ".averyverylongextension", strings.Repeat("b", 100)},
	}

	for _, c := range cases {
		if got := SafeName(c.in); got != c.want {
			t.Errorf("SafeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A long name of letters that take two bytes is cut on a letter, never in
// the middle of one.
func TestSafeNameKeepsLongNonASCIINamesValid(t *testing.T) {
	for _, ext := range []string{".stl", ".step", ".3mf", ""} {
		name := strings.Repeat("é", 80) + ext
		got := SafeName(name)

		if !utf8.ValidString(got) {
			t.Fatalf("SafeName of a %q name is not valid UTF-8: %q", ext, got)
		}

		if len(got) > 100 || !strings.HasSuffix(got, ext) {
			t.Fatalf("SafeName of a %q name is %d bytes: %q", ext, len(got), got)
		}
	}
}

func TestStem(t *testing.T) {
	for in, want := range map[string]string{
		"bracket.stl": "bracket", "files/x/lid.v2.3mf": "lid.v2", "noext": "noext", "a/b/.stl": "",
	} {
		if got := Stem(in); got != want {
			t.Errorf("Stem(%q) = %q, want %q", in, got, want)
		}
	}
}

// Many changes at once each see the one before: none is lost.
func TestConcurrentUpdatesKeepEveryChange(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, fixed())

	const writers = 20

	var wg sync.WaitGroup

	for i := range writers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			err := s.Update(func(st *State) error {
				n := st.NextNumber()
				id := fmt.Sprintf("r%d", i)
				st.Requests[id] = &Request{ID: id, Number: n}

				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()

		wg.Add(1)

		go func() {
			defer wg.Done()

			s.View(func(st *State) { _ = len(st.Requests) })
		}()
	}

	wg.Wait()

	again := open(t, dir, fixed())
	again.View(func(st *State) {
		if len(st.Requests) != writers || st.Next != writers {
			t.Fatalf("%d requests and next %d after %d writers", len(st.Requests), st.Next, writers)
		}

		numbers := map[int]bool{}
		for _, request := range st.Requests {
			numbers[request.Number] = true
		}

		if len(numbers) != writers {
			t.Fatalf("two requests share a number: %v", numbers)
		}
	})
}
