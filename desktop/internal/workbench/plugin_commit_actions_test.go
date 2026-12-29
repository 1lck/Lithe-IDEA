package workbench

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
)

const commitActionsPluginID = "dev.lithe.test.commit-actions"

// commitActionFixture is one ui.commitActions entry of the test plugin.
type commitActionFixture struct {
	suffix, title string
	// icon is one of the contract's host icons, "plugin" when empty.
	icon               string
	needsStagedChanges bool
}

// commitActionOptions installs a plugin with actions whose backend kernel plays, for a window on a
// real repository.
func commitActionOptions(t *testing.T, kernel *workbenchPluginViewKernel, theme, language string, actions ...commitActionFixture) Options {
	t.Helper()
	declared := make([]map[string]any, 0, len(actions))
	kernel.functions = nil
	for i, action := range actions {
		icon := cmp.Or(action.icon, "plugin")
		kernel.functions = append(kernel.functions, "commit."+action.suffix)
		declared = append(declared, map[string]any{
			"id": commitActionsPluginID + "." + action.suffix, "title": action.title, "function": "commit." + action.suffix,
			"order": i, "needsStagedChanges": action.needsStagedChanges, "icon": map[string]string{"host": icon},
		})
	}
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion": 0, "id": commitActionsPluginID, "displayName": "Commit Convention", "version": "1.0.0", "pluginAPIVersion": 0,
		"requires":         map[string]int{"backend": 0, "ui": 0},
		"vendor":           map[string]string{"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions":      []string{"backend.launch", "git.staged.read", "ui.contribute", "workspace.metadata"},
		"activationEvents": []string{},
		"ui":               map[string]any{"commitActions": declared},
		"backend":          map[string]any{"launch": map[string]string{"kind": "packaged", "path": "bin/backend"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pluginRoot := t.TempDir()
	dir := filepath.Join(pluginRoot, commitActionsPluginID, "1.0.0")
	writeFixture(t, dir, map[string]string{pluginpkg.ManifestFile: string(manifest), "bin/.keep": ""})
	copyTestBinary(t, filepath.Join(dir, "bin", "backend"))
	preferences := themedTestStore(t, theme)
	if err := pluginstate.New(preferences).SetEnabled(commitActionsPluginID, true); err != nil {
		t.Fatal(err)
	}
	return Options{
		Kernel: &gitKernel{Client: core.NewClient()}, PluginKernel: kernel, PluginRoot: pluginRoot,
		Store: preferences, Languages: []string{language},
	}
}

// openCommitActions opens root's commit tool window with the test plugin's buttons in it.
func openCommitActions(t *testing.T, h *harness, root string) *project {
	t.Helper()
	t.Cleanup(func() {
		if h.app.plugins != nil {
			h.app.plugins.DetachWorkspaces()()
		}
	})
	p := h.openCommit(root)
	h.app.reloadPluginLanguages()
	h.settleChain()
	if len(h.app.commitActionsOf(p)) == 0 {
		_, open := h.app.plugins.Contexts.ByPath(p.root)
		t.Fatalf("the commit area offers no plugin action: read %d, workspace open %v, notified %q", len(h.app.pluginCommitActions), open, lastNotification(h))
	}
	return p
}

// stagedToken is the token lithe/host/git/stagedChanges hands a plugin now.
func stagedToken(t *testing.T, h *harness, root string) string {
	t.Helper()
	snapshot := stagedSnapshot(t, h, root)
	if len(snapshot.Token) != 64 {
		t.Fatalf("token = %q", snapshot.Token)
	}
	return snapshot.Token
}

type stagedSnapshotAnswer struct {
	Repositories []struct {
		Root   string `json:"root"`
		Branch string `json:"branch"`
		Files  []struct {
			Path string `json:"path"`
			Diff string `json:"diff"`
		} `json:"files"`
	} `json:"repositories"`
	Token string `json:"token"`
}

func stagedSnapshot(t *testing.T, h *harness, root string) stagedSnapshotAnswer {
	t.Helper()
	raw, err := callOnWindow(h, "staged changes", func(ctx context.Context) (json.RawMessage, error) {
		return pluginWorkbench{app: h.app}.StagedChanges(ctx, root, 0)
	})
	if err != nil {
		t.Fatal(err)
	}
	var snapshot stagedSnapshotAnswer
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

// awaitCommitActionCall waits until the backend got the call the last click started, and paints the
// running action.
func awaitCommitActionCall(t *testing.T, h *harness, started <-chan recordedViewCall) recordedViewCall {
	t.Helper()
	select {
	case call := <-started:
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		return call
	case <-time.After(8 * time.Second):
		t.Fatalf("the action did not call its function: %q", lastNotification(h))
		return recordedViewCall{}
	}
}

// lastNotification is the newest entry of the notification history.
func lastNotification(h *harness) string {
	if list := h.app.notifications.list; len(list) > 0 {
		return list[len(list)-1].text
	}
	return ""
}

// The message an action answers with goes into an empty field at once, and replaces what the user
// typed only after they agree.
func TestCommitActionFillsAnEmptyFieldAndAsksBeforeReplacing(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	answer := map[string]any{"message": "fix(ui): keep the caret\n\nWhy it moved."}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		value, _ := json.Marshal(answer)
		kernel.complete(events, call.operation, value)
	}
	root := newTestRepository(t)
	h := newHarnessWithOptions(t, commitActionOptions(t, kernel, "dark", "en", commitActionFixture{suffix: "scope", title: "Fill in the scope", needsStagedChanges: true}))
	p := openCommitActions(t, h, root)

	h.clickNamed("Fill in the scope")
	if len(kernel.calls) != 0 {
		t.Fatalf("the action ran with nothing staged: %+v", kernel.calls)
	}
	h.stageAll(p)
	answer["token"] = stagedToken(t, h, root)
	h.clickNamed("Fill in the scope")
	if got := p.commit.message(); got != "fix(ui): keep the caret\n\nWhy it moved." {
		t.Fatalf("message = %q, notifications %q", got, lastNotification(h))
	}
	if len(kernel.calls) != 1 || kernel.calls[0].function != "commit.scope" {
		t.Fatalf("calls = %+v", kernel.calls)
	}
	if got := kernel.calls[0].params; got["actionID"] != commitActionsPluginID+".scope" || got["message"] != "" || got["language"] != "en" || len(got) != 3 {
		t.Fatalf("params = %v", got)
	}

	p.commit.setMessage("mine ")
	h.clickNamed("Fill in the scope")
	if got := kernel.calls[1].params["message"]; got != "mine " {
		t.Fatalf("the action read %q", got)
	}
	if p.commit.message() != "mine" || !h.showsWrapped("Replace the commit message?") {
		t.Fatalf("message = %q, asked = %v", p.commit.message(), p.commit.action.offer)
	}
	h.click(center(h.hitLabeled("Keep mine")))
	if p.commit.message() != "mine" || p.commit.action.offer != nil {
		t.Fatalf("message = %q after keeping it", p.commit.message())
	}
	h.clickNamed("Fill in the scope")
	h.click(center(h.hitLabeled("Replace")))
	if got := p.commit.message(); !strings.HasPrefix(got, "fix(ui): keep the caret") {
		t.Fatalf("message = %q after replacing it", got)
	}
}

// A message written for staged changes is used only while they are the staged ones, both when the
// function answers and when the user agrees to the replacement.
func TestCommitActionMessageForOtherStagedChangesIsRefused(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	answer := map[string]any{"message": "fix: one"}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		value, _ := json.Marshal(answer)
		kernel.complete(events, call.operation, value)
	}
	root := newTestRepository(t)
	h := newHarnessWithOptions(t, commitActionOptions(t, kernel, "dark", "en", commitActionFixture{suffix: "scope", title: "Fill in the scope", needsStagedChanges: true}))
	p := openCommitActions(t, h, root)
	h.stageAll(p)
	answer["token"] = stagedToken(t, h, root)
	p.commit.setMessage("mine")
	h.clickNamed("Fill in the scope")
	if p.commit.action.offer == nil {
		t.Fatalf("no replacement was offered: %q", lastNotification(h))
	}
	if err := os.WriteFile(filepath.Join(root, "changed.txt"), []byte("third\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "changed.txt")
	h.click(center(h.hitLabeled("Replace")))
	if p.commit.message() != "mine" || !strings.Contains(lastNotification(h), "Try again") {
		t.Fatalf("message = %q, notification %q", p.commit.message(), lastNotification(h))
	}
	p.commit.setMessage("")
	h.clickNamed("Fill in the scope")
	if p.commit.message() != "" || p.commit.action.run != nil || !strings.Contains(lastNotification(h), "Try again") {
		t.Fatalf("message = %q, notification %q", p.commit.message(), lastNotification(h))
	}
}

// The button of a running action cancels its call, and no other action starts meanwhile. A
// function that fails shows its own words, and one that answers nothing changes nothing.
func TestCommitActionCancelsAndReportsAFailure(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	started := make(chan recordedViewCall, 1)
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		switch call.function {
		case "commit.slow":
			started <- call
		case "commit.check":
			kernel.complete(events, call.operation, json.RawMessage(`null`))
		default:
			events <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation, Error: json.RawMessage(`{"code":"plugin.function.failed","message":"The ticket was not found."}`)}
		}
	}
	h := newHarnessWithOptions(t, commitActionOptions(t, kernel, "dark", "en",
		commitActionFixture{suffix: "slow", title: "Summarize"}, commitActionFixture{suffix: "ticket", title: "Start from the ticket"}, commitActionFixture{suffix: "check", title: "Check the convention"}))
	p := openCommitActions(t, h, newTestRepository(t))

	h.sendClick(center(h.pageHit("Summarize").Bounds))
	call := awaitCommitActionCall(t, h, started)
	h.sendClick(center(h.pageHit("Start from the ticket").Bounds))
	h.click(center(h.pageHit("Cancel “Summarize”").Bounds))
	if p.commit.action.run != nil || !kernel.hasCancel(call.session, call.operation) || len(kernel.calls) != 1 {
		t.Fatalf("run = %v, cancels = %v, calls = %+v", p.commit.action.run, kernel.cancels, kernel.calls)
	}
	if len(h.app.notifications.list) != 0 {
		t.Fatalf("cancelling notified %q", lastNotification(h))
	}
	h.clickNamed("Start from the ticket")
	if got := lastNotification(h); got != "“Start from the ticket” failed: The ticket was not found." {
		t.Fatalf("notification = %q", got)
	}
	p.commit.setMessage("mine")
	h.clickNamed("Check the convention")
	if p.commit.message() != "mine" || p.commit.action.run != nil || p.commit.action.offer != nil || len(h.app.notifications.list) != 1 {
		t.Fatalf("message = %q, notification %q", p.commit.message(), lastNotification(h))
	}
}

// A commit takes the message as it is: an action still writing one is stopped, so its answer does
// not land in the message of the next commit. A commit refused for lack of a message leaves it be.
func TestCommitStopsARunningCommitAction(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	started := make(chan recordedViewCall, 1)
	kernel.handler = func(call recordedViewCall, _ chan core.BackendEvent) { started <- call }
	h := newHarnessWithOptions(t, commitActionOptions(t, kernel, "dark", "en", commitActionFixture{suffix: "slow", title: "Summarize"}))
	p := openCommitActions(t, h, newTestRepository(t))
	h.stageAll(p)
	h.sendClick(center(h.pageHit("Summarize").Bounds))
	call := awaitCommitActionCall(t, h, started)
	h.app.startCommitIn(p, p.projectCommit(), false, surfaceButton)
	if p.commit.action.run == nil {
		t.Fatal("a commit without a message stopped the action")
	}
	p.commit.setMessage("fix: one")
	h.app.startCommitIn(p, p.projectCommit(), false, surfaceButton)
	h.settleChain()
	if p.commit.action.run != nil || !kernel.hasCancel(call.session, call.operation) {
		t.Fatalf("run = %v, cancels = %v", p.commit.action.run, kernel.cancels)
	}
}

// With more actions than buttons, the rest are in the menu of the last one.
func TestCommitActionsBeyondTheButtonsAreInTheMenu(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		kernel.complete(events, call.operation, json.RawMessage(`{"message":"`+call.function+`"}`))
	}
	h := newHarnessWithOptions(t, commitActionOptions(t, kernel, "dark", "en",
		commitActionFixture{suffix: "one", title: "First"}, commitActionFixture{suffix: "two", title: "Second"},
		commitActionFixture{suffix: "three", title: "Third"}, commitActionFixture{suffix: "four", title: "Fourth"}))
	p := openCommitActions(t, h, newTestRepository(t))
	h.pageHit("First")
	h.pageHit("Second")
	if h.shows("Fourth") {
		t.Fatal("the fourth action is outside the menu")
	}
	h.clickNamed("More commit message actions")
	h.click(center(h.hitLabeled("Fourth")))
	if got := p.commit.message(); got != "commit.four" {
		t.Fatalf("message = %q, notification %q", got, lastNotification(h))
	}
}

// lithe/host/git/stagedChanges answers what the commit button would take: the staged changes of
// the active change list, and nothing outside a repository.
func TestStagedChangesFollowTheActiveChangeList(t *testing.T) {
	root := newTwoChangeRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(root)
	h.stageAll(p)
	snapshot := stagedSnapshot(t, h, p.root)
	if len(snapshot.Repositories) != 1 || snapshot.Repositories[0].Branch != "main" || len(snapshot.Repositories[0].Files) != 2 {
		t.Fatalf("staged = %+v", snapshot)
	}
	h.createChangeList(p, "Later", changeNamed(t, p, "other.txt"))
	snapshot = stagedSnapshot(t, h, p.root)
	if files := snapshot.Repositories[0].Files; len(files) != 1 || files[0].Path != "changed.txt" || !strings.Contains(files[0].Diff, "+second") {
		t.Fatalf("staged in the active list = %+v", snapshot)
	}

	if _, err := callOnWindow(h, "another workspace", func(ctx context.Context) (json.RawMessage, error) {
		return pluginWorkbench{app: h.app}.StagedChanges(ctx, t.TempDir(), 0)
	}); hostErrorCode(err) != pluginservice.CodeContextExpired {
		t.Fatalf("another workspace = %v", err)
	}

	plain := newHarness(t, &gitKernel{Client: core.NewClient()})
	plain.open(t.TempDir())
	plain.settleChain()
	if snapshot = stagedSnapshot(t, plain, plain.app.project.root); len(snapshot.Repositories) != 0 || len(snapshot.Token) != 64 {
		t.Fatalf("outside a repository = %+v", snapshot)
	}
}
