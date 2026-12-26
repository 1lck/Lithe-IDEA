package plugintrust

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeApprovalRequiresUnchangedLibraryAndDigest(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	program := json.RawMessage(`{"kind":"nativeView","library":"lib/panel.so","sha256":"` + digest + `"}`)
	req := Request{Source: Marketplace, Review: Review{Permissions: []string{"ui.contribute"}, Programs: []json.RawMessage{program}}}
	record := RecordFor("dev.lithe.test.panel", "1.0.0", req)
	library, hash, ok := NativeProgram(record.ApprovedPrograms[0])
	if !ok || library != "lib/panel.so" || hash != digest || !Decide(record, true, req).Reuse {
		t.Fatal("unchanged native approval not preserved")
	}
	for old, replacement := range map[string]string{"panel.so": "other.so", digest: strings.Repeat("ac", 32), "nativeView": "packagedBackend"} {
		changed := json.RawMessage(strings.Replace(string(program), old, replacement, 1))
		req.Review.Programs = []json.RawMessage{changed}
		if Decide(record, true, req).Reuse {
			t.Errorf("reused approval after changing %s", old)
		}
		if _, _, native := NativeProgram(changed); old == "nativeView" && native {
			t.Error("backend treated as a native view")
		}
	}
}
