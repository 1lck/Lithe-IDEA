package plugintrust

import (
	"bytes"
	"encoding/json"
)

// NativeProgram reads only the kind of review entry that can execute inside
// the desktop process. Keep the original JSON for approval comparisons.
func NativeProgram(program json.RawMessage) (library, digest string, native bool) {
	var entry struct {
		Kind    string `json:"kind"`
		Library string `json:"library"`
		SHA256  string `json:"sha256"`
	}
	// Other program shapes are opaque and cannot authorize a library.
	if json.Unmarshal(program, &entry) != nil || entry.Kind != "nativeView" {
		return "", "", false
	}
	return entry.Library, entry.SHA256, true
}

// CompactProgram renders an opaque program declaration without adding line breaks.
func CompactProgram(program json.RawMessage) string {
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, program); err != nil {
		return string(program)
	}
	return buffer.String()
}
