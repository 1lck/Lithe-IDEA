package nativeplugin

import (
	"go/build"
	"testing"
)

// Check both halves of the C bridge even on hosts where the rest of the
// desktop (Core and Viva) cannot be built with CGO_ENABLED=0.
func TestTerminalABIBuildSelection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cgo     bool
		tags    []string
		wantCgo bool
	}{
		{"default", true, nil, true},
		{"viva-cgo", true, []string{"capi_cgo"}, true},
		{"terminal-purego", true, []string{"terminal_purego", "capi_cgo"}, false},
		{"purego", true, []string{"purego"}, false},
		{"no-cgo", false, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := build.Default
			ctx.CgoEnabled, ctx.BuildTags = tc.cgo, tc.tags
			for _, file := range []string{"terminal_abi_cgo.go", "terminal_abi_cgo.c", "terminal_abi_purego.go"} {
				got, err := ctx.MatchFile(".", file)
				if err != nil {
					t.Fatal(err)
				}
				if want := tc.wantCgo == (file != "terminal_abi_purego.go"); got != want {
					t.Errorf("%s selected = %t, want %t", file, got, want)
				}
			}
		})
	}
}
