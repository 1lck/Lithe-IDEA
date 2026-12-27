package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func testdata(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err == nil {
		err = json.Unmarshal(data, into)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// sharing is a library whose text goes to every agent that follows it.
func sharing(text string, follow ...string) func(*agents.Library) {
	return func(library *agents.Library) {
		library.Instructions = agents.LibraryInstructions{Sets: []agents.InstructionSet{{ID: "shared", Name: "Shared", Text: text, On: true}},
			Agents: map[string]agents.AgentInstructions{}}
		for _, agent := range follow {
			library.Instructions.Agents[agent] = agents.AgentInstructions{Enabled: true}
		}
	}
}

func TestTheBlockGoesWhereTheLayoutsSay(t *testing.T) {
	var layouts []struct {
		Name, File, Text, Expected string
		KeepOwn                    *bool
	}
	testdata(t, "instructions.json", &layouts)
	for _, each := range layouts {
		var library agents.Library
		sharing(each.Text)(&library)
		wanted, keep := block(&library, alpha), each.KeepOwn == nil || *each.KeepOwn
		if got := rewrite(each.File, wanted, keep); got != each.Expected {
			t.Errorf("%s: got %q, want %q", each.Name, got, each.Expected)
		}
		if again := rewrite(each.Expected, wanted, true); again != each.Expected {
			t.Errorf("%s: written again it is %q", each.Name, again)
		}
	}
}

func TestSetsGoToTheAgentsTheyName(t *testing.T) {
	library := agents.Library{Instructions: agents.LibraryInstructions{
		Sets: []agents.InstructionSet{
			{ID: "all", Text: "For all \n\n", On: true}, {ID: "off", Text: "Off"},
			{ID: "beta", Text: "For beta", On: true, Agents: []string{beta}}, {ID: "blank", Text: " \n", On: true},
		},
		Agents: map[string]agents.AgentInstructions{alpha: {Extra: "\n Extra \n"}},
	}}
	if got := block(&library, alpha); got != "For all\n\nExtra\n" {
		t.Errorf("alpha gets %q", got)
	}
	if got := block(&library, beta); got != "For all\n\nFor beta\n" {
		t.Errorf("beta gets %q", got)
	}
	if got := block(&agents.Library{}, beta); got != "" {
		t.Errorf("an empty library gives %q", got)
	}
}

func TestASaveBringsTheBlocksUpToDate(t *testing.T) {
	f := newFake(t)
	path := f.path("alpha", "RULES.md")
	f.write(path, "Mine\n")
	saved := f.save(sharing("One", alpha, denied))
	if want := []agents.InstructionSync{{Agent: alpha, Result: agents.SyncWritten}, {Agent: denied, Result: agents.SyncSkipped, Reason: "agentLibrary.notGranted"}}; !reflect.DeepEqual(saved.Instructions, want) {
		t.Fatalf("synced = %+v", saved.Instructions)
	}
	held := f.read(path)
	if !strings.HasPrefix(held, "Mine\n\n"+blockBegin+"\nOne\n") || exists(f.path("beta", "RULES.md")) {
		t.Fatalf("alpha has %q", held)
	}
	file := func() agents.AgentInstructionsFile { return *entryOf(f.see(agents.LibraryQuery{}), alpha).Instructions }
	if got := file(); got.State != agents.InstructionsCurrent || got.OwnLines != 1 {
		t.Fatalf("file = %+v", got)
	}

	// The user changes the block: only a replace goes over it.
	f.write(path, strings.Replace(held, "One", "One and more", 1))
	if saved = f.save(sharing("Two", alpha)); saved.Instructions[0].Reason != reasonOtherInstructions || saved.Instructions[0].Result != agents.SyncSkipped {
		t.Fatalf("synced = %+v", saved.Instructions)
	}
	if got := file(); got.State != agents.InstructionsEdited {
		t.Fatalf("file = %+v", got)
	}
	f.apply(alpha, agents.LibraryChange{Category: "instructions", Op: "write", Replace: true}, true)
	if held = f.read(path); !strings.Contains(held, "\nTwo\n") || strings.Contains(held, "One") {
		t.Fatalf("alpha has %q", held)
	}
	f.refusesChange(beta, agents.LibraryChange{Category: "instructions", Op: "write"}, reasonInstructionsOff)

	restored, err := f.client.RestoreConfiguration(t.Context(), alpha, agents.RestoreOptions{})
	f.must(err)
	if !restored.Unfollowed || f.read(path) != "Mine\n" || f.see(agents.LibraryQuery{}).Library.Instructions.Agents[alpha].Enabled {
		t.Fatalf("restored = %+v", restored)
	}
}

func TestAFileThatIsNoTextIsLeftAlone(t *testing.T) {
	f := newFake(t)
	f.write(f.path("alpha", "RULES.md"), "\xff")
	f.write(f.path("beta", "RULES.md"), strings.Repeat("a", maxInstructionsFile+1))
	for _, did := range f.save(sharing("One", alpha, beta)).Instructions {
		if did.Result != agents.SyncFailed {
			t.Errorf("synced = %+v", did)
		}
	}
	view := f.see(agents.LibraryQuery{})
	if one, other := entryOf(view, alpha).Instructions.State, entryOf(view, beta).Instructions.State; one != agents.InstructionsUnreadable || other != agents.InstructionsTooLarge {
		t.Errorf("states = %s, %s", one, other)
	}
}

func TestTheTextOfTheUserCanMoveIntoTheLibrary(t *testing.T) {
	f := newFake(t)
	path := f.path("alpha", "RULES.md")
	f.write(path, "Mine\n\nToo\n")
	f.save(sharing("One", beta))
	move := func(source agents.InstructionsImport) (agents.InstructionsImported, error) {
		source.Revision = f.see(agents.LibraryQuery{}).Revision
		return f.client.ImportInstructions(t.Context(), alpha, source)
	}
	_, err := move(agents.InstructionsImport{ID: "shared", Name: "New"})
	f.refuses(err, "agentLibrary.setExists")
	_, err = move(agents.InstructionsImport{ID: "none"})
	f.refuses(err, "agentLibrary.unknownItem")
	moved, err := move(agents.InstructionsImport{ID: "mine", Name: "Mine"})
	f.must(err)
	view := f.see(agents.LibraryQuery{})
	set := view.Library.Instructions.Sets[1]
	if !moved.Changed || moved.Revision != view.Revision || len(moved.Instructions) != 2 || set.Text != "Mine\n\nToo" || !set.On || !reflect.DeepEqual(set.Agents, []string{alpha}) {
		t.Fatalf("moved = %+v, set = %+v", moved, set)
	}
	if held := f.read(path); held != blockBegin+"\nOne\n\nMine\n\nToo\n"+blockEnd+"\n" {
		t.Fatalf("alpha has %q", held)
	}
	if moved, err = move(agents.InstructionsImport{ID: "mine"}); err != nil || moved.Changed || moved.Revision != view.Revision {
		t.Fatalf("moved = %+v %v", moved, err)
	}
	f.write(path, f.read(path)+"\nLater\n")
	_, err = move(agents.InstructionsImport{ID: "mine"})
	f.must(err)
	if text := f.see(agents.LibraryQuery{}).Library.Instructions.Sets[1].Text; text != "Mine\n\nToo\n\nLater" {
		t.Fatalf("set has %q", text)
	}
}

// Before each set could be on for itself one was active, and before there was a block the whole file was
// Lithe's.
func TestAFormerLibraryIsTakenOver(t *testing.T) {
	f := newFake(t)
	f.write(filepath.Join(f.home, "library", libraryFile), `{"version":0,"library":{"mcpServers":[],"hooks":[],"instructions":{"active":"b",
		"sets":[{"id":"a","name":"A","text":"First"},{"id":"b","name":"B","text":"Second"}],"agents":{"`+alpha+`":{"enabled":true}}}}}`)
	f.write(filepath.Join(f.home, "library", stateFile), `{"version":0,"instructions":{"`+alpha+`":"`+digest([]byte("Former\n"))+`"}}`)
	f.write(f.path("alpha", "RULES.md"), "Former\n")
	view := f.see(agents.LibraryQuery{})
	if sets := view.Library.Instructions.Sets; sets[0].On || !sets[1].On {
		t.Fatalf("sets = %+v", sets)
	}
	if file := entryOf(view, alpha).Instructions; file.State != agents.InstructionsStale || file.OwnLines != 0 {
		t.Fatalf("file = %+v", file)
	}
	f.apply(alpha, agents.LibraryChange{Category: "instructions", Op: "write"}, true)
	if held := f.read(f.path("alpha", "RULES.md")); held != blockBegin+"\nSecond\n"+blockEnd+"\n" {
		t.Fatalf("alpha has %q", held)
	}
}

func TestHooksAreToldApartAsTheTableSays(t *testing.T) {
	type hook struct{ Event, Matcher string }
	var table struct {
		PortableEvents []agents.PortableHookEvent
		Declaration    agents.HookSupport
		HookEvents     []string
		Writes         []struct {
			Name    string
			Hook    hook
			Written *hook
			Reason  string
		}
		WithoutDeclaration, WithoutTarget struct {
			Hook   hook
			Reason string
		}
		ReadsBack []struct {
			Hook     hook
			Portable *agents.PortableHook
		}
	}
	testdata(t, "hooks.json", &table)
	if !reflect.DeepEqual(adapter.PortableEvents, table.PortableEvents) {
		t.Errorf("events = %+v", adapter.PortableEvents)
	}
	seen := func(target string, declared *agents.HookSupport) *view {
		read := &snapshot{HookEvents: table.HookEvents}
		read.Targets.Hooks = target
		return &view{snapshot: read, hooks: declared}
	}
	kept := func(of hook) *agents.LibraryHook {
		return &agents.LibraryHook{Event: of.Event, Matcher: of.Matcher, Command: "run"}
	}
	for _, each := range table.Writes {
		if _, detail := hookState(kept(each.Hook), seen("config", &table.Declaration)); detail.Reason != each.Reason {
			t.Errorf("%s: reason = %q, want %q", each.Name, detail.Reason, each.Reason)
		}
		if written, _ := writtenHook(kept(each.Hook), &table.Declaration); each.Written != nil && (hook{written.Event, written.Matcher}) != *each.Written {
			t.Errorf("%s: written = %+v", each.Name, written)
		}
	}
	if _, detail := hookState(kept(table.WithoutDeclaration.Hook), seen("config", nil)); detail.Reason != table.WithoutDeclaration.Reason {
		t.Errorf("without a declaration: %q", detail.Reason)
	}
	if _, detail := hookState(kept(table.WithoutTarget.Hook), seen("", &table.Declaration)); detail.Reason != table.WithoutTarget.Reason {
		t.Errorf("without a target: %q", detail.Reason)
	}
	for _, each := range table.ReadsBack {
		if got := portableHook(&agents.AgentHook{Event: each.Hook.Event, Matcher: each.Hook.Matcher}, &table.Declaration); !reflect.DeepEqual(got, each.Portable) {
			t.Errorf("%+v is %+v, want %+v", each.Hook, got, each.Portable)
		}
	}
}
