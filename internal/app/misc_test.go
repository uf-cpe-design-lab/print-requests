package app_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func TestTheFormStaffSaveIsKept(t *testing.T) {
	h := newHarness(t, nil)

	if spec := h.svc.Form(); spec.Title != "Request a 3D print" || len(spec.Fields) == 0 {
		t.Fatalf("the starting form reads %q with %d questions", spec.Title, len(spec.Fields))
	}

	spec := h.svc.DefaultForm()
	spec.Title = "  Ask for a print  "
	spec.Fields = append(spec.Fields, form.Field{ID: "badge", Type: form.TypeText, Label: "Badge number", Required: true})

	saved := must(h.svc.SetForm(spec))
	if saved.Title != "Ask for a print" {
		t.Fatalf("the saved title is %q", saved.Title)
	}

	if field, ok := h.svc.Form().Field("badge"); !ok || field.Scope != form.ScopeRequest {
		t.Fatalf("the new question reads %+v", field)
	}

	if h.svc.DefaultForm().Title != "Request a 3D print" {
		t.Fatal("the default form changed with the saved one")
	}

	spec.Title = ""
	if _, err := h.svc.SetForm(spec); !errors.Is(err, app.ErrInvalid) || strings.HasPrefix(app.Message(err), "form") {
		t.Fatalf("a form without a title answered %v", err)
	}

	// The new required question now applies to submissions.
	_, err := h.svc.Submit(app.Submission{Name: "Alice Example", Email: "alice@example.edu", Accepted: true,
		Files: []app.Upload{h.upload("a.stl", "x")}})
	if !errors.Is(err, app.ErrInvalid) || !strings.Contains(err.Error(), "Badge number") {
		t.Fatalf("a submission without the badge answered %v", err)
	}
}

// The profile check is a package variable, so these tests do not run in
// parallel.
func TestAProfileIsUploadedAndDropped(t *testing.T) {
	previous := app.ProfileCheck
	t.Cleanup(func() { app.ProfileCheck = previous })

	app.ProfileCheck = func(raw []byte) (string, error) {
		if !strings.Contains(string(raw), "printer_model") {
			return "", errors.New("no printer_model")
		}

		return "MK4S, 0.4 mm nozzle", nil
	}

	h := newHarness(t, nil)

	if h.svc.SlicerProfile() != nil || h.svc.Profile() != nil {
		t.Fatal("a new install has a profile")
	}

	if _, err := h.svc.SetProfile("empty.ini", nil, "user:staff"); !errors.Is(err, app.ErrInvalid) {
		t.Errorf("an empty profile answered %v", err)
	}

	if _, err := h.svc.SetProfile("notes.ini", []byte("hello"), "user:staff"); !errors.Is(err, app.ErrInvalid) ||
		!strings.Contains(err.Error(), "no printer_model") {
		t.Errorf("a file that is no profile answered %v", err)
	}

	raw := []byte("printer_model = MK4S\nnozzle_diameter = 0.4\n")
	profile := must(h.svc.SetProfile("mk4s.ini", raw, "user:staff"))

	if profile.Name != "mk4s.ini" || profile.Summary != "MK4S, 0.4 mm nozzle" || profile.By != "user:staff" {
		t.Errorf("the profile reads %+v", profile)
	}

	if got := h.svc.Profile(); got == nil || got.Summary != profile.Summary {
		t.Errorf("the kept profile reads %+v", got)
	}

	if string(h.svc.SlicerProfile()) != string(raw) {
		t.Error("the slicer does not get the uploaded profile")
	}

	if err := h.svc.DropProfile(); err != nil {
		t.Fatal(err)
	}

	if h.svc.SlicerProfile() != nil || h.svc.Profile() != nil {
		t.Error("the dropped profile is still used")
	}

	if _, err := os.Stat(filepath.Join(h.dir, app.ProfileFile)); !os.IsNotExist(err) {
		t.Errorf("the profile file is left: %v", err)
	}
}

func TestErrorsReadForPeople(t *testing.T) {
	for _, sentinel := range []error{app.ErrInvalid, app.ErrForbidden, app.ErrNotFound, app.ErrConflict} {
		if got := app.Message(fmt.Errorf("%w: the bed is gone", sentinel)); got != "the bed is gone" {
			t.Errorf("%v reads %q", sentinel, got)
		}
	}

	if got := app.Message(errors.New("plain")); got != "plain" {
		t.Errorf("a plain error reads %q", got)
	}
}

func TestStatusLabels(t *testing.T) {
	want := map[string]string{
		store.StatusUnconfirmed: "Waiting for you to confirm your e-mail",
		store.StatusSubmitted:   "Submitted, waiting for review",
		store.StatusChanges:     "Changes requested",
		store.StatusApproved:    "Approved, waiting for a printer",
		store.StatusPrinting:    "Printing",
		store.StatusReady:       "Ready for pickup",
		store.StatusPickedUp:    "Picked up",
		store.StatusCompleted:   "Completed",
		store.StatusRejected:    "Not accepted",
		store.StatusCanceled:    "Canceled",
		"something-new":         "something-new",
	}

	for status, label := range want {
		if got := app.StatusLabel(status); got != label {
			t.Errorf("%s reads %q, want %q", status, got, label)
		}
	}

	for _, status := range store.Statuses {
		if _, ok := want[status]; !ok {
			t.Errorf("%s has no label in this test", status)
		}
	}
}

func TestDurationsRead(t *testing.T) {
	for seconds, want := range map[int64]string{
		-5: "unknown", 0: "unknown", 1: "1m", 59: "1m", 60: "1m", 59 * 60: "59m", 3600: "1h 00m", 3600 + 5*60 + 59: "1h 05m", 26 * 3600: "26h 00m",
	} {
		if got := app.FormatDuration(seconds); got != want {
			t.Errorf("%d s reads %q, want %q", seconds, got, want)
		}
	}
}

func TestLinksComeFromTheOperatorsAddressAlone(t *testing.T) {
	cases := []struct {
		name      string
		portalURL string
		want      string
	}{
		{"the operator's address", "https://prints.example.edu/", "https://prints.example.edu"},
		{"no address", "", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, func(s *settings.Sent) { s.PortalURL = c.portalURL })

			done, err := h.svc.Submit(app.Submission{Name: "Alice Example", Email: "alice@example.edu", Accepted: true,
				Files: []app.Upload{h.upload("a.stl", "x")}})
			if err != nil {
				t.Fatal(err)
			}

			if !strings.HasPrefix(done.Link, c.want+"/r/") {
				t.Errorf("the tracking link is %q, want it under %q", done.Link, c.want)
			}
		})
	}
}

func TestSigningInNeedsMailAndAPortalAddress(t *testing.T) {
	for name, mutate := range map[string]func(*settings.Sent){
		"no mail server": func(s *settings.Sent) {},
		"no portal_url": func(s *settings.Sent) {
			s.SMTPHost, s.SMTPFrom, s.PortalURL = "mail.example.edu", "prints@example.edu", ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, mutate)
			must(h.submit("alice@example.edu", h.upload("a.stl", "x")))

			mailed, err := h.svc.StartSignIn("alice@example.edu")
			if mailed || !errors.Is(err, app.ErrInvalid) {
				t.Fatalf("got mailed %v, %v; want a refusal", mailed, err)
			}

			if h.svc.Settings().Confirming() {
				t.Error("a request waits for a confirmation mail that is never sent")
			}
		})
	}
}

// A download link is served by the portal, so it needs portal_url, and the
// module does not fall back to the local port.
func TestDownloadLinksNeedThePortalAddress(t *testing.T) {
	h := newHarness(t, func(s *settings.Sent) { s.PortalURL = "" })
	done := must(h.submit("alice@example.edu", h.upload("a.stl", "x")))

	if link, err := h.svc.DownloadLink(done.Request.ID, ""); !errors.Is(err, app.ErrInvalid) || link != "" {
		t.Fatalf("a download link without portal_url answered %q, %v", link, err)
	}

	open := newHarness(t, nil)
	done = must(open.submit("alice@example.edu", open.upload("a.stl", "x")))

	link, err := open.svc.DownloadLink(done.Request.ID, "")
	if err != nil || !strings.HasPrefix(link, "http://portal.test/dl/") {
		t.Fatalf("a download link with portal_url is %q, %v", link, err)
	}
}
