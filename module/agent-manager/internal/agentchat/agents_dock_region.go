package agentchat

import (
	"github.com/vivaui/viva/ui"
)

const (
	agentDockInnerTab  float32 = 820
	agentDockInnerWide float32 = 840
)

// agentDockPadding is the outer .agent-dock inset from prototype.html lines 1072–1078.
func agentDockPadding(layout agentLayout) (top, right, bottom, left float32) {
	if layout == agentLayoutNarrow {
		return 6, 12, 8, 12
	}
	return 6, 18, 10, 18
}

// agentDockRegion declares the conversation's dock, the prototype's .agent-dock under the
// stream: the permission requests, the agent's questions, the queued prompts and the prompt
// card, centered as the layout asks, then the footer naming where the agent works. planDocked
// leaves the plan to the inspector beside the conversation.
func (a *Chat) agentDockRegion(p *Project, conversation *Conversation, layout agentLayout, planDocked bool) {
	top, right, bottom, left := agentDockPadding(layout)
	ui.Column().FillWidth().Shrink(0).PadSides(top, right, bottom, left).Children(func() {
		inner := func() {
			ui.Column().FillWidth().Shrink(0).Gap(7).Children(func() {
				a.agentPending(p, conversation)
				a.agentQuestions(p, conversation)
				a.agentQueue(p, conversation)
				ui.Part("prompt")
				a.agentPromptCard(p, conversation, layout, planDocked)
				a.agentChatFooter(p, conversation)
			})
		}
		switch layout {
		case agentLayoutTab:
			ui.Column().FillWidth().Shrink(0).Items(ui.Center).Children(func() {
				ui.Column().FillWidth().Shrink(0).MaxWidth(agentDockInnerTab).Children(inner)
			})
		case agentLayoutWide:
			ui.Column().FillWidth().Shrink(0).Items(ui.Center).Children(func() {
				ui.Column().FillWidth().Shrink(0).MaxWidth(agentDockInnerWide).Children(inner)
			})
		default:
			inner()
		}
	})
}
