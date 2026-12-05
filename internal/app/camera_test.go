package app_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/event"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
)

// core is a fake of the server's camera API.
type core struct {
	server    *httptest.Server
	snapshots atomic.Int32
	snapshot  func(w http.ResponseWriter, name string)
}

func newCore(t *testing.T) *core {
	t.Helper()

	c := &core{snapshot: func(w http.ResponseWriter, _ string) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("JPEG frame"))
	}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/cameras", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer camera-secret" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[
			{"name":"side","device_id":"mk4-1","serving":false,"snapshot":true},
			{"name":"top view","device_id":"mk4-1","serving":true,"snapshot":true},
			{"name":"stream only","device_id":"xl-1","serving":true,"snapshot":false},
			{"name":"loose","device_id":"","snapshot":true}]}`))
	})
	mux.HandleFunc("GET /api/v1/cameras/{name}/snapshot", func(w http.ResponseWriter, r *http.Request) {
		c.snapshots.Add(1)
		c.snapshot(w, r.PathValue("name"))
	})

	c.server = httptest.NewServer(mux)
	t.Cleanup(c.server.Close)

	return c
}

func cameraHarness(t *testing.T, c *core, token string) *harness {
	t.Helper()

	return newHarness(t, func(s *settings.Sent) { s.CameraToken, s.CoreURL = token, c.server.URL+"/" })
}

func TestASnapshotComesFromThePrintersCamera(t *testing.T) {
	c := newCore(t)

	var name string
	c.snapshot = func(w http.ResponseWriter, got string) {
		name = got
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("JPEG frame"))
	}

	h := cameraHarness(t, c, "camera-secret")
	ctx := context.Background()

	frame := must(h.svc.Snapshot(ctx, "mk4-1"))
	if string(frame.Bytes) != "JPEG frame" || frame.MediaType != "image/jpeg" || name != "top view" {
		t.Fatalf("got %q %q from %q, want the serving camera", frame.Bytes, frame.MediaType, name)
	}

	// Many tracking pages cost one snapshot every few seconds.
	must(h.svc.Snapshot(ctx, "mk4-1"))

	if n := c.snapshots.Load(); n != 1 {
		t.Fatalf("the core was asked %d times", n)
	}

	for _, device := range []string{"xl-1", "unknown", ""} {
		if _, err := h.svc.Snapshot(ctx, device); !errors.Is(err, app.ErrNoCamera) {
			t.Errorf("%q answered %v", device, err)
		}
	}
}

func TestASnapshotNeedsTheCameraToken(t *testing.T) {
	c := newCore(t)

	if _, err := cameraHarness(t, c, "").svc.Snapshot(context.Background(), "mk4-1"); !errors.Is(err, app.ErrNoCamera) {
		t.Fatalf("without a token got %v", err)
	}

	if _, err := cameraHarness(t, c, "wrong").svc.Snapshot(context.Background(), "mk4-1"); err == nil || errors.Is(err, app.ErrNoCamera) {
		t.Fatalf("a refused token answered %v", err)
	}
}

func TestASnapshotThatIsNotAPictureIsRefused(t *testing.T) {
	cases := []struct {
		name     string
		snapshot func(w http.ResponseWriter, _ string)
		noCamera bool
	}{
		{"no frame yet", func(w http.ResponseWriter, _ string) { w.WriteHeader(http.StatusNoContent) }, true},
		{"not an image", func(w http.ResponseWriter, _ string) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>"))
		}, false},
		{"an error", func(w http.ResponseWriter, _ string) { w.WriteHeader(http.StatusBadGateway) }, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCore(t)
			c.snapshot = tc.snapshot

			_, err := cameraHarness(t, c, "camera-secret").svc.Snapshot(context.Background(), "mk4-1")
			if err == nil || errors.Is(err, app.ErrNoCamera) != tc.noCamera {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestACoreThatCannotBeReachedIsAnError(t *testing.T) {
	c := newCore(t)
	h := cameraHarness(t, c, "camera-secret")
	c.server.Close()

	if _, err := h.svc.Snapshot(context.Background(), "mk4-1"); err == nil || errors.Is(err, app.ErrNoCamera) {
		t.Fatalf("got %v", err)
	}
}

func TestTheTrackingPageNamesThePrinterThatPrints(t *testing.T) {
	h := newHarness(t, func(s *settings.Sent) { s.CameraToken = "camera-secret" })
	fleet := &scriptFleet{name: "Front MK4"}
	h.svc.Fleet = fleet

	request := approved(t, h, h.upload("a.stl", "x"))
	bed := must(h.svc.SaveBed("", app.BedInput{Parts: refsOf(request)}, "user:staff"))
	attach(t, h, bed, "M486 S0 A\"a.stl\"\n")
	must(h.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff"))

	if h.svc.PrintingDevice(request.ID) != "" {
		t.Fatal("a bed on its way counts as printing")
	}

	h.svc.JobStarted("mk4-1", event.JobStarted{JobID: "job-1", Started: h.clock})

	current := must(h.svc.Find(request.ID))
	if view := h.svc.PublicView(current, true); view.Printer != "Front MK4" || !view.Camera {
		t.Fatalf("the page names %q, camera %v", view.Printer, view.Camera)
	}

	if view := h.svc.PublicView(current, false); view.Printer != "" {
		t.Fatalf("without a camera the page names %q", view.Printer)
	}

	fleet.mu.Lock()
	fleet.getErr = errors.New("offline")
	fleet.mu.Unlock()

	if view := h.svc.PublicView(current, true); view.Printer != "" {
		t.Fatalf("an unknown printer is named %q", view.Printer)
	}
}
