//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualGitTreeDisclosures(t *testing.T) {
	requireTestGit(t)
	out := os.Getenv("LITHE_VISUAL_OUT")
	if out == "" {
		out = t.TempDir()
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	looks := []struct {
		theme    string
		language string
	}{
		{theme: "light", language: "en-US"},
		{theme: "dark", language: "zh-CN"},
	}

	for _, look := range looks {
		openVisual := func(t *testing.T) (*harness, *headless.Session) {
			t.Helper()
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:           themeChoice(look.theme),
				Language:        look.language,
				DisableAutoSave: true,
			}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:    &gitKernel{Client: core.NewClient()},
				Store:     prefs,
				Languages: []string{look.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 960
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			return h, session
		}

		t.Run("gitlog-folder-"+look.theme, func(t *testing.T) {
			h, session := openVisual(t)
			h.openLogFiles(t)
			lang := h.app.language()
			arrow := firstNonLabelHit(t, h, i18n.Shared(lang, "native.collapseDirectory")+" src")
			focusHitByID(t, h, arrow.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "gitlog-folder-disclosure-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("workspace-push-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			alphaDir := filepath.Join(root, "alpha")
			remotes := filepath.Join(root, "remotes")
			if err := os.MkdirAll(remotes, 0o700); err != nil {
				t.Fatal(err)
			}
			pushedRepository(t, alphaDir, remotes, "alpha")
			if err := os.MkdirAll(filepath.Join(alphaDir, "src"), 0o700); err != nil {
				t.Fatal(err)
			}
			commitFile(t, alphaDir, "src/a.txt", "nested change")

			h, session := openVisual(t)
			p := h.openCommit(alphaDir)
			bindings := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: alphaDir}}
			names := map[string]string{commitRepositoryID: "alpha"}
			h.app.post(func(a *App) { a.openWorkspacePush(p, bindings, names, nil, surfaceButton) })
			s := h.awaitWorkspacePush(p)
			h.await("saved files loaded", func() bool { return s.fileState == logFilesReady })
			h.settleChain()

			lang := h.app.language()
			foldArrow := firstNonLabelHit(t, h, i18n.Shared(lang, "native.collapseDirectory")+" alpha")
			focusHitByID(t, h, foldArrow.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "workspace-push-disclosures-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			savedArrow := firstNonLabelHit(t, h, i18n.Shared(lang, "native.collapseDirectory")+" src")
			focusHitByID(t, h, savedArrow.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "saved-files-disclosure-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.app.post(func(a *App) {
				s.tagsOn = true
				s.loading = true
			})
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "workspace-push-busy-disabled-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
