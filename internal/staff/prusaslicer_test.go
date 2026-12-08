package staff_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakematerials"
	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/staff"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// start answers a staff handler over a service with one approved request
// whose two parts are on a bed, and the bed.
func start(t *testing.T) (http.Handler, *app.Service, string) {
	t.Helper()

	dir := t.TempDir()

	st, err := store.Open(dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}

	values, err := settings.Read(settings.Sent{ServiceName: "Test", MaxUploadMiB: 10, MaxFiles: 5, SMTPPort: 587, PortalURL: "http://portal.test"})
	if err != nil {
		t.Fatal(err)
	}

	live := &settings.Live{}
	live.Set(values)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	svc := &app.Service{Store: st, Mail: mail.New(ctx, live.Get, t.Logf), Settings: live.Get, Log: t.Logf, Calls: fakematerials.Stock()}

	model := filepath.Join(dir, "tmp", "a.stl")
	if err = os.WriteFile(model, []byte("solid a"), 0o600); err != nil {
		t.Fatal(err)
	}

	done, err := svc.Submit(app.Submission{
		Name: "A", Email: "a@example.edu", Accepted: true, All: map[string]any{"copies": "2"},
		Files: []app.Upload{{Name: "a.stl", Temp: model, Size: 7}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err = svc.Decide(done.Request.ID, store.StatusApproved, "", "staff"); err != nil {
		t.Fatal(err)
	}

	var refs []app.PartRef
	for _, c := range svc.Candidates("") {
		refs = append(refs, app.PartRef{RequestID: c.RequestID, PartID: c.Part.ID})
	}

	bed, err := svc.SaveBed("", app.BedInput{Name: "Plate", Parts: refs}, "staff")
	if err != nil {
		t.Fatal(err)
	}

	status := func() map[string]any { return map[string]any{"version": "0.1.0"} }

	return staff.New(svc, status), svc, bed.ID
}

func call(t *testing.T, h http.Handler, method, path, contentType string, body []byte, header map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()

	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	for k, v := range header {
		req.Header.Set(k, v)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedIn(t, req, "user:slicer"))

	var answer map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &answer)

	return rec, answer
}

// signedIn answers the request with the principal the host would have put in
// it for a signed-in person. routesapi keeps the way it does that to itself, so
// the context comes from a request the SDK built.
func signedIn(t *testing.T, req *http.Request, principal string) *http.Request {
	t.Helper()

	held, err := routesapi.Request{Method: http.MethodGet, Path: "/", Principal: principal}.HTTP(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	return req.WithContext(held.Context())
}

func TestPrusaSlicerFindsThePrinter(t *testing.T) {
	h, _, _ := start(t)

	rec, answer := call(t, h, http.MethodGet, "/prusaslicer/api/version", "", nil, nil)
	if rec.Code != http.StatusOK || answer["text"] != "PrusaLink" {
		t.Fatalf("version answered %d %v", rec.Code, answer)
	}

	if caps, _ := answer["capabilities"].(map[string]any); caps["upload-by-put"] != true {
		t.Errorf("no upload by put: %v", answer)
	}

	rec, answer = call(t, h, http.MethodGet, "/prusaslicer/api/v1/storage", "", nil, nil)
	list, _ := answer["storage_list"].([]any)

	if rec.Code != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["path"] != "/local" {
		t.Fatalf("storage answered %d %v", rec.Code, answer)
	}
}

func TestPrusaSlicerUploadsLandOnTheBed(t *testing.T) {
	h, svc, bedID := start(t)
	gcode := []byte("; printing object #0001 a id:0 copy 0\n; estimated printing time (normal mode) = 1h 2m\n")

	// Upload and Print uploads only: staff send beds from the Beds tab.
	rec, _ := call(t, h, http.MethodPut, "/prusaslicer/api/v1/files/local/"+url.PathEscape("bed-"+bedID+" Plate_0.4n.gcode"),
		"application/octet-stream", gcode, map[string]string{"Print-After-Upload": "?1"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("put answered %d: %s", rec.Code, rec.Body)
	}

	bed, err := svc.FindBed(bedID)
	if err != nil || bed.Status != store.BedPrepared || bed.Gcode == nil || bed.Gcode.Seconds != 3720 {
		t.Fatalf("the bed after the upload: %+v %v", bed, err)
	}

	rec, answer := call(t, h, http.MethodPut, "/prusaslicer/api/v1/files/local/benchy.gcode", "", gcode, nil)
	if rec.Code != http.StatusNotFound || answer["title"] != "Not Found" || answer["message"] == "" {
		t.Errorf("a file naming no bed answered %d %v", rec.Code, answer)
	}

	rec, _ = call(t, h, http.MethodPut, "/prusaslicer/api/v1/files/usb/bed-"+bedID+".gcode", "", gcode, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("another storage answered %d", rec.Code)
	}

	// PrusaSlicer 2.5 and older send a form.
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	part, _ := w.CreateFormFile("file", "bed-"+bedID+" Plate.bgcode")
	_, _ = part.Write(gcode)
	_ = w.WriteField("print", "true")
	_ = w.Close()

	rec, _ = call(t, h, http.MethodPost, "/prusaslicer/api/files/local", w.FormDataContentType(), form.Bytes(), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("post answered %d: %s", rec.Code, rec.Body)
	}

	if bed, _ = svc.FindBed(bedID); bed.Gcode.Name != "bed-"+bedID+"_Plate.bgcode" {
		t.Errorf("the form's file is not on the bed: %+v", bed.Gcode)
	}

	var folder bytes.Buffer
	w = multipart.NewWriter(&folder)
	part, _ = w.CreateFormFile("file", "bed-"+bedID+".gcode")
	_, _ = part.Write(gcode)
	_ = w.WriteField("path", "plates")
	_ = w.Close()

	if rec, _ = call(t, h, http.MethodPost, "/prusaslicer/api/files/local", w.FormDataContentType(), folder.Bytes(), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a folder answered %d", rec.Code)
	}
}

func TestAProjectIsKeptWithTheBed(t *testing.T) {
	h, svc, bedID := start(t)

	rec, _ := call(t, h, http.MethodPut, "/beds/"+bedID+"/project?name=plate.3mf", "application/octet-stream", []byte("PK project"), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("project answered %d: %s", rec.Code, rec.Body)
	}

	bed, _ := svc.FindBed(bedID)
	if bed.Project == nil || bed.Project.Name != "plate.3mf" || bed.Project.Generated {
		t.Fatalf("project: %+v", bed.Project)
	}

	rec, answer := call(t, h, http.MethodPost, "/beds/"+bedID+"/project/download", "application/json", nil, nil)
	if rec.Code != http.StatusOK || answer["url"] == "" {
		t.Errorf("download answered %d %v", rec.Code, answer)
	}

	if rec, _ = call(t, h, http.MethodPut, "/beds/"+bedID+"/project?name=plate.stl", "", []byte("x"), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a non-3MF answered %d", rec.Code)
	}
}

func TestStaffUploadAModelToARequest(t *testing.T) {
	h, svc, _ := start(t)

	var requestID string
	for _, row := range svc.Summaries() {
		requestID = row.ID
	}

	rec, answer := call(t, h, http.MethodPut, "/requests/"+requestID+"/files?name=lid.stl&copies=3", "application/octet-stream", []byte("solid lid"), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload answered %d: %s", rec.Code, rec.Body)
	}

	if files, _ := answer["files"].([]any); len(files) != 2 {
		t.Fatalf("files: %v", answer["files"])
	}

	if parts, _ := answer["parts"].([]any); len(parts) != 5 {
		t.Fatalf("parts: %v", answer["parts"])
	}

	if rec, _ = call(t, h, http.MethodPut, "/requests/"+requestID+"/files?name=lid.exe", "", []byte("MZ"), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("an .exe answered %d", rec.Code)
	}

	if rec, _ = call(t, h, http.MethodPut, "/requests/"+requestID+"/files?name=lid.stl&copies=many", "", []byte("solid"), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("copies=many answered %d", rec.Code)
	}
}

func TestTakingAPartOffNeedsAPrintingBed(t *testing.T) {
	h, svc, bedID := start(t)

	bed, _ := svc.FindBed(bedID)
	ref := bed.Parts[0]
	path := "/beds/" + bedID + "/parts/" + ref.RequestID + "/" + ref.PartID + "/drop"

	if rec, _ := call(t, h, http.MethodPost, path, "application/json", []byte(`{"outcome":"sometimes"}`), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown outcome answered %d", rec.Code)
	}

	if rec, _ := call(t, h, http.MethodPost, path, "application/json", []byte(`{"outcome":"dropped"}`), nil); rec.Code != http.StatusConflict {
		t.Errorf("a bed that does not print answered %d", rec.Code)
	}
}
