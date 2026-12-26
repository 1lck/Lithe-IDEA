package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// scriptedBackend is one session whose state and answers a test sets itself.
type scriptedBackend struct {
	*DemoStore
	mu        sync.Mutex // protects loaded, sent and answers across the UI and its workers
	session   core.Session
	items     []core.ChatItem // all of them; the ones before loaded are "on disk"
	loaded    int
	sent      []string
	connected int
	answers   []core.PromptAnswer
	err       error
	guard     time.Duration // Options.PromptGuard
}

func (b *scriptedBackend) Sessions() []core.Session { return []core.Session{b.session} }

func (b *scriptedBackend) Session(id string) (core.Session, bool) {
	return b.session, id == b.session.ID
}

func (b *scriptedBackend) ChatPage(_ string, limit int) core.ChatPage {
	b.mu.Lock()
	defer b.mu.Unlock()
	have := b.items[b.loaded:]
	start := 0
	if limit > 0 {
		start = max(0, len(have)-limit)
	}
	return core.ChatPage{Items: have[start:], Start: start, End: len(have), Total: len(have), HasOlder: start > 0 || b.loaded > 0}
}

func (b *scriptedBackend) LoadOlder(string, int, int) core.ChatPage {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loaded = 0
	return core.ChatPage{}
}

func (b *scriptedBackend) SendMessage(_ context.Context, _ string, text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err == nil {
		b.sent = append(b.sent, text)
	}
	return b.err
}

func (b *scriptedBackend) Connect(context.Context, string) error {
	b.connected++
	return b.err
}

func (b *scriptedBackend) AnswerPrompt(_ context.Context, _ string, answer core.PromptAnswer) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answers = append(b.answers, answer)
	return b.err
}

func (b *scriptedBackend) messages() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.sent)
}

func (b *scriptedBackend) given() []core.PromptAnswer {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.answers)
}

func (b *scriptedBackend) fail(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.err = err
}

// await paints until ok holds, for what the views do off their own thread.
func await(t *testing.T, sess *headless.Session, what string, ok func() bool) {
	t.Helper()
	if err := sess.WaitFor(func(app.Snapshot) bool { return ok() }, 5*time.Second); err != nil {
		t.Fatalf("%s: %v; texts=%q", what, err, sess.Texts())
	}
}

func message(i int) core.ChatItem {
	kind := core.ItemUser
	if i%2 == 1 {
		kind = core.ItemAssistant
	}
	return core.ChatItem{ID: fmt.Sprintf("m%d", i), Kind: kind, Text: fmt.Sprintf("message-%03d", i)}
}

func openScripted(t *testing.T, messages int, edit func(*scriptedBackend)) (*scriptedBackend, *headless.Session) {
	t.Helper()
	b := &scriptedBackend{
		DemoStore: NewDemoStore(),
		session: core.Session{
			ID: "s1", WorkspaceID: "ws", Title: "A conversation", Agent: core.AgentClaude,
			Status: core.StatusIdle, TranscriptPath: "/t.jsonl", Attached: true,
		},
		guard: -1,
	}
	for i := range messages {
		b.items = append(b.items, message(i))
	}
	if edit != nil {
		edit(b)
	}
	_, sess := openTestSession(t, Options{Backend: b, Mode: theme.ModeLight, PromptGuard: b.guard})
	settle(t, sess)
	return b, sess
}

func settle(t *testing.T, sess *headless.Session) {
	t.Helper()
	for range 5 {
		if err := sess.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	if err := sess.Rest(); err != nil {
		t.Fatal(err)
	}
}

// inView reports whether text is drawn between the header and the composer.
func inView(sess *headless.Session, text string) bool {
	for _, run := range sess.Snapshot().Labels {
		if strings.Contains(run.Value, text) && run.Bounds.Y > theme.HeaderHeight && run.Bounds.Y < 640 {
			return true
		}
	}
	return false
}

func TestChatFollowsNewestUntilScrolledAway(t *testing.T) {
	b, sess := openScripted(t, 60, nil)
	if !inView(sess, "message-059") {
		t.Fatal("a conversation must open at its newest message")
	}
	b.items = append(b.items, message(60), message(61))
	settle(t, sess)
	if !inView(sess, "message-061") {
		t.Fatal("a new message must scroll into view")
	}

	if err := sess.Scroll(gfx.ScrollEvent{X: 700, Y: 300, DeltaY: -900}); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if inView(sess, "message-061") {
		t.Fatal("scrolling up did not leave the newest message")
	}
	before := visibleMessages(sess)
	b.items = append(b.items, message(62))
	settle(t, sess)
	if after := visibleMessages(sess); after != before {
		t.Fatalf("a new message moved the page under the reader:\n%s\n%s", before, after)
	}
}

func visibleMessages(sess *headless.Session) string {
	var out []string
	for _, run := range sess.Snapshot().Labels {
		if strings.HasPrefix(run.Value, "message-") && inView(sess, run.Value) {
			out = append(out, fmt.Sprintf("%s@%.0f", run.Value, run.Bounds.Y))
		}
	}
	return strings.Join(out, " ")
}

func TestLoadEarlierFromDiskKeepsPlace(t *testing.T) {
	b, sess := openScripted(t, 60, func(b *scriptedBackend) { b.loaded = 56 })
	first := "message-056"
	if !inView(sess, first) {
		t.Fatalf("%s not in view", first)
	}
	if err := sess.ClickLabel("Load earlier messages"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if b.ChatPage("s1", 0).HasOlder {
		t.Fatal("older messages were not read")
	}
	if !inView(sess, first) || !inView(sess, "message-055") {
		t.Fatalf("lost the place: %s", visibleMessages(sess))
	}
}

func TestComposerKeepsDraftWhenSendingFails(t *testing.T) {
	b, sess := openScripted(t, 2, func(b *scriptedBackend) { b.err = errors.New("no such folder") })
	click(t, sess, "Message Claude")
	if err := sess.Type("keep me"); err != nil {
		t.Fatal(err)
	}
	click(t, sess, "Send")
	await(t, sess, "the draft and the reason after an error", func() bool {
		return sess.HasText("keep me") && sess.HasText("No such folder")
	})
	if sent := b.messages(); len(sent) != 0 {
		t.Fatalf("sent %q", sent)
	}
	b.fail(nil)
	dir := filepath.Join(t.TempDir(), "with space")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := []string{filepath.Join(dir, "a.md"), filepath.Join(filepath.Dir(dir), "b.txt")}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := sess.Driver().QueueOpenFiles(files, nil); err != nil {
		t.Fatal(err)
	}
	click(t, sess, "Attach files")
	await(t, sess, "the files picked", func() bool { return sess.HasText("a.md") && sess.HasText("b.txt") })
	click(t, sess, "Send")
	await(t, sess, "the message", func() bool { return len(b.messages()) == 1 })
	// The CLIs read a path that stands before the text; one with a space is quoted.
	if want := `"` + files[0] + `" ` + files[1] + " keep me"; b.messages()[0] != want {
		t.Fatalf("sent %q, want %q", b.messages()[0], want)
	}
}

func TestSessionRunningElsewhereCannotBeWritten(t *testing.T) {
	b, sess := openScripted(t, 2, func(b *scriptedBackend) {
		b.session.External, b.session.Attached, b.session.Status = true, false, core.StatusWorking
	})
	if _, ok := sess.Hit("Stop"); ok {
		t.Error("Stop is offered for a turn this app does not run")
	}
	_ = sess.ClickLabel("Message Claude")
	_ = sess.Type("hello")
	_ = sess.ClickLabel("Send")
	if sent := b.messages(); len(sent) != 0 {
		t.Errorf("sent %q into a session of another process", sent)
	}
	if err := sess.ClickLabel("Terminal"); err != nil {
		t.Fatal(err)
	}
	if !sess.HasText("Running in another terminal") {
		t.Errorf("terminal view does not say why it is empty: %q", sess.Texts())
	}
}

func TestTerminalOffersToConnect(t *testing.T) {
	b, sess := openScripted(t, 2, func(b *scriptedBackend) { b.session.Attached = false })
	if err := sess.ClickLabel("Terminal"); err != nil {
		t.Fatal(err)
	}
	if err := sess.ClickLabel("Connect"); err != nil {
		t.Fatal(err)
	}
	if b.connected != 1 {
		t.Fatalf("connected %d times, want 1", b.connected)
	}
}

func TestMenuRowsSplitIntoNameAndDescription(t *testing.T) {
	for _, tc := range []struct {
		opt           core.PromptOption
		label, detail string
	}{
		{core.PromptOption{Label: "Opus ✔                 Opus 5.6 · For complex work"}, "Opus ✔", "Opus 5.6 · For complex work"},
		{core.PromptOption{Label: "Yes, and don't ask again"}, "Yes, and don't ask again", ""},
		{core.PromptOption{Label: "A  B", Detail: "from the call"}, "A  B", "from the call"},
	} {
		if label, detail := splitOption(tc.opt); label != tc.label || detail != tc.detail {
			t.Errorf("splitOption(%q) = %q, %q", tc.opt.Label, label, detail)
		}
	}
}

func TestComposerEnterSendsShiftEnterBreaksLine(t *testing.T) {
	b, sess := openScripted(t, 2, nil)
	do := func(steps ...func() error) {
		t.Helper()
		for _, step := range steps {
			if err := step(); err != nil {
				t.Fatal(err)
			}
		}
		settle(t, sess)
	}
	typed := func(s string) func() error { return func() error { return sess.Type(s) } }
	key := func(s string) func() error { return func() error { return sess.Keys(s) } }
	sent := func(n int, want string) {
		t.Helper()
		await(t, sess, "message "+want, func() bool { return len(b.messages()) == n })
		if got := b.messages()[n-1]; got != want {
			t.Fatalf("sent %q, want %q", got, want)
		}
	}

	do(func() error { return sess.ClickLabel("Message Claude") },
		typed("one"), key("shift+enter"), typed("two"), key("enter"))
	sent(1, "one\ntwo")
	if sess.HasText("two") {
		t.Error("the box is not cleared after sending")
	}

	// Enter picks the candidate of an input method first, and only then sends.
	do(func() error { return sess.Compose("nihao") }, key("enter"))
	if got := b.messages(); len(got) != 1 {
		t.Fatalf("Enter sent a message that was still being composed: %q", got)
	}
	do(key("enter"))
	sent(2, "nihao")
	do(key("enter"))
	if got := b.messages(); len(got) != 2 {
		t.Fatalf("an empty box sent %q", got[2:])
	}

	// The arrows bring back what was sent, and then the box as it was.
	do(key("up"))
	if !sess.HasText("nihao") {
		t.Fatalf("Up must bring back the last message: %q", sess.Texts())
	}
	do(key("down"))
	if sess.HasText("nihao") {
		t.Fatalf("Down must bring back the empty box: %q", sess.Texts())
	}

	// Enter continues a list, and ends it on an empty item.
	do(typed("- a"), key("shift+enter"), typed("b"), key("enter"))
	sent(3, "- a\n- b")

	// A failed send leaves the text where it is.
	b.fail(errors.New("busy"))
	do(typed("later"), key("enter"))
	await(t, sess, "the reason", func() bool { return sess.HasText("Busy") })
	if !sess.HasText("later") {
		t.Fatalf("draft lost after an error: %q", sess.Texts())
	}
}

func TestComposerPastesFilesAndScreenshots(t *testing.T) {
	b, sess := openScripted(t, 2, nil)
	click(t, sess, "Message Claude")
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}

	sess.Driver().SetClipboardFiles([]string{file})
	if err := sess.Keys("cmd+v"); err != nil {
		t.Fatal(err)
	}
	if err := sess.Driver().SetClipboardImage(picture.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := sess.Keys("cmd+v"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if err := sess.Keys("enter"); err != nil {
		t.Fatal(err)
	}
	await(t, sess, "the message", func() bool { return len(b.messages()) == 1 })
	saved, ok := strings.CutPrefix(b.messages()[0], file+" ")
	if !ok || !strings.HasPrefix(saved, os.TempDir()) {
		t.Fatalf("sent %q", b.messages())
	}
	if data, err := os.ReadFile(saved); err != nil || !bytes.Equal(data, picture.Bytes()) {
		t.Fatalf("pasted picture at %s: %v", saved, err)
	}
}

// askRun is a conversation whose CLI asks before it runs something.
func askRun(b *scriptedBackend) {
	q := "Run it?"
	b.session.Status = core.StatusBlocked
	b.session.PendingPrompt = &core.PendingPrompt{Agent: core.AgentClaude, Question: &q, Cancel: true, Options: []core.PromptOption{
		{Number: "1", Label: "Yes", Selected: true}, {Number: "2", Label: "No"},
	}}
}

// Enter in the empty message box must not approve a dialog by accident.
func TestComposerEnterAnswersDialogOnlyAfterPicking(t *testing.T) {
	b, sess := openScripted(t, 2, askRun)
	click(t, sess, "Message Claude")
	settle(t, sess)
	if err := sess.Keys("enter"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if got := b.given(); len(got) != 0 {
		t.Fatalf("a stray Enter answered %+v", got)
	}
	for _, k := range []string{"down", "enter"} {
		if err := sess.Keys(k); err != nil {
			t.Fatal(err)
		}
		settle(t, sess)
	}
	await(t, sess, "an answer", func() bool { return len(b.given()) == 1 })
	if got := b.given()[0].OptionIndex; got != 1 {
		t.Fatalf("answered %d, want the option picked with the arrow keys", got)
	}
}

// What is typed for the message box as a dialog comes up is no answer to it.
func TestKeysAnswerADialogOnlyOnceItHasBeenSeen(t *testing.T) {
	b, sess := openScripted(t, 2, func(b *scriptedBackend) {
		askRun(b)
		b.guard = time.Hour
	})
	click(t, sess, "Message Claude")
	for _, k := range []string{"escape", "down", "enter"} {
		if err := sess.Keys(k); err != nil {
			t.Fatal(err)
		}
	}
	settle(t, sess)
	if got := b.given(); len(got) != 0 {
		t.Fatalf("keys answered a dialog that just came up: %+v", got)
	}
}

func TestADialogsSettingsTurnAndItsListScrolls(t *testing.T) {
	b, sess := openScripted(t, 2, func(b *scriptedBackend) {
		b.session.Status = core.StatusBlocked
		b.session.PendingPrompt = &core.PendingPrompt{Agent: core.AgentClaude, Bare: true, MoreBelow: 5, Options: []core.PromptOption{
			{Number: "1", Label: "Theme", Value: "Mixed", Cycles: true, Selected: true}, {Number: "2", Label: "Verbose", Value: "true"},
		}}
	})
	for i, step := range []struct {
		label string
		want  core.PromptAnswer
	}{
		{"Theme ←", core.PromptAnswer{Turn: "left"}},
		{"Verbose", core.PromptAnswer{OptionIndex: 1, Turn: "right"}},
		{"5 more", core.PromptAnswer{Reveal: 5}},
	} {
		click(t, sess, step.label)
		await(t, sess, step.label, func() bool { return len(b.given()) == i+1 })
		if got := b.given()[i]; got.Turn != step.want.Turn || got.OptionIndex != step.want.OptionIndex || got.Reveal != step.want.Reveal {
			t.Errorf("%s: answered %+v, want %+v", step.label, got, step.want)
		}
		settle(t, sess)
	}
}

func TestTerminalTextStaysReadable(t *testing.T) {
	dark, light := theme.Hex("#1b1c20"), theme.Hex("#ffffff")
	if c := readable(theme.Hex("#202124"), dark); luminance(c) < 0.18 {
		t.Errorf("near-black on the dark terminal became %+v, still dark", c)
	}
	if c := readable(theme.Hex("#fafafa"), light); luminance(c) > 0.3 {
		t.Errorf("near-white on white became %+v, still light", c)
	}
	dim := theme.Hex("#5a5a5a").WithAlpha(0.6)
	visible := func(c gfx.Color) float64 {
		return (luminance(dark.Mix(c, c.Alpha)) + 0.05) / (luminance(dark) + 0.05)
	}
	if before, after := visible(dim), visible(readable(dim, dark)); before >= 2 || after < 4.5 {
		t.Errorf("dim text contrast %.2f -> %.2f, want at least 4.5", before, after)
	}
	for _, keep := range []string{"#1967d2", "#e4e4ea", "#5a5a5a"} {
		if c := theme.Hex(keep); readable(c, dark) != c {
			t.Errorf("%s was changed though it can be read", keep)
		}
	}
}
