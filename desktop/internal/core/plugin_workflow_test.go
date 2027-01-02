package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestWorkspaceWorkflowFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/workspace-queries.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Request, Result map[string]any }
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("empty workspace fixtures")
	}
	client := NewClient()
	for _, example := range cases {
		var result map[string]any
		if err := client.PluginWorkflow(t.Context(), example.Request, &result); err != nil {
			t.Fatalf("%v: %v", example.Request["operation"], err)
		}
		if !reflect.DeepEqual(result, example.Result) {
			t.Errorf("%v: got %v, want %v", example.Request["operation"], result, example.Result)
		}
	}
}
