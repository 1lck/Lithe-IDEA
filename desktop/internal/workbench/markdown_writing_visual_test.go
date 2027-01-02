//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualMarkdownFocusTypewriterAndStats(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	var sample strings.Builder
	sample.WriteString("---\ntitle: Long-form Writing Notes\n---\n\n# Chapter 1 写作笔记\n\n")
	for i := 0; i < 18; i++ {
		sample.WriteString("这是一段用于验证专注模式淡化效果与打字机模式居中的中英文混排长文段落 with cross-platform Markdown writing.\n\n")
	}
	sample.WriteString("```go\nfunc excludedCode() { println(\"not counted\") }\n```\n\n")
	sample.WriteString("当前正在编辑的末尾段落：开启专注模式后，上方上下文柔和淡化，打字机模式让末行稳稳居中便于续写。\n")

	for _, theme := range []string{"dark", "light"} {
		for _, language := range []string{"en-US", "zh-Hans"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{
					Theme:                  themeChoice(theme),
					Language:               language,
					MarkdownNativePreview:  true,
					MarkdownFocusMode:      true,
					MarkdownTypewriterMode: true,
				}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{
					Kernel:    &testKernel{Client: core.NewClient()},
					Store:     prefs,
					Languages: []string{language},
				}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1180, 688
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.app.markdownStats.debounceFunc = func(int) time.Duration { return 0 }

				d := openMarkdown(t, h, sample.String())
				lang := h.app.language()
				h.click(center(h.hitLabeled(i18n.Shared(lang, "editor.markdownSourceView"))))
				h.settle()
				h.await("stats ready", func() bool { return h.app.markdownStats.ready })

				// Place caret at the last paragraph and type one character so typewriter centers the last line.
				end := d.view.TextSnapshot().Len()
				h.click(center(editorRect(h, d)))
				d.view.SetSelection(end, end)
				if err := session.Type("。"); err != nil {
					t.Fatal(err)
				}
				h.settle()
				if err := session.Screenshot(filepath.Join(out, "writing-focus-typewriter-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}

				// Open status bar stats popover + ⓘ counting rules explanation.
				h.click(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.statsTitle"))))
				h.await("stats popover", func() bool { return h.app.markdownStats.open })
				h.click(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.statsMethodTitle"))))
				h.await("stats method", func() bool { return h.app.markdownStats.methodOpen })
				if err := session.Advance(300 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
				h.settle()
				if err := session.Screenshot(filepath.Join(out, "writing-stats-popover-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
