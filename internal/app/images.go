package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	_ "image/gif" // decoders for the photos the Materials extension serves
	_ "image/png"
)

// A material's preview is its first catalogue photo, which Prusa's Materials
// extension serves. The module fetches it once, shrinks it to a small JPEG in
// images/ under the data directory, and serves it to the portal from there,
// so no requester's browser reaches another host.

const previewSide = 480 // the longest side of a kept preview, in pixels

var materialIDPattern = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)

var previewLocks sync.Map // one fetch per material at a time

// MaterialImage answers the preview of a material by its uuid in the
// Materials extension.
func (s *Service) MaterialImage(ctx context.Context, id string) ([]byte, error) {
	if !materialIDPattern.MatchString(id) {
		return nil, ErrNotFound
	}

	path := s.Store.Abs(filepath.Join("images", id+".jpg"))
	if raw, err := os.ReadFile(path); err == nil {
		return raw, nil
	}

	lock, _ := previewLocks.LoadOrStore(id, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	if raw, err := os.ReadFile(path); err == nil {
		return raw, nil
	}

	photo, err := s.materialPhoto(ctx, id)
	if err != nil {
		return nil, ErrNotFound
	}

	small, err := shrink(photo)
	if err != nil {
		return nil, ErrNotFound
	}

	if err = os.MkdirAll(filepath.Dir(path), 0o750); err == nil {
		_ = os.WriteFile(path, small, 0o600)
	}

	return small, nil
}

// shrink decodes a picture and answers it as a JPEG no larger than
// previewSide on its longest side, on white where it was transparent.
func shrink(raw []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, invalid("the file is not a JPEG, PNG or GIF picture")
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()

	if w == 0 || h == 0 || w*h > 60_000_000 {
		return nil, invalid("the picture's size is not accepted")
	}

	scale := min(float64(previewSide)/float64(max(w, h)), 1)
	dw, dh := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))

	// Each target pixel is the average of the source pixels it covers.
	for y := 0; y < dh; y++ {
		y0, y1 := b.Min.Y+y*h/dh, b.Min.Y+(y+1)*h/dh
		y1 = max(y1, y0+1)

		for x := 0; x < dw; x++ {
			x0, x1 := b.Min.X+x*w/dw, b.Min.X+(x+1)*w/dw
			x1 = max(x1, x0+1)

			var r, g, bl, a, n uint64

			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}

			// Over white: premultiplied colour plus white times what is clear.
			clear := 0xffff*n - a
			dst.Set(x, y, color.RGBA64{
				R: uint16((r + clear) / n), G: uint16((g + clear) / n), B: uint16((bl + clear) / n), A: 0xffff,
			})
		}
	}

	var out bytes.Buffer
	if err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, fmt.Errorf("encode the preview: %w", err)
	}

	return out.Bytes(), nil
}
