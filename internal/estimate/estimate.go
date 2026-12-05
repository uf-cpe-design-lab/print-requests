// Package estimate tells how long a model prints and how much filament it
// takes, by slicing it with Prusa's Server slicing extension.
//
// Server slicing slices PrusaSlicer 3MF projects only, with the settings the
// project carries. So each model is first made into such a project: an STL or
// OBJ is wrapped into a new 3MF, centred on the bed; a PrusaSlicer 2 project
// keeps its objects, modifiers and painting; a 3MF from another program is
// rebuilt from its meshes. Every project carries the uploaded PrusaSlicer profile
// with the part's layer height, infill and supports laid over it.
//
// The call to Server slicing runs as this module, through routes.call. A
// project up to about 1 MiB travels in the call's body; a larger one is first
// written into a core storage. Each worker slot reuses one input and one
// output path in that storage, so estimates leave a bounded set of files.
package estimate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

// Settings are the print settings of one part.
type Settings struct {
	LayerHeightMM float64 // 0 keeps the profile's
	InfillPercent float64 // below 0 keeps the profile's
	Supports      string  // SupportsNone, SupportsEverywhere, SupportsBuildplate, or "" for the profile's
	Copies        int     // the result is multiplied; one copy is sliced. Below 1 counts as 1
}

// Keep is Settings that keep every value of the profile.
func Keep() Settings { return Settings{InfillPercent: -1, Copies: 1} }

// Input is one model file on disk and the settings to slice it with.
type Input struct {
	Name     string // the file's name; its extension says what it is
	Path     string // where it is on disk
	SHA256   string // of the file's bytes, hex; empty skips the cache
	Settings Settings
}

// Result is what slicing said, for every copy together.
type Result struct {
	Seconds      int64
	Grams        float64
	FilamentMM   float64
	FilamentType string
	// Detail says what sliced it and with which profile, such as
	// "PrusaSlicer 2.9.6, Approximate MK4S 0.4 nozzle · …".
	Detail string
	// Warnings are what Server slicing said went differently.
	Warnings []string
}

// Status says whether estimates can be made, and why not.
type Status struct {
	Ready  bool
	Detail string
}

// ErrUnsupported reports a file type the package cannot estimate, such as
// STEP, which PrusaSlicer's command line in Server slicing cannot take.
var ErrUnsupported = errors.New("estimate: this file type cannot be estimated automatically")

// Supported reports whether a file of this name can be estimated.
func Supported(name string) bool {
	switch extension(name) {
	case ".stl", ".obj", ".3mf":
		return true
	default:
		return false
	}
}

// Options configure an Estimator.
type Options struct {
	// Calls reaches Server slicing. Required.
	Calls Caller
	// Files writes a project too large for a call's body into Storage. Nil
	// estimates projects up to about 1 MiB only.
	Files Writer
	// Storage is the core storage the G-code, and a large project, go into,
	// such as "scratch". Required.
	Storage string
	// Folder is the folder in Storage. Default "print-requests-estimates".
	Folder string
	// Profile answers the uploaded PrusaSlicer profile, as exported from
	// PrusaSlicer. Nil, or an empty answer, uses DefaultProfile.
	Profile func() []byte
	// Slicer names a PrusaSlicer version Server slicing must use. Empty
	// takes its default.
	Slicer string
	// Workers is how many models slice at once. Default 1.
	Workers int
	// Timeout bounds one slicing job. Default 20 minutes.
	Timeout time.Duration
	// Poll is how often a running job is asked about. Default 2 seconds.
	Poll time.Duration
	// Application names the program in the projects it writes. Default
	// "print-requests".
	Application string
	// CacheSize is how many results are remembered. Default 512.
	CacheSize int
}

// Estimator slices models for estimates. It is safe for concurrent use.
type Estimator struct {
	opts  Options
	slots chan int

	mu       sync.Mutex
	cache    map[string]Result
	order    []string
	inflight map[string]*flight
}

type flight struct {
	done   chan struct{}
	result Result
	err    error
}

// New makes an Estimator.
func New(opts Options) *Estimator {
	if opts.Folder == "" {
		opts.Folder = "print-requests-estimates"
	}

	if opts.Workers < 1 {
		opts.Workers = 1
	}

	if opts.Timeout <= 0 {
		opts.Timeout = 20 * time.Minute
	}

	if opts.Poll <= 0 {
		opts.Poll = 2 * time.Second
	}

	if opts.Application == "" {
		opts.Application = "print-requests"
	}

	if opts.CacheSize < 1 {
		opts.CacheSize = 512
	}

	e := &Estimator{
		opts: opts, slots: make(chan int, opts.Workers),
		cache: map[string]Result{}, inflight: map[string]*flight{},
	}

	for slot := range opts.Workers {
		e.slots <- slot
	}

	return e
}

// profile is the uploaded profile, or the embedded baseline.
func (e *Estimator) profile() ([]byte, Profile, error) {
	var raw []byte
	if e.opts.Profile != nil {
		raw = e.opts.Profile()
	}

	if len(bytes.TrimSpace(raw)) == 0 {
		raw = defaultProfile
	}

	parsed, err := ParseProfile(raw)
	if err != nil {
		return nil, Profile{}, err
	}

	return raw, parsed, nil
}

// Estimate slices one model and answers its estimate. The same file with the
// same settings and profile is answered from memory, and a second ask for a
// model already slicing waits for that one. At most Workers models slice at
// once; the others wait their turn, or until ctx ends.
func (e *Estimator) Estimate(ctx context.Context, in Input) (Result, error) {
	if !Supported(in.Name) {
		return Result{}, fmt.Errorf("%w: %s", ErrUnsupported, in.Name)
	}

	if e.opts.Calls == nil || e.opts.Storage == "" {
		return Result{}, &SliceError{Message: "automatic estimates are not set up: no storage or no call to Server slicing"}
	}

	raw, profile, err := e.profile()
	if err != nil {
		return Result{}, err
	}

	copies := max(in.Settings.Copies, 1)
	one := in.Settings
	one.Copies = 1
	in.Settings = one

	key := ""
	if in.SHA256 != "" {
		key = cacheKey(in, raw)
	}

	single, err := e.once(ctx, key, func() (Result, error) { return e.run(ctx, in, profile) })
	if err != nil {
		return Result{}, err
	}

	return times(single, copies), nil
}

// once answers from the cache, joins a flight already under way, or runs fn.
func (e *Estimator) once(ctx context.Context, key string, fn func() (Result, error)) (Result, error) {
	if key == "" {
		return fn()
	}

	e.mu.Lock()

	if result, ok := e.cache[key]; ok {
		e.mu.Unlock()

		return result, nil
	}

	if f, ok := e.inflight[key]; ok {
		e.mu.Unlock()

		select {
		case <-f.done:
			return f.result, f.err
		case <-ctx.Done():
			return Result{}, ctx.Err() //nolint:wrapcheck // the caller's own context
		}
	}

	f := &flight{done: make(chan struct{})}
	e.inflight[key] = f
	e.mu.Unlock()

	f.result, f.err = fn()

	e.mu.Lock()
	delete(e.inflight, key)

	if f.err == nil {
		e.remember(key, f.result)
	}

	e.mu.Unlock()
	close(f.done)

	return f.result, f.err
}

// remember keeps a result, forgetting the oldest beyond CacheSize. The
// caller holds mu.
func (e *Estimator) remember(key string, result Result) {
	if _, ok := e.cache[key]; !ok {
		e.order = append(e.order, key)
	}

	e.cache[key] = result

	for len(e.order) > e.opts.CacheSize {
		delete(e.cache, e.order[0])
		e.order = e.order[1:]
	}
}

// maxBeds is the most beds of a PrusaSlicer 2 project slicing looks at; the
// slicer keeps nine.
const maxBeds = 9

// run builds the projects of a model and slices each in a free slot, every
// bed of them, and adds their results.
func (e *Estimator) run(ctx context.Context, in Input, profile Profile) (Result, error) {
	projects, err := projectsOf(in, profile, e.opts.Application)
	if err != nil {
		return Result{}, err
	}

	var slot int

	select {
	case slot = <-e.slots:
	case <-ctx.Done():
		return Result{}, ctx.Err() //nolint:wrapcheck // the caller's own context
	}

	defer func() { e.slots <- slot }()

	var (
		total  Result
		beds   int
		slicer string
	)

	for _, p := range projects {
		written := false

		for bed := 0; bed < maxBeds; bed++ {
			var sliced sliceResult

			sliced, written, err = e.slice(ctx, p.data, slot, bed, written)

			switch {
			case err != nil && bed > 0 && emptyBed(err):
				bed = maxBeds // the project has no more beds
			case err != nil:
				return Result{}, err
			default:
				beds++
				slicer = sliced.Slicer
				total.Seconds += sliced.EstimatedSeconds
				total.Grams += sliced.FilamentG
				total.FilamentMM += sliced.FilamentMM
				total.Warnings = append(total.Warnings, sliced.Warnings...)

				if total.FilamentType == "" {
					total.FilamentType = sliced.FilamentType
				}
			}

			if !p.probeBeds {
				break
			}
		}
	}

	total.Grams = math.Round(total.Grams*100) / 100
	total.FilamentMM = math.Round(total.FilamentMM*100) / 100
	total.Detail = "PrusaSlicer " + slicer

	if summary := profile.Summary(); summary != "" {
		total.Detail += ", " + summary
	}

	if beds > 1 {
		total.Detail += fmt.Sprintf(", %d beds", beds)
	}

	return total, nil
}

func times(r Result, copies int) Result {
	if copies <= 1 {
		return r
	}

	n := float64(copies)
	r.Seconds *= int64(copies)
	r.Grams = math.Round(r.Grams*n*100) / 100
	r.FilamentMM = math.Round(r.FilamentMM*n*100) / 100

	return r
}

func cacheKey(in Input, profile []byte) string {
	h := sha256.New()
	profileSum := sha256.Sum256(profile)

	fmt.Fprintf(h, "%s\x00%s\x00%g\x00%g\x00%s\x00%x",
		strings.ToLower(in.SHA256), extension(in.Name), in.Settings.LayerHeightMM, in.Settings.InfillPercent,
		in.Settings.Supports, profileSum)

	return hex.EncodeToString(h.Sum(nil))
}
