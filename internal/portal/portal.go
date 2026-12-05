// Package portal is the public site requesters use: the request form, the
// tracking page behind a secret link, and e-mail sign-in. It listens on its
// own port, which the operator approved at install, because the server's own
// mount takes no anonymous upload larger than 1 MiB and sets no cookie.
package portal

import (
	"archive/zip"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

//go:embed all:static
var static embed.FS

const sessionCookie = "pr_session"

// Server is the portal.
type Server struct {
	svc    *app.Service
	limits *limiter
	assets fs.FS
}

// New makes the portal.
func New(svc *app.Service) *Server {
	assets, _ := fs.Sub(static, "static")

	return &Server{svc: svc, limits: newLimiter(), assets: assets}
}

// Handler answers every portal route.
func (p *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// One page answers every address; the app reads the path.
	mux.HandleFunc("GET /{$}", p.page("index.html"))
	mux.HandleFunc("GET /my", p.page("index.html"))
	mux.HandleFunc("GET /my/{id}", p.page("index.html"))
	mux.HandleFunc("GET /r/{secret}", p.page("index.html"))
	mux.HandleFunc("GET /signin/{secret}", p.finishSignIn)
	mux.HandleFunc("GET /dl/{secret}", p.download)
	mux.HandleFunc("GET /assets/{file}", p.asset)
	mux.HandleFunc("GET /material-images/{id}", p.materialImage)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })

	mux.HandleFunc("GET /api/config", p.config)
	mux.HandleFunc("POST /api/requests", p.guard(p.submit))
	mux.HandleFunc("PUT /api/drafts", p.guard(p.draft))
	mux.HandleFunc("DELETE /api/drafts/{id}", p.guard(p.dropDraft))
	mux.HandleFunc("POST /api/estimates", p.guard(p.startEstimate))
	mux.HandleFunc("GET /api/estimates/{id}", p.estimate)
	mux.HandleFunc("GET /api/drafts/{id}/mesh", p.draftMesh)
	mux.HandleFunc("POST /api/signin", p.guard(p.startSignIn))
	mux.HandleFunc("POST /api/signout", p.guard(p.signOut))
	mux.HandleFunc("GET /api/my", p.mine)
	mux.HandleFunc("GET /api/track/{secret}", p.withTrack(p.view))
	mux.HandleFunc("POST /api/track/{secret}/comments", p.guard(p.withTrack(p.comment)))
	mux.HandleFunc("POST /api/track/{secret}/cancel", p.guard(p.withTrack(p.cancel)))
	mux.HandleFunc("GET /api/track/{secret}/camera", p.withTrack(p.camera))
	mux.HandleFunc("GET /api/track/{secret}/files/{file}/mesh", p.withTrack(p.fileMesh))
	mux.HandleFunc("GET /api/my/{id}", p.withOwned(p.view))
	mux.HandleFunc("POST /api/my/{id}/comments", p.guard(p.withOwned(p.comment)))
	mux.HandleFunc("POST /api/my/{id}/cancel", p.guard(p.withOwned(p.cancel)))
	mux.HandleFunc("GET /api/my/{id}/camera", p.withOwned(p.camera))
	mux.HandleFunc("GET /api/my/{id}/files/{file}/mesh", p.withOwned(p.fileMesh))

	return headers(mux)
}

// Serve listens on port until ctx ends.
func (p *Server) Serve(ctx context.Context, port int, log func(string, ...any)) error {
	server := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(port)),
		Handler:           p.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
	}

	go func() {
		<-ctx.Done()

		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_ = server.Shutdown(shutdown)
	}()

	log("print-requests: the portal listens on port %d\n", port)

	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("the portal: %w", err)
	}

	return nil
}

// headers sets the security headers of every answer. A tracking link holds
// its secret in the path, so no page sends a referrer.
func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; font-src 'self'; script-src 'self'; "+
			"connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// guard refuses a write that does not carry the portal's own header. A page
// of another site cannot add it without a preflight the portal never answers,
// so a form posted from elsewhere is refused.
func (p *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Portal") != "1" {
			problem(w, http.StatusForbidden, "this page only takes requests from the portal itself")

			return
		}

		next(w, r)
	}
}

func (p *Server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		raw, err := fs.ReadFile(p.assets, name)
		if err != nil {
			http.NotFound(w, nil)

			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(raw)
	}
}

func (p *Server) asset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if strings.Contains(name, "/") || strings.HasSuffix(name, ".html") {
		http.NotFound(w, r)

		return
	}

	raw, err := fs.ReadFile(p.assets, "assets/"+name)
	if err != nil {
		http.NotFound(w, r)

		return
	}

	if kind := mime.TypeByExtension(filepath.Ext(name)); kind != "" {
		w.Header().Set("Content-Type", kind)
	}

	// The build names each file by its content, so it never changes.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(raw)
}

// materialImage answers a material's preview. Its name is the hash of its
// bytes, so it never changes.
func (p *Server) materialImage(w http.ResponseWriter, r *http.Request) {
	raw, err := p.svc.MaterialImage(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)

		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(raw)
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func problem(w http.ResponseWriter, status int, detail string) {
	write(w, status, map[string]any{"error": detail, "status": status})
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, app.ErrInvalid):
		problem(w, http.StatusBadRequest, app.Message(err))
	case errors.Is(err, app.ErrNotFound):
		problem(w, http.StatusNotFound, app.Message(err))
	case errors.Is(err, app.ErrConflict):
		problem(w, http.StatusConflict, app.Message(err))
	default:
		problem(w, http.StatusInternalServerError, "something went wrong on our side. Try again in a minute")
	}
}

// base is the address the browser opened the portal on.
func base(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}

	return scheme + "://" + r.Host
}

func secure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}

func (p *Server) sessionEmail(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}

	email, _ := p.svc.Session(cookie.Value)

	return email
}

func (p *Server) config(w http.ResponseWriter, r *http.Request) {
	values := p.svc.Settings()
	catalog := p.svc.Materials(r.Context())
	estimates, why := p.svc.EstimatesReady(r.Context())

	write(w, http.StatusOK, map[string]any{
		"service_name":        values.ServiceName,
		"contact":         values.Contact,
		"form":            p.svc.Form(),
		"materials":       catalog.Choices,
		"any_material":    store.AnyMaterial,
		"max_upload_mib":  values.MaxUploadMiB,
		"max_files":       values.MaxFiles,
		"extensions":      app.ModelExtensions,
		"allowed_domains": values.AllowedDomains,
		"mail":            values.MailEnabled(),
		"email":           p.sessionEmail(r),
		"estimates":       estimates,
		"estimates_note":  why,
	})
}

// draft keeps one model the form uploads as soon as it is picked. The body
// is the file itself and the name is in the query, so the browser can show
// the upload's progress.
func (p *Server) draft(w http.ResponseWriter, r *http.Request) {
	if !p.limits.allow("draft:"+clientIP(r), 120, time.Hour) {
		problem(w, http.StatusTooManyRequests, "too many uploads from this network. Try again later")

		return
	}

	limit := int64(p.svc.Settings().MaxUploadMiB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+1)

	kept, err := p.svc.KeepDraft(r.URL.Query().Get("name"), r.Body, limit)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			problem(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the file is larger than %d MiB", limit>>20))

			return
		}

		fail(w, err)

		return
	}

	write(w, http.StatusCreated, kept)
}

func (p *Server) dropDraft(w http.ResponseWriter, r *http.Request) {
	p.svc.DropDraft(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

func (p *Server) startEstimate(w http.ResponseWriter, r *http.Request) {
	if !p.limits.allow("estimate:"+clientIP(r), 30, time.Hour) {
		problem(w, http.StatusTooManyRequests, "too many estimates from this network. Try again later")

		return
	}

	var ask app.EstimateAsk
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&ask); err != nil {
		problem(w, http.StatusBadRequest, "the form did not arrive whole")

		return
	}

	id, err := p.svc.StartFormEstimate(ask)
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusAccepted, map[string]string{"id": id})
}

func (p *Server) estimate(w http.ResponseWriter, r *http.Request) {
	view, err := p.svc.FormEstimateOf(r.PathValue("id"))
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, view)
}

// submission is what the form sends once its files are uploaded as drafts.
type submission struct {
	Name     string          `json:"name"`
	Email    string          `json:"email"`
	Answers  map[string]any  `json:"answers"`
	All      map[string]any  `json:"all"`
	Parts    []app.DraftPart `json:"parts"`
	Accepted bool            `json:"accepted"`
}

func (p *Server) submit(w http.ResponseWriter, r *http.Request) {
	if !p.limits.allow("submit:"+clientIP(r), 12, time.Hour) {
		problem(w, http.StatusTooManyRequests, "too many requests from this network. Try again later")

		return
	}

	var body submission
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		problem(w, http.StatusBadRequest, "the form did not arrive whole")

		return
	}

	sub := app.Submission{
		Name: body.Name, Email: body.Email, Answers: body.Answers, All: body.All, Parts: body.Parts,
		Accepted: body.Accepted, Base: base(r),
	}

	if email := p.sessionEmail(r); email != "" {
		sub.Email = email
	}

	if !p.limits.allow("submit-email:"+strings.ToLower(sub.Email), 20, 24*time.Hour) {
		problem(w, http.StatusTooManyRequests, "too many requests from this address today. Contact staff")

		return
	}

	done, err := p.svc.Submit(sub)
	if err != nil {
		fail(w, err)

		return
	}

	answer := map[string]any{
		"label": done.Request.Label(), "mailed": done.Mailed,
		"confirming": done.Request.Status == store.StatusUnconfirmed,
	}

	// The page shows the link only when no e-mail carries it, or when the
	// requester is signed in, so a stranger who types somebody else's address
	// learns nothing.
	if !done.Mailed || p.sessionEmail(r) != "" {
		answer["link"] = done.Link
	}

	write(w, http.StatusCreated, answer)
}

func (p *Server) startSignIn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
	}

	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		problem(w, http.StatusBadRequest, "send an e-mail address")

		return
	}

	key := strings.ToLower(strings.TrimSpace(body.Email))
	if !p.limits.allow("signin:"+clientIP(r), 10, 10*time.Minute) || !p.limits.allow("signin-email:"+key, 4, 10*time.Minute) {
		problem(w, http.StatusTooManyRequests, "too many sign-in links asked for. Wait ten minutes")

		return
	}

	link, mailed, err := p.svc.StartSignIn(body.Email, base(r))
	if err != nil {
		fail(w, err)

		return
	}

	answer := map[string]any{"mailed": mailed}
	if link != "" {
		answer["link"] = link // no mail server: the portal shows the link
	}

	write(w, http.StatusOK, answer)
}

func (p *Server) finishSignIn(w http.ResponseWriter, r *http.Request) {
	session, _, err := p.svc.FinishSignIn(r.PathValue("secret"))
	if err != nil {
		// Sign-in links work once and for 20 minutes; the page says so.
		http.Redirect(w, r, "/my?signin=expired", http.StatusSeeOther)

		return
	}

	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: session, Path: "/", HttpOnly: true, Secure: secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600,
	})
	http.Redirect(w, r, "/my", http.StatusSeeOther)
}

func (p *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		p.svc.EndSession(cookie.Value)
	}

	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure(r)})
	write(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *Server) mine(w http.ResponseWriter, r *http.Request) {
	email := p.sessionEmail(r)
	if email == "" {
		write(w, http.StatusOK, map[string]any{"email": "", "requests": []any{}})

		return
	}

	rows := []app.PublicView{}
	for _, request := range p.svc.Mine(email) {
		rows = append(rows, p.svc.PublicView(request, false))
	}

	write(w, http.StatusOK, map[string]any{"email": email, "requests": rows})
}

// withTrack finds the request behind the secret of a tracking link.
func (p *Server) withTrack(next func(http.ResponseWriter, *http.Request, *store.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !p.limits.allow("track:"+clientIP(r), 600, 10*time.Minute) {
			problem(w, http.StatusTooManyRequests, "too many requests. Wait a few minutes")

			return
		}

		request, err := p.svc.Track(r.PathValue("secret"))
		if err != nil {
			fail(w, err)

			return
		}

		next(w, r, request)
	}
}

// withOwned finds a request of the signed-in requester.
func (p *Server) withOwned(next func(http.ResponseWriter, *http.Request, *store.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		email := p.sessionEmail(r)
		if email == "" {
			problem(w, http.StatusUnauthorized, "sign in to see this request")

			return
		}

		request, err := p.svc.Find(r.PathValue("id"))
		if err != nil || !strings.EqualFold(request.Email, email) {
			problem(w, http.StatusNotFound, "no request of yours has that number")

			return
		}

		next(w, r, request)
	}
}

// draftMesh answers the 3D preview of a model the form just uploaded.
func (p *Server) draftMesh(w http.ResponseWriter, r *http.Request) {
	if !p.limits.allow("mesh:"+clientIP(r), 240, 10*time.Minute) {
		problem(w, http.StatusTooManyRequests, "too many requests. Wait a few minutes")

		return
	}

	raw, err := p.svc.DraftPreview(r.PathValue("id"))
	mesh(w, raw, err)
}

// fileMesh answers the 3D preview of one file of a request.
func (p *Server) fileMesh(w http.ResponseWriter, r *http.Request, request *store.Request) {
	if !p.limits.allow("mesh:"+clientIP(r), 240, 10*time.Minute) {
		problem(w, http.StatusTooManyRequests, "too many requests. Wait a few minutes")

		return
	}

	raw, err := p.svc.FilePreview(request.ID, r.PathValue("file"))
	mesh(w, raw, err)
}

// mesh writes a preview's JSON as it was built.
func mesh(w http.ResponseWriter, raw []byte, err error) {
	if err != nil {
		fail(w, err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(raw)
}

func (p *Server) view(w http.ResponseWriter, _ *http.Request, request *store.Request) {
	camera := p.svc.Settings().CamerasEnabled() && p.svc.PrintingDevice(request.ID) != ""
	write(w, http.StatusOK, p.svc.PublicView(request, camera))
}

func (p *Server) comment(w http.ResponseWriter, r *http.Request, request *store.Request) {
	if !p.limits.allow("comment:"+request.ID, 30, time.Hour) {
		problem(w, http.StatusTooManyRequests, "too many comments. Wait a while")

		return
	}

	var body struct {
		Text string `json:"text"`
	}

	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body); err != nil {
		problem(w, http.StatusBadRequest, "send a comment")

		return
	}

	updated, err := p.svc.RequesterComment(request.ID, body.Text)
	if err != nil {
		fail(w, err)

		return
	}

	p.view(w, r, updated)
}

func (p *Server) cancel(w http.ResponseWriter, r *http.Request, request *store.Request) {
	updated, err := p.svc.RequesterCancel(request.ID)
	if err != nil {
		fail(w, err)

		return
	}

	p.view(w, r, updated)
}

// camera answers a snapshot of the printer that prints one of the request's
// parts now, and nothing at any other time.
func (p *Server) camera(w http.ResponseWriter, r *http.Request, request *store.Request) {
	device := p.svc.PrintingDevice(request.ID)
	if device == "" {
		problem(w, http.StatusNotFound, "none of your parts is printing right now")

		return
	}

	frame, err := p.svc.Snapshot(r.Context(), device)
	if err != nil {
		problem(w, http.StatusNotFound, "the camera has no picture right now")

		return
	}

	w.Header().Set("Content-Type", frame.MediaType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(frame.Bytes)
}

// download sends one file of a request, or all of them as a zip, to staff who
// opened a link the board made.
func (p *Server) download(w http.ResponseWriter, r *http.Request) {
	request, files, err := p.svc.Download(r.PathValue("secret"))
	if err != nil || len(files) == 0 {
		http.Error(w, "This download link expired. Open it again from the board.", http.StatusNotFound)

		return
	}

	w.Header().Set("Cache-Control", "no-store")

	if len(files) == 1 {
		file, err := os.Open(p.svc.Store.Abs(files[0].Path))
		if err != nil {
			http.Error(w, "The file is missing on the server.", http.StatusGone)

			return
		}
		defer file.Close()

		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": files[0].Name}))
		http.ServeContent(w, r, "", files[0].AddedAt, file)

		return
	}

	name := fmt.Sprintf("request-%04d.zip", request.Number)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))

	archive := zip.NewWriter(w)
	defer archive.Close()

	used := map[string]int{}

	for _, file := range files {
		entry := store.SafeName(file.Name)
		if used[entry]++; used[entry] > 1 {
			entry = fmt.Sprintf("%d-%s", used[entry], entry)
		}

		src, err := os.Open(p.svc.Store.Abs(file.Path))
		if err != nil {
			continue
		}

		dst, err := archive.Create(entry)
		if err == nil {
			_, _ = io.Copy(dst, src)
		}

		src.Close()
	}
}
