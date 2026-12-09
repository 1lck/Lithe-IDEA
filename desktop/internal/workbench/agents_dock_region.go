package workbench

import "github.com/vivaui/viva/ui"

// agentDockRegion declares the conversation's dock, the prototype's .agent-dock under the
// stream: the permission requests, the agent's questions, the queued prompts and the prompt
// card, centered as the layout asks, then the footer naming where the agent works. planDocked
// leaves the plan to the inspector beside the conversation.
func (a *App) agentDockRegion(c ui.C, p *project, conversation *agentConversation, layout agentLayout, planDocked bool) {
	agentBounded(c, layout, func() {
		a.agentPending(c.Part("pending"), p, conversation)
		a.agentQuestions(c.Part("questions"), p, conversation)
		a.agentQueue(c.Part("queue"), p, conversation)
		a.agentPromptCard(c.Part("prompt"), p, conversation, layout, planDocked)
	})
	a.agentChatFooter(c, p, conversation)
}
