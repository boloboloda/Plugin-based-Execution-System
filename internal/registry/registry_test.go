package registry_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/1scream/pbes-go/internal/registry"
	"github.com/1scream/pbes-go/internal/state"
	"github.com/1scream/pbes-go/internal/testutil"
)

func TestDiscoverFindsAllPlugins(t *testing.T) {
	binDir, err := testutil.PluginsBinDir()
	if err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	reg, err := registry.New(binDir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}

	want := map[string]bool{"hello": false, "word-counter": false, "slow": false, "crash": false, "report": false}
	for _, e := range reg.All() {
		if _, ok := want[e.Name]; ok {
			want[e.Name] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("missing plugin: %s", name)
		}
	}
}

func TestDisablePersistsAcrossRegistryInstances(t *testing.T) {
	binDir, err := testutil.PluginsBinDir()
	if err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")

	reg1, _ := registry.New(binDir, statePath)
	if err := reg1.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := reg1.Disable("hello"); err != nil {
		t.Fatal(err)
	}

	// Independent registry instance reading the same state file should see
	// hello as DISABLED.
	reg2, _ := registry.New(binDir, statePath)
	if err := reg2.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := reg2.Get("hello")
	if e == nil {
		t.Fatal("hello not discovered on second registry")
	}
	if e.State != registry.StateDisabled {
		t.Errorf("expected hello DISABLED after restart, got %s", e.State)
	}
}

func TestDisableMergesWithLatestStateOnDisk(t *testing.T) {
	binDir, err := testutil.PluginsBinDir()
	if err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")

	reg1, err := registry.New(binDir, statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg1.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	reg2, err := registry.New(binDir, statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg2.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}

	if err := reg1.Disable("hello"); err != nil {
		t.Fatal(err)
	}
	if err := reg2.Disable("word-counter"); err != nil {
		t.Fatal(err)
	}

	reg3, err := registry.New(binDir, statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg3.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg3.Get("hello"); got == nil || got.State != registry.StateDisabled {
		t.Fatalf("expected hello to remain disabled after stale writer, got %+v", got)
	}
	if got := reg3.Get("word-counter"); got == nil || got.State != registry.StateDisabled {
		t.Fatalf("expected word-counter disabled, got %+v", got)
	}
}

func TestEnableUnknownPluginReturnsError(t *testing.T) {
	binDir, err := testutil.PluginsBinDir()
	if err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	reg, _ := registry.New(binDir, filepath.Join(t.TempDir(), "state.json"))
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := reg.Enable("does-not-exist"); err == nil {
		t.Errorf("expected error for unknown plugin, got nil")
	}
}

func TestBrokenBinaryIsQuarantined(t *testing.T) {
	dir := t.TempDir()
	// A shell script that always exits 1 — looks like a "broken" plugin.
	bad := filepath.Join(dir, "bad")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	reg, _ := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := reg.Get("bad")
	if e == nil {
		t.Fatal("expected ERROR entry for bad binary")
	}
	if e.State != registry.StateError {
		t.Errorf("expected ERROR state, got %s", e.State)
	}
	if len(reg.LoadErrors()) == 0 {
		t.Errorf("expected load errors recorded")
	}
}

func TestApplyEffectiveState_MarksUnsatisfiedDep(t *testing.T) {
	if err := testutil.EnsurePluginsBuilt(); err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	tmpBin := t.TempDir()
	if err := buildSyntheticDependentPlugin(t, tmpBin, "needs-ghost", "ghost"); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(tmpBin, statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := reg.Get("needs-ghost")
	if e == nil {
		t.Fatal("needs-ghost not discovered")
	}
	if e.State != registry.StateUnsatisfied {
		t.Errorf("expected UNSATISFIED, got %s (err=%s)", e.State, e.Error)
	}
}

func TestEnable_RejectsWhenDepsUnsatisfied(t *testing.T) {
	if err := testutil.EnsurePluginsBuilt(); err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	tmpBin := t.TempDir()
	if err := buildSyntheticDependentPlugin(t, tmpBin, "needs-ghost", "ghost"); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	reg, err := registry.New(tmpBin, statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := reg.Disable("needs-ghost"); err != nil {
		t.Fatal(err)
	}
	err = reg.Enable("needs-ghost")
	if err == nil {
		t.Errorf("expected error rejecting enable, got nil")
	}
	e := reg.Get("needs-ghost")
	if e == nil || e.State != registry.StateDisabled {
		t.Errorf("expected DISABLED after refused enable, got %v", e)
	}
}

func TestReload_AddsAndRemovesByPath(t *testing.T) {
	binDir, err := testutil.PluginsBinDir()
	if err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	tmpBin := t.TempDir()
	src := filepath.Join(binDir, "hello")
	dst := filepath.Join(tmpBin, "hello")
	in, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, in, 0o755); err != nil {
		t.Fatal(err)
	}

	statePath := filepath.Join(t.TempDir(), "state.json")
	reg, err := registry.New(tmpBin, statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reg.Get("hello") == nil {
		t.Fatal("hello not discovered initially")
	}

	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reg.Get("hello") != nil {
		t.Errorf("hello should have been removed from registry after Reload")
	}

	if err := os.WriteFile(dst, in, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reg.Get("hello") == nil {
		t.Errorf("hello should be back after restore + Reload")
	}
}

func TestReloadProbeFailurePreservesExistingMetaName(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "binary-name")
	if err := writeMetaScript(binary, "meta-name", nil); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg.Get("meta-name"); got == nil || got.State != registry.StateEnabled {
		t.Fatalf("meta-name should be discovered, got %+v", got)
	}

	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := reg.Get("meta-name")
	if got == nil {
		t.Fatal("reload probe failure should preserve previous meta name")
	}
	if got.State != registry.StateError {
		t.Fatalf("meta-name should become ERROR, got %+v", got)
	}
	if basenameEntry := reg.Get("binary-name"); basenameEntry != nil {
		t.Fatalf("reload should not create basename entry for existing path: %+v", basenameEntry)
	}
}

func TestReloadRefreshesStateFromDisk(t *testing.T) {
	binDir, err := testutil.PluginsBinDir()
	if err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	reg, err := registry.New(binDir, statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg.Get("report"); got == nil || got.State != registry.StateEnabled {
		t.Fatalf("report should start enabled, got %+v", got)
	}

	if _, err := state.Update(statePath, func(s *state.State) { s.Disable("word-counter") }); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg.Get("word-counter"); got == nil || got.State != registry.StateDisabled {
		t.Fatalf("reload should pick up external disable, got %+v", got)
	}
	if got := reg.Get("report"); got == nil || got.State != registry.StateUnsatisfied {
		t.Fatalf("report should cascade to UNSATISFIED after reload, got %+v", got)
	}
}

func TestReloadCanceledContextDoesNotPoisonEntry(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "plugin")
	if err := writeMetaScript(binary, "plugin", nil); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg.Get("plugin"); got == nil || got.State != registry.StateEnabled {
		t.Fatalf("plugin should start enabled, got %+v", got)
	}

	if err := writeMetaScript(binary, "plugin", []string{"sleep 1"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = reg.Reload(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if got := reg.Get("plugin"); got == nil || got.State != registry.StateEnabled {
		t.Fatalf("canceled reload should leave existing entry untouched, got %+v", got)
	}
}

func TestEntrySnapshotsDeepCopySlices(t *testing.T) {
	if err := testutil.EnsurePluginsBuilt(); err != nil {
		t.Fatalf("build plugins: %v", err)
	}
	tmpBin := t.TempDir()
	if err := buildSyntheticDependentPlugin(t, tmpBin, "needs-ghost", "ghost"); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(tmpBin, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}

	got := reg.Get("needs-ghost")
	if got == nil {
		t.Fatal("needs-ghost not discovered")
	}
	if len(got.Dependencies) == 0 || len(got.DependencyErrors) == 0 {
		t.Fatalf("test fixture should expose dependency slices, got %+v", got)
	}
	got.Dependencies[0].Name = "mutated-dep"
	got.DependencyErrors[0].Detail = "mutated-error"

	again := reg.Get("needs-ghost")
	if again.Dependencies[0].Name == "mutated-dep" {
		t.Fatalf("Get leaked Dependencies backing array")
	}
	if again.DependencyErrors[0].Detail == "mutated-error" {
		t.Fatalf("Get leaked DependencyErrors backing array")
	}

	all := reg.All()
	if len(all) != 1 {
		t.Fatalf("expected one entry, got %d", len(all))
	}
	all[0].Dependencies[0].Name = "mutated-from-all"
	all[0].DependencyErrors[0].Detail = "mutated-from-all"

	final := reg.Get("needs-ghost")
	if final.Dependencies[0].Name == "mutated-from-all" {
		t.Fatalf("All leaked Dependencies backing array")
	}
	if final.DependencyErrors[0].Detail == "mutated-from-all" {
		t.Fatalf("All leaked DependencyErrors backing array")
	}
}

func TestReloadKeepsFirstDuplicatePluginName(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "a-first")
	second := filepath.Join(dir, "b-second")
	if err := writeMetaScript(first, "dupe", nil); err != nil {
		t.Fatal(err)
	}
	if err := writeMetaScript(second, "dupe", nil); err != nil {
		t.Fatal(err)
	}

	reg, err := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg.Get("dupe"); got == nil || got.BinaryPath != first {
		t.Fatalf("Discover should keep first duplicate path, got %+v", got)
	}

	if err := writeMetaScript(second, "dupe", []string{"# changed"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg.Get("dupe"); got == nil || got.BinaryPath != first {
		t.Fatalf("Reload should keep first duplicate path, got %+v", got)
	}
}

func TestDiscoverRejectsMalformedDependencies(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "bad-deps")
	script := `#!/bin/sh
req=$(cat)
case "$req" in
*"meta"*)
  printf '{"ok":true,"result":{"name":"bad-deps","version":"1.0.0","description":"bad","dependencies":{"name":"ghost"}}}\n'
  ;;
*)
  printf '{"ok":true,"result":{}}\n'
  ;;
esac
`
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := reg.Get("bad-deps")
	if got == nil {
		t.Fatal("bad-deps should be present as an ERROR entry")
	}
	if got.State != registry.StateError {
		t.Fatalf("malformed dependencies should put plugin in ERROR, got %+v", got)
	}
	if len(reg.LoadErrors()) == 0 {
		t.Fatal("malformed dependencies should be visible in load errors")
	}
}

func TestReloadRebuildsLoadErrors(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "flaky")
	if err := writeMetaScript(binary, "flaky", nil); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(reg.LoadErrors()) != 0 {
		t.Fatalf("expected no load errors initially, got %v", reg.LoadErrors())
	}

	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg.Get("flaky"); got == nil || got.State != registry.StateError {
		t.Fatalf("flaky should become ERROR after reload, got %+v", got)
	}
	if len(reg.LoadErrors()) == 0 {
		t.Fatal("reload probe failure should appear in load errors")
	}

	if err := writeMetaScript(binary, "flaky", []string{"# fixed"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reg.Get("flaky"); got == nil || got.State != registry.StateEnabled {
		t.Fatalf("flaky should recover after reload, got %+v", got)
	}
	if got := reg.LoadErrors(); len(got) != 0 {
		t.Fatalf("fixed reload should clear load errors, got %v", got)
	}
}

func TestReloadMissingPluginDirRemovesEntries(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "plugin")
	if err := writeMetaScript(binary, "plugin", nil); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reg.Get("plugin") == nil {
		t.Fatal("plugin should be discovered initially")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(context.Background()); err != nil {
		t.Fatalf("missing plugin dir should be treated as empty scan, got %v", err)
	}
	if got := reg.Get("plugin"); got != nil {
		t.Fatalf("plugin should be removed when plugin dir disappears, got %+v", got)
	}
}

func buildSyntheticDependentPlugin(t *testing.T, outDir, name, depName string) error {
	t.Helper()
	src := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(src, 0o755); err != nil {
		return err
	}
	mod := "module synthetic\n\ngo 1.20\n\nrequire github.com/1scream/pbes-go v0.0.0\n\nreplace github.com/1scream/pbes-go => " + testutil.ProjectRoot() + "\n"
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte(mod), 0o644); err != nil {
		return err
	}
	main := `package main

import "github.com/1scream/pbes-go/pkg/pluginapi"

func main() {
	pluginapi.Serve(pluginapi.Meta{
		Name: "` + name + `", Version: "1.0.0", Description: "test",
		Dependencies: []pluginapi.Dependency{{Name: "` + depName + `", Version: ">=1.0.0"}},
	}, func(data map[string]any) (map[string]any, error) {
		return map[string]any{}, nil
	})
}
`
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(main), 0o644); err != nil {
		return err
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(outDir, name), ".")
	cmd.Dir = src
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func writeMetaScript(path, metaName string, beforeMeta []string) error {
	body := "#!/bin/sh\nreq=$(cat)\ncase \"$req\" in\n*\"meta\"*)\n"
	for _, line := range beforeMeta {
		body += line + "\n"
	}
	body += "printf '{\"ok\":true,\"result\":{\"name\":\"" + metaName + "\",\"version\":\"1.0.0\",\"description\":\"test\"}}\\n'\n"
	body += ";;\n*)\nprintf '{\"ok\":true,\"result\":{}}\\n'\n;;\nesac\n"
	return os.WriteFile(path, []byte(body), 0o755)
}
