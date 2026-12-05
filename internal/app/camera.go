package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Snapshot is one still image of a camera.
type Snapshot struct {
	Bytes     []byte
	MediaType string
	Taken     time.Time
}

// cameras caches snapshots so many open tracking pages cost one request a
// few seconds per printer, not one each.
type cameras struct {
	mu     sync.Mutex
	byDev  map[string]string // device id to camera name
	listed time.Time
	frames map[string]Snapshot
	client *http.Client
}

const (
	snapshotTTL = 4 * time.Second
	listTTL     = time.Minute
)

// ErrNoCamera reports a printer with no camera, or a module with no camera
// token.
var ErrNoCamera = errors.New("no camera")

// Snapshot answers a recent still image of the camera watching device, read
// from the core with the operator's camera token.
func (s *Service) Snapshot(ctx context.Context, device string) (Snapshot, error) {
	values := s.Settings()
	if !values.CamerasEnabled() || device == "" {
		return Snapshot{}, ErrNoCamera
	}

	c := &s.cams
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.client == nil {
		c.client = &http.Client{Timeout: 8 * time.Second}
		c.frames = map[string]Snapshot{}
	}

	if frame, ok := c.frames[device]; ok && time.Since(frame.Taken) < snapshotTTL {
		return frame, nil
	}

	if c.byDev == nil || time.Since(c.listed) > listTTL {
		listed, err := s.listCameras(ctx, values.CoreURL, values.CameraToken)
		if err != nil {
			return Snapshot{}, err
		}

		c.byDev, c.listed = listed, time.Now()
	}

	name, ok := c.byDev[device]
	if !ok {
		return Snapshot{}, ErrNoCamera
	}

	frame, err := s.fetchSnapshot(ctx, values.CoreURL, values.CameraToken, name)
	if err != nil {
		return Snapshot{}, err
	}

	c.frames[device] = frame

	return frame, nil
}

func (s *Service) coreGet(ctx context.Context, base, token, path string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return nil, err
	}

	request.Header.Set("Authorization", "Bearer "+token)

	answer, err := s.cams.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("reach the server at %s: %w", base, err)
	}

	if answer.StatusCode != http.StatusOK {
		answer.Body.Close()

		if answer.StatusCode == http.StatusNoContent {
			return nil, ErrNoCamera
		}

		return nil, fmt.Errorf("GET %s answered %d", path, answer.StatusCode)
	}

	return answer, nil
}

func (s *Service) listCameras(ctx context.Context, base, token string) (map[string]string, error) {
	answer, err := s.coreGet(ctx, base, token, "/api/v1/cameras")
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()

	var body struct {
		Items []struct {
			Name     string `json:"name"`
			DeviceID string `json:"device_id"`
			Serving  bool   `json:"serving"`
			Snapshot bool   `json:"snapshot"`
		} `json:"items"`
	}

	if err = json.NewDecoder(io.LimitReader(answer.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("read the camera list: %w", err)
	}

	out := map[string]string{}

	for _, camera := range body.Items {
		if camera.DeviceID != "" && camera.Snapshot {
			if _, taken := out[camera.DeviceID]; !taken || camera.Serving {
				out[camera.DeviceID] = camera.Name
			}
		}
	}

	return out, nil
}

func (s *Service) fetchSnapshot(ctx context.Context, base, token, name string) (Snapshot, error) {
	answer, err := s.coreGet(ctx, base, token, "/api/v1/cameras/"+url.PathEscape(name)+"/snapshot")
	if err != nil {
		return Snapshot{}, err
	}
	defer answer.Body.Close()

	media := answer.Header.Get("Content-Type")
	if !strings.HasPrefix(media, "image/") {
		return Snapshot{}, fmt.Errorf("the snapshot is %q, not an image", media)
	}

	raw, err := io.ReadAll(io.LimitReader(answer.Body, 8<<20))
	if err != nil {
		return Snapshot{}, fmt.Errorf("read the snapshot: %w", err)
	}

	return Snapshot{Bytes: raw, MediaType: media, Taken: time.Now()}, nil
}
