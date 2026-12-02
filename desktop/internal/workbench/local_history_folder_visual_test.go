//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualFolderHistory captures the project's Local History after a few saves and the
// deletion of a folder from the tree: the deletion's batch is selected, its files are marked
// deleted, and Restore All Deleted is offered (#2631).
func TestVisualFolderHistory(t *testing.T) {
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
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 820
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				root := filepath.Join(t.TempDir(), "HistoryDemo")
				writeTreeFiles(t, root, "README.md", "src/main.go", "src/legacy/parser.go", "src/legacy/lexer.go", "src/legacy/tokens.go")
				for name, text := range map[string]string{
					"src/legacy/lexer.go":  "package legacy\n\n// Lexer splits the source into tokens.\ntype Lexer struct {\n\tsrc  []rune\n\tpos  int\n\tline int\n}\n\n// NewLexer reads src from the start.\nfunc NewLexer(src string) *Lexer {\n\treturn &Lexer{src: []rune(src), line: 1}\n}\n\n// Next returns the next token, or EOF at the end.\nfunc (l *Lexer) Next() Token {\n\tl.skipSpace()\n\tif l.pos >= len(l.src) {\n\t\treturn Token{Kind: EOF, Line: l.line}\n\t}\n\treturn l.scan()\n}\n",
					"src/legacy/parser.go": "package legacy\n\n// Parser builds the syntax tree.\ntype Parser struct{ lexer *Lexer }\n",
					"src/legacy/tokens.go": "package legacy\n\n// Kind is a token's kind.\ntype Kind int\n\nconst (\n\tEOF Kind = iota\n\tIdent\n\tNumber\n)\n",
				} {
					if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				p := h.openTree(t, root)
				main := filepath.Join(root, "src", "main.go")
				h.app.recordLocalHistory(p, main, "save", historyTexts{
					before: []byte("package main\n"),
					after:  []byte("package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n"),
				})
				h.settleChain()
				stubTreeTrash(t)
				h.app.removeTreeItems(p, []string{"src/legacy"}, false)
				h.settleChain()
				h.app.openFolderHistory(p, "")
				h.await("the project's changes", func() bool {
					history := &p.folderHistory
					return !history.loading && len(history.events) >= 2 && history.previewReady
				})
				h.settle()
				h.settle()
				if !h.shows(h.shared("desktop.history.folder.title")) {
					t.Fatal("the folder history dialog is not shown")
				}
				if err := session.Screenshot(filepath.Join(out, "folder-local-history-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
