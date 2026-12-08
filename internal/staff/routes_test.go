package staff_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/estimate"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakematerials"
	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/staff"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

const cubeSTL = `solid cube
facet normal 0 0 -1
outer loop
vertex 0 0 0
vertex 10 10 0
vertex 10 0 0
endloop
endfacet
facet normal 0 0 -1
outer loop
vertex 0 0 0
vertex 0 10 0
vertex 10 10 0
endloop
endfacet
facet normal 0 0 1
outer loop
vertex 0 0 10
vertex 10 0 10
vertex 10 10 10
endloop
endfacet
endsolid cube
`

// printers takes prints and commands and records them.
type printers struct {
	mu       sync.Mutex
	printErr error
	printed  []deviceapi.PrintParams
	commands []deviceapi.CommandParams
}

func (p *printers) Print(_ context.Context, params deviceapi.PrintParams) (deviceapi.Started, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.printErr != nil {
		return deviceapi.Started{}, p.printErr
	}

	p.printed = append(p.printed, params)

	return deviceapi.Started{TransferID: "t", Path: params.Path}, nil
}

func (p *printers) Jobs(context.Context, deviceapi.JobsParams) (deviceapi.Jobs, error) {
	return deviceapi.Jobs{}, nil
}

func (p *printers) Get(_ context.Context, params deviceapi.GetParams) (deviceapi.Device, error) {
	return deviceapi.Device{ID: params.ID}, nil
}

func (p *printers) Command(_ context.Context, params deviceapi.CommandParams) (deviceapi.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.commands = append(p.commands, params)

	return deviceapi.Result{OK: true}, nil
}

// slicer estimates every file at an hour a copy.
type slicer struct{}

func (slicer) Supported(string) bool { return true }

func (slicer) Estimate(_ context.Context, job app.EstimateJob) (app.EstimateResult, error) {
	return app.EstimateResult{Seconds: 3600 * int64(job.Copies), Grams: 10}, nil
}

func (slicer) Ready(context.Context) (bool, string) { return true, "" }

// callerFunc is a Materials extension made of one function.
type callerFunc func(routesapi.CallParams) (routesapi.Response, error)

func (f callerFunc) Call(_ context.Context, p routesapi.CallParams) (routesapi.Response, error) {
	return f(p)
}

type rig struct {
	t       *testing.T
	handler http.Handler
	svc     *app.Service
	dir     string
	fleet   *printers
}

func newRig(t *testing.T, change func(*app.Service)) *rig {
	t.Helper()

	r := &rig{t: t, dir: t.TempDir(), fleet: &printers{}}

	st, err := store.Open(r.dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}

	values, err := settings.Read(settings.Sent{ServiceName: "Test service", MaxUploadMiB: 10, MaxFiles: 5, SMTPPort: 587, PickupStep: true, PortalURL: "http://portal.test"})
	if err != nil {
		t.Fatal(err)
	}

	live := &settings.Live{}
	live.Set(values)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	r.svc = &app.Service{Store: st, Mail: mail.New(ctx, live.Get, t.Logf), Settings: live.Get, Log: t.Logf,
		Calls: fakematerials.Stock(), Fleet: r.fleet}

	if change != nil {
		change(r.svc)
	}

	r.handler = staff.New(r.svc, func() map[string]any { return map[string]any{"version": "0.1.0", "mail": false} })

	return r
}

// send serves one request as the host passes it on.
// send runs a request the way the host does, for a signed-in person unless the
// request names another principal.
func (r *rig) send(request routesapi.Request) (*httptest.ResponseRecorder, map[string]any) {
	r.t.Helper()

	if request.Principal == "" {
		request.Principal = "user:tester"
	}

	return r.dispatch(request)
}

// dispatch runs a request exactly as given, with no principal when it names none.
func (r *rig) dispatch(request routesapi.Request) (*httptest.ResponseRecorder, map[string]any) {
	r.t.Helper()

	inner, err := request.HTTP(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	r.handler.ServeHTTP(rec, inner)

	var answer map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &answer)

	return rec, answer
}

// as sends a JSON body for a principal.
func (r *rig) as(principal, method, path string, body any) (int, map[string]any) {
	r.t.Helper()

	var raw []byte

	switch b := body.(type) {
	case nil:
	case string:
		raw = []byte(b)
	default:
		raw, _ = json.Marshal(b)
	}

	path, query, _ := strings.Cut(path, "?")
	rec, answer := r.send(routesapi.Request{Method: method, Path: path, Query: query, Body: raw, Principal: principal})

	return rec.Code, answer
}

// stage writes a file where the host stages a body, and answers its path
// relative to the data directory.
func (r *rig) stage(name, content string) string {
	r.t.Helper()

	if err := os.MkdirAll(filepath.Join(r.dir, "staged"), 0o750); err != nil {
		r.t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(r.dir, "staged", name), []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}

	return "staged/" + name
}

// request submits a request of bracket.stl and knob.stl for email.
func (r *rig) request(email string) *store.Request {
	r.t.Helper()

	var uploads []app.Upload

	for _, name := range []string{"bracket.stl", "knob.stl"} {
		path := filepath.Join(r.dir, "tmp", fmt.Sprintf("%d-%s", time.Now().UnixNano(), name))
		if err := os.WriteFile(path, []byte(cubeSTL), 0o600); err != nil {
			r.t.Fatal(err)
		}

		uploads = append(uploads, app.Upload{Name: name, Temp: path, Size: int64(len(cubeSTL))})
	}

	done, err := r.svc.Submit(app.Submission{
		Name: "Alice Example", Email: email, Accepted: true, Files: uploads,
		All: map[string]any{"material": []any{"Prusament PLA Jet Black"}},
	})
	if err != nil {
		r.t.Fatal(err)
	}

	return done.Request
}

func (r *rig) approve(id string) {
	r.t.Helper()

	if _, err := r.svc.Decide(id, store.StatusApproved, "", "user:reviewer"); err != nil {
		r.t.Fatal(err)
	}
}

func refs(request *store.Request) []map[string]string {
	var out []map[string]string
	for _, part := range request.Parts {
		out = append(out, map[string]string{"request_id": request.ID, "part_id": part.ID})
	}

	return out
}

const labelled = "M486 S0 A\"bracket.stl id:0 copy 0\"\nM486 S1 A\"knob.stl id:1 copy 0\"\n; printer_model = MK4S\n" +
	"; estimated printing time (normal mode) = 2h 0m 0s\n; filament used [g] = 30\n"

func problemCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	if rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("a refusal is %q, not problem+json", rec.Header().Get("Content-Type"))
	}

	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)

	return body.Code
}

func TestStatusAndUnknownRoutes(t *testing.T) {
	r := newRig(t, nil)

	if code, answer := r.as("", http.MethodGet, "/status", nil); code != http.StatusOK || answer["version"] != "0.1.0" {
		t.Errorf("status answered %d %v", code, answer)
	}

	rec, answer := r.send(routesapi.Request{Method: http.MethodGet, Path: "/nowhere"})
	if rec.Code != http.StatusNotFound || problemCode(t, rec) != "print-requests/NOT_FOUND" || !strings.Contains(fmt.Sprint(answer["detail"]), "GET /nowhere") {
		t.Errorf("an unknown route answered %d %v", rec.Code, answer)
	}
}

func TestRequestDecisionsFollowTheRules(t *testing.T) {
	r := newRig(t, nil)
	request := r.request("alice@example.edu")
	path := "/requests/" + request.ID

	code, list := r.as("", http.MethodGet, "/requests", nil)
	if rows, _ := list["requests"].([]any); code != http.StatusOK || len(rows) != 1 || len(list["statuses"].([]any)) != len(store.Statuses) {
		t.Fatalf("the board answered %d %v", code, list)
	}

	code, view := r.as("", http.MethodGet, path, nil)
	if code != http.StatusOK || view["label"] != "#0001" || view["status"] != store.StatusSubmitted || view["email"] != "alice@example.edu" {
		t.Fatalf("the request answered %d %v", code, view)
	}

	if code, _ = r.as("", http.MethodGet, "/requests/nope", nil); code != http.StatusNotFound {
		t.Errorf("an unknown request answered %d", code)
	}

	steps := []struct {
		status, message string
		code            int
	}{
		{store.StatusChanges, "", http.StatusBadRequest},
		{store.StatusChanges, "Scale it to millimetres", http.StatusOK},
		{store.StatusSubmitted, "", http.StatusOK},
		{store.StatusApproved, "", http.StatusOK},
		{store.StatusPickedUp, "", http.StatusConflict},
		{store.StatusReady, "", http.StatusOK},
		{store.StatusPickedUp, "", http.StatusOK},
		{store.StatusCompleted, "", http.StatusConflict},
		{store.StatusReady, "", http.StatusOK},
		{store.StatusApproved, "", http.StatusOK},
		{store.StatusPrinting, "", http.StatusConflict},
		{store.StatusRejected, "", http.StatusBadRequest},
		{store.StatusRejected, "Too large for our printers", http.StatusOK},
		{store.StatusApproved, "", http.StatusConflict},
		{store.StatusSubmitted, "", http.StatusOK},
		{store.StatusCanceled, "", http.StatusOK},
		{store.StatusApproved, "", http.StatusConflict},
		{store.StatusSubmitted, "", http.StatusOK},
		{"bogus", "", http.StatusConflict},
	}

	for i, step := range steps {
		rec, answer := r.send(routesapi.Request{Method: http.MethodPost, Path: path + "/decision", Principal: "user:reviewer",
			Body: []byte(fmt.Sprintf(`{"status":%q,"message":%q}`, step.status, step.message))})

		if rec.Code != step.code {
			t.Fatalf("step %d to %s answered %d, want %d: %v", i, step.status, rec.Code, step.code, answer)
		}

		switch rec.Code {
		case http.StatusOK:
			timeline, _ := answer["timeline"].([]any)
			last, _ := timeline[len(timeline)-1].(map[string]any)

			if answer["status"] != step.status || last["who"] != "user:reviewer" {
				t.Fatalf("step %d: status %v by %v", i, answer["status"], last["who"])
			}
		case http.StatusConflict:
			if problemCode(t, rec) != "print-requests/CONFLICT" {
				t.Errorf("step %d: code %s", i, rec.Body)
			}
		case http.StatusBadRequest:
			if problemCode(t, rec) != "print-requests/INVALID" {
				t.Errorf("step %d: code %s", i, rec.Body)
			}
		}
	}

	if code, _ = r.as("", http.MethodPost, path+"/decision", "not json"); code != http.StatusBadRequest {
		t.Errorf("a body that is not JSON answered %d", code)
	}

	if code, _ = r.as("", http.MethodPost, "/requests/nope/decision", map[string]string{"status": "approved"}); code != http.StatusNotFound {
		t.Errorf("a decision on an unknown request answered %d", code)
	}
}

func TestCommentsAssignEstimateAndDownload(t *testing.T) {
	r := newRig(t, nil)
	request := r.request("alice@example.edu")
	path := "/requests/" + request.ID

	lastEntry := func(answer map[string]any) map[string]any {
		timeline, _ := answer["timeline"].([]any)
		last, _ := timeline[len(timeline)-1].(map[string]any)

		return last
	}

	code, answer := r.as("user:reviewer", http.MethodPost, path+"/comments", map[string]any{"text": "Printing tomorrow", "public": true})
	if last := lastEntry(answer); code != http.StatusOK || last["kind"] != store.EntryComment || last["who"] != "user:reviewer" {
		t.Errorf("a public comment answered %d %v", code, last)
	}

	code, answer = r.as("user:planner", http.MethodPost, path+"/comments", map[string]any{"text": "Check the walls"})
	if last := lastEntry(answer); code != http.StatusOK || last["kind"] != store.EntryNote || last["who"] != "user:planner" {
		t.Errorf("a private comment answered %d %v", code, last)
	}

	for _, body := range []any{map[string]any{"text": " "}, "{"} {
		if code, _ = r.as("", http.MethodPost, path+"/comments", body); code != http.StatusBadRequest {
			t.Errorf("comment %v answered %d", body, code)
		}
	}

	if code, answer = r.as("", http.MethodPost, path+"/assign", map[string]string{"assignee": "Dana Example"}); code != http.StatusOK || answer["assignee"] != "Dana Example" {
		t.Errorf("assign answered %d %v", code, answer["assignee"])
	}

	code, answer = r.as("user:reviewer", http.MethodPost, path+"/estimate", map[string]any{"seconds": 5400, "grams": 42.5, "detail": "two plates"})
	estimated, _ := answer["estimate"].(map[string]any)

	if code != http.StatusOK || estimated["state"] != store.EstimateManual || estimated["seconds"] != 5400.0 || estimated["by"] != "user:reviewer" {
		t.Errorf("estimate answered %d %v", code, estimated)
	}

	for _, body := range []map[string]any{{"seconds": -1}, {"grams": 1e6}, {"seconds": 91 * 24 * 3600}} {
		if code, _ = r.as("", http.MethodPost, path+"/estimate", body); code != http.StatusBadRequest {
			t.Errorf("estimate %v answered %d", body, code)
		}
	}

	if code, answer = r.as("", http.MethodPost, path+"/download", nil); code != http.StatusOK || !strings.Contains(fmt.Sprint(answer["url"]), "/dl/") {
		t.Errorf("download answered %d %v", code, answer)
	}

	if code, answer = r.as("", http.MethodPost, path+"/download", map[string]string{"file_id": request.Files[0].ID}); code != http.StatusOK {
		t.Errorf("download of one file answered %d %v", code, answer)
	}

	if code, _ = r.as("", http.MethodPost, path+"/download", map[string]string{"file_id": "nope"}); code != http.StatusNotFound {
		t.Errorf("download of an unknown file answered %d", code)
	}

	for _, route := range []string{"/assign", "/estimate", "/download"} {
		if code, _ = r.as("", http.MethodPost, path+route, "{"); code != http.StatusBadRequest {
			t.Errorf("%s with a cut body answered %d", route, code)
		}
	}
}

func TestEditPartsRoute(t *testing.T) {
	r := newRig(t, nil)
	request := r.request("alice@example.edu")
	path := "/requests/" + request.ID + "/parts"

	code, answer := r.as("user:reviewer", http.MethodPatch, path, map[string]any{
		"materials": []string{"Prusament PLA Galaxy Black", "*"},
		"parts": []map[string]any{
			{"name": "spacer", "copies": 2, "materials": []string{"Prusament PETG Clear"}},
			{"id": request.Parts[1].ID, "dropped": true},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("edit answered %d %v", code, answer)
	}

	parts, _ := answer["parts"].([]any)
	options, _ := answer["options"].(map[string]any)

	if len(parts) != 4 || parts[1].(map[string]any)["status"] != store.PartDropped || fmt.Sprint(options["materials"]) != "[Prusament PLA Galaxy Black *]" {
		t.Fatalf("parts %v options %v", parts, options)
	}

	refusals := []struct {
		body any
		code int
	}{
		{map[string]any{"materials": []string{"Unobtainium"}}, http.StatusBadRequest},
		{map[string]any{"parts": []map[string]any{{"id": "nope", "name": "x"}}}, http.StatusNotFound},
		{map[string]any{"parts": []map[string]any{{"copies": 1}}}, http.StatusBadRequest},
		{"[", http.StatusBadRequest},
	}

	for _, refusal := range refusals {
		if code, answer = r.as("", http.MethodPatch, path, refusal.body); code != refusal.code {
			t.Errorf("%v answered %d %v", refusal.body, code, answer)
		}
	}
}

func TestAutoEstimateRoute(t *testing.T) {
	off := newRig(t, nil)
	request := off.request("alice@example.edu")

	if code, answer := off.as("", http.MethodPost, "/requests/"+request.ID+"/estimate/auto", nil); code != http.StatusConflict {
		t.Errorf("estimates off answered %d %v", code, answer)
	}

	r := newRig(t, func(svc *app.Service) { svc.Estimator = slicer{} })
	request = r.request("alice@example.edu")

	code, answer := r.as("", http.MethodPost, "/requests/"+request.ID+"/estimate/auto", nil)
	if code != http.StatusOK || answer["estimate"] == nil {
		t.Fatalf("auto estimate answered %d %v", code, answer)
	}

	deadline := time.Now().Add(10 * time.Second)

	for {
		found, err := r.svc.Find(request.ID)
		if err != nil {
			t.Fatal(err)
		}

		if found.Estimate != nil && found.Estimate.State == store.EstimateDone {
			if found.Estimate.Seconds != 7200 {
				t.Errorf("the estimate is %+v", found.Estimate)
			}

			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("the estimate is still %+v", found.Estimate)
		}

		time.Sleep(10 * time.Millisecond)
	}

	if code, _ = r.as("", http.MethodPost, "/requests/nope/estimate/auto", nil); code != http.StatusNotFound {
		t.Errorf("an unknown request answered %d", code)
	}
}

func TestStaffAttachAFileThroughAStagedBody(t *testing.T) {
	r := newRig(t, nil)
	request := r.request("alice@example.edu")
	path := "/requests/" + request.ID + "/files"

	staged := r.stage("model-1", cubeSTL)

	rec, answer := r.send(routesapi.Request{Method: http.MethodPut, Path: path, Query: "name=lid.stl&copies=2", BodyFile: staged, Principal: "user:reviewer"})
	if rec.Code != http.StatusOK {
		t.Fatalf("upload answered %d %v", rec.Code, answer)
	}

	files, _ := answer["files"].([]any)
	added, _ := files[len(files)-1].(map[string]any)

	if len(files) != 3 || added["name"] != "lid.stl" || added["added_by"] != "user:reviewer" || added["path"] != nil {
		t.Errorf("the added file reads %v", added)
	}

	if _, err := os.Stat(filepath.Join(r.dir, staged)); !os.IsNotExist(err) {
		t.Error("the staged body was not moved")
	}

	// A refused upload leaves no staged file behind.
	for _, query := range []string{"name=lid.exe", "name=lid.stl&copies=0"} {
		staged = r.stage("model-2", cubeSTL)

		if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: path, Query: query, BodyFile: staged}); rec.Code != http.StatusBadRequest {
			t.Errorf("%s answered %d", query, rec.Code)
		}

		if _, err := os.Stat(filepath.Join(r.dir, staged)); !os.IsNotExist(err) {
			t.Errorf("%s left the staged body", query)
		}
	}

	staged = r.stage("model-3", cubeSTL)
	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: "/requests/nope/files", Query: "name=a.stl", BodyFile: staged}); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown request answered %d", rec.Code)
	}

	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: path}); rec.Code != http.StatusBadRequest {
		t.Errorf("no name answered %d", rec.Code)
	}

	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: path, Query: "name=empty.stl"}); rec.Code != http.StatusBadRequest {
		t.Errorf("an empty body answered %d", rec.Code)
	}
}

func TestFileMeshRoute(t *testing.T) {
	r := newRig(t, nil)
	request := r.request("alice@example.edu")

	code, answer := r.as("", http.MethodGet, "/requests/"+request.ID+"/files/"+request.Files[0].ID+"/mesh", nil)
	if code != http.StatusOK || answer["triangles_total"] != 3.0 {
		t.Errorf("the mesh answered %d %v", code, answer)
	}

	for _, path := range []string{"/requests/" + request.ID + "/files/nope/mesh", "/requests/nope/files/x/mesh"} {
		if code, _ = r.as("", http.MethodGet, path, nil); code != http.StatusNotFound {
			t.Errorf("%s answered %d", path, code)
		}
	}
}

func TestCandidatesAndBeds(t *testing.T) {
	r := newRig(t, nil)
	request := r.request("alice@example.edu")

	if code, answer := r.as("", http.MethodGet, "/candidates", nil); code != http.StatusOK || fmt.Sprint(answer["candidates"]) != "[]" {
		t.Errorf("candidates of a request not yet approved: %d %v", code, answer)
	}

	r.approve(request.ID)

	code, answer := r.as("", http.MethodGet, "/candidates?material="+url.QueryEscape("Prusament PLA Jet Black"), nil)
	if rows, _ := answer["candidates"].([]any); code != http.StatusOK || len(rows) != 2 || rows[0].(map[string]any)["first"] != true {
		t.Errorf("candidates in the first choice: %d %v", code, answer)
	}

	if _, answer = r.as("", http.MethodGet, "/candidates?material="+url.QueryEscape("Prusament PETG Clear"), nil); fmt.Sprint(answer["candidates"]) != "[]" {
		t.Errorf("candidates in a material nobody asked for: %v", answer)
	}

	if code, answer = r.as("", http.MethodPost, "/beds", map[string]any{"parts": []any{}}); code != http.StatusBadRequest {
		t.Errorf("an empty bed answered %d %v", code, answer)
	}

	code, bed := r.as("user:reviewer", http.MethodPost, "/beds", map[string]any{"name": "Plate 1", "material": "Prusament PLA Jet Black", "parts": refs(request)[:1]})
	if code != http.StatusOK || bed["status"] != app.BedDraft || bed["created_by"] != "user:reviewer" {
		t.Fatalf("a new bed answered %d %v", code, bed)
	}

	id := fmt.Sprint(bed["id"])
	parts, _ := bed["parts"].([]any)

	if first, _ := parts[0].(map[string]any); first["label"] != "#0001" || first["requester"] != "Alice Example" || first["name"] != "bracket" {
		t.Errorf("the bed's part reads %v", first)
	}

	code, bed = r.as("", http.MethodPut, "/beds/"+id, map[string]any{"name": "Plate 1b", "parts": refs(request)})
	if parts, _ = bed["parts"].([]any); code != http.StatusOK || bed["name"] != "Plate 1b" || len(parts) != 2 {
		t.Errorf("a changed bed answered %d %v", code, bed)
	}

	if code, _ = r.as("", http.MethodPut, "/beds/nope", map[string]any{"parts": refs(request)}); code != http.StatusNotFound {
		t.Errorf("changing an unknown bed answered %d", code)
	}

	if code, _ = r.as("", http.MethodPost, "/beds", map[string]any{"material": "Prusament PETG Clear", "parts": refs(request)}); code != http.StatusConflict {
		t.Errorf("parts on a bed of a material they do not accept answered %d", code)
	}

	if code, bed = r.as("", http.MethodGet, "/beds/"+id, nil); code != http.StatusOK || bed["id"] != id {
		t.Errorf("get answered %d %v", code, bed)
	}

	if code, _ = r.as("", http.MethodGet, "/beds/nope", nil); code != http.StatusNotFound {
		t.Errorf("an unknown bed answered %d", code)
	}

	if _, list := r.as("", http.MethodGet, "/beds", nil); len(list["beds"].([]any)) != 1 {
		t.Errorf("beds: %v", list)
	}

	if code, bed = r.as("user:reviewer", http.MethodPost, "/beds/"+id+"/archive", nil); code != http.StatusOK || bed["status"] != store.BedArchived {
		t.Fatalf("archive answered %d %v", code, bed)
	}

	if code, _ = r.as("", http.MethodPost, "/beds/"+id+"/archive", nil); code != http.StatusConflict {
		t.Errorf("archiving twice answered %d", code)
	}

	if _, list := r.as("", http.MethodGet, "/beds", nil); len(list["beds"].([]any)) != 0 {
		t.Errorf("an archived bed is listed: %v", list)
	}

	if _, list := r.as("", http.MethodGet, "/beds?archived=true", nil); len(list["beds"].([]any)) != 1 {
		t.Errorf("the archived bed is not listed with archived=true: %v", list)
	}

	if _, answer = r.as("", http.MethodGet, "/candidates", nil); len(answer["candidates"].([]any)) != 2 {
		t.Errorf("an archived bed did not give its parts back: %v", answer)
	}

	if code, _ = r.as("", http.MethodPost, "/beds", "{"); code != http.StatusBadRequest {
		t.Errorf("a cut bed answered %d", code)
	}
}

// bgcode answers a small binary G-code with one plain metadata block.
func bgcode(metadata string) string {
	var buf bytes.Buffer

	buf.WriteString("GCDE")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // no checksums

	_ = binary.Write(&buf, binary.LittleEndian, uint16(3)) // printer metadata
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // not compressed
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(metadata)))
	buf.Write([]byte{0, 0})
	buf.WriteString(metadata)

	return buf.String()
}

func (r *rig) bed(request *store.Request) string {
	r.t.Helper()

	r.approve(request.ID)

	code, bed := r.as("", http.MethodPost, "/beds", map[string]any{"name": "Plate", "parts": refs(request)})
	if code != http.StatusOK {
		r.t.Fatalf("bed answered %d %v", code, bed)
	}

	return fmt.Sprint(bed["id"])
}

func TestGcodeRoutes(t *testing.T) {
	r := newRig(t, nil)
	id := r.bed(r.request("alice@example.edu"))
	path := "/beds/" + id + "/gcode"

	rec, bed := r.send(routesapi.Request{Method: http.MethodPut, Path: path, Query: "name=plate.gcode", Body: []byte(labelled), Principal: "user:reviewer"})
	if rec.Code != http.StatusOK || bed["status"] != store.BedPrepared || bed["model"] != "MK4S" {
		t.Fatalf("inline G-code answered %d %v", rec.Code, bed)
	}

	gcode, _ := bed["gcode"].(map[string]any)
	if gcode["seconds"] != 7200.0 || (gcode["path"] != nil && gcode["path"] != "") || len(gcode["objects"].([]any)) != 2 {
		t.Errorf("the G-code reads %v", gcode)
	}

	for _, raw := range bed["parts"].([]any) {
		part, _ := raw.(map[string]any)
		if part["object"] == "" || part["object_id"] == nil {
			t.Errorf("part %v matched no object", part)
		}
	}

	staged := r.stage("plate-b", bgcode("printer_model=MINI\nestimated printing time (normal mode)=45m\n"+
		`objects_info={"objects":[{"name":"bracket.stl id:0 copy 0"},{"name":"knob.stl id:1 copy 0"}]}`+"\n"))

	rec, bed = r.send(routesapi.Request{Method: http.MethodPut, Path: path, Query: "name=plate.bgcode", BodyFile: staged})
	if gcode, _ = bed["gcode"].(map[string]any); rec.Code != http.StatusOK || bed["model"] != "MINI" || gcode["name"] != "plate.bgcode" || gcode["seconds"] != 2700.0 {
		t.Fatalf("staged .bgcode answered %d %v", rec.Code, bed)
	}

	if checks := fmt.Sprint(bed["checks"]); !strings.Contains(checks, "Sliced for MINI now; the G-code before was for MK4S") {
		t.Errorf("checks: %s", checks)
	}

	staged = r.stage("plate-c", labelled)
	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: path, Query: "name=plate.txt", BodyFile: staged}); rec.Code != http.StatusBadRequest {
		t.Errorf("a .txt answered %d", rec.Code)
	}

	if _, err := os.Stat(filepath.Join(r.dir, staged)); !os.IsNotExist(err) {
		t.Error("a refused upload left its staged body")
	}

	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: path, Body: []byte(labelled)}); rec.Code != http.StatusBadRequest {
		t.Errorf("no name answered %d", rec.Code)
	}

	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: "/beds/nope/gcode", Query: "name=a.gcode", Body: []byte(labelled)}); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown bed answered %d", rec.Code)
	}

	// A body the module cannot read is the server's fault, not the person's.
	if err := os.MkdirAll(filepath.Join(r.dir, "staged", "folder"), 0o750); err != nil {
		t.Fatal(err)
	}

	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: path, Query: "name=a.gcode", BodyFile: "staged/folder"}); rec.Code != http.StatusInternalServerError ||
		problemCode(t, rec) != "print-requests/INTERNAL" {
		t.Errorf("an unreadable body answered %d %s", rec.Code, rec.Body)
	}
}

// writeProject is main's writer, through the estimate package.
func writeProject(objects []app.ProjectObject, profile []byte) (app.ProjectResult, error) {
	parts := make([]estimate.BedObject, len(objects))
	for i, o := range objects {
		parts[i] = estimate.BedObject{Name: o.Name, File: o.File, Path: o.Path, Object: o.Object,
			Settings: estimate.Settings{LayerHeightMM: o.LayerMM, InfillPercent: o.InfillPercent, Supports: o.Supports, Copies: 1}}
	}

	project, err := estimate.WriteBedProject(parts, profile, "test")

	return app.ProjectResult{Data: project.Data, Skipped: project.Skipped, Outside: project.Outside}, err
}

func TestProjectRoutes(t *testing.T) {
	off := newRig(t, nil)
	offID := off.bed(off.request("alice@example.edu"))

	if code, answer := off.as("", http.MethodPost, "/beds/"+offID+"/project", nil); code != http.StatusConflict {
		t.Errorf("a server with no project writer answered %d %v", code, answer)
	}

	if code, _ := off.as("", http.MethodPost, "/beds/"+offID+"/project/download", nil); code != http.StatusNotFound {
		t.Errorf("a bed with no project answered %d", code)
	}

	r := newRig(t, func(svc *app.Service) { svc.WriteProject = writeProject })
	id := r.bed(r.request("alice@example.edu"))

	code, answer := r.as("user:reviewer", http.MethodPost, "/beds/"+id+"/project", map[string]bool{"fresh": true})
	project, _ := answer["project"].(map[string]any)

	if code != http.StatusOK || !strings.Contains(fmt.Sprint(answer["url"]), "/dl/") || project["generated"] != true || project["path"] != nil ||
		project["name"] != "bed-"+id+" Plate.3mf" {
		t.Fatalf("project answered %d %v", code, answer)
	}

	names := fmt.Sprint(project["names"])
	if !strings.Contains(names, "#0001 bracket") || !strings.Contains(names, "#0001 knob") {
		t.Errorf("the project names %s", names)
	}

	if code, answer = r.as("", http.MethodPost, "/beds/"+id+"/project/download", nil); code != http.StatusOK || answer["url"] == "" {
		t.Errorf("download answered %d %v", code, answer)
	}

	for _, path := range []string{"/beds/nope/project", "/beds/nope/project/download"} {
		if code, _ = r.as("", http.MethodPost, path, nil); code != http.StatusNotFound {
			t.Errorf("%s answered %d", path, code)
		}
	}

	if code, _ = r.as("", http.MethodPost, "/beds/"+id+"/project", "{"); code != http.StatusBadRequest {
		t.Errorf("a cut body answered %d", code)
	}

	staged := r.stage("saved", "PK saved")
	rec, bed := r.send(routesapi.Request{Method: http.MethodPut, Path: "/beds/" + id + "/project", Query: "name=saved.3mf", BodyFile: staged, Principal: "user:reviewer"})

	if project, _ = bed["project"].(map[string]any); rec.Code != http.StatusOK || project["name"] != "saved.3mf" || project["generated"] == true || project["by"] != "user:reviewer" {
		t.Errorf("a staged project answered %d %v", rec.Code, bed)
	}

	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: "/beds/" + id + "/project"}); rec.Code != http.StatusBadRequest {
		t.Errorf("a project with no name answered %d", rec.Code)
	}

	if rec, _ = r.send(routesapi.Request{Method: http.MethodPut, Path: "/beds/" + id + "/project", Query: "name=empty.3mf"}); rec.Code != http.StatusBadRequest {
		t.Errorf("an empty project answered %d", rec.Code)
	}
}

func TestAPrintFromStartToReview(t *testing.T) {
	r := newRig(t, nil)
	request := r.request("alice@example.edu")
	id := r.bed(request)
	bedPath := "/beds/" + id

	if code, _ := r.as("", http.MethodPost, bedPath+"/start", map[string]string{"device": "mk4-1"}); code != http.StatusConflict {
		t.Errorf("a bed with no G-code started: %d", code)
	}

	if code, _ := r.as("", http.MethodPut, bedPath+"/gcode?name=plate.gcode", labelled); code != http.StatusOK {
		t.Fatalf("G-code answered %d", code)
	}

	if code, _ := r.as("", http.MethodPost, bedPath+"/start", map[string]string{}); code != http.StatusBadRequest {
		t.Errorf("a start with no printer answered %d", code)
	}

	for _, route := range []string{"/start", "/review", "/parts/x/y/drop"} {
		if code, _ := r.as("", http.MethodPost, bedPath+route, "{"); code != http.StatusBadRequest {
			t.Errorf("%s with a cut body answered %d", route, code)
		}
	}

	code, bed := r.as("user:operator", http.MethodPost, bedPath+"/start", map[string]string{"device": "mk4-1"})
	if code != http.StatusOK || bed["status"] != store.BedSending || bed["device"] != "mk4-1" || bed["started_by"] != "user:operator" {
		t.Fatalf("start answered %d %v", code, bed)
	}

	if len(r.fleet.printed) != 1 || r.fleet.printed[0].Principal != "user:operator" || r.fleet.printed[0].Storage != deviceapi.ModuleDataStorage {
		t.Fatalf("printed %+v", r.fleet.printed)
	}

	partsOf := func(bed map[string]any) []map[string]any {
		var out []map[string]any
		for _, raw := range bed["parts"].([]any) {
			out = append(out, raw.(map[string]any))
		}

		return out
	}

	bracket, knob := partsOf(bed)[0], partsOf(bed)[1]
	dropPath := func(part map[string]any) string {
		return fmt.Sprintf("%s/parts/%s/%s/drop", bedPath, part["request_id"], part["part_id"])
	}

	// Skipped on the printer by its number, for the person who asked.
	code, bed = r.as("user:operator", http.MethodPost, dropPath(bracket), map[string]any{"outcome": app.TakenDropped, "cancel_on_printer": true})
	if code != http.StatusOK || len(r.fleet.commands) != 1 {
		t.Fatalf("drop answered %d, commands %+v", code, r.fleet.commands)
	}

	command := r.fleet.commands[0]
	if command.Verb != "core.command.cancel_object" || command.Args["id"] != fmt.Sprint(bracket["object_id"]) || command.ID != "mk4-1" ||
		command.Principal != "user:operator" {
		t.Errorf("the printer was asked %+v for %v", command, bracket["object_id"])
	}

	if first := partsOf(bed)[0]; first["result"] != app.TakenDropped || first["cancelled"] != true || first["status"] != store.PartDropped {
		t.Errorf("the dropped part reads %v", first)
	}

	code, bed = r.as("user:operator", http.MethodPost, dropPath(knob), map[string]any{"outcome": app.TakenAgain})
	if second := partsOf(bed)[1]; code != http.StatusOK || second["result"] != app.TakenAgain || second["status"] != store.PartWaiting || len(r.fleet.commands) != 1 {
		t.Errorf("printing it again answered %d %v with %d commands", code, second, len(r.fleet.commands))
	}

	if code, _ = r.as("", http.MethodPost, bedPath+"/parts/"+request.ID+"/nope/drop", map[string]any{"outcome": app.TakenAgain}); code != http.StatusNotFound {
		t.Errorf("an unknown part answered %d", code)
	}

	// The knob waits again: a second bed on the busy printer is refused.
	code, second := r.as("", http.MethodPost, "/beds", map[string]any{"name": "Plate 2", "parts": refs(request)[1:]})
	if code != http.StatusOK {
		t.Fatalf("a second bed answered %d %v", code, second)
	}

	secondPath := "/beds/" + fmt.Sprint(second["id"])
	if code, _ = r.as("", http.MethodPut, secondPath+"/gcode?name=knob.gcode", labelled); code != http.StatusOK {
		t.Fatalf("G-code answered %d", code)
	}

	if code, _ = r.as("", http.MethodPost, secondPath+"/start", map[string]string{"device": "mk4-1"}); code != http.StatusConflict {
		t.Errorf("a busy printer answered %d", code)
	}

	r.fleet.printErr = fmt.Errorf("print: %w", deviceapi.ErrDenied)
	if rec, _ := r.send(routesapi.Request{Method: http.MethodPost, Path: secondPath + "/start", Body: []byte(`{"device":"xl-1"}`)}); rec.Code != http.StatusForbidden ||
		problemCode(t, rec) != "print-requests/FORBIDDEN" {
		t.Errorf("a denied print answered %d %s", rec.Code, rec.Body)
	}

	r.fleet.printErr = errors.New("the wire broke")
	if code, _ = r.as("", http.MethodPost, secondPath+"/start", map[string]string{"device": "xl-1"}); code != http.StatusInternalServerError {
		t.Errorf("a broken print answered %d", code)
	}

	r.fleet.printErr = nil
	if code, _ = r.as("", http.MethodPost, secondPath+"/start", map[string]string{"device": "xl-1"}); code != http.StatusOK {
		t.Fatalf("the second bed did not start: %d", code)
	}

	if code, bed = r.as("user:operator", http.MethodPost, bedPath+"/finish", nil); code != http.StatusOK || bed["status"] != store.BedFinished ||
		bed["outcome"] != app.OutcomeMarkedDone {
		t.Errorf("finish answered %d %v", code, bed)
	}

	if code, _ = r.as("", http.MethodPost, bedPath+"/finish", nil); code != http.StatusConflict {
		t.Errorf("finishing twice answered %d", code)
	}

	if code, _ = r.as("", http.MethodPost, secondPath+"/review", map[string]any{}); code != http.StatusConflict {
		t.Errorf("reviewing a printing bed answered %d", code)
	}

	if code, bed = r.as("user:operator", http.MethodPost, bedPath+"/review", map[string]any{"note": "all good"}); code != http.StatusOK || bed["status"] != store.BedReviewed {
		t.Errorf("review answered %d %v", code, bed)
	}

	if code, bed = r.as("user:operator", http.MethodPost, secondPath+"/reset", nil); code != http.StatusOK || bed["status"] != store.BedPrepared || bed["device"] != nil {
		t.Errorf("reset answered %d %v", code, bed)
	}

	if code, _ = r.as("", http.MethodPost, secondPath+"/reset", nil); code != http.StatusConflict {
		t.Errorf("resetting a prepared bed answered %d", code)
	}

	if code, _ = r.as("", http.MethodPost, "/beds/nope/start", map[string]string{"device": "mk4-1"}); code != http.StatusNotFound {
		t.Errorf("starting an unknown bed answered %d", code)
	}
}

// spools answers a Materials extension's /spools with body.
func spools(body string) callerFunc {
	return func(p routesapi.CallParams) (routesapi.Response, error) {
		if p.Path != "/spools" {
			return routesapi.Response{Status: http.StatusNotFound}, nil
		}

		return routesapi.Response{Status: http.StatusOK, Body: []byte(body)}, nil
	}
}

func TestMaterialsRoute(t *testing.T) {
	cases := []struct {
		name   string
		calls  app.Caller
		ready  bool
		detail string
		check  func(t *testing.T, choices []any)
	}{
		{"stock without photos", fakematerials.Stock(), true, "", func(t *testing.T, choices []any) {
			if len(choices) != 7 {
				t.Fatalf("choices %v", choices)
			}

			for _, raw := range choices[1:] {
				if c := raw.(map[string]any); c["photo"] != nil || c["url"] != nil || c["spools"] != 1.0 || c["type"] == "" {
					t.Errorf("choice %v", c)
				}
			}
		}},
		{"a catalogue with photos", spools(`{"spools":[` +
			`{"material_uuid":"0000000a-0000-0000-0000-000000000000","material_name":"PLA Red","brand_name":"Acme","type":"PLA","color_rgba":"#ff0000ff","remaining_weight_g":500,"photo":true,"url":"https://example.com/pla-red","tool":{}},` +
			`{"material_uuid":"0000000a-0000-0000-0000-000000000000","material_name":"PLA Red","brand_name":"Acme","type":"PLA","remaining_weight_g":250},` +
			`{"material_name":"PETG Old","brand_name":"Acme","remaining_weight_g":100,"archived_at":"2026-01-01"},` +
			`{"material_name":"PETG Empty","brand_name":"Acme","remaining_weight_g":0}]}`), true, "", func(t *testing.T, choices []any) {
			if len(choices) != 2 {
				t.Fatalf("choices %v", choices)
			}

			if c := choices[1].(map[string]any); c["name"] != "Acme PLA Red" || c["photo"] != true || c["url"] != "https://example.com/pla-red" ||
				c["spools"] != 2.0 || c["grams"] != 750.0 || c["loaded"] != 1.0 {
				t.Errorf("choice %v", c)
			}
		}},
		{"paged", callerFunc(func(p routesapi.CallParams) (routesapi.Response, error) {
			if strings.HasSuffix(p.Query, "offset=0") {
				return routesapi.Response{Status: http.StatusOK, Body: []byte(`{"spools":[{"material_name":"PLA A","remaining_weight_g":1}],"next":1}`)}, nil
			}

			return routesapi.Response{Status: http.StatusOK, Body: []byte(`{"spools":[{"material_name":"PLA B","remaining_weight_g":1}]}`)}, nil
		}), true, "", func(t *testing.T, choices []any) {
			if len(choices) != 3 {
				t.Errorf("both pages were not read: %v", choices)
			}
		}},
		{"no spools", spools(`{"spools":[]}`), false, "holds no spools", nil},
		{"absent", callerFunc(func(routesapi.CallParams) (routesapi.Response, error) {
			return routesapi.Response{}, errors.New("routes: module com.github.aux.prusa3d.materials is not available")
		}), false, "not installed or not running", nil},
		{"failing", callerFunc(func(routesapi.CallParams) (routesapi.Response, error) {
			return routesapi.Response{}, errors.New("the call timed out")
		}), false, "did not answer: the call timed out", nil},
		{"an error status", callerFunc(func(routesapi.CallParams) (routesapi.Response, error) {
			return routesapi.Response{Status: http.StatusInternalServerError, Body: []byte("boom")}, nil
		}), false, "GET /spools answered 500: boom", nil},
		{"not JSON", spools("<html>"), false, "did not answer: GET /spools", nil},
		{"no calls", nil, false, "call no other module", nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, func(svc *app.Service) { svc.Calls = c.calls })

			code, answer := r.as("", http.MethodGet, "/materials", nil)
			catalog, _ := answer["catalog"].(map[string]any)

			if code != http.StatusOK || catalog["ready"] != c.ready || !strings.Contains(fmt.Sprint(catalog["detail"]), c.detail) || answer["any_material"] != "*" {
				t.Fatalf("materials answered %d %v", code, answer)
			}

			choices, _ := catalog["choices"].([]any)
			if first, _ := choices[0].(map[string]any); first["name"] != "*" {
				t.Errorf("the first choice is %v", first)
			}

			if c.check != nil {
				c.check(t, choices)
			}
		})
	}
}

func TestMaterialImageRoute(t *testing.T) {
	var picture bytes.Buffer
	_ = png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 100, 50)))

	photo := callerFunc(func(p routesapi.CallParams) (routesapi.Response, error) {
		switch p.Path {
		case "/materials/0000000c-0000-0000-0000-000000000000/photo":
			return routesapi.Response{Status: http.StatusOK, Body: picture.Bytes()}, nil
		case "/materials/0000000d-0000-0000-0000-000000000000/photo":
			return routesapi.Response{Status: http.StatusOK, Body: []byte("not a picture")}, nil
		}

		return routesapi.Response{Status: http.StatusNotFound}, nil
	})

	r := newRig(t, func(svc *app.Service) { svc.Calls = photo })

	rec, _ := r.send(routesapi.Request{Method: http.MethodGet, Path: "/materials/images/0000000c-0000-0000-0000-000000000000"})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(rec.Header().Get("Cache-Control"), "private") {
		t.Fatalf("the image answered %d %v", rec.Code, rec.Header())
	}

	if _, _, err := image.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil {
		t.Errorf("the image does not decode: %v", err)
	}

	for _, id := range []string{"0000000d-0000-0000-0000-000000000000", "0000000e-0000-0000-0000-000000000000", "not-hex!"} {
		if rec, _ = r.send(routesapi.Request{Method: http.MethodGet, Path: "/materials/images/" + id}); rec.Code != http.StatusNotFound {
			t.Errorf("%s answered %d", id, rec.Code)
		}
	}
}

func TestFormRoutes(t *testing.T) {
	r := newRig(t, nil)

	code, answer := r.as("", http.MethodGet, "/form", nil)
	if code != http.StatusOK || answer["form"] == nil || answer["default"] == nil || answer["estimates"] != false ||
		fmt.Sprint(answer["types"]) != fmt.Sprint(form.Types) || fmt.Sprint(answer["supports"]) != fmt.Sprint(form.SupportValues) {
		t.Fatalf("form answered %d %v", code, answer)
	}

	spec := r.svc.Form()
	spec.Title = "Ask for a print"
	spec.Fields = append(spec.Fields, form.Field{ID: "deadline_reason", Type: form.TypeText, Label: "Why the deadline"})

	code, answer = r.as("", http.MethodPut, "/form", spec)
	if saved, _ := answer["form"].(map[string]any); code != http.StatusOK || saved["title"] != "Ask for a print" {
		t.Fatalf("saving answered %d %v", code, answer)
	}

	if field, ok := r.svc.Form().Field("deadline_reason"); !ok || field.Scope != form.ScopeRequest {
		t.Errorf("the saved question is %+v", field)
	}

	spec.Title = ""
	if code, answer = r.as("", http.MethodPut, "/form", spec); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(answer["detail"]), "title") {
		t.Errorf("a form with no title answered %d %v", code, answer)
	}

	if code, _ = r.as("", http.MethodPut, "/form", "title: x"); code != http.StatusBadRequest {
		t.Errorf("a body that is not JSON answered %d", code)
	}
}

// The profile check is a package variable: these tests do not run in
// parallel.
func TestProfileRoutes(t *testing.T) {
	previous := app.ProfileCheck
	t.Cleanup(func() { app.ProfileCheck = previous })

	app.ProfileCheck = func(raw []byte) (string, error) {
		if !bytes.HasPrefix(raw, []byte("; generated by PrusaSlicer")) {
			return "", errors.New("no PrusaSlicer header")
		}

		return "Original Prusa MK4S", nil
	}

	r := newRig(t, nil)
	ini := "; generated by PrusaSlicer 2.9.2\nlayer_height = 0.2\n"

	code, answer := r.as("user:reviewer", http.MethodPut, "/profile?name=mk4s.ini", ini)
	if code != http.StatusOK || answer["summary"] != "Original Prusa MK4S" || answer["name"] != "mk4s.ini" || answer["by"] != "user:reviewer" {
		t.Fatalf("upload answered %d %v", code, answer)
	}

	if string(r.svc.SlicerProfile()) != ini || r.svc.Profile() == nil {
		t.Error("the profile is not kept")
	}

	if code, answer = r.as("", http.MethodPut, "/profile?name=x.ini", "[print]\n"); code != http.StatusBadRequest ||
		!strings.Contains(fmt.Sprint(answer["detail"]), "not a PrusaSlicer profile") {
		t.Errorf("a foreign file answered %d %v", code, answer)
	}

	if code, _ = r.as("", http.MethodPut, "/profile?name=x.ini", nil); code != http.StatusBadRequest {
		t.Errorf("an empty profile answered %d", code)
	}

	// Bodies past the host's limit are refused before the module reads them.
	large := httptest.NewRequest(http.MethodPut, "/profile?name=big.ini", bytes.NewReader(bytes.Repeat([]byte("x"), 1<<20+1)))
	rec := httptest.NewRecorder()
	r.handler.ServeHTTP(rec, signedIn(t, large, "user:tester"))

	if rec.Code != http.StatusRequestEntityTooLarge || problemCode(t, rec) != "print-requests/TOO_LARGE" {
		t.Errorf("a profile over 1 MiB answered %d", rec.Code)
	}

	if code, _ = r.as("", http.MethodDelete, "/profile", nil); code != http.StatusOK || r.svc.Profile() != nil || r.svc.SlicerProfile() != nil {
		t.Errorf("drop answered %d and left %v", code, r.svc.Profile())
	}
}

func TestPrusaSlicerRefusals(t *testing.T) {
	r := newRig(t, nil)
	request := r.request("alice@example.edu")
	id := r.bed(request)
	name := "bed-" + id + " Plate_0.4n.gcode"

	if code, answer := r.as("", http.MethodGet, "/prusaslicer/api/version", nil); code != http.StatusOK || answer["hostname"] != "Test service beds" ||
		answer["server"] != "0.1.0" {
		t.Errorf("version answered %d %v", code, answer)
	}

	staged := r.stage("upload-1", labelled)

	rec, _ := r.send(routesapi.Request{Method: http.MethodPut, Path: "/prusaslicer/api/v1/files/local/" + name, BodyFile: staged, Principal: "user:slicer"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("a staged upload answered %d %s", rec.Code, rec.Body)
	}

	if bed, err := r.svc.FindBed(id); err != nil || bed.Gcode == nil || bed.Gcode.Seconds != 7200 {
		t.Fatalf("the bed after the upload: %+v %v", bed, err)
	}

	cases := []struct {
		name    string
		request routesapi.Request
		code    int
		title   string
	}{
		{"empty body", routesapi.Request{Method: http.MethodPut, Path: "/prusaslicer/api/v1/files/local/" + name}, http.StatusBadRequest, "Bad Request"},
		{"unknown bed", routesapi.Request{Method: http.MethodPut, Path: "/prusaslicer/api/v1/files/local/bed-AAAAAAAA x.gcode", Body: []byte(labelled)}, http.StatusNotFound, "Not Found"},
		{"wrong extension", routesapi.Request{Method: http.MethodPut, Path: "/prusaslicer/api/v1/files/local/bed-" + id + ".3mf", Body: []byte(labelled)}, http.StatusBadRequest, "Bad Request"},
		{"post to usb", routesapi.Request{Method: http.MethodPost, Path: "/prusaslicer/api/files/usb", Body: []byte("x")}, http.StatusNotFound, "Not Found"},
		{"post not a form", routesapi.Request{Method: http.MethodPost, Path: "/prusaslicer/api/files/local", Body: []byte("x"),
			Headers: map[string][]string{"Content-Type": {"text/plain"}}}, http.StatusBadRequest, "Bad Request"},
		{"post empty", routesapi.Request{Method: http.MethodPost, Path: "/prusaslicer/api/files/local"}, http.StatusBadRequest, "Bad Request"},
	}

	for _, c := range cases {
		rec, answer := r.send(c.request)
		if rec.Code != c.code || answer["title"] != c.title || answer["message"] == "" {
			t.Errorf("%s answered %d %v", c.name, rec.Code, answer)
		}
	}

	formOf := func(build func(w *multipart.Writer)) routesapi.Request {
		var body bytes.Buffer

		w := multipart.NewWriter(&body)
		build(w)
		_ = w.Close()

		return routesapi.Request{Method: http.MethodPost, Path: "/prusaslicer/api/files/local", Body: body.Bytes(),
			Headers: map[string][]string{"Content-Type": {w.FormDataContentType()}}}
	}

	if rec, _ = r.send(formOf(func(w *multipart.Writer) { _ = w.WriteField("print", "true") })); rec.Code != http.StatusBadRequest {
		t.Errorf("a form with no file answered %d", rec.Code)
	}

	cut := formOf(func(w *multipart.Writer) {
		part, _ := w.CreateFormFile("file", name)
		_, _ = part.Write([]byte(labelled))
	})
	cut.Body = cut.Body[:len(cut.Body)-10]

	if rec, _ = r.send(cut); rec.Code != http.StatusBadRequest {
		t.Errorf("a cut form answered %d", rec.Code)
	}

	// Two files: the last one counts.
	rec, _ = r.send(formOf(func(w *multipart.Writer) {
		first, _ := w.CreateFormFile("file", "bed-"+id+" first.gcode")
		_, _ = first.Write([]byte(labelled))
		second, _ := w.CreateFormFile("file", `C:\slices\bed-`+id+" second.gcode")
		_, _ = second.Write([]byte(labelled))
	}))
	if bed, _ := r.svc.FindBed(id); rec.Code != http.StatusCreated || bed.Gcode.Name != "bed-"+id+"_second.gcode" {
		t.Errorf("two files answered %d and kept %+v", rec.Code, bed.Gcode)
	}

	// A body the module cannot read: PrusaSlicer is told to try again.
	if err := os.MkdirAll(filepath.Join(r.dir, "staged", "folder"), 0o750); err != nil {
		t.Fatal(err)
	}

	rec, answer := r.send(routesapi.Request{Method: http.MethodPut, Path: "/prusaslicer/api/v1/files/local/" + name, BodyFile: "staged/folder"})
	if rec.Code != http.StatusServiceUnavailable || answer["title"] != "Service Unavailable" {
		t.Errorf("an unreadable upload answered %d %v", rec.Code, answer)
	}

	// Once the bed prints, its G-code no longer changes.
	if _, err := r.svc.StartBed(context.Background(), id, "mk4-1", "user:operator"); err != nil {
		t.Fatal(err)
	}

	rec, answer = r.send(routesapi.Request{Method: http.MethodPut, Path: "/prusaslicer/api/v1/files/local/" + name, Body: []byte(labelled)})
	if rec.Code != http.StatusConflict || answer["title"] != "Conflict" {
		t.Errorf("an upload for a printing bed answered %d %v", rec.Code, answer)
	}
}

// Every route refuses a request the host did not authorize, whatever it is:
// the wrapper in New covers them all, the unknown ones included.
func TestEveryRouteRefusesARequestWithoutAPrincipal(t *testing.T) {
	r := newRig(t, nil)

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/status"},
		{http.MethodGet, "/requests"},
		{http.MethodGet, "/requests/r1"},
		{http.MethodPost, "/requests/r1/decision"},
		{http.MethodPost, "/requests/r1/comments"},
		{http.MethodPatch, "/requests/r1/parts"},
		{http.MethodPost, "/requests/r1/estimate"},
		{http.MethodPost, "/requests/r1/assign"},
		{http.MethodPost, "/requests/r1/download"},
		{http.MethodPut, "/requests/r1/files"},
		{http.MethodGet, "/beds"},
		{http.MethodPost, "/beds"},
		{http.MethodPut, "/beds/b1/gcode"},
		{http.MethodPost, "/beds/b1/start"},
		{http.MethodPost, "/beds/b1/review"},
		{http.MethodPost, "/beds/b1/finish"},
		{http.MethodPost, "/beds/b1/parts/r1/p1/drop"},
		{http.MethodGet, "/materials"},
		{http.MethodPut, "/form"},
		{http.MethodPut, "/profile"},
		{http.MethodDelete, "/profile"},
		{http.MethodGet, "/prusaslicer/api/version"},
		{http.MethodPut, "/prusaslicer/api/v1/files/local/bed-x.gcode"},
		{http.MethodGet, "/nowhere"},
	} {
		rec, _ := r.dispatch(routesapi.Request{Method: route.method, Path: route.path})
		if rec.Code != http.StatusUnauthorized || problemCode(t, rec) != "print-requests/UNAUTHENTICATED" {
			t.Errorf("%s %s without a principal answered %d", route.method, route.path, rec.Code)
		}
	}

	// And nothing was changed by them.
	if got := r.svc.Summaries(); len(got) != 0 {
		t.Errorf("a refused request left %d requests", len(got))
	}
}
