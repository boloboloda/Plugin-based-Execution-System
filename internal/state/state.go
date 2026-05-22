// Package state persists the operator's enable/disable choices across
// process restarts. Anything more complex (per-plugin config, schedules,
// quotas) would also live here.
package state

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
)

// State is the on-disk runtime state. Currently the only thing we persist is
// the operator-curated disable list; everything else is recomputed at
// startup.
type State struct {
	DisabledPlugins []string `json:"disabled_plugins"`

	mu sync.Mutex
}

// Load reads state from path. A missing file is not an error — it produces
// an empty State so first-run behavior is "everything enabled".
func Load(path string) (*State, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &State{}, nil
		}
		return nil, err
	}
	s := &State{}
	if len(data) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	return s, nil
}

// Save writes state atomically: write a temp file in the same directory,
// then rename. A crash between write and rename leaves the previous file
// intact.
func (s *State) Save(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sort.Strings(s.DisabledPlugins)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state.*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()

	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

// Update locks the state file, reloads the latest on-disk state, applies fn,
// then saves atomically before releasing the lock.
func Update(path string, fn func(*State)) (*State, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()

	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()

	st, err := Load(path)
	if err != nil {
		return nil, err
	}
	fn(st)
	if err := st.Save(path); err != nil {
		return nil, err
	}
	return st, nil
}

// UpdateChecked is like Update, but validate can reject the mutated state
// before it is saved. The same file lock covers load, mutate, validate, and
// save, so no other process can interleave between dry-run and commit.
func UpdateChecked(
	path string,
	mutate func(*State),
	validate func(*State) error,
) (*State, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()

	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()

	st, err := Load(path)
	if err != nil {
		return nil, err
	}
	mutate(st)
	if err := validate(st); err != nil {
		return nil, err
	}
	if err := st.Save(path); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *State) IsDisabled(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.DisabledPlugins {
		if n == name {
			return true
		}
	}
	return false
}

// Disable records that name should start in DISABLED state on subsequent
// loads. Duplicate calls are a no-op.
func (s *State) Disable(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.DisabledPlugins {
		if n == name {
			return
		}
	}
	s.DisabledPlugins = append(s.DisabledPlugins, name)
}

// Enable removes name from the disable list. No-op if it wasn't there.
func (s *State) Enable(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.DisabledPlugins[:0]
	for _, n := range s.DisabledPlugins {
		if n != name {
			out = append(out, n)
		}
	}
	s.DisabledPlugins = out
}
