package workbench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// requireTestGit skips the test without Git and gives Git an isolated
// configuration and a fixed identity, so the user's settings never change a result.
func requireTestGit(t testing.TB) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	home := t.TempDir()
	config := filepath.Join(home, ".gitconfig")
	var configuration []byte
	if runtime.GOOS == "windows" {
		// Keep long filename layout fixtures independent of the machine's Git
		// configuration. This changes only the test-owned configuration file.
		configuration = []byte("[core]\n\tlongpaths = true\n")
	}
	if err := os.WriteFile(config, configuration, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_AUTHOR_NAME", "Lithe Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Lithe Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")
	// Clear inherited editor variables so non-interactive git operations follow Core's
	// `-c core.editor=true` instead of invoking a host/agent GIT_EDITOR (such as `false`).
	for _, key := range []string{"GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "VISUAL", "EDITOR"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

// gitRun runs Git in dir and returns its trimmed output.
func gitRun(t testing.TB, dir string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	base := []string{"-c", "user.name=Lithe Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}
	command := exec.CommandContext(ctx, "git", append(base, args...)...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

// newTestRepository is a repository on main with one commit and one modified file,
// changed.txt, that is not staged.
func newTestRepository(t testing.TB) string {
	t.Helper()
	requireTestGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init")
	gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	write := func(name, value string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("changed.txt", "first\n")
	gitRun(t, dir, "add", "changed.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	write("changed.txt", "second\n")
	return dir
}

// gitKernel answers everything, Git status included, with the real kernel.
type gitKernel struct{ *core.Client }

// openCommit opens dir and the commit tool window, and waits for the status.
func (h *harness) openCommit(dir string) *project {
	h.t.Helper()
	h.open(dir)
	h.click(center(h.button(itemCommit)))
	h.settle()
	p := h.app.project
	if p == nil || !p.git.isRepository() {
		h.t.Fatalf("the project is not a loaded repository: %+v", p)
	}
	return p
}

// gitChainSteps bounds how many background steps one click may chain: a commit plans, runs,
// then reloads the status, and each step starts the next from the window thread.
const gitChainSteps = 6

// click clicks at point and paints what it did, after every background step the click
// chained. Each settle waits for the running work, so the count is a bound, not a timer.
func (h *harness) click(point gfx.Point) {
	h.t.Helper()
	h.sendClick(point)
	h.settleChain()
}

// topHit is the smallest rectangle the hit id was laid out in: a dialog's scrim shares its
// id with the cancel button, and the button is the one inside the surface.
func (h *harness) topHit(id gfx.ID) gfx.Rect {
	h.t.Helper()
	var found gfx.Rect
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.ID == id && (found.Width == 0 || hit.Bounds.Width*hit.Bounds.Height < found.Width*found.Height) {
			found = hit.Bounds
		}
	}
	if found.Width == 0 {
		h.t.Fatalf("hit %v is not shown", id)
	}
	return found
}

// stageAll stages every change through the window and waits for the new status.
func (h *harness) stageAll(p *project) {
	h.t.Helper()
	h.clickNamed(h.app.text.Commit.ChangeList)
	h.settle()
	if p.git.stagedCount() != len(p.git.status.Changes) {
		h.t.Fatalf("staged %d of %d changes", p.git.stagedCount(), len(p.git.status.Changes))
	}
}

func TestCommitCheckboxStagesAndUnstagesAChange(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	if !h.shows("changed.txt") {
		t.Fatal("the changed file is not listed")
	}

	h.stageAll(p)
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "changed.txt" {
		t.Fatalf("staged files = %q, want changed.txt", got)
	}

	h.clickNamed(h.app.text.Commit.ChangeList)
	h.settle()
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("staged files after unstaging = %q, want none", got)
	}
}

func TestCommitButtonCommitsTheStagedChanges(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.stageAll(p)

	if p.canCommit() {
		t.Fatal("the commit buttons are enabled without a message")
	}
	h.clickNamed(h.app.text.Commit.MessageLabel)
	if err := h.driver.Type("Explain the change"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !p.canCommit() {
		t.Fatalf("the commit buttons are disabled with a message %q and staged changes", p.commit.message())
	}
	h.clickNamed(h.app.text.Commit.Commit)
	h.settle()

	if got := gitRun(t, dir, "log", "-1", "--format=%s"); got != "Explain the change" {
		t.Fatalf("last commit = %q, want the typed message", got)
	}
	if p.commit.review != nil || p.commit.busy || p.commit.attempt != nil {
		t.Fatalf("commit state after success = review %v, busy %v, attempt %v", p.commit.review, p.commit.busy, p.commit.attempt)
	}
	if p.commit.message() != "" {
		t.Fatalf("message after the commit = %q, want empty", p.commit.message())
	}
	if h.app.notice != h.app.text.Commit.Done {
		t.Fatalf("notice = %q, want %q", h.app.notice, h.app.text.Commit.Done)
	}
	if len(p.git.status.Changes) != 0 {
		t.Fatalf("changes after the commit = %+v, want none", p.git.status.Changes)
	}
}

func TestCommitWithoutAMessageAsksForOne(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.stageAll(p)

	h.app.startCommit(p, false, surfaceShortcut)
	h.settle()
	if h.app.notice != h.app.text.Commit.EnterMessage {
		t.Fatalf("notice = %q, want %q", h.app.notice, h.app.text.Commit.EnterMessage)
	}
	if got := gitRun(t, dir, "log", "-1", "--format=%s"); got != "initial" {
		t.Fatalf("last commit = %q, want no new commit", got)
	}
}

func TestCommitOptionsRecordTheAuthorAndASignOff(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.stageAll(p)
	p.commit.editor.Insert("Pair on the change")
	h.settle()

	text := h.app.text.Commit
	h.clickNamed(text.Options)
	h.clickNamed(text.SignOff)
	h.clickNamed(text.Author)
	if err := h.driver.Type("  Pair Author <pair@example.invalid> "); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !p.commit.signOff || p.commit.authorText() != "Pair Author <pair@example.invalid>" {
		t.Fatalf("options = sign-off %v, author %q", p.commit.signOff, p.commit.authorText())
	}
	h.app.startCommit(p, false, surfaceButton)
	for range gitChainSteps {
		h.settle()
	}

	if got := gitRun(t, dir, "log", "-1", "--format=%s|%an <%ae>|%(trailers:key=Signed-off-by,valueonly)"); got != "Pair on the change|Pair Author <pair@example.invalid>|Lithe Test <test@example.invalid>" {
		t.Fatalf("last commit = %q (notice %q)", got, h.app.notice)
	}
	if p.commit.authorText() != "" || !p.commit.signOff {
		t.Fatalf("after the commit: author %q, sign-off %v; want the author cleared and the sign-off kept", p.commit.authorText(), p.commit.signOff)
	}
}

func TestCommitOptionsTurnOffUpdatingTheParentReferences(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.settle()
	if !p.commit.parents || !p.projectCommit().request(false).IncludeParentReferences {
		t.Fatal("a commit does not update the parent references by default")
	}

	h.clickNamed(h.app.text.Commit.Options)
	h.clickNamed(i18n.Shared(h.app.language(), "git.workspaceCommit.parents"))
	if p.commit.parents || p.projectCommit().request(false).IncludeParentReferences {
		t.Fatal("unchecking the option in the commit options left it on")
	}
}

func TestCommitRefusesAnAuthorThatIsNotNameAndEmail(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.stageAll(p)
	p.commit.editor.Insert("Pair on the change")
	p.commit.author.SetText("pair@example.invalid")
	h.settle()

	h.app.startCommit(p, false, surfaceButton)
	for range gitChainSteps {
		h.settle()
	}
	if h.app.notice != h.app.text.Commit.AuthorInvalid {
		t.Fatalf("notice = %q, want %q", h.app.notice, h.app.text.Commit.AuthorInvalid)
	}
	if got := gitRun(t, dir, "log", "-1", "--format=%s"); got != "initial" {
		t.Fatalf("last commit = %q, want no new commit", got)
	}
	if p.commit.authorText() != "pair@example.invalid" {
		t.Fatalf("author after the refusal = %q, want it kept for correcting", p.commit.authorText())
	}
}

func TestCommitReviewNamesTheAuthorAndTheSignOff(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.stageAll(p)
	p.commit.editor.Insert("Publish the change")
	p.commit.author.SetText("Pair Author <pair@example.invalid>")
	p.commit.signOff = true
	h.settle()

	// Commit and Push asks in the Push Commits dialog afterwards; a retry is what always shows
	// the review first.
	target := p.projectCommit()
	h.app.prepareCommit(p, target, h.app.commitRequest(target, false), true)
	h.await("the review", func() bool { return !p.commit.busy && p.commit.review != nil })
	text := h.app.text.Commit
	if !h.shows(text.AuthorLine("Pair Author <pair@example.invalid>")) || !h.shows(text.SignOffNote) {
		t.Fatal("the review does not name the author and the sign-off")
	}
	h.clickNamed(text.Cancel)
}

func TestCommitOptionsEditTheGenerationInstructions(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.openCommit(dir)
	h.settle()

	lang := h.app.language()
	h.clickNamed(h.app.text.Commit.Options)
	for _, group := range []string{"desktop.commit.optionsGit", "desktop.commit.optionsAI"} {
		heading, found := i18n.Shared(lang, group), false
		for _, label := range h.driver.Snapshot().Labels {
			found = found || label.Value == heading
		}
		if !found {
			t.Fatalf("the commit options show no %q group", heading)
		}
	}
	gear := h.pageHit(h.app.text.Commit.Options).Bounds
	field := h.pageHit(i18n.Shared(lang, "desktop.commit.instructions")).Bounds
	if field.X < gear.X+gear.Width || field.Y+field.Height > gear.Y+gear.Height+1 {
		t.Fatalf("the options open at %+v, want them right of the gear %+v and no lower than it", field, gear)
	}
	h.clickNamed(i18n.Shared(lang, "desktop.commit.instructions"))
	if err := h.driver.Type(" Avoid long bodies "); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := h.app.settings.AIGeneration.CustomInstructions; got != " Avoid long bodies " {
		t.Fatalf("stored instructions = %q (draft %q), want them as typed", got, h.app.instructions.text)
	}
	if got := h.app.aiCommitOptions().CustomInstructions; got != "Avoid long bodies" {
		t.Fatalf("generation instructions = %q, want them trimmed", got)
	}
	h.settle()
	var saved settings
	if found, err := h.store.Load(settingsFile, &saved); err != nil || !found || saved.AIGeneration.CustomInstructions != " Avoid long bodies " {
		t.Fatalf("saved instructions = %q (found %v, err %v)", saved.AIGeneration.CustomInstructions, found, err)
	}

	// The settings window stores its own edit; the commit options then show it.
	value := h.app.settings.AIGeneration
	value.CustomInstructions = "Write in the imperative"
	h.app.setAIGenerationSettings(value)
	h.settle()
	if got := *h.app.instructionsDraft(); got != "Write in the imperative" {
		t.Fatalf("draft after a settings window edit = %q", got)
	}
}

func TestRequireTestGitIsolatesEditorEnvironment(t *testing.T) {
	for _, key := range []string{"GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "VISUAL", "EDITOR"} {
		t.Setenv(key, "false")
	}
	requireTestGit(t)
	for _, key := range []string{"GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "VISUAL", "EDITOR"} {
		if value, ok := os.LookupEnv(key); ok {
			t.Fatalf("%s remained set to %q after requireTestGit", key, value)
		}
	}
	if got := gitRun(t, t.TempDir(), "-c", "core.editor=true", "var", "GIT_EDITOR"); got != "true" {
		t.Fatalf("git var GIT_EDITOR = %q, want %q", got, "true")
	}
}
