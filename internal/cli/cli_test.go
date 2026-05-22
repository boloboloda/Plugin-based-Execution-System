package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1scream/pbes-go/internal/depgraph"
	"github.com/1scream/pbes-go/internal/registry"
	"github.com/1scream/pbes-go/pkg/pluginapi"
)

func TestParseDataArgsRejectsExtraPositionalArgs(t *testing.T) {
	_, err := parseDataArgs([]string{"--data", `{"name":"Ada"}`, "trailing"})
	if err == nil {
		t.Fatal("expected error for extra positional argument, got nil")
	}
	if !strings.Contains(err.Error(), "unexpected argument") {
		t.Fatalf("expected unexpected-argument error, got %v", err)
	}
}

func TestRunRejectsExtraArgsForFixedArityCommands(t *testing.T) {
	pluginDir := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "state.json")

	tests := []struct {
		name string
		args []string
	}{
		{name: "list", args: []string{"list", "extra"}},
		{name: "info", args: []string{"info", "hello", "extra"}},
		{name: "enable", args: []string{"enable", "hello", "extra"}},
		{name: "disable", args: []string{"disable", "hello", "extra"}},
		{name: "reload", args: []string{"reload", "extra"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := []string{"--plugin-dir", pluginDir, "--state-file", statePath}
			args = append(args, tt.args...)
			if code := Run(args); code != 2 {
				t.Fatalf("expected usage exit code 2, got %d", code)
			}
		})
	}
}

func TestInfoIncludesDependencyErrors(t *testing.T) {
	got := buildInfoPayload(registry.Entry{
		Name:        "needs-ghost",
		Version:     "1.0.0",
		State:       registry.StateUnsatisfied,
		Description: "test",
		BinaryPath:  "/x/needs-ghost",
		Dependencies: []pluginapi.Dependency{
			{Name: "ghost", Version: ">=1.0.0"},
		},
		DependencyErrors: []depgraph.ResolveError{
			{Plugin: "needs-ghost", Kind: depgraph.ErrKindMissing, Detail: "ghost not found"},
		},
	})

	if got["state"] != "UNSATISFIED" {
		t.Errorf("state field: %v", got["state"])
	}
	deps, ok := got["dependencies"].([]map[string]any)
	if !ok || len(deps) != 1 || deps[0]["name"] != "ghost" {
		t.Errorf("dependencies field: %v", got["dependencies"])
	}
	errs, ok := got["dependency_errors"].([]map[string]any)
	if !ok || len(errs) != 1 || errs[0]["kind"] != "Missing" {
		t.Errorf("dependency_errors field: %v", got["dependency_errors"])
	}
}

func TestListIncludesDependencyErrors(t *testing.T) {
	pluginDir := t.TempDir()
	binary := filepath.Join(pluginDir, "needs-ghost")
	script := `#!/bin/sh
req=$(cat)
case "$req" in
*"meta"*)
  printf '{"ok":true,"result":{"name":"needs-ghost","version":"1.0.0","description":"test","dependencies":[{"name":"ghost","version":">=1.0.0"}]}}\n'
  ;;
*)
  printf '{"ok":true,"result":{}}\n'
  ;;
esac
`
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(pluginDir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := cmdList(reg, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("cmdList code = %d, stderr=%q", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "dependency errors:") {
		t.Fatalf("expected dependency errors section, got:\n%s", out)
	}
	if !strings.Contains(out, "needs-ghost: Missing:") || !strings.Contains(out, "ghost") {
		t.Fatalf("expected dependency detail, got:\n%s", out)
	}
}
