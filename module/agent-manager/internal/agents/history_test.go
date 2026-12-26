package agents

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestAgentHistoryContract(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("agents/session-history-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Archive map[string]any
		Files   struct {
			Request   map[string]any
			Response  json.RawMessage
			WithChild json.RawMessage
		}
		Search []struct{ Request map[string]any }
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	fake := &fakeCore{answers: map[string]string{}}
	client := NewClient(fake)
	check := func(command string, request map[string]any) {
		t.Helper()
		last := len(fake.commands) - 1
		var got map[string]any
		if err := json.Unmarshal([]byte(fake.payloads[last]), &got); err != nil {
			t.Fatal(err)
		}
		if command != fake.commands[last] || !reflect.DeepEqual(got, request) {
			t.Fatalf("%s request %v, want %s %v", fake.commands[last], got, command, request)
		}
	}
	a := fixture.Archive
	if err := client.Archive(ctx, a["agent"].(string), a["sessionID"].(string), true); err != nil {
		t.Fatal(err)
	}
	check("agentSessions.archive", a)
	for _, tc := range fixture.Search {
		raw, err := json.Marshal(tc.Request)
		if err != nil {
			t.Fatal(err)
		}
		var query SearchQuery
		if err := json.Unmarshal(raw, &query); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Search(ctx, query); err != nil {
			t.Fatal(err)
		}
		check("agentSessions.search", tc.Request)
	}
	request := fixture.Files.Request
	for i, raw := range []json.RawMessage{fixture.Files.Response, fixture.Files.WithChild, json.RawMessage(`{"files":[]}`)} {
		fake.answers["agentSessions.files"] = string(raw)
		plan, err := client.Files(ctx, request["agent"].(string), request["sessionID"].(string))
		if err != nil {
			t.Fatal(err)
		}
		check("agentSessions.files", request)
		if plan.Trashable != (i == 0) {
			t.Fatalf("unexpected permission for response %s", raw)
		}
		if i == 0 && (len(plan.Files) != 1 || plan.Files[0].Size == 0 || plan.Files[0].ModifiedMs == 0 || plan.Files[0].Generation == 0 || plan.Files[0].Path == "") {
			t.Fatalf("missing identity: %+v", plan)
		}
	}
}
