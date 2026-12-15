//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualBusyDisabledInputs captures paired idle (focused) and busy frames for dialogs and
// panels whose text inputs use Disabled(...) while work is in flight (#1821 Item 1): Clone dialog,
// Commit panel, AI Inline Edit dialog, and LSP Rename dialog across dark/zh-Hans and light/en.
func TestVisualBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		open := func(t *testing.T, kernel Kernel, aiKernel ai.Kernel) (*harness, *headless.Session) {
			t.Helper()
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: kernel, AIKernel: aiKernel, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			return h, session
		}

		t.Run("clone-"+look.theme, func(t *testing.T) {
			kernel := &blockingCloneKernel{testKernel: &testKernel{Client: core.NewClient()}, err: errors.New("clone blocked")}
			h, session := open(t, kernel, nil)
			gate := newBlockingGate(t)
			kernel.gate.Store(gate)

			lang := h.app.language()
			sourceLabel := i18n.Shared(lang, "desktop.clone.source")
			nameLabel := i18n.Shared(lang, "desktop.clone.name")

			h.app.openClone(surfaceButton)
			h.app.clone.parent.SetText(filepath.Join(t.TempDir(), "Projects"))
			h.app.invalidator.Invalidate()
			h.settle()

			h.sendClick(center(h.pageHit(sourceLabel).Bounds))
			if err := h.driver.Type("https://example.invalid/lithe/demo.git"); err != nil {
				t.Fatal(err)
			}
			nameHit := h.pageHit(nameLabel)
			h.sendClick(center(nameHit.Bounds))
			if err := h.driver.Type("demo"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(nameLabel).ID {
				t.Fatalf("clone idle focused ID = %v, want %v", got, h.pageHit(nameLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "clone-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			gate.AwaitStarted(t, "GitClone")
			pumpBusyFrame(t, h)
			if !h.app.clone.busy {
				t.Fatal("clone dialog did not enter busy state")
			}
			if err := session.Screenshot(filepath.Join(out, "clone-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("commit-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			kernel := &blockingCommitKernel{gitKernel: &gitKernel{Client: core.NewClient()}, err: errors.New("commit blocked")}
			h, session := open(t, kernel, nil)
			p := h.openCommit(dir)
			h.stageAll(p)
			gate := newBlockingGate(t)
			kernel.gate.Store(gate)

			msgLabel := h.app.text.Commit.MessageLabel
			h.sendClick(center(h.pageHit(msgLabel).Bounds))
			if err := h.driver.Type("feat: verify disabled commit inputs while busy"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(msgLabel).ID {
				t.Fatalf("commit idle focused ID = %v, want %v", got, h.pageHit(msgLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "commit-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
				t.Fatal(err)
			}
			gate.AwaitStarted(t, "WorkspaceCommitPrepare")
			pumpBusyFrame(t, h)
			if !p.commit.busy {
				t.Fatal("commit panel did not enter busy state")
			}
			if err := session.Screenshot(filepath.Join(out, "commit-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("inline-edit-"+look.theme, func(t *testing.T) {
			client := core.NewClient()
			aiKernel := &blockingAIKernel{Client: ai.NewClient(client)}
			h, session := open(t, &testKernel{Client: client}, aiKernel)
			h.open(t.TempDir())
			gate := newBlockingGate(t)
			aiKernel.gate.Store(gate)

			p, d := openSyncDocumentText(t, h, h.app.project.root, "main.go", "package main\nfunc demo() {}\n")
			d.view.GoToNavigation(0, 1, false)
			h.app.requestInlineEdit(p, d.view)
			h.app.invalidator.Invalidate()
			h.settle()

			instrLabel := h.app.text.AI.InlineEdit.Instruction
			h.sendClick(center(h.pageHit(instrLabel).Bounds))
			if err := h.driver.Type("Extract helper function"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(instrLabel).ID {
				t.Fatalf("inline edit idle focused ID = %v, want %v", got, h.pageHit(instrLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "inline-edit-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			gate.AwaitStarted(t, "AI ConfigurationSources")
			pumpBusyFrame(t, h)
			if !h.app.inline.running {
				t.Fatal("inline edit did not enter running state")
			}
			if err := session.Screenshot(filepath.Join(out, "inline-edit-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("rename-"+look.theme, func(t *testing.T) {
			semKernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h, session := open(t, semKernel, nil)
			f := openSemanticFixture(t, h, semKernel)
			f.d.view.GoToNavigation(0, 1, false)
			if err := h.driver.Key(gfx.KeyF2, 0); err != nil {
				t.Fatal(err)
			}

			lang := h.app.language()
			renameLabel := i18n.Shared(lang, "desktop.semantics.renameName")
			cancelLabel := i18n.Shared(lang, "desktop.semantics.renameCancel")
			h.sendClick(center(h.pageHit(renameLabel).Bounds))
			if err := h.driver.Type("Two"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(renameLabel).ID {
				t.Fatalf("rename idle focused ID = %v, want %v", got, h.pageHit(renameLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "rename-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			f.waitForRequests(t, 1)
			pumpBusyFrame(t, h)
			if !h.app.semantics.rename.busy {
				t.Fatal("rename dialog did not enter busy state")
			}
			if err := session.Screenshot(filepath.Join(out, "rename-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			h.sendNamed(cancelLabel)
			h.settle()
		})
	}
}

// TestVisualRemainingWorkbenchBusyDisabledInputs captures paired idle (focused) and busy frames
// across dark/zh-Hans and light/en for the remaining 7 workbench busy-disabled input sites
// (#1821 Item 1 Batch 4): plugin VCS commit, Agent question answer, GitHub PR reply and create PR
// markdown editors, Remote Dev Container form, Remote host browser path, Run Config copy/folder
// name fields, and Build Options ignored paths.
func TestVisualRemainingWorkbenchBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		newPrefs := func(t *testing.T) *store.Store {
			t.Helper()
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			return prefs
		}
		makeDriver := func(session **headless.Session) func(app.Config) (*app.Driver, func(), error) {
			return func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 900
				s, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				*session = s
				return s.Driver(), s.Close, nil
			}
		}
		open := func(t *testing.T, kernel Kernel, agentKernel *agents.Client) (*harness, *headless.Session) {
			t.Helper()
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:      kernel,
				AgentKernel: agentKernel,
				Store:       newPrefs(t),
				Languages:   []string{look.language},
			}, makeDriver(&session))
			return h, session
		}

		t.Run("vcs-commit-"+look.theme, func(t *testing.T) {
			kernel := &blockingVcsKernel{testKernel: &testKernel{Client: core.NewClient()}, err: errors.New("vcs checkin blocked")}
			var session *headless.Session
			h := newVcsDisabledHarnessWithDriver(t, kernel, []string{look.language}, newPrefs(t), makeDriver(&session))
			_, view, _ := openVcsDisabledTarget(t, h)
			gate := newBlockingGate(t)
			kernel.gate.Store(gate)

			msgLabel := h.app.text.Commit.MessageLabel
			h.sendClick(center(h.pageHit(msgLabel).Bounds))
			if err := h.driver.Type("fix: disable vcs commit while busy"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(msgLabel).ID {
				t.Fatalf("vcs idle focused ID = %v, want %v", got, h.pageHit(msgLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "vcs-commit-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
				t.Fatal(err)
			}
			h.await("vcs commit checks before checkin", func() bool { return view.busy == core.VcsCheckin && !view.checking })
			gate.AwaitStarted(t, "VcsDecodeReply checkin")
			pumpBusyFrame(t, h)
			if view.busy != core.VcsCheckin {
				t.Fatalf("vcs busy = %q, want %q", view.busy, core.VcsCheckin)
			}
			if err := session.Screenshot(filepath.Join(out, "vcs-commit-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.gate.Store(nil)
		})

		t.Run("agent-question-"+look.theme, func(t *testing.T) {
			agentKernel := &blockingAgentCore{
				agentCore: &agentCore{answers: map[string]string{"agents.prompt": `{"turn":1}`}},
				err:       errors.New("question blocked"),
			}
			h, session := open(t, &testKernel{Client: core.NewClient()}, agents.NewClient(agentKernel))
			h.open(t.TempDir())
			gate := newBlockingGate(t)
			agentKernel.gate.Store(gate)

			conversation := sampleAgentConversation()
			request := agents.QuestionRequest{
				Turn:    1,
				Request: "q1",
				Questions: []agents.Question{{
					ID:        "one",
					Title:     "Scope",
					Text:      "Which scope?",
					AllowText: true,
					Options:   []agents.QuestionOption{{ID: "a", Label: "Current file"}},
				}},
			}
			fixtureEvent(conversation.transcript, agents.Event{
				Kind: "interactionState",
				InteractionState: agents.InteractionState{
					ActiveTurn: 1,
					CanStop:    true,
					Questions:  []agents.QuestionRequest{request},
				},
			})
			v := &h.app.agentsView
			v.catalog = []agents.CatalogAgent{conversation.agent}
			v.configured = true
			v.conversations = []*agentConversation{conversation}
			h.chromeAction(core.SetChromeOpen(itemAgents, true))
			h.settle()

			h.sendClick(center(h.pageHit("Scope").Bounds))
			if err := h.driver.Type("include headless tests"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit("Scope").ID {
				t.Fatalf("agent question idle focused ID = %v, want %v", got, h.pageHit("Scope").ID)
			}
			if err := session.Screenshot(filepath.Join(out, "agent-question-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.app.answerAgentQuestion(h.app.project, conversation, request, false)
			gate.AwaitStarted(t, "agents.respondQuestion")
			pumpBusyFrame(t, h)
			if conversation.questionAnswering != "q1" {
				t.Fatalf("questionAnswering = %q, want q1", conversation.questionAnswering)
			}
			if err := session.Screenshot(filepath.Join(out, "agent-question-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			agentKernel.gate.Store(nil)
		})

		t.Run("github-reply-"+look.theme, func(t *testing.T) {
			h, session := open(t, &testKernel{Client: core.NewClient()}, nil)
			h.open(newTestRepository(t))
			gate := newBlockingGate(t)
			client := &pullRequestClientStub{
				respond: func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
					if request.Operation == "createPullRequestComment" {
						if err := gate.SignalAndWait(ctx); err != nil {
							return nil, err
						}
						return nil, errors.New("comment blocked")
					}
					return pullRequestFixtureResponse(request)
				},
			}
			h.app.github.mu.Lock()
			h.app.github.client, h.app.github.token = client, "fixture-token"
			h.app.github.mu.Unlock()
			p := h.app.project
			detail := fixtureMergeablePullRequest(7)
			h.app.pullRequests = pullRequestState{
				open: true, owner: p, root: p.git.repositoryRoot(p.root),
				repo: &core.GitHubRepo{Owner: "fixture", Name: "workspace"}, filter: "open",
				loaded: true, items: []githubapi.PullRequest{detail}, selected: 7,
			}
			installFixturePullRequestTab(h, &pullRequestTab{
				open: true, root: p.root, repo: h.app.pullRequests.repo, selected: 7,
				tab: pullRequestOverview, detail: &detail, detailGen: 1, mergeMethod: "squash",
				descriptionText: newPullRequestMarkdown(detail.Body),
			})
			h.chromeAction(core.SetChromeOpen(itemGitHub, true))

			lang := h.app.language()
			pr := p.pullRequestTabs.list[0]
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.github.markdown.edit")).Bounds))
			replyLabel := i18n.Shared(lang, "desktop.github.reply")
			h.sendClick(center(h.pageHit(replyLabel).Bounds))
			if err := h.driver.Type("Looks ready to merge"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(replyLabel).ID {
				t.Fatalf("github reply idle focused ID = %v, want %v", got, h.pageHit(replyLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "github-reply-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.app.postPullRequestComment(p, pr)
			gate.AwaitStarted(t, "createPullRequestComment")
			pumpBusyFrame(t, h)
			if !pr.replyPending {
				t.Fatal("PR reply did not enter pending state")
			}
			if err := session.Screenshot(filepath.Join(out, "github-reply-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("remote-devcontainer-"+look.theme, func(t *testing.T) {
			var session *headless.Session
			h, k := newBlockingRemoteWorkspaceHarnessWithDriver(t, newPrefs(t), []string{look.language}, makeDriver(&session))
			d := openEmptyDevcontainerForm(t, h)
			k.prepareErr = errors.New("prepare blocked")
			gate := newBlockingGate(t)
			k.prepareGate.Store(gate)

			lang := h.app.language()
			imageLabel := i18n.Shared(lang, "desktop.remote.devcontainer.form.image")
			h.sendClick(center(h.pageHit(imageLabel).Bounds))
			if err := h.driver.Type("debian:bookworm-slim"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(imageLabel).ID {
				t.Fatalf("devcontainer idle focused ID = %v, want %v", got, h.pageHit(imageLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "remote-devcontainer-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.app.createRemoteDevcontainerConfig()
			gate.AwaitStarted(t, "RemoteDevcontainerPrepare")
			pumpBusyFrame(t, h)
			if !d.creating {
				t.Fatal("devcontainer form did not enter creating state")
			}
			if err := session.Screenshot(filepath.Join(out, "remote-devcontainer-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			k.prepareGate.Store(nil)
		})

		t.Run("remote-browse-"+look.theme, func(t *testing.T) {
			var session *headless.Session
			h, k := newBlockingRemoteWorkspaceHarnessWithDriver(t, newPrefs(t), []string{look.language}, makeDriver(&session))
			b := h.connectAndBrowse(t)
			k.set(func(k *remoteHostKernel) {
				k.git.trustErr = &core.Error{Command: "remote.workspaceTrust", Code: core.CodeWorkspaceNotFound}
			})
			gate := newBlockingGate(t)
			k.trustGate.Store(gate)

			lang := h.app.language()
			pathLabel := i18n.Shared(lang, "desktop.remote.browse.path")
			h.sendClick(center(h.pageHit(pathLabel).Bounds))
			if err := h.driver.Type("/project"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(pathLabel).ID {
				t.Fatalf("remote browse idle focused ID = %v, want %v", got, h.pageHit(pathLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "remote-browse-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.app.openRemoteFolder()
			gate.AwaitStarted(t, "RemoteWorkspaceTrust")
			pumpBusyFrame(t, h)
			if !b.opening {
				t.Fatal("remote browser did not enter opening state")
			}
			if err := session.Screenshot(filepath.Join(out, "remote-browse-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			k.trustGate.Store(nil)
		})

		t.Run("runconfig-folder-"+look.theme, func(t *testing.T) {
			kernel := &blockingRunConfigKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h, session := open(t, kernel, nil)
			h.open(t.TempDir())
			p := h.app.project
			h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
			awaitStateWithin(t, h, 10*time.Second, "the empty configuration list", func() bool {
				s := &p.runConfigs
				return s.generation > 0 && !s.loading && s.types != nil
			})
			ids := savedShellRuns(t, h, p, "Alpha")

			arrangeGate := newBlockingGate(t)
			d := &p.runConfigs.dialog
			h.app.post(func(a *App) {
				a.selectRunConfigDraft(p, ids["Alpha"])
				a.addRunConfigFolder(p)
			})
			h.settle()

			nameLabel, ok := runConfigFieldLabel(h.app.language(), "name")
			if !ok {
				t.Fatal("missing name label for run config folder")
			}
			h.sendClick(center(h.pageHit(nameLabel).Bounds))
			if err := h.driver.Type(" Services"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(nameLabel).ID {
				t.Fatalf("runconfig folder idle focused ID = %v, want %v", got, h.pageHit(nameLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "runconfig-folder-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			kernel.setErrors(nil, errors.New("arrange blocked"), nil)
			kernel.arrangeGate.Store(arrangeGate)
			h.app.applyRunConfigDialog(p, runConfigDialogApply)
			arrangeGate.AwaitStarted(t, "ArrangeRunConfigurations")
			pumpBusyFrame(t, h)
			if !d.saving {
				t.Fatal("run config dialog did not enter saving state")
			}
			if err := session.Screenshot(filepath.Join(out, "runconfig-folder-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.arrangeGate.Store(nil)
		})

		t.Run("build-ignored-paths-"+look.theme, func(t *testing.T) {
			kernel := &blockingBuildOptionsKernel{testKernel: &testKernel{Client: core.NewClient()}}
			var session *headless.Session
			h, p := openIgnoredPathsProjectWithDriver(t, newPrefs(t), []string{look.language}, kernel, makeDriver(&session))

			h.app.openBuildOptions(p, nil)
			h.awaitIgnoredPathsLoaded(p)

			patternsLabel := i18n.Shared(h.app.language(), "desktop.build.ignoredPaths")
			h.sendClick(center(h.pageHit(patternsLabel).Bounds))
			if err := h.driver.Type("\ncustom-out/"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(patternsLabel).ID {
				t.Fatalf("build ignored paths idle focused ID = %v, want %v", got, h.pageHit(patternsLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "build-ignored-paths-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			saveGate := newBlockingGate(t)
			kernel.setEditErr(errors.New("save ignored paths blocked"))
			kernel.editGate.Store(saveGate)
			h.app.saveBuildOptions(p)
			saveGate.AwaitStarted(t, "EditBuildIgnoredPaths save")
			pumpBusyFrame(t, h)
			if !p.build.options.saving {
				t.Fatal("build options dialog did not enter saving state")
			}
			if err := session.Screenshot(filepath.Join(out, "build-ignored-paths-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.editGate.Store(nil)
		})
	}
}

// TestVisualGitHubCreatePullRequestTitleDisabled captures paired idle (focused), busy
// (submitting PR), and generating (AI drafting) frames for the Create Pull Request form controls
// (#2911, #2914) across dark/zh-Hans and light/en at 1280x900.
func TestVisualGitHubCreatePullRequestTitleDisabled(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			state := newCreatePRDisabledHarnessWithDriver(t, prefs, []string{look.language}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 900
				s, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				session = s
				return s.Driver(), s.Close, nil
			})
			h := state.h
			p := h.app.project
			cr := &h.app.prCreate
			cr.body.SetText("Summary of changes")
			h.app.invalidator.Invalidate()
			h.settle()

			lang := h.app.language()
			titleLabel := i18n.Shared(lang, "desktop.github.prTitle")
			baseLabel := i18n.Shared(lang, "desktop.github.create.base")
			createLabel := i18n.Shared(lang, "desktop.github.createPullRequest")
			h.sendClick(center(h.pageHit(titleLabel).Bounds))
			if err := h.driver.Type("Fix disabled PR title input"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(titleLabel).ID {
				t.Fatalf("create PR title idle focused ID = %v, want %v", got, h.pageHit(titleLabel).ID)
			}
			if h.pageHit(baseLabel).Disabled || h.pageHit(createLabel).Disabled {
				t.Fatalf("create PR idle controls disabled = (base:%v create:%v), want both false", h.pageHit(baseLabel).Disabled, h.pageHit(createLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "github-create-pr-title-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			busyGate := newBlockingGate(t)
			state.submitGate.Store(busyGate)
			h.app.submitCreatePullRequest(p)
			busyGate.AwaitStarted(t, "createPullRequest")
			pumpBusyFrame(t, h)
			if !cr.busy || !h.pageHit(titleLabel).Disabled {
				t.Fatalf("create PR busy state = (busy:%v titleDisabled:%v), want both true", cr.busy, h.pageHit(titleLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "github-create-pr-title-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			state.submitGate.Store(nil)
			busyGate.Release()
			h.settle()

			h.sendClick(center(h.pageHit(titleLabel).Bounds))
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(titleLabel).ID {
				t.Fatalf("create PR title pre-generating focused ID = %v, want %v", got, h.pageHit(titleLabel).ID)
			}
			genGate := newBlockingGate(t)
			state.aiKernel.gate.Store(genGate)
			h.app.generatePullRequestDescription(p)
			genGate.AwaitStarted(t, "AI ConfigurationSources for PR description")
			pumpBusyFrame(t, h)
			if !cr.generating || !h.pageHit(titleLabel).Disabled || !h.pageHit(baseLabel).Disabled || !h.pageHit(createLabel).Disabled {
				t.Fatalf("create PR generating state = (generating:%v titleDisabled:%v baseDisabled:%v createDisabled:%v), want all true", cr.generating, h.pageHit(titleLabel).Disabled, h.pageHit(baseLabel).Disabled, h.pageHit(createLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "github-create-pr-title-generating-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			state.aiKernel.gate.Store(nil)
			genGate.Release()
			h.settle()
		})
	}
}

// TestVisualAgentResumeReadOnlyComposers captures paired idle (focused) and continuing (ReadOnly)
// frames across dark/zh-Hans and light/en at 1200x760 for the two Agent resuming prompt
// composers (#1821 Item 1): History session viewer (agents_record.go:642) and dormant conversation
// continuation (agents_chat_view.go:1431).
func TestVisualAgentResumeReadOnlyComposers(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		newPrefs := func(t *testing.T) *store.Store {
			t.Helper()
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			return prefs
		}
		makeDriver := func(session **headless.Session) func(app.Config) (*app.Driver, func(), error) {
			return func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				s, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				*session = s
				return s.Driver(), s.Close, nil
			}
		}

		t.Run("agent-record-composer-"+look.theme, func(t *testing.T) {
			var session *headless.Session
			h, agentKernel, agent := newAgentResumeHarness(t, newPrefs(t), []string{look.language}, makeDriver(&session), errors.New("record resume blocked"))
			record := openAgentRecordViewerForTest(h, agent)
			now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC).UnixMilli()
			recorded := agents.RecordPage{
				Start: 0,
				End:   1024,
				Messages: []agents.RecordedMessage{
					{ID: "u1", Role: "user", Text: "Explain why the retry check returned early.", AtMs: now - 120_000},
					{ID: "a1", Role: "assistant", Text: "The handler exited on the first transient timeout before retrying.", AtMs: now - 60_000},
				},
			}
			projected := agents.NewClient(core.NewClient())
			viewID, err := projected.OpenRecordView(context.Background(), "", h.app.project.root)
			if err != nil {
				t.Fatal(err)
			}
			defer projected.ReleaseView(context.Background(), viewID)
			recorded, err = projected.InstallRecordPage(context.Background(), viewID, 1, recorded, true, false, 0)
			if err != nil {
				t.Fatal(err)
			}
			h.app.applyRecordPage(record, recorded, true, nil)
			h.chromeAction(core.SetChromeOpen(itemAgents, true))
			h.settle()

			lang := h.app.language()
			promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
			sendLabel := i18n.Shared(lang, "desktop.agents.send")

			warmGate := newBlockingGate(t)
			agentKernel.gate.Store(warmGate)
			h.sendClick(center(h.pageHit(promptLabel).Bounds))
			warmGate.AwaitStarted(t, "agents.start warm")
			pumpBusyFrame(t, h)
			if err := h.driver.Type("Also check backoff limits"); err != nil {
				t.Fatal(err)
			}
			pumpBusyFrame(t, h)
			if got := h.driver.Snapshot().Focused; got != h.pageHit(promptLabel).ID {
				t.Fatalf("record composer idle focused ID = %v, want %v", got, h.pageHit(promptLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "agent-record-composer-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
				t.Fatal(err)
			}
			pumpBusyFrame(t, h)
			promptHit := h.pageHit(promptLabel)
			if !record.continuing || !promptHit.ReadOnly || promptHit.Disabled || !h.pageHit(sendLabel).Disabled {
				t.Fatalf("record composer continuing state = continuing:%v readOnly:%v disabled:%v sendDisabled:%v",
					record.continuing, promptHit.ReadOnly, promptHit.Disabled, h.pageHit(sendLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "agent-record-composer-continuing-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			agentKernel.gate.Store(nil)
			warmGate.Release()
			h.settle()
		})

		t.Run("agent-dormant-composer-"+look.theme, func(t *testing.T) {
			var session *headless.Session
			h, agentKernel, agent := newAgentResumeHarness(t, newPrefs(t), []string{look.language}, makeDriver(&session), errors.New("dormant resume blocked"))
			conversation := openDormantAgentConversationForTest(h, agent)
			fixturePrompt(conversation.transcript, "Check the existing retry guard.")
			fixtureEvent(conversation.transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1", Text: "The guard skips retries when the session is already closing."})
			h.chromeAction(core.SetChromeOpen(itemAgents, true))
			h.settle()

			lang := h.app.language()
			promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
			sendLabel := i18n.Shared(lang, "desktop.agents.send")

			h.sendClick(center(h.pageHit(promptLabel).Bounds))
			if err := h.driver.Type("Add a test for the closing guard"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(promptLabel).ID {
				t.Fatalf("dormant composer idle focused ID = %v, want %v", got, h.pageHit(promptLabel).ID)
			}
			if err := session.Screenshot(filepath.Join(out, "agent-dormant-composer-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			startGate := newBlockingGate(t)
			agentKernel.gate.Store(startGate)
			if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
				t.Fatal(err)
			}
			startGate.AwaitStarted(t, "agents.start dormant")
			pumpBusyFrame(t, h)
			promptHit := h.pageHit(promptLabel)
			if !conversation.continuing || !promptHit.ReadOnly || promptHit.Disabled || !h.pageHit(sendLabel).Disabled {
				t.Fatalf("dormant composer continuing state = continuing:%v readOnly:%v disabled:%v sendDisabled:%v",
					conversation.continuing, promptHit.ReadOnly, promptHit.Disabled, h.pageHit(sendLabel).Disabled)
			}
			if err := session.Screenshot(filepath.Join(out, "agent-dormant-composer-continuing-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			agentKernel.gate.Store(nil)
			startGate.Release()
			h.settle()
		})
	}
}
