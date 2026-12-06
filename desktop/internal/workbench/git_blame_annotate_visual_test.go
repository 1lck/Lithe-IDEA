//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualGitBlameAnnotate(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en-US"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				visualGitBlameAnnotate(t, out, theme, language)
			})
		}
	}
}

func visualGitBlameAnnotate(t *testing.T, out, theme, language string) {
	t.Helper()
	const source = `package server

import (
	"context"
	"net/http"
	"time"
)

// Handler serves incoming workspace requests with bounded timeouts.
type Handler struct {
	timeout time.Duration
	mux     *http.ServeMux
}

func NewHandler(timeout time.Duration) *Handler {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Handler{
		timeout: timeout,
		mux:     http.NewServeMux(),
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	h.mux.ServeHTTP(w, r.WithContext(ctx))
}
`
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "BlameAnnotateSample")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "handler.go")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1040, 660
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("expected handler.go to open")
	}
	h.app.focusDocument(d.id)

	now := time.Now()
	tOld := now.Add(-240 * 24 * time.Hour).Unix()
	tMid := now.Add(-45 * 24 * time.Hour).Unix()
	tRecent := now.Add(-3 * 24 * time.Hour).Unix()
	tNewest := now.Add(-2 * time.Hour).Unix()

	const (
		hashOld     = "1a2b3c4d5e6f78901a2b3c4d5e6f78901a2b3c4d"
		hashMid     = "7f8e9d0c1b2a34567f8e9d0c1b2a34567f8e9d0c"
		hashRecent  = "c4d5e6f7a8b90123c4d5e6f7a8b90123c4d5e6f7"
		hashNewest  = "e9f0a1b2c3d45678e9f0a1b2c3d45678e9f0a1b2"
		hashUncomm  = "0000000000000000000000000000000000000000"
	)

	var blameLines []core.GitBlameLine
	addRange := func(from, to int, hash, author string, ts int64) {
		for line := from; line <= to; line++ {
			blameLines = append(blameLines, core.GitBlameLine{
				Line:       line,
				Hash:       hash,
				AuthorName: author,
				AuthorTime: ts,
			})
		}
	}
	addRange(1, 7, hashOld, "Linus Chen", tOld)
	addRange(8, 13, hashMid, "Maya Patel", tMid)
	addRange(14, 22, hashRecent, "Alex Rivera", tRecent)
	addRange(23, 25, hashUncomm, "Not Committed Yet", tNewest)
	addRange(26, 29, hashNewest, "Alex Rivera", tNewest)

	p.blame.details = map[string]core.GitCommitDetail{
		hashRecent: {
			Commit: core.GitCommit{
				Hash:       hashRecent,
				ShortHash:  shortHash(hashRecent),
				AuthorName: "Alex Rivera",
				Subject:    "feat(server): add default request timeout fallback in NewHandler",
			},
			Body: "Ensures callers passing a zero duration still receive a bounded 15s timeout so slow handlers cannot leak goroutines.",
		},
	}
	p.blame.subjects = map[string]string{
		hashRecent: p.blame.details[hashRecent].Commit.Subject,
	}

	d.annotate.active = true
	d.annotate.blocks = buildBlameAnnotateBlocks(blameLines)
	h.app.applyBlameAnnotate(d)
	h.redraw()

	// Hover over line 16 (inside hashRecent block) to show both the same-commit gutter highlight
	// and the floating commit preview card.
	lineTop := d.view.LineTop(15)
	if err := h.driver.Move(d.lastArea.X+90, lineTop+d.view.LineHeight()/2); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if err := session.Screenshot(filepath.Join(out, "git-blame-annotate-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
}
