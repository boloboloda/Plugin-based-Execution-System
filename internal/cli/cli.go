// Package cli implements the pbes command-line interface. It is the only
// place that reads os.Args, writes to os.Stdout/Stderr, or returns exit
// codes — keeping all I/O concerns concentrated here makes the rest of
// the host library testable.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/1scream/pbes-go/internal/registry"
	"github.com/1scream/pbes-go/internal/result"
	"github.com/1scream/pbes-go/internal/runner"
)

const helpText = `pbes — Plugin-Based Execution System

Usage:
  pbes [global flags] <command> [command args]

Global flags (must precede the command):
  --plugin-dir DIR    plugin binary directory (default: plugins/bin)
  --timeout    DUR    per-plugin execution timeout (default: 5s)
  --state-file PATH   persistent state file (default: .pbes/state.json)

Commands:
  list                       list discovered plugins + their state
  info <name>                print plugin metadata as JSON
  enable <name>              mark plugin ENABLED (persisted)
  disable <name>             mark plugin DISABLED (persisted)
  run <name> [--data J]      execute a single plugin
  run-all [--data J]         execute every ENABLED plugin
  reload                     re-scan plugin dir + recompute effective state
  shell                      interactive REPL with auto-reload

Environment:
  PBES_LOG_LEVEL=DEBUG|INFO|WARN|ERROR    control framework logging
`

type globals struct {
	pluginDir string
	timeout   time.Duration
	statePath string
}

// Run is the package entrypoint. main() calls os.Exit(cli.Run(os.Args[1:])).
func Run(args []string) int {
	g := globals{
		pluginDir: "plugins/bin",
		timeout:   defaultTimeout(),
		statePath: ".pbes/state.json",
	}

	fs := flag.NewFlagSet("pbes", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&g.pluginDir, "plugin-dir", g.pluginDir, "")
	fs.DurationVar(&g.timeout, "timeout", g.timeout, "")
	fs.StringVar(&g.statePath, "state-file", g.statePath, "")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(os.Stdout, helpText)
			return 0
		}
		fmt.Fprintln(os.Stderr, "argument error:", err)
		fmt.Fprint(os.Stderr, helpText)
		return 2
	}

	rest := fs.Args()
	if len(rest) == 0 {
		fmt.Fprint(os.Stdout, helpText)
		return 0
	}

	cmd, cmdArgs := rest[0], rest[1:]

	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(os.Stdout, helpText)
		return 0
	}

	reg, err := newRegistry(g)
	if err != nil {
		fmt.Fprintln(os.Stderr, "init registry:", err)
		return 1
	}

	return dispatch(reg, g, cmd, cmdArgs, os.Stdout, os.Stderr)
}

func dispatch(
	reg *registry.Registry,
	g globals,
	cmd string,
	args []string,
	stdout, stderr io.Writer,
) int {
	switch cmd {
	case "list":
		return cmdList(reg, args, stdout, stderr)
	case "info":
		return cmdInfo(reg, args, stdout, stderr)
	case "enable":
		return cmdEnable(reg, args, stdout, stderr)
	case "disable":
		return cmdDisable(reg, args, stdout, stderr)
	case "run":
		return cmdRun(reg, g, args, stdout, stderr)
	case "run-all":
		return cmdRunAll(reg, g, args, stdout, stderr)
	case "reload":
		return cmdReload(reg, args, stdout, stderr)
	case "shell":
		return runShell(reg, g, os.Stdin, stdout, stderr, false)
	case "help", "":
		fmt.Fprint(stdout, helpText)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command: %q\n\n", cmd)
		fmt.Fprint(stderr, helpText)
		return 2
	}
}

func defaultTimeout() time.Duration { return 5 * time.Second }

func newRegistry(g globals) (*registry.Registry, error) {
	if dir := filepath.Dir(g.statePath); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	reg, err := registry.New(g.pluginDir, g.statePath)
	if err != nil {
		return nil, err
	}
	if err := reg.Discover(context.Background()); err != nil {
		return nil, err
	}
	return reg, nil
}

// ---- commands ---------------------------------------------------------

func cmdList(reg *registry.Registry, args []string, stdout, stderr io.Writer) int {
	if err := requireArgCount(args, 0, "pbes list"); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	entries := reg.All()
	if len(entries) == 0 {
		fmt.Fprintln(stdout, "(no plugins discovered)")
		return 0
	}
	fmt.Fprintf(stdout, "%-20s %-10s %-12s %s\n", "NAME", "VERSION", "STATE", "DESCRIPTION")
	fmt.Fprintln(stdout, strings.Repeat("-", 80))
	for _, e := range entries {
		desc := truncate(strings.ReplaceAll(e.Description, "\n", " "), 40)
		fmt.Fprintf(stdout, "%-20s %-10s %-12s %s\n", e.Name, e.Version, string(e.State), desc)
	}
	if errs := reg.LoadErrors(); len(errs) > 0 {
		fmt.Fprintln(stdout, "\nload errors:")
		for _, x := range errs {
			fmt.Fprintf(stdout, "  - %s\n", x)
		}
	}
	depErrs := entriesWithDependencyErrors(entries)
	if len(depErrs) > 0 {
		fmt.Fprintln(stdout, "\ndependency errors:")
		for _, e := range depErrs {
			for _, er := range e.DependencyErrors {
				fmt.Fprintf(stdout, "  - %s: %s: %s\n", e.Name, er.Kind.String(), er.Detail)
			}
		}
	}
	return 0
}

func entriesWithDependencyErrors(entries []*registry.Entry) []*registry.Entry {
	out := make([]*registry.Entry, 0)
	for _, e := range entries {
		if len(e.DependencyErrors) > 0 {
			out = append(out, e)
		}
	}
	return out
}

func cmdInfo(reg *registry.Registry, args []string, stdout, stderr io.Writer) int {
	if err := requireArgCount(args, 1, "pbes info <name>"); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	e := reg.Get(args[0])
	if e == nil {
		fmt.Fprintf(stderr, "plugin not found: %s\n", args[0])
		return 1
	}
	payload := buildInfoPayload(*e)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
	return 0
}

func buildInfoPayload(e registry.Entry) map[string]any {
	payload := map[string]any{
		"name":        e.Name,
		"version":     e.Version,
		"state":       string(e.State),
		"description": e.Description,
		"binary":      e.BinaryPath,
	}
	if len(e.Dependencies) > 0 {
		deps := make([]map[string]any, len(e.Dependencies))
		for i, d := range e.Dependencies {
			dep := map[string]any{"name": d.Name}
			if d.Version != "" {
				dep["version"] = d.Version
			}
			deps[i] = dep
		}
		payload["dependencies"] = deps
	}
	if len(e.DependencyErrors) > 0 {
		errs := make([]map[string]any, len(e.DependencyErrors))
		for i, er := range e.DependencyErrors {
			errs[i] = map[string]any{
				"kind":   er.Kind.String(),
				"detail": er.Detail,
			}
		}
		payload["dependency_errors"] = errs
	}
	if e.Error != "" {
		payload["error"] = e.Error
	}
	return payload
}

func cmdEnable(reg *registry.Registry, args []string, stdout, stderr io.Writer) int {
	if err := requireArgCount(args, 1, "pbes enable <name>"); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if err := reg.Enable(args[0]); err != nil {
		fmt.Fprintf(stderr, "enable %s: %v\n", args[0], err)
		return 1
	}
	fmt.Fprintf(stdout, "enable %s: ok\n", args[0])
	return 0
}

func cmdDisable(reg *registry.Registry, args []string, stdout, stderr io.Writer) int {
	if err := requireArgCount(args, 1, "pbes disable <name>"); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if err := reg.Disable(args[0]); err != nil {
		fmt.Fprintf(stderr, "disable %s: %v\n", args[0], err)
		return 1
	}
	fmt.Fprintf(stdout, "disable %s: ok\n", args[0])
	return 0
}

func cmdRun(reg *registry.Registry, g globals, args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprintln(stderr, "usage: pbes run <name> [--data JSON | --data-file PATH]")
		return 2
	}
	name := args[0]
	data, err := parseDataArgs(args[1:])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	r := runner.New(reg, g.timeout)
	res := r.RunOne(context.Background(), name, data, g.timeout)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(res)
	if res.Status == result.StatusOK {
		return 0
	}
	return 1
}

func cmdRunAll(reg *registry.Registry, g globals, args []string, stdout, stderr io.Writer) int {
	data, err := parseDataArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	r := runner.New(reg, g.timeout)
	summary := r.RunAll(context.Background(), data, g.timeout)
	printSummary(stdout, summary)
	// run-all returns 0 even when individual plugins fail — partial failure
	// is normal output, not a CLI-level error.
	return 0
}

func cmdReload(reg *registry.Registry, args []string, stdout, stderr io.Writer) int {
	if err := requireArgCount(args, 0, "pbes reload"); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if err := reg.Reload(context.Background()); err != nil {
		fmt.Fprintf(stderr, "reload failed: %v\n", err)
		return 1
	}
	all := reg.All()
	unsat := 0
	for _, e := range all {
		if e.State == registry.StateUnsatisfied {
			unsat++
		}
	}
	fmt.Fprintf(stdout, "reload: ok (%d plugins, %d unsatisfied)\n", len(all), unsat)
	return 0
}

// ---- helpers ----------------------------------------------------------

func requireArgCount(args []string, want int, usage string) error {
	if len(args) == want {
		return nil
	}
	return fmt.Errorf("usage: %s", usage)
}

func parseDataArgs(args []string) (map[string]any, error) {
	fs := flag.NewFlagSet("data", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataStr := fs.String("data", "{}", "")
	dataFile := fs.String("data-file", "", "")
	if err := fs.Parse(args); err != nil {
		return nil, fmt.Errorf("parse data flags: %w", err)
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument: %s", fs.Arg(0))
	}

	var raw []byte
	if *dataFile != "" {
		b, err := os.ReadFile(*dataFile)
		if err != nil {
			return nil, fmt.Errorf("read --data-file: %w", err)
		}
		raw = b
	} else {
		raw = []byte(*dataStr)
	}

	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("--data / --data-file must be a JSON object: %w", err)
	}
	return out, nil
}

func printSummary(stdout io.Writer, s result.RunSummary) {
	fmt.Fprintf(stdout, "%-20s %-8s %10s  %s\n", "PLUGIN", "STATUS", "DURATION", "DETAIL")
	fmt.Fprintln(stdout, strings.Repeat("-", 80))
	for _, r := range s.Results {
		var detail string
		switch r.Status {
		case result.StatusOK:
			b, _ := json.Marshal(r.Output)
			detail = string(b)
		case result.StatusSkipped:
			detail = r.ErrorMessage
		default:
			detail = fmt.Sprintf("%s: %s", r.ErrorType, r.ErrorMessage)
		}
		fmt.Fprintf(stdout, "%-20s %-8s %8.1fms  %s\n",
			r.PluginName, string(r.Status), r.DurationMS, truncate(detail, 40))
	}
	fmt.Fprintln(stdout)
	fmt.Fprintf(stdout, "total=%d  ok=%d  error=%d  timeout=%d  skipped=%d\n",
		s.Total(), s.OkCount(), s.ErrorCount(), s.TimeoutCount(), s.SkippedCount())
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	if n <= 3 {
		return s[:n]
	}
	return s[:n-3] + "..."
}
