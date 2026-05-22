// Package registry discovers plugin binaries, fetches their metadata, and
// tracks their lifecycle state. The host depends on this package; plugins
// do not.
package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/1scream/pbes-go/internal/depgraph"
	"github.com/1scream/pbes-go/internal/logging"
	"github.com/1scream/pbes-go/internal/state"
	"github.com/1scream/pbes-go/internal/util"
	"github.com/1scream/pbes-go/pkg/pluginapi"
)

// PluginState is the registry-tracked lifecycle state of a single plugin.
//
// We deliberately omit a "LOADED" pre-enable state (which the Python sibling
// project uses) because subprocess plugins have no in-process setup() to
// run — a plugin is either eligible for execution or it isn't.
type PluginState string

const (
	StateEnabled     PluginState = "ENABLED"
	StateDisabled    PluginState = "DISABLED"
	StateError       PluginState = "ERROR"
	StateUnsatisfied PluginState = "UNSATISFIED"
)

// Entry is what the registry tracks per plugin. BinaryPath is what the
// runner execs.
type Entry struct {
	Name             string
	Version          string
	Description      string
	BinaryPath       string
	State            PluginState
	Error            string
	Dependencies     []pluginapi.Dependency
	DependencyErrors []depgraph.ResolveError
	ProbeError       error
	BinarySig        BinarySig
}

// BinarySig is the change signature used by hot reload.
type BinarySig struct {
	Mtime time.Time
	Size  int64
}

const metaProbeTimeout = 5 * time.Second

const (
	metaStdoutMaxBytes  = 64 << 10
	metaStderrTailBytes = 512
)

// Registry is the entry point used by host code. It is safe for concurrent
// use after Discover returns.
type Registry struct {
	log       *logging.Logger
	pluginDir string
	statePath string
	state     *state.State

	mu         sync.RWMutex
	entries    map[string]*Entry
	loadErrors []string
	topoOrder  []string
}

type pathInfo struct {
	Sig      BinarySig
	HadError bool
	Name     string
}

// New constructs a Registry but does not yet scan the plugin directory.
// State is loaded eagerly so that Discover can apply the disable list as
// each plugin appears.
func New(pluginDir, statePath string) (*Registry, error) {
	st, err := state.Load(statePath)
	if err != nil {
		return nil, fmt.Errorf("load state %s: %w", statePath, err)
	}
	return &Registry{
		log:       logging.Get(),
		pluginDir: pluginDir,
		statePath: statePath,
		state:     st,
		entries:   map[string]*Entry{},
	}, nil
}

// Discover scans pluginDir for executable files and probes each with the
// "meta" action. Failures (missing dir, probe error, malformed response)
// are recorded as load errors but never propagate as Go errors — the host
// must keep running.
func (r *Registry) Discover(ctx context.Context) error {
	dirEntries, err := os.ReadDir(r.pluginDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			r.log.Warn("plugin dir not found", "path", r.pluginDir)
			return nil
		}
		return err
	}

	for _, e := range dirEntries {
		name := e.Name()
		if e.IsDir() || name == "" || name[0] == '.' {
			continue
		}
		info, err := e.Info()
		if err != nil {
			r.log.Warn("stat plugin", "name", name, "err", err)
			continue
		}
		if info.Mode()&0o111 == 0 {
			// Not executable; ignore (could be a stray .json, .md, etc.)
			continue
		}
		full := filepath.Join(r.pluginDir, name)
		r.probe(ctx, full)
	}
	r.mu.Lock()
	r.applyEffectiveStateLocked(r.state)
	r.rebuildLoadErrorsLocked()
	r.mu.Unlock()
	return nil
}

// Reload re-scans pluginDir, probes added/changed binaries outside r.mu, then
// merges the new snapshot under a short write lock.
func (r *Registry) Reload(ctx context.Context) error {
	r.mu.RLock()
	snap := make(map[string]pathInfo, len(r.entries))
	for _, e := range r.entries {
		snap[e.BinaryPath] = pathInfo{
			Sig:      e.BinarySig,
			HadError: e.ProbeError != nil,
			Name:     e.Name,
		}
	}
	r.mu.RUnlock()

	newProbes, removedPaths, err := r.scanAndProbeNoLock(ctx, snap)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	latestState, err := state.Load(r.statePath)
	if err != nil {
		return err
	}
	r.state = latestState
	byPath := make(map[string]*Entry, len(r.entries))
	for _, e := range r.entries {
		byPath[e.BinaryPath] = e
	}
	for _, p := range removedPaths {
		if existing, ok := byPath[p]; ok {
			delete(r.entries, existing.Name)
		}
	}
	probePaths := make([]string, 0, len(newProbes))
	for path := range newProbes {
		probePaths = append(probePaths, path)
	}
	sort.Strings(probePaths)
	for _, path := range probePaths {
		probe := newProbes[path]
		if existing, ok := byPath[path]; ok && existing.Name != probe.Name {
			delete(r.entries, existing.Name)
		}
		if existing, ok := r.entries[probe.Name]; ok &&
			existing.BinaryPath != path && existing.State != StateError {
			r.log.Warn("duplicate plugin name, keeping first", "name", probe.Name)
			continue
		}
		r.entries[probe.Name] = probe
	}
	r.applyEffectiveStateLocked(r.state)
	r.rebuildLoadErrorsLocked()
	return nil
}

func (r *Registry) scanAndProbeNoLock(
	ctx context.Context,
	snap map[string]pathInfo,
) (map[string]*Entry, []string, error) {
	dirEntries, err := os.ReadDir(r.pluginDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string]*Entry{}, sortedSnapPaths(snap), nil
		}
		return nil, nil, err
	}
	currentPaths := make(map[string]os.FileInfo, len(dirEntries))
	for _, e := range dirEntries {
		name := e.Name()
		if e.IsDir() || name == "" || name[0] == '.' {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Mode()&0o111 == 0 {
			continue
		}
		currentPaths[filepath.Join(r.pluginDir, name)] = info
	}

	newProbes := make(map[string]*Entry)
	for path, info := range currentPaths {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		sig := BinarySig{Mtime: info.ModTime(), Size: info.Size()}
		prev, existed := snap[path]
		if existed && prev.Sig == sig && !prev.HadError {
			continue
		}
		entry, probeErr := r.probeBinary(ctx, path)
		if probeErr != nil {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			name := filepath.Base(path)
			if existed && prev.Name != "" {
				name = prev.Name
			}
			newProbes[path] = &Entry{
				Name:       name,
				BinaryPath: path,
				State:      StateError,
				Error:      probeErr.Error(),
				ProbeError: probeErr,
				BinarySig:  sig,
			}
			continue
		}
		entry.BinarySig = sig
		newProbes[path] = entry
	}

	var removed []string
	for path := range snap {
		if _, ok := currentPaths[path]; !ok {
			removed = append(removed, path)
		}
	}
	return newProbes, removed, nil
}

func (r *Registry) probeBinary(ctx context.Context, binary string) (*Entry, error) {
	probeCtx, cancel := context.WithTimeout(ctx, metaProbeTimeout)
	defer cancel()

	reqBytes, _ := json.Marshal(pluginapi.Request{Action: pluginapi.ActionMeta})

	cmd := exec.CommandContext(probeCtx, binary)
	cmd.Stdin = bytes.NewReader(reqBytes)
	stdout := util.NewLimitBuffer(metaStdoutMaxBytes)
	stderr := util.NewTailBuffer(metaStderrTailBytes)
	cmd.Stdout, cmd.Stderr = stdout, stderr

	displayName := filepath.Base(binary)

	if err := cmd.Run(); err != nil {
		if err := probeCtx.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("meta probe failed: %w (stderr: %s)", err, stderr.String())
	}

	if stdout.Truncated() {
		return nil, fmt.Errorf("meta stdout exceeded %d bytes", stdout.Limit())
	}

	var resp pluginapi.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		return nil, fmt.Errorf("meta returned invalid JSON: %v", err)
	}
	if !resp.Ok {
		return nil, fmt.Errorf("meta reported error: %s: %s", resp.ErrorType, resp.Error)
	}

	pname, _ := resp.Result["name"].(string)
	if pname == "" {
		pname = displayName
	}
	pver, _ := resp.Result["version"].(string)
	pdesc, _ := resp.Result["description"].(string)
	var deps []pluginapi.Dependency
	if rawDeps, hasDeps := resp.Result["dependencies"]; hasDeps {
		var err error
		deps, err = parseDependencies(rawDeps)
		if err != nil {
			return nil, err
		}
	}
	return &Entry{
		Name:         pname,
		Version:      pver,
		Description:  pdesc,
		BinaryPath:   binary,
		State:        StateEnabled,
		Dependencies: deps,
	}, nil
}

func parseDependencies(raw any) ([]pluginapi.Dependency, error) {
	if raw == nil {
		return nil, fmt.Errorf("meta dependencies must be an array")
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("meta dependencies must be an array")
	}
	deps := make([]pluginapi.Dependency, 0, len(items))
	for i, rawItem := range items {
		m, ok := rawItem.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("meta dependencies[%d] must be an object", i)
		}
		name, ok := m["name"].(string)
		if !ok || name == "" {
			return nil, fmt.Errorf("meta dependencies[%d].name must be a non-empty string", i)
		}
		version := ""
		if rawVersion, exists := m["version"]; exists {
			var ok bool
			version, ok = rawVersion.(string)
			if !ok {
				return nil, fmt.Errorf("meta dependencies[%d].version must be a string", i)
			}
		}
		deps = append(deps, pluginapi.Dependency{Name: name, Version: version})
	}
	return deps, nil
}

func sortedSnapPaths(snap map[string]pathInfo) []string {
	paths := make([]string, 0, len(snap))
	for path := range snap {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// probe runs the binary with action=meta to learn name/version/description.
// A probe failure quarantines the entry in ERROR state.
func (r *Registry) probe(ctx context.Context, binary string) {
	entry, err := r.probeBinary(ctx, binary)
	displayName := filepath.Base(binary)
	info, _ := os.Stat(binary)
	var sig BinarySig
	if info != nil {
		sig = BinarySig{Mtime: info.ModTime(), Size: info.Size()}
	}

	if err != nil {
		msg := fmt.Sprintf("meta probe failed for %s: %v", displayName, err)
		r.log.Error(msg)
		r.recordError(displayName, binary, msg)
		return
	}
	entry.BinarySig = sig
	r.mu.Lock()
	if existing, exists := r.entries[entry.Name]; exists && existing.State != StateError {
		r.log.Warn("duplicate plugin name, keeping first", "name", entry.Name)
		r.mu.Unlock()
		return
	}
	r.entries[entry.Name] = entry
	r.mu.Unlock()

	r.log.Debug("registered plugin",
		"name", entry.Name, "version", entry.Version, "state", entry.State, "binary", binary)
}

func (r *Registry) recordError(name, binary, msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	info, _ := os.Stat(binary)
	var sig BinarySig
	if info != nil {
		sig = BinarySig{Mtime: info.ModTime(), Size: info.Size()}
	}
	r.loadErrors = append(r.loadErrors, msg)
	r.entries[name] = &Entry{
		Name:       name,
		BinaryPath: binary,
		State:      StateError,
		Error:      msg,
		ProbeError: errors.New(msg),
		BinarySig:  sig,
	}
}

// Enable flips a plugin to ENABLED and persists the decision.
func (r *Registry) Enable(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	e, ok := r.entries[name]
	if !ok {
		return fmt.Errorf("plugin not found: %s", name)
	}
	if e.ProbeError != nil {
		return fmt.Errorf("plugin %s is in ERROR state: %w", name, e.ProbeError)
	}

	committed, err := state.UpdateChecked(
		r.statePath,
		func(s *state.State) { s.Enable(name) },
		func(s *state.State) error {
			nodes := r.buildNodesLocked(s)
			g := depgraph.Build(nodes)
			if eff := g.Effect[name]; eff != depgraph.EffectEnabled {
				return fmt.Errorf("cannot enable %s: %s", name, formatResolveErrors(g.Errors[name]))
			}
			return nil
		},
	)
	if err != nil {
		return err
	}
	r.state = committed
	r.applyEffectiveStateLocked(r.state)
	return nil
}

// Disable flips a plugin to DISABLED and persists the decision.
func (r *Registry) Disable(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.entries[name]; !ok {
		return fmt.Errorf("plugin not found: %s", name)
	}
	committed, err := state.UpdateChecked(
		r.statePath,
		func(s *state.State) { s.Disable(name) },
		func(s *state.State) error { return nil },
	)
	if err != nil {
		return err
	}
	r.state = committed
	r.applyEffectiveStateLocked(r.state)
	return nil
}

func formatResolveErrors(errs []depgraph.ResolveError) string {
	if len(errs) == 0 {
		return "(no detail)"
	}
	parts := make([]string, len(errs))
	for i, e := range errs {
		parts[i] = e.Kind.String() + ": " + e.Detail
	}
	return strings.Join(parts, "; ")
}

func intentFor(s *state.State, name string) depgraph.Intent {
	if s == nil {
		return depgraph.IntentEnabled
	}
	if s.IsDisabled(name) {
		return depgraph.IntentDisabled
	}
	return depgraph.IntentEnabled
}

func mapEffectToState(e depgraph.EffectiveState) PluginState {
	switch e {
	case depgraph.EffectEnabled:
		return StateEnabled
	case depgraph.EffectDisabled:
		return StateDisabled
	case depgraph.EffectError:
		return StateError
	default:
		return StateUnsatisfied
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (r *Registry) buildNodesLocked(intent *state.State) []depgraph.Node {
	names := make([]string, 0, len(r.entries))
	for name := range r.entries {
		names = append(names, name)
	}
	sort.Strings(names)

	nodes := make([]depgraph.Node, 0, len(names))
	for _, name := range names {
		e := r.entries[name]
		ver, verErr := depgraph.ParseVersion(e.Version)
		deps := make([]depgraph.DepRef, 0, len(e.Dependencies))
		for _, d := range e.Dependencies {
			c, cErr := depgraph.ParseConstraint(d.Version)
			deps = append(deps, depgraph.DepRef{
				Name:               d.Name,
				ConstraintRaw:      d.Version,
				Constraint:         c,
				ConstraintParseErr: cErr,
			})
		}
		nodes = append(nodes, depgraph.Node{
			Name:            e.Name,
			VersionRaw:      e.Version,
			Version:         ver,
			VersionParseErr: verErr,
			Dependencies:    deps,
			Intent:          intentFor(intent, e.Name),
			LoadFailed:      e.ProbeError != nil,
			LoadErrorDetail: errString(e.ProbeError),
		})
	}
	return nodes
}

func (r *Registry) applyEffectiveStateLocked(intent *state.State) {
	nodes := r.buildNodesLocked(intent)
	g := depgraph.Build(nodes)
	for name, eff := range g.Effect {
		e, ok := r.entries[name]
		if !ok {
			continue
		}
		e.State = mapEffectToState(eff)
		e.DependencyErrors = g.Errors[name]
		if len(e.DependencyErrors) > 0 {
			e.Error = e.DependencyErrors[0].Kind.String() + ": " + e.DependencyErrors[0].Detail
		} else if e.ProbeError == nil {
			e.Error = ""
		}
	}
	r.topoOrder = append(r.topoOrder[:0], g.Order...)
}

func (r *Registry) rebuildLoadErrorsLocked() {
	names := make([]string, 0, len(r.entries))
	for name := range r.entries {
		names = append(names, name)
	}
	sort.Strings(names)
	r.loadErrors = r.loadErrors[:0]
	for _, name := range names {
		e := r.entries[name]
		if e.State == StateError && e.Error != "" {
			r.loadErrors = append(r.loadErrors, e.Error)
		}
	}
}

// Get returns a copy-safe snapshot of one entry, or nil.
func (r *Registry) Get(name string) *Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if e, ok := r.entries[name]; ok {
		return cloneEntry(e)
	}
	return nil
}

// All returns entries sorted by name for stable display.
func (r *Registry) All() []*Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Entry, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, cloneEntry(e))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func cloneEntry(e *Entry) *Entry {
	if e == nil {
		return nil
	}
	out := *e
	out.Dependencies = append([]pluginapi.Dependency(nil), e.Dependencies...)
	out.DependencyErrors = append([]depgraph.ResolveError(nil), e.DependencyErrors...)
	return &out
}

// TopoOrder returns enabled plugins in dependency order, followed by all other
// states by name.
func (r *Registry) TopoOrder() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.topoOrder))
	copy(out, r.topoOrder)
	return out
}

// LoadErrors returns the list of probe failures recorded during Discover.
func (r *Registry) LoadErrors() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.loadErrors...)
}
