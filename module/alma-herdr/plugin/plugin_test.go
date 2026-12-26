package plugin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"alma-herdr/theme"
	"alma-herdr/transcript"
)

// project is a folder with two conversations of Claude Code, and the folder the
// plugin keeps its state in.
type project struct{ home, folder, state string }

func newProject(t *testing.T) project {
	t.Helper()
	root := t.TempDir()
	p := project{home: filepath.Join(root, "home"), folder: filepath.Join(root, "work"), state: filepath.Join(root, "state")}
	logs := filepath.Join(p.home, ".claude", "projects", transcript.ClaudeProjectDir(p.folder))
	for _, dir := range []string{p.folder, logs} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Discovery sorts by file modification time, which can tie for consecutive writes.
	now := time.Now().UTC()
	for i, title := range []string{"Sort the shelves", "Paint the fence"} {
		at := now.Add(time.Duration(i-3) * time.Minute)
		lines := fmt.Sprintf(`{"type":"user","uuid":"u1","timestamp":%[1]q,"cwd":%[2]q,"message":{"role":"user","content":%[3]q}}
{"type":"assistant","uuid":"a1","timestamp":%[1]q,"message":{"role":"assistant","model":"claude-opus-4-6","content":[{"type":"text","text":"Done with: %[4]s"}]}}
`, at.Format(time.RFC3339Nano), p.folder, title, title)
		path := filepath.Join(logs, fmt.Sprintf("session-%d.jsonl", i))
		if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestTheChatIsInOnePlaceAtATime(t *testing.T) {
	p := newProject(t)
	l := startLithe(t, p)
	history := l.open(HistoryFunction, false, "en")
	history.awaits("Paint the fence")
	history.click("Sort the shelves")
	l.wants("tab " + ChatWindow + " Sort the shelves")

	tab := l.open(ChatFunction, true, "en")
	tab.awaits("Done with: Sort the shelves")
	l.until("the tab to go by the conversation", func() bool { return tab.view.Title() == "Sort the shelves" })
	history.click("Paint the fence")
	l.wants("tab " + ChatWindow + " Paint the fence")
	tab.awaits("Done with: Paint the fence")
	l.until("the new title", func() bool { return tab.view.Title() == "Paint the fence" })

	tab.click("Move chat to the sidebar")
	l.wants("tool window " + ChatWindow)
	side := l.open(ChatFunction, false, "en")
	side.awaits("Done with: Paint the fence")
	l.until("the tab to close", tab.closed)

	side.click("Move chat to the editor")
	l.wants("tab " + ChatWindow + " Paint the fence")
	tab = l.open(ChatFunction, true, "en")
	tab.awaits("Done with: Paint the fence")
	l.until("the tool window to close", side.closed)
	if history.closed() {
		t.Error("the list closed with the chat")
	}
}

func TestLitheOpensAWindowAgainForAnotherLanguage(t *testing.T) {
	p := newProject(t)
	l := startLithe(t, p)
	before := l.open(ChatFunction, false, "en")
	before.awaits("Done with: Paint the fence")
	before.close()
	after := l.open(ChatFunction, false, "zh-CN")
	after.awaits("Done with: Paint the fence")
	after.awaits("对话")
	if after.closed() {
		t.Error("the new window closed as the old one went")
	}
}

func TestAFolderHasToBeTrusted(t *testing.T) {
	p := newProject(t)
	l := startLithe(t, p)
	l.trust(false)
	history, chat := l.open(HistoryFunction, false, "en"), l.open(ChatFunction, true, "en")
	history.awaits("Trust the workspace")
	chat.awaits("Trust the workspace")
	if history.shows("Paint the fence") {
		t.Error("the conversations of a folder that is not trusted are shown")
	}
	history.click("Trust Workspace…")
	l.wants("trust")
	l.trust(true)
	history.awaits("Paint the fence")
	chat.awaits("Done with: Paint the fence")

	l.trust(false)
	l.until("the windows to close", func() bool { return history.closed() && chat.closed() })
}

func TestTheUserComesBackToTheSameChat(t *testing.T) {
	p := newProject(t)
	l := startLithe(t, p)
	l.open(HistoryFunction, false, "en").click("Sort the shelves")
	l.wants("tab " + ChatWindow + " Sort the shelves")
	l.open(ChatFunction, false, "en").awaits("Done with: Sort the shelves")
	l.end()

	l = startLithe(t, p)
	l.open(ChatFunction, false, "en").awaits("Done with: Sort the shelves")
	l.open(HistoryFunction, false, "en").click("Paint the fence")
	l.wants("tool window " + ChatWindow) // where the chat was
}

func TestTheLookOfLithe(t *testing.T) {
	var l look
	if err := json.Unmarshal([]byte(`{"type":"theme","editorFont":{"family":"Menlo","size":15},"theme":{"name":"Night","dark":true,"colors":{"ui.editor":"#112233"}}}`), &l); err != nil {
		t.Fatal(err)
	}
	l.message = "told"
	if p := l.palette(); !p.Dark || p.Canvas != theme.Hex("#112233") || p.Terminal.FontSize != 15 || p.Terminal.Face != gfx.MonoFamily("Menlo") {
		t.Errorf("dark = %v, canvas = %+v, code in %v at %v", p.Dark, p.Canvas, p.Terminal.Face, p.Terminal.FontSize)
	}
}

// Lithe draws the text, so the plugin has to measure it in Lithe's font.
func TestTextIsMeasuredInTheInterfaceFont(t *testing.T) {
	if goruntime.GOOS == "linux" {
		t.Skip("a system may have any fonts")
	}
	l := startLithe(t, newProject(t))
	history := l.open(HistoryFunction, false, "en")
	history.awaits("Paint the fence")
	width := func() float32 {
		for _, label := range history.window.Snapshot().Labels {
			if label.Value == "Quota left" {
				return label.Bounds.Width
			}
		}
		return 0
	}
	before := width()
	history.tell(map[string]any{"type": "theme", "interfaceFont": map[string]any{"family": "Courier New"}})
	l.until("wider text", func() bool { return width() > before*1.1 })
}

// The user is told when a conversation waits for an answer that no window shows,
// and the process stays while a CLI would end with it.
func TestAConversationOutOfSight(t *testing.T) {
	l := startLithe(t, newProject(t))
	history := l.open(HistoryFunction, false, "en")
	history.awaits("Paint the fence")
	history.click("New chat")
	history.click("Claude")
	l.wants("tab " + ChatWindow + " Claude")
	history.away = true
	history.tell(map[string]any{"type": "visibility", "visible": false})
	badge := "badge toolWindow " + HistoryWindow
	l.wants(badge + " true")
	history.away = false
	history.tell(map[string]any{"type": "visibility", "visible": true})
	l.wants(badge + " false")

	history.close()
	l.wants("output Alma")
	l.open(ChatFunction, true, "en").awaits("Do you want to proceed?")
	l.wants("no output")
}

func TestTheTitleOfATabFits(t *testing.T) {
	if got := short("Paint the fence"); got != "Paint the fence" {
		t.Error(got)
	}
	if got, want := short(strings.Repeat("一", 200)), strings.Repeat("一", tabTitle/3); got != want {
		t.Errorf("%d bytes, want %d", len(got), len(want))
	}
}
