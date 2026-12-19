package pluginservice

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

func TestNativeApprovalBindsOwnerPermissionAndLibrary(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	source := NativeSource{PluginID: "dev.lithe.test.panel", View: core.PluginNativeView{Library: "lib/panel.so", SHA256: digest}}
	record := plugintrust.Record{
		PluginID: source.PluginID, Permissions: []string{"ui.contribute"},
		ApprovedPrograms: []json.RawMessage{json.RawMessage(`{"kind":"nativeView","library":"lib/panel.so","sha256":"` + digest + `"}`)},
	}
	if !nativeApproved(record, source) {
		t.Fatal("exact approval rejected")
	}
	other := source
	other.PluginID += ".other"
	changed := source
	changed.View.SHA256 = strings.Repeat("cd", 32)
	moved := source
	moved.View.Library = "lib/other.so"
	for _, candidate := range []NativeSource{other, changed, moved} {
		if nativeApproved(record, candidate) {
			t.Errorf("approval transferred to %+v", candidate)
		}
	}
	record.Permissions = nil
	if nativeApproved(record, source) {
		t.Fatal("accepted without ui.contribute")
	}
}
