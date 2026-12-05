package app

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// EstimateJob is one model to slice for an estimate.
type EstimateJob struct {
	Name, Path, SHA256 string
	LayerMM            float64 // 0 keeps the uploaded profile's
	InfillPercent      float64 // below 0 keeps the uploaded profile's
	Supports           string  // form.Supports*; blockers or "" keep the profile's
	Copies             int
}

// EstimateResult is what slicing said, for all copies.
type EstimateResult struct {
	Seconds int64
	Grams   float64
	Detail  string
}

// Estimator slices models for estimates. main wires it to Prusa's
// server-slicing extension; nil turns automatic estimates off.
type Estimator interface {
	Supported(name string) bool
	Estimate(ctx context.Context, job EstimateJob) (EstimateResult, error)
	Ready(ctx context.Context) (bool, string)
}

// EstimatesReady says whether automatic estimates work now, and why not.
func (s *Service) EstimatesReady(ctx context.Context) (bool, string) {
	if s.Estimator == nil {
		return false, "Automatic estimates are off."
	}

	return s.Estimator.Ready(ctx)
}

// jobOf answers the slicing job of a file printed with settings.
func jobOf(name, path, sum string, settings store.PrintSettings) EstimateJob {
	job := EstimateJob{Name: name, Path: path, SHA256: sum, InfillPercent: -1, Supports: settings.Supports, Copies: max(settings.Copies, 1)}

	if mm, err := strconv.ParseFloat(settings.LayerHeight, 64); err == nil {
		job.LayerMM = mm
	}

	if percent, err := strconv.ParseFloat(strings.TrimSuffix(settings.Infill, "%"), 64); err == nil {
		job.InfillPercent = percent
	}

	return job
}

// settingsOf reads the answers to the part questions of one file: the answers
// for all parts with the file's own laid over them.
func settingsOf(spec form.Spec, all, own map[string]any, ctx form.Context) (store.PrintSettings, error) {
	answers, typed, err := spec.Check(form.ScopePart, form.Merge(all, own), ctx)
	if err != nil {
		return store.PrintSettings{}, err
	}

	out := store.PrintSettings{Copies: 1, Own: len(own) > 0}

	// Only a material the file chose for itself is kept on it; otherwise it
	// takes the request's, which staff may change for every part at once.
	if list, ok := typed[form.FieldMaterial].([]string); ok && own[form.FieldMaterial] != nil {
		out.Materials = list
	}

	out.LayerHeight, _ = typed[form.FieldLayer].(string)
	out.Infill, _ = typed[form.FieldInfill].(string)
	out.Supports, _ = typed[form.FieldSupports].(string)
	out.Description, _ = typed[form.FieldDescription].(string)

	if copies, ok := typed[form.FieldCopies].(float64); ok {
		out.Copies = int(math.Round(copies))
	}

	out.Answers = answers

	return out, nil
}

// PartEstimate is the estimate of one file of the form.
type PartEstimate struct {
	Draft   string  `json:"draft"`
	Name    string  `json:"name"`
	State   string  `json:"state"` // store.Estimate*
	Seconds int64   `json:"seconds,omitempty"`
	Grams   float64 `json:"grams,omitempty"`
	Detail  string  `json:"detail,omitempty"`
}

// FormEstimate is an estimate asked for from the form before it was sent.
type FormEstimate struct {
	ID      string         `json:"id"`
	Done    bool           `json:"done"`
	Parts   []PartEstimate `json:"parts"`
	Seconds int64          `json:"seconds"`
	Grams   float64        `json:"grams"`
	Partial bool           `json:"partial"` // some file has no estimate

	expires time.Time
}

type formEstimates struct {
	mu   sync.Mutex
	byID map[string]*FormEstimate
}

// DraftPart names one uploaded draft and the answers of its own.
type DraftPart struct {
	Draft string         `json:"draft"`
	Own   map[string]any `json:"own,omitempty"`
}

// EstimateAsk is what the form sends to be estimated.
type EstimateAsk struct {
	All   map[string]any `json:"all"`
	Parts []DraftPart    `json:"parts"`
}

// StartFormEstimate checks the form's part answers and slices its drafts in
// the background. The form polls FormEstimate with the ID.
func (s *Service) StartFormEstimate(ask EstimateAsk) (string, error) {
	if ok, why := s.EstimatesReady(context.Background()); !ok {
		return "", conflict("%s", why)
	}

	if len(ask.Parts) == 0 {
		return "", invalid("add a model first")
	}

	if len(ask.Parts) > s.Settings().MaxFiles {
		return "", invalid("a request carries at most %d files", s.Settings().MaxFiles)
	}

	spec, ctx := s.Form(), s.formContext()
	jobs := make([]EstimateJob, len(ask.Parts))
	view := &FormEstimate{Parts: make([]PartEstimate, len(ask.Parts)), expires: s.now().Add(time.Hour)}

	for i, part := range ask.Parts {
		upload, ok := s.draft(part.Draft)
		if !ok {
			return "", invalid("a file of the form expired. Remove it and add it again")
		}

		settings, err := settingsOf(spec, ask.All, part.Own, ctx)
		if err != nil {
			return "", invalid("%s: %s", upload.Name, form.Message(err))
		}

		jobs[i] = jobOf(upload.Name, upload.Temp, upload.SHA256, settings)
		view.Parts[i] = PartEstimate{Draft: part.Draft, Name: upload.Name, State: store.EstimatePending}

		if !s.Estimator.Supported(upload.Name) {
			view.Parts[i].State = store.EstimateUnsupported
			view.Parts[i].Detail = "No automatic estimate for this kind of file. Staff will estimate it."
		}
	}

	id, _ := store.Secret()
	view.ID = id

	s.estimates.mu.Lock()
	if s.estimates.byID == nil {
		s.estimates.byID = map[string]*FormEstimate{}
	}

	for key, old := range s.estimates.byID {
		if s.now().After(old.expires) {
			delete(s.estimates.byID, key)
		}
	}

	s.estimates.byID[id] = view
	s.estimates.mu.Unlock()

	go func() {
		for i, job := range jobs {
			if view.Parts[i].State == store.EstimateUnsupported {
				continue
			}

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			result, err := s.Estimator.Estimate(ctx, job)
			cancel()

			s.estimates.mu.Lock()
			part := &view.Parts[i]
			if err != nil {
				part.State, part.Detail = store.EstimateFailed, "No automatic estimate: "+strings.TrimPrefix(clip(err.Error(), 200), "estimate: ")
			} else {
				part.State, part.Seconds, part.Grams, part.Detail = store.EstimateDone, result.Seconds, result.Grams, result.Detail
			}
			s.estimates.mu.Unlock()
		}

		s.estimates.mu.Lock()
		view.Done = true
		s.estimates.mu.Unlock()
	}()

	return id, nil
}

// FormEstimateOf answers how an estimate of the form is going.
func (s *Service) FormEstimateOf(id string) (FormEstimate, error) {
	s.estimates.mu.Lock()
	defer s.estimates.mu.Unlock()

	view, ok := s.estimates.byID[id]
	if !ok {
		return FormEstimate{}, fmt.Errorf("%w: that estimate is gone. Ask again", ErrNotFound)
	}

	out := *view
	out.Parts = append([]PartEstimate(nil), view.Parts...)
	out.Seconds, out.Grams, out.Partial = 0, 0, false

	for _, part := range out.Parts {
		if part.State == store.EstimateDone {
			out.Seconds += part.Seconds
			out.Grams += part.Grams
		} else {
			out.Partial = true
		}
	}

	return out, nil
}

// AutoEstimate slices every file of a request the slicer reads, in the
// background, and keeps the total as the request's estimate unless staff
// typed one.
func (s *Service) AutoEstimate(requestID string) error {
	if s.Estimator == nil {
		return conflict("automatic estimates are off")
	}

	type item struct {
		fileID string
		job    EstimateJob
	}

	var items []item

	err := s.Store.Update(func(st *store.State) error {
		request, err := st.Request(requestID)
		if err != nil {
			return err
		}

		for i := range request.Files {
			file := &request.Files[i]
			if file.Replaced || file.Settings == nil {
				continue
			}

			if !s.Estimator.Supported(file.Name) {
				file.Estimate = &store.Estimate{State: store.EstimateUnsupported, At: s.now(),
					Detail: "No automatic estimate for this kind of file."}

				continue
			}

			file.Estimate = &store.Estimate{State: store.EstimatePending, At: s.now()}
			items = append(items, item{file.ID, jobOf(file.Name, s.Store.Abs(file.Path), file.SHA256, *file.Settings)})
		}

		if request.Estimate == nil || request.Estimate.State != store.EstimateManual {
			request.Estimate = &store.Estimate{State: store.EstimatePending, At: s.now(), By: "slicer"}
		}

		return nil
	})
	if err != nil {
		return err
	}

	go func() {
		for _, it := range items {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			result, err := s.Estimator.Estimate(ctx, it.job)
			cancel()

			_ = s.Store.Update(func(st *store.State) error {
				request, findErr := st.Request(requestID)
				if findErr != nil {
					return findErr
				}

				file, findErr := request.File(it.fileID)
				if findErr != nil {
					return findErr
				}

				if err != nil {
					file.Estimate = &store.Estimate{State: store.EstimateFailed, At: s.now(), Detail: clip(err.Error(), 300)}
				} else {
					file.Estimate = &store.Estimate{State: store.EstimateDone, At: s.now(), By: "slicer",
						Seconds: result.Seconds, Grams: result.Grams, Detail: result.Detail}
				}

				totalOf(request, s.now())

				return nil
			})
		}

		if len(items) == 0 {
			_ = s.Store.Update(func(st *store.State) error {
				if request, err := st.Request(requestID); err == nil {
					totalOf(request, s.now())
				}

				return nil
			})
		}
	}()

	return nil
}

// totalOf sums the file estimates into the request's, once none is pending.
// A total staff typed stays.
func totalOf(request *store.Request, now time.Time) {
	if request.Estimate != nil && request.Estimate.State == store.EstimateManual {
		return
	}

	total := store.Estimate{State: store.EstimateDone, By: "slicer", At: now}
	var missing []string

	for _, file := range request.Files {
		if file.Replaced || file.Settings == nil {
			continue
		}

		switch {
		case file.Estimate == nil:
			missing = append(missing, file.Name)
		case file.Estimate.State == store.EstimatePending:
			total.State = store.EstimatePending
		case file.Estimate.State == store.EstimateDone:
			total.Seconds += file.Estimate.Seconds
			total.Grams += file.Estimate.Grams
		default:
			missing = append(missing, file.Name)
		}
	}

	if total.State == store.EstimateDone && total.Seconds == 0 && len(missing) > 0 {
		total.State = store.EstimateFailed
	}

	if len(missing) > 0 {
		total.Detail = "Without " + strings.Join(missing, ", ") + "."
	}

	request.Estimate = &total
}
