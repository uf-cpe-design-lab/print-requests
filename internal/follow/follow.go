// Package follow reads the server's event stream and tells the module when a
// print it started begins and ends.
package follow

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
)

// Feed is the event stream.
type Feed interface {
	Subscribe(ctx context.Context, params busapi.SubscribeParams, onWindow func(busapi.Window) error) error
}

// Jobs reads a printer's jobs, for the objects of the one that ended.
type Jobs interface {
	Jobs(ctx context.Context, params deviceapi.JobsParams) (deviceapi.Jobs, error)
}

// Handler is told about job starts and ends.
type Handler interface {
	JobStarted(device string, started event.JobStarted)
	JobSettled(device string, settled event.JobSettled, objects []deviceapi.JobObject)
}

// Run follows the stream until ctx ends, starting again after a failure.
func Run(ctx context.Context, feed Feed, jobs Jobs, handler Handler, log func(string, ...any)) {
	cursor := ""

	for ctx.Err() == nil {
		err := feed.Subscribe(ctx, busapi.SubscribeParams{
			Types:      []string{event.TypeDeviceJobStarted, event.TypeDeviceJobSettled},
			Resume:     cursor,
			IntervalMS: 1000,
		}, func(window busapi.Window) error {
			for _, raw := range window.Events {
				var envelope event.Envelope
				if json.Unmarshal(raw, &envelope) != nil {
					continue
				}

				origin, err := event.ParseOrigin(envelope.Subject)
				if err != nil || origin.Kind() != event.KindDevice {
					continue
				}

				handle(ctx, origin.ID(), envelope, jobs, handler)
			}

			if window.Cursor != "" {
				cursor = window.Cursor
			}

			return nil
		})
		if err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			log("print-requests: the event stream closed: %v\n", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func handle(ctx context.Context, device string, envelope event.Envelope, jobs Jobs, handler Handler) {
	switch envelope.Type {
	case event.TypeDeviceJobStarted:
		var started event.JobStarted
		if json.Unmarshal(envelope.Data, &started) == nil {
			handler.JobStarted(device, started)
		}
	case event.TypeDeviceJobSettled:
		var settled event.JobSettled
		if json.Unmarshal(envelope.Data, &settled) != nil {
			return
		}

		handler.JobSettled(device, settled, objectsOf(ctx, jobs, device, settled.JobID))
	}
}

// objectsOf reads the objects of the job that just ended, with whether the
// printer skipped each one.
func objectsOf(ctx context.Context, jobs Jobs, device, jobID string) []deviceapi.JobObject {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	answer, err := jobs.Jobs(ctx, deviceapi.JobsParams{ID: device})
	if err != nil {
		return nil
	}

	for _, job := range []*deviceapi.Job{answer.Last, answer.Current} {
		if job != nil && job.ID == jobID {
			return job.Objects
		}
	}

	return nil
}
