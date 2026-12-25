package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestLocalHistoryClearKeepsOnlyWritesRequestedAfterIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &project{root: t.TempDir(), ctx: t.Context()}
		k := &testKernel{Client: core.NewClient()}
		a := &App{project: p, kernel: k, store: store.At(t.TempDir())}
		a.chat = a.newAgentChat()
		a.toolchainRoot.Store(&p.root)
		release := make(chan struct{})
		a.localHistoryJob(p, func(ctx context.Context, kernel localHistoryKernel, root, storage string, policy core.HistoryPolicy) error {
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
			_, err := kernel.RecordHistory(ctx, root, storage, "old.txt", "saved", "old", historyByUser, policy)
			return err
		})
		source := a.localHistorySettingsSource()
		ctx, cancel := context.WithCancel(t.Context())
		var cancelledErr error
		go func() { cancelledErr = source.Clear(ctx) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if !errors.Is(cancelledErr, context.Canceled) {
			t.Errorf("cancelled clear returned %v, want context.Canceled", cancelledErr)
		}
		var cleared bool
		var clearErr error
		go func() {
			clearErr = source.Clear(t.Context())
			cleared = true
		}()
		synctest.Wait()
		if cleared {
			t.Error("clear returned while an earlier history write was pending")
		}
		a.recordLocalHistory(p, filepath.Join(p.root, "new.txt"), "manual", historyTexts{after: []byte("new")}, historyByUser)
		close(release)
		synctest.Wait()
		a.drain()
		if !cleared || clearErr != nil {
			t.Fatalf("clear completed = %v, err = %v", cleared, clearErr)
		}
		storage, _ := a.localHistoryDirectory(p.root)
		for path, want := range map[string]int{"old.txt": 0, "new.txt": 1} {
			entries, err := k.HistoryEntries(t.Context(), p.root, storage, path)
			if err != nil || len(entries) != want {
				t.Errorf("after clear, %s has %d entries, want %d: %v", path, len(entries), want, err)
			}
		}
	})
}

func TestLocalHistoryRenameAndDeleteShareWriteOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &project{root: t.TempDir(), ctx: t.Context()}
		k := &testKernel{Client: core.NewClient()}
		a := &App{project: p, kernel: k, store: store.At(t.TempDir())}
		a.chat = a.newAgentChat()
		storage, _ := a.localHistoryDirectory(p.root)
		entry, err := k.RecordHistory(t.Context(), p.root, storage, "note.txt", "saved", "first", historyByUser, core.HistoryPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		p.history = localHistoryState{
			path:     filepath.Join(p.root, "note.txt"),
			rel:      "note.txt",
			entries:  []core.HistoryEntry{*entry},
			selected: 0,
		}
		p.history.label.SetText("v1")

		release := make(chan struct{})
		a.localHistoryJob(p, func(ctx context.Context, _ localHistoryKernel, _, _ string, _ core.HistoryPolicy) error {
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		synctest.Wait()

		a.renameLocalHistory(p)
		synctest.Wait()
		entries, err := k.HistoryEntries(t.Context(), p.root, storage, "note.txt")
		if err != nil || len(entries) != 1 || entries[0].Label != "" {
			t.Fatalf("rename ran before earlier history write finished: entries=%+v, err=%v", entries, err)
		}

		close(release)
		synctest.Wait()
		a.drain()
		if p.history.busy {
			t.Fatal("history window remained busy after rename")
		}
		entries, err = k.HistoryEntries(t.Context(), p.root, storage, "note.txt")
		if err != nil || len(entries) != 1 || entries[0].Label != "v1" {
			t.Fatalf("after rename, entries=%+v, err=%v", entries, err)
		}

		releaseDelete := make(chan struct{})
		a.localHistoryJob(p, func(ctx context.Context, _ localHistoryKernel, _, _ string, _ core.HistoryPolicy) error {
			select {
			case <-releaseDelete:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		synctest.Wait()

		a.deleteLocalHistory(p)
		synctest.Wait()
		entries, err = k.HistoryEntries(t.Context(), p.root, storage, "note.txt")
		if err != nil || len(entries) != 1 {
			t.Fatalf("delete ran before earlier history write finished: entries=%+v, err=%v", entries, err)
		}

		close(releaseDelete)
		synctest.Wait()
		a.drain()
		if p.history.busy {
			t.Fatal("history window remained busy after delete")
		}
		entries, err = k.HistoryEntries(t.Context(), p.root, storage, "note.txt")
		if err != nil || len(entries) != 0 {
			t.Fatalf("after delete, entries=%+v, err=%v", entries, err)
		}
	})
}

// TestLocalHistorySettingsReachCore: the stored rules keep the files they match out of what is
// recorded, and the settings window's source has Core say which rule leaves a path out, with
// the line of the rule as typed, refuse a path outside the project, measure the project's
// history under the limit Core keeps and clear it.
func TestLocalHistorySettingsReachCore(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	h.app.settings.LocalHistory = settingswindow.LocalHistorySettings{
		IgnorePatterns: []string{"**/generated/"},
		IgnoreRegexes:  []string{`\.tmp$`},
		LimitMegabytes: 5,
	}
	for _, name := range []string{"generated/a.txt", "b.tmp", "src/c.txt"} {
		h.app.recordLocalHistory(p, filepath.Join(root, filepath.FromSlash(name)), "save", historyTexts{before: []byte("one\n"), after: []byte("two\n")}, historyByUser)
	}
	h.settle()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	kernel := h.app.kernel.(localHistoryKernel)
	storage, _ := h.app.localHistoryDirectory(root)
	for name, recorded := range map[string]bool{"generated/a.txt": false, "b.tmp": false, "src/c.txt": true} {
		entries, err := kernel.HistoryEntries(ctx, root, storage, name)
		if err != nil {
			t.Fatal(err)
		}
		if (len(entries) > 0) != recorded {
			t.Fatalf("%s has %d snapshots, want recorded %v", name, len(entries), recorded)
		}
	}

	source := h.app.localHistorySettingsSource()
	if source == nil {
		t.Fatal("the real kernel gives the settings window no local history")
	}
	rules := core.HistoryIgnoreRules{PathPatterns: []string{"**/generated/"}, PathRegexes: []string{"", "(", `\.tmp$`}}
	preview, err := source.Preview(ctx, rules, "generated/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if m := preview.Matched; m == nil || m.Kind != "pattern" || m.Pattern != "**/generated/" {
		t.Fatalf("generated/a.txt matched %+v, want the wildcard rule", m)
	}
	if len(preview.RegexErrors) != 1 || preview.RegexErrors[0].Index != 1 || preview.RegexErrors[0].Message == "" {
		t.Fatalf("regex errors %+v, want the second line", preview.RegexErrors)
	}
	if len(preview.BuiltInIgnorePatterns) == 0 {
		t.Fatal("Core named no built-in rules")
	}
	if preview, err = source.Preview(ctx, rules, "x.tmp"); err != nil || preview.Matched == nil || preview.Matched.Kind != "regex" || preview.Matched.Index != 2 {
		t.Fatalf("x.tmp matched %+v, %v, want the third regular expression line", preview.Matched, err)
	}
	// The default rules are the folders hidden from the project tree, Core's own and those an
	// enabled plugin declares, so a file in any of them is reported as hidden.
	clearHiddenFolders(t)
	if _, err := core.NewClient().ConfigureVisibility(ctx, []json.RawMessage{
		hiddenFoldersManifest(t, "dev.lithe.test.hidden-folders", "fixture-hidden", "fixture-out"),
	}); err != nil {
		t.Fatal(err)
	}
	if preview, err = source.Preview(ctx, core.HistoryIgnoreRules{}, "src/x.txt"); err != nil || preview.Matched != nil {
		t.Fatalf("src/x.txt matched %+v, %v, want it recorded", preview.Matched, err)
	}
	if !slices.Contains(preview.BuiltInIgnorePatterns, "**/.git/") || !slices.Contains(preview.BuiltInIgnorePatterns, "**/fixture-out/") {
		t.Fatalf("default rules %q, want Core's own folders and the declared one", preview.BuiltInIgnorePatterns)
	}
	for _, pattern := range preview.BuiltInIgnorePatterns {
		name := strings.TrimSuffix(strings.TrimPrefix(pattern, "**/"), "/")
		folder, err := source.Preview(ctx, core.HistoryIgnoreRules{}, name+"/x.txt")
		if err != nil || folder.Matched == nil || folder.Matched.Kind != "hidden" {
			t.Fatalf("%s/x.txt matched %+v, %v, want it hidden", name, folder.Matched, err)
		}
	}
	var refused *core.Error
	if _, err = source.Preview(ctx, rules, "../outside.txt"); !errors.As(err, &refused) || refused.Code != core.CodeInvalidRequest {
		t.Fatalf("a path outside the project gave %v, want an invalid request", err)
	}

	usage, open, err := source.Usage(ctx, 5)
	if err != nil || !open {
		t.Fatalf("usage = %+v, open %v, %v", usage, open, err)
	}
	if usage.UsedBytes == 0 || usage.LimitBytes != 10<<20 {
		t.Fatalf("usage = %+v, want the recorded file under Core's smallest limit of 10 MiB", usage)
	}
	if err := source.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if usage, _, err = source.Usage(ctx, 0); err != nil || usage.UsedBytes != 0 || usage.LimitBytes != 100<<20 {
		t.Fatalf("after clearing, usage = %+v, %v, want nothing used under the default 100 MiB", usage, err)
	}
	if entries, err := kernel.HistoryEntries(ctx, root, storage, "src/c.txt"); err != nil || len(entries) != 0 {
		t.Fatalf("after clearing, src/c.txt has %d snapshots, %v", len(entries), err)
	}

	h.app.closeProject()
	h.settle()
	if _, open, err := source.Usage(ctx, 0); err != nil || open {
		t.Fatalf("without a project usage is open %v, %v", open, err)
	}
}
