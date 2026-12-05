package estimate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/storageapi"
)

// SlicingModule is the namespace of Prusa's server-slicing extension, from
// its module path github.com/prusa3d/server-slicing.
const SlicingModule = "com.github.aux.prusa3d.server-slicing"

// uploadLimit is the largest project sent in the body of POST /jobs/upload.
// A module route takes at most routesapi.MaxModuleBody (1 MiB); a little is
// kept back. A larger project is written into a storage first.
const uploadLimit = routesapi.MaxModuleBody - 64<<10

// Caller makes a call to another module's routes; *routesapi.Client is one.
type Caller interface {
	Call(ctx context.Context, params routesapi.CallParams) (routesapi.Response, error)
}

// Writer writes a file into a core storage; *storageapi.Client is one.
type Writer interface {
	Write(ctx context.Context, params storageapi.WriteParams, body io.Reader) (storageapi.Written, error)
}

// SliceError is a job server-slicing refused or failed, with its code, such
// as server-slicing/NO_SLICER, and its message for a person.
type SliceError struct {
	Code    string
	Message string
	Log     []string
}

func (e *SliceError) Error() string {
	if e.Code == "" {
		return "server slicing: " + e.Message
	}

	return "server slicing: " + e.Message + " (" + e.Code + ")"
}

// The JSON of server-slicing, as its internal/jobs and internal/routes
// packages write it.
type (
	sliceJob struct {
		ID       string        `json:"id"`
		State    string        `json:"state"`
		Progress int           `json:"progress"`
		Step     string        `json:"step,omitempty"`
		Error    *sliceProblem `json:"error,omitempty"`
		Result   *sliceResult  `json:"result,omitempty"`
	}
	sliceProblem struct {
		Code    string   `json:"code"`
		Message string   `json:"message"`
		Log     []string `json:"log,omitempty"`
	}
	sliceResult struct {
		Storage          string   `json:"storage"`
		Path             string   `json:"path"`
		Slicer           string   `json:"slicer"`
		DurationMS       int64    `json:"duration_ms"`
		EstimatedSeconds int64    `json:"estimated_seconds,omitempty"`
		FilamentMM       float64  `json:"filament_mm,omitempty"`
		FilamentG        float64  `json:"filament_g,omitempty"`
		FilamentType     string   `json:"filament_type,omitempty"`
		PrinterModel     string   `json:"printer_model,omitempty"`
		LayerHeightMM    float64  `json:"layer_height_mm,omitempty"`
		Warnings         []string `json:"warnings,omitempty"`
	}
	// refusal is the problem+json body a route answers a refusal with.
	refusal struct {
		Code   string `json:"code"`
		Title  string `json:"title"`
		Detail string `json:"detail"`
	}
	sliceSubmit struct {
		Source    sliceFile      `json:"source"`
		Output    sliceFile      `json:"output"`
		Slicer    string         `json:"slicer,omitempty"`
		Selection sliceSelection `json:"selection"`
		Format    string         `json:"format,omitempty"`
		Overwrite bool           `json:"overwrite"`
	}
	sliceSelection struct {
		Setup int `json:"setup"`
		Bed   int `json:"bed"`
	}
	sliceFile struct {
		Storage string `json:"storage"`
		Path    string `json:"path"`
	}
	sliceStatus struct {
		Ready   bool           `json:"ready"`
		Problem string         `json:"problem,omitempty"`
		Jobs    map[string]int `json:"jobs"`
	}
	sliceSlicers struct {
		Installed []struct {
			Version string `json:"version"`
		} `json:"installed"`
		Default string `json:"default,omitempty"`
	}
)

// call makes one call as the module and reads a 2xx JSON answer into into.
func (e *Estimator) call(ctx context.Context, method, route, query string, body []byte, into any) error {
	params := routesapi.CallParams{Module: SlicingModule, Method: method, Path: route, Query: query, Body: body}
	if body != nil {
		contentType := "application/json"
		if method == http.MethodPost && route == "/jobs/upload" {
			contentType = "application/octet-stream"
		}

		params.Headers = map[string][]string{"Content-Type": {contentType}}
	}

	answer, err := e.opts.Calls.Call(ctx, params)

	switch {
	case errors.Is(err, routesapi.ErrCallNotDeclared):
		return &SliceError{Message: "this module did not declare calls to server slicing; reinstall it with -approve"}
	case errors.Is(err, routesapi.ErrCallUnavailable):
		return &SliceError{Message: "the Server slicing extension is not installed or not running"}
	case err != nil:
		return &SliceError{Message: err.Error()}
	}

	if answer.Status < 200 || answer.Status > 299 {
		var problem refusal
		if json.Unmarshal(answer.Body, &problem) == nil && (problem.Detail != "" || problem.Title != "") {
			message := problem.Detail
			if message == "" {
				message = problem.Title
			}

			return &SliceError{Code: problem.Code, Message: message}
		}

		return &SliceError{Message: fmt.Sprintf("%s %s answered %d", method, route, answer.Status)}
	}

	if into == nil {
		return nil
	}

	if err := json.Unmarshal(answer.Body, into); err != nil {
		return &SliceError{Message: fmt.Sprintf("%s %s answered what this module cannot read: %v", method, route, err)}
	}

	return nil
}

// slice sends one project to server-slicing in a slot and waits for the
// result of one bed of it. written says the project is in the storage
// already, from a slice of another bed; slice reports whether it is now.
func (e *Estimator) slice(ctx context.Context, project []byte, slot, bed int, written bool) (sliceResult, bool, error) {
	folder := strings.Trim(e.opts.Folder, "/")
	output := folder + "/out-" + strconv.Itoa(slot)

	var job sliceJob

	if len(project) <= uploadLimit {
		query := url.Values{
			"name":           {"estimate-" + strconv.Itoa(slot) + ".3mf"},
			"output_storage": {e.opts.Storage},
			"output_path":    {output},
			"format":         {"bgcode"},
			"overwrite":      {"true"},
		}

		if bed > 0 {
			query.Set("bed", strconv.Itoa(bed))
		}

		if e.opts.Slicer != "" {
			query.Set("slicer", e.opts.Slicer)
		}

		if err := e.call(ctx, http.MethodPost, "/jobs/upload", query.Encode(), project, &job); err != nil {
			return sliceResult{}, false, err
		}
	} else {
		if e.opts.Files == nil {
			return sliceResult{}, false, &SliceError{Message: fmt.Sprintf(
				"the project is %d KiB, and one over %d KiB goes through a storage this module was given no access to",
				len(project)>>10, uploadLimit>>10)}
		}

		input := folder + "/in-" + strconv.Itoa(slot) + ".3mf"

		if !written {
			_, err := e.opts.Files.Write(ctx, storageapi.WriteParams{
				Storage: e.opts.Storage, Path: input, Size: int64(len(project)),
			}, bytes.NewReader(project))
			if err != nil {
				return sliceResult{}, false, &SliceError{Message: fmt.Sprintf(
					"the project could not be written into the storage %s: %v", e.opts.Storage, err)}
			}

			written = true
		}

		body, _ := json.Marshal(sliceSubmit{ //nolint:errchkjson // plain values
			Source:    sliceFile{Storage: e.opts.Storage, Path: input},
			Output:    sliceFile{Storage: e.opts.Storage, Path: output},
			Slicer:    e.opts.Slicer,
			Selection: sliceSelection{Bed: bed},
			Format:    "bgcode",
			Overwrite: true,
		})

		if err := e.call(ctx, http.MethodPost, "/jobs", "", body, &job); err != nil {
			return sliceResult{}, written, err
		}
	}

	result, err := e.wait(ctx, job)

	return result, written, err
}

// emptyBed reports the failure of a bed the project has nothing on.
func emptyBed(err error) bool {
	var sliceErr *SliceError

	return errors.As(err, &sliceErr) &&
		(sliceErr.Code == "server-slicing/SELECTION_INVALID" || sliceErr.Code == "server-slicing/NOTHING_TO_PRINT")
}

// wait polls a job until it ends, and cancels it when ctx ends first.
func (e *Estimator) wait(ctx context.Context, job sliceJob) (sliceResult, error) {
	deadline, cancel := context.WithTimeout(ctx, e.opts.Timeout)
	defer cancel()

	ticker := time.NewTicker(e.opts.Poll)
	defer ticker.Stop()

	for {
		switch job.State {
		case "done":
			if job.Result == nil {
				return sliceResult{}, &SliceError{Message: "the job ended without a result"}
			}

			return *job.Result, nil
		case "failed", "canceled":
			if job.Error != nil {
				return sliceResult{}, &SliceError{Code: job.Error.Code, Message: job.Error.Message, Log: job.Error.Log}
			}

			return sliceResult{}, &SliceError{Message: "the job was " + job.State}
		}

		select {
		case <-deadline.Done():
			// The job is cancelled with a context of its own, since ctx is
			// over.
			stop, release := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			_ = e.call(stop, http.MethodPost, "/jobs/"+url.PathEscape(job.ID)+"/cancel", "", []byte("{}"), nil)

			release()

			if ctx.Err() != nil {
				return sliceResult{}, ctx.Err() //nolint:wrapcheck // the caller's own context
			}

			return sliceResult{}, &SliceError{Message: fmt.Sprintf("slicing took longer than %s", e.opts.Timeout)}
		case <-ticker.C:
		}

		id := job.ID
		if err := e.call(deadline, http.MethodGet, "/jobs/"+url.PathEscape(id), "", nil, &job); err != nil {
			var sliceErr *SliceError
			if errors.As(err, &sliceErr) && deadline.Err() == nil {
				return sliceResult{}, err
			}

			job = sliceJob{ID: id, State: "running"} // the deadline case above reports it
		}
	}
}

// Status says whether estimates can be made now, for the staff page.
func (e *Estimator) Status(ctx context.Context) Status {
	if e.opts.Calls == nil {
		return Status{Detail: "This module cannot call other extensions."}
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var status sliceStatus
	if err := e.call(ctx, http.MethodGet, "/status", "", nil, &status); err != nil {
		return Status{Detail: "Automatic estimates are off: " + messageOf(err) +
			". Install the Server slicing extension on the Extensions page."}
	}

	if !status.Ready {
		detail := "Server slicing is not ready"
		if status.Problem != "" {
			detail += ": " + status.Problem
		}

		return Status{Detail: detail + "."}
	}

	var slicers sliceSlicers
	if err := e.call(ctx, http.MethodGet, "/slicers", "", nil, &slicers); err != nil {
		return Status{Detail: "Server slicing did not list its slicers: " + messageOf(err) + "."}
	}

	if len(slicers.Installed) == 0 {
		return Status{Detail: "Server slicing has no PrusaSlicer installed. An administrator installs one on its Slicing page."}
	}

	version := slicers.Default
	if version == "" {
		version = slicers.Installed[0].Version
	}

	detail := "PrusaSlicer " + version + " through Server slicing, into the storage " + e.opts.Storage + "."
	if e.opts.Files == nil {
		detail += fmt.Sprintf(" Projects over %d KiB cannot be estimated without storage access.", uploadLimit>>10)
	}

	if queued := status.Jobs["queued"] + status.Jobs["running"]; queued > 0 {
		detail += fmt.Sprintf(" %d job(s) are slicing or waiting.", queued)
	}

	return Status{Ready: true, Detail: detail}
}

func messageOf(err error) string {
	var sliceErr *SliceError
	if errors.As(err, &sliceErr) {
		return sliceErr.Message
	}

	return err.Error()
}
