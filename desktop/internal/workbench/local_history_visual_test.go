//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualLocalHistory captures the Local History window of one file after a few saves, one of
// them labelled: an older snapshot is selected and the editor's Diff page compares it with the
// current text side by side (#2631).
func TestVisualLocalHistory(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	versions := []string{
		"package legacy\n\n// Lexer splits the source into tokens.\ntype Lexer struct {\n\tsrc []rune\n\tpos int\n}\n\n// Next returns the next token.\nfunc (l *Lexer) Next() Token {\n\treturn l.scan()\n}\n",
		"package legacy\n\n// Lexer splits the source into tokens.\ntype Lexer struct {\n\tsrc  []rune\n\tpos  int\n\tline int\n}\n\n// NewLexer reads src from the start.\nfunc NewLexer(src string) *Lexer {\n\treturn &Lexer{src: []rune(src), line: 1}\n}\n\n// Next returns the next token.\nfunc (l *Lexer) Next() Token {\n\treturn l.scan()\n}\n",
		"package legacy\n\n// Lexer splits the source into tokens.\ntype Lexer struct {\n\tsrc  []rune\n\tpos  int\n\tline int\n}\n\n// NewLexer reads src from the start.\nfunc NewLexer(src string) *Lexer {\n\treturn &Lexer{src: []rune(src), line: 1}\n}\n\n// Next returns the next token, or EOF at the end.\nfunc (l *Lexer) Next() Token {\n\tl.skipSpace()\n\tif l.pos >= len(l.src) {\n\t\treturn Token{Kind: EOF, Line: l.line}\n\t}\n\treturn l.scan()\n}\n",
		"package legacy\n\n// Lexer splits the source into tokens.\ntype Lexer struct {\n\tsrc  []rune\n\tpos  int\n\tline int\n}\n\n// NewLexer reads src from the start.\nfunc NewLexer(src string) *Lexer {\n\treturn &Lexer{src: []rune(src), line: 1}\n}\n\n// Next returns the next token, or EOF at the end.\nfunc (l *Lexer) Next() Token {\n\tl.skipSpace()\n\tif l.pos >= len(l.src) {\n\t\treturn Token{Kind: EOF, Line: l.line, Col: l.col()}\n\t}\n\treturn l.scan()\n}\n",
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en-US", "zh-Hans"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				kernel := &testKernel{Client: core.NewClient()}
				h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 820
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				root := filepath.Join(t.TempDir(), "HistoryDemo")
				writeTreeFiles(t, root, "README.md", "src/legacy/lexer.go")
				path := filepath.Join(root, "src", "legacy", "lexer.go")
				if err := os.WriteFile(path, []byte(versions[len(versions)-1]), 0o600); err != nil {
					t.Fatal(err)
				}
				p := h.openTree(t, root)
				// The saves come from different hands, so the list shows who caused each one.
				h.app.pluginFacts.Store(&[]settingswindow.PluginFacts{{ID: "dev.example.agent", Name: "Codex"}})
				actors := []*core.HistoryActor{nil, historyByAutoSave, historyByPlugin("dev.example.agent"), historyByUser}
				for i := 1; i < len(versions); i++ {
					h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte(versions[i-1]), after: []byte(versions[i])}, actors[i])
					h.settleChain()
				}
				history := &p.history
				h.app.openLocalHistory(p, path)
				h.await("the snapshots", func() bool { return !history.loading && len(history.entries) >= 4 })
				storage, _ := h.app.localHistoryDirectory(root)
				entry := history.entries[1]
				if err := kernel.RenameHistory(context.Background(), storage, entry.RelativePath, entry.ID, "Before EOF"); err != nil {
					t.Fatal(err)
				}
				h.app.openLocalHistoryAt(p, path, entry.ID)
				h.await("the comparison", func() bool {
					return !history.loading && history.ready && history.diff != nil && history.diff.file != nil && !history.diff.loading
				})
				h.settle()
				h.settle()
				if !h.shows(h.app.text.History.TitleFor("lexer.go")) {
					t.Fatal("the Local History window is not shown")
				}
				if err := session.Screenshot(filepath.Join(out, "local-history-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// TestVisualDirectoryLocalHistory captures the directory Local History window after a folder
// deletion batch and a regular save, showing the grouped event list, the affected files with
// the Deleted badge, and the Diff comparing the deleted file's snapshot against empty text (#2631).
func TestVisualDirectoryLocalHistory(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en-US", "zh-Hans"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				kernel := &testKernel{Client: core.NewClient()}
				h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 820
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				root := filepath.Join(t.TempDir(), "HistoryDemo")
				writeTreeFiles(t, root, "README.md", "src/legacy/lexer.go", "src/legacy/parser.go")
				lexerPath := filepath.Join(root, "src", "legacy", "lexer.go")
				parserPath := filepath.Join(root, "src", "legacy", "parser.go")
				if err := os.WriteFile(lexerPath, []byte("package legacy\n\n// Lexer splits source into tokens.\ntype Lexer struct {\n\tsrc []rune\n}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(parserPath, []byte("package legacy\n\n// Parser builds an AST.\ntype Parser struct{}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				p := h.openTree(t, root)
				readmePath := filepath.Join(root, "README.md")
				h.app.recordLocalHistory(p, readmePath, "save", historyTexts{before: []byte("# HistoryDemo\n"), after: []byte("# HistoryDemo\n\nLocal history demo.\n")}, historyByUser)
				h.settleChain()
				stubTreeTrash(t)
				h.app.removeTreeItems(p, []string{"src/legacy"}, false)
				h.settleChain()

				history := &p.history
				h.app.openDirectoryLocalHistory(p, root)
				h.await("directory local history diff", func() bool {
					return !history.loading && len(history.events) >= 2 && history.ready && history.diff != nil && history.diff.file != nil && !history.diff.loading
				})
				h.settle()
				h.settle()
				if !h.shows(h.app.text.History.TitleFor("HistoryDemo")) {
					t.Fatal("the directory Local History window is not shown")
				}
				if err := session.Screenshot(filepath.Join(out, "local-history-directory-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
