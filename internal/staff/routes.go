// Package staff serves the module's routes under its Connect mount. Only
// people the server signed in reach them: the host takes view_resource on the
// instance before a GET and operate_resource before anything else, and every
// route here also refuses a request that carries no principal from the host.
package staff

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// Status says how the module is set up, for the settings tab.
type Status func() map[string]any

// New answers the staff routes.
func New(svc *app.Service, status Status) http.Handler {
	mux := http.NewServeMux()
	h := handlers{svc: svc, status: status}

	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) { write(w, http.StatusOK, status()) })
	mux.HandleFunc("GET /requests", h.listRequests)
	mux.HandleFunc("GET /requests/{id}", h.getRequest)
	mux.HandleFunc("POST /requests/{id}/decision", h.decide)
	mux.HandleFunc("POST /requests/{id}/comments", h.comment)
	mux.HandleFunc("PATCH /requests/{id}/parts", h.editParts)
	mux.HandleFunc("POST /requests/{id}/estimate", h.estimate)
	mux.HandleFunc("POST /requests/{id}/estimate/auto", h.autoEstimate)
	mux.HandleFunc("POST /requests/{id}/assign", h.assign)
	mux.HandleFunc("POST /requests/{id}/download", h.download)
	mux.HandleFunc("PUT /requests/{id}/files", h.attachFile)
	mux.HandleFunc("GET /requests/{id}/files/{file}/mesh", h.fileMesh)
	mux.HandleFunc("GET /candidates", h.candidates)
	mux.HandleFunc("GET /beds", h.listBeds)
	mux.HandleFunc("GET /beds/{id}", h.getBed)
	mux.HandleFunc("POST /beds", h.saveBed)
	mux.HandleFunc("PUT /beds/{id}", h.saveBed)
	mux.HandleFunc("PUT /beds/{id}/gcode", h.gcode)
	mux.HandleFunc("POST /beds/{id}/project", h.writeProject)
	mux.HandleFunc("POST /beds/{id}/project/download", h.projectDownload)
	mux.HandleFunc("PUT /beds/{id}/project", h.uploadProject)
	mux.HandleFunc("GET "+pathPrusaVersion, h.prusaVersion)
	mux.HandleFunc("GET "+pathPrusaStorage, h.prusaStorage)
	mux.HandleFunc("PUT "+pathPrusaPut, h.prusaPut)
	mux.HandleFunc("POST "+pathPrusaPost, h.prusaPost)
	mux.HandleFunc("POST /beds/{id}/start", h.start)
	mux.HandleFunc("POST /beds/{id}/review", h.review)
	mux.HandleFunc("POST /beds/{id}/archive", h.archive)
	mux.HandleFunc("POST /beds/{id}/reset", h.reset)
	mux.HandleFunc("POST /beds/{id}/finish", h.finish)
	mux.HandleFunc("POST /beds/{id}/parts/{request}/{part}/drop", h.dropPart)
	mux.HandleFunc("GET /materials", h.materials)
	mux.HandleFunc("GET /materials/images/{id}", h.image)
	mux.HandleFunc("GET /form", h.getForm)
	mux.HandleFunc("PUT /form", h.setForm)
	mux.HandleFunc("PUT /profile", h.setProfile)
	mux.HandleFunc("DELETE /profile", h.dropProfile)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		problem(w, http.StatusNotFound, "print-requests/NOT_FOUND", "no route "+r.Method+" "+r.URL.Path)
	})

	return authorized(mux)
}

// authorized refuses every request the host did not authorize. The host puts
// the principal it checked into the request, and routesapi.PrincipalOf is empty
// for anything that reached this handler another way. It wraps all the routes,
// so a route added later is covered without remembering to check.
func authorized(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if routesapi.PrincipalOf(r) == "" {
			problem(w, http.StatusUnauthorized, "print-requests/UNAUTHENTICATED", "this route is for people signed in to Prusa Connect")

			return
		}

		next.ServeHTTP(w, r)
	})
}

type handlers struct {
	svc    *app.Service
	status Status
}

// who names the person a route acts for, for the history it writes. The
// wrapper in New has already refused a request without one.
func who(r *http.Request) string { return routesapi.PrincipalOf(r) }

func read(r *http.Request, into any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: read the body: %v", app.ErrInvalid, err)
	}

	if len(raw) == 0 {
		raw = []byte("{}")
	}

	if err = json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%w: the body is not the JSON this route takes: %v", app.ErrInvalid, err)
	}

	return nil
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func problem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(status), "status": status, "code": code, "detail": detail,
	})
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, app.ErrInvalid):
		problem(w, http.StatusBadRequest, "print-requests/INVALID", app.Message(err))
	case errors.Is(err, app.ErrNotFound):
		problem(w, http.StatusNotFound, "print-requests/NOT_FOUND", app.Message(err))
	case errors.Is(err, app.ErrConflict):
		problem(w, http.StatusConflict, "print-requests/CONFLICT", app.Message(err))
	case errors.Is(err, app.ErrForbidden):
		problem(w, http.StatusForbidden, "print-requests/FORBIDDEN", app.Message(err))
	default:
		problem(w, http.StatusInternalServerError, "print-requests/INTERNAL", err.Error())
	}
}

func (h handlers) answerRequest(w http.ResponseWriter, request *store.Request, err error) {
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, app.StaffView(request))
}

func (h handlers) answerBed(w http.ResponseWriter, bed *store.Bed, err error) {
	if err != nil {
		fail(w, err)

		return
	}

	view, err := h.svc.BedViewOf(bed.ID)
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, view)
}

func (h handlers) listRequests(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, map[string]any{"requests": h.svc.Summaries(), "statuses": store.Statuses})
}

func (h handlers) getRequest(w http.ResponseWriter, r *http.Request) {
	request, err := h.svc.Find(r.PathValue("id"))
	h.answerRequest(w, request, err)
}

func (h handlers) decide(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	request, err := h.svc.Decide(r.PathValue("id"), body.Status, body.Message, who(r))
	h.answerRequest(w, request, err)
}

func (h handlers) comment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text   string `json:"text"`
		Public bool   `json:"public"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	request, err := h.svc.Comment(r.PathValue("id"), body.Text, body.Public, who(r))
	h.answerRequest(w, request, err)
}

func (h handlers) editParts(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Materials *[]string        `json:"materials"`
		Parts     []app.PartChange `json:"parts"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	request, err := h.svc.EditParts(r.PathValue("id"), body.Materials, body.Parts, who(r))
	h.answerRequest(w, request, err)
}

func (h handlers) estimate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seconds int64   `json:"seconds"`
		Grams   float64 `json:"grams"`
		Detail  string  `json:"detail"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	request, err := h.svc.SetEstimate(r.PathValue("id"), body.Seconds, body.Grams, body.Detail, who(r))
	h.answerRequest(w, request, err)
}

func (h handlers) autoEstimate(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.AutoEstimate(r.PathValue("id")); err != nil {
		fail(w, err)

		return
	}

	request, err := h.svc.Find(r.PathValue("id"))
	h.answerRequest(w, request, err)
}

func (h handlers) image(w http.ResponseWriter, r *http.Request) {
	raw, err := h.svc.MaterialImage(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)

		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(raw)
}

// fileMesh answers the 3D preview of one file of a request: at most 15 000
// triangles, well under a route's 1 MiB.
func (h handlers) fileMesh(w http.ResponseWriter, r *http.Request) {
	raw, err := h.svc.FilePreview(r.PathValue("id"), r.PathValue("file"))
	if err != nil {
		fail(w, err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(raw)
}

func (h handlers) getForm(w http.ResponseWriter, r *http.Request) {
	ready, why := h.svc.EstimatesReady(r.Context())
	write(w, http.StatusOK, map[string]any{
		"form": h.svc.Form(), "default": h.svc.DefaultForm(),
		"types": form.Types, "supports": form.SupportValues,
		"estimates": ready, "estimates_note": why,
	})
}

func (h handlers) setForm(w http.ResponseWriter, r *http.Request) {
	var spec form.Spec
	if err := read(r, &spec); err != nil {
		fail(w, err)

		return
	}

	saved, err := h.svc.SetForm(spec)
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, map[string]any{"form": saved})
}

func (h handlers) setProfile(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		problem(w, http.StatusRequestEntityTooLarge, "print-requests/TOO_LARGE", "a profile is at most 1 MiB")

		return
	}

	profile, err := h.svc.SetProfile(r.URL.Query().Get("name"), raw, who(r))
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, profile)
}

func (h handlers) dropProfile(w http.ResponseWriter, _ *http.Request) {
	if err := h.svc.DropProfile(); err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, map[string]any{})
}

func (h handlers) assign(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Assignee string `json:"assignee"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	request, err := h.svc.Assign(r.PathValue("id"), body.Assignee)
	h.answerRequest(w, request, err)
}

func (h handlers) download(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FileID string `json:"file_id"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	link, err := h.svc.DownloadLink(r.PathValue("id"), body.FileID)
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, map[string]string{"url": link})
}

func (h handlers) candidates(w http.ResponseWriter, r *http.Request) {
	rows := h.svc.Candidates(r.URL.Query().Get("material"))
	if rows == nil {
		rows = []app.Candidate{}
	}

	write(w, http.StatusOK, map[string]any{"candidates": rows})
}

func (h handlers) listBeds(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusOK, map[string]any{"beds": h.svc.BedViews(r.URL.Query().Get("archived") == "true")})
}

func (h handlers) getBed(w http.ResponseWriter, r *http.Request) {
	bed, err := h.svc.FindBed(r.PathValue("id"))
	h.answerBed(w, bed, err)
}

func (h handlers) saveBed(w http.ResponseWriter, r *http.Request) {
	var input app.BedInput
	if err := read(r, &input); err != nil {
		fail(w, err)

		return
	}

	bed, err := h.svc.SaveBed(r.PathValue("id"), input, who(r))
	h.answerBed(w, bed, err)
}

// gcode takes the G-code of a bed. On an approved staged route the host wrote
// the body to a file; otherwise the body is on the request, at most 1 MiB.
// writeProject writes the bed's PrusaSlicer project, or keeps the one staff
// uploaded unless fresh asks for a new one, and answers a link to it.
func (h handlers) writeProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Fresh bool `json:"fresh"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	link, project, err := h.svc.WriteBedProject(r.PathValue("id"), body.Fresh, who(r))
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, map[string]any{"url": link, "project": app.PublicProject(project)})
}

func (h handlers) projectDownload(w http.ResponseWriter, r *http.Request) {
	link, err := h.svc.ProjectLink(r.PathValue("id"))
	if err != nil {
		fail(w, err)

		return
	}

	write(w, http.StatusOK, map[string]string{"url": link})
}

// uploadProject keeps the project staff saved from PrusaSlicer. The body is
// the .3mf, staged by the host, and the name is in the query.
func (h handlers) uploadProject(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		fail(w, fmt.Errorf("%w: name says what the file is called, such as plate.3mf", app.ErrInvalid))

		return
	}

	file, err := h.bodyFile(r, "project-*")
	if err != nil {
		fail(w, err)

		return
	}

	bed, err := h.svc.AttachProject(r.PathValue("id"), file, name, who(r))
	if err != nil {
		_ = os.Remove(file)
	}

	h.answerBed(w, bed, err)
}

func (h handlers) gcode(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		fail(w, fmt.Errorf("%w: name says what the file is called, such as plate.bgcode", app.ErrInvalid))

		return
	}

	staged := routesapi.BodyFileOf(r)
	path := ""

	if staged != "" {
		path = h.svc.Store.Abs(staged)
	} else {
		tmp, err := os.CreateTemp(h.svc.Store.Abs("tmp"), "gcode-*")
		if err != nil {
			fail(w, err)

			return
		}

		_, err = io.Copy(tmp, io.LimitReader(r.Body, 1<<20))
		tmp.Close()

		if err != nil {
			_ = os.Remove(tmp.Name())
			fail(w, err)

			return
		}

		path = tmp.Name()
	}

	bed, err := h.svc.AttachGcode(r.PathValue("id"), filepath.Clean(path), name, who(r))
	if err != nil {
		_ = os.Remove(path)
	}

	h.answerBed(w, bed, err)
}

// attachFile keeps a model staff upload to a request. On the staged route the
// host wrote the body to the data folder; the name and copies are in the query.
func (h handlers) attachFile(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		fail(w, fmt.Errorf("%w: name says what the file is called, such as bracket.stl", app.ErrInvalid))

		return
	}

	copies := 1
	if text := r.URL.Query().Get("copies"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil {
			fail(w, fmt.Errorf("%w: copies is a number from 1 to 50", app.ErrInvalid))

			return
		}

		copies = n
	}

	path, err := h.bodyFile(r, "model-*")
	if err != nil {
		fail(w, err)

		return
	}

	request, err := h.svc.AttachRequestFile(r.PathValue("id"), path, name, copies, who(r))
	if err != nil {
		_ = os.Remove(path)
	}

	h.answerRequest(w, request, err)
}

// dropPart takes a part off a bed that prints, and may have the printer skip
// its object, as the staff member who asked.
func (h handlers) dropPart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Outcome         string `json:"outcome"`
		CancelOnPrinter bool   `json:"cancel_on_printer"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	bed, err := h.svc.DropPrintingPart(r.Context(), r.PathValue("id"), r.PathValue("request"), r.PathValue("part"),
		body.Outcome, body.CancelOnPrinter, routesapi.PrincipalOf(r))
	h.answerBed(w, bed, err)
}

func (h handlers) start(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Device string `json:"device"`
		// AnyModel sends G-code sliced for another printer model, once staff
		// have seen the warning.
		AnyModel bool `json:"any_model"`
	}
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	bed, err := h.svc.StartBedOn(r.Context(), r.PathValue("id"), body.Device, routesapi.PrincipalOf(r), body.AnyModel)
	h.answerBed(w, bed, err)
}

func (h handlers) review(w http.ResponseWriter, r *http.Request) {
	var body app.Review
	if err := read(r, &body); err != nil {
		fail(w, err)

		return
	}

	bed, err := h.svc.ReviewBed(r.PathValue("id"), body, who(r))
	h.answerBed(w, bed, err)
}

func (h handlers) archive(w http.ResponseWriter, r *http.Request) {
	bed, err := h.svc.ArchiveBed(r.PathValue("id"), who(r))
	h.answerBed(w, bed, err)
}

func (h handlers) finish(w http.ResponseWriter, r *http.Request) {
	bed, err := h.svc.FinishBed(r.PathValue("id"), who(r))
	h.answerBed(w, bed, err)
}

func (h handlers) reset(w http.ResponseWriter, r *http.Request) {
	bed, err := h.svc.ResetBed(r.PathValue("id"), who(r))
	h.answerBed(w, bed, err)
}

func (h handlers) materials(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusOK, map[string]any{"catalog": h.svc.Materials(r.Context()), "any_material": store.AnyMaterial})
}
