package workbench

import "github.com/vivaui/viva/ui"

// agentStreamRegion declares the conversation's stream, the prototype's .agent-stream: the
// transcript with the prompt navigator, growing into the room the dock under it leaves.
// The navigator floats over the stream's left padding so it does not narrow the transcript.
func (a *App) agentStreamRegion(c ui.C, p *project, conversation *agentConversation, layout agentLayout) {
	ui.Stack(c).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		a.agentTranscriptView(c.Part("transcript"), p, conversation, layout)
		if len(conversation.prompts) >= 2 {
			a.agentPromptNavigator(c.Part("navigator"), conversation, true)
		}
	})
}
