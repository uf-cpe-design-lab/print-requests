package app_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakesmtp"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// mailHarness answers a harness whose mail goes to a fake mail server, with
// staff at staff@example.edu. mutate changes the settings further.
func mailHarness(t *testing.T, mutate func(*settings.Sent)) (*harness, *fakesmtp.Server) {
	t.Helper()

	server := fakesmtp.Start(t)
	h := newHarness(t, func(s *settings.Sent) {
		s.SMTPHost, s.SMTPPort, s.SMTPFrom = server.Host, server.Port, "Print service <prints@example.edu>"
		s.StaffEmails = []string{"staff@example.edu"}

		if mutate != nil {
			mutate(s)
		}
	})

	return h, server
}

// waitFor polls until ok answers true, and fails the test after five seconds.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}

		time.Sleep(5 * time.Millisecond)
	}
}

// approved submits one request for alice with the files and approves it.
func approved(t *testing.T, h *harness, files ...app.Upload) *store.Request {
	t.Helper()

	done := must(h.submit("alice@example.edu", files...))
	must(h.svc.Decide(done.Request.ID, store.StatusApproved, "", "user:staff"))

	return must(h.svc.Find(done.Request.ID))
}

// refsOf answers every waiting part of the request as bed references.
func refsOf(request *store.Request) []app.PartRef {
	var refs []app.PartRef

	for _, part := range request.Parts {
		if part.Status == store.PartWaiting {
			refs = append(refs, app.PartRef{RequestID: request.ID, PartID: part.ID})
		}
	}

	return refs
}

// stage writes content to a file under tmp and answers its path.
func (h *harness) stage(name, content string) string {
	h.t.Helper()

	path := filepath.Join(h.dir, "tmp", "staged-"+name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}

	return path
}

// scriptFleet is a printer fleet whose answers a test sets.
type scriptFleet struct {
	mu         sync.Mutex
	printErr   error
	commandID  string
	commandErr error
	getErr     error
	name       string
	printed    []deviceapi.PrintParams
	commands   []deviceapi.CommandParams
}

func (f *scriptFleet) Print(_ context.Context, params deviceapi.PrintParams) (deviceapi.Started, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.printErr != nil {
		return deviceapi.Started{}, f.printErr
	}

	f.printed = append(f.printed, params)

	return deviceapi.Started{CommandID: f.commandID, Path: params.Path + ".landed"}, nil
}

func (f *scriptFleet) Jobs(context.Context, deviceapi.JobsParams) (deviceapi.Jobs, error) {
	return deviceapi.Jobs{}, nil
}

func (f *scriptFleet) Get(_ context.Context, params deviceapi.GetParams) (deviceapi.Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.getErr != nil {
		return deviceapi.Device{}, f.getErr
	}

	return deviceapi.Device{ID: params.ID, Name: f.name}, nil
}

func (f *scriptFleet) Command(_ context.Context, params deviceapi.CommandParams) (deviceapi.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.commands = append(f.commands, params)
	if f.commandErr != nil {
		return deviceapi.Result{}, f.commandErr
	}

	return deviceapi.Result{OK: true}, nil
}

// stockCaller answers the Materials extension's routes from a handler, and
// counts the calls per path.
type stockCaller struct {
	mu     sync.Mutex
	calls  map[string]int
	answer func(routesapi.CallParams) (routesapi.Response, error)
}

func (c *stockCaller) Call(_ context.Context, params routesapi.CallParams) (routesapi.Response, error) {
	c.mu.Lock()
	if c.calls == nil {
		c.calls = map[string]int{}
	}
	c.calls[params.Path]++
	c.mu.Unlock()

	return c.answer(params)
}

func (c *stockCaller) count(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.calls[path]
}

// spools answers a /spools page of rows.
func spools(rows []map[string]any, next *int) routesapi.Response {
	body, _ := json.Marshal(map[string]any{"spools": rows, "next": next})

	return routesapi.Response{Status: http.StatusOK, Body: body}
}

// fakeEstimator slices nothing: a file whose name holds "fail" fails, one
// ending in .step is not supported, and any other takes ten minutes and ten
// grams per copy.
type fakeEstimator struct {
	mu    sync.Mutex
	ready bool
	why   string
	jobs  []app.EstimateJob
}

func (e *fakeEstimator) Supported(name string) bool { return !strings.HasSuffix(name, ".step") }

func (e *fakeEstimator) Estimate(_ context.Context, job app.EstimateJob) (app.EstimateResult, error) {
	e.mu.Lock()
	e.jobs = append(e.jobs, job)
	e.mu.Unlock()

	if strings.Contains(job.Name, "fail") {
		return app.EstimateResult{}, errors.New("estimate: the slicer could not read the model")
	}

	return app.EstimateResult{Seconds: int64(600 * job.Copies), Grams: float64(10 * job.Copies), Detail: "sliced"}, nil
}

func (e *fakeEstimator) Ready(context.Context) (bool, string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	return e.ready, e.why
}

func (e *fakeEstimator) seen() []app.EstimateJob {
	e.mu.Lock()
	defer e.mu.Unlock()

	return append([]app.EstimateJob(nil), e.jobs...)
}

// bgcode answers a binary G-code file with the metadata blocks given, one
// plain and the rest deflated, and a G-code block the reader skips.
func bgcode(metadata ...string) []byte {
	var buf bytes.Buffer

	buf.WriteString("GCDE")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // CRC32 after each block

	block := func(kind uint16, data []byte, deflate bool) {
		payload, compression := data, uint16(0)

		if deflate {
			var z bytes.Buffer
			w := zlib.NewWriter(&z)
			_, _ = w.Write(data)
			_ = w.Close()
			payload, compression = z.Bytes(), 1
		}

		start := buf.Len()
		_ = binary.Write(&buf, binary.LittleEndian, kind)
		_ = binary.Write(&buf, binary.LittleEndian, compression)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(data)))

		if compression != 0 {
			_ = binary.Write(&buf, binary.LittleEndian, uint32(len(payload)))
		}

		buf.Write([]byte{0, 0})
		buf.Write(payload)
		_ = binary.Write(&buf, binary.LittleEndian, crc32.ChecksumIEEE(buf.Bytes()[start:]))
	}

	for i, text := range metadata {
		kind := uint16(3) // printer metadata
		if i == 0 {
			kind = 0 // file metadata
		}

		block(kind, []byte(text), i > 0)
	}

	block(1, []byte("heatshrink-packed G-code the reader skips"), false)

	return buf.Bytes()
}

// signIn asks for a sign-in link and answers its secret, read from the mail
// the fake server got, since the link goes nowhere else.
func signIn(t *testing.T, h *harness, server *fakesmtp.Server, email string) string {
	t.Helper()

	if mailed, err := h.svc.StartSignIn(email); err != nil || !mailed {
		t.Fatalf("StartSignIn answered mailed %v, %v", mailed, err)
	}

	for range 5 {
		if match := signinLink.FindStringSubmatch(server.Next(t, mailWait).Body()); match != nil {
			return match[1]
		}
	}

	t.Fatal("no sign-in mail arrived")

	return ""
}
