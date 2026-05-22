package pluginapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// The SDK is small enough that table-driven tests cover the surface.

func TestServeMetaAction(t *testing.T) {
	in := bytes.NewBufferString(`{"action":"meta"}`)
	out := &bytes.Buffer{}
	serve(in, out, Meta{Name: "hi", Version: "1.0", Description: "test"}, nil)

	var resp Response
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !resp.Ok {
		t.Fatalf("expected ok=true, got %+v", resp)
	}
	if resp.Result["name"] != "hi" || resp.Result["version"] != "1.0" {
		t.Errorf("unexpected meta result: %v", resp.Result)
	}
}

func TestServeMetaIncludesDependencies(t *testing.T) {
	in := bytes.NewBufferString(`{"action":"meta"}`)
	out := &bytes.Buffer{}
	serve(in, out, Meta{
		Name: "report", Version: "1.0.0", Description: "uses word-counter",
		Dependencies: []Dependency{
			{Name: "word-counter", Version: ">=1.0.0"},
		},
	}, nil)

	var resp Response
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Ok {
		t.Fatalf("expected ok, got %+v", resp)
	}
	deps, ok := resp.Result["dependencies"].([]any)
	if !ok || len(deps) != 1 {
		t.Fatalf("expected 1 dep, got %v", resp.Result["dependencies"])
	}
	dep := deps[0].(map[string]any)
	if dep["name"] != "word-counter" || dep["version"] != ">=1.0.0" {
		t.Errorf("unexpected dep payload: %v", dep)
	}
}

func TestServeMetaOmitsDependenciesWhenEmpty(t *testing.T) {
	in := bytes.NewBufferString(`{"action":"meta"}`)
	out := &bytes.Buffer{}
	serve(in, out, Meta{Name: "hello", Version: "1.0.0"}, nil)

	var resp Response
	_ = json.Unmarshal(out.Bytes(), &resp)
	if _, hasDeps := resp.Result["dependencies"]; hasDeps {
		t.Errorf("empty dependencies should be omitted from result, got %v", resp.Result)
	}
}

func TestServeRunSuccess(t *testing.T) {
	in := bytes.NewBufferString(`{"action":"run","data":{"x":1}}`)
	out := &bytes.Buffer{}
	run := func(data map[string]any) (map[string]any, error) {
		return map[string]any{"echo": data["x"]}, nil
	}
	serve(in, out, Meta{}, run)

	var resp Response
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Ok {
		t.Fatalf("expected ok=true, got %+v", resp)
	}
}

func TestServeRunBusinessError(t *testing.T) {
	in := bytes.NewBufferString(`{"action":"run","data":{}}`)
	out := &bytes.Buffer{}
	run := func(_ map[string]any) (map[string]any, error) {
		return nil, &BusinessError{Type: "ValidationError", Message: "nope"}
	}
	serve(in, out, Meta{}, run)

	var resp Response
	_ = json.Unmarshal(out.Bytes(), &resp)
	if resp.Ok || resp.ErrorType != "ValidationError" || resp.Error != "nope" {
		t.Errorf("unexpected response: %+v", resp)
	}
}

func TestServeRunPlainError(t *testing.T) {
	in := bytes.NewBufferString(`{"action":"run","data":{}}`)
	out := &bytes.Buffer{}
	run := func(_ map[string]any) (map[string]any, error) {
		return nil, errors.New("boom")
	}
	serve(in, out, Meta{}, run)

	var resp Response
	_ = json.Unmarshal(out.Bytes(), &resp)
	if resp.Ok || resp.ErrorType != "RunError" {
		t.Errorf("expected RunError, got %+v", resp)
	}
}

func TestServeInvalidJSON(t *testing.T) {
	in := bytes.NewBufferString(`{not json`)
	out := &bytes.Buffer{}
	serve(in, out, Meta{}, nil)

	var resp Response
	_ = json.Unmarshal(out.Bytes(), &resp)
	if resp.Ok || resp.ErrorType != "ProtocolError" {
		t.Errorf("expected ProtocolError, got %+v", resp)
	}
}

func TestServeUnknownAction(t *testing.T) {
	in := bytes.NewBufferString(`{"action":"frobnicate"}`)
	out := &bytes.Buffer{}
	serve(in, out, Meta{}, nil)

	var resp Response
	_ = json.Unmarshal(out.Bytes(), &resp)
	if resp.Ok || !strings.Contains(resp.Error, "frobnicate") {
		t.Errorf("expected unknown-action error, got %+v", resp)
	}
}
