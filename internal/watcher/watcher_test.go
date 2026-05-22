package watcher_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1scream/pbes-go/internal/watcher"
)

func TestWatcher_DetectsAddedFile(t *testing.T) {
	dir := t.TempDir()
	w, err := watcher.New(dir, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	target := filepath.Join(dir, "newfile")
	if err := os.WriteFile(target, []byte("hello"), 0o755); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-w.Events():
		if ev.Path != target {
			t.Errorf("event path: got %q want %q", ev.Path, target)
		}
		if ev.Op != watcher.OpAdded {
			t.Errorf("op: got %v want ADDED", ev.Op)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("no event received within 500ms")
	}
}

func TestWatcher_DetectsRemovedFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f")
	if err := os.WriteFile(target, []byte("hi"), 0o755); err != nil {
		t.Fatal(err)
	}
	w, err := watcher.New(dir, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	time.Sleep(100 * time.Millisecond)
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case ev := <-w.Events():
			if ev.Path == target && ev.Op == watcher.OpRemoved {
				return
			}
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}
	t.Fatal("REMOVED event for target not seen")
}

func TestWatcher_DetectsModifiedFileBySize(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f")
	if err := os.WriteFile(target, []byte("a"), 0o755); err != nil {
		t.Fatal(err)
	}
	w, err := watcher.New(dir, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(target, []byte("ab"), 0o755); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case ev := <-w.Events():
			if ev.Path == target && ev.Op == watcher.OpModified {
				return
			}
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}
	t.Fatal("MODIFIED event for target not seen")
}

func TestWatcher_CloseStopsLoop(t *testing.T) {
	dir := t.TempDir()
	w, err := watcher.New(dir, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Errorf("Close returned error: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Errorf("second Close returned error: %v", err)
	}
}

func TestWatcher_CloseClosesEvents(t *testing.T) {
	dir := t.TempDir()
	w, err := watcher.New(dir, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-w.Events():
		if ok {
			t.Fatal("events channel should be closed")
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("events channel did not close")
	}
}
