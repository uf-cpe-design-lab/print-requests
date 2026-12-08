package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/estimate"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakematerials"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakesmtp"
	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// host answers the calls a module makes to other modules, as the server
// does: the Materials extension and Server slicing when the test gives
// them, and "not available" for any other.
type host struct {
	materials app.Caller
	slicing   app.Caller
}

// call answers routes.call for the fake modules.
func (h host) call(ctx context.Context, call wirerpc.Call) (any, error) {
	var params routesapi.CallParams
	if err := json.Unmarshal(call.Params, &params); err != nil {
		return nil, err
	}

	var target app.Caller

	switch params.Module {
	case app.MaterialsModule:
		target = h.materials
	case estimate.SlicingModule:
		target = h.slicing
	}

	if target != nil {
		answer, err := target.Call(ctx, params)
		if err == nil {
			return answer, nil
		}
	}

	return nil, &wirerpc.Error{Code: routesapi.CodeCallUnavailable, Message: "the module is not available"}
}

// newModule answers a module as run makes it, on a wire connection to a
// fake server. The fake serves no event stream, so the module's follower
// retries until the test ends.
func newModule(t *testing.T, server host) *module {
	t.Helper()

	child, parent := net.Pipe()
	live, stop := context.WithCancel(context.Background())

	conn, err := wirerpc.NewConn(child, wirerpc.Options{Role: wirerpc.RoleChild})
	if err != nil {
		t.Fatal(err)
	}

	peer, err := wirerpc.NewConn(parent, wirerpc.Options{Role: wirerpc.RoleHost,
		Methods: wirerpc.Methods{routesapi.MethodCall: server.call}})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup

	for _, c := range []*wirerpc.Conn{conn, peer} {
		wg.Add(1)

		go func() {
			defer wg.Done()

			_ = c.Serve(live)
		}()
	}

	t.Cleanup(func() {
		stop()
		wg.Wait()
	})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	m := &module{ctx: ctx, conn: conn, live: &settings.Live{}}
	m.mailer = mail.New(ctx, m.live.Get, t.Logf)

	return m
}

func sent() settings.Sent {
	return settings.Sent{
		ServiceName: "Example print service", AllowedDomains: []string{"Example.edu"},
		RequireConfirmation: true, PickupStep: true, MaxUploadMiB: 50, MaxFiles: 5, SMTPPort: 587,
	}
}

// freePort answers a TCP port nothing listens on now.
func freePort(t *testing.T) int {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	return port
}

func TestConfigureRefusesWhatItCannotWorkWith(t *testing.T) {
	m := newModule(t, host{})

	bad := sent()
	bad.MaxUploadMiB = 0

	if err := m.configure(context.Background(), bad, wirerpc.Grants{Data: t.TempDir()}); err == nil {
		t.Fatal("max_upload_mib 0 was taken")
	}

	if err := m.configure(context.Background(), sent(), wirerpc.Grants{}); err == nil || !strings.Contains(err.Error(), "data directory") {
		t.Fatalf("no data directory answered %v", err)
	}

	if m.svc != nil || m.staff.Load() != nil {
		t.Fatal("a refused configure started the service")
	}
}

func TestConfigureWithoutAPortalPortSaysSo(t *testing.T) {
	m := newModule(t, host{})

	if err := m.configure(context.Background(), sent(), wirerpc.Grants{Data: t.TempDir()}); err != nil {
		t.Fatal(err)
	}

	if m.svc == nil || m.staff.Load() == nil {
		t.Fatal("the service did not start")
	}

	if m.port != 0 || !strings.Contains(m.portalErr, "no port") {
		t.Fatalf("port %d, error %q", m.port, m.portalErr)
	}

	if m.svc.Estimator != nil {
		t.Fatal("estimates are on without an estimate storage")
	}

	if got := m.live.Get(); got.ServiceName != "Example print service" || got.AllowedDomains[0] != "example.edu" {
		t.Fatalf("the settings were not kept as read: %+v", got)
	}
}

func TestConfigureWithAPortalPort(t *testing.T) {
	m := newModule(t, host{})
	port := freePort(t)

	values := sent()
	values.EstimateStorage = "scratch"

	grants := wirerpc.Grants{Data: t.TempDir(), Listen: map[string]wirerpc.ListenGrant{"portal": {Network: "tcp", Port: port}}}
	if err := m.configure(context.Background(), values, grants); err != nil {
		t.Fatal(err)
	}

	m.mu.Lock()
	portalErr := m.portalErr
	m.mu.Unlock()

	if m.port != port || portalErr != "" {
		t.Fatalf("port %d, error %q", m.port, portalErr)
	}

	if m.svc.Estimator == nil || m.svc.WriteProject == nil {
		t.Fatal("an estimate storage did not turn estimates on, or projects are off")
	}

	// The portal answers on the granted port.
	deadline := time.Now().Add(5 * time.Second)

	for {
		response, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/healthz")
		if err == nil {
			response.Body.Close()

			if response.StatusCode != http.StatusOK {
				t.Fatalf("the portal answered %d", response.StatusCode)
			}

			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("the portal never answered: %v", err)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func TestASecondConfigureChangesTheSettingsOnly(t *testing.T) {
	m := newModule(t, host{})

	if err := m.configure(context.Background(), sent(), wirerpc.Grants{Data: t.TempDir()}); err != nil {
		t.Fatal(err)
	}

	svc := m.svc

	changed := sent()
	changed.ServiceName = ""
	changed.PickupStep = false

	// The data directory is not asked for again.
	if err := m.configure(context.Background(), changed, wirerpc.Grants{}); err != nil {
		t.Fatal(err)
	}

	if m.svc != svc {
		t.Fatal("a second configure started a second service")
	}

	if got := svc.Settings(); got.ServiceName != "Print service" || got.PickupStep {
		t.Fatalf("the service reads %+v", got)
	}
}

func TestTheStaffRoutesWaitForConfigure(t *testing.T) {
	m := newModule(t, host{})

	rec := httptest.NewRecorder()
	m.serveStaff(rec, httptest.NewRequest(http.MethodGet, "/status", nil))

	var problem map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &problem)

	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || problem["code"] != "print-requests/STARTING" {
		t.Fatalf("before configure: %d %v", rec.Code, problem)
	}

	if err := m.configure(context.Background(), sent(), wirerpc.Grants{Data: t.TempDir()}); err != nil {
		t.Fatal(err)
	}

	// The routes answer nobody the host did not sign in.
	rec = httptest.NewRecorder()
	m.serveStaff(rec, httptest.NewRequest(http.MethodGet, "/status", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("a request without a principal answered %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	m.serveStaff(rec, signedIn(t, httptest.NewRequest(http.MethodGet, "/status", nil)))

	var status map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &status)

	if rec.Code != http.StatusOK || status["version"] != string(release) {
		t.Fatalf("after configure: %d %v", rec.Code, status)
	}

	rec = httptest.NewRecorder()
	m.serveStaff(rec, signedIn(t, httptest.NewRequest(http.MethodGet, "/requests", nil)))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"requests":[]`) {
		t.Fatalf("the board answered %d %s", rec.Code, rec.Body)
	}
}

func TestStatusTellsHowTheModuleIsSetUp(t *testing.T) {
	m := newModule(t, host{materials: fakematerials.Stock(), slicing: &fakeSlicing{slicers: []string{"2.9.6"}}})

	values := sent()
	values.EstimateStorage = "scratch"
	values.SMTPHost, values.SMTPFrom, values.CameraToken = "127.0.0.1", "Print service <prints@example.com>", "camera-secret"
	values.PortalURL = "https://print.example.edu"

	// The mail check runs in the background; its port refuses, so it only
	// stores an error.
	values.SMTPPort = freePort(t)

	if err := m.configure(context.Background(), values, wirerpc.Grants{Data: t.TempDir()}); err != nil {
		t.Fatal(err)
	}

	status := m.status()

	checks := map[string]bool{
		"version":    status["version"] == string(release),
		"mail":       status["mail"] == true,
		"confirming": status["confirming"] == true,
		"cameras":    status["cameras"] == true,
		"materials":  status["materials"] == true,
		"estimates":  status["estimates"] == true,
	}

	for name, ok := range checks {
		if !ok {
			t.Errorf("%s is wrong: %v", name, status)
		}
	}

	if domains, _ := status["allowed_domains"].([]string); len(domains) != 1 || domains[0] != "example.edu" {
		t.Errorf("allowed domains %v", status["allowed_domains"])
	}

	if note, _ := status["materials_note"].(string); note != "" {
		t.Errorf("materials note %q with spools in stock", note)
	}

	if note, _ := status["estimates_note"].(string); !strings.Contains(note, "2.9.6") {
		t.Errorf("estimates note %q", note)
	}

	if profile, _ := status["profile"].(*store.Profile); profile != nil {
		t.Errorf("a profile is reported before one was uploaded: %+v", profile)
	}

	if text, _ := status["portal_error"].(string); text == "" {
		t.Error("the missing portal port is not reported")
	}
}

func TestCheckMailKeepsTheLastProblem(t *testing.T) {
	m := newModule(t, host{})

	values, err := settings.Read(settings.Sent{
		MaxUploadMiB: 10, MaxFiles: 5, SMTPHost: "127.0.0.1", SMTPPort: freePort(t), SMTPFrom: "prints@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}

	m.checkMail(values)

	if text := m.mailErr.Load(); text == nil || !strings.Contains(*text, "connect") {
		t.Fatalf("a refused port left %v", text)
	}

	server := fakesmtp.Start(t)
	values.SMTPHost, values.SMTPPort = server.Host, server.Port

	m.checkMail(values)

	if text := m.mailErr.Load(); text != nil {
		t.Fatalf("a working mail server left the error %q", *text)
	}
}

func TestStatusWithoutTheOtherExtensions(t *testing.T) {
	m := newModule(t, host{})

	values := sent()
	values.EstimateStorage = "scratch"

	if err := m.configure(context.Background(), values, wirerpc.Grants{Data: t.TempDir()}); err != nil {
		t.Fatal(err)
	}

	status := m.status()

	if status["materials"] != false || !strings.Contains(status["materials_note"].(string), "not installed") {
		t.Errorf("materials %v: %q", status["materials"], status["materials_note"])
	}

	if status["estimates"] != false || !strings.Contains(status["estimates_note"].(string), "Install the Server slicing extension") {
		t.Errorf("estimates %v: %q", status["estimates"], status["estimates_note"])
	}

	if status["mail"] != false || status["confirming"] != false || status["cameras"] != false {
		t.Errorf("mail, confirming or cameras is on without settings: %v", status)
	}
}

func TestAPortalPortInUseIsReported(t *testing.T) {
	m := newModule(t, host{})

	taken, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()

	port := taken.Addr().(*net.TCPAddr).Port
	grants := wirerpc.Grants{Data: t.TempDir(), Listen: map[string]wirerpc.ListenGrant{"portal": {Network: "tcp", Port: port}}}

	if err = m.configure(context.Background(), sent(), grants); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)

	for {
		m.mu.Lock()
		text := m.portalErr
		m.mu.Unlock()

		if text != "" {
			if !strings.Contains(text, "portal") {
				t.Fatalf("the portal error reads %q", text)
			}

			return
		}

		if time.Now().After(deadline) {
			t.Fatal("a port in use was not reported")
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func TestADataDirectoryThatIsAFileIsRefused(t *testing.T) {
	m := newModule(t, host{})
	file := writeFile(t, "not-a-directory", "x")

	if err := m.configure(context.Background(), sent(), wirerpc.Grants{Data: file}); err == nil {
		t.Fatal("a file was taken as the data directory")
	}

	if m.svc != nil {
		t.Fatal("the service started without its records")
	}
}

// signedIn answers the request with the principal the host would have put in
// it. routesapi keeps the way it does that to itself, so the context comes from
// a request the SDK built.
func signedIn(t *testing.T, req *http.Request) *http.Request {
	t.Helper()

	held, err := routesapi.Request{Method: http.MethodGet, Path: "/", Principal: "user:tester"}.HTTP(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	return req.WithContext(held.Context())
}
