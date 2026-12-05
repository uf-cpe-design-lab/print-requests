package app

import (
	"errors"
	"os"

	"github.com/uf-cpe-design-lab/print-requests/internal/form"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

// Form answers the request form staff set up, or the default one.
func (s *Service) Form() form.Spec {
	var spec *form.Spec

	s.Store.View(func(st *store.State) { spec = st.Form })

	if spec == nil {
		clean, _ := form.Clean(form.Default(s.Settings().ServiceName))

		return clean
	}

	return *spec
}

// DefaultForm answers the form a new install starts with.
func (s *Service) DefaultForm() form.Spec {
	clean, _ := form.Clean(form.Default(s.Settings().ServiceName))

	return clean
}

// SetForm keeps a form staff saved.
func (s *Service) SetForm(spec form.Spec) (form.Spec, error) {
	clean, err := form.Clean(spec)
	if errors.Is(err, form.ErrInvalid) {
		return form.Spec{}, invalid("%s", form.Message(err))
	}

	if err != nil {
		return form.Spec{}, err
	}

	err = s.Store.Update(func(st *store.State) error {
		st.Form = &clean

		return nil
	})

	return clean, err
}

// formContext is what checking answers needs.
func (s *Service) formContext() form.Context {
	offered := map[string]bool{}
	for _, name := range s.MaterialNames() {
		offered[name] = true
	}

	return form.Context{
		Today:    s.now(),
		AnyKey:   store.AnyMaterial,
		Material: func(name string) bool { return offered[name] },
	}
}

// ProfileFile is where the uploaded PrusaSlicer profile lives in the data
// directory.
const ProfileFile = "profile.ini"

// ProfileCheck reads a profile staff upload and answers a summary of it,
// such as the printer and nozzle. main sets it to the estimate package's.
var ProfileCheck = func(raw []byte) (string, error) { return "", nil }

// SlicerProfile answers the bytes of the uploaded profile, or nil for the
// slicer's built-in baseline.
func (s *Service) SlicerProfile() []byte {
	raw, err := os.ReadFile(s.Store.Abs(ProfileFile))
	if err != nil {
		return nil
	}

	return raw
}

// SetProfile keeps a PrusaSlicer profile staff uploaded. Estimates already
// made stay; staff re-run them on a request.
func (s *Service) SetProfile(name string, raw []byte, who string) (*store.Profile, error) {
	if len(raw) == 0 {
		return nil, invalid("the profile is empty")
	}

	summary, err := ProfileCheck(raw)
	if err != nil {
		return nil, invalid("this is not a PrusaSlicer profile: %v. In PrusaSlicer use File → Export → Export Config", err)
	}

	if err = os.WriteFile(s.Store.Abs(ProfileFile), raw, 0o600); err != nil {
		return nil, err
	}

	profile := &store.Profile{Name: clip(name, 200), Summary: clip(summary, 300), By: who, At: s.now()}
	err = s.Store.Update(func(st *store.State) error {
		st.Profile = profile

		return nil
	})

	return profile, err
}

// DropProfile goes back to the slicer's built-in baseline.
func (s *Service) DropProfile() error {
	_ = os.Remove(s.Store.Abs(ProfileFile))

	return s.Store.Update(func(st *store.State) error {
		st.Profile = nil

		return nil
	})
}

// Profile answers what is known of the uploaded profile, or nil.
func (s *Service) Profile() *store.Profile {
	var out *store.Profile

	s.Store.View(func(st *store.State) {
		if st.Profile != nil {
			copied := *st.Profile
			out = &copied
		}
	})

	return out
}
