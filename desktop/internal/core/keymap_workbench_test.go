package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestWorkbenchKeymapMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("keymap/workbench-actions-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name      string
			Request   json.RawMessage
			ErrorCode string
			Expected  WorkbenchKeymap
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			var got WorkbenchKeymap
			err := client.Execute(testContext(t), "keymap.workbenchActions", c.Request, &got)
			if c.ErrorCode != "" {
				if err == nil {
					t.Fatalf("no error, want %s", c.ErrorCode)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var typedReq struct {
				Platform string
				Debug    KeymapDebugState
			}
			if err := json.Unmarshal(c.Request, &typedReq); err != nil {
				t.Fatal(err)
			}
			typedGot, err := client.WorkbenchKeymap(testContext(t), typedReq.Platform, typedReq.Debug)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, typedGot) {
				t.Fatalf("typed WorkbenchKeymap = %#v, raw = %#v", typedGot, got)
			}
			if !reflect.DeepEqual(got.Defaults, c.Expected.Defaults) {
				t.Fatalf("defaults = %#v, want %#v", got.Defaults, c.Expected.Defaults)
			}
			if !reflect.DeepEqual(got.IDEAActions, c.Expected.IDEAActions) {
				t.Fatalf("ideaActions = %#v, want %#v", got.IDEAActions, c.Expected.IDEAActions)
			}
			if !reflect.DeepEqual(got.EnabledDebugActions, c.Expected.EnabledDebugActions) {
				t.Fatalf("enabledDebugActions = %#v, want %#v", got.EnabledDebugActions, c.Expected.EnabledDebugActions)
			}
		})
	}
}
