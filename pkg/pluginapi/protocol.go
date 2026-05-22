// Package pluginapi defines the on-the-wire JSON contract between the host
// and a plugin process, plus the tiny SDK plugins use to implement it.
//
// Stability note: this package is what plugin authors import, so any
// breaking change here is a public-API break.
package pluginapi

// Action identifies which operation the host is asking the plugin to perform.
const (
	ActionMeta = "meta" // return Meta (name/version/description)
	ActionRun  = "run"  // execute Run with Request.Data
)

// Request is the single JSON object the host writes to a plugin's stdin.
type Request struct {
	Action string         `json:"action"`
	Data   map[string]any `json:"data,omitempty"`
}

// Response is the single JSON object a plugin writes back on stdout.
//
// Convention: a plugin exits with code 0 whenever it produces *any* Response
// — both Ok=true and Ok=false count as "the plugin ran cleanly". A non-zero
// exit, absent stdout, or malformed JSON is treated by the host as a
// system-level failure (panic / crash / protocol violation), not a business
// error.
type Response struct {
	Ok        bool           `json:"ok"`
	Result    map[string]any `json:"result,omitempty"`
	ErrorType string         `json:"error_type,omitempty"`
	Error     string         `json:"error,omitempty"`
}
