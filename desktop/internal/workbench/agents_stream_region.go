package workbench

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentStreamRegion declares the conversation's stream, the prototype's .agent-stream: the
// transcript with the prompt navigator, growing into the room the dock under it leaves.
// The navigator floats over the stream's left padding so it does not narrow the transcript.
func (a *App) agentStreamRegion(c ui.C, p *project, conversation *agentConversation, layout agentLayout) {
	ui.Stack(c).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		if len(conversation.rows) == 0 {
			a.agentEmptyStream(c.Part("empty"), conversation)
		} else {
			a.agentTranscriptView(c.Part("transcript"), p, conversation, layout)
			if len(conversation.prompts) >= 2 {
				a.agentPromptNavigator(c.Part("navigator"), conversation, true)
			}
		}
	})
}

// agentEmptyStream identifies the configured agent when a new conversation has no transcript.
// Starter prompts belong to plugin metadata and actions that the native catalog does not expose.
func (a *App) agentEmptyStream(c ui.C, conversation *agentConversation) {
	tokens := a.agentTokens()
	ui.Column(c).FillWidth().MaxWidth(680).MarginSides(12.5, 14, 28, 22).PadSides(28, 6, 28, 6).Gap(16).Children(func() {
		ui.Row(c.Part("identity")).FillWidth().Gap(10).Items(ui.Center).Children(func() {
			tint := a.agentBadgeTintOf(conversation.agent.Key())
			ui.Row(c.Part("badge")).Size(28, 28).Radius(7).Background(tint.background).Shrink(0).
				Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c.Part("icon"), a.agentIcon(conversation.agent.Key())).Size(16, 16).Color(tint.ink)
			})
			ui.Column(c.Part("details")).Gap(2).Children(func() {
				ui.Text(c.Part("name"), conversation.agent.DisplayName).FontSize(15).Weight(gfx.WeightSemibold).Color(tokens.textPrimary)
			})
		})
	})
}
