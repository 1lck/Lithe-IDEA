package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
)

// remoteHostGit stands in for Core's record of the remote workspaces' trust and for the host's
// repository, which Core reaches over the session a request carries.
type remoteHostGit struct {
	// trust is each host folder's recorded trust; a folder missing is undecided. decisions are
	// the decisions recorded.
	trust     map[string]string
	decisions []core.RemoteWorkspaceTrustDecision
	trustErr  error
	// repository is where the host's repository starts: "" for none, "." at the folder, "above"
	// at the account's home folder, above the folder. ignoreCase models the host repository's
	// core.ignoreCase setting.
	repository string
	ignoreCase bool
	// statuses are the sessions the status reads carried; classified are the paths Core was
	// asked to classify, one batch each.
	statuses   []string
	classified [][]string
	// effects is the last payload-only classification, separate from the bound request above.
	effects     remoteGitEffects
	discoveries int
	// blame is the blame Core answers; blamed are the paths blamed.
	blame  []core.GitBlameLine
	blamed []string
	// created are the host folders created.
	created []string
	// references are the host repository's references; worktrees are its linked worktrees' host
	// folders, and creations the worktrees Core was asked to create (remote_worktree_test.go).
	references core.GitReferences
	tags       []core.GitTag
	worktrees  []string
	creations  []remoteWorktreeCreation
}

// remoteTrustStorage is the preference file the trust decisions are kept in.
var remoteTrustStorage = core.RemoteWorkspaceTrustStorage{RelativePath: "toolchains/remote-trust.json", MaximumBytes: 1 << 20}

func (k *remoteHostKernel) RemoteWorkspaceTrust(_ context.Context, _ *string, session, workspace string) (core.RemoteWorkspaceTrustState, error) {
	state := core.RemoteWorkspaceTrustState{Storage: remoteTrustStorage}
	if session == "" {
		return state, nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.git.trustErr != nil {
		return state, k.git.trustErr
	}
	decided, ok := k.git.trust[workspace]
	if !ok {
		decided = core.WorkspaceTrustUnset
	}
	state.ProjectCodeAllowed = decided == core.WorkspaceTrusted
	state.WorkspaceTrust = &core.RemoteWorkspaceTrustOf{State: decided, Workspace: workspace}
	return state, nil
}

func (k *remoteHostKernel) EditRemoteWorkspaceTrust(_ context.Context, _ *string, decision core.RemoteWorkspaceTrustDecision) (core.RemoteWorkspaceTrustPublication, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.git.decisions = append(k.git.decisions, decision)
	if k.git.trust == nil {
		k.git.trust = map[string]string{}
	}
	k.git.trust[decision.Workspace] = core.WorkspaceDistrusted
	if decision.Trusted {
		k.git.trust[decision.Workspace] = core.WorkspaceTrusted
	}
	document := "{}"
	return core.RemoteWorkspaceTrustPublication{Changed: true, Document: &document}, nil
}

// onHost answers a request as Core does: one without the workspace's binding runs on this
// computer (local), one whose workspace has no session fails as a lost connection, and the host
// answers the rest from where its repository starts (host).
func onHost[T any](ctx context.Context, k *remoteHostKernel, command string, local func() (T, error), host func(repository string) (T, error)) (T, error) {
	binding := core.RemoteWorkspaceOf(ctx)
	if binding == nil {
		return local()
	}
	if binding.SessionID() == "" {
		var zero T
		return zero, &core.Error{Command: command, Code: core.CodeConnectionClosed, Message: "the remote workspace is not connected"}
	}
	k.mu.Lock()
	repository := k.git.repository
	k.mu.Unlock()
	return host(repository)
}

// remoteRepositoryTop is the placeholder path of the host repository's top folder.
func remoteRepositoryTop(root, repository string) string {
	if repository == "above" {
		top, _ := remoteplaceholder.LocalPath(root, remoteTestFolder, remoteTestHome)
		return top
	}
	return root
}

func (k *remoteHostKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	if binding := core.RemoteWorkspaceOf(ctx); binding != nil {
		k.set(func(k *remoteHostKernel) { k.git.statuses = append(k.git.statuses, binding.SessionID()) })
	}
	return onHost(ctx, k, "git.status", func() (core.GitStatus, error) { return k.testKernel.GitStatus(ctx, root) },
		func(repository string) (core.GitStatus, error) {
			switch repository {
			case "":
				return core.GitStatus{}, nil
			case "above":
				return core.GitStatus{RepositoryRoot: remoteRepositoryTop(root, repository), Branch: "main"}, nil
			}
			return core.GitStatus{RepositoryRoot: ".", Branch: "main"}, nil
		})
}

func (k *remoteHostKernel) GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error) {
	return k.GitStatus(ctx, root)
}

func (k *remoteHostKernel) watchContext(ctx context.Context, root string, includeIgnoreCase bool) (core.GitWatchContext, bool, error) {
	type answer struct {
		watch core.GitWatchContext
		found bool
	}
	got, err := onHost(ctx, k, "git.watchContext", func() (answer, error) {
		var (
			watch core.GitWatchContext
			found bool
			err   error
		)
		if includeIgnoreCase {
			watch, found, err = k.Client.GitWatchContextWithIgnoreCase(ctx, root)
		} else {
			watch, found, err = k.Client.GitWatchContextOf(ctx, root)
		}
		return answer{watch, found}, err
	}, func(repository string) (answer, error) {
		if repository == "" {
			return answer{}, nil
		}
		top := remoteRepositoryTop(root, repository)
		git := filepath.Join(top, ".git")
		watch := core.GitWatchContext{RepositoryRoot: top, GitDirectory: git, GitCommonDirectory: git}
		if includeIgnoreCase {
			k.mu.Lock()
			ignoreCase := k.git.ignoreCase
			k.mu.Unlock()
			watch.IgnoreCase = &ignoreCase
		}
		return answer{watch, true}, nil
	})
	return got.watch, got.found, err
}

func (k *remoteHostKernel) GitWatchContextOf(ctx context.Context, root string) (core.GitWatchContext, bool, error) {
	return k.watchContext(ctx, root, false)
}

func (k *remoteHostKernel) GitWatchContextWithIgnoreCase(ctx context.Context, root string) (core.GitWatchContext, bool, error) {
	return k.watchContext(ctx, root, true)
}

func (k *remoteHostKernel) GitClassifyMetadataChanges(ctx context.Context, metadata core.GitMetadataContext, paths []string) ([]core.GitMetadataEvent, error) {
	return onHost(ctx, k, "git.classifyMetadataChanges", func() ([]core.GitMetadataEvent, error) {
		return k.Client.GitClassifyMetadataChanges(ctx, metadata, paths)
	}, func(string) ([]core.GitMetadataEvent, error) {
		k.set(func(k *remoteHostKernel) { k.git.classified = append(k.git.classified, slices.Clone(paths)) })
		events := make([]core.GitMetadataEvent, len(paths))
		for i := range events {
			events[i] = core.GitMetadataEvent{Kind: "metadata"}
		}
		return events, nil
	})
}

type remoteGitEffects struct {
	metadata core.GitMetadataEffectsContext
	paths    []string
	platform string
	results  []core.GitMetadataPathEffects
}

func (k *remoteHostKernel) GitClassifyMetadataEffects(ctx context.Context, metadata core.GitMetadataEffectsContext, paths []string, platform string) ([]core.GitMetadataPathEffects, error) {
	effects, err := k.Client.GitClassifyMetadataEffects(ctx, metadata, paths, platform)
	k.set(func(k *remoteHostKernel) {
		k.git.effects = remoteGitEffects{metadata, slices.Clone(paths), platform, effects}
	})
	return effects, err
}

func (k *remoteHostKernel) DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
	return onHost(ctx, k, "workspace.repositories", func() (core.WorkspaceRepositoriesResult, error) {
		return k.Client.DiscoverWorkspaceRepositories(ctx, root)
	}, func(string) (core.WorkspaceRepositoriesResult, error) {
		k.set(func(k *remoteHostKernel) { k.git.discoveries++ })
		return core.WorkspaceRepositoriesResult{}, nil
	})
}

func (k *remoteHostKernel) GitRebaseSession(ctx context.Context, root string) (*core.RebaseSession, error) {
	return onHost(ctx, k, "git.rebaseSession", func() (*core.RebaseSession, error) { return k.Client.GitRebaseSession(ctx, root) },
		func(string) (*core.RebaseSession, error) { return nil, nil })
}

func (k *remoteHostKernel) GitOperationState(ctx context.Context, root string) (core.GitOperation, error) {
	return onHost(ctx, k, "git.operationState", func() (core.GitOperation, error) { return k.Client.GitOperationState(ctx, root) },
		func(string) (core.GitOperation, error) { return core.GitOperation{}, nil })
}

func (k *remoteHostKernel) GitTags(ctx context.Context, root string) ([]core.GitTag, error) {
	return onHost(ctx, k, "git.tags", func() ([]core.GitTag, error) { return k.Client.GitTags(ctx, root) },
		func(string) ([]core.GitTag, error) {
			k.mu.Lock()
			defer k.mu.Unlock()
			return slices.Clone(k.git.tags), nil
		})
}

func (k *remoteHostKernel) GitReferences(ctx context.Context, root string) (core.GitReferences, error) {
	return onHost(ctx, k, "git.references", func() (core.GitReferences, error) { return k.Client.GitReferences(ctx, root) },
		func(string) (core.GitReferences, error) {
			k.mu.Lock()
			defer k.mu.Unlock()
			return k.git.references, nil
		})
}

// GitReferenceTree groups the host's references as Core does: its handler computes from the
// names alone, so the tree is the one this computer's Core builds.
func (k *remoteHostKernel) GitReferenceTree(ctx context.Context, names []string, prioritized map[string]bool) ([]core.ReferenceTreeNode, error) {
	return onHost(ctx, k, "git.referenceTree", func() ([]core.ReferenceTreeNode, error) { return k.Client.GitReferenceTree(ctx, names, prioritized) },
		func(string) ([]core.ReferenceTreeNode, error) {
			return k.Client.GitReferenceTree(context.Background(), names, prioritized)
		})
}

func (k *remoteHostKernel) GitHistoryPage(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
	return onHost(ctx, k, "git.historyPage", func() (core.GitHistoryPage, error) {
		return k.Client.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	}, func(string) (core.GitHistoryPage, error) { return core.GitHistoryPage{}, nil })
}

func (k *remoteHostKernel) GitGraph(ctx context.Context, request core.GraphRequest) (core.Graph, error) {
	return onHost(ctx, k, "git.graph", func() (core.Graph, error) { return k.Client.GitGraph(ctx, request) },
		func(string) (core.Graph, error) { return core.Graph{}, nil })
}

func (k *remoteHostKernel) GitDiff(ctx context.Context, request core.GitDiffRequest) ([]core.GitDiffFile, error) {
	return onHost(ctx, k, "git.diff", func() ([]core.GitDiffFile, error) { return k.Client.GitDiff(ctx, request) },
		func(string) ([]core.GitDiffFile, error) { return nil, nil })
}

func (k *remoteHostKernel) GitBlame(ctx context.Context, root, path string) ([]core.GitBlameLine, error) {
	return onHost(ctx, k, "git.blame", func() ([]core.GitBlameLine, error) { return k.Client.GitBlame(ctx, root, path) },
		func(string) ([]core.GitBlameLine, error) {
			k.mu.Lock()
			defer k.mu.Unlock()
			k.git.blamed = append(k.git.blamed, path)
			return slices.Clone(k.git.blame), nil
		})
}

func (k *remoteHostKernel) RemoteCreateDirectory(_ context.Context, session, path string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.takeFileError(session); err != nil {
		return err
	}
	k.git.created = append(k.git.created, path)
	if k.kinds == nil {
		k.kinds = map[string]core.RemoteFileKind{}
	}
	k.kinds[path] = core.RemoteFileKindDirectory
	return nil
}

// hostGit is a copy of what the host's repository was asked.
func (k *remoteHostKernel) hostGit() remoteHostGit {
	k.mu.Lock()
	defer k.mu.Unlock()
	g := k.git
	g.statuses, g.classified, g.decisions = slices.Clone(g.statuses), slices.Clone(g.classified), slices.Clone(g.decisions)
	g.blamed, g.created = slices.Clone(g.blamed), slices.Clone(g.created)
	return g
}

// trustAtHost records the host folder's trust and where its repository starts before it opens.
func (k *remoteHostKernel) trustAtHost(trust, repository string) {
	k.set(func(k *remoteHostKernel) {
		k.git.trust[remoteTestFolder] = trust
		k.git.repository = repository
	})
}

// watchAt is the watch the host ran last of root.
func (k *remoteHostKernel) watchAt(t *testing.T, root string) *remoteHostWatch {
	t.Helper()
	k.watches.mu.Lock()
	defer k.watches.mu.Unlock()
	for i := len(k.watches.runs) - 1; i >= 0; i-- {
		if k.watches.runs[i].root == root {
			return k.watches.runs[i]
		}
	}
	t.Fatal("the host ran no watch of the folder")
	return nil
}

// sessionKept fails t when the workspace lost its session: a request Core does not answer for a
// remote workspace ends it.
func sessionKept(t *testing.T, logger *treeRecordingLog, p *project, session string) {
	t.Helper()
	if got := countFailures(logger, "remote_session_lost"); got != 0 || p.remote.session != session {
		logger.mu.Lock()
		defer logger.mu.Unlock()
		for _, event := range logger.events {
			if event.Fields["operation"] == "remote_session_lost" {
				t.Logf("lost: %v", event.Fields)
			}
		}
		t.Fatalf("the session was lost %d times", got)
	}
}

// awaitRemoteGit waits until the trusted workspace p read its repository's status and watches its
// git directory over its session.
func (h *harness) awaitRemoteGit(p *project) *remoteGitWatch {
	h.t.Helper()
	dir := filepath.Join(p.root, ".git")
	h.await("the host's status and Git watch", func() bool {
		w := p.observe.remote[dir]
		if w == nil || !p.git.isRepository() {
			return false
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.watching
	})
	h.settle()
	return p.observe.remote[dir]
}

// A folder never decided is asked about before it opens; trusting it records the decision with
// the connection's name and opens it trusted, so its Git runs on the host over the session and
// the notice says Git works there. Neither the host nor its paths are logged.
func TestRemoteWorkspaceAsksToTrustBeforeItOpens(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	lang := h.app.language()
	k.set(func(k *remoteHostKernel) {
		delete(k.git.trust, remoteTestFolder)
		k.git.repository = "."
	})
	h.connectAndBrowse(t)
	h.clickFront("project")
	h.settle()
	h.clickFront(i18n.SharedFormat(lang, "desktop.remote.browse.open", map[string]string{"name": "project"}))
	h.await("the trust question", func() bool { return h.app.remote.trust != nil })
	h.redraw()
	if p := h.app.project; p != nil && p.remote != nil {
		t.Fatal("the folder opened before the question was answered")
	}
	h.clickFront(i18n.Shared(lang, "desktop.remote.trust.trustOpen"))
	h.await("the trusted workspace", func() bool {
		p := h.app.project
		return p != nil && p.remote != nil && p.tree.root != nil && p.tree.root.listed
	})
	p := h.app.project
	h.awaitRemoteGit(p)
	h.redraw()
	g := k.hostGit()
	want := core.RemoteWorkspaceTrustDecision{SessionID: "session-1", Workspace: remoteTestFolder, Trusted: true, Label: remoteTestHost}
	if len(g.decisions) != 1 || g.decisions[0] != want {
		t.Fatalf("recorded %d decisions, want the trust of the folder under the connection's name", len(g.decisions))
	}
	if p.safeMode() || len(g.statuses) == 0 || slices.ContainsFunc(g.statuses, func(s string) bool { return s != "session-1" }) {
		t.Fatalf("safe mode = %v, %d status reads: Git did not run over the session", p.safeMode(), len(g.statuses))
	}
	if !h.showsWrapped(i18n.Shared(lang, "desktop.remote.workspace.banner")) || h.showsWrapped(i18n.Shared(lang, "desktop.remote.workspace.safeBanner")) {
		t.Fatal("the notice does not say the trusted workspace runs Git on the host")
	}
	if got := remoteActions(logger); !slices.Contains(got, "remote.workspace.trust") {
		t.Fatalf("performed %q, want the trust", got)
	}
	sessionKept(t, logger, p, "session-1")
	if event := loggedAny(t, logger, remoteTestHost, remoteTestHome); event != "" {
		t.Fatalf("logged the host or its paths: %s", event)
	}
}

// A folder kept in safe mode opens with Git off and says so; trusting it from the notice records
// the trust and starts Git on the host: the status, and the watch of the git directory, whose
// changes read the status again. A new session watches it again, and nothing of the repository
// is written to the placeholder.
func TestRemoteWorkspaceTrustStartsGitOnTheHost(t *testing.T) {
	h, k, timers, logger := remoteWorkspaceHarness(t)
	lang := h.app.language()
	k.set(func(k *remoteHostKernel) { k.git.repository = "." })
	p := h.openRemoteTestProject(t)
	r := p.remote
	if !p.safeMode() || !p.git.safeMode || !h.showsWrapped(i18n.Shared(lang, "desktop.remote.workspace.safeBanner")) {
		t.Fatal("the folder kept in safe mode did not open in safe mode")
	}
	if g := k.hostGit(); len(g.statuses) != 0 || k.watchRuns() != 1 {
		t.Fatalf("%d status reads, %d watches: Git ran in safe mode", len(g.statuses), k.watchRuns())
	}

	h.app.askToTrustProject(p, nil)
	h.redraw()
	h.clickFront(i18n.Shared(lang, "desktop.trust.trustProject"))
	w := h.awaitRemoteGit(p)
	host := k.watchAt(t, remoteTestFolder+"/.git")
	if w.session != "session-1" || host.session != "session-1" || len(host.excludes) != 0 {
		t.Fatalf("watched the git directory over %q excluding %d folders, want the session and the whole folder", host.session, len(host.excludes))
	}
	if g := k.hostGit(); len(g.decisions) != 1 || !g.decisions[0].Trusted || g.decisions[0].Workspace != remoteTestFolder {
		t.Fatal("trusting the workspace did not record its trust")
	}

	reads := len(k.hostGit().statuses)
	host.changed(t, ".git/HEAD")
	head := filepath.Join(p.root, ".git", "HEAD")
	h.await("the classified change and the status read after it", func() bool {
		g := k.hostGit()
		return slices.ContainsFunc(g.classified, func(paths []string) bool { return slices.Contains(paths, head) }) && len(g.statuses) > reads
	})
	h.settle()
	sessionKept(t, logger, p, "session-1")

	k.set(func(k *remoteHostKernel) {
		k.once = &core.Error{Command: "remote.serverState", Code: core.CodeConnectionClosed, Message: "closed"}
	})
	h.fire(t, timers)
	host.awaitEnd(t)
	h.fireReconnect(t, timers, r)
	h.await("the second session", func() bool { return r.session == "session-2" && !r.beating })
	if w := h.awaitRemoteGit(p); w.session != "session-2" || k.watchAt(t, remoteTestFolder+"/.git").session != "session-2" {
		t.Fatal("the new session does not watch the git directory")
	}
	if _, err := os.Lstat(filepath.Join(p.root, ".git")); err == nil {
		t.Fatal("the repository's metadata was written to the placeholder")
	}
	if event := loggedAny(t, logger, remoteTestHost, remoteTestHome); event != "" {
		t.Fatalf("logged the host or its paths: %s", event)
	}
}

// The bound command still reads native placeholder paths. The payload-only
// effects command needs the original POSIX names, including on Windows.
func TestRemoteGitMetadataEffectsUseHostPaths(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	k.trustAtHost(core.WorkspaceTrusted, ".")
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	idle := func() bool {
		return !p.observe.running && !p.nested.discovering && p.gitRead.generation == 0
	}
	h.await("initial remote Git reads", idle)
	names := []string{".git/HEAD", ".git/index", ".git/config", ".git/info/exclude", ".git/head"}
	if runtime.GOOS != "windows" {
		// A backslash is part of the name, not a separator, on a POSIX client.
		names = append(names, `.git/info\exclude`)
	}
	changes := make([]core.RemoteWatchChange, len(names))
	hostPaths := make([]string, len(names))
	localPaths := make([]string, len(names))
	for i, name := range names {
		hostPaths[i] = remoteTestFolder + "/" + name
		changes[i] = core.RemoteWatchChange{Path: hostPaths[i], Kind: "modified"}
		localPaths[i] = filepath.Join(p.root, filepath.FromSlash(name))
	}
	host := k.watchAt(t, remoteTestFolder+"/.git")
	// An unrepresentable host name must not silently disappear. Windows
	// cannot name this POSIX entry, and no client accepts a relative path.
	unmapped := "relative/HEAD"
	if runtime.GOOS == "windows" {
		unmapped = remoteTestFolder + `/.git/worktrees/branch\name/HEAD`
	}
	requireRescan := func(reason string, changes []core.RemoteWatchChange, overflow bool) {
		t.Helper()
		before := k.hostGit()
		host.deliver(t, func(events core.RemoteWatchEvents) { events.Changed(changes, overflow) })
		h.await("status after "+reason, func() bool {
			return idle() && len(k.hostGit().statuses) > len(before.statuses)
		})
		if k.hostGit().discoveries == before.discoveries {
			t.Errorf("no repository discovery after %s", reason)
		}
	}
	requireRescan("an unmappable host path", []core.RemoteWatchChange{
		{Path: remoteTestFolder + "/.git/index", Kind: "modified"},
		{Path: unmapped, Kind: "modified"},
	}, false)
	if countFailures(logger, "git_metadata_changes") != 1 || loggedAny(t, logger, unmapped, remoteTestHome) != "" {
		t.Error("expected one mapping failure without disclosing remote paths")
	}
	requireRescan("a lost batch", nil, true)

	requireRescan("remote Git metadata changes", changes, false)
	git := k.hostGit()
	if len(git.classified) != 1 || !slices.Equal(git.classified[0], localPaths) {
		t.Fatalf("bound command classified %q, want native placeholders %q", git.classified, localPaths)
	}
	got := git.effects
	dir := remoteTestFolder + "/.git"
	if got.platform != "posix" || got.metadata.GitDirectory != dir || got.metadata.GitCommonDirectory != dir || !slices.Equal(got.paths, hostPaths) {
		t.Fatalf("payload-only command used %q %+v and %q, want POSIX host paths %q", got.platform, got.metadata, got.paths, hostPaths)
	}
	if len(got.results) != len(names) {
		t.Fatalf("got %d effects for %d remote paths", len(got.results), len(names))
	}
	for i, effect := range got.results {
		want := names[i] == ".git/HEAD" || names[i] == ".git/config" || names[i] == ".git/info/exclude"
		if effect.AffectsIgnoreRules != want || effect.AffectsRepositories != want {
			t.Errorf("%s effects = %+v, want repository and ignore changes %v", names[i], effect, want)
		}
	}
}

// Losing the connection revokes permission immediately. Reconnecting reads the host folder's
// current decision before starting Git, including a decision changed while disconnected.
func TestRemoteReconnectRechecksWorkspaceTrust(t *testing.T) {
	for _, failed := range []bool{false, true} {
		name := "revoked"
		if failed {
			name = "unreadable"
		}
		t.Run(name, func(t *testing.T) {
			h, k, timers, logger := remoteWorkspaceHarness(t)
			k.trustAtHost(core.WorkspaceTrusted, ".")
			p := h.openRemoteTestProject(t)
			h.awaitRemoteGit(p)
			h.app.loseRemote(p, p.remote.session, &core.Error{Code: core.CodeConnectionClosed})
			if !p.safeMode() {
				t.Fatal("the disconnected workspace retained permission to run code")
			}
			if failed {
				k.set(func(k *remoteHostKernel) { k.git.trustErr = &core.Error{Code: core.CodeParseFailed} })
			} else {
				k.trustAtHost(core.WorkspaceDistrusted, ".")
			}
			h.fireReconnect(t, timers, p.remote)
			h.await("the second session", func() bool { return p.remote.session == "session-2" && !p.remote.beating })
			h.settle()
			if !p.safeMode() || slices.Contains(k.hostGit().statuses, "session-2") {
				t.Fatal("reconnecting reused permission without a current trust decision")
			}
			if failed && countFailures(logger, "remote_trust_read") != 1 {
				t.Fatal("the failed trust read was not logged")
			}
		})
	}
}

type reconnectLogKernel struct {
	*remoteHostKernel
	connectStarted       chan struct{}
	releaseConnect       <-chan struct{}
	firstSession         string
	workspaceRoot        string
	reconnectedRepo      string
	failDiscovery        bool
	failSelection        bool
	discoveries          int
	rootStatusReads      int
	rootStatusAfterWatch int
	gitWatchStarted      bool
	gitWatchReached      bool
	releaseGitWatch      <-chan struct{}
	history              []reconnectLogRead
}

type reconnectLogRead struct{ session, root string }

func (k *reconnectLogKernel) RemoteConnect(ctx context.Context, request core.RemoteConnectRequest) (core.RemoteConnectResult, error) {
	close(k.connectStarted)
	select {
	case <-k.releaseConnect:
		return k.remoteHostKernel.RemoteConnect(ctx, request)
	case <-ctx.Done():
		return core.RemoteConnectResult{}, ctx.Err()
	}
}

func (k *reconnectLogKernel) DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
	id := "nested"
	if logRemoteSession(ctx) != k.firstSession {
		k.mu.Lock()
		k.discoveries++
		if k.failDiscovery {
			k.failDiscovery = false
			k.mu.Unlock()
			return core.WorkspaceRepositoriesResult{}, &core.Error{Code: core.CodePermissionDenied}
		}
		k.mu.Unlock()
		id = k.reconnectedRepo
	}
	if id == "" {
		return core.WorkspaceRepositoriesResult{}, nil
	}
	return core.WorkspaceRepositoriesResult{
		Repositories: []core.WorkspaceRepository{{ID: id, Name: id, Path: filepath.ToSlash(filepath.Join(root, id)), Role: core.RepositoryNested}},
	}, nil
}

func (k *reconnectLogKernel) RemoteRunWatch(ctx context.Context, session, root string, excludes []string, events core.RemoteWatchEvents) error {
	if session != k.firstSession && root == remoteTestFolder+"/.git" {
		k.mu.Lock()
		k.gitWatchReached = true
		release := k.releaseGitWatch
		k.mu.Unlock()
		if release != nil {
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		origStarted := events.Started
		events.Started = func() {
			k.mu.Lock()
			k.gitWatchStarted = true
			k.mu.Unlock()
			if origStarted != nil {
				origStarted()
			}
		}
	}
	return k.remoteHostKernel.RemoteRunWatch(ctx, session, root, excludes, events)
}

func (k *reconnectLogKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	if root == k.workspaceRoot && logRemoteSession(ctx) != k.firstSession {
		k.mu.Lock()
		k.rootStatusReads++
		if k.gitWatchStarted {
			k.rootStatusAfterWatch++
		}
		k.mu.Unlock()
	}
	return k.remoteHostKernel.GitStatus(ctx, root)
}

func (k *reconnectLogKernel) GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error) {
	return k.GitStatus(ctx, root)
}

func (*reconnectLogKernel) AssignRepositoryColors(context.Context, core.RepositoryColorRequest) (core.RepositoryColors, error) {
	return core.RepositoryColors{}, nil
}

func (k *reconnectLogKernel) SelectWorkspaceRepository(ctx context.Context, repos []core.WorkspaceRepository, selected string) (core.WorkspaceRepositorySelection, error) {
	if k.failSelection && len(repos) == 1 && repos[0].ID == k.reconnectedRepo {
		k.failSelection = false
		return core.WorkspaceRepositorySelection{}, &core.Error{Code: core.CodePermissionDenied}
	}
	return k.remoteHostKernel.SelectWorkspaceRepository(ctx, repos, selected)
}

func (*reconnectLogKernel) GroupWorkspaceChanges(context.Context, []core.WorkspaceRepositoryChanges) (core.WorkspaceChangeGroups, error) {
	return core.WorkspaceChangeGroups{}, nil
}

func (k *reconnectLogKernel) GitHistoryPage(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
	if limit != logPageSize {
		return k.remoteHostKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	}
	session := logRemoteSession(ctx)
	k.mu.Lock()
	k.history = append(k.history, reconnectLogRead{session, root})
	k.mu.Unlock()
	return core.GitHistoryPage{Commits: []core.GitCommit{{Hash: session}}, NextCursor: session, HasMore: true}, nil
}

func (*reconnectLogKernel) CloseGitHistoryCursor(context.Context, string, string) (bool, error) {
	return true, nil
}

// settleReconnectLog drains published results and any work their callbacks start.
func (h *harness) settleReconnectLog(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		h.settleWithin(ctx)
		if h.app.tasks.running.Count() != 0 {
			continue
		}
		h.app.tasks.mu.Lock()
		idle := len(h.app.tasks.pending) == 0
		h.app.tasks.mu.Unlock()
		if idle {
			return
		}
	}
	t.Fatalf("reconnect results did not settle: %v (%s)", ctx.Err(), h.taskState())
}

func TestGitLogRestartsNestedHistoryAfterRemoteReconnect(t *testing.T) {
	for _, test := range []struct {
		name, reconnectedRepo string
		recheckTrust          bool
		retryDiscovery        bool
		retrySelection        bool
		watchRepository       bool
	}{
		{name: "current-trust", reconnectedRepo: "nested"},
		{name: "watch-refreshes-current-trust", reconnectedRepo: "nested", watchRepository: true},
		{name: "trust-edited-while-connecting", reconnectedRepo: "nested", recheckTrust: true},
		{name: "repository-replaced", reconnectedRepo: "replacement"},
		{name: "repository-removed"},
		{name: "refresh-retries-discovery", reconnectedRepo: "replacement", retryDiscovery: true},
		{name: "refresh-retries-selection", reconnectedRepo: "replacement", retrySelection: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, host, _, _ := remoteWorkspaceHarness(t)
			rootRepo := ""
			if test.watchRepository {
				rootRepo = "."
			}
			host.trustAtHost(core.WorkspaceTrusted, rootRepo)
			p := h.openRemoteTestProject(t)
			release, unblock := context.WithCancel(t.Context())
			defer unblock()
			firstSession := p.remote.session
			k := &reconnectLogKernel{
				remoteHostKernel: host, connectStarted: make(chan struct{}), releaseConnect: release.Done(),
				firstSession: firstSession, workspaceRoot: p.root, reconnectedRepo: test.reconnectedRepo,
				failDiscovery: test.retryDiscovery, failSelection: test.retrySelection,
			}
			h.app.kernel = k
			h.app.loadNestedRepos(p)
			h.await("the nested repository selected for Git Log", func() bool { return p.nested.logRepo == "nested" })
			h.app.loadLog(p)
			h.settleReconnectLog(t)
			if p.log.cursor == "" || p.log.cursor != firstSession {
				t.Fatalf("opening history in session %q yielded cursor %q, more %v, load error %v", firstSession, p.log.cursor, p.log.hasMore, p.log.err)
			}
			k.mu.Lock()
			beforeReconnect := len(k.history)
			k.mu.Unlock()

			h.app.loseRemote(p, p.remote.session, &core.Error{Code: core.CodeConnectionClosed})
			h.app.reconnectRemote(p, true)
			wait, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			select {
			case <-k.connectStarted:
			case <-wait.Done():
				t.Fatal("the second connection did not reach its gate")
			}
			if test.recheckTrust {
				// The settings callback invalidates the trust read for the in-flight connection.
				h.app.reloadProjectTrust(p)
			}
			unblock()
			h.await("the trusted second session", func() bool {
				return p.remote.session != "" && p.remote.session != firstSession && !p.safeMode()
			})
			if test.watchRepository {
				h.awaitRemoteGit(p)
			}
			h.settleReconnectLog(t)

			if p.git.safeMode {
				t.Error("the Git view still presents the trusted session as safe mode")
			}
			wantDiscoveries := 1
			if test.retryDiscovery || test.retrySelection {
				if p.log.hasMore || p.nested.logRepo != "nested" {
					t.Fatal("the failed repository refresh changed the selection or resumed paging")
				}
				if test.retrySelection && p.logRepo() != nil {
					t.Fatal("the failed selection did not see the replacement repository list")
				}
				h.app.runLogView(p, logViewRefresh)
				h.settleReconnectLog(t)
				wantDiscoveries++
			}
			k.mu.Lock()
			history := slices.Clone(k.history[beforeReconnect:])
			discoveries := k.discoveries
			rootStatusReads := k.rootStatusReads
			rootStatusAfterWatch := k.rootStatusAfterWatch
			k.mu.Unlock()
			if test.watchRepository {
				// Resolving Git metadata and watch startup coalesce into one status read when the
				// watch starts within the debounce window, or two if watch startup arrives after
				// the initial read; either way a status read must run after the watch is active.
				if rootStatusReads < 1 || rootStatusReads > 2 || rootStatusAfterWatch < 1 {
					t.Errorf("the watched workspace refreshed Git status %d times (%d after watch started), want 1-2 reads with at least 1 after watch startup", rootStatusReads, rootStatusAfterWatch)
				}
			}
			if discoveries != wantDiscoveries {
				t.Errorf("new session discovered repositories %d times, want %d", discoveries, wantDiscoveries)
			}
			if test.reconnectedRepo == "" {
				if len(history) != 0 || p.nested.logRepo != "" || len(p.log.commits) != 0 || p.log.hasMore {
					t.Fatalf("removing the last repository left history reads %v, selected repository %q and %d commits", history, p.nested.logRepo, len(p.log.commits))
				}
				return
			}
			want := []reconnectLogRead{{p.remote.session, filepath.Join(p.root, test.reconnectedRepo)}}
			if !slices.Equal(history, want) || p.nested.logRepo != test.reconnectedRepo || p.log.cursor != p.remote.session || !p.log.hasMore {
				t.Fatalf("nested history reads after reconnect %q, selected repository %q, cursor %q, can load more %v", history, p.nested.logRepo, p.log.cursor, p.log.hasMore)
			}
		})
	}
}

// When a remote Git watch finishes installing only after the initial post-reconnect status read,
// reporting watch startup must still trigger a follow-up status read to close the installation gap.
func TestRemoteGitWatchStartupAfterInitialStatusRescansGap(t *testing.T) {
	h, host, _, _ := remoteWorkspaceHarness(t)
	host.trustAtHost(core.WorkspaceTrusted, ".")
	p := h.openRemoteTestProject(t)
	releaseConnect, unblockConnect := context.WithCancel(t.Context())
	defer unblockConnect()
	releaseWatch, unblockWatch := context.WithCancel(t.Context())
	defer unblockWatch()
	firstSession := p.remote.session
	k := &reconnectLogKernel{
		remoteHostKernel: host,
		connectStarted:   make(chan struct{}),
		releaseConnect:   releaseConnect.Done(),
		firstSession:     firstSession,
		workspaceRoot:    p.root,
		reconnectedRepo:  "nested",
		releaseGitWatch:  releaseWatch.Done(),
	}
	h.app.kernel = k
	h.app.loadNestedRepos(p)
	h.await("the nested repository selected for Git Log", func() bool { return p.nested.logRepo == "nested" })
	h.app.loadLog(p)
	h.settleReconnectLog(t)

	h.app.loseRemote(p, p.remote.session, &core.Error{Code: core.CodeConnectionClosed})
	h.app.reconnectRemote(p, true)
	wait, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case <-k.connectStarted:
	case <-wait.Done():
		t.Fatal("the second connection did not reach its gate")
	}
	unblockConnect()
	h.await("the trusted second session", func() bool {
		return p.remote.session != "" && p.remote.session != firstSession && !p.safeMode()
	})
	h.await("the replacement Git watch reached its gate", func() bool {
		k.mu.Lock()
		defer k.mu.Unlock()
		return k.gitWatchReached
	})
	h.await("initial status read before remote watch starts", func() bool {
		k.mu.Lock()
		defer k.mu.Unlock()
		return k.rootStatusReads == 1
	})
	h.settleReconnectLog(t)
	k.mu.Lock()
	initialReads := k.rootStatusReads
	initialAfterWatch := k.rootStatusAfterWatch
	k.mu.Unlock()
	if initialReads != 1 || initialAfterWatch != 0 {
		t.Fatalf("before watch startup: status reads = %d (%d after watch), want 1 (0 after watch)", initialReads, initialAfterWatch)
	}

	unblockWatch()
	h.awaitRemoteGit(p)
	h.settleReconnectLog(t)

	k.mu.Lock()
	totalReads := k.rootStatusReads
	afterWatchReads := k.rootStatusAfterWatch
	discoveries := k.discoveries
	k.mu.Unlock()
	if totalReads != 2 || afterWatchReads != 1 {
		t.Fatalf("after delayed watch startup: status reads = %d (%d after watch), want 2 (1 after watch)", totalReads, afterWatchReads)
	}
	if discoveries != 1 {
		t.Fatalf("new session discovered repositories %d times, want 1", discoveries)
	}
}

// Excluding a file adds its pattern to the host repository's info/exclude: the folder Git
// creates from its template is created when missing, and a file that does not end its last line
// gets the line ended first.
func TestRemoteWorkspaceExcludesOnTheHost(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	k.trustAtHost(core.WorkspaceTrusted, ".")
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	exclude := remoteTestFolder + "/.git/info/exclude"

	h.app.excludeLocally(p, core.GitChange{Path: "build/"})
	h.await("the first exclusion", func() bool { text, _ := k.file(exclude); return text == "/build/\n" })
	if got := k.hostGit().created; !slices.Equal(got, []string{remoteTestFolder + "/.git/info"}) {
		t.Fatalf("created %q, want the missing info folder", got)
	}
	k.put(exclude, "# local\n/build/")
	h.app.excludeLocally(p, core.GitChange{Path: "out.log"})
	h.await("the second exclusion", func() bool { text, _ := k.file(exclude); return text == "# local\n/build/\n/out.log\n" })
	h.settle()
	if got := countFailures(logger, "git_exclude"); got != 0 || len(k.hostGit().created) != 1 {
		t.Fatalf("%d exclusions failed: the existing file was not added to", got)
	}
	sessionKept(t, logger, p, "session-1")
}

func TestRemoteWorkspaceIgnoreRejectsSymlinks(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	k.trustAtHost(core.WorkspaceTrusted, ".")
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	host := h.app.remoteDocuments(p)
	for _, name := range []string{".gitignore", ".git/info/exclude"} {
		file := remoteTestFolder + "/" + name
		k.set(func(k *remoteHostKernel) {
			k.kinds = map[string]core.RemoteFileKind{file: core.RemoteFileKindSymlink}
		})
		err := host.appendIgnoreFile(t.Context(), filepath.Join(p.root, name), func([]byte) (string, error) {
			t.Fatal("planned an append through a host link")
			return "", nil
		})
		if !errors.Is(err, documentio.ErrSymbolicLink) {
			t.Fatalf("%s: expected symlink error, got %v", name, err)
		}
	}
}

func TestRemoteWorkspaceIgnoreHonorsHostNegations(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	k.trustAtHost(core.WorkspaceTrusted, ".")
	k.set(func(k *remoteHostKernel) { k.git.ignoreCase = true })
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	root := remoteTestFolder + "/.gitignore"
	const original = "/reports/keep.log\n!local.log\n"
	k.put(root, original)
	k.put(remoteTestFolder+"/reports/.gitignore", "!KEEP*.LOG\n")
	// Even an existing exact rule must not produce a false success.
	h.app.addToGitignore(p, core.GitChange{Path: "reports/keep.log", Untracked: true})
	h.await("host child negation", func() bool { return countFailures(logger, "git_gitignore") == 1 })
	h.app.excludeLocally(p, core.GitChange{Path: "local.log", Untracked: true})
	h.await("host root negation", func() bool { return countFailures(logger, "git_exclude") == 1 })
	h.settle()
	if got, _ := k.file(root); got != original {
		t.Fatalf("changed host .gitignore to %q", got)
	}
	if _, ok := k.file(remoteTestFolder + "/.git/info/exclude"); ok {
		t.Fatal("created an ineffective host exclusion")
	}
	h.app.addToGitignore(p, core.GitChange{Path: "reports/other.log", Untracked: true})
	h.await("unrelated host rule appended at root", func() bool {
		got, _ := k.file(root)
		return got == original+"/reports/other.log\n"
	})
	h.settle()
}

func TestRemoteWorkspaceExcludePreservesConcurrentEdit(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	k.trustAtHost(core.WorkspaceTrusted, ".")
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	exclude := remoteTestFolder + "/.git/info/exclude"
	k.put(exclude, "# original\n")
	host := h.app.remoteDocuments(p)
	ctx := t.Context()
	err := host.appendIgnoreFile(ctx, filepath.Join(p.root, ".git", "info", "exclude"), func(existing []byte) (string, error) {
		// The read has returned its version; change the host before the write.
		k.put(exclude, "# concurrent edit\n")
		return k.GitLocalExcludePlan(ctx, "out.log", existing, false)
	})
	if !errors.Is(err, documentio.ErrConflict) {
		t.Fatalf("exclude returned %v, want a file version conflict", err)
	}
	if got, ok := k.file(exclude); !ok || got != "# concurrent edit\n" {
		t.Fatalf("host exclude file is %q, want the concurrent edit intact", got)
	}
}

func TestRemoteWorkspaceExcludeUsesHostIgnoreCase(t *testing.T) {
	for _, tc := range []struct {
		name       string
		ignoreCase bool
		want       string
	}{
		{name: "ignoreCase=true", ignoreCase: true, want: "/out.log\n!/OUT*.LOG\n/out.log\n"},
		{name: "ignoreCase=false", ignoreCase: false, want: "/out.log\n!/OUT*.LOG\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, k, _, logger := remoteWorkspaceHarness(t)
			k.trustAtHost(core.WorkspaceTrusted, ".")
			k.set(func(k *remoteHostKernel) { k.git.ignoreCase = tc.ignoreCase })
			p := h.openRemoteTestProject(t)
			h.awaitRemoteGit(p)

			exclude := remoteTestFolder + "/.git/info/exclude"
			k.put(exclude, "/out.log\n!/OUT*.LOG\n")
			reads := len(k.hostGit().statuses)
			genBefore := p.gitStatusGeneration.Load()

			h.app.excludeLocally(p, core.GitChange{Path: "out.log"})
			h.await("remote exclusion and host status reload", func() bool {
				read := p.currentGitStatusRead()
				return len(k.hostGit().statuses) > reads && p.gitStatusGeneration.Load() > genBefore && read != nil && read.completed
			})
			h.settle()

			if got, ok := k.file(exclude); !ok || got != tc.want {
				t.Fatalf("host exclude file = %q (ok=%v), want %q", got, ok, tc.want)
			}
			if got := countFailures(logger, "git_exclude"); got != 0 {
				t.Fatalf("%d exclusions failed", got)
			}
			sessionKept(t, logger, p, "session-1")
		})
	}
}

// The blame of a file shows the host's text of it beside Core's annotations.
func TestRemoteWorkspaceBlamesTheHostsFile(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	k.put(remoteTestReadme, "# Project\nText\n")
	k.trustAtHost(core.WorkspaceTrusted, ".")
	k.set(func(k *remoteHostKernel) {
		k.git.blame = []core.GitBlameLine{{Line: 1, Hash: "a1", AuthorName: "Dev", AuthorTime: 1}, {Line: 2, Hash: "a1", AuthorName: "Dev", AuthorTime: 1}}
	})
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	h.app.openBlame(p, "README.md")
	h.await("the blame", func() bool { return !p.review.blame.loading })
	b := &p.review.blame
	if b.err != "" || len(b.lines) != 2 || !slices.Equal(b.text, []string{"# Project", "Text"}) {
		t.Fatalf("blame failed = %v with %d lines and %d of text, want the host's file", b.err != "", len(b.lines), len(b.text))
	}
	if got := k.hostGit().blamed; !slices.Equal(got, []string{"README.md"}) {
		t.Fatalf("blamed %q, want the file", got)
	}
	sessionKept(t, logger, p, "session-1")
}

// The blame of a remote symlink shows the link's own stored target rather than the target file.
func TestRemoteWorkspaceBlamesSymlinkTarget(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	k.put(remoteTestFolder+"/A.txt", "first\n")
	linkPath := remoteTestFolder + "/shortcut.txt"
	k.trustAtHost(core.WorkspaceTrusted, ".")
	k.set(func(k *remoteHostKernel) {
		k.kinds = map[string]core.RemoteFileKind{linkPath: core.RemoteFileKindSymlink}
		k.symlinkTargets = map[string]string{linkPath: "A.txt"}
		k.git.blame = []core.GitBlameLine{{Line: 1, Hash: "b2", AuthorName: "Dev", AuthorTime: 1}}
	})
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	h.app.openBlame(p, "shortcut.txt")
	h.await("the symlink blame", func() bool { return !p.review.blame.loading })
	b := &p.review.blame
	if b.err != "" || len(b.lines) != 1 || !slices.Equal(b.text, []string{"A.txt"}) {
		t.Fatalf("remote symlink blame = {err:%q lines:%+v text:%q}, want [\"A.txt\"]", b.err, b.lines, b.text)
	}
	// A symlink whose target could not be represented (empty SymlinkTarget) fails without reading target file.
	k.set(func(k *remoteHostKernel) {
		k.symlinkTargets = nil
	})
	h.app.openBlame(p, "shortcut.txt")
	h.await("unreadable remote symlink blame", func() bool { return !p.review.blame.loading })
	wantReason := h.app.documentReason(documentio.ErrSymbolicLink)
	if !strings.Contains(b.err, wantReason) {
		t.Fatalf("expected localized symlink error containing %q, got err=%q text=%q", wantReason, b.err, b.text)
	}
	sessionKept(t, logger, p, "session-1")
}

// A folder inside a repository that starts above it on the host keeps its Git views empty and
// says why, rather than show changes the project tree does not hold.
func TestRemoteWorkspaceSaysItsRepositoryStartsAbove(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	lang := h.app.language()
	k.trustAtHost(core.WorkspaceTrusted, "above")
	p := h.openRemoteTestProject(t)
	h.await("the status", func() bool { return p.git.remoteAbove })
	above := i18n.Shared(lang, "desktop.remote.workspace.gitAbove")
	for _, window := range []string{itemCommit, itemGit} {
		h.app.openToolWindow(window)
		h.redraw()
		if !h.showsWrapped(above) {
			t.Fatalf("the %s tool window does not say the repository starts above the folder", window)
		}
	}
	if _, ok := p.git.changeCount(); ok || p.git.branch() != "" || countFailures(logger, "git_status") != 0 {
		t.Fatal("the repository above the folder was shown or logged as a failure")
	}
	sessionKept(t, logger, p, "session-1")
}

// What runs the project's code on this computer refuses in a trusted remote workspace too, and
// says so: Debug, the current file's run, a run that is not a configuration, the tests and the
// build tasks, and the Debug tool window. Run configurations start on the host
// (remote_run_test.go).
func TestRemoteWorkspaceRefusesToRunItsCode(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	lang := h.app.language()
	k.trustAtHost(core.WorkspaceTrusted, ".")
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	h.app.titleStart(p, titleActionDebug)
	h.app.performCurrentFileAction(p, titleActionRun)
	h.app.startRun(p, "run", func(*App, *project) { t.Error("a run started") })
	h.app.startTests(p, testSelection{})
	if _, err := h.app.runBuildTask(p, "project", "target", "task", nil); err == nil {
		t.Fatal("a build task started")
	}
	h.settle()
	for _, operation := range []string{"title_run", "run_current_file", "run_start", "test_start", "build_task"} {
		if !rejected(logger, operation, "remote_workspace") {
			t.Fatalf("%s was not logged as refused", operation)
		}
	}
	localOnly := i18n.Shared(lang, "desktop.remote.workspace.localOnly")
	if !h.notified(localOnly) || p.trust.asking {
		t.Fatal("the refusal was not notified, or the trusted workspace asked to be trusted")
	}
	h.app.openToolWindow(itemDebug)
	h.redraw()
	if !h.showsWrapped(localOnly) {
		t.Fatal("the Debug tool window does not say it does not work here")
	}
	sessionKept(t, logger, p, "session-1")
}

// When a remote workspace watch excludes plugin-hidden folders (e.g. "target"), Git can still
// track files inside them, so window activation must retain its fallback git.status read; when no
// excludes are configured and both workspace and metadata watches are healthy, activation skips
// redundant blind status scans.
func TestRemoteWorkspaceGitActivationFallsBackWhenWatchHasExcludes(t *testing.T) {
	prev := remoteWatchExcludeNames()
	t.Cleanup(func() { setRemoteWatchExcludes(prev) })

	// With a configured exclusion, activation falls back to reading Git status.
	setRemoteWatchExcludes([]string{"target"})
	h, k, _, _ := remoteWorkspaceHarness(t)
	k.trustAtHost(core.WorkspaceTrusted, ".")
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	h.await("remote workspace watch active", func() bool { return p.remoteWatching() })

	if p.workspaceTreeWatchHealthy() {
		t.Fatal("workspaceTreeWatchHealthy = true while remote watch has excludes, want false")
	}
	if p.worktreeWatchCoversRepository() {
		t.Fatal("worktreeWatchCoversRepository = true while remote watch has excludes, want false")
	}
	k.mu.Lock()
	beforeExcluded := len(k.git.statuses)
	k.mu.Unlock()
	h.config.OnFocusLost()
	h.config.OnActivate()
	h.await("activation fallback git.status with remote excludes", func() bool {
		k.mu.Lock()
		defer k.mu.Unlock()
		return len(k.git.statuses) > beforeExcluded
	})

	// Without excludes, healthy workspace and metadata watches skip blind activation status scans.
	setRemoteWatchExcludes(nil)
	h2, k2, _, _ := remoteWorkspaceHarness(t)
	k2.trustAtHost(core.WorkspaceTrusted, ".")
	p2 := h2.openRemoteTestProject(t)
	h2.awaitRemoteGit(p2)
	h2.await("remote workspace watch active without excludes", func() bool { return p2.remoteWatching() })

	if !p2.workspaceTreeWatchHealthy() || !p2.worktreeWatchCoversRepository() {
		t.Fatalf("healthy remote watch without excludes reported workspace=%v cover=%v, want true/true", p2.workspaceTreeWatchHealthy(), p2.worktreeWatchCoversRepository())
	}
	k2.mu.Lock()
	beforeClean := len(k2.git.statuses)
	k2.mu.Unlock()
	h2.config.OnFocusLost()
	h2.config.OnActivate()
	h2.settle()
	k2.mu.Lock()
	afterClean := len(k2.git.statuses)
	k2.mu.Unlock()
	if afterClean != beforeClean {
		t.Fatalf("healthy remote watch without excludes ran blind git.status on activation (%d -> %d)", beforeClean, afterClean)
	}
}
