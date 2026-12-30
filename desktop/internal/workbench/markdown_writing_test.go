package workbench

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestMarkdownWritingModesAndAsyncStatusBarStats(t *testing.T) {
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{
		Theme:                  "dark",
		Language:               "zh-Hans",
		MarkdownNativePreview:  true,
		MarkdownFocusMode:      true,
		MarkdownTypewriterMode: true,
	}); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Store:     prefs,
		Kernel:    &testKernel{Client: core.NewClient()},
		Languages: []string{"zh-Hans"},
	})
	h.app.markdownStats.debounceFunc = func(int) time.Duration { return 0 }

	const doc = "---\ntitle: 测试文档\n---\n\n# 标题 Heading\n\n第一段中文 with English words.\n\n```go\nfunc ignored() {}\n```\n\n第二段末尾。\n"
	d := openMarkdown(t, h, doc)
	h.settle()

	// Both focus and typewriter modes apply to the editable Markdown source view.
	pres := h.app.documentEditorPresentation(d)
	if !pres.FocusMode || !pres.TypewriterMode {
		t.Fatalf("Markdown presentation = %+v, want FocusMode and TypewriterMode enabled", pres)
	}

	// Non-Markdown code file must not inherit Markdown writing modes.
	codePath := filepath.Join(h.app.project.root, "main.go")
	if err := os.WriteFile(codePath, []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openFile(h.app.project, codePath)
	h.settle()
	codeDoc := h.app.project.docs.byPath(codePath)
	if codeDoc == nil {
		t.Fatal("main.go did not open")
	}
	codePres := h.app.documentEditorPresentation(codeDoc)
	if codePres.FocusMode || codePres.TypewriterMode {
		t.Fatalf("non-Markdown presentation leaked writing modes: %+v", codePres)
	}

	// Switch back to the Markdown document and await async Core markdown.stats.
	h.app.openFile(h.app.project, d.path)
	h.settle()
	h.await("markdown stats ready", func() bool {
		return h.app.markdownStats.ready && h.app.markdownStats.stats.CJKChars == 12
	})
	got := h.app.markdownStats.stats
	if got.CJKChars != 12 || got.EnglishWords != 4 || got.Paragraphs != 2 || got.CodeLines != 3 {
		t.Fatalf("unexpected Core markdown stats: %+v", got)
	}

	lang := h.app.language()
	wantSummary := i18n.SharedFormat(lang, "desktop.markdown.statsSummary", map[string]string{
		"cjk":   strconv.Itoa(got.CJKChars),
		"en":    strconv.Itoa(got.EnglishWords),
		"chars": strconv.Itoa(got.Chars),
		"paras": strconv.Itoa(got.Paragraphs),
	})
	h.await("status bar summary", func() bool {
		for _, lbl := range h.driver.Snapshot().Labels {
			if strings.Contains(lbl.Value, wantSummary) {
				return true
			}
		}
		return false
	})

	// Click status bar stats item to open the details popover and toggle ⓘ counting rules.
	title := i18n.Shared(lang, "desktop.markdown.statsTitle")
	h.click(center(h.hitLabeled(title)))
	h.await("stats popover", func() bool {
		return h.app.markdownStats.open && controlShown(h, i18n.Shared(lang, "desktop.markdown.statsMethodTitle"))
	})
	h.click(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.statsMethodTitle"))))
	h.await("stats method text", func() bool {
		return h.app.markdownStats.methodOpen
	})
}
