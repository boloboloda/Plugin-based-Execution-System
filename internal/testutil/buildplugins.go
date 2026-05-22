// Package testutil holds helpers shared across test packages. It lives
// under internal/ so nothing outside this module can import it. The helpers
// here are only invoked from *_test.go files; Go's linker will drop them
// from production binaries via dead-code elimination.
package testutil

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

var (
	buildOnce sync.Once
	buildErr  error
	binDir    string
)

// EnsurePluginsBuilt compiles every plugin under <project>/plugins/*/ into a
// per-test-process temp directory. Keeping tests away from plugins/bin avoids
// cross-package races where one test process executes a binary while another
// is rebuilding it.
func EnsurePluginsBuilt() error {
	buildOnce.Do(func() {
		root := ProjectRoot()
		if root == "" {
			buildErr = fmt.Errorf("cannot locate project root (go.mod)")
			return
		}
		pluginsDir := filepath.Join(root, "plugins")
		binDir, buildErr = os.MkdirTemp("", "pbes-go-plugins-*")
		if buildErr != nil {
			return
		}
		entries, err := os.ReadDir(pluginsDir)
		if err != nil {
			buildErr = err
			return
		}
		for _, e := range entries {
			if !e.IsDir() || e.Name() == "bin" {
				continue
			}
			src := filepath.Join(pluginsDir, e.Name())
			out := filepath.Join(binDir, e.Name())
			cmd := exec.Command("go", "build", "-o", out, ".")
			cmd.Dir = src
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				buildErr = fmt.Errorf("build %s: %w", e.Name(), err)
				return
			}
		}
	})
	return buildErr
}

// PluginsBinDir returns the temp directory populated by EnsurePluginsBuilt.
func PluginsBinDir() (string, error) {
	if err := EnsurePluginsBuilt(); err != nil {
		return "", err
	}
	return binDir, nil
}

// ProjectRoot walks upward from this source file until it finds go.mod.
func ProjectRoot() string {
	_, file, _, _ := runtime.Caller(0)
	d := filepath.Dir(file)
	for d != "/" && d != "." {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		d = filepath.Dir(d)
	}
	return ""
}
