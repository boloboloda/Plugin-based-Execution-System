package cli

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/1scream/pbes-go/internal/registry"
)

func TestShell_ListAndExit(t *testing.T) {
	statePath := t.TempDir() + "/state.json"
	reg, err := registry.New(t.TempDir(), statePath)
	if err != nil {
		t.Fatal(err)
	}

	in := strings.NewReader("list\nexit\n")
	var stdout, stderr bytes.Buffer

	rc := runShell(reg, globals{
		pluginDir: t.TempDir(),
		timeout:   defaultTimeout(),
		statePath: statePath,
	}, in, &stdout, &stderr, true)

	if rc != 0 {
		t.Errorf("shell exit code = %d, want 0", rc)
	}
	if !strings.Contains(stdout.String(), "(no plugins discovered)") {
		t.Errorf("expected empty-list output, got: %q", stdout.String())
	}
}

func TestShell_UnknownCommandPrintsError(t *testing.T) {
	statePath := t.TempDir() + "/state.json"
	reg, err := registry.New(t.TempDir(), statePath)
	if err != nil {
		t.Fatal(err)
	}
	in := strings.NewReader("frobnicate\nexit\n")
	var stdout, stderr bytes.Buffer
	rc := runShell(reg, globals{
		pluginDir: t.TempDir(),
		timeout:   defaultTimeout(),
		statePath: statePath,
	}, in, &stdout, &stderr, true)
	if rc != 0 {
		t.Errorf("shell exit code = %d, want 0", rc)
	}
	if !strings.Contains(stderr.String(), "unknown command") {
		t.Errorf("expected unknown-command error on stderr, got: %q", stderr.String())
	}
}

func TestShell_InterruptExits(t *testing.T) {
	statePath := t.TempDir() + "/state.json"
	reg, err := registry.New(t.TempDir(), statePath)
	if err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	defer pw.Close()
	interrupts := make(chan os.Signal, 1)
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)

	go func() {
		done <- runShellWithInterrupts(reg, globals{
			pluginDir: t.TempDir(),
			timeout:   defaultTimeout(),
			statePath: statePath,
		}, pr, &stdout, &stderr, true, interrupts)
	}()

	interrupts <- os.Interrupt
	select {
	case rc := <-done:
		if rc != 0 {
			t.Fatalf("shell exit code = %d, want 0", rc)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("shell did not exit after interrupt")
	}
}

func TestShell_PrintsWatcherErrors(t *testing.T) {
	pluginDir := t.TempDir()
	statePath := t.TempDir() + "/state.json"
	reg, err := registry.New(pluginDir, statePath)
	if err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()
	interrupts := make(chan os.Signal, 1)
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	t.Setenv("PBES_RELOAD_POLL_INTERVAL", "20ms")

	go func() {
		done <- runShellWithInterrupts(reg, globals{
			pluginDir: pluginDir,
			timeout:   defaultTimeout(),
			statePath: statePath,
		}, pr, &stdout, &stderr, false, interrupts)
	}()

	time.Sleep(50 * time.Millisecond)
	if err := os.Remove(pluginDir); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	interrupts <- os.Interrupt
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("shell did not exit after interrupt")
	}
	if !strings.Contains(stderr.String(), "[auto] watcher error:") {
		t.Fatalf("expected watcher error on stderr, got %q", stderr.String())
	}
}
