//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestStudioTOCFoldedRowAndWindowHintRenderWithoutPanic(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DefaultViewMode = string(modeSplit)
	w := &previewWindow{
		m:             &module{settings: store},
		wakes:         new(app.Invalidator),
		lang:          i18n.Chinese,
		outlinePinned: true,
	}
	w.initHandlers()
	src := strings.Join([]string{
		"# 指南",
		"",
		"简介段落。",
		"",
		"## 安装",
		"",
		"安装说明。",
		"",
		"### 子步骤",
		"",
		"子步骤正文。",
		"",
		"## 配置",
		"",
		"配置正文。",
		"",
	}, "\n")
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: src})
	w.ensureTOC()
	if len(w.toc.nodes) < 4 {
		t.Fatalf("nodes = %d, want >= 4", len(w.toc.nodes))
	}
	// Fold "## 安装" (which contains "### 子步骤") before rendering the pinned TOC.
	w.toggleBodySectionFold(1)
	w.ensureTOC()
	if len(w.toc.hidden) == 0 {
		t.Fatal("expected hidden blocks after folding section body")
	}

	cfg := w.config()
	cfg.Width, cfg.Height = 1200, 800
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		t.Fatalf("frame with folded TOC badge failed: %v", err)
	}
	if _, err := session.Locate(tr(w.lang, "outline.sectionFoldedHint")); err != nil {
		t.Fatalf("folded TOC badge button missing interactive identity: %v", err)
	}

	// Jumping to the child heading inside the folded section must unfold and re-render cleanly.
	w.jumpHeading(2)
	if err := session.Frame(); err != nil {
		t.Fatalf("frame after jump-to-folded failed: %v", err)
	}
	if len(w.toc.hidden) != 0 {
		t.Fatalf("hidden blocks remain after jump unfold: %v", w.toc.hidden)
	}

	// Exercise the large-file window range help button (> 20000 lines) so its Tooltip identity is covered too.
	var big strings.Builder
	big.WriteString("# Large\n\n")
	for range 20010 {
		big.WriteString("line\n")
	}
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "large.md", Version: 2, Text: big.String()})
	if err := session.Frame(); err != nil {
		t.Fatalf("frame with large-file TOC window help failed: %v", err)
	}
	if _, err := session.Locate(tr(w.lang, "outline.windowRangeHelp")); err != nil {
		t.Fatalf("large-file window help button missing interactive identity: %v", err)
	}
}

func TestStudioTOCNumberedSearchInFoldedSection(t *testing.T) {
	for _, tc := range []struct {
		lang             i18n.Language
		name, query, src string
	}{
		{i18n.English, "en", "Shortcuts", "# Workspace guide\n\nBrowse your projects and configure the editor.\n\n## Editor\n\nChoose the font and theme.\n\n### Shortcuts\n\nCustomize keyboard bindings.\n\n## Project tree\n\nBrowse files and folders.\n"},
		{i18n.Chinese, "zh", "快捷键", "# 工作区指南\n\n浏览项目，配置编辑器。\n\n## 编辑器\n\n选择字体与主题。\n\n### 快捷键\n\n自定义按键绑定。\n\n## 项目树\n\n浏览文件和文件夹。\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := loadSettingsStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			store.data.DefaultViewMode = string(modeSplit)
			w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: tc.lang}
			w.initHandlers()
			w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: tc.src})
			w.outlinePinned = true
			cfg := w.config()
			cfg.Width, cfg.Height = 1280, 620
			s, err := headless.Open(cfg, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			s.SetSystemAppearance(app.AppearanceLight)
			check(s.Frame())
			check(s.ClickLabel(tr(w.lang, "outline.numbering")))
			check(s.Frame())
			w.ensureTOC()
			if len(w.toc.nodes) != 4 || w.headingStyleFor(w.toc.nodes[2].BlockIndex).Prefix != "1.1.1" {
				t.Fatalf("heading numbering did not take effect: %+v", w.toc.nodes)
			}
			child := w.toc.nodes[2].BlockIndex
			if _, visible := w.view.BlockAnchorTop(child); !visible {
				t.Fatal("child missing before folding")
			}
			w.toggleBodySectionFold(1)
			w.toc.filter = tc.query
			capture := func(theme string) {
				t.Helper()
				check(s.Frame())
				check(s.Frame())
				if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
					check(s.Screenshot(filepath.Join(dir, "toc-"+theme+"-"+tc.name+".png")))
				}
			}
			capture("light")
			if _, visible := w.view.BlockAnchorTop(child); visible {
				t.Fatal("folded result still laid out")
			}
			if w.toc.matchCount != 1 || !w.blockHidden(w.toc.nodes[2].BlockIndex) {
				t.Fatalf("search did not preserve the body fold: %d matches, hidden %v", w.toc.matchCount, w.toc.hidden)
			}
			s.SetSystemAppearance(app.AppearanceDark)
			capture("dark")
			w.jumpHeading(2)
			check(s.Frame())
			if _, visible := w.view.BlockAnchorTop(child); !visible {
				t.Fatal("jump did not restore the hidden heading in the preview")
			}
			if len(w.toc.hidden) != 0 || w.toc.filter != tc.query {
				t.Fatalf("jump lost the query or left the result hidden: %q, %v", w.toc.filter, w.toc.hidden)
			}
		})
	}
}
