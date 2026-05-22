package state_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1scream/pbes-go/internal/state"
)

func TestLoadMissingFileIsNotAnError(t *testing.T) {
	s, err := state.Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("expected nil error for missing file, got %v", err)
	}
	if len(s.DisabledPlugins) != 0 {
		t.Errorf("expected empty disabled list, got %v", s.DisabledPlugins)
	}
}

func TestDisableEnableInMemory(t *testing.T) {
	s := &state.State{}
	s.Disable("a")
	s.Disable("b")
	s.Disable("a") // duplicate — should be ignored

	if !s.IsDisabled("a") || !s.IsDisabled("b") {
		t.Fatalf("expected a and b disabled, got %v", s.DisabledPlugins)
	}
	if len(s.DisabledPlugins) != 2 {
		t.Errorf("duplicate not deduped: %v", s.DisabledPlugins)
	}
	s.Enable("a")
	if s.IsDisabled("a") {
		t.Errorf("enable did not remove from disable list")
	}
	if !s.IsDisabled("b") {
		t.Errorf("enable on 'a' should not affect 'b'")
	}
}

func TestSaveCreatesParentDirAndRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".pbes", "state.json")
	s := &state.State{}
	s.Disable("x")
	s.Disable("y")
	if err := s.Save(path); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected state file to exist, got %v", err)
	}

	s2, err := state.Load(path)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if !s2.IsDisabled("x") || !s2.IsDisabled("y") {
		t.Errorf("disabled list not persisted: %v", s2.DisabledPlugins)
	}
}

func TestSaveIsAtomic(t *testing.T) {
	// We can't easily simulate a crash mid-write, but we can verify that
	// after a successful Save, no temp files leak.
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s := &state.State{}
	s.Disable("a")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "state.json" {
			t.Errorf("unexpected leftover file: %s", e.Name())
		}
	}
}

func TestUpdateChecked_CommitsWhenValidatorAccepts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	got, err := state.UpdateChecked(
		path,
		func(s *state.State) { s.Disable("foo") },
		func(s *state.State) error { return nil },
	)
	if err != nil {
		t.Fatalf("UpdateChecked failed: %v", err)
	}
	if !got.IsDisabled("foo") {
		t.Errorf("foo should be disabled in returned state")
	}
	loaded, err := state.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.IsDisabled("foo") {
		t.Errorf("foo should be disabled on disk")
	}
}

func TestUpdateChecked_RejectsWhenValidatorErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if _, err := state.Update(path, func(s *state.State) { s.Disable("baseline") }); err != nil {
		t.Fatal(err)
	}

	_, err := state.UpdateChecked(
		path,
		func(s *state.State) { s.Enable("baseline") },
		func(s *state.State) error { return errors.New("nope") },
	)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("expected validator error, got %v", err)
	}
	loaded, err := state.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.IsDisabled("baseline") {
		t.Errorf("validator rejection should have rolled back; baseline is %v", loaded.DisabledPlugins)
	}
}
