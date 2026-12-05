package follow

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
)

const printer = "01JB8XN2K7QW9ZR4MV3T6H0PDA"

func subject(t *testing.T, kind event.Kind, id string) string {
	t.Helper()

	origin, err := event.NewOrigin(kind, id)
	if err != nil {
		t.Fatal(err)
	}

	return origin.String()
}

func envelope(t *testing.T, kind, subject string, data any) json.RawMessage {
	t.Helper()

	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}

	out, err := json.Marshal(event.Envelope{Type: kind, Subject: subject, Data: raw})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// feed answers one scripted window per Subscribe call, in order, and the
// error with it. After the last one it ends the run.
type feed struct {
	mu      sync.Mutex
	windows []busapi.Window
	errs    []error
	params  []busapi.SubscribeParams
	cancel  context.CancelFunc
}

func (f *feed) Subscribe(_ context.Context, params busapi.SubscribeParams, onWindow func(busapi.Window) error) error {
	f.mu.Lock()
	call := len(f.params)
	f.params = append(f.params, params)
	f.mu.Unlock()

	if call < len(f.windows) {
		if err := onWindow(f.windows[call]); err != nil {
			return err
		}
	}

	if call >= len(f.windows)-1 {
		f.cancel()
	}

	if call < len(f.errs) {
		return f.errs[call]
	}

	return nil
}

type jobs struct {
	answer deviceapi.Jobs
	err    error
	asked  []string
}

func (j *jobs) Jobs(_ context.Context, params deviceapi.JobsParams) (deviceapi.Jobs, error) {
	j.asked = append(j.asked, params.ID)

	return j.answer, j.err
}

type started struct {
	device string
	frame  event.JobStarted
}

type settled struct {
	device  string
	frame   event.JobSettled
	objects []deviceapi.JobObject
}

type handler struct {
	started []started
	settled []settled
}

func (h *handler) JobStarted(device string, frame event.JobStarted) {
	h.started = append(h.started, started{device, frame})
}

func (h *handler) JobSettled(device string, frame event.JobSettled, objects []deviceapi.JobObject) {
	h.settled = append(h.settled, settled{device, frame, objects})
}

func TestStartsAndEndsReachTheHandler(t *testing.T) {
	device := subject(t, event.KindDevice, printer)
	storage := subject(t, "storage", "s3-main")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	f := &feed{cancel: cancel, windows: []busapi.Window{{
		Cursor: "c1",
		Events: []json.RawMessage{
			json.RawMessage(`{not json`),
			envelope(t, event.TypeDeviceJobStarted, device, event.JobStarted{JobID: "job-1", Path: "usb/plate.bgcode"}),
			envelope(t, event.TypeDeviceJobStarted, storage, event.JobStarted{JobID: "elsewhere"}),
			envelope(t, event.TypeDeviceJobStarted, "no separator", event.JobStarted{JobID: "bad subject"}),
			envelope(t, event.TypeDeviceJobStarted, device, "not a frame"),
			envelope(t, "com.example.other", device, map[string]string{}),
			envelope(t, event.TypeDeviceJobSettled, device, event.JobSettled{JobID: "job-1", Outcome: event.JobFinished}),
			envelope(t, event.TypeDeviceJobSettled, device, 42),
		},
	}}}

	j := &jobs{answer: deviceapi.Jobs{
		Last: &deviceapi.Job{ID: "job-1", Objects: []deviceapi.JobObject{{ID: 0, Name: "#0001 bracket"}, {ID: 1, Name: "#0001 lid", Cancelled: true}}},
	}}
	h := &handler{}

	var logged []string

	Run(ctx, f, j, h, func(format string, _ ...any) { logged = append(logged, format) })

	if len(f.params) != 1 {
		t.Fatalf("subscribed %d times", len(f.params))
	}

	p := f.params[0]
	if len(p.Types) != 2 || p.Types[0] != event.TypeDeviceJobStarted || p.Types[1] != event.TypeDeviceJobSettled || p.Resume != "" {
		t.Fatalf("subscribed with %+v", p)
	}

	if len(h.started) != 1 || h.started[0].device != printer || h.started[0].frame.JobID != "job-1" {
		t.Fatalf("starts: %+v", h.started)
	}

	if len(h.settled) != 1 || h.settled[0].device != printer || h.settled[0].frame.Outcome != event.JobFinished {
		t.Fatalf("ends: %+v", h.settled)
	}

	if objects := h.settled[0].objects; len(objects) != 2 || !objects[1].Cancelled {
		t.Fatalf("the ended job's objects: %+v", objects)
	}

	if len(j.asked) != 1 || j.asked[0] != printer {
		t.Fatalf("jobs asked of %v", j.asked)
	}

	if len(logged) != 0 {
		t.Fatalf("a clean end logged %v", logged)
	}
}

func TestObjectsOfTheEndedJob(t *testing.T) {
	objects := []deviceapi.JobObject{{ID: 3, Name: "gear"}}

	cases := []struct {
		name   string
		answer deviceapi.Jobs
		err    error
		want   int
	}{
		{"the last job", deviceapi.Jobs{Last: &deviceapi.Job{ID: "job-1", Objects: objects}}, nil, 1},
		{"still the current job", deviceapi.Jobs{Current: &deviceapi.Job{ID: "job-1", Objects: objects}}, nil, 1},
		{"another job", deviceapi.Jobs{Last: &deviceapi.Job{ID: "job-0", Objects: objects}}, nil, 0},
		{"no jobs", deviceapi.Jobs{}, nil, 0},
		{"the printer did not answer", deviceapi.Jobs{Last: &deviceapi.Job{ID: "job-1", Objects: objects}}, errors.New("offline"), 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := objectsOf(context.Background(), &jobs{answer: c.answer, err: c.err}, printer, "job-1")
			if len(got) != c.want {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

// After the stream closes with an error, the next subscription resumes from
// the last cursor it was given. The run waits five seconds between them.
func TestAClosedStreamResumesFromTheCursor(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the five-second retry")
	}

	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	f := &feed{
		cancel:  cancel,
		windows: []busapi.Window{{Cursor: "c7"}, {}},
		errs:    []error{errors.New("the host restarted")},
	}

	var logged []string

	done := make(chan struct{})

	go func() {
		Run(ctx, f, &jobs{}, &handler{}, func(format string, _ ...any) { logged = append(logged, format) })
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the run did not end")
	}

	if len(f.params) != 2 || f.params[1].Resume != "c7" {
		t.Fatalf("subscriptions %+v", f.params)
	}

	if len(logged) != 1 {
		t.Fatalf("the closed stream logged %v", logged)
	}
}

func TestACanceledRunDoesNotSubscribe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	f := &feed{cancel: cancel}
	Run(ctx, f, &jobs{}, &handler{}, t.Logf)

	if len(f.params) != 0 {
		t.Fatalf("a canceled run subscribed %d times", len(f.params))
	}
}
