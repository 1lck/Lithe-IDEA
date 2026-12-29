package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestOpenFilesSearchCoversUnsavedProjectScratchAndExternalFiles(t *testing.T) {
	root := t.TempDir()
	extDir := t.TempDir()
	projectFile := filepath.Join(root, "in_project.txt")
	unopenedFile := filepath.Join(root, "unopened.txt")
	externalFile := filepath.Join(extDir, "external.txt")
	if err := os.WriteFile(projectFile, []byte("disk only text\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unopenedFile, []byte("batchToken unopened\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(externalFile, []byte("outside batchToken here\n"), 0600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.searchView.delay = 0
	h.open(root)
	p := h.app.project

	h.app.openFile(p, projectFile)
	h.await("project file opened", func() bool { return p.docs.byPath(projectFile) != nil })
	projDoc := p.docs.byPath(projectFile)
	if !projDoc.view.ApplyEdit(editorview.Edit{StartLine: 0, StartColumn: 0, EndLine: 1, EndColumn: 0, Text: "unsaved line\n  😀 batchToken match\n"}, true) {
		t.Fatal("failed to edit project document")
	}

	h.app.openFile(p, externalFile)
	h.await("external file opened", func() bool { return p.docs.byPath(externalFile) != nil })
	extDoc := p.docs.byPath(externalFile)

	h.app.newScratch(p)
	var scratchDoc *document
	for _, doc := range p.docs.list {
		if doc.scratch {
			scratchDoc = doc
		}
	}
	if scratchDoc == nil {
		t.Fatal("scratch document did not open")
	}
	if !scratchDoc.view.ApplyEdit(editorview.Edit{Text: "scratch batchToken one\nscratch batchToken two\n"}, true) {
		t.Fatal("failed to edit scratch document")
	}

	// Open Find in Files directly in openFiles scope so disk watch and index warm never start.
	h.app.searchView.scopeMode = "openFiles"
	h.app.openFindInFiles(p, false)
	h.app.searchView.query.SetText("batchToken")
	h.settleChain()
	h.await("open files search finishes", func() bool {
		return !p.search.loading && len(p.search.matches) == 4 && len(p.search.presentation.Rows) == 7
	})

	if p.search.watchAttached || p.search.indexUsed {
		t.Fatalf("openFiles search must not attach disk watch or mark indexUsed: watchAttached=%v indexUsed=%v",
			p.search.watchAttached, p.search.indexUsed)
	}
	if p.search.counts == nil || p.search.counts.Files != 3 || p.search.counts.Lines != 4 || p.search.counts.Occurrences != 4 {
		t.Fatalf("counts = %+v, want Files=3 Lines=4 Occurrences=4", p.search.counts)
	}
	seenPaths := map[string]bool{}
	for _, match := range p.search.matches {
		seenPaths[match.Path] = true
		if match.Path == "unopened.txt" {
			t.Fatalf("unopened disk file leaked into openFiles results: %+v", p.search.matches)
		}
	}
	if len(seenPaths) != 3 {
		t.Fatalf("matched paths = %v, want 3 open files", seenPaths)
	}

	// Opening the project match moves selection and caret to exact UTF-16 column after emoji.
	var projMatch core.WorkspaceSearchMatch
	foundProj := false
	for _, match := range p.search.matches {
		if match.Path == "in_project.txt" {
			projMatch = match
			foundProj = true
		}
	}
	if !foundProj {
		t.Fatal("missing project file match")
	}
	h.app.openSearchResult(p, projMatch)
	h.settleChain()
	if p.selectedDocument(p.docs.group) != projDoc {
		t.Fatal("openSearchResult did not select project document")
	}
	gotLine, gotCol := projDoc.view.CaretUTF16()
	wantCol := len(utf16.Encode([]rune("  😀 ")))
	if gotLine != 1 || gotCol != wantCol {
		t.Fatalf("caret = (%d,%d), want (1,%d)", gotLine, gotCol, wantCol)
	}

	// Opening a scratch match selects the scratch tab and lands on the matched line/column.
	var scratchMatch core.WorkspaceSearchMatch
	foundScratch := false
	for _, match := range p.search.matches {
		if match.Path == scratchDoc.path && match.Line != nil && *match.Line == 2 {
			scratchMatch = match
			foundScratch = true
		}
	}
	if !foundScratch {
		t.Fatal("missing scratch file match")
	}
	h.app.openSearchResult(p, scratchMatch)
	h.settleChain()
	if p.selectedDocument(p.docs.group) != scratchDoc {
		t.Fatal("openSearchResult did not select scratch document")
	}
	sLine, sCol := scratchDoc.view.CaretUTF16()
	if sLine != 1 || sCol != len("scratch ") {
		t.Fatalf("scratch caret = (%d,%d), want (1,%d)", sLine, sCol, len("scratch "))
	}

	// Live scratch edit refreshes results automatically.
	if !scratchDoc.view.ApplyEdit(editorview.Edit{StartLine: 0, StartColumn: 0, EndLine: 2, EndColumn: 0, Text: "scratch edited without token\n"}, true) {
		t.Fatal("failed to update scratch document")
	}
	h.settleChain()
	h.await("open files search refreshes after scratch edit", func() bool {
		return !p.search.loading && len(p.search.matches) == 2 && p.search.counts != nil && p.search.counts.Files == 2
	})

	// Closing documents refreshes results and eventually shows noOpenFiles message.
	h.app.removeDocument(p, scratchDoc)
	h.app.removeDocument(p, extDoc)
	h.app.removeDocument(p, projDoc)
	h.settleChain()
	lang := h.app.language()
	noOpen := i18n.Shared(lang, "desktop.search.noOpenFiles")
	h.await("noOpenFiles notice shown", func() bool {
		return h.shows(noOpen)
	})
	if projectHint := i18n.Shared(lang, "native.searchAcrossTheProject"); h.shows(projectHint) {
		t.Fatalf("empty openFiles scope must not show %q alongside %q", projectHint, noOpen)
	}
}

func TestSearchEmptyScopeOmitsProjectPlaceholder(t *testing.T) {
	for _, tc := range []struct {
		mode string
		key  string
	}{
		{mode: "openFiles", key: "desktop.search.noOpenFiles"},
		{mode: "module", key: "desktop.search.noModules"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			// Start each scope with its own window and query. Reopening an
			// already visible pane with unchanged text need not queue a frame.
			root := t.TempDir()
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			h.app.searchView.delay = 0
			h.open(root)
			p := h.app.project
			lang := h.app.language()
			projectHint := i18n.Shared(lang, "native.searchAcrossTheProject")

			h.app.openFindInFiles(p, false)
			h.app.searchView.scopeMode = tc.mode
			h.app.searchView.query.SetText("needle")
			h.app.invalidator.Invalidate()
			h.settleChain()
			want := i18n.Shared(lang, tc.key)
			h.await(tc.key+" shown", func() bool { return h.shows(want) })
			if h.shows(projectHint) {
				t.Fatalf("scope %q must not show %q alongside %q", tc.mode, projectHint, want)
			}
			if len(p.search.matches) != 0 || p.search.loading {
				t.Fatalf("scope %q should stay idle with no targets: loading=%v matches=%d", tc.mode, p.search.loading, len(p.search.matches))
			}
		})
	}
}

func TestOpenFilesSearchSupportsOptionsAndDisablesUnsupportedControls(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(file, []byte("Alpha\nalpha\nprealpha\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.searchView.delay = 0
	h.open(root)
	p := h.app.project
	h.app.openFile(p, file)
	h.await("notes.txt opened", func() bool { return p.docs.byPath(file) != nil })

	h.app.openFindInFiles(p, false)
	h.app.searchView.scopeMode = "openFiles"
	h.app.searchView.mask.SetText("*.go")
	h.app.searchView.query.SetText("Alpha")
	h.app.searchView.matchCase = true
	h.app.searchView.wholeWords = true
	h.settleChain()
	h.await("filtered open files search", func() bool {
		return !p.search.loading && len(p.search.matches) == 1
	})
	if p.search.matches[0].Line == nil || *p.search.matches[0].Line != 1 {
		t.Fatalf("matches = %+v, want only line 1", p.search.matches)
	}

	h.app.searchView.matchCase = false
	h.app.searchView.wholeWords = false
	h.app.searchView.regex = true
	h.app.searchView.query.SetText("^pre[a-z]+$")
	h.settleChain()
	h.await("regex open files search", func() bool {
		return !p.search.loading && len(p.search.matches) == 1 && p.search.matches[0].Line != nil && *p.search.matches[0].Line == 3
	})

	// Replace shortcut switches away from openFiles so Replace in Files stays usable.
	h.app.openFindInFiles(p, true)
	if h.app.searchView.scopeMode != "project" || !h.app.searchView.replaceOpen {
		t.Fatalf("scopeMode=%q replaceOpen=%v, want project & true", h.app.searchView.scopeMode, h.app.searchView.replaceOpen)
	}
	h.app.searchView.scopeMode = "openFiles"
	h.settleChain()
	lang := h.app.language()
	maskLabel := i18n.Shared(lang, "native.fileMask")
	replaceLabel := h.app.text.Search.ReplaceToggle
	var maskDisabled, replaceDisabled bool
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == maskLabel && !hit.IsLabel {
			maskDisabled = hit.Disabled
		}
		if hit.Label == replaceLabel && !hit.IsLabel {
			replaceDisabled = hit.Disabled
		}
	}
	if !maskDisabled {
		t.Fatal("file mask field must be disabled in openFiles scope")
	}
	if !replaceDisabled {
		t.Fatal("replace toggle button must be disabled in openFiles scope")
	}

	// Disk-only checkboxes in the options popover must be disabled too.
	optBtnLabel := i18n.Shared(lang, "native.searchOptions")
	h.clickLabeled(optBtnLabel)
	h.settleChain()
	for _, key := range []string{"desktop.search.includeIgnored", "desktop.search.includeGenerated", "desktop.search.followSymlinks"} {
		label := i18n.Shared(lang, key)
		found := false
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == label && !hit.IsLabel {
				found = true
				if !hit.Disabled {
					t.Fatalf("option %s must be disabled in openFiles scope", key)
				}
			}
		}
		if !found {
			t.Fatalf("option %s not found in popover (optionsOpen=%v)", key, h.app.searchView.optionsOpen)
		}
	}
}

type recordingBatchKernel struct {
	*testKernel
	mu          sync.Mutex
	batchSizes  []int
	failNextErr error
}

func (k *recordingBatchKernel) SearchTextBatch(ctx context.Context, request core.SearchTextBatchRequest) ([]core.SearchTextBatchFile, error) {
	k.mu.Lock()
	k.batchSizes = append(k.batchSizes, len(request.Files))
	err := k.failNextErr
	k.failNextErr = nil
	k.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return k.testKernel.SearchTextBatch(ctx, request)
}

func TestOpenFilesSearchChunksLargeBatchesSkipsOversizedAndLogsFailure(t *testing.T) {
	root := t.TempDir()
	k := &recordingBatchKernel{testKernel: &testKernel{Client: core.NewClient()}}
	logger := &treeRecordingLog{}
	h := newHarness(t, k)
	h.app.logSink = logger
	h.app.searchView.delay = 0
	h.app.searchPreferences = core.SearchPreferences{MaxFileBytes: 1024}
	limit := 50
	h.app.settings.EditorTabLimit = &limit
	h.open(root)
	p := h.app.project

	// Place 35 small open documents (> 32 batch limit) with 2 hits each so all batches run
	// without hitting the 200-row cap, plus 1 oversized document (> 1024 bytes).
	for i := range 35 {
		path := filepath.Join(root, fmt.Sprintf("f%02d.txt", i))
		content := "needle line one\nneedle line two\n"
		h.app.placeDocumentAs(p, path, filepath.Base(path), editorview.Prepare([]byte(content)), nil, "", false)
	}
	bigPath := filepath.Join(root, "big.txt")
	h.app.placeDocumentAs(p, bigPath, "big.txt", editorview.Prepare([]byte("needle "+strings.Repeat("x", 2048))), nil, "", false)
	if len(p.docs.list) != 36 {
		t.Fatalf("open docs = %d, want 36", len(p.docs.list))
	}

	h.app.searchView.scopeMode = "openFiles"
	h.app.openFindInFiles(p, false)
	h.app.searchView.query.SetText("needle")
	h.settleChain()
	h.await("chunked openFiles search finishes", func() bool {
		return !p.search.loading && len(p.search.matches) == 70
	})

	k.mu.Lock()
	sizes := append([]int(nil), k.batchSizes...)
	k.mu.Unlock()
	if len(sizes) != 2 || sizes[0] != core.SearchTextBatchMaxFiles || sizes[1] != 3 {
		t.Fatalf("batchSizes = %v, want [32 3]", sizes)
	}
	if p.search.counts == nil || p.search.counts.Files != 35 || p.search.counts.Lines != 70 || p.search.counts.Occurrences != 70 {
		t.Fatalf("counts = %+v, want Files=35 Lines=70 Occurrences=70", p.search.counts)
	}
	for _, match := range p.search.matches {
		if match.Path == "big.txt" {
			t.Fatal("oversized file should have been skipped")
		}
	}

	// Verify truncation at searchMaxResults (200) leaves counts nil.
	extraPath := filepath.Join(root, "many.txt")
	h.app.placeDocumentAs(p, extraPath, "many.txt", editorview.Prepare([]byte(strings.Repeat("needle\n", 140))), nil, "", false)
	h.await("truncated openFiles search finishes", func() bool {
		return !p.search.loading && len(p.search.matches) == searchMaxResults
	})
	if p.search.counts != nil {
		t.Fatalf("counts = %+v, want nil when truncated at %d rows", p.search.counts, searchMaxResults)
	}

	// Verify failures set s.failed and record operationFailed event.
	k.mu.Lock()
	k.failNextErr = errors.New("boom")
	k.mu.Unlock()
	h.app.refreshProjectSearch(p)
	h.settleChain()
	h.await("failure recorded", func() bool {
		return !p.search.loading && p.search.failed
	})
	if !hasFailedEvent(logger, operationFailedEvent, "workspace_search_open_files") {
		t.Fatalf("expected operation_failed log for workspace_search_open_files, got %+v", loggedEvents(logger, operationFailedEvent))
	}
}

func TestOpenFilesSearchWorksInRemoteWorkspaceWithoutSession(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	h.app.searchView.delay = 0
	k.put(remoteTestReadme, "# Project\nfind remoteToken\n")
	p := h.openRemoteTestProject(t)
	h.awaitWatching(p)

	docPath := filepath.Join(p.root, "README.md")
	h.app.placeDocumentAs(p, docPath, "README.md", editorview.Prepare([]byte("hello remoteToken\n")), nil, "", false)
	p.remote.binding.Detach()

	h.app.openFindInFiles(p, false)
	h.app.searchView.scopeMode = "openFiles"
	h.app.searchView.query.SetText("remoteToken")
	h.settleChain()
	h.await("remote openFiles search succeeds offline", func() bool {
		return !p.search.loading && len(p.search.matches) == 1 && !p.search.failed
	})
	if p.search.matches[0].Path != "README.md" {
		t.Fatalf("matches = %+v, want README.md", p.search.matches)
	}
}

func TestOpenFilesBatchPreviewTruncationAndUTF16Ranges(t *testing.T) {
	indented, ranges := openFilesBatchPreview("  \t😀 target", []core.SearchNameRange{{Start: 6, Length: 6}})
	if indented != "😀 target" {
		t.Fatalf("indented = %q, want %q", indented, "😀 target")
	}
	if want := []core.SearchNameRange{{Start: 3, Length: 6}}; !reflect.DeepEqual(ranges, want) {
		t.Fatalf("indented ranges = %+v, want %+v", ranges, want)
	}

	prefix := strings.Repeat("a", 300)
	suffix := strings.Repeat("b", 220)
	longLine := prefix + "😀MATCH" + suffix
	startUTF16 := len(utf16.Encode([]rune(prefix + "😀")))
	preview, previewRanges := openFilesBatchPreview(longLine, []core.SearchNameRange{{Start: startUTF16, Length: 5}})
	if !strings.HasPrefix(preview, "…") || !strings.HasSuffix(preview, "…") {
		t.Fatalf("preview = %q, want leading and trailing ellipsis", preview)
	}
	if len(previewRanges) != 1 {
		t.Fatalf("previewRanges = %+v, want 1 range", previewRanges)
	}
	spans := utf16Spans(preview, previewRanges)
	if len(spans) != 1 || preview[spans[0][0]:spans[0][1]] != "MATCH" {
		got := ""
		if len(spans) > 0 {
			got = preview[spans[0][0]:spans[0][1]]
		}
		t.Fatalf("projected highlight = %q (spans=%v, preview=%q), want MATCH", got, spans, preview)
	}
	if got := len([]rune(preview)); got > openFilesPreviewMaxRunes+2 {
		t.Fatalf("preview rune len = %d, want <= %d", got, openFilesPreviewMaxRunes+2)
	}
}
