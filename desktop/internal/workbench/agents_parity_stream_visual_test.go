//go:build vivahead && lithevisual

package workbench

import (
	"fmt"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestAgentStreamPrototypeParity(t *testing.T) {
	t.Run("01-sidebar-default", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamIdem(pp, false)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			conversation.list.ScrollTo(0, ui.ListStart)
			pp.capture("stream-01-sidebar-default", conversation, protoHostSidebar)
		})
	})
}

func agentStreamShow(pp *protoParity, conversation *agentConversation, host protoHost, size gfx.Size) {
	pp.t.Helper()
	pp.h.app.now = func() time.Time { return agentStreamClock }
	pp.show(conversation, host)
	pp.fit(conversation, host, size)
}

func TestAgentStreamPrototypeScene03(t *testing.T) {
	protoParityLooks(t, func(pp *protoParity) {
		conversation := agentStreamIdem(pp, false)
		agentStreamShow(pp, conversation, protoHostTab, gfx.Size{Width: 1314, Height: 860})
		pp.capture("stream-03-tab-host", conversation, protoHostTab)
	})
}

func TestAgentStreamPrototypeScenes18And26(t *testing.T) {
	t.Run("18-conv-questions", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamHikari(pp)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			pp.capture("stream-18-conv-questions", conversation, protoHostSidebar)
		})
	})
	t.Run("26-tab-conv-questions", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamHikari(pp)
			agentStreamShow(pp, conversation, protoHostTab, gfx.Size{Width: 1314, Height: 860})
			pp.capture("stream-26-tab-conv-questions", conversation, protoHostTab)
		})
	})
}

func TestAgentStreamPrototypeScenes19And25(t *testing.T) {
	t.Run("19-conv-queue-working", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamQueue(pp)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			pp.capture("stream-19-conv-queue-working", conversation, protoHostSidebar)
		})
	})
	t.Run("25-tab-conv-queue", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamQueue(pp)
			agentStreamShow(pp, conversation, protoHostTab, gfx.Size{Width: 1314, Height: 860})
			pp.capture("stream-25-tab-conv-queue", conversation, protoHostTab)
		})
	})
}

func TestAgentStreamPrototypeScenes21And22(t *testing.T) {
	t.Run("21-new-empty-conv", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamEmpty(pp)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			pp.capture("stream-21-new-empty-conv", conversation, protoHostSidebar)
		})
	})
	t.Run("22-dormant-record", func(t *testing.T) {
		protoParityLooks(t, func(pp *protoParity) {
			conversation := agentStreamHistory(pp)
			agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
			pp.capture("stream-22-dormant-record", conversation, protoHostSidebar)
		})
	})
}

func TestAgentStreamPrototypeScenes30And40(t *testing.T) {
	for _, width := range []int{340, 420, 600, 880, 1180} {
		width := width
		t.Run(fmt.Sprintf("30-standalone-%d", width), func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conversation := agentStreamIdem(pp, false)
				size := gfx.Size{Width: float32(width - 2), Height: 886}
				agentStreamShow(pp, conversation, protoHostSidebar, size)
				pp.capture(fmt.Sprintf("stream-30-standalone-%d", width), conversation, protoHostSidebar)
			})
		})
	}
	for _, position := range []struct {
		name string
		part float32
	}{{"0", 0}, {"0.5", 0.5}} {
		position := position
		t.Run("40-sidebar-scroll-"+position.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				if pp.look.theme != "dark" {
					pp.t.Skip("the prototype specifies dark only for scene 40")
				}
				conversation := agentStreamIdem(pp, false)
				agentStreamShow(pp, conversation, protoHostSidebar, gfx.Size{Width: 420, Height: 896})
				area := conversation.transcriptBox
				state := area.ScrollState()
				state.ScrollTo(position.part * state.Max())
				pp.frame()
				pp.capture("stream-40-sidebar-scroll-"+position.name, conversation, protoHostSidebar)
			})
		})
	}
}
