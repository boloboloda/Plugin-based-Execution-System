// Package runner executes plugin binaries with a per-call timeout and
// classifies the outcome into ExecutionResult. It is the host's isolation
// boundary: any failure mode of a plugin process (panic, hang, OOM,
// malformed output) becomes a structured result, never a host exception.
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/1scream/pbes-go/internal/logging"
	"github.com/1scream/pbes-go/internal/registry"
	"github.com/1scream/pbes-go/internal/result"
	"github.com/1scream/pbes-go/internal/util"
	"github.com/1scream/pbes-go/pkg/pluginapi"
)

const (
	stdoutMaxBytes  = 1 << 20
	stderrTailBytes = 1024
)

type Runner struct {
	log            *logging.Logger
	registry       *registry.Registry
	defaultTimeout time.Duration
}

func New(reg *registry.Registry, defaultTimeout time.Duration) *Runner {
	if defaultTimeout <= 0 {
		defaultTimeout = 5 * time.Second
	}
	return &Runner{
		log:            logging.Get(),
		registry:       reg,
		defaultTimeout: defaultTimeout,
	}
}

// RunOne executes a single named plugin. Unknown / disabled / error-state
// plugins return SKIPPED rather than blowing up.
func (r *Runner) RunOne(ctx context.Context, name string, data map[string]any, timeout time.Duration) result.ExecutionResult {
	entry := r.registry.Get(name)
	if entry == nil {
		return result.ExecutionResult{
			PluginName:   name,
			Status:       result.StatusSkipped,
			ErrorMessage: "plugin not found",
		}
	}
	if entry.State != registry.StateEnabled {
		return result.ExecutionResult{
			PluginName:   name,
			Status:       result.StatusSkipped,
			ErrorMessage: skipMessage(entry),
		}
	}
	return r.execute(ctx, entry, data, r.effectiveTimeout(timeout))
}

// RunAll executes every ENABLED plugin sequentially. Skipped plugins still
// appear in the summary so the caller sees the full inventory.
func (r *Runner) RunAll(ctx context.Context, data map[string]any, timeout time.Duration) result.RunSummary {
	t := r.effectiveTimeout(timeout)
	out := result.RunSummary{}
	for _, name := range r.registry.TopoOrder() {
		entry := r.registry.Get(name)
		if entry == nil {
			continue
		}
		if entry.State != registry.StateEnabled {
			out.Results = append(out.Results, result.ExecutionResult{
				PluginName:   entry.Name,
				Status:       result.StatusSkipped,
				ErrorMessage: skipMessage(entry),
			})
			continue
		}
		out.Results = append(out.Results, r.execute(ctx, entry, data, t))
	}
	return out
}

func skipMessage(entry *registry.Entry) string {
	if entry.Error != "" {
		return fmt.Sprintf("state=%s: %s", entry.State, entry.Error)
	}
	return fmt.Sprintf("state=%s", entry.State)
}

func (r *Runner) effectiveTimeout(t time.Duration) time.Duration {
	if t <= 0 {
		return r.defaultTimeout
	}
	return t
}

// execute is the error-classification core. The decision tree mirrors the
// table in the README under "Runner error classification".
func (r *Runner) execute(parent context.Context, entry *registry.Entry, data map[string]any, timeout time.Duration) result.ExecutionResult {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	reqBytes, err := json.Marshal(pluginapi.Request{
		Action: pluginapi.ActionRun,
		Data:   data,
	})
	if err != nil {
		// Marshaling user-supplied data should never fail in practice; if it
		// does, surface as a protocol error before we even spawn anything.
		return result.ExecutionResult{
			PluginName:   entry.Name,
			Status:       result.StatusError,
			ErrorType:    "ProtocolError",
			ErrorMessage: fmt.Sprintf("marshal request: %v", err),
		}
	}

	cmd := exec.CommandContext(ctx, entry.BinaryPath)
	cmd.Stdin = bytes.NewReader(reqBytes)
	stdout := util.NewLimitBuffer(stdoutMaxBytes)
	stderr := util.NewTailBuffer(stderrTailBytes)
	cmd.Stdout, cmd.Stderr = stdout, stderr

	r.log.Debug("executing plugin",
		"name", entry.Name, "timeout", timeout, "binary", entry.BinaryPath)

	start := time.Now()
	runErr := cmd.Run()
	duration := time.Since(start)
	durationMS := float64(duration) / float64(time.Millisecond)

	// Order of these checks matters: ctx.Err() must come first because a
	// timeout produces a non-nil runErr too, and we want it classified as
	// TIMEOUT not as a generic process error.
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		r.log.Warn("plugin timed out", "name", entry.Name, "timeout", timeout)
		return result.ExecutionResult{
			PluginName:   entry.Name,
			Status:       result.StatusTimeout,
			DurationMS:   durationMS,
			ErrorType:    "TimeoutError",
			ErrorMessage: fmt.Sprintf("exceeded timeout of %s", timeout),
		}
	}

	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			r.log.Error("plugin exited non-zero",
				"name", entry.Name, "exit_code", exitErr.ExitCode())
			return result.ExecutionResult{
				PluginName:   entry.Name,
				Status:       result.StatusError,
				DurationMS:   durationMS,
				ErrorType:    "ProcessExitError",
				ErrorMessage: fmt.Sprintf("plugin exited with code %d", exitErr.ExitCode()),
				StderrTail:   stderr.String(),
			}
		}
		// Failed before the child reported anything — exec.Start path errors
		// (binary missing, permission denied, OS resource limits).
		r.log.Error("plugin failed to start", "name", entry.Name, "err", runErr)
		return result.ExecutionResult{
			PluginName:   entry.Name,
			Status:       result.StatusError,
			DurationMS:   durationMS,
			ErrorType:    "StartFailure",
			ErrorMessage: runErr.Error(),
			StderrTail:   stderr.String(),
		}
	}

	// Child exited cleanly (exit 0). Parse the response envelope.
	if stdout.Truncated() {
		return result.ExecutionResult{
			PluginName:   entry.Name,
			Status:       result.StatusError,
			DurationMS:   durationMS,
			ErrorType:    "ProtocolError",
			ErrorMessage: fmt.Sprintf("stdout exceeded max response size of %d bytes", stdout.Limit()),
			StderrTail:   stderr.String(),
		}
	}

	var env pluginapi.Response
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		r.log.Error("plugin response not valid JSON",
			"name", entry.Name, "err", err)
		return result.ExecutionResult{
			PluginName:   entry.Name,
			Status:       result.StatusError,
			DurationMS:   durationMS,
			ErrorType:    "ProtocolError",
			ErrorMessage: fmt.Sprintf("invalid JSON response: %v", err),
			StderrTail:   stderr.String(),
		}
	}

	if !env.Ok {
		errType := env.ErrorType
		if errType == "" {
			errType = "PluginError"
		}
		return result.ExecutionResult{
			PluginName:   entry.Name,
			Status:       result.StatusError,
			DurationMS:   durationMS,
			ErrorType:    errType,
			ErrorMessage: env.Error,
		}
	}

	return result.ExecutionResult{
		PluginName: entry.Name,
		Status:     result.StatusOK,
		DurationMS: durationMS,
		Output:     env.Result,
	}
}
