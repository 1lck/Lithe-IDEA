package workbench

import "github.com/vivaui/viva/ui"

// agentStreamRegion declares the conversation's stream, the prototype's .agent-stream: the
// transcript with the prompt navigator, growing into the room the dock under it leaves. A
// narrow root gives the navigator a column of its own; a wider one floats it over the
// transcript's left edge.
func (a *App) agentStreamRegion(c ui.C, p *project, conversation *agentConversation, layout agentLayout) {
	ui.Row(c).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		// A navigator of fewer than two prompts declares nothing, so it takes no name.
		navigates := len(conversation.prompts) >= 2
		if navigates && layout == agentLayoutNarrow {
			a.agentPromptNavigator(c.Part("navigator"), conversation, false)
		}
		a.agentTranscriptView(c.Part("transcript"), p, conversation, layout)
		if navigates && layout != agentLayoutNarrow {
			a.agentPromptNavigator(c.Part("navigator"), conversation, true)
		}
	})
}
