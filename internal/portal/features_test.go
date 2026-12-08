package portal_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakematerials"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakesmtp"
	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/portal"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// fleet is a printer that takes every print and names itself.
type fleet struct{}

func (fleet) Print(_ context.Context, p deviceapi.PrintParams) (deviceapi.Started, error) {
	return deviceapi.Started{TransferID: "t1", Path: p.Path}, nil
}

func (fleet) Jobs(context.Context, deviceapi.JobsParams) (deviceapi.Jobs, error) {
	return deviceapi.Jobs{}, nil
}

func (fleet) Get(_ context.Context, p deviceapi.GetParams) (deviceapi.Device, error) {
	return deviceapi.Device{ID: p.ID, Name: "Printer One"}, nil
}

func (fleet) Command(context.Context, deviceapi.CommandParams) (deviceapi.Result, error) {
	return deviceapi.Result{OK: true}, nil
}

// estimator slices every file but STEP for ten minutes a copy, and fails a
// file whose name starts with "fail".
type estimator struct {
	mu    sync.Mutex
	ready bool
	why   string
	jobs  []app.EstimateJob
}

func (e *estimator) Supported(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))

	return ext != ".step" && ext != ".stp"
}

func (e *estimator) Estimate(_ context.Context, job app.EstimateJob) (app.EstimateResult, error) {
	e.mu.Lock()
	e.jobs = append(e.jobs, job)
	e.mu.Unlock()

	if strings.HasPrefix(job.Name, "fail") {
		return app.EstimateResult{}, errors.New("estimate: the slicer gave up")
	}

	return app.EstimateResult{Seconds: 600 * int64(job.Copies), Grams: 5 * float64(job.Copies)}, nil
}

func (e *estimator) Ready(context.Context) (bool, string) { return e.ready, e.why }

// photos answers the spools of fakematerials and the photo of the first
// material, and counts the photos it served.
type photos struct {
	stock  *fakematerials.Caller
	served atomic.Int32
}

const galaxyID = "0000000a-0000-0000-0000-000000000000"

func (p *photos) Call(ctx context.Context, params routesapi.CallParams) (routesapi.Response, error) {
	if params.Path == "/materials/"+galaxyID+"/photo" {
		p.served.Add(1)

		img := image.NewRGBA(image.Rect(0, 0, 600, 300))
		for x := range 600 {
			for y := range 300 {
				img.Set(x, y, color.RGBA{R: 200, A: 255})
			}
		}

		var buf bytes.Buffer
		_ = png.Encode(&buf, img)

		return routesapi.Response{Status: http.StatusOK, Body: buf.Bytes()}, nil
	}

	return p.stock.Call(ctx, params)
}

type env struct {
	t      *testing.T
	server *httptest.Server
	svc    *app.Service
	dir    string
	smtp   *fakesmtp.Server
	sent   settings.Sent
	live   *settings.Live
	offset atomic.Int64 // added to the wall clock
}

type option func(*settings.Sent, *app.Service)

// withMail points the module at a fake mail server.
func withMail(s *fakesmtp.Server) option {
	return func(sent *settings.Sent, _ *app.Service) {
		sent.SMTPHost, sent.SMTPPort, sent.SMTPFrom = s.Host, s.Port, "Print service <prints@example.edu>"
		sent.PortalURL = "http://portal.test"
	}
}

func newEnv(t *testing.T, options ...option) *env {
	t.Helper()

	e := &env{t: t, dir: t.TempDir()}

	st, err := store.Open(e.dir, func() time.Time { return time.Now().Add(time.Duration(e.offset.Load())) })
	if err != nil {
		t.Fatal(err)
	}

	sent := settings.Sent{
		ServiceName: "Test service", AllowedDomains: []string{"example.edu"}, RequireConfirmation: true, PickupStep: true,
		MaxUploadMiB: 1, MaxFiles: 3, SMTPPort: 587, Contact: "prints@example.edu", PortalURL: "http://portal.test",
	}

	live := &settings.Live{}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	e.svc = &app.Service{Store: st, Mail: mail.New(ctx, live.Get, t.Logf), Settings: live.Get, Log: t.Logf,
		Calls: fakematerials.Stock(), Fleet: fleet{}}

	for _, opt := range options {
		opt(&sent, e.svc)
	}

	values, err := settings.Read(sent)
	if err != nil {
		t.Fatal(err)
	}

	live.Set(values)
	e.sent, e.live = sent, live

	e.server = httptest.NewServer(portal.New(e.svc).Handler())
	t.Cleanup(e.server.Close)

	return e
}

func (e *env) advance(d time.Duration) { e.offset.Add(int64(d)) }

// client answers a client with its own cookies that does not follow
// redirects.
func (e *env) client() *http.Client {
	jar, _ := cookiejar.New(nil)

	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// do sends a request with the portal's header and answers the response and
// its body.
func (e *env) do(client *http.Client, method, path string, body []byte, header map[string]string) (*http.Response, []byte) {
	e.t.Helper()

	request, err := http.NewRequest(method, e.server.URL+path, bytes.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}

	request.Header.Set("X-Portal", "1")
	request.Header.Set("Content-Type", "application/json")

	for key, value := range header {
		if value == "" {
			request.Header.Del(key)
		} else {
			request.Header.Set(key, value)
		}
	}

	response, err := client.Do(request)
	if err != nil {
		e.t.Fatal(err)
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(response.Body)
	if err != nil {
		e.t.Fatal(err)
	}

	return response, raw
}

// call is do with a JSON body and answer.
func (e *env) call(client *http.Client, method, path string, body any) (int, map[string]any) {
	e.t.Helper()

	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}

	response, answer := e.do(client, method, path, raw, nil)

	var out map[string]any
	_ = json.Unmarshal(answer, &out)

	return response.StatusCode, out
}

// draft uploads one model and answers its id.
func (e *env) draft(client *http.Client, name, content string) string {
	e.t.Helper()

	response, raw := e.do(client, http.MethodPut, "/api/drafts?name="+url.QueryEscape(name), []byte(content), map[string]string{"Content-Type": "application/octet-stream"})
	if response.StatusCode != http.StatusCreated {
		e.t.Fatalf("the draft %s answered %d: %s", name, response.StatusCode, raw)
	}

	var kept app.Draft
	_ = json.Unmarshal(raw, &kept)

	return kept.ID
}

// form answers a submission of drafts with no answers of their own.
func form_(email string, drafts ...string) map[string]any {
	parts := []map[string]any{}
	for _, id := range drafts {
		parts = append(parts, map[string]any{"draft": id})
	}

	return map[string]any{
		"name": "Alice Example", "email": email, "accepted": true,
		"answers": map[string]any{"group": "Robotics club"},
		"all":     map[string]any{"material": []string{"Prusament PLA Jet Black"}},
		"parts":   parts,
	}
}

// submit sends a request of one cube for email and answers its tracking
// secret.
func (e *env) submit(email string, names ...string) string {
	e.t.Helper()

	client := e.client()

	var drafts []string
	for _, name := range names {
		drafts = append(drafts, e.draft(client, name, cubeSTL()))
	}

	status, answer := e.call(client, http.MethodPost, "/api/requests", form_(email, drafts...))
	if status != http.StatusCreated {
		e.t.Fatalf("submit answered %d: %v", status, answer)
	}

	link, _ := answer["link"].(string)
	if link == "" {
		e.t.Fatalf("no link: %v", answer)
	}

	return link[strings.LastIndex(link, "/")+1:]
}

func (e *env) track(secret string) app.PublicView {
	e.t.Helper()

	response, raw := e.do(http.DefaultClient, http.MethodGet, "/api/track/"+secret, nil, nil)
	if response.StatusCode != http.StatusOK {
		e.t.Fatalf("track answered %d: %s", response.StatusCode, raw)
	}

	var view app.PublicView
	if err := json.Unmarshal(raw, &view); err != nil {
		e.t.Fatal(err)
	}

	return view
}

// mailOn gives the portal a fake mail server and a portal_url, which e-mail
// sign-in needs, and answers the server. A request then needs no confirmation.
func (e *env) mailOn() *fakesmtp.Server {
	e.t.Helper()

	if e.smtp == nil {
		e.smtp = fakesmtp.Start(e.t)
	}

	sent := e.sent
	sent.SMTPHost, sent.SMTPPort, sent.SMTPFrom = e.smtp.Host, e.smtp.Port, "Print service <prints@example.edu>"
	sent.PortalURL, sent.RequireConfirmation = "http://portal.test", false

	values, err := settings.Read(sent)
	if err != nil {
		e.t.Fatal(err)
	}

	e.live.Set(values)

	return e.smtp
}

// signInPath asks for a sign-in link and answers its path, read from the mail
// the link goes in: the portal shows it to nobody else.
func (e *env) signInPath(client *http.Client, email string) string {
	e.t.Helper()

	server := e.mailOn()

	status, answer := e.call(client, http.MethodPost, "/api/signin", map[string]string{"email": email})
	if status != http.StatusOK || answer["mailed"] != true || answer["link"] != nil {
		e.t.Fatalf("sign-in answered %d: %v", status, answer)
	}

	for range 5 {
		if match := signinLink.FindString(server.Next(e.t, 10*time.Second).Body()); match != "" {
			return match
		}
	}

	e.t.Fatal("no sign-in mail arrived")

	return ""
}

// signIn signs a new client in through the mailed link.
func (e *env) signIn(email string) *http.Client {
	e.t.Helper()

	client := e.client()

	response, _ := e.do(client, http.MethodGet, e.signInPath(client, email), nil, nil)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/my" {
		e.t.Fatalf("the sign-in link answered %d to %q", response.StatusCode, response.Header.Get("Location"))
	}

	return client
}

// printing approves the request and puts all its waiting parts on a bed
// that prints on mk4-1, and answers the bed.
func (e *env) printing(requestIDs ...string) *store.Bed {
	e.t.Helper()

	for _, id := range requestIDs {
		if _, err := e.svc.Decide(id, store.StatusApproved, "", "user:staff-member"); err != nil {
			e.t.Fatal(err)
		}
	}

	var refs []app.PartRef
	for _, c := range e.svc.Candidates("") {
		refs = append(refs, app.PartRef{RequestID: c.RequestID, PartID: c.Part.ID})
	}

	bed := must(e.t)(e.svc.SaveBed("", app.BedInput{Name: "Plate", Parts: refs}, "user:staff-member"))

	staged := filepath.Join(e.dir, "tmp", "plate.gcode")
	text := "; estimated printing time (normal mode) = 1h 30m\n; filament used [g] = 20\n; printer_model = MK4S\n"
	if err := os.WriteFile(staged, []byte(text), 0o600); err != nil {
		e.t.Fatal(err)
	}

	must(e.t)(e.svc.AttachGcode(bed.ID, staged, "plate.gcode", "user:staff-member"))
	must(e.t)(e.svc.StartBed(context.Background(), bed.ID, "mk4-1", "user:staff-member"))
	e.svc.JobStarted("mk4-1", event.JobStarted{JobID: "job-1", Started: time.Now()})

	return must(e.t)(e.svc.FindBed(bed.ID))
}

// must answers a function that fails t on an error and answers the value.
func must(t *testing.T) func(*store.Bed, error) *store.Bed {
	return func(bed *store.Bed, err error) *store.Bed {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}

		return bed
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen in time", what)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func requestID(t *testing.T, e *env, secret string) string {
	t.Helper()

	return e.track(secret).ID
}

func TestConfigDescribesTheForm(t *testing.T) {
	e := newEnv(t)

	status, config := e.call(http.DefaultClient, http.MethodGet, "/api/config", nil)
	if status != http.StatusOK {
		t.Fatalf("config answered %d", status)
	}

	if config["service_name"] != "Test service" || config["contact"] != "prints@example.edu" || config["max_upload_mib"] != 1.0 ||
		config["max_files"] != 3.0 || config["mail"] != false || config["email"] != "" || config["any_material"] != "*" {
		t.Fatalf("config: %v", config)
	}

	if config["estimates"] != false || config["estimates_note"] != "Automatic estimates are off." {
		t.Errorf("estimates: %v %v", config["estimates"], config["estimates_note"])
	}

	if fmt.Sprint(config["extensions"]) != fmt.Sprint(app.ModelExtensions) || fmt.Sprint(config["allowed_domains"]) != "[example.edu]" {
		t.Errorf("extensions %v, domains %v", config["extensions"], config["allowed_domains"])
	}

	materials, _ := config["materials"].([]any)
	if len(materials) != 7 {
		t.Fatalf("materials: %v", materials)
	}

	first, _ := materials[0].(map[string]any)
	if first["name"] != "*" || first["label"] != "No preference" {
		t.Errorf("the first choice is %v", first)
	}

	for _, raw := range materials[1:] {
		choice, _ := raw.(map[string]any)
		// The stock Materials extension sends no photo or url: the choice has neither.
		if choice["in_stock"] != true || choice["photo"] != nil || choice["url"] != nil || choice["color"] == "" {
			t.Errorf("choice %v", choice)
		}
	}

	if fields, _ := config["form"].(map[string]any)["fields"].([]any); len(fields) == 0 {
		t.Error("the form has no questions")
	}

	client := e.signIn("alice@example.edu")
	if _, config = e.call(client, http.MethodGet, "/api/config", nil); config["email"] != "alice@example.edu" {
		t.Errorf("a signed-in config names %v", config["email"])
	}
}

func TestASubmissionKeepsEachPartsSettingsAndTheCustomQuestions(t *testing.T) {
	e := newEnv(t)

	spec := e.svc.Form()
	spec.Fields = append(spec.Fields,
		form.Field{ID: "department", Type: form.TypeSelect, Scope: form.ScopeRequest, Label: "Department", Required: true, Board: true,
			Options: []form.Option{{Value: "mech", Label: "Mechanical"}, {Value: "elec", Label: "Electrical"}}},
		form.Field{ID: "finish", Type: form.TypeText, Scope: form.ScopePart, Label: "Finish", Pattern: "matte|glossy", PatternHint: "matte or glossy"},
	)

	if _, err := e.svc.SetForm(spec); err != nil {
		t.Fatal(err)
	}

	client := e.client()
	bracket := e.draft(client, "bracket.stl", cubeSTL())
	lid := e.draft(client, "lid.stl", cubeSTL())

	body := map[string]any{
		"name": "Alice Example", "email": "alice@example.edu", "accepted": true,
		"answers": map[string]any{"department": "mech", "title": "Enclosure", "needed_by": time.Now().AddDate(0, 0, 7).Format(time.DateOnly)},
		"all":     map[string]any{"material": []string{"Prusament PLA Jet Black"}, "layer_height": "0.20"},
		"parts": []map[string]any{
			{"draft": bracket, "own": map[string]any{"copies": 3, "material": []string{"Prusament PETG Clear"}, "finish": "matte"}},
			{"draft": lid},
		},
	}

	// A refused answer names the question and keeps the drafts.
	refusals := []struct {
		name   string
		change func(map[string]any)
		want   string
	}{
		{"required", func(b map[string]any) { b["answers"] = map[string]any{"title": "Enclosure"} }, "Department"},
		{"not a choice", func(b map[string]any) { b["answers"] = map[string]any{"department": "civil"} }, "Department"},
		{"pattern", func(b map[string]any) {
			b["parts"] = []map[string]any{{"draft": bracket, "own": map[string]any{"finish": "shiny"}}, {"draft": lid}}
		}, "bracket.stl: \"Finish\": matte or glossy"},
		{"material", func(b map[string]any) { b["all"] = map[string]any{"material": []string{"Unobtainium"}} }, "Unobtainium"},
		{"too many copies", func(b map[string]any) {
			b["parts"] = []map[string]any{{"draft": bracket, "own": map[string]any{"copies": 51}}, {"draft": lid}}
		}, "Copies"},
		{"terms", func(b map[string]any) { b["accepted"] = false }, "terms"},
		{"no name", func(b map[string]any) { b["name"] = " " }, "name"},
		{"bad address", func(b map[string]any) { b["email"] = "alice" }, "e-mail address"},
	}

	for _, refusal := range refusals {
		copied := map[string]any{}
		for key, value := range body {
			copied[key] = value
		}

		refusal.change(copied)

		status, answer := e.call(client, http.MethodPost, "/api/requests", copied)
		if status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(answer["error"]), refusal.want) {
			t.Errorf("%s: answered %d %v, want 400 naming %q", refusal.name, status, answer, refusal.want)
		}
	}

	status, answer := e.call(client, http.MethodPost, "/api/requests", body)
	if status != http.StatusCreated || answer["confirming"] != false || answer["mailed"] != false {
		t.Fatalf("submit answered %d: %v", status, answer)
	}

	link, _ := answer["link"].(string)
	view := e.track(link[strings.LastIndex(link, "/")+1:])

	if view.Title != "Enclosure" || view.Total != 4 || len(view.Files) != 2 || view.Options.NeededBy == "" {
		t.Fatalf("view: %+v", view)
	}

	own, shared := view.Files[0].Settings, view.Files[1].Settings
	if own.Copies != 3 || fmt.Sprint(own.Materials) != "[Prusament PETG Clear]" || !own.Own || own.LayerHeight != "0.20" {
		t.Errorf("the bracket's settings: %+v", own)
	}

	if shared.Copies != 1 || len(shared.Materials) != 0 || shared.Own || shared.LayerHeight != "0.20" || shared.Infill != "15" {
		t.Errorf("the lid's settings: %+v", shared)
	}

	var finish string
	for _, a := range own.Answers {
		if a.ID == "finish" {
			finish = a.Text
		}
	}

	if finish != "matte" {
		t.Errorf("the part question was not kept: %+v", own.Answers)
	}

	for i, part := range view.Parts {
		want := "[Prusament PETG Clear]"
		if i == 3 {
			want = "[Prusament PLA Jet Black]"
		}

		if fmt.Sprint(part.Materials) != want || part.Status != store.PartWaiting {
			t.Errorf("part %d: %+v, want %s", i, part, want)
		}
	}

	var department string
	for _, a := range view.Answers {
		if a.ID == "department" {
			department = a.Text
		}
	}

	if department != "Mechanical" {
		t.Errorf("answers: %+v", view.Answers)
	}

	if rows := e.svc.Summaries(); len(rows) != 1 || rows[0].Group != "Mechanical" {
		t.Errorf("the board shows %+v", rows)
	}
}

func TestDraftsCanBeDroppedAndNeedAName(t *testing.T) {
	e := newEnv(t)
	client := e.client()

	if response, _ := e.do(client, http.MethodPut, "/api/drafts", []byte("solid"), nil); response.StatusCode != http.StatusBadRequest {
		t.Errorf("a draft with no name answered %d", response.StatusCode)
	}

	if response, _ := e.do(client, http.MethodPut, "/api/drafts?name=empty.stl", nil, nil); response.StatusCode != http.StatusBadRequest {
		t.Errorf("an empty draft answered %d", response.StatusCode)
	}

	id := e.draft(client, "a.stl", "solid a")

	if response, _ := e.do(client, http.MethodDelete, "/api/drafts/"+id, nil, nil); response.StatusCode != http.StatusNoContent {
		t.Fatalf("delete answered %d", response.StatusCode)
	}

	status, answer := e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu", id))
	if status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(answer["error"]), "expired") {
		t.Errorf("a dropped draft answered %d %v", status, answer)
	}

	if status, answer = e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu")); status != http.StatusBadRequest ||
		!strings.Contains(fmt.Sprint(answer["error"]), "at least one model") {
		t.Errorf("a request with no file answered %d %v", status, answer)
	}

	if response, _ := e.do(client, http.MethodPost, "/api/requests", []byte("{"), nil); response.StatusCode != http.StatusBadRequest {
		t.Errorf("a cut form answered %d", response.StatusCode)
	}
}

func TestUploadLimits(t *testing.T) {
	e := newEnv(t)
	client := e.client()

	exact := e.draft(client, "exact.stl", strings.Repeat("x", 1<<20))

	response, raw := e.do(client, http.MethodPut, "/api/drafts?name=over.stl", bytes.Repeat([]byte("x"), 1<<20+1), nil)
	if (response.StatusCode != http.StatusBadRequest && response.StatusCode != http.StatusRequestEntityTooLarge) || !strings.Contains(string(raw), "1 MiB") {
		t.Errorf("one byte over the limit answered %d: %s", response.StatusCode, raw)
	}

	// The files of a request together stay under the limit too.
	small := e.draft(client, "small.stl", "solid small")

	status, answer := e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu", exact, small))
	if status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(answer["error"]), "together are larger than 1 MiB") {
		t.Errorf("files over the total answered %d %v", status, answer)
	}

	var four []string
	for i := range 4 {
		four = append(four, e.draft(client, fmt.Sprintf("p%d.stl", i), "solid p"))
	}

	if status, answer = e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu", four...)); status != http.StatusBadRequest ||
		!strings.Contains(fmt.Sprint(answer["error"]), "at most 3 files") {
		t.Errorf("four files answered %d %v", status, answer)
	}

	// The exact limit alone is taken.
	if status, answer = e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu", exact)); status != http.StatusCreated {
		t.Errorf("a file of exactly 1 MiB answered %d %v", status, answer)
	}
}

func TestEveryWriteNeedsThePortalHeader(t *testing.T) {
	e := newEnv(t)

	routes := []struct{ method, path string }{
		{http.MethodPost, "/api/requests"},
		{http.MethodPut, "/api/drafts?name=a.stl"},
		{http.MethodDelete, "/api/drafts/x"},
		{http.MethodPost, "/api/estimates"},
		{http.MethodPost, "/api/signin"},
		{http.MethodPost, "/api/signout"},
		{http.MethodPost, "/api/track/x/comments"},
		{http.MethodPost, "/api/track/x/cancel"},
		{http.MethodPost, "/api/my/x/comments"},
		{http.MethodPost, "/api/my/x/cancel"},
	}

	for _, route := range routes {
		response, raw := e.do(http.DefaultClient, route.method, route.path, []byte("{}"), map[string]string{"X-Portal": ""})
		if response.StatusCode != http.StatusForbidden || !strings.Contains(string(raw), "portal itself") {
			t.Errorf("%s %s without X-Portal answered %d", route.method, route.path, response.StatusCode)
		}
	}
}

func TestTheFormEstimate(t *testing.T) {
	off := newEnv(t)
	client := off.client()
	id := off.draft(client, "cube.stl", cubeSTL())

	if status, answer := off.call(client, http.MethodPost, "/api/estimates", map[string]any{"parts": []map[string]any{{"draft": id}}}); status != http.StatusConflict ||
		answer["error"] != "Automatic estimates are off." {
		t.Errorf("estimates off answered %d %v", status, answer)
	}

	slicer := &estimator{ready: true}
	e := newEnv(t, func(_ *settings.Sent, svc *app.Service) { svc.Estimator = slicer })
	client = e.client()

	if _, config := e.call(client, http.MethodGet, "/api/config", nil); config["estimates"] != true {
		t.Errorf("config says estimates %v", config["estimates"])
	}

	cube := e.draft(client, "cube.stl", cubeSTL())
	step := e.draft(client, "enclosure.step", "ISO-10303-21;")
	failing := e.draft(client, "fail.stl", cubeSTL())

	refusals := []struct {
		name string
		body string
		code int
	}{
		{"cut", "{", http.StatusBadRequest},
		{"no parts", `{"parts":[]}`, http.StatusBadRequest},
		{"unknown draft", `{"parts":[{"draft":"gone"}]}`, http.StatusBadRequest},
		{"too many", `{"parts":[{"draft":"a"},{"draft":"b"},{"draft":"c"},{"draft":"d"}]}`, http.StatusBadRequest},
		{"bad answer", `{"all":{"copies":0},"parts":[{"draft":"` + cube + `"}]}`, http.StatusBadRequest},
	}

	for _, refusal := range refusals {
		if response, raw := e.do(client, http.MethodPost, "/api/estimates", []byte(refusal.body), nil); response.StatusCode != refusal.code {
			t.Errorf("%s answered %d: %s", refusal.name, response.StatusCode, raw)
		}
	}

	status, answer := e.call(client, http.MethodPost, "/api/estimates", map[string]any{
		"all":   map[string]any{"copies": 2},
		"parts": []map[string]any{{"draft": cube}, {"draft": step}, {"draft": failing, "own": map[string]any{"copies": 1}}},
	})
	if status != http.StatusAccepted || answer["id"] == "" {
		t.Fatalf("estimate answered %d %v", status, answer)
	}

	var view app.FormEstimate

	eventually(t, "the form estimate", func() bool {
		response, raw := e.do(client, http.MethodGet, "/api/estimates/"+fmt.Sprint(answer["id"]), nil, nil)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("poll answered %d", response.StatusCode)
		}

		_ = json.Unmarshal(raw, &view)

		return view.Done
	})

	states := []string{view.Parts[0].State, view.Parts[1].State, view.Parts[2].State}
	if fmt.Sprint(states) != "[done unsupported failed]" {
		t.Fatalf("states %v: %+v", states, view.Parts)
	}

	if view.Seconds != 1200 || view.Grams != 10 || !view.Partial || !strings.Contains(view.Parts[2].Detail, "the slicer gave up") {
		t.Errorf("totals: %+v", view)
	}

	if status, _ = e.call(client, http.MethodGet, "/api/estimates/unknown", nil); status != http.StatusNotFound {
		t.Errorf("an unknown estimate answered %d", status)
	}

	slicer.ready, slicer.why = false, "The slicer is offline."
	if status, answer = e.call(client, http.MethodPost, "/api/estimates", map[string]any{"parts": []map[string]any{{"draft": cube}}}); status != http.StatusConflict ||
		answer["error"] != "The slicer is offline." {
		t.Errorf("a slicer that is not ready answered %d %v", status, answer)
	}
}

func TestTheTrackerShowsTheAutomaticEstimate(t *testing.T) {
	e := newEnv(t, func(_ *settings.Sent, svc *app.Service) { svc.Estimator = &estimator{ready: true} })

	secret := e.submit("alice@example.edu", "cube.stl", "enclosure.step")

	var view app.PublicView

	eventually(t, "the automatic estimate", func() bool {
		view = e.track(secret)

		return view.Estimate != nil && view.Estimate.State != store.EstimatePending
	})

	if view.Estimate.State != store.EstimateDone || view.Estimate.Seconds != 600 || view.Estimate.Detail != "Without enclosure.step." || view.Estimate.By != "" {
		t.Errorf("request estimate %+v", view.Estimate)
	}

	if view.Files[0].Estimate.State != store.EstimateDone || view.Files[1].Estimate.State != store.EstimateUnsupported {
		t.Errorf("file estimates %+v %+v", view.Files[0].Estimate, view.Files[1].Estimate)
	}

	// A failed slice reads as staff estimating it, without the slicer's words.
	failed := e.submit("alice@example.edu", "fail.stl")

	eventually(t, "the failed estimate", func() bool {
		view = e.track(failed)

		return view.Estimate != nil && view.Estimate.State != store.EstimatePending
	})

	if view.Estimate.State != store.EstimateFailed || view.Files[0].Estimate.Detail != "Staff will estimate it." {
		t.Errorf("failed estimate %+v / %+v", view.Estimate, view.Files[0].Estimate)
	}

	_, raw := e.do(http.DefaultClient, http.MethodGet, "/api/track/"+failed, nil, nil)
	if strings.Contains(string(raw), "gave up") || strings.Contains(string(raw), `"by"`) {
		t.Errorf("the tracker carries the slicer's error or who estimated: %s", raw)
	}
}

var (
	trackLink  = regexp.MustCompile(`/r/([A-Za-z0-9_-]+)`)
	signinLink = regexp.MustCompile(`/signin/([A-Za-z0-9_-]+)`)
)

func TestARequestWaitsForTheEmailToBeConfirmed(t *testing.T) {
	smtp := fakesmtp.Start(t)
	e := newEnv(t, withMail(smtp), func(sent *settings.Sent, _ *app.Service) { sent.StaffEmails = []string{"desk@example.edu"} })

	client := e.client()
	id := e.draft(client, "bracket.stl", cubeSTL())

	status, answer := e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu", id))
	if status != http.StatusCreated || answer["confirming"] != true || answer["mailed"] != true {
		t.Fatalf("submit answered %d %v", status, answer)
	}

	// Whoever typed the address learns nothing: the link goes by mail only.
	if _, ok := answer["link"]; ok {
		t.Fatalf("an anonymous submission got its link: %v", answer)
	}

	msg := smtp.Next(t, 10*time.Second)
	if fmt.Sprint(msg.To) != "[alice@example.edu]" || !strings.HasPrefix(msg.Header("Subject"), "[Test service] #0001") ||
		!strings.HasPrefix(msg.Header("Message-ID"), "<request-") || !strings.HasSuffix(msg.Header("Message-ID"), "@example.edu>") {
		t.Fatalf("confirmation: to %v, subject %q, id %q", msg.To, msg.Header("Subject"), msg.Header("Message-ID"))
	}

	if !strings.Contains(msg.Body(), "confirm your e-mail address") || !strings.Contains(msg.Body(), "bracket.stl") {
		t.Errorf("confirmation body:\n%s", msg.Body())
	}

	match := trackLink.FindStringSubmatch(msg.Body())
	if match == nil {
		t.Fatalf("no tracking link in:\n%s", msg.Body())
	}

	if rows := e.svc.Summaries(); rows[0].Status != store.StatusUnconfirmed {
		t.Fatalf("before confirming the request is %s", rows[0].Status)
	}

	smtp.None(t, 100*time.Millisecond) // staff hear of it only once it is confirmed

	if view := e.track(match[1]); view.Status != store.StatusSubmitted {
		t.Fatalf("after opening the link the request is %s", view.Status)
	}

	if staffMsg := smtp.Next(t, 10*time.Second); fmt.Sprint(staffMsg.To) != "[desk@example.edu]" || !strings.Contains(staffMsg.Header("Subject"), "New request #0001") {
		t.Errorf("staff got %v %q", staffMsg.To, staffMsg.Header("Subject"))
	}

	// Signing in by mail; a signed-in requester is shown the link.
	status, answer = e.call(client, http.MethodPost, "/api/signin", map[string]string{"email": "alice@example.edu"})
	if status != http.StatusOK || answer["mailed"] != true || answer["link"] != nil {
		t.Fatalf("sign-in answered %d %v", status, answer)
	}

	signin := smtp.Next(t, 10*time.Second)

	match = signinLink.FindStringSubmatch(signin.Body())
	if match == nil {
		t.Fatalf("no sign-in link in:\n%s", signin.Body())
	}

	if response, _ := e.do(client, http.MethodGet, "/signin/"+match[1], nil, nil); response.StatusCode != http.StatusSeeOther {
		t.Fatalf("the sign-in link answered %d", response.StatusCode)
	}

	id = e.draft(client, "lid.stl", cubeSTL())
	if status, answer = e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu", id)); status != http.StatusCreated || answer["link"] == nil {
		t.Errorf("a signed-in submission answered %d %v", status, answer)
	}
}

func TestOnlyAllowedDomainsSubmitAndSignIn(t *testing.T) {
	e := newEnv(t)
	e.mailOn()

	cases := []struct {
		email string
		ok    bool
	}{
		{"alice@example.edu", true},
		{"bob@cise.example.edu", true},
		{"Carol@Example.EDU", true},
		{"mallory@example.edu.evil.example.com", false},
		{"mallory@notexample.edu", false},
		{"mallory@gmail.com", false},
	}

	for _, c := range cases {
		client := e.client()
		id := e.draft(client, "a.stl", "solid a")

		status, answer := e.call(client, http.MethodPost, "/api/requests", form_(c.email, id))
		if (status == http.StatusCreated) != c.ok {
			t.Errorf("submit from %s answered %d %v", c.email, status, answer)
		}

		if !c.ok && !strings.Contains(fmt.Sprint(answer["error"]), "example.edu") {
			t.Errorf("the refusal for %s does not name the domain: %v", c.email, answer)
		}

		if status, answer = e.call(client, http.MethodPost, "/api/signin", map[string]string{"email": c.email}); (status == http.StatusOK) != c.ok {
			t.Errorf("sign-in from %s answered %d %v", c.email, status, answer)
		}
	}
}

func TestTheTrackerLeaksNothing(t *testing.T) {
	e := newEnv(t)

	alice := e.submit("alice@example.edu", "bracket.stl")

	client := e.client()
	id := e.draft(client, "gear.stl", cubeSTL())
	body := form_("bob@example.edu", id)
	body["name"] = "Bob Example"

	status, answer := e.call(client, http.MethodPost, "/api/requests", body)
	if status != http.StatusCreated {
		t.Fatalf("bob's submit answered %d %v", status, answer)
	}

	aliceID := requestID(t, e, alice)
	bobLink, _ := answer["link"].(string)
	bobID := requestID(t, e, bobLink[strings.LastIndex(bobLink, "/")+1:])

	if _, err := e.svc.Comment(aliceID, "Internal: check the wall thickness", false, "user:staff-member"); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.Comment(aliceID, "We will print this tomorrow.", true, "user:staff-member"); err != nil {
		t.Fatal(err)
	}

	bed := e.printing(aliceID, bobID)
	if len(bed.Parts) != 2 {
		t.Fatalf("the shared bed has %d parts", len(bed.Parts))
	}

	response, raw := e.do(http.DefaultClient, http.MethodGet, "/api/track/"+alice, nil, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("track answered %d", response.StatusCode)
	}

	request, err := e.svc.Find(aliceID)
	if err != nil {
		t.Fatal(err)
	}

	text := string(raw)
	for _, secret := range []string{
		"bob@example.edu", "Bob Example", "gear", e.svc.Store.Dir(), "files/" + aliceID, request.Files[0].Path, request.Files[0].SHA256,
		"user:staff-member", "wall thickness", bed.Gcode.Path, "mk4-1",
	} {
		if strings.Contains(text, secret) {
			t.Errorf("the tracker carries %q:\n%s", secret, text)
		}
	}

	var view app.PublicView
	_ = json.Unmarshal(raw, &view)

	if view.Email != "alice@example.edu" || view.Parts[0].Bed == nil || view.Parts[0].Bed.Parts != 2 || view.Parts[0].Bed.Status != store.BedPrinting {
		t.Errorf("view: %+v %+v", view, view.Parts[0].Bed)
	}

	var public bool
	for _, entry := range view.Timeline {
		if entry.Text == "We will print this tomorrow." && entry.From != "you" && entry.From != "system" {
			public = true
		}
	}

	if !public {
		t.Errorf("the public comment is missing: %+v", view.Timeline)
	}
}

func TestMyRequestsBehindASignIn(t *testing.T) {
	e := newEnv(t)

	alice := e.submit("alice@example.edu", "bracket.stl")
	bob := e.submit("bob@example.edu", "gear.stl")
	aliceID, bobID := requestID(t, e, alice), requestID(t, e, bob)

	stranger := e.client()

	if status, mine := e.call(stranger, http.MethodGet, "/api/my", nil); status != http.StatusOK || mine["email"] != "" || len(mine["requests"].([]any)) != 0 {
		t.Errorf("signed out, /api/my answered %d %v", status, mine)
	}

	if status, _ := e.call(stranger, http.MethodGet, "/api/my/"+aliceID, nil); status != http.StatusUnauthorized {
		t.Errorf("signed out, a request answered %d", status)
	}

	client := e.signIn("Alice@Example.EDU")

	status, mine := e.call(client, http.MethodGet, "/api/my", nil)
	rows, _ := mine["requests"].([]any)

	if status != http.StatusOK || mine["email"] != "alice@example.edu" || len(rows) != 1 || rows[0].(map[string]any)["id"] != aliceID {
		t.Fatalf("/api/my answered %d %v", status, mine)
	}

	if status, _ = e.call(client, http.MethodGet, "/api/my/"+aliceID, nil); status != http.StatusOK {
		t.Errorf("her own request answered %d", status)
	}

	for _, path := range []string{"/api/my/" + bobID, "/api/my/nope"} {
		if status, _ = e.call(client, http.MethodGet, path, nil); status != http.StatusNotFound {
			t.Errorf("%s answered %d", path, status)
		}
	}

	if status, _ = e.call(client, http.MethodPost, "/api/my/"+bobID+"/comments", map[string]string{"text": "hi"}); status != http.StatusNotFound {
		t.Errorf("a comment on bob's request answered %d", status)
	}

	status, view := e.call(client, http.MethodPost, "/api/my/"+aliceID+"/comments", map[string]string{"text": "Black, please"})
	if timeline, _ := view["timeline"].([]any); status != http.StatusOK || !strings.Contains(fmt.Sprint(timeline[len(timeline)-1]), "Black, please") {
		t.Errorf("comment answered %d %v", status, view)
	}

	for _, body := range [][]byte{[]byte(`{"text":"  "}`), []byte("{")} {
		if response, _ := e.do(client, http.MethodPost, "/api/my/"+aliceID+"/comments", body, nil); response.StatusCode != http.StatusBadRequest {
			t.Errorf("comment %s answered %d", body, response.StatusCode)
		}
	}

	if status, view = e.call(client, http.MethodPost, "/api/my/"+aliceID+"/cancel", nil); status != http.StatusOK || view["status"] != store.StatusCanceled ||
		view["can_cancel"] != false {
		t.Errorf("cancel answered %d %v", status, view)
	}

	if status, _ = e.call(client, http.MethodPost, "/api/my/"+aliceID+"/cancel", nil); status != http.StatusConflict {
		t.Errorf("a second cancel answered %d", status)
	}

	if status, _ = e.call(client, http.MethodPost, "/api/signout", nil); status != http.StatusOK {
		t.Errorf("sign-out answered %d", status)
	}

	if _, mine = e.call(client, http.MethodGet, "/api/my", nil); mine["email"] != "" {
		t.Errorf("still signed in after signing out: %v", mine)
	}
}

func TestTheSessionCookie(t *testing.T) {
	e := newEnv(t)
	client := e.client()

	path := e.signInPath(client, "alice@example.edu")

	response, _ := e.do(client, http.MethodGet, path, nil, map[string]string{"X-Forwarded-Proto": "https"})
	cookie := response.Header.Get("Set-Cookie")

	for _, want := range []string{"pr_session=", "HttpOnly", "SameSite=Lax", "Secure", "Path=/"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("the cookie %q lacks %s", cookie, want)
		}
	}

	// A link works once.
	response, _ = e.do(e.client(), http.MethodGet, path, nil, nil)
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/my?signin=expired" {
		t.Errorf("a used link answered %d to %q", response.StatusCode, response.Header.Get("Location"))
	}

	// A plain address sets no Secure cookie, and a link expires after 20 minutes.
	path = e.signInPath(client, "bob@example.edu")

	e.advance(21 * time.Minute)

	if response, _ = e.do(e.client(), http.MethodGet, path, nil, nil); response.Header.Get("Location") != "/my?signin=expired" {
		t.Errorf("an expired link answered %d to %q", response.StatusCode, response.Header.Get("Location"))
	}

	response, _ = e.do(e.client(), http.MethodGet, e.signInPath(client, "carol@example.edu"), nil, nil)
	if cookie = response.Header.Get("Set-Cookie"); strings.Contains(cookie, "Secure") {
		t.Errorf("a plain-http cookie is Secure: %q", cookie)
	}

	if response, _ = e.do(client, http.MethodPost, "/api/signin", []byte("{"), nil); response.StatusCode != http.StatusBadRequest {
		t.Errorf("a cut sign-in answered %d", response.StatusCode)
	}
}

func TestTooManyAttemptsAreRefused(t *testing.T) {
	e := newEnv(t)
	e.mailOn()

	for i := range 12 {
		if response, _ := e.do(http.DefaultClient, http.MethodPost, "/api/requests", []byte("{"), nil); response.StatusCode != http.StatusBadRequest {
			t.Fatalf("submission %d answered %d", i, response.StatusCode)
		}
	}

	if response, _ := e.do(http.DefaultClient, http.MethodPost, "/api/requests", []byte("{"), nil); response.StatusCode != http.StatusTooManyRequests {
		t.Errorf("the 13th submission in an hour answered %d", response.StatusCode)
	}

	for i := range 4 {
		if status, _ := e.call(http.DefaultClient, http.MethodPost, "/api/signin", map[string]string{"email": "dana@example.edu"}); status != http.StatusOK {
			t.Fatalf("sign-in %d answered %d", i, status)
		}
	}

	if status, _ := e.call(http.DefaultClient, http.MethodPost, "/api/signin", map[string]string{"email": "dana@example.edu"}); status != http.StatusTooManyRequests {
		t.Errorf("the fifth sign-in link in ten minutes answered %d", status)
	}
}

func TestCancelIsRefusedOnceAPartIsOnABed(t *testing.T) {
	e := newEnv(t)
	secret := e.submit("alice@example.edu", "bracket.stl")
	id := requestID(t, e, secret)

	if view := e.track(secret); !view.CanCancel {
		t.Fatal("a submitted request cannot be canceled")
	}

	if _, err := e.svc.Decide(id, store.StatusApproved, "", "user:staff-member"); err != nil {
		t.Fatal(err)
	}

	c := e.svc.Candidates("")
	must(t)(e.svc.SaveBed("", app.BedInput{Parts: []app.PartRef{{RequestID: id, PartID: c[0].Part.ID}}}, "user:staff-member"))

	if view := e.track(secret); view.CanCancel || view.Parts[0].Status != "scheduled" {
		t.Errorf("a planned part reads %+v, can cancel %v", view.Parts[0], view.CanCancel)
	}

	if status, answer := e.call(http.DefaultClient, http.MethodPost, "/api/track/"+secret+"/cancel", nil); status != http.StatusConflict ||
		!strings.Contains(fmt.Sprint(answer["error"]), "on a bed") {
		t.Errorf("cancel answered %d %v", status, answer)
	}

	if status, _ := e.call(http.DefaultClient, http.MethodGet, "/api/track/wrong", nil); status != http.StatusNotFound {
		t.Errorf("a wrong secret answered %d", status)
	}
}

func TestMeshRoutesOfOwnedAndTrackedFiles(t *testing.T) {
	e := newEnv(t)
	secret := e.submit("alice@example.edu", "cube.stl")
	view := e.track(secret)
	file := view.Files[0].ID

	client := e.signIn("alice@example.edu")

	if status, body := e.call(client, http.MethodGet, "/api/my/"+view.ID+"/files/"+file+"/mesh", nil); status != http.StatusOK || body["triangles_total"] != 12.0 {
		t.Errorf("the owned mesh answered %d %v", status, body)
	}

	for _, path := range []string{"/api/my/" + view.ID + "/files/nope/mesh", "/api/track/" + secret + "/files/nope/mesh"} {
		if status, _ := e.call(client, http.MethodGet, path, nil); status != http.StatusNotFound {
			t.Errorf("%s answered %d", path, status)
		}
	}
}

func TestMaterialImages(t *testing.T) {
	materials := &photos{stock: fakematerials.Stock()}
	e := newEnv(t, func(_ *settings.Sent, svc *app.Service) { svc.Calls = materials })

	response, raw := e.do(http.DefaultClient, http.MethodGet, "/material-images/"+galaxyID, nil, nil)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "image/jpeg" ||
		!strings.Contains(response.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("the image answered %d %v", response.StatusCode, response.Header)
	}

	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}

	if b := img.Bounds(); b.Dx() != 480 || b.Dy() != 240 {
		t.Errorf("the preview is %dx%d, want 480x240", b.Dx(), b.Dy())
	}

	if response, again := e.do(http.DefaultClient, http.MethodGet, "/material-images/"+galaxyID, nil, nil); response.StatusCode != http.StatusOK ||
		!bytes.Equal(again, raw) || materials.served.Load() != 1 {
		t.Errorf("the second look answered %d and fetched %d photos", response.StatusCode, materials.served.Load())
	}

	for _, id := range []string{"0000000b-0000-0000-0000-000000000000", "not-hex!", "abc"} {
		if response, _ := e.do(http.DefaultClient, http.MethodGet, "/material-images/"+id, nil, nil); response.StatusCode != http.StatusNotFound {
			t.Errorf("%s answered %d", id, response.StatusCode)
		}
	}
}

func TestTheTrackerShowsTheCameraWhilePrinting(t *testing.T) {
	var lists atomic.Int32

	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cam-token" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		switch r.URL.Path {
		case "/api/v1/cameras":
			lists.Add(1)
			_, _ = io.WriteString(w, `{"items":[{"name":"spare","device_id":"mk4-1","serving":false,"snapshot":true},`+
				`{"name":"front cam","device_id":"mk4-1","serving":true,"snapshot":true},{"name":"no-shot","device_id":"xl-1","snapshot":false}]}`)
		case "/api/v1/cameras/front cam/snapshot":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = io.WriteString(w, "JPEG-BYTES")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(core.Close)

	e := newEnv(t, func(sent *settings.Sent, _ *app.Service) { sent.CameraToken, sent.CoreURL = "cam-token", core.URL })
	secret := e.submit("alice@example.edu", "bracket.stl")

	if response, _ := e.do(http.DefaultClient, http.MethodGet, "/api/track/"+secret+"/camera", nil, nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("a camera answered %d before printing", response.StatusCode)
	}

	if view := e.track(secret); view.Camera || view.Printer != "" {
		t.Errorf("the view offers a camera before printing: %+v", view)
	}

	e.printing(requestID(t, e, secret))

	if view := e.track(secret); !view.Camera || view.Printer != "Printer One" {
		t.Errorf("the view while printing: camera %v printer %q", view.Camera, view.Printer)
	}

	response, raw := e.do(http.DefaultClient, http.MethodGet, "/api/track/"+secret+"/camera", nil, nil)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "image/jpeg" || string(raw) != "JPEG-BYTES" {
		t.Fatalf("the camera answered %d %q %q", response.StatusCode, response.Header.Get("Content-Type"), raw)
	}

	// A second look within seconds is the same frame, not another list.
	if _, again := e.do(http.DefaultClient, http.MethodGet, "/api/track/"+secret+"/camera", nil, nil); string(again) != "JPEG-BYTES" || lists.Load() != 1 {
		t.Errorf("the second look listed the cameras %d times", lists.Load())
	}

	// A wrong token never shows a picture.
	wrong := newEnv(t, func(sent *settings.Sent, _ *app.Service) { sent.CameraToken, sent.CoreURL = "other", core.URL })
	other := wrong.submit("alice@example.edu", "bracket.stl")
	wrong.printing(requestID(t, wrong, other))

	if response, _ := wrong.do(http.DefaultClient, http.MethodGet, "/api/track/"+other+"/camera", nil, nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("a refused token answered %d", response.StatusCode)
	}

	// Without a camera token the view offers none, even while printing.
	off := newEnv(t)
	plain := off.submit("alice@example.edu", "bracket.stl")
	off.printing(requestID(t, off, plain))

	if view := off.track(plain); view.Camera {
		t.Error("a module with no camera token offers a camera")
	}

	if response, _ := off.do(http.DefaultClient, http.MethodGet, "/api/track/"+plain+"/camera", nil, nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("no camera token answered %d", response.StatusCode)
	}

	client := off.signIn("alice@example.edu")
	if response, _ := off.do(client, http.MethodGet, "/api/my/"+requestID(t, off, plain)+"/camera", nil, nil); response.StatusCode != http.StatusNotFound {
		t.Errorf("the owned camera with no token answered %d", response.StatusCode)
	}
}

func TestDownloadLinks(t *testing.T) {
	e := newEnv(t)
	client := e.client()

	first := e.draft(client, "part.stl", "solid one")
	second := e.draft(client, "part.stl", "solid two")
	third := e.draft(client, "lid.stl", "solid lid")

	status, answer := e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu", first, second, third))
	if status != http.StatusCreated {
		t.Fatalf("submit answered %d %v", status, answer)
	}

	link, _ := answer["link"].(string)
	request, err := e.svc.Find(requestID(t, e, link[strings.LastIndex(link, "/")+1:]))
	if err != nil {
		t.Fatal(err)
	}

	secretOf := func(link string) string { return link[strings.LastIndex(link, "/dl/"):] }

	all, err := e.svc.DownloadLink(request.ID, "")
	if err != nil {
		t.Fatal(err)
	}

	response, raw := e.do(http.DefaultClient, http.MethodGet, secretOf(all), nil, nil)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/zip" ||
		!strings.Contains(response.Header.Get("Content-Disposition"), "request-0001.zip") {
		t.Fatalf("the zip answered %d %v", response.StatusCode, response.Header)
	}

	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	for _, f := range archive.File {
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		r.Close()
		got[f.Name] = string(data)
	}

	if got["part.stl"] != "solid one" || got["2-part.stl"] != "solid two" || got["lid.stl"] != "solid lid" || len(got) != 3 {
		t.Errorf("the zip holds %v", got)
	}

	one, err := e.svc.DownloadLink(request.ID, request.Files[2].ID)
	if err != nil {
		t.Fatal(err)
	}

	response, raw = e.do(http.DefaultClient, http.MethodGet, secretOf(one), nil, nil)
	if response.StatusCode != http.StatusOK || string(raw) != "solid lid" ||
		response.Header.Get("Content-Disposition") != `attachment; filename=lid.stl` {
		t.Errorf("one file answered %d %q %q", response.StatusCode, response.Header.Get("Content-Disposition"), raw)
	}

	// A file gone from the disk answers so.
	if err = os.Remove(e.svc.Store.Abs(request.Files[2].Path)); err != nil {
		t.Fatal(err)
	}

	if response, _ = e.do(http.DefaultClient, http.MethodGet, secretOf(one), nil, nil); response.StatusCode != http.StatusGone {
		t.Errorf("a missing file answered %d", response.StatusCode)
	}

	// A bed's project downloads by its own link.
	if _, err = e.svc.Decide(request.ID, store.StatusApproved, "", "user:staff-member"); err != nil {
		t.Fatal(err)
	}

	c := e.svc.Candidates("")
	bed := must(t)(e.svc.SaveBed("", app.BedInput{Name: "Plate", Parts: []app.PartRef{{RequestID: c[0].RequestID, PartID: c[0].Part.ID}}}, "user:staff-member"))

	staged := filepath.Join(e.dir, "tmp", "saved.3mf")
	if err = os.WriteFile(staged, []byte("PK project"), 0o600); err != nil {
		t.Fatal(err)
	}

	must(t)(e.svc.AttachProject(bed.ID, staged, "plate.3mf", "user:staff-member"))

	project, err := e.svc.ProjectLink(bed.ID)
	if err != nil {
		t.Fatal(err)
	}

	if response, raw = e.do(http.DefaultClient, http.MethodGet, secretOf(project), nil, nil); response.StatusCode != http.StatusOK || string(raw) != "PK project" ||
		!strings.Contains(response.Header.Get("Content-Disposition"), "plate.3mf") {
		t.Errorf("the project answered %d %q", response.StatusCode, raw)
	}

	e.advance(16 * time.Minute)

	for _, link := range []string{all, project, "/dl/unknown"} {
		if response, _ = e.do(http.DefaultClient, http.MethodGet, secretOf(link), nil, nil); response.StatusCode != http.StatusNotFound {
			t.Errorf("%s answered %d after it expired", link, response.StatusCode)
		}
	}
}

func TestSmallRoutes(t *testing.T) {
	e := newEnv(t)

	if response, raw := e.do(http.DefaultClient, http.MethodGet, "/healthz", nil, nil); response.StatusCode != http.StatusOK || string(raw) != "ok" {
		t.Errorf("healthz answered %d %q", response.StatusCode, raw)
	}

	if response, _ := e.do(http.DefaultClient, http.MethodGet, "/favicon.ico", nil, nil); response.StatusCode != http.StatusNoContent {
		t.Errorf("favicon answered %d", response.StatusCode)
	}

	for _, path := range []string{"/assets/missing.js", "/assets/..%2Findex.html", "/assets/index.html"} {
		response, _ := e.do(http.DefaultClient, http.MethodGet, path, nil, nil)
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("%s answered %d", path, response.StatusCode)
		}

		if response.Header.Get("X-Frame-Options") != "DENY" || response.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s lacks the security headers: %v", path, response.Header)
		}
	}
}
