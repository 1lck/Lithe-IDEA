//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func newVisualSessionHarness(t *testing.T, prefsDir, theme string) (*harness, *headless.Session) {
	t.Helper()
	prefs := store.At(prefsDir)
	if _, err := os.Stat(filepath.Join(prefsDir, settingsFile)); os.IsNotExist(err) {
		if err := prefs.Save(settingsFile, map[string]string{
			"theme":                  theme,
			"projectOpenDestination": "thisWindow",
		}); err != nil {
			t.Fatal(err)
		}
	}
	var session *headless.Session
	h := newHarnessWithDriver(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     prefs,
		Languages: []string{"zh-Hans"},
	}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1200, 760
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	t.Cleanup(func() { h.disposeTabs() })
	if err := h.driver.Resize(1200, 760); err != nil {
		t.Fatal(err)
	}
	h.settleTabs()
	return h, session
}

func waitSettingsSaveIdle(t *testing.T, h *harness) {
	t.Helper()
	if idle := h.app.settingsPublication.settingsSaveIdle(); idle != nil {
		ctx, cancel := context.WithTimeout(h.t.Context(), 5*time.Second)
		defer cancel()
		select {
		case <-idle:
		case <-ctx.Done():
			t.Fatalf("settings save did not finish: %v", ctx.Err())
		}
	}
}

func TestVisualWorkspaceSessionRestore(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"dark", "light"} {
		t.Run(theme, func(t *testing.T) {
			prefsDir := t.TempDir()
			root := t.TempDir()
			alpha := filepath.Join(root, "alpha")
			beta := filepath.Join(root, "beta")
			gamma := filepath.Join(root, "gamma")
			createProjectFiles(t, alpha, map[string]string{
				"a1.go": "package alpha\n\nfunc HelloAlpha() string {\n\treturn \"alpha\"\n}\n",
			})
			createProjectFiles(t, beta, map[string]string{
				"b1.go": "package beta\n\nfunc First() int {\n\treturn 1\n}\n",
				"b2.go": "package beta\n\nfunc Second() string {\n\treturn \"restored-active-file\"\n}\n",
			})
			createProjectFiles(t, gamma, map[string]string{
				"c1.go": "package gamma\n\nfunc Gamma() {}\n",
			})

			h1, s1 := newVisualSessionHarness(t, prefsDir, theme)
			h1.open(alpha)
			openProjectFileAndWait(t, h1, h1.app, "a1.go")

			h1.app.openProject(beta)
			h1.settleTabs()
			tabBeta := h1.app.sessions.active
			openProjectFileAndWait(t, h1, tabBeta, "b1.go")
			docB2 := openProjectFileAndWait(t, h1, tabBeta, "b2.go")
			docB2.view.GoToNavigation(3, 8, false)

			tabBeta.openProject(gamma)
			h1.settleTabs()
			tabGamma := h1.app.sessions.active
			openProjectFileAndWait(t, h1, tabGamma, "c1.go")

			h1.app.sessions.activate(tabBeta)
			h1.settleTabs()
			if err := s1.Screenshot(filepath.Join(out, "workspace-session-before-close-"+theme+".png")); err != nil {
				t.Fatal(err)
			}

			closeWindowViaRequest(t, h1)
			waitWorkspaceSessionIdle(t, h1)
			waitSettingsSaveIdle(t, h1)

			h2, s2 := newVisualSessionHarness(t, prefsDir, theme)
			h2.app.openStartupDocuments()
			h2.await("all 3 restored tabs and editor files", func() bool {
				s := h2.app.sessions
				if len(s.list) != 3 {
					return false
				}
				for _, tab := range s.list {
					if tab.project == nil || tab.project.docs.restore != nil {
						return false
					}
				}
				return s.list[0].project.docs.byPath(filepath.Join(alpha, "a1.go")) != nil &&
					s.list[1].project.docs.byPath(filepath.Join(beta, "b1.go")) != nil &&
					s.list[1].project.docs.byPath(filepath.Join(beta, "b2.go")) != nil &&
					s.list[2].project.docs.byPath(filepath.Join(gamma, "c1.go")) != nil
			})
			h2.settleTabs()

			s := h2.app.sessions
			if !slices.Equal([]string{s.list[0].project.root, s.list[1].project.root, s.list[2].project.root}, []string{alpha, beta, gamma}) {
				t.Fatalf("unexpected tab order after restore")
			}
			if s.active != s.list[1] {
				t.Fatalf("active tab = %q, want beta", s.active.project.root)
			}
			selectedBeta := s.list[1].project.selectedDocument(s.list[1].project.docs.group)
			if selectedBeta == nil || selectedBeta.name != "b2.go" {
				t.Fatalf("restored selected file on beta = %v, want b2.go", selectedBeta)
			}
			if err := s2.Screenshot(filepath.Join(out, "workspace-session-restored-beta-"+theme+".png")); err != nil {
				t.Fatal(err)
			}

			h2.clickNamed("alpha")
			h2.settleTabs()
			if h2.app.sessions.active != s.list[0] {
				t.Fatalf("clicking alpha tab did not activate alpha")
			}
			if err := s2.Screenshot(filepath.Join(out, "workspace-session-restored-alpha-"+theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
