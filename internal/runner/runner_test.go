package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1scream/pbes-go/internal/registry"
	"github.com/1scream/pbes-go/internal/result"
	"github.com/1scream/pbes-go/internal/runner"
	"github.com/1scream/pbes-go/internal/testutil"
)

func newRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	binDir, err := testutil.PluginsBinDir()
	if err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	reg, err := registry.New(binDir, statePath)
	if err != nil {
		t.Fatalf("registry.New: %v", err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatalf("Discover: %v", err)
	}
	return reg
}

func TestRunHelloOk(t *testing.T) {
	r := runner.New(newRegistry(t), time.Second)
	res := r.RunOne(context.Background(), "hello", map[string]any{"name": "tester"}, 2*time.Second)
	if res.Status != result.StatusOK {
		t.Fatalf("expected OK, got %s: %s (%s)", res.Status, res.ErrorMessage, res.StderrTail)
	}
	if msg, _ := res.Output["message"].(string); msg != "hello, tester!" {
		t.Errorf("unexpected output: %v", res.Output)
	}
}

func TestWordCounterOk(t *testing.T) {
	r := runner.New(newRegistry(t), time.Second)
	res := r.RunOne(context.Background(), "word-counter", map[string]any{"text": "a b c\nd e"}, 2*time.Second)
	if res.Status != result.StatusOK {
		t.Fatalf("expected OK, got %s: %s", res.Status, res.ErrorMessage)
	}
	words, _ := res.Output["words"].(float64)
	lines, _ := res.Output["lines"].(float64)
	if int(words) != 5 || int(lines) != 2 {
		t.Errorf("expected 5 words / 2 lines, got %v", res.Output)
	}
}

func TestWordCounterValidationError(t *testing.T) {
	r := runner.New(newRegistry(t), time.Second)
	res := r.RunOne(context.Background(), "word-counter", map[string]any{"text": 123}, 2*time.Second)
	if res.Status != result.StatusError {
		t.Fatalf("expected ERROR, got %s", res.Status)
	}
	if res.ErrorType != "ValidationError" {
		t.Errorf("expected ValidationError, got %s", res.ErrorType)
	}
}

func TestCrashIsIsolatedAsProcessExitError(t *testing.T) {
	r := runner.New(newRegistry(t), time.Second)
	res := r.RunOne(context.Background(), "crash", nil, 2*time.Second)
	if res.Status != result.StatusError {
		t.Fatalf("expected ERROR, got %s", res.Status)
	}
	if res.ErrorType != "ProcessExitError" {
		t.Errorf("expected ProcessExitError, got %s", res.ErrorType)
	}
	if res.StderrTail == "" {
		t.Errorf("expected captured stderr from the panic, got empty")
	}
}

func TestSlowTriggersTimeout(t *testing.T) {
	r := runner.New(newRegistry(t), 500*time.Millisecond)
	res := r.RunOne(context.Background(), "slow", map[string]any{"sleep": 5.0}, 500*time.Millisecond)
	if res.Status != result.StatusTimeout {
		t.Fatalf("expected TIMEOUT, got %s: %s", res.Status, res.ErrorMessage)
	}
	if res.ErrorType != "TimeoutError" {
		t.Errorf("expected TimeoutError, got %s", res.ErrorType)
	}
}

func TestSkippedWhenNotFound(t *testing.T) {
	r := runner.New(newRegistry(t), time.Second)
	res := r.RunOne(context.Background(), "does-not-exist", nil, time.Second)
	if res.Status != result.StatusSkipped {
		t.Errorf("expected SKIPPED, got %s", res.Status)
	}
}

func TestSkippedWhenDisabled(t *testing.T) {
	reg := newRegistry(t)
	if err := reg.Disable("hello"); err != nil {
		t.Fatal(err)
	}
	r := runner.New(reg, time.Second)
	res := r.RunOne(context.Background(), "hello", nil, time.Second)
	if res.Status != result.StatusSkipped {
		t.Errorf("expected SKIPPED, got %s", res.Status)
	}
}

func TestRunOneSkippedWhenUnsatisfiedIncludesDependencyReason(t *testing.T) {
	reg := newRegistry(t)
	if err := reg.Disable("word-counter"); err != nil {
		t.Fatal(err)
	}
	r := runner.New(reg, time.Second)
	res := r.RunOne(context.Background(), "report", nil, time.Second)
	if res.Status != result.StatusSkipped {
		t.Fatalf("expected SKIPPED, got %s", res.Status)
	}
	if !strings.Contains(res.ErrorMessage, "DepDisabled") || !strings.Contains(res.ErrorMessage, "word-counter") {
		t.Fatalf("expected dependency reason, got %q", res.ErrorMessage)
	}
}

func TestRunAllSkippedWhenUnsatisfiedIncludesDependencyReason(t *testing.T) {
	reg := newRegistry(t)
	if err := reg.Disable("word-counter"); err != nil {
		t.Fatal(err)
	}
	r := runner.New(reg, time.Second)
	s := r.RunAll(context.Background(), map[string]any{}, time.Second)
	for _, res := range s.Results {
		if res.PluginName != "report" {
			continue
		}
		if res.Status != result.StatusSkipped {
			t.Fatalf("expected report SKIPPED, got %s", res.Status)
		}
		if !strings.Contains(res.ErrorMessage, "DepDisabled") || !strings.Contains(res.ErrorMessage, "word-counter") {
			t.Fatalf("expected dependency reason, got %q", res.ErrorMessage)
		}
		return
	}
	t.Fatal("report result not found")
}

func TestRunReturnsStartFailureWhenBinaryDisappears(t *testing.T) {
	dir := t.TempDir()
	pluginPath := filepath.Join(dir, "vanishing")
	script := `#!/bin/sh
printf '{"ok":true,"result":{"name":"vanishing","version":"1.0.0","description":"deleted before run"}}\n'
`
	if err := os.WriteFile(pluginPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pluginPath); err != nil {
		t.Fatal(err)
	}

	r := runner.New(reg, time.Second)
	res := r.RunOne(context.Background(), "vanishing", nil, time.Second)
	if res.Status != result.StatusError {
		t.Fatalf("expected ERROR, got %s", res.Status)
	}
	if res.ErrorType != "StartFailure" {
		t.Fatalf("expected StartFailure, got %s", res.ErrorType)
	}
}

func TestRunAllAggregatesMixedOutcomes(t *testing.T) {
	reg := newRegistry(t)
	r := runner.New(reg, 500*time.Millisecond)
	s := r.RunAll(context.Background(), map[string]any{
		"name":  "reviewer",
		"text":  "hello plugin world",
		"sleep": 5.0,
	}, 500*time.Millisecond)

	if want := len(reg.All()); s.Total() != want {
		t.Errorf("expected %d results, got %d", want, s.Total())
	}
	if s.OkCount() < 3 {
		t.Errorf("expected >= 3 OK (hello + word-counter + report), got %d", s.OkCount())
	}
	if s.TimeoutCount() < 1 {
		t.Errorf("expected >= 1 TIMEOUT (slow), got %d", s.TimeoutCount())
	}
	if s.ErrorCount() < 1 {
		t.Errorf("expected >= 1 ERROR (crash), got %d", s.ErrorCount())
	}
}

func TestRunOversizedStdoutReturnsProtocolError(t *testing.T) {
	dir := t.TempDir()
	pluginPath := filepath.Join(dir, "too-loud")
	script := `#!/bin/sh
req=$(cat)
case "$req" in
*"meta"*)
  printf '{"ok":true,"result":{"name":"too-loud","version":"1.0.0","description":"writes an oversized response"}}\n'
  ;;
*)
  printf '{"ok":true,"result":{"payload":"'
  awk 'BEGIN { for (i = 0; i < 2097152; i++) printf "x" }'
  printf '"}}\n'
  ;;
esac
`
	if err := os.WriteFile(pluginPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	reg, err := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}

	r := runner.New(reg, time.Second)
	res := r.RunOne(context.Background(), "too-loud", nil, time.Second)
	if res.Status != result.StatusError {
		t.Fatalf("expected ERROR, got %s", res.Status)
	}
	if res.ErrorType != "ProtocolError" {
		t.Fatalf("expected ProtocolError, got %s", res.ErrorType)
	}
	if !strings.Contains(res.ErrorMessage, "stdout exceeded") {
		t.Fatalf("expected stdout limit error, got %q", res.ErrorMessage)
	}
}
