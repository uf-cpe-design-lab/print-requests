package portal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakematerials"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakesmtp"
	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/portal"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func start(t *testing.T) (*httptest.Server, *app.Service) {
	t.Helper()

	st, err := store.Open(t.TempDir(), time.Now)
	if err != nil {
		t.Fatal(err)
	}

	values, err := settings.Read(settings.Sent{
		ServiceName: "Test service", AllowedDomains: []string{"example.edu"}, MaxUploadMiB: 1, MaxFiles: 3,
	})
	if err != nil {
		t.Fatal(err)
	}

	live := &settings.Live{}
	live.Set(values)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	svc := &app.Service{Store: st, Mail: mail.New(ctx, live.Get, t.Logf), Settings: live.Get, Log: t.Logf, Calls: fakematerials.Stock()}
	server := httptest.NewServer(portal.New(svc).Handler())
	t.Cleanup(server.Close)

	return server, svc
}

// draft uploads one model the way the form does, and answers its id.
func draft(t *testing.T, client *http.Client, base, name, content string) (int, string) {
	t.Helper()

	request, _ := http.NewRequest(http.MethodPut, base+"/api/drafts?name="+name, strings.NewReader(content))
	request.Header.Set("X-Portal", "1")

	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	var kept app.Draft
	_ = json.NewDecoder(response.Body).Decode(&kept)

	return response.StatusCode, kept.ID
}

// submission answers the JSON of a form naming the drafts; the first draft
// asks for 2 copies through the answers for all parts.
func submission(t *testing.T, email string, drafts ...string) *bytes.Buffer {
	t.Helper()

	parts := make([]map[string]any, 0, len(drafts))
	for _, id := range drafts {
		parts = append(parts, map[string]any{"draft": id})
	}

	raw, _ := json.Marshal(map[string]any{
		"name": "Alice", "email": email, "accepted": true,
		"answers": map[string]any{"group": "EEL4924"},
		"all":     map[string]any{"material": []string{"*"}, "copies": 2},
		"parts":   parts,
	})

	return bytes.NewBuffer(raw)
}

func post(t *testing.T, client *http.Client, url, contentType string, body *bytes.Buffer, portalHeader bool) (*http.Response, map[string]any) {
	t.Helper()

	request, _ := http.NewRequest(http.MethodPost, url, body)
	request.Header.Set("Content-Type", contentType)

	if portalHeader {
		request.Header.Set("X-Portal", "1")
	}

	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	var answer map[string]any
	_ = json.NewDecoder(response.Body).Decode(&answer)

	return response, answer
}

func TestPagesCarryAStrictPolicy(t *testing.T) {
	if _, err := os.Stat("static/index.html"); err != nil {
		t.Skip("the portal pages are not built; scripts/build.sh builds them")
	}

	server, _ := start(t)

	for _, path := range []string{"/", "/my", "/r/abc"} {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()

		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s answered %d", path, response.StatusCode)
		}

		csp := response.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "script-src 'self'") || response.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("%s carries policy %q", path, csp)
		}
	}

	response, _ := http.Get(server.URL + "/assets/index.html")
	if response.StatusCode != http.StatusNotFound {
		t.Fatal("a page is served as an asset")
	}
}

func TestAFormPostedFromElsewhereIsRefused(t *testing.T) {
	server, _ := start(t)
	_, id := draft(t, http.DefaultClient, server.URL, "a.stl", "solid a")

	response, _ := post(t, http.DefaultClient, server.URL+"/api/requests", "application/json", submission(t, "alice@example.edu", id), false)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("a post with no X-Portal answered %d", response.StatusCode)
	}
}

func TestSubmitTrackAndComment(t *testing.T) {
	server, svc := start(t)
	_, bracket := draft(t, http.DefaultClient, server.URL, "bracket.stl", "solid bracket")
	_, knob := draft(t, http.DefaultClient, server.URL, "knob.3mf", "PK")

	response, answer := post(t, http.DefaultClient, server.URL+"/api/requests", "application/json",
		submission(t, "alice@example.edu", bracket, knob), true)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("submit answered %d: %v", response.StatusCode, answer)
	}

	link, _ := answer["link"].(string)
	if link == "" || answer["label"] != "#0001" {
		t.Fatalf("got %v", answer)
	}

	secret := link[strings.LastIndex(link, "/")+1:]

	tracked, err := http.Get(server.URL + "/api/track/" + secret)
	if err != nil {
		t.Fatal(err)
	}

	var view app.PublicView
	_ = json.NewDecoder(tracked.Body).Decode(&view)
	tracked.Body.Close()

	if view.Total != 4 || len(view.Files) != 2 || view.Status != store.StatusSubmitted {
		t.Fatalf("got %+v", view)
	}

	if view.Files[0].Settings == nil || view.Files[0].Settings.Copies != 2 || len(view.Answers) == 0 {
		t.Fatalf("the settings and answers did not come through: %+v", view)
	}

	// A draft is used once.
	again, _ := post(t, http.DefaultClient, server.URL+"/api/requests", "application/json", submission(t, "alice@example.edu", bracket), true)
	if again.StatusCode != http.StatusBadRequest {
		t.Fatalf("a used draft answered %d", again.StatusCode)
	}

	comment := bytes.NewBufferString(`{"text":"Please use black if you can"}`)
	response, _ = post(t, http.DefaultClient, server.URL+"/api/track/"+secret+"/comments", "application/json", comment, true)

	if response.StatusCode != http.StatusOK {
		t.Fatalf("comment answered %d", response.StatusCode)
	}

	request, _ := svc.Find(view.ID)
	if last := request.Timeline[len(request.Timeline)-1]; last.Who != "requester" || last.Kind != store.EntryComment {
		t.Fatalf("the comment is not on the request: %+v", last)
	}

	camera, _ := http.Get(server.URL + "/api/track/" + secret + "/camera")
	if camera.StatusCode != http.StatusNotFound {
		t.Fatal("a camera answered for a request that prints nothing")
	}
}

func TestATooLargeUploadIsRefused(t *testing.T) {
	server, _ := start(t)
	status, _ := draft(t, http.DefaultClient, server.URL, "big.stl", strings.Repeat("x", 3<<20))
	if status != http.StatusRequestEntityTooLarge && status != http.StatusBadRequest {
		t.Fatalf("a 3 MiB upload over a 1 MiB limit answered %d", status)
	}

	if status, _ = draft(t, http.DefaultClient, server.URL, "virus.exe", "MZ"); status != http.StatusBadRequest {
		t.Fatalf("an .exe answered %d", status)
	}
}

func TestSignInWithACookie(t *testing.T) {
	e := newEnv(t)
	client := e.client()

	e.mailOn()

	if status, _ := e.call(client, http.MethodPost, "/api/signin", map[string]string{"email": "bob@gmail.com"}); status != http.StatusBadRequest {
		t.Fatalf("a gmail address answered %d", status)
	}

	response, _ := e.do(client, http.MethodGet, e.signInPath(client, "bob@example.edu"), nil, nil)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("the sign-in link answered %d", response.StatusCode)
	}

	if _, body := e.call(client, http.MethodGet, "/api/my", nil); body["email"] != "bob@example.edu" {
		t.Fatalf("not signed in after the link: %v", body)
	}

	// A signed-in submission takes the session's address, whatever the form says.
	id := e.draft(client, "a.stl", "x")

	if _, answer := e.call(client, http.MethodPost, "/api/requests", form_("someone.else@example.edu", id)); answer["label"] == nil {
		t.Fatalf("got %v", answer)
	}

	if _, body := e.call(client, http.MethodGet, "/api/my", nil); len(body["requests"].([]any)) != 1 {
		t.Fatalf("the signed-in submission is not bob's: %v", body)
	}
}

// Without a mail server nobody can sign in by asking: the link would go to
// the asker, whoever they claim to be.
func TestNoSignInWithoutMail(t *testing.T) {
	e := newEnv(t, func(sent *settings.Sent, _ *app.Service) { sent.PortalURL = "http://portal.test" })

	status, answer := e.call(e.client(), http.MethodPost, "/api/signin", map[string]string{"email": "alice@example.edu"})
	if status != http.StatusBadRequest || answer["link"] != nil {
		t.Fatalf("sign-in without mail answered %d %v", status, answer)
	}

	if _, config := e.call(e.client(), http.MethodGet, "/api/config", nil); config["mail"] != false {
		t.Errorf("the portal offers mail sign-in: %v", config["mail"])
	}
}

// Mail without a portal_url has no address to put in a link, and the Host
// header is not one: it is whatever the sender wrote.
func TestNoMailedLinkWithoutAPortalURL(t *testing.T) {
	smtp := fakesmtp.Start(t)
	e := newEnv(t, withMail(smtp), func(sent *settings.Sent, _ *app.Service) { sent.PortalURL = "" })

	client := e.client()
	if status, _ := e.call(client, http.MethodPost, "/api/signin", map[string]string{"email": "alice@example.edu"}); status != http.StatusBadRequest {
		t.Errorf("sign-in without portal_url answered %d", status)
	}

	id := e.draft(client, "a.stl", "x")
	if _, answer := e.call(client, http.MethodPost, "/api/requests", form_("alice@example.edu", id)); answer["mailed"] == true || answer["confirming"] == true {
		t.Errorf("mail went out without a portal_url: %v", answer)
	}
}

// A forged Host header changes no mailed link.
func TestTheHostHeaderMakesNoLink(t *testing.T) {
	smtp := fakesmtp.Start(t)
	e := newEnv(t, withMail(smtp))

	request, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/signin", strings.NewReader(`{"email":"alice@example.edu"}`))
	request.Host = "evil.example.com"
	request.Header.Set("X-Portal", "1")
	request.Header.Set("Content-Type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()

	body := smtp.Next(t, 10*time.Second).Body()
	if strings.Contains(body, "evil.example.com") || !strings.Contains(body, "http://portal.test/signin/") {
		t.Fatalf("the sign-in mail is built from the Host header:\n%s", body)
	}
}

// cubeSTL is a 10 mm cube as an ASCII STL.
func cubeSTL() string {
	v := [][3]int{{0, 0, 0}, {10, 0, 0}, {10, 10, 0}, {0, 10, 0}, {0, 0, 10}, {10, 0, 10}, {10, 10, 10}, {0, 10, 10}}
	f := [][3]int{{0, 2, 1}, {0, 3, 2}, {4, 5, 6}, {4, 6, 7}, {0, 1, 5}, {0, 5, 4}, {1, 2, 6}, {1, 6, 5}, {2, 3, 7}, {2, 7, 6}, {3, 0, 4}, {3, 4, 7}}

	var b strings.Builder

	b.WriteString("solid cube\n")

	for _, t := range f {
		b.WriteString("facet normal 0 0 0\nouter loop\n")

		for _, i := range t {
			fmt.Fprintf(&b, "vertex %d %d %d\n", v[i][0], v[i][1], v[i][2])
		}

		b.WriteString("endloop\nendfacet\n")
	}

	b.WriteString("endsolid cube\n")

	return b.String()
}

func getJSON(t *testing.T, client *http.Client, url string) (int, map[string]any) {
	t.Helper()

	response, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	var body map[string]any
	_ = json.NewDecoder(response.Body).Decode(&body)

	return response.StatusCode, body
}

func TestModelsHaveA3DPreview(t *testing.T) {
	server, svc := start(t)

	_, cube := draft(t, http.DefaultClient, server.URL, "cube.stl", cubeSTL())
	_, step := draft(t, http.DefaultClient, server.URL, "enclosure.step", "ISO-10303-21;")

	status, body := getJSON(t, http.DefaultClient, server.URL+"/api/drafts/"+cube+"/mesh")
	if status != http.StatusOK || body["triangles_total"] != 12.0 {
		t.Fatalf("draft preview answered %d: %v", status, body)
	}

	if bounds, _ := body["bounds"].(map[string]any); bounds["x"] != 10.0 {
		t.Fatalf("bounds %v", body["bounds"])
	}

	if status, body = getJSON(t, http.DefaultClient, server.URL+"/api/drafts/"+step+"/mesh"); status != http.StatusNotFound ||
		!strings.Contains(fmt.Sprint(body["error"]), "STEP") {
		t.Fatalf("a STEP draft answered %d: %v", status, body)
	}

	if status, _ = getJSON(t, http.DefaultClient, server.URL+"/api/drafts/nope/mesh"); status != http.StatusNotFound {
		t.Fatalf("an unknown draft answered %d", status)
	}

	response, answer := post(t, http.DefaultClient, server.URL+"/api/requests", "application/json", submission(t, "alice@example.edu", cube), true)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("submit answered %d: %v", response.StatusCode, answer)
	}

	link, _ := answer["link"].(string)
	secret := link[strings.LastIndex(link, "/")+1:]

	_, view := getJSON(t, http.DefaultClient, server.URL+"/api/track/"+secret)
	files, _ := view["files"].([]any)
	file, _ := files[0].(map[string]any)

	if status, body = getJSON(t, http.DefaultClient, server.URL+"/api/track/"+secret+"/files/"+fmt.Sprint(file["id"])+"/mesh"); status != http.StatusOK ||
		body["triangles_total"] != 12.0 {
		t.Fatalf("the tracked file's preview answered %d: %v", status, body)
	}

	// The preview is kept by the file's hash.
	kept, _ := filepath.Glob(svc.Store.Abs(filepath.Join("previews", "*.json")))
	if len(kept) != 1 {
		t.Fatalf("kept previews: %v", kept)
	}

	if status, _ = getJSON(t, http.DefaultClient, server.URL+"/api/my/"+fmt.Sprint(view["id"])+"/files/"+fmt.Sprint(file["id"])+"/mesh"); status != http.StatusUnauthorized {
		t.Fatalf("a stranger's look answered %d", status)
	}
}

// The browser names an upload in a header, so its address never depends on the
// file; the query still works.
func TestADraftIsNamedByHeaderOrQuery(t *testing.T) {
	e := newEnv(t)

	put := func(path string, header map[string]string) app.Draft {
		header["Content-Type"] = "application/octet-stream"
		response, raw := e.do(e.client(), http.MethodPut, path, []byte("solid part"), header)

		if response.StatusCode != http.StatusCreated {
			t.Fatalf("PUT %s answered %d: %s", path, response.StatusCode, raw)
		}

		var kept app.Draft
		_ = json.Unmarshal(raw, &kept)

		return kept
	}

	if kept := put("/api/drafts", map[string]string{"X-File-Name": "my%20part%20%231.stl"}); kept.Name != "my part #1.stl" {
		t.Errorf("a name in the header became %q", kept.Name)
	}

	if kept := put("/api/drafts?name=query.stl", map[string]string{"X-File-Name": "header.stl"}); kept.Name != "query.stl" {
		t.Errorf("the query lost to the header: %q", kept.Name)
	}
}
