package library

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func TestThePromptOffersWhatTheFilesOfAnAgentHave(t *testing.T) {
	offering := declaration("alpha")
	offering["configuration"].(object)["commands"] = object{"roots": []string{"${userHome}/.alpha/commands"}, "extension": "md", "fields": []string{}}
	f := newFakeWith(t, fakePlugin{pluginID, []object{offering}, []string{agents.PermissionConfiguration}},
		fakePlugin{"io.example.denied", []object{declaration("gamma")}, nil})
	f.write(f.path("alpha", "skills", "review", "SKILL.md"), reviewText)
	f.write(f.path("alpha", "commands", "deploy.md"), `{"name":"deploy","description":"Ships it","body":"Ship"}`)
	f.write(f.path("alpha", "config.json"), `{"mcpServers":[
		{"name":"docs","transport":"stdio","command":"docs","origin":"user"},
		{"name":"off","transport":"stdio","command":"off","origin":"user","enabled":false}]}`)

	items, err := f.library.ComposerItems(alpha)
	f.must(err)
	want := []agents.ComposerItem{
		{Kind: "skill", ID: "review", Name: "review", Description: "Reviews code", Source: "library"},
		{Kind: "command", ID: "deploy", Name: "deploy", Description: "Ships it", Source: "library"},
		{Kind: "mcp", ID: "docs", Name: "docs", Source: "library"},
	}
	if !slices.Equal(items, want) {
		t.Fatalf("items = %+v", items)
	}

	// Nothing is read of an agent whose configuration the user did not open.
	items, err = f.library.ComposerItems(denied)
	f.must(err)
	if items != nil {
		t.Fatalf("items = %+v", items)
	}
	_, err = f.library.ComposerItems("io.example.nobody/agent")
	f.refuses(err, "agents.unknownAgent")
}
