package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestComposerSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("agents/composer-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Analyze []struct {
			Request struct {
				Text   string
				Cursor int
			}
			Expected ComposerAnalysis
		}
		Reconcile []struct {
			Request struct {
				Text       string
				References []ComposerReference
			}
			Expected struct{ References []ComposerReference }
		}
		Items  []ComposerItem
		Prompt struct {
			Text       string
			References []ComposerReference
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient(core.NewClient())
	ctx := context.Background()
	for _, tc := range fixture.Analyze {
		if got := AnalyzeComposer(tc.Request.Text, tc.Request.Cursor); !reflect.DeepEqual(got, tc.Expected) {
			t.Fatalf("analyze %q at %d = %+v; want %+v", tc.Request.Text, tc.Request.Cursor, got, tc.Expected)
		}
	}
	for _, cursor := range []int{-1, 1, 9} {
		if got := AnalyzeComposer("中/", cursor); got.Active || got.ReplaceStart != cursor {
			t.Fatalf("a caret at %d of 4 bytes is in %+v", cursor, got)
		}
	}
	for _, tc := range fixture.Reconcile {
		if got := ReconcileReferences(tc.Request.Text, tc.Request.References); !slices.Equal(got, tc.Expected.References) {
			t.Fatalf("reconcile = %+v", got)
		}
	}
	got, err := client.ComposerSuggest(ctx, ComposerSuggestRequest{Text: "@file", Cursor: 5})
	if err != nil || got.Source != "none" || len(got.Items) != 0 || got.Analysis.TriggerKind == nil || *got.Analysis.TriggerKind != "file" {
		t.Fatalf("file suggestion = %+v, %v", got, err)
	}
	if len(fixture.Items) != 5 || fixture.Items[3].Name != "检查Changes" {
		t.Fatalf("items = %+v", fixture.Items)
	}
	// Unreported and explicitly empty lists have different fallback semantics.
	for _, tc := range []struct {
		header   string
		reported bool
	}{{`{}`, false}, {`{"composerItems":[]}`, true}} {
		var h Header
		if err := json.Unmarshal([]byte(tc.header), &h); err != nil {
			t.Fatal(err)
		}
		transcript := NewTranscript("fixture", "dev.lithe.test.agent", "sample")
		transcript.Install(ProjectionBatch{Pages: []projectionPage{{Reset: true, Revision: 1, Header: &h}}})
		if (transcript.ComposerItems != nil) != tc.reported {
			t.Fatalf("header %s lost reported state", tc.header)
		}
	}
	transcript := NewTranscript("fixture", "dev.lithe.test.agent", "sample")
	transcript.ShowPending(fixture.Prompt.Text, nil, fixture.Prompt.References...)
	if !slices.Equal(transcript.Entries[0].References, fixture.Prompt.References) {
		t.Fatal("pending prompt lost references")
	}
}

func TestComposerColdStartReadsEnabledSyntheticSkill(t *testing.T) {
	client := NewClient(core.NewClient())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	manifest := json.RawMessage(`{"schemaVersion":0,"id":"dev.lithe.test.composer","displayName":"Composer test","version":"1.0.0","pluginAPIVersion":0,"requires":{"agents":0,"backend":0},"requiresTools":["sample-cli"],"vendor":{"id":"dev.lithe.test","displayName":"Tests","signatureRequirement":"publisherPackage"},"permissions":["agents.native","agents.run","agents.configuration","backend.launch"],"activationEvents":["onAgent:sample"],"agents":[{"id":"sample","displayName":"Sample","tool":"sample-cli","native":{"function":"agent.launch"},"configuration":{"skills":{"roots":["${userHome}/skills"]}}}],"backend":{"launch":{"kind":"packaged","path":"bin/backend"}}}`)
	configured, err := client.Configure(ctx, []ConfiguredPlugin{{Manifest: manifest, GrantedPermissions: []string{PermissionNative, PermissionRun, PermissionConfiguration, "backend.launch"}}})
	if err != nil || len(configured.Rejected) != 0 || len(configured.Agents) != 1 {
		t.Fatalf("configure=%+v %v", configured, err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if _, err := client.Configure(cleanup, nil); err != nil {
			t.Error(err)
		}
	})
	home, library := t.TempDir(), t.TempDir()
	skill := filepath.Join(home, "skills", "check")
	if err := os.MkdirAll(skill, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: check\ndescription: Check changes\n---\n\nCheck the changes."), 0600); err != nil {
		t.Fatal(err)
	}
	if err := client.ConfigureLibrary(ctx, LibraryConfig{Directory: library, UserHome: home}); err != nil {
		t.Fatal(err)
	}
	got, err := client.ComposerSuggest(ctx, ComposerSuggestRequest{Text: "¥ch", Cursor: 4, Agent: "dev.lithe.test.composer/sample"})
	if err != nil || got.Source != "library" || len(got.Items) != 1 || got.Items[0].InsertText != "$check " || !slices.Equal(got.Items[0].MatchSpans, [][2]int{{0, 2}}) {
		t.Fatalf("cold start=%+v %v", got, err)
	}
}

func TestComposerBridgeAndInputReferences(t *testing.T) {
	fake := &fakeCore{answers: map[string]string{
		"agents.composerSuggest": `{"analysis":{"active":true,"triggerKind":"resource","replaceStart":0,"replaceEnd":2,"query":""},"source":"session","items":[{"kind":"skill","id":"opaque","name":"check","description":"Check changes","argumentHint":"<path>","source":"CLI","matchSpans":[[0,2]],"insertText":"$check "}]}`,
		"agents.prompt":          `{"turn":3}`,
	}}
	client := NewClient(fake)
	request := ComposerSuggestRequest{Text: "¥", Cursor: 2, Session: "session-1", Limit: 50}
	got, err := client.ComposerSuggest(context.Background(), request)
	if err != nil || len(got.Items) != 1 || got.Items[0].InsertText != "$check " || got.Items[0].MatchSpans[0] != [2]int{0, 2} {
		t.Fatalf("suggest = %+v, %v", got, err)
	}
	var sent ComposerSuggestRequest
	if json.Unmarshal([]byte(fake.payloads[0]), &sent) != nil || sent != request {
		t.Fatalf("request = %s", fake.payloads[0])
	}
	ref := ComposerReference{Kind: "skill", ID: "opaque", Name: "check"}
	for _, mode := range []string{"send", "steer", "queue"} {
		if _, err := client.Input(context.Background(), "session-1", "$check", nil, mode, 2, ref); err != nil {
			t.Fatal(err)
		}
		var payload struct{ References []ComposerReference }
		if json.Unmarshal([]byte(fake.payloads[len(fake.payloads)-1]), &payload) != nil || !slices.Equal(payload.References, []ComposerReference{ref}) {
			t.Fatalf("%s lost references", mode)
		}
	}
	if _, err := client.Retry(context.Background(), "session-1", "$check", nil, 8, ref); err != nil {
		t.Fatal(err)
	}
	var payload struct {
		RetrySerial uint64
		References  []ComposerReference
	}
	if json.Unmarshal([]byte(fake.payloads[len(fake.payloads)-1]), &payload) != nil || payload.RetrySerial != 8 || len(payload.References) != 1 {
		t.Fatalf("retry = %+v", payload)
	}
}
