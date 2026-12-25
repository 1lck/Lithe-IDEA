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
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// scriptedBackend is one session whose state and answers a test sets itself.
type scriptedBackend struct {
	*DemoStore
	session   core.Session
	items     []core.ChatItem // all of them; the ones before loaded are "on disk"
	loaded    int
	sent      []string
	connected int
	onAnswer  func(core.PromptAnswer)
	err       error
}

func (b *scriptedBackend) Sessions() []core.Session { return []core.Session{b.session} }

func (b *scriptedBackend) Session(id string) (core.Session, bool) {
	return b.session, id == b.session.ID
}

func (b *scriptedBackend) ChatPage(_ string, limit int) core.ChatPage {
	have := b.items[b.loaded:]
	start := max(0, len(have)-limit)
	return core.ChatPage{Items: have[start:], Start: start, End: len(have), Total: len(have), HasOlder: start > 0 || b.loaded > 0}
}

func (b *scriptedBackend) LoadOlder(string, int, int) core.ChatPage {
	b.loaded = 0
	return core.ChatPage{}
}

func (b *scriptedBackend) SendMessage(_ context.Context, _ string, text string) error {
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
	b.onAnswer(answer)
	return b.err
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
	}
	for i := range messages {
		b.items = append(b.items, message(i))
	}
	if edit != nil {
		edit(b)
	}
	_, sess := openTestSession(t, Options{Backend: b, Mode: theme.ModeLight})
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
	b, sess := openScripted(t, 60, func(b *scriptedBackend) { b.loaded = 50 })
	first := "message-050"
	if !inView(sess, first) {
		t.Fatalf("%s not in view", first)
	}
	if err := sess.ClickLabel("Load earlier messages"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if b.loaded != 0 {
		t.Fatal("older messages were not read")
	}
	if !inView(sess, first) || !inView(sess, "message-049") {
		t.Fatalf("lost the place: %s", visibleMessages(sess))
	}
}

func TestComposerKeepsDraftWhenSendingFails(t *testing.T) {
	b, sess := openScripted(t, 2, func(b *scriptedBackend) { b.err = errors.New("no such folder") })
	send := func(text string) {
		t.Helper()
		if text != "" {
			if err := sess.ClickLabel("Message Claude"); err != nil {
				t.Fatal(err)
			}
			if err := sess.Type(text); err != nil {
				t.Fatal(err)
			}
		}
		if err := sess.ClickLabel("Send"); err != nil {
			t.Fatal(err)
		}
		settle(t, sess)
	}
	send("keep me")
	if len(b.sent) != 0 || !sess.HasText("keep me") || !sess.HasText("No such folder") {
		t.Fatalf("after an error the draft and the reason must show: %q", sess.Texts())
	}
	b.err = nil
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "a.png"), filepath.Join(dir, "b.txt")}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := sess.Driver().QueueOpenFiles(files, nil); err != nil {
		t.Fatal(err)
	}
	if err := sess.ClickLabel("Attach file"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if !sess.HasText("a.png") || !sess.HasText("b.txt") {
		t.Fatalf("picked files are not shown: %q", sess.Texts())
	}
	send("")
	want := "keep me\n\nAttached files:\n- " + files[0] + "\n- " + files[1]
	if len(b.sent) != 1 || b.sent[0] != want {
		t.Fatalf("sent %q, want %q", b.sent, want)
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
	if len(b.sent) != 0 {
		t.Errorf("sent %q into a session of another process", b.sent)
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

	do(func() error { return sess.ClickLabel("Message Claude") },
		typed("one"), key("shift+enter"), typed("two"), key("enter"))
	if len(b.sent) != 1 || b.sent[0] != "one\ntwo" {
		t.Fatalf("sent %q, want one message of two lines", b.sent)
	}
	if sess.HasText("two") {
		t.Error("the box is not cleared after sending")
	}

	// Enter picks the candidate of an input method first, and only then sends.
	do(func() error { return sess.Compose("nihao") }, key("enter"))
	if len(b.sent) != 1 {
		t.Fatalf("Enter sent a message that was still being composed: %q", b.sent)
	}
	do(key("enter"))
	if len(b.sent) != 2 || b.sent[1] != "nihao" {
		t.Fatalf("sent %q after the composition ended", b.sent)
	}
	do(key("enter"))
	if len(b.sent) != 2 {
		t.Fatalf("an empty box sent %q", b.sent[2:])
	}

	// A failed send leaves the text where it is.
	b.err = errors.New("busy")
	do(typed("later"), key("enter"))
	if !sess.HasText("later") || strings.Contains(strings.Join(sess.Texts(), " "), "\n") {
		t.Fatalf("draft lost after an error: %q", sess.Texts())
	}
}

func TestComposerPastesFilesAndScreenshots(t *testing.T) {
	b, sess := openScripted(t, 2, nil)
	if err := sess.ClickLabel("Message Claude"); err != nil {
		t.Fatal(err)
	}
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
	if len(b.sent) != 1 || !strings.HasPrefix(b.sent[0], "Attached files:\n- "+file+"\n- "+os.TempDir()) {
		t.Fatalf("sent %q", b.sent)
	}
	saved := b.sent[0][strings.LastIndex(b.sent[0], "- ")+2:]
	if data, err := os.ReadFile(saved); err != nil || !bytes.Equal(data, picture.Bytes()) {
		t.Fatalf("pasted picture at %s: %v", saved, err)
	}
}

// Enter in the empty message box must not approve a dialog by accident.
func TestComposerEnterAnswersDialogOnlyAfterPicking(t *testing.T) {
	answered := -1
	b, sess := openScripted(t, 2, func(b *scriptedBackend) {
		q := "Run it?"
		b.session.Status = core.StatusBlocked
		b.session.PendingPrompt = &core.PendingPrompt{Agent: core.AgentClaude, Question: &q, Options: []core.PromptOption{
			{Number: "1", Label: "Yes", Selected: true}, {Number: "2", Label: "No"},
		}}
	})
	b.onAnswer = func(ans core.PromptAnswer) { answered = ans.OptionIndex }
	if err := sess.ClickLabel("Message Claude"); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if err := sess.Keys("enter"); err != nil {
		t.Fatal(err)
	}
	if answered != -1 {
		t.Fatalf("a stray Enter answered option %d", answered)
	}
	for _, k := range []string{"down", "enter"} {
		if err := sess.Keys(k); err != nil {
			t.Fatal(err)
		}
		settle(t, sess)
	}
	if answered != 1 {
		t.Fatalf("answered %d, want the option picked with the arrow keys", answered)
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
