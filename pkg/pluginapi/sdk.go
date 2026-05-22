package pluginapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// Meta describes a plugin to the host. Returned via Action == "meta".
type Meta struct {
	Name         string       `json:"name"`
	Version      string       `json:"version"`
	Description  string       `json:"description"`
	Dependencies []Dependency `json:"dependencies,omitempty"`
}

// Dependency is a declared plugin-to-plugin dependency. Version is a semver
// constraint string; an empty string means any version.
type Dependency struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// RunFunc is the business logic a plugin provides. Returning a non-nil error
// becomes a {"ok":false, ...} Response. Wrap errors with BusinessError to
// surface a custom error_type to the host (and the operator).
type RunFunc func(data map[string]any) (map[string]any, error)

// BusinessError lets plugin code attach a typed category to a returned error.
type BusinessError struct {
	Type    string
	Message string
}

func (e *BusinessError) Error() string { return e.Message }

// Serve reads exactly one Request from os.Stdin, dispatches it, and writes
// exactly one Response to os.Stdout. Plugin authors implement main() as a
// single call to Serve and nothing else.
//
// Serve never calls os.Exit; returning from main() exits 0. A panic inside
// RunFunc propagates out of Serve naturally — Go's default panic behavior
// will write a stack trace to stderr and exit non-zero, which the host
// classifies as ProcessExitError.
func Serve(meta Meta, run RunFunc) {
	serve(os.Stdin, os.Stdout, meta, run)
}

// serve is the testable inner implementation of Serve.
func serve(in io.Reader, out io.Writer, meta Meta, run RunFunc) {
	var req Request
	if err := json.NewDecoder(in).Decode(&req); err != nil {
		writeResponse(out, Response{
			Ok:        false,
			ErrorType: "ProtocolError",
			Error:     fmt.Sprintf("invalid request JSON: %v", err),
		})
		return
	}

	switch req.Action {
	case ActionMeta:
		result := map[string]any{
			"name":        meta.Name,
			"version":     meta.Version,
			"description": meta.Description,
		}
		if len(meta.Dependencies) > 0 {
			deps := make([]map[string]any, len(meta.Dependencies))
			for i, d := range meta.Dependencies {
				dep := map[string]any{"name": d.Name}
				if d.Version != "" {
					dep["version"] = d.Version
				}
				deps[i] = dep
			}
			result["dependencies"] = deps
		}
		writeResponse(out, Response{
			Ok:     true,
			Result: result,
		})

	case ActionRun:
		result, err := run(req.Data)
		if err != nil {
			errType := "RunError"
			var berr *BusinessError
			if errors.As(err, &berr) {
				errType = berr.Type
			}
			writeResponse(out, Response{
				Ok:        false,
				ErrorType: errType,
				Error:     err.Error(),
			})
			return
		}
		writeResponse(out, Response{Ok: true, Result: result})

	default:
		writeResponse(out, Response{
			Ok:        false,
			ErrorType: "ProtocolError",
			Error:     fmt.Sprintf("unknown action: %q", req.Action),
		})
	}
}

func writeResponse(w io.Writer, r Response) {
	_ = json.NewEncoder(w).Encode(&r)
}
