package workbench

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// awaitHistoryActors waits, within ten seconds, until the snapshots Core keeps for the
// project-relative file rel hold each text, and returns the newest matching actors. An empty
// reason matches every kind of snapshot.
func awaitHistoryActors(t *testing.T, h *harness, root, rel, reason string, texts ...string) map[string]*core.HistoryActor {
	t.Helper()
	kernel := h.app.kernel.(localHistoryKernel)
	storage, ok := h.app.localHistoryDirectory(root)
	if !ok {
		t.Fatal("no local history store")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		entries, err := kernel.HistoryEntries(ctx, root, storage, rel)
		actors := map[string]*core.HistoryActor{}
		for _, entry := range entries {
			if err != nil {
				break
			}
			if reason != "" && entry.Reason != reason {
				continue
			}
			var text string
			if text, err = kernel.HistoryContent(ctx, storage, entry.ContentPath); err == nil {
				if _, seen := actors[text]; !seen {
					actors[text] = entry.Actor // Entries come newest first.
				}
			}
		}
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(texts, func(text string) bool { _, ok := actors[text]; return !ok }) {
			return actors
		}
		if time.Now().After(deadline) {
			t.Fatalf("the history of %s (reason %q) holds %v, want %q", rel, reason, actors, texts)
		}
		h.settle()
	}
}

// TestLocalHistoryNamesWhoCausedEachSnapshot saves one file four ways — a plugin's
// documents/save, auto-save, the user's Save and a change on disk — and checks that each
// snapshot keeps who caused it and that the history window names them: a plugin by its display
// name once the installed plugins are known, by its identifier before.
func TestLocalHistoryNamesWhoCausedEachSnapshot(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root, d := openNote(t, h, "alpha")
	p := h.app.project
	w := pluginWorkbench{app: h.app}
	const plugin = "dev.example.saver"

	version := pluginEdit(t, h, root, d, "PLUGN")
	if _, err := callOnWindow(h, "plugin save", func(ctx context.Context) (pluginservice.DocumentSummary, error) {
		ctx = pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: plugin, SessionID: "session"})
		return w.SaveDocument(ctx, root, documentPublicID(d), &version)
	}); err != nil {
		t.Fatal(err)
	}
	awaitHistoryActors(t, h, root, "note.txt", "saved", "PLUGN")
	pluginEdit(t, h, root, d, "AUTOS")
	h.app.saveDocumentMode(p, d.id, saveAuto)
	awaitHistoryActors(t, h, root, "note.txt", "saved", "AUTOS")
	pluginEdit(t, h, root, d, "USERS")
	h.app.saveDocument(p, d.id)
	awaitHistoryActors(t, h, root, "note.txt", "saved", "USERS")
	if err := os.WriteFile(d.path, []byte("external"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { data, _ := d.view.Text(); return string(data) == "external" })
	actors := awaitHistoryActors(t, h, root, "note.txt", "", "PLUGN", "AUTOS", "USERS", "external")
	want := map[string]core.HistoryActor{
		"PLUGN":    {Kind: core.HistoryActorPlugin, ID: plugin},
		"AUTOS":    {Kind: core.HistoryActorAutoSave},
		"USERS":    {Kind: core.HistoryActorUser},
		"external": {Kind: core.HistoryActorExternalProgram},
	}
	for text, actor := range want {
		if got := actors[text]; got == nil || *got != actor {
			t.Fatalf("the snapshot %q was caused by %+v, want %+v", text, got, actor)
		}
	}

	history, words := &p.history, h.app.text.History
	h.app.openLocalHistory(p, d.path)
	h.await("the snapshots", func() bool { return !history.loading && len(history.entries) >= 4 })
	shown := map[string]string{}
	for _, entry := range history.entries {
		if entry.Actor != nil {
			if _, seen := shown[entry.Actor.Kind]; !seen {
				shown[entry.Actor.Kind] = h.app.localHistoryActor(entry)
			}
		}
	}
	if shown[core.HistoryActorPlugin] != words.Actor(core.HistoryActorPlugin, plugin) ||
		shown[core.HistoryActorAutoSave] != words.Actor(core.HistoryActorAutoSave, "") ||
		shown[core.HistoryActorUser] != words.Actor(core.HistoryActorUser, "") ||
		shown[core.HistoryActorExternalProgram] != words.Actor(core.HistoryActorExternalProgram, "") {
		t.Fatalf("the window names %q", shown)
	}
	h.app.pluginFacts.Store(&[]settingswindow.PluginFacts{{ID: plugin, Name: "Saver"}})
	for _, entry := range history.entries {
		if entry.Actor != nil && entry.Actor.Kind == core.HistoryActorPlugin {
			got, side := h.app.localHistoryActor(entry), h.app.localHistorySide(entry)
			if got != words.Actor(core.HistoryActorPlugin, "Saver") || !strings.Contains(side, got) {
				t.Fatalf("a known plugin is named %q, the Diff side %q", got, side)
			}
		}
	}
}
