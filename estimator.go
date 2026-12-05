package main

import (
	"context"
	"errors"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/estimate"
)

// estimator puts the estimate package behind the interface the app asks for.
type estimator struct {
	slicer *estimate.Estimator
}

func (e estimator) Supported(name string) bool { return estimate.Supported(name) }

func (e estimator) Estimate(ctx context.Context, job app.EstimateJob) (app.EstimateResult, error) {
	result, err := e.slicer.Estimate(ctx, estimate.Input{
		Name: job.Name, Path: job.Path, SHA256: job.SHA256,
		Settings: estimate.Settings{
			LayerHeightMM: job.LayerMM, InfillPercent: job.InfillPercent,
			Supports: supportsOf(job.Supports), Copies: job.Copies,
		},
	})
	if err != nil {
		var sliced *estimate.SliceError
		if errors.As(err, &sliced) && sliced.Message != "" {
			return app.EstimateResult{}, errors.New(sliced.Message)
		}

		return app.EstimateResult{}, err
	}

	return app.EstimateResult{Seconds: result.Seconds, Grams: result.Grams, Detail: result.Detail}, nil
}

func (e estimator) Ready(ctx context.Context) (bool, string) {
	status := e.slicer.Status(ctx)

	return status.Ready, status.Detail
}

// supportsOf turns the form's support value into the slicer's; blockers
// keep the profile's.
func supportsOf(value string) string {
	switch value {
	case "none":
		return estimate.SupportsNone
	case "everywhere":
		return estimate.SupportsEverywhere
	case "buildplate":
		return estimate.SupportsBuildplate
	default:
		return ""
	}
}

// profileSummary checks an uploaded profile and says what it is.
func profileSummary(raw []byte) (string, error) {
	profile, err := estimate.ParseProfile(raw)
	if err != nil {
		return "", err //nolint:wrapcheck // the app words it for people.
	}

	return profile.Summary(), nil
}

// writeProject writes a bed's PrusaSlicer project through the estimate
// package.
func writeProject(objects []app.ProjectObject, profile []byte) (app.ProjectResult, error) {
	parts := make([]estimate.BedObject, len(objects))

	for i, object := range objects {
		parts[i] = estimate.BedObject{
			Name: object.Name, File: object.File, Path: object.Path, Object: object.Object,
			Settings: estimate.Settings{
				LayerHeightMM: object.LayerMM, InfillPercent: object.InfillPercent,
				Supports: supportsOf(object.Supports), Copies: 1,
			},
		}
	}

	project, err := estimate.WriteBedProject(parts, profile, name+" "+string(release))
	if err != nil {
		return app.ProjectResult{}, err //nolint:wrapcheck // the app words it for people.
	}

	return app.ProjectResult{Data: project.Data, Skipped: project.Skipped, Outside: project.Outside}, nil
}
