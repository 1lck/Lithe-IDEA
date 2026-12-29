package agentchat

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/aiwindow"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// settleTimeout bounds waiting for background work, and chainedPaints the paints that let work
	// started by other work finish.
	settleTimeout = 8 * time.Second
	chainedPaints = 6
)

// harness is the conversations of a window driven without a screen.
type harness struct {
	t      testing.TB
	app    *Chat
	window *window
	driver *app.Driver
}

// windowOptions is how a test opens its window: over a Core that answers the agents commands, in
// a language, dark unless light is set, 1280 by 800 points unless it says a size. open makes the
// driver, app.NewDriver when nil.
type windowOptions struct {
	core          agents.Executor
	cli           AgentCLIProvider
	language      string
	light         bool
	width, height int
	open          func(app.Config) (*app.Driver, func(), error)
}

// newHarness opens a window with no project and paints its first frame. Its clock is the
// driver's virtual time, so no test waits for one.
func newHarness(t testing.TB, options windowOptions) *harness {
	t.Helper()
	lang := i18n.English
	if options.language != "" {
		parsed, ok := i18n.Parse(options.language)
		if !ok {
			t.Fatalf("unknown language %q", options.language)
		}
		lang = parsed
	}
	w := newWindow(lang, !options.light)
	h := &harness{t: t, window: w}
	start := time.Unix(1_700_000_000, 0)
	w.chat = New(Options{Host: w, Kernel: agents.NewClient(options.core), AIWindow: aiwindow.NewController(aiwindow.WindowOptions{}), CLI: options.cli, Now: func() time.Time {
		if h.driver == nil {
			return start
		}
		return start.Add(h.driver.Now())
	}})
	h.app = w.chat
	config := w.config()
	if options.width > 0 {
		config.Width, config.Height = options.width, options.height
	}
	open := options.open
	if open == nil {
		open = func(config app.Config) (*app.Driver, func(), error) {
			driver, err := app.NewDriver(config, nil)
			if err != nil {
				return nil, nil, err
			}
			return driver, driver.Close, nil
		}
	}
	driver, closeDriver, err := open(config)
	if err != nil {
		t.Fatalf("opening the window: %v", err)
	}
	h.driver = driver
	t.Cleanup(func() {
		w.closeProject()
		ctx, cancel := context.WithTimeout(context.Background(), settleTimeout)
		defer cancel()
		if err := w.wait(ctx); err != nil {
			t.Errorf("background work outlived the window: %v", err)
		}
		closeDriver()
	})
	return h
}

// open opens dir as the project.
func (h *harness) open(dir string) *Project {
	h.t.Helper()
	h.window.open(dir)
	h.settle()
	return h.window.project
}

// settle lets the background work finish and paints its results.
func (h *harness) settle() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), settleTimeout)
	defer cancel()
	if err := h.window.wait(ctx); err != nil {
		h.t.Fatalf("settling background work: %v", err)
	}
	h.pump()
}

// settleChain settles as often as work that starts more work takes.
func (h *harness) settleChain() {
	h.t.Helper()
	for range chainedPaints {
		h.settle()
	}
}

func (h *harness) pump() {
	h.t.Helper()
	if err := h.driver.Pump(); err != nil {
		h.t.Fatalf("pump: %v", err)
	}
}

// redraw paints the window again after a test changed what it shows.
func (h *harness) redraw() {
	h.t.Helper()
	h.window.Invalidate()
	h.settle()
}

// await paints at each wake until condition holds, or fails at the deadline.
func (h *harness) await(what string, condition func() bool) {
	h.t.Helper()
	deadline := time.NewTimer(settleTimeout)
	defer deadline.Stop()
	for !condition() {
		select {
		case <-h.driver.Wakes():
			h.pump()
		case <-deadline.C:
			h.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// settleUntil is await that paints before and after, so the next input meets what the condition
// made of the window.
func (h *harness) settleUntil(what string, condition func() bool) {
	h.t.Helper()
	h.pump()
	h.await(what, condition)
	h.pump()
}

// sendClick clicks and paints once, without waiting for the work the click starts.
func (h *harness) sendClick(point gfx.Point) {
	h.t.Helper()
	if err := h.driver.Click(point.X, point.Y); err != nil {
		h.t.Fatal(err)
	}
	h.pump()
}

func (h *harness) click(point gfx.Point) {
	h.t.Helper()
	h.sendClick(point)
	h.settleChain()
}

func (h *harness) clickNamed(name string) {
	h.t.Helper()
	h.click(center(h.pageHit(name).Bounds))
}

// drag presses at from, moves to to in steps and releases there.
func (h *harness) drag(from, to gfx.Point) {
	h.t.Helper()
	steps := []error{h.driver.Press(from.X, from.Y, gfx.PointerButtonPrimary)}
	for i := 1; i <= 4; i++ {
		f := float32(i) / 4
		steps = append(steps, h.driver.Move(from.X+(to.X-from.X)*f, from.Y+(to.Y-from.Y)*f))
	}
	steps = append(steps, h.driver.Release(to.X, to.Y, gfx.PointerButtonPrimary))
	for _, err := range steps {
		if err != nil {
			h.t.Fatalf("drag: %v", err)
		}
	}
}

func (h *harness) key(key gfx.Key) {
	h.t.Helper()
	if err := h.driver.Key(key, 0); err != nil {
		h.t.Fatal(err)
	}
	h.pump()
}

// typeText types value into the focused field.
func (h *harness) typeText(value string) {
	h.t.Helper()
	if err := h.driver.Type(value); err != nil {
		h.t.Fatal(err)
	}
	h.pump()
}

// shows reports whether a text of the last frame contains value, or the lines of a wrapped text
// do.
func (h *harness) shows(value string) bool {
	labels := h.driver.Snapshot().Labels
	for i, label := range labels {
		if strings.Contains(label.Value, value) {
			return true
		}
		joined, spaced := label.Value, label.Value
		for j := i + 1; j < len(labels) && labels[j].Bounds.X == labels[j-1].Bounds.X && labels[j].Bounds.Y > labels[j-1].Bounds.Y; j++ {
			joined += labels[j].Value
			spaced += " " + labels[j].Value
			if strings.Contains(joined, value) || strings.Contains(spaced, value) {
				return true
			}
		}
	}
	return false
}

// shownText is where the window drew value.
func (h *harness) shownText(value string) gfx.Rect {
	h.t.Helper()
	for _, text := range h.driver.Snapshot().Texts {
		if text.Value == value {
			return text.Bounds
		}
	}
	h.t.Fatalf("%q is not shown", value)
	return gfx.Rect{}
}

// findPageHit is the control named name on top of the others, and pageHit fails without one.
func (h *harness) findPageHit(name string) (gfx.Hit, bool) {
	hits := h.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		if hit := hits[i]; hit.Label == name && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() && !hit.Offscreen {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func (h *harness) pageHit(name string) gfx.Hit {
	h.t.Helper()
	hit, ok := h.findPageHit(name)
	if !ok {
		h.t.Fatalf("no control named %q", name)
	}
	return hit
}

// hitLabeled is where the control named label is.
func (h *harness) hitLabeled(label string) gfx.Rect {
	h.t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel {
			return hit.Bounds
		}
	}
	h.t.Fatalf("no control named %q is shown", label)
	return gfx.Rect{}
}

// labelBounds is where the text that reads exactly value was painted, empty when none does.
func (h *harness) labelBounds(value string) gfx.Rect {
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == value {
			return label.Bounds
		}
	}
	return gfx.Rect{}
}

// cutLabel is where the window shows the start of full followed by "…".
func (h *harness) cutLabel(full string) gfx.Rect {
	h.t.Helper()
	for _, label := range h.driver.Snapshot().Labels {
		if head, cut := strings.CutSuffix(label.Value, "…"); cut && head != "" && strings.HasPrefix(full, head) {
			return label.Bounds
		}
	}
	h.t.Fatalf("no label shows %q cut short", full)
	return gfx.Rect{}
}

// restForTip rests the pointer on text for the tooltip's delay and returns what the tooltip says,
// "" when none opened.
func (h *harness) restForTip(text gfx.Rect) string {
	h.t.Helper()
	at := center(text)
	if err := h.driver.Move(at.X, at.Y); err != nil {
		h.t.Fatal(err)
	}
	if err := h.driver.Advance(time.Second); err != nil {
		h.t.Fatal(err)
	}
	var tip strings.Builder
	for _, label := range h.driver.Snapshot().Labels {
		if label.Layer == ui.TooltipLayer {
			tip.WriteString(label.Value)
		}
	}
	return tip.String()
}

// copyShortcut presses Primary+C and returns what the clipboard holds after it.
func (h *harness) copyShortcut() string {
	h.t.Helper()
	h.driver.SetClipboard("")
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
	return h.driver.Clipboard()
}

// primaryModifier is Command on macOS and Control elsewhere.
func primaryModifier() gfx.Modifiers {
	if runtime.GOOS == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

// openProjectFile writes text to name in the project and opens it in the editor.
func (h *harness) openProjectFile(name, text string) string {
	h.t.Helper()
	p := h.window.project
	path := filepath.Join(p.Root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		h.t.Fatal(err)
	}
	h.window.OpenFile(p, path, 0)
	h.redraw()
	return path
}

// hasControl reports whether a control is named label.
func (h *harness) hasControl(label string) bool {
	return slices.ContainsFunc(h.driver.Snapshot().Hits, func(hit gfx.Hit) bool { return hit.Label == label && !hit.IsLabel })
}

// notified reports whether the user was told text.
func (h *harness) notified(text string) bool {
	return slices.ContainsFunc(h.window.notices, func(notice Notice) bool { return notice.Title == text })
}

// shared is a text of the window in its language.
func (h *harness) shared(key string) string { return i18n.Shared(h.window.lang, key) }

func center(r gfx.Rect) gfx.Point { return gfx.Point{X: r.X + r.Width/2, Y: r.Y + r.Height/2} }

// foundTool resolves every agent's CLI to a program that exits at once.
func foundTool(context.Context, string, string, string) (Tool, error) {
	return Tool{Path: "/usr/bin/true"}, nil
}

// liveConversation is a running conversation, session, of a synthetic agent.
func liveConversation(session string) *Conversation {
	t := agents.NewTranscript(session, "dev.lithe.test.agent", "sample")
	t.CanPrompt = true
	return &Conversation{transcript: t}
}

// sampleAgentConversation is a conversation of a synthetic agent with no entries yet.
func sampleAgentConversation() *Conversation {
	c := liveConversation("agent-1")
	c.agent = agents.CatalogAgent{PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample", Forms: []string{"conversation"}, MayRun: true}
	return c
}

// showAgentConversation opens the Agent tool window of an English window showing conversation.
func showAgentConversation(t testing.TB, conversation *Conversation) *harness {
	t.Helper()
	h, _ := showAgentConversationWith(t, conversation)
	return h
}

// showAgentConversationWith is showAgentConversation answering from a Core that records what
// the window asks.
func showAgentConversationWith(t testing.TB, conversation *Conversation) (*harness, *agentstest.Core) {
	t.Helper()
	kernel := &agentstest.Core{Answers: map[string]string{"agents.prompt": `{"turn":1}`}}
	h := newHarness(t, windowOptions{core: kernel})
	h.open(t.TempDir())
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{conversation.agent}
	v.configured = true
	v.conversations = []*Conversation{conversation}
	h.window.setToolOpen(true)
	h.settleChain()
	return h, kernel
}
