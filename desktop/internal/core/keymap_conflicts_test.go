package core

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"runtime"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestAnalyzeKeymapConflictsMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("keymap/binding-conflicts-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                         `json:"name"`
			Platform string                         `json:"platform"`
			Layers   []KeymapBindingLayer           `json:"layers"`
			Expected KeymapAnalyzeConflictsResponse `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("binding-conflicts-v1.json has no cases")
	}
	client := NewClient()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.AnalyzeKeymapConflicts(testContext(t), KeymapAnalyzeConflictsRequest{
				Platform: tc.Platform,
				Layers:   tc.Layers,
			})
			if err != nil {
				t.Fatalf("AnalyzeKeymapConflicts error = %v", err)
			}
			if !reflect.DeepEqual(got, tc.Expected) {
				t.Fatalf("got %#v, want %#v", got, tc.Expected)
			}
		})
	}
}

func TestAnalyzeKeymapConflictsMouseButtonsAndNormalization(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	got, err := client.AnalyzeKeymapConflicts(ctx, KeymapAnalyzeConflictsRequest{
		Platform: "macos",
		Layers: []KeymapBindingLayer{{
			Entries: []KeymapBindingEntry{
				{Command: "nav.back", Key: "ctrl+mouse_back"},
				{Command: "alt.back", Key: "ctrl+mouse_back"},
				{Command: "nav.forward", Key: "shift+mouse_forward"},
				{Command: "nav.middle", Key: "alt+meta+mouse_middle"},
				{Command: "other.middle", Key: "ctrl+mouse_middle"},
				{Command: "editor.submit", Key: "meta+return"},
				{Command: "other.submit", Key: "meta+enter"},
				{Command: "editor.space", Key: "ctrl+space"},
				{Command: "other.space", Key: "ctrl+space"},
			},
		}},
	})
	if err != nil {
		t.Fatalf("AnalyzeKeymapConflicts error = %v", err)
	}
	if len(got.Invalid) != 0 {
		t.Fatalf("unexpected invalid bindings: %#v", got.Invalid)
	}
	want := []KeymapBindingConflict{
		{Key: "ctrl+mouse_back", When: nil, Commands: []string{"alt.back", "nav.back"}},
		{Key: "ctrl+space", When: nil, Commands: []string{"editor.space", "other.space"}},
		{Key: "meta+enter", When: nil, Commands: []string{"editor.submit", "other.submit"}},
	}
	if !reflect.DeepEqual(got.Conflicts, want) {
		t.Fatalf("conflicts = %#v, want %#v", got.Conflicts, want)
	}
}

func TestAnalyzeKeymapConflictsNilLayersAndInvalidPlatform(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	wantPlatform := "windows"
	if runtime.GOOS == "darwin" {
		wantPlatform = "macos"
	}
	if got := KeymapBindingPlatform(); got != wantPlatform {
		t.Fatalf("KeymapBindingPlatform() = %q, want %q", got, wantPlatform)
	}

	got, err := client.AnalyzeKeymapConflicts(ctx, KeymapAnalyzeConflictsRequest{
		Platform: wantPlatform,
		Layers:   nil,
	})
	if err != nil {
		t.Fatalf("nil layers error = %v", err)
	}
	if len(got.Conflicts) != 0 || len(got.Invalid) != 0 {
		t.Fatalf("nil layers = %#v, want empty", got)
	}

	for _, bad := range []string{"", "linux"} {
		_, err := client.AnalyzeKeymapConflicts(ctx, KeymapAnalyzeConflictsRequest{
			Platform: bad,
			Layers:   []KeymapBindingLayer{},
		})
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("platform %q error = %v, want %s", bad, err, CodeInvalidRequest)
		}
	}
}
