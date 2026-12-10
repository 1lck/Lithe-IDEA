package workbench

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/vivaui/viva/app"
)

func addDecodedRunOutput(t *testing.T, h *harness, run *runEntry, raw string) {
	t.Helper()
	decoder := newOutputDecoder(h.app.kernel, h.app.outputEncodingPolicy())
	chunk, err := decoder.decode(raw)
	if err != nil {
		t.Fatalf("decode run output: %v", err)
	}
	h.app.post(func(a *App) {
		run.output.apply(chunk)
	})
	h.settle()
}

// Snapshot output from the Run console context menu opens a pinned, virtual,
// read-only editor tab with the decoded text currently in the ring buffer, and
// stays unchanged when later output evicts old lines or clears the console.
func TestRunOutputSnapshotFromContextMenuIsReadOnlyPinnedAndFrozenAcrossEviction(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	p := h.app.project

	run := &runEntry{
		id:      "run-snap",
		label:   "Serve",
		running: true,
		output:  newOutputBuffer(4, 1<<20),
	}
	h.app.post(func(a *App) {
		p.build.runs = append(p.build.runs, run)
		p.build.view = run.id
		if !a.chrome.isOpen(catalogIndex[itemRun]) {
			a.reduceChrome(core.SetChromeOpen(itemRun, true))
		}
	})
	h.settle()

	addDecodedRunOutput(t, h, run, "\x1b[31mline-1\x1b[m\nline-2\n\x1b[1;34mINFO\x1b[m line-3\nline-4\nline-5\nline-6\nopen-tail")

	// Pre-snapshot ring eviction already dropped line-1 and line-2 while keeping the open tail.
	expected := run.output.all()
	wantText := "INFO line-3\nline-4\nline-5\nline-6\nopen-tail"
	if run.output.start != 2 || expected != wantText {
		t.Fatalf("pre-snapshot buffer start=%d text=%q, want start=2 text=%q", run.output.start, expected, wantText)
	}
	if strings.Contains(expected, "\x1b") || strings.Contains(expected, "line-1") || strings.Contains(expected, "line-2") {
		t.Fatalf("pre-snapshot buffer retained ANSI escapes or evicted lines: %q", expected)
	}

	line, ok := run.console.RowRect(run.output.start)
	if !ok {
		t.Fatal("first visible Run console row is not on screen")
	}
	h.rightClickAt(line)
	h.click(center(h.popupHit(h.app.text.Run.Snapshot.Menu)))
	h.settleChain()

	const snapURI = "lithe-run-snapshot:run-snap/1"
	d := p.docs.byPath(snapURI)
	if d == nil {
		t.Fatalf("snapshot document %q was not created", snapURI)
	}
	if p.selectedDocument(p.docs.group) != d {
		t.Fatalf("selected document = %v, want snapshot %v", p.selectedDocument(p.docs.group), d)
	}
	if wantName := h.app.text.Run.Snapshot.Tab("Serve"); d.name != wantName {
		t.Fatalf("snapshot tab name = %q, want %q", d.name, wantName)
	}
	if !d.virtual || !d.view.ReadOnly() || !p.documentPinned(d) {
		t.Fatalf("snapshot flags: virtual=%v readOnly=%v pinned=%v, want all true", d.virtual, d.view.ReadOnly(), p.documentPinned(d))
	}
	raw, _ := d.view.Text()
	if string(raw) != expected {
		t.Fatalf("snapshot text = %q, want %q", string(raw), expected)
	}

	// Read-only and virtual protections block edits, typing, unlocking, and saving.
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: 0}, Text: "mutated"}}); !errors.Is(err, editorview.ErrReadOnly) {
		t.Fatalf("ApplyEdits on snapshot = %v, want %v", err, editorview.ErrReadOnly)
	}
	input := d.view.TextInput(app.TextInputContext{ID: d.hit})
	if input == nil {
		t.Fatal("snapshot editor has no TextInput")
	}
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: "xyz"}); err != nil {
		t.Fatalf("TextInput OnEvent: %v", err)
	}
	h.app.post(func(a *App) {
		a.toggleReadOnly(d)
		a.saveDocument(p, d.id)
	})
	h.settle()
	if !d.view.ReadOnly() || d.dirty() || d.saving || h.app.notice != "" {
		t.Fatalf("after read-only/save attempts: readOnly=%v dirty=%v saving=%v notice=%q", d.view.ReadOnly(), d.dirty(), d.saving, h.app.notice)
	}
	if afterEdit, _ := d.view.Text(); string(afterEdit) != expected {
		t.Fatalf("snapshot text mutated to %q, want %q", string(afterEdit), expected)
	}

	// Appending enough lines to evict every buffered line and then clearing the console
	// leaves the snapshot tab open, pinned, read-only, and byte-identical.
	addDecodedRunOutput(t, h, run, "\nafter-7\nafter-8\nafter-9\nafter-10\nafter-11\nafter-12\n")
	if run.output.start < 6 || strings.Contains(run.output.all(), "line-3") || strings.Contains(run.output.all(), "open-tail") {
		t.Fatalf("post-snapshot buffer did not evict earlier lines: start=%d text=%q", run.output.start, run.output.all())
	}
	h.app.post(func(a *App) {
		run.output.clear()
		run.running = false
	})
	h.settle()

	if p.docs.byPath(snapURI) != d || !p.documentPinned(d) || !d.view.ReadOnly() {
		t.Fatalf("snapshot state changed after eviction/clear: doc=%p pinned=%v readOnly=%v", p.docs.byPath(snapURI), p.documentPinned(d), d.view.ReadOnly())
	}
	if finalText, _ := d.view.Text(); string(finalText) != expected {
		t.Fatalf("snapshot text after eviction/clear = %q, want %q", string(finalText), expected)
	}
}

// Byte-budget eviction trims old lines before snapshot creation, repeated snapshots
// receive unique URIs and independent contents, and closing the run tab spares snapshots.
func TestRunOutputSnapshotByteLimitEvictionMultipleSnapshotsAndRunClose(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	p := h.app.project

	run := &runEntry{
		id:     "run-bytes",
		label:  "Worker",
		output: newOutputBuffer(100, 32),
	}
	h.app.post(func(a *App) {
		p.build.runs = append(p.build.runs, run)
		p.build.view = run.id
	})
	h.settle()

	addDecodedRunOutput(t, h, run, "drop-00001\ndrop-00002\nkeep-00003\nkeep-00004\n")
	snap1Expected := run.output.all()
	if run.output.start != 2 || snap1Expected != "keep-00003\nkeep-00004\n" {
		t.Fatalf("byte-bounded buffer #1 start=%d text=%q", run.output.start, snap1Expected)
	}

	h.app.post(func(a *App) {
		a.snapshotRunOutput(p, run)
	})
	h.settle()

	addDecodedRunOutput(t, h, run, "next-00005\nnext-00006\nnext-00007\n")
	snap2Expected := run.output.all()
	if snap2Expected != "next-00006\nnext-00007\n" {
		t.Fatalf("byte-bounded buffer #2 text=%q, want %q", snap2Expected, "next-00006\nnext-00007\n")
	}

	h.app.post(func(a *App) {
		a.snapshotRunOutput(p, run)
	})
	h.settle()

	snap1 := p.docs.byPath("lithe-run-snapshot:run-bytes/1")
	snap2 := p.docs.byPath("lithe-run-snapshot:run-bytes/2")
	if run.snapshots != 2 || snap1 == nil || snap2 == nil || snap1 == snap2 {
		t.Fatalf("snapshots=%d snap1=%p snap2=%p, want two distinct snapshot docs", run.snapshots, snap1, snap2)
	}
	if !snap1.virtual || !snap1.view.ReadOnly() || !p.documentPinned(snap1) {
		t.Fatalf("snap1 flags: virtual=%v readOnly=%v pinned=%v", snap1.virtual, snap1.view.ReadOnly(), p.documentPinned(snap1))
	}
	if !snap2.virtual || !snap2.view.ReadOnly() || !p.documentPinned(snap2) {
		t.Fatalf("snap2 flags: virtual=%v readOnly=%v pinned=%v", snap2.virtual, snap2.view.ReadOnly(), p.documentPinned(snap2))
	}

	h.app.post(func(a *App) {
		tabs := p.runTabs()
		if len(tabs) == 1 {
			p.closeRunTab(tabs[0])
		}
	})
	h.settle()

	if len(p.build.runs) != 0 {
		t.Fatalf("run tabs remained open after closeRunTab: %d", len(p.build.runs))
	}
	if p.docs.byPath("lithe-run-snapshot:run-bytes/1") != snap1 || p.docs.byPath("lithe-run-snapshot:run-bytes/2") != snap2 {
		t.Fatal("closing the finished run tab removed its snapshot tabs")
	}
	if got1, _ := snap1.view.Text(); string(got1) != snap1Expected {
		t.Fatalf("snap1 text = %q, want %q", string(got1), snap1Expected)
	}
	if got2, _ := snap2.view.Text(); string(got2) != snap2Expected {
		t.Fatalf("snap2 text = %q, want %q", string(got2), snap2Expected)
	}
}

// Pinned snapshots are spared when EditorTabLimit evicts ordinary file tabs under both
// LRU and oldest eviction policies.
func TestRunOutputSnapshotSurvivesEditorTabLimitEviction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy string
	}{
		{name: "lru", policy: ""},
		{name: "oldest", policy: settingswindow.TabPolicyOldest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt")
			h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
			limit := 1
			h.app.settings.EditorTabLimit = &limit
			h.app.settings.EditorTabPolicy = tc.policy
			h.open(root)
			p := h.app.project

			_ = openTabLimitDoc(t, h, p, root, "a.txt")
			run := &runEntry{
				id:     "run-limit",
				label:  "Serve",
				output: newOutputBuffer(10, 1<<20),
			}
			h.app.post(func(a *App) {
				p.build.runs = append(p.build.runs, run)
			})
			addDecodedRunOutput(t, h, run, "snap-line-1\n")

			h.app.post(func(a *App) {
				a.snapshotRunOutput(p, run)
			})
			h.settle()

			snap1 := p.docs.byPath("lithe-run-snapshot:run-limit/1")
			if snap1 == nil || !p.documentPinned(snap1) {
				t.Fatalf("snap1=%v pinned=%v, want pinned snapshot", snap1, snap1 != nil && p.documentPinned(snap1))
			}

			_ = openTabLimitDoc(t, h, p, root, "b.txt")
			_ = openTabLimitDoc(t, h, p, root, "c.txt")
			if p.docs.byPath("lithe-run-snapshot:run-limit/1") != snap1 || !p.documentPinned(snap1) {
				t.Fatal("editor tab limit evicted a pinned run snapshot")
			}
			if got := openDocNames(p); !slices.Equal(got, []string{"Serve (snapshot)", "c.txt"}) {
				t.Fatalf("open docs after c.txt = %v, want [Serve (snapshot) c.txt]", got)
			}

			h.app.post(func(a *App) {
				a.snapshotRunOutput(p, run)
			})
			h.settle()
			snap2 := p.docs.byPath("lithe-run-snapshot:run-limit/2")
			if snap2 == nil || !p.documentPinned(snap2) || p.docs.byPath("lithe-run-snapshot:run-limit/1") != snap1 {
				t.Fatalf("second snapshot under limit=1 failed: snap1=%v snap2=%v", snap1, snap2)
			}

			// Opening b.txt again evicts unpinned c.txt while keeping both pinned snapshots.
			_ = openTabLimitDoc(t, h, p, root, "b.txt")
			if got := openDocNames(p); !slices.Equal(got, []string{"Serve (snapshot)", "Serve (snapshot)", "b.txt"}) {
				t.Fatalf("open docs after reopening b.txt = %v", got)
			}
		})
	}
}

func TestRunOutputSnapshotGuardsAndZhCNLocalization(t *testing.T) {
	t.Run("guards", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		p := h.app.project

		emptyRun := &runEntry{
			id:     "run-empty",
			label:  "Empty",
			output: newOutputBuffer(4, 1<<20),
		}
		h.app.post(func(a *App) {
			a.snapshotRunOutput(nil, emptyRun)
			a.snapshotRunOutput(p, nil)
			a.snapshotRunOutput(p, emptyRun)
		})
		h.settle()
		if len(p.docs.list) != 0 || emptyRun.snapshots != 0 {
			t.Fatalf("guard calls opened %d docs, snapshots=%d; want 0", len(p.docs.list), emptyRun.snapshots)
		}

		addDecodedRunOutput(t, h, emptyRun, "will-clear\n")
		h.app.post(func(a *App) {
			emptyRun.output.clear()
			a.snapshotRunOutput(p, emptyRun)
		})
		h.settle()
		if len(p.docs.list) != 0 || emptyRun.snapshots != 0 {
			t.Fatalf("post-clear empty buffer opened %d docs, snapshots=%d; want 0", len(p.docs.list), emptyRun.snapshots)
		}
	})

	t.Run("zh-CN", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		h.open(t.TempDir())
		p := h.app.project

		run := &runEntry{
			id:     "run-zh",
			label:  "Serve",
			output: newOutputBuffer(runOutputMaxLines, runOutputBytes),
		}
		h.app.post(func(a *App) {
			p.build.runs = append(p.build.runs, run)
			p.build.view = run.id
			if !a.chrome.isOpen(catalogIndex[itemRun]) {
				a.reduceChrome(core.SetChromeOpen(itemRun, true))
			}
		})
		addDecodedRunOutput(t, h, run, "zh-line\n")

		line, ok := run.console.RowRect(run.output.start)
		if !ok {
			t.Fatal("first visible Run console row is not on screen")
		}
		h.rightClickAt(line)
		h.click(center(h.popupHit(h.shared("desktop.run.snapshot.menu"))))
		h.settleChain()

		d := p.docs.byPath("lithe-run-snapshot:run-zh/1")
		if d == nil {
			t.Fatal("zh-CN snapshot document was not created")
		}
		if want := "Serve（快照）"; d.name != want || d.name != h.app.text.Run.Snapshot.Tab("Serve") {
			t.Fatalf("zh-CN snapshot tab name = %q, want %q", d.name, want)
		}
		if !d.virtual || !d.view.ReadOnly() || !p.documentPinned(d) {
			t.Fatalf("zh-CN snapshot flags: virtual=%v readOnly=%v pinned=%v", d.virtual, d.view.ReadOnly(), p.documentPinned(d))
		}
	})
}
