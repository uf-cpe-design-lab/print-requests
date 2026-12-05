package estimate

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/storageapi"
)

// fakeSlicing answers as server-slicing's routes do, with the JSON its
// internal/jobs and internal/routes packages write.
type fakeSlicing struct {
	mu       sync.Mutex
	calls    []routesapi.CallParams
	polls    int
	fail     *sliceProblem // the job fails with this
	refuse   int           // POST answers this status with a problem body
	missing  bool          // the module is not installed
	slicers  []string
	notReady string
	beds     int            // beds the project has; 0 is one
	jobBeds  map[string]int // the bed each job slices
	next     int
}

func (f *fakeSlicing) Call(_ context.Context, p routesapi.CallParams) (routesapi.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, p)

	if f.missing {
		return routesapi.Response{}, routesapi.ErrCallUnavailable
	}

	if p.Module != SlicingModule {
		return routesapi.Response{}, routesapi.ErrCallNotDeclared
	}

	jsonAnswer := func(status int, body string) (routesapi.Response, error) {
		return routesapi.Response{Status: status, Body: []byte(body),
			Headers: map[string][]string{"Content-Type": {"application/json"}}}, nil
	}

	switch {
	case p.Method == http.MethodGet && p.Path == "/status":
		ready := f.notReady == ""

		return jsonAnswer(200, `{"ready":`+map[bool]string{true: "true", false: "false"}[ready]+
			`,"problem":"`+f.notReady+`","selections":true,"jobs":{"queued":1,"running":0,"done":3,"failed":0,"canceled":0},`+
			`"limits":{"max_jobs":1,"max_queued":16,"timeout_minutes":30,"memory_mib":2048,"threads":0,"max_project_mib":512,"max_upload_bytes":1048576}}`)
	case p.Method == http.MethodGet && p.Path == "/slicers":
		installed := []string{}
		for _, v := range f.slicers {
			installed = append(installed, `{"version":"`+v+`","source":"github"}`)
		}

		def := ""
		if len(f.slicers) > 0 {
			def = `,"default":"` + f.slicers[0] + `"`
		}

		return jsonAnswer(200, `{"platform":"darwin/arm64","installed":[`+strings.Join(installed, ",")+`],"available":[],`+
			`"installing":[],"catalogue":{}`+def+`,"problems":[]}`)
	case p.Method == http.MethodPost && (p.Path == "/jobs/upload" || p.Path == "/jobs"):
		if f.refuse != 0 {
			return routesapi.Response{Status: f.refuse, Body: []byte(`{"type":"about:blank","status":409,` +
				`"code":"server-slicing/NO_SLICER","title":"no installed slicer can take the job",` +
				`"detail":"no PrusaSlicer is installed. An administrator installs one on the Slicing page","params":{},"retryable":false}`)}, nil
		}

		bed := 0
		if p.Path == "/jobs/upload" {
			query, _ := url.ParseQuery(p.Query)
			bed, _ = strconv.Atoi(query.Get("bed"))
		} else {
			var body sliceSubmit
			_ = json.Unmarshal(p.Body, &body)
			bed = body.Selection.Bed
		}

		f.next++
		id := "job-" + strconv.Itoa(f.next)

		if f.jobBeds == nil {
			f.jobBeds = map[string]int{}
		}

		f.jobBeds[id] = bed

		return jsonAnswer(202, `{"id":"`+id+`","state":"queued","progress":0,"by":"sink:print-requests",`+
			`"source":{"upload":"estimate-0.3mf"},"output":{"storage":"scratch","path":"print-requests-estimates/out-0"},`+
			`"selection":{"setup":0,"bed":0},"overwrite":true,"created_at":"2026-12-03T06:00:00Z"}`)
	case p.Method == http.MethodGet && strings.HasPrefix(p.Path, "/jobs/job-") && !strings.HasSuffix(p.Path, "/cancel"):
		id := strings.TrimPrefix(p.Path, "/jobs/")

		f.polls++
		if f.polls%2 == 1 {
			return jsonAnswer(200, `{"id":"`+id+`","state":"running","progress":40,"step":"generating perimeters"}`)
		}

		if f.fail != nil {
			problem, _ := json.Marshal(f.fail)

			return jsonAnswer(200, `{"id":"`+id+`","state":"failed","progress":100,"error":`+string(problem)+`}`)
		}

		if f.jobBeds[id] >= max(f.beds, 1) {
			return jsonAnswer(200, `{"id":"`+id+`","state":"failed","progress":0,"error":{"code":"server-slicing/SELECTION_INVALID",`+
				`"message":"the selection is not one this project has: threemf: selection does not fit the project: nothing to print"}}`)
		}

		return jsonAnswer(200, `{"id":"`+id+`","state":"done","progress":100,"result":{"storage":"scratch",`+
			`"path":"print-requests-estimates/1a2b3c4d-out-0.bgcode","size":123456,"format":"bgcode","slicer":"2.9.6",`+
			`"duration_ms":4200,"estimated_seconds":3725,"filament_mm":2410.5,"filament_g":7.19,"filament_type":"PLA",`+
			`"printer_model":"MK4S","nozzle_mm":0.4,"layer_height_mm":0.2,"objects":[],"thumbnails":[]}}`)
	case p.Method == http.MethodPost && strings.HasSuffix(p.Path, "/cancel"):
		return jsonAnswer(200, `{"state":"canceled"}`)
	}

	return jsonAnswer(404, `{"module_saw":"`+p.Path+`"}`)
}

func (f *fakeSlicing) callsTo(method, path string) []routesapi.CallParams {
	f.mu.Lock()
	defer f.mu.Unlock()

	var out []routesapi.CallParams

	for _, c := range f.calls {
		if c.Method == method && c.Path == path {
			out = append(out, c)
		}
	}

	return out
}

type fakeWriter struct {
	mu      sync.Mutex
	written map[string]int
}

func (w *fakeWriter) Write(_ context.Context, p storageapi.WriteParams, body io.Reader) (storageapi.Written, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return storageapi.Written{}, err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.written == nil {
		w.written = map[string]int{}
	}

	w.written[p.Storage+":"+p.Path] = len(data)

	return storageapi.Written{Path: p.Path, Size: int64(len(data))}, nil
}

func cubeInput(t *testing.T, s Settings) Input {
	t.Helper()

	return Input{Name: "cube.stl", Path: writeTemp(t, "cube.stl", binarySTL("x", cubeTriangles([3]float32{}))),
		SHA256: "abc123", Settings: s}
}

func newTestEstimator(calls Caller, files Writer) *Estimator {
	return New(Options{Calls: calls, Files: files, Storage: "scratch", Poll: time.Millisecond, Timeout: 5 * time.Second})
}

func TestEstimateThroughUpload(t *testing.T) {
	fake := &fakeSlicing{slicers: []string{"2.9.6"}}
	e := newTestEstimator(fake, nil)

	got, err := e.Estimate(context.Background(), cubeInput(t, Settings{LayerHeightMM: 0.2, InfillPercent: 15, Copies: 3}))
	if err != nil {
		t.Fatal(err)
	}

	if got.Seconds != 3*3725 || got.Grams != 21.57 || got.FilamentMM != 7231.5 || got.FilamentType != "PLA" {
		t.Fatalf("result %+v", got)
	}

	if !strings.HasPrefix(got.Detail, "PrusaSlicer 2.9.6, Approximate MK4S") {
		t.Fatalf("detail %q", got.Detail)
	}

	uploads := fake.callsTo(http.MethodPost, "/jobs/upload")
	if len(uploads) != 1 {
		t.Fatalf("%d uploads", len(uploads))
	}

	query, _ := url.ParseQuery(uploads[0].Query)
	if query.Get("output_storage") != "scratch" || query.Get("output_path") != "print-requests-estimates/out-0" ||
		query.Get("overwrite") != "true" || !strings.HasSuffix(query.Get("name"), ".3mf") || query.Get("format") != "bgcode" {
		t.Fatalf("query %v", query)
	}

	if uploads[0].Principal != "" {
		t.Fatal("the call must run as the module")
	}

	if len(uploads[0].Body) == 0 || string(uploads[0].Body[:2]) != "PK" {
		t.Fatal("the body is not a 3MF")
	}

	// The same file and settings, with other copies, come from memory.
	again, err := e.Estimate(context.Background(), cubeInput(t, Settings{LayerHeightMM: 0.2, InfillPercent: 15, Copies: 1}))
	if err != nil {
		t.Fatal(err)
	}

	if again.Seconds != 3725 || len(fake.callsTo(http.MethodPost, "/jobs/upload")) != 1 {
		t.Fatalf("the second estimate sliced again: %+v", again)
	}

	// Other settings slice again.
	if _, err = e.Estimate(context.Background(), cubeInput(t, Settings{LayerHeightMM: 0.1, InfillPercent: 15})); err != nil {
		t.Fatal(err)
	}

	if n := len(fake.callsTo(http.MethodPost, "/jobs/upload")); n != 2 {
		t.Fatalf("%d uploads after a change of settings", n)
	}
}

func TestEstimateLargeProjectThroughStorage(t *testing.T) {
	fake := &fakeSlicing{slicers: []string{"2.9.6"}}
	files := &fakeWriter{}
	e := newTestEstimator(fake, files)

	// A regular mesh deflates well, so the triangles take scattered
	// coordinates: 60k of them make a 3MF well over 1 MiB.
	seed := uint32(1)
	next := func() float32 {
		seed = seed*1664525 + 1013904223

		return float32(seed>>8) / float32(1<<24) * 100
	}

	var tris [][3][3]float32
	for range 60000 {
		tris = append(tris, [3][3]float32{{next(), next(), next()}, {next(), next(), next()}, {next(), next(), next()}})
	}

	in := Input{Name: "big.stl", Path: writeTemp(t, "big.stl", binarySTL("x", tris)), Settings: Keep()}

	if _, err := e.Estimate(context.Background(), in); err != nil {
		t.Fatal(err)
	}

	if size := files.written["scratch:print-requests-estimates/in-0.3mf"]; size <= uploadLimit {
		t.Fatalf("the project of %d bytes was not written into the storage: %v", size, files.written)
	}

	submits := fake.callsTo(http.MethodPost, "/jobs")
	if len(submits) != 1 {
		t.Fatalf("%d submits", len(submits))
	}

	var body sliceSubmit
	if err := json.Unmarshal(submits[0].Body, &body); err != nil {
		t.Fatal(err)
	}

	if body.Source != (sliceFile{"scratch", "print-requests-estimates/in-0.3mf"}) || !body.Overwrite ||
		body.Output.Path != "print-requests-estimates/out-0" {
		t.Fatalf("body %+v", body)
	}

	// Without storage access, a large project is refused with a reason.
	noFiles := newTestEstimator(&fakeSlicing{slicers: []string{"2.9.6"}}, nil)

	var sliceErr *SliceError
	if _, err := noFiles.Estimate(context.Background(), in); !errors.As(err, &sliceErr) ||
		!strings.Contains(sliceErr.Message, "storage") {
		t.Fatalf("got %v", err)
	}
}

func TestEstimateFailures(t *testing.T) {
	failing := &fakeSlicing{fail: &sliceProblem{Code: "server-slicing/NOTHING_TO_PRINT", Message: "no printable object stands whole on the first bed",
		Log: []string{"Objects could not fit on the bed"}}}

	var sliceErr *SliceError
	if _, err := newTestEstimator(failing, nil).Estimate(context.Background(), cubeInput(t, Keep())); !errors.As(err, &sliceErr) ||
		sliceErr.Code != "server-slicing/NOTHING_TO_PRINT" || len(sliceErr.Log) != 1 {
		t.Fatalf("got %v", err)
	}

	refusing := &fakeSlicing{refuse: http.StatusConflict}
	if _, err := newTestEstimator(refusing, nil).Estimate(context.Background(), cubeInput(t, Keep())); !errors.As(err, &sliceErr) ||
		sliceErr.Code != "server-slicing/NO_SLICER" || !strings.Contains(sliceErr.Message, "Slicing page") {
		t.Fatalf("got %v", err)
	}

	missing := &fakeSlicing{missing: true}
	if _, err := newTestEstimator(missing, nil).Estimate(context.Background(), cubeInput(t, Keep())); !errors.As(err, &sliceErr) ||
		!strings.Contains(sliceErr.Message, "not installed") {
		t.Fatalf("got %v", err)
	}

	if _, err := newTestEstimator(missing, nil).Estimate(context.Background(), Input{Name: "part.step", Path: "x"}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestEstimateTimesOutAndCancels(t *testing.T) {
	fake := &stuckSlicing{}
	e := New(Options{Calls: fake, Storage: "scratch", Poll: time.Millisecond, Timeout: 30 * time.Millisecond})

	var sliceErr *SliceError
	if _, err := e.Estimate(context.Background(), cubeInput(t, Keep())); !errors.As(err, &sliceErr) ||
		!strings.Contains(sliceErr.Message, "longer than") {
		t.Fatalf("got %v", err)
	}

	if !fake.cancelled {
		t.Fatal("the job was not cancelled")
	}
}

func TestEstimateUsesUploadedProfile(t *testing.T) {
	fake := &fakeSlicing{}
	e := New(Options{Calls: fake, Storage: "scratch", Poll: time.Millisecond,
		Profile: func() []byte { return []byte("printer_settings_id = Shop XL\nbed_shape = 0x0,360x0,360x360,0x360\n") }})

	got, err := e.Estimate(context.Background(), cubeInput(t, Keep()))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(got.Detail, "Shop XL") {
		t.Fatalf("detail %q", got.Detail)
	}

	files := unzip(t, fake.callsTo(http.MethodPost, "/jobs/upload")[0].Body)
	m := parseTestModel(t, files[modelEntry])

	// The cube spans 0..10, so it moves to the XL bed's middle at (180, 180).
	if m.Items[0].Transform != "1 0 0 0 1 0 0 0 1 175 175 0" {
		t.Fatalf("transform %q", m.Items[0].Transform)
	}
}

func TestStatus(t *testing.T) {
	cases := []struct {
		name  string
		fake  *fakeSlicing
		ready bool
		want  string
	}{
		{"ready", &fakeSlicing{slicers: []string{"2.9.6"}}, true, "PrusaSlicer 2.9.6"},
		{"no slicer", &fakeSlicing{}, false, "no PrusaSlicer installed"},
		{"not installed", &fakeSlicing{missing: true}, false, "Install the Server slicing extension"},
		{"not ready", &fakeSlicing{notReady: "the module was granted no data directory"}, false, "no data directory"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := newTestEstimator(c.fake, nil).Status(context.Background())
			if got.Ready != c.ready || !strings.Contains(got.Detail, c.want) {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestConcurrentSameModelSlicesOnce(t *testing.T) {
	fake := &fakeSlicing{}
	e := newTestEstimator(fake, nil)
	in := cubeInput(t, Keep())

	var wg sync.WaitGroup

	for range 4 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			if _, err := e.Estimate(context.Background(), in); err != nil {
				t.Error(err)
			}
		}()
	}

	wg.Wait()

	if n := len(fake.callsTo(http.MethodPost, "/jobs/upload")); n != 1 {
		t.Fatalf("the model sliced %d times", n)
	}
}

// stuckSlicing takes a job that never leaves "running".
type stuckSlicing struct {
	mu        sync.Mutex
	cancelled bool
}

func (f *stuckSlicing) Call(_ context.Context, p routesapi.CallParams) (routesapi.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	switch {
	case strings.HasSuffix(p.Path, "/cancel"):
		f.cancelled = true

		return routesapi.Response{Status: 200, Body: []byte(`{"state":"canceled"}`)}, nil
	case p.Method == http.MethodPost:
		return routesapi.Response{Status: 202, Body: []byte(`{"id":"stuck","state":"queued"}`)}, nil
	default:
		return routesapi.Response{Status: 200, Body: []byte(`{"id":"stuck","state":"running","progress":-1}`)}, nil
	}
}

func TestEstimateEveryBedOfAPrusaSlicerProject(t *testing.T) {
	project := makeZip(t, [][2]string{
		{contentTypesEntry, contentTypes}, {relsEntry, rootRels}, {modelEntry, ps2Model},
		{ps2ConfigEntry, "; generated by PrusaSlicer 2.9.6\n; layer_height = 0.2\n"},
	})
	in := Input{Name: "multibed.3mf", Path: writeTemp(t, "multibed.3mf", project), SHA256: "ps2", Settings: Keep()}

	fake := &fakeSlicing{beds: 2}

	got, err := newTestEstimator(fake, nil).Estimate(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}

	// Beds 0 and 1 slice; bed 2 answers that the project has nothing there.
	if got.Seconds != 2*3725 || got.Grams != 14.38 || !strings.HasSuffix(got.Detail, ", 2 beds") {
		t.Fatalf("result %+v", got)
	}

	uploads := fake.callsTo(http.MethodPost, "/jobs/upload")
	if len(uploads) != 3 {
		t.Fatalf("%d uploads, want beds 0, 1 and 2", len(uploads))
	}

	if query, _ := url.ParseQuery(uploads[2].Query); query.Get("bed") != "2" {
		t.Fatalf("the third slice asked for %v", query)
	}

	// A model rebuilt from meshes has one bed per project, and no probing.
	stl := &fakeSlicing{}
	if _, err := newTestEstimator(stl, nil).Estimate(context.Background(), cubeInput(t, Keep())); err != nil {
		t.Fatal(err)
	}

	if n := len(stl.callsTo(http.MethodPost, "/jobs/upload")); n != 1 {
		t.Fatalf("an STL sliced %d times", n)
	}
}

func TestEstimateSumsPackedBeds(t *testing.T) {
	obj := "o a\nv 0 0 0\nv 200 0 0\nv 0 180 0\nv 0 0 10\nf 1 3 2\nf 1 2 4\nf 1 4 3\nf 2 3 4\n" +
		"o b\nv 900 0 0\nv 1100 0 0\nv 900 180 0\nv 900 0 10\nf 5 7 6\nf 5 6 8\nf 5 8 7\nf 6 7 8\n"
	in := Input{Name: "two.obj", Path: writeTemp(t, "two.obj", []byte(obj)), Settings: Settings{InfillPercent: -1, Copies: 2}}

	fake := &fakeSlicing{}

	got, err := newTestEstimator(fake, nil).Estimate(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}

	// Two big parts take a bed each; two copies of the request double that.
	if got.Seconds != 4*3725 || !strings.HasSuffix(got.Detail, ", 2 beds") {
		t.Fatalf("result %+v", got)
	}
}
