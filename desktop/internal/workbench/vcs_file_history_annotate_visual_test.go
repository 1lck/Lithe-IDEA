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

func TestVisualVcsFileHistoryAndAnnotate(t *testing.T) {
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
				visualVcsFileHistoryAndAnnotate(t, out, theme, language)
			})
		}
	}
}

func visualVcsFileHistoryAndAnnotate(t *testing.T, out, theme, language string) {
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
	root := filepath.Join(t.TempDir(), "VcsAnnotateSample")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "handler.go")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1200, 820
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.open(root)
	p := h.app.project

	window := vcsWindow{PluginID: "dev.lithe.test.vcs-visual", Vcs: "fakevcs", DisplayName: "Test VCS"}
	h.app.setPluginTools(nil, []vcsWindow{window})
	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{{ID: "", Vcs: window.Vcs, Path: root}}
	id := vcsItemID(&window)
	view := p.vcs.view(id)
	view.root = ""
	view.tab = vcsTabHistory
	view.capabilities = map[string]int{
		core.VcsCapabilityHistory:     0,
		core.VcsCapabilityFileHistory: 0,
		core.VcsCapabilityAnnotate:    0,
	}

	now := time.Now()
	dOld := now.Add(-240 * 24 * time.Hour).UTC().Format(time.RFC3339)
	dMid := now.Add(-45 * 24 * time.Hour).UTC().Format(time.RFC3339)
	dRecent := now.Add(-3 * 24 * time.Hour).UTC().Format(time.RFC3339)
	dNewest := now.Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	strPtr := func(s string) *string { return &s }
	loc := "https://vcs.example.invalid/trunk"

	state := view.rootView("")
	state.status = &core.VcsStatusReply{
		Head: core.VcsHead{Revision: &core.VcsRevision{ID: "7", Display: "r7"}, Location: &loc},
		Changes: []core.VcsChange{
			{Path: "handler.go", Status: "modified"},
		},
	}
	state.historyPath = "handler.go"
	state.historyLoaded = true
	state.history = []core.VcsHistoryEntry{
		{
			Revision: core.VcsRevision{ID: "7", Display: "r7", Kind: "number"},
			Author:   strPtr("Maya Patel"),
			Date:     &dNewest,
			Message:  "refactor(server): simplify ServeHTTP context forwarding",
			Changes:  []core.VcsChange{{Path: "handler.go", Status: "modified"}},
		},
		{
			Revision: core.VcsRevision{ID: "6", Display: "r6", Kind: "number"},
			Author:   strPtr("Alex Rivera"),
			Date:     &dRecent,
			Message:  "feat(server): add default request timeout fallback in NewHandler\nEnsures callers passing zero duration still receive a bounded 15s timeout.",
			Changes:  []core.VcsChange{{Path: "handler.go", Status: "modified"}},
		},
		{
			Revision: core.VcsRevision{ID: "5", Display: "r5", Kind: "number"},
			Author:   strPtr("Linus Chen"),
			Date:     &dOld,
			Message:  "chore(server): initial HTTP handler package layout",
			Changes:  []core.VcsChange{{Path: "handler.go", Status: "added"}},
		},
	}
	state.revision = 1
	view.revisions.Select(1)

	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("expected handler.go to open")
	}
	h.app.selectDocument(p, d.id)
	h.app.focusDocument(d.id)

	lines := make([]*string, 29)
	for i := range lines {
		line := i + 1
		switch {
		case line <= 7:
			lines[i] = strPtr("5")
		case line <= 13:
			lines[i] = strPtr("4")
		case line <= 22:
			lines[i] = strPtr("6")
		case line <= 25:
			lines[i] = nil
		default:
			lines[i] = strPtr("7")
		}
	}
	reply := &core.VcsAnnotateReply{
		Revisions: []core.VcsAnnotationRevision{
			{Revision: core.VcsRevision{ID: "5", Display: "r5", Kind: "number"}, Author: strPtr("Linus Chen"), Date: &dOld},
			{Revision: core.VcsRevision{ID: "4", Display: "r4", Kind: "number"}, Author: strPtr("Maya Patel"), Date: &dMid},
			{
				Revision: core.VcsRevision{ID: "6", Display: "r6", Kind: "number"},
				Author:   strPtr("Alex Rivera"),
				Date:     &dRecent,
				Message:  "feat(server): add default request timeout fallback in NewHandler\nEnsures callers passing zero duration still receive a bounded 15s timeout.",
			},
			{Revision: core.VcsRevision{ID: "7", Display: "r7", Kind: "number"}, Author: strPtr("Alex Rivera"), Date: &dNewest, Message: "refactor(server): simplify ServeHTTP context forwarding"},
		},
		Lines: lines,
	}

	d.annotate.active = true
	d.annotate.providerVcs = window.Vcs
	d.annotate.providerName = window.DisplayName
	d.annotate.providerItemID = id
	d.annotate.providerRootID = ""
	d.annotate.providerRel = "handler.go"
	d.annotate.blocks = buildVcsAnnotateBlocks(reply)
	h.app.applyBlameAnnotate(d)
	h.chromeAction(core.SetChromeOpen(id, true))
	h.settle()
	h.redraw()

	// Hover over committed revision block (line index 15 = r6) to show hover preview card + gutter highlights
	// above the open file-history tool window.
	lineTop := d.view.LineTop(15)
	if err := h.driver.Move(d.lastArea.X+90, lineTop+d.view.LineHeight()/2); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if err := session.Screenshot(filepath.Join(out, "vcs-file-history-annotate-"+theme+"-"+language+".png")); err != nil {
		t.Fatal(err)
	}
}
