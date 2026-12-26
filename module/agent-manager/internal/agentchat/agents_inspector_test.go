package agentchat

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// TestSplitterKeyboardAgentInspectorBoundsMaxWidth verifies that the docked agent inspector
// splitter bounds Pos at agentInspectorMaxWidth so KeyLeft, KeyHome, and pointer drags never
// move split.Pos past max width and bounce back on the next frame, while End/Home still span
// [agentInspectorMinWidth, agentInspectorMaxWidth].
func TestSplitterKeyboardAgentInspectorBoundsMaxWidth(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Prompt(conversation.transcript, "Inspect max splitter")
	agentstest.Accept(conversation.transcript, 1)

	var in *agentInspector
	var onKeyPos []float32
	kernel := &agentstest.Core{Answers: map[string]string{"agents.prompt": `{"turn":1}`}}
	h := newHarness(t, windowOptions{core: kernel, width: 1600, height: 860, open: func(config app.Config) (*app.Driver, func(), error) {
		origOnKey := config.OnKey
		config.OnKey = func(event gfx.KeyEvent) gfx.EventResult {
			res := origOnKey(event)
			if in != nil && !event.Release {
				onKeyPos = append(onKeyPos, in.split.Pos)
			}
			return res
		}
		driver, err := app.NewDriver(config, nil)
		if err != nil {
			return nil, nil, err
		}
		return driver, driver.Close, nil
	}})
	h.open(t.TempDir())
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{conversation.agent}
	v.configured = true
	v.conversations = []*Conversation{conversation}
	h.app.openAgentTab(h.app.project(), conversation)
	h.window.treeOpen = false
	in = h.app.agentInspectorOf(conversation)
	in.open = true
	h.redraw()
	h.redraw()

	wantMinPos := in.bodyWidth - splitterWidth - agentInspectorMinWidth
	wantMaxPos := in.bodyWidth - splitterWidth - agentInspectorMaxWidth
	if in.bodyWidth <= agentCenterMinWidth+splitterWidth+agentInspectorMaxWidth {
		t.Fatalf("bodyWidth = %v too narrow for max inspector test", in.bodyWidth)
	}

	h.click(center(splitterHit(t, h, in.split.ID).Bounds))
	h.key(gfx.KeyEnd)
	if in.width != agentInspectorMinWidth || in.split.Pos != wantMinPos {
		t.Fatalf("after KeyEnd: width=%v split.Pos=%v, want width=%v split.Pos=%v", in.width, in.split.Pos, agentInspectorMinWidth, wantMinPos)
	}

	// KeyHome jumps directly to max width without moving split.Pos past wantMaxPos before repaint.
	onKeyPos = nil
	h.key(gfx.KeyHome)
	if len(onKeyPos) == 0 || onKeyPos[len(onKeyPos)-1] != wantMaxPos {
		t.Fatalf("immediately after KeyHome (before repaint): split.Pos = %v, want %v (must not overshoot max width)", onKeyPos, wantMaxPos)
	}
	if in.width != agentInspectorMaxWidth || in.split.Pos != wantMaxPos {
		t.Fatalf("after KeyHome: width=%v split.Pos=%v, want width=%v split.Pos=%v", in.width, in.split.Pos, agentInspectorMaxWidth, wantMaxPos)
	}

	// At max width, KeyLeft and KeyHome must keep split.Pos clamped at wantMaxPos both in OnKey and after repaint.
	for _, key := range []gfx.Key{gfx.KeyLeft, gfx.KeyHome} {
		onKeyPos = nil
		h.key(key)
		if len(onKeyPos) == 0 || onKeyPos[len(onKeyPos)-1] != wantMaxPos {
			t.Fatalf("immediately after %v at max width (before repaint): split.Pos = %v, want %v", key, onKeyPos, wantMaxPos)
		}
		if in.width != agentInspectorMaxWidth || in.split.Pos != wantMaxPos {
			t.Fatalf("after %v at max width: width=%v split.Pos=%v, want width=%v split.Pos=%v", key, in.width, in.split.Pos, agentInspectorMaxWidth, wantMaxPos)
		}
	}

	// Pointer drag past max width must also clamp split.Pos at wantMaxPos while dragging.
	hit := splitterHit(t, h, in.split.ID)
	pt := center(hit.Bounds)
	if err := h.driver.Press(pt.X, pt.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(pt.X-120, pt.Y); err != nil {
		t.Fatal(err)
	}
	if in.split.Pos != wantMaxPos {
		t.Fatalf("during drag past max width: split.Pos = %v, want %v", in.split.Pos, wantMaxPos)
	}
	if err := h.driver.Release(pt.X-120, pt.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if in.width != agentInspectorMaxWidth || in.split.Pos != wantMaxPos {
		t.Fatalf("after drag release: width=%v split.Pos=%v, want width=%v split.Pos=%v", in.width, in.split.Pos, agentInspectorMaxWidth, wantMaxPos)
	}

	// KeyRight still shrinks the inspector from max width by one step.
	h.key(gfx.KeyRight)
	if in.width != agentInspectorMaxWidth-16 || in.split.Pos != wantMaxPos+16 {
		t.Fatalf("after KeyRight from max width: width=%v split.Pos=%v, want width=%v split.Pos=%v", in.width, in.split.Pos, agentInspectorMaxWidth-16, wantMaxPos+16)
	}
}

func splitterHit(t *testing.T, h *harness, id gfx.ID) gfx.Hit {
	t.Helper()
	hits := h.driver.Snapshot().Hits
	at := slices.IndexFunc(hits, func(hit gfx.Hit) bool { return !id.IsZero() && hit.ID == id })
	if at < 0 {
		t.Fatalf("splitter %v is not shown", id)
	}
	return hits[at]
}
