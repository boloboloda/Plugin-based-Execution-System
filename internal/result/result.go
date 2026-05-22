// Package result defines the structured output of an execution. Kept
// separate from runner so callers can serialize / log / pipe results
// without dragging in exec.
package result

type Status string

const (
	StatusOK      Status = "OK"
	StatusError   Status = "ERROR"
	StatusTimeout Status = "TIMEOUT"
	StatusSkipped Status = "SKIPPED"
)

// ExecutionResult is what a single plugin invocation produces.
//
// JSON tags use omitempty so successful results don't carry empty error
// fields and failed results don't carry empty Output. duration_ms is always
// present even on SKIPPED (zero), so dashboards can chart it uniformly.
type ExecutionResult struct {
	PluginName   string         `json:"plugin_name"`
	Status       Status         `json:"status"`
	DurationMS   float64        `json:"duration_ms"`
	Output       map[string]any `json:"output,omitempty"`
	ErrorType    string         `json:"error_type,omitempty"`
	ErrorMessage string         `json:"error_message,omitempty"`
	StderrTail   string         `json:"stderr_tail,omitempty"`
}

// RunSummary aggregates per-plugin results from run-all.
type RunSummary struct {
	Results []ExecutionResult `json:"results"`
}

func (s RunSummary) Total() int { return len(s.Results) }

func (s RunSummary) count(target Status) int {
	n := 0
	for _, r := range s.Results {
		if r.Status == target {
			n++
		}
	}
	return n
}

func (s RunSummary) OkCount() int      { return s.count(StatusOK) }
func (s RunSummary) ErrorCount() int   { return s.count(StatusError) }
func (s RunSummary) TimeoutCount() int { return s.count(StatusTimeout) }
func (s RunSummary) SkippedCount() int { return s.count(StatusSkipped) }
