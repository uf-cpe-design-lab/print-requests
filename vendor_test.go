package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The portal carries a copy of the components borrowed from Prusa's library
// (ui/src/vendor). The copy must match, tests aside: scripts/sync-vendor.sh
// makes it.
func TestPortalVendorMatchesUI(t *testing.T) {
	const source, copied = "ui/src/vendor", "portal-ui/src/vendor"

	want := map[string][]byte{}

	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasSuffix(path, ".test.ts") {
			return err
		}

		data, err := os.ReadFile(path)
		want[strings.TrimPrefix(path, source)] = data

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]bool{}

	err = filepath.WalkDir(copied, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		name := strings.TrimPrefix(path, copied)
		got[name] = true

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		if orig, ok := want[name]; !ok {
			t.Errorf("%s%s is not in %s; run scripts/sync-vendor.sh", copied, name, source)
		} else if !bytes.Equal(orig, data) {
			t.Errorf("%s%s differs from %s%s; run scripts/sync-vendor.sh", copied, name, source, name)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for name := range want {
		if !got[name] {
			t.Errorf("%s%s is missing; run scripts/sync-vendor.sh", copied, name)
		}
	}
}
