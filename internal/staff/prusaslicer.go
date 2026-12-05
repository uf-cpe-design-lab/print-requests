package staff

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
)

// The PrusaLink routes let PrusaSlicer send the G-code of a bed straight to
// the bed. Staff add the module to PrusaSlicer once as a physical printer of
// host type PrusaLink, at <mount>/prusaslicer/, with an API credential of
// this server as its API key. The host resolves the key in X-Api-Key to a
// person before the module runs: view_resource for a GET, operate_resource
// for an upload, so the key needs the operate scope. The bed is the one the
// file is named after, "bed-<id> …", as PrusaSlicer names the G-code of a bed
// project the module wrote. Nothing starts printing: staff start beds on the
// Printer station, so Upload and Print uploads only.
const (
	pathPrusaVersion = "/prusaslicer/api/version"
	pathPrusaStorage = "/prusaslicer/api/v1/storage"
	pathPrusaPut     = "/prusaslicer/api/v1/files/{storage}/{name}"
	pathPrusaPost    = "/prusaslicer/api/files/{storage}"
	prusaStorage     = "local"
)

// slicerReply is a refusal PrusaSlicer shows: its title and message.
func slicerReply(w http.ResponseWriter, status int, title, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"title": title, "message": message})
}

func slicerFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, app.ErrNotFound):
		slicerReply(w, http.StatusNotFound, "Not Found", app.Message(err))
	case errors.Is(err, app.ErrConflict):
		slicerReply(w, http.StatusConflict, "Conflict", app.Message(err))
	case errors.Is(err, app.ErrInvalid):
		slicerReply(w, http.StatusBadRequest, "Bad Request", app.Message(err))
	default:
		fmt.Fprintf(os.Stderr, "print-requests: a PrusaSlicer upload failed: %v\n", err)
		slicerReply(w, http.StatusServiceUnavailable, "Service Unavailable", "The server could not keep the upload. Try again.")
	}
}

func (h handlers) prusaVersion(w http.ResponseWriter, _ *http.Request) {
	name := h.svc.Settings().ServiceName + " beds"
	version, _ := h.status()["version"].(string)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"api": "2.0.0", "server": version, "original": "PrusaLink print-requests", "text": "PrusaLink",
		"hostname": name, "capabilities": map[string]any{"upload-by-put": true},
	})
}

func (h handlers) prusaStorage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"storage_list": []map[string]any{{
			"path": "/" + prusaStorage, "name": "Beds", "type": "LOCAL", "read_only": false, "available": true,
		}},
	})
}

// prusaPut answers PUT api/v1/files/local/{name}, PrusaSlicer 2.6 and later.
func (h handlers) prusaPut(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("storage") != prusaStorage {
		slicerReply(w, http.StatusNotFound, "Not Found", "Send to the storage /local.")

		return
	}

	file, err := h.bodyFile(r, "prusaslicer-*")
	if err != nil {
		slicerFail(w, err)

		return
	}

	h.prusaKeep(w, r, file, r.PathValue("name"))
}

// prusaPost answers POST api/files/local, the form PrusaSlicer 2.5 and older
// send: the file in the part named file, a folder in path.
func (h handlers) prusaPost(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("storage") != prusaStorage {
		slicerReply(w, http.StatusNotFound, "Not Found", "Send to the storage /local.")

		return
	}

	body, err := h.bodyFile(r, "prusaslicer-form-*")
	if err != nil {
		slicerFail(w, err)

		return
	}
	defer os.Remove(body)

	file, name, folder, err := h.unpackForm(r.Header.Get("Content-Type"), body)
	if err != nil {
		slicerFail(w, err)

		return
	}

	if folder != "" {
		_ = os.Remove(file)
		slicerReply(w, http.StatusBadRequest, "Bad Request", "A folder is not supported. Leave the folder in the upload dialog empty.")

		return
	}

	h.prusaKeep(w, r, file, name)
}

// prusaKeep puts an uploaded G-code on the bed its name names.
func (h handlers) prusaKeep(w http.ResponseWriter, r *http.Request, file, name string) {
	bedID, err := h.svc.BedOfUpload(name)
	if err != nil {
		_ = os.Remove(file)
		slicerFail(w, err)

		return
	}

	if _, err = h.svc.AttachGcode(bedID, file, name, who(r)); err != nil {
		_ = os.Remove(file)
		slicerFail(w, err)

		return
	}

	w.WriteHeader(http.StatusCreated)
}

// bodyFile answers the path of the request's body: the file the host staged,
// or a copy of a small body the host passed on.
func (h handlers) bodyFile(r *http.Request, pattern string) (string, error) {
	if staged := routesapi.BodyFileOf(r); staged != "" {
		return filepath.Clean(h.svc.Store.Abs(staged)), nil
	}

	if err := os.MkdirAll(h.svc.Store.Abs("tmp"), 0o750); err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(h.svc.Store.Abs("tmp"), pattern)
	if err != nil {
		return "", err
	}

	size, err := io.Copy(tmp, io.LimitReader(r.Body, 1<<20))
	_ = tmp.Close()

	if err == nil && size == 0 {
		err = fmt.Errorf("%w: the file is empty", app.ErrInvalid)
	}

	if err != nil {
		_ = os.Remove(tmp.Name())

		return "", err
	}

	return tmp.Name(), nil
}

// unpackForm reads a multipart form from a file: the uploaded file, its
// name, and the folder the form names.
func (h handlers) unpackForm(contentType, body string) (file, name, folder string, err error) {
	kind, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.HasPrefix(kind, "multipart/") || params["boundary"] == "" {
		return "", "", "", fmt.Errorf("%w: the upload is not a form with a file", app.ErrInvalid)
	}

	in, err := os.Open(body)
	if err != nil {
		return "", "", "", err
	}
	defer in.Close()

	reader := multipart.NewReader(in, params["boundary"])

	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return "", "", "", fmt.Errorf("%w: the form did not arrive whole", app.ErrInvalid)
		}

		switch part.FormName() {
		case "path":
			raw, _ := io.ReadAll(io.LimitReader(part, 1024))
			folder = strings.Trim(strings.TrimSpace(string(raw)), "/")
		case "file":
			out, err := os.CreateTemp(h.svc.Store.Abs("tmp"), "prusaslicer-*")
			if err != nil {
				return "", "", "", err
			}

			_, err = io.Copy(out, part)
			_ = out.Close()

			if err != nil {
				_ = os.Remove(out.Name())

				return "", "", "", fmt.Errorf("%w: the form did not arrive whole", app.ErrInvalid)
			}

			if file != "" {
				_ = os.Remove(file)
			}

			file, name = out.Name(), filepath.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
		}
	}

	if file == "" {
		return "", "", "", fmt.Errorf("%w: the form holds no file", app.ErrInvalid)
	}

	return file, name, folder, nil
}
