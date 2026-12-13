package workbench

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentAttention summarizes the user-facing urgency of an Agent conversation so the rail,
// switcher, editor tab strip, right tool stripe and optional toast notifications stay consistent.
type agentAttention uint8

const (
	agentAttentionNone agentAttention = iota
	// agentAttentionWorking means the conversation is actively running a turn or resuming.
	agentAttentionWorking
	// agentAttentionPaused means the conversation has queued follow-up prompts waiting while paused.
	agentAttentionPaused
	// agentAttentionNeedsUser means the conversation is blocked on a permission approval or question.
	agentAttentionNeedsUser
)

// conversationAttention reports the highest-priority attention state of conversation.
func conversationAttention(conversation *agentConversation) agentAttention {
	if conversation == nil || conversation.transcript == nil {
		return agentAttentionNone
	}
	t := conversation.transcript
	if !t.Live() {
		if conversation.continuing {
			return agentAttentionWorking
		}
		return agentAttentionNone
	}
	if len(t.Pending) > 0 || (t.Interaction != nil && len(t.Interaction.Questions) > 0) {
		return agentAttentionNeedsUser
	}
	if t.Interaction != nil && t.Interaction.Paused && len(t.Interaction.Queue) > 0 {
		return agentAttentionPaused
	}
	if t.ActiveTurn != 0 || conversation.busy || conversation.continuing {
		return agentAttentionWorking
	}
	return agentAttentionNone
}

// agentAlertsMode returns the active background session alert preference.
func (a *App) agentAlertsMode() string {
	return settingswindow.NormalizeAgentAlertsMode(a.settings.AgentAlertsMode)
}

// agentShowsWorkbenchIndicators reports whether Agent status dots should appear on workbench
// editor tabs and the right tool stripe button.
func (a *App) agentShowsWorkbenchIndicators() bool {
	mode := a.agentAlertsMode()
	return mode == settingswindow.AgentAlertsIndicators || mode == settingswindow.AgentAlertsToast
}

// agentConversationVisible reports whether conversation is currently visible to the user, either
// as the selected tab of an editor group or as the shown conversation in an open Agent sidebar.
func (a *App) agentConversationVisible(conversation *agentConversation) bool {
	if conversation == nil {
		return false
	}
	if conversation.tab != 0 {
		if a.project == nil || conversation.historyOpen {
			return false
		}
		member := agentMember(conversation.tab)
		g := a.project.terms.bench.GroupOf(member)
		return g != nil && g.Selected == member
	}
	return a.chrome.isOpen(catalogIndex[itemAgents]) &&
		a.agentsView.tab == agentsTabChat &&
		a.sidebarConversation() == conversation
}

// agentTabDotColor returns the status dot color for an Agent editor tab chip when workbench
// indicators are enabled.
func (a *App) agentTabDotColor(conversation *agentConversation) (gfx.Color, bool) {
	if !a.agentShowsWorkbenchIndicators() {
		return gfx.Color{}, false
	}
	switch conversationAttention(conversation) {
	case agentAttentionNeedsUser:
		return a.colors.Warning, true
	case agentAttentionWorking:
		return a.colors.Accent, true
	default:
		return gfx.Color{}, false
	}
}

// agentStripeDotColor returns the status dot color for the right stripe's Agents button when
// workbench indicators are enabled. A non-visible conversation waiting for user input always
// raises a warning dot; while the Agents sidebar is closed, any active turn shows an accent dot.
func (a *App) agentStripeDotColor(open bool) (gfx.Color, bool) {
	if !a.agentShowsWorkbenchIndicators() {
		return gfx.Color{}, false
	}
	working := false
	for _, conversation := range a.agentsView.conversations {
		switch conversationAttention(conversation) {
		case agentAttentionNeedsUser:
			if !a.agentConversationVisible(conversation) {
				return a.colors.Warning, true
			}
		case agentAttentionWorking:
			working = true
		}
	}
	if !open && working {
		return a.colors.Accent, true
	}
	return gfx.Color{}, false
}

// agentsHasBackgroundAttention reports whether any conversation other than shown currently
// needs user input (permission approval or answering a question), regardless of the workbench
// indicator mode so in-panel controls always surface waiting sessions.
func (a *App) agentsHasBackgroundAttention(shown *agentConversation) bool {
	for _, each := range a.agentsView.conversations {
		if each != shown && conversationAttention(each) == agentAttentionNeedsUser {
			return true
		}
	}
	return false
}

// focusAgentConversation reveals and selects conversation where it currently lives (its editor
// tab or the Agent tool window).
func (a *App) focusAgentConversation(p *project, conversation *agentConversation) {
	if p == nil || conversation == nil || !slices.Contains(a.agentsView.conversations, conversation) {
		return
	}
	if conversation.tab != 0 {
		conversation.historyOpen, conversation.historyPanel = false, nil
		a.openAgentTab(p, conversation)
		return
	}
	a.selectConversation(conversation)
	a.agentsView.tab = agentsTabChat
	a.openToolWindow(itemAgents)
}

// notifyAgentBackgroundAttention prunes resolved request keys and, when toast alerts are enabled,
// emits at most one deduplicated notification per newly waiting permission or question on a
// conversation that is not currently visible.
func (a *App) notifyAgentBackgroundAttention(p *project) {
	if p == nil {
		return
	}
	toastEnabled := a.agentAlertsMode() == settingswindow.AgentAlertsToast
	lang := a.language()
	for _, conversation := range a.agentsView.conversations {
		t := conversation.transcript
		if t == nil || !t.Live() {
			conversation.alertedRequests = nil
			continue
		}
		active := map[string]bool{}
		var alertTitle string
		visible := a.agentConversationVisible(conversation)
		for _, req := range t.Pending {
			key := "p:" + req.Permission
			active[key] = true
			if alertTitle == "" && toastEnabled && !visible && !conversation.alertedRequests[key] {
				alertTitle = i18n.SharedFormat(lang, "desktop.agents.alert.permissionTitle", map[string]string{"agent": conversation.agent.DisplayName})
			}
		}
		if t.Interaction != nil {
			for _, q := range t.Interaction.Questions {
				key := "q:" + q.Request
				active[key] = true
				if alertTitle == "" && toastEnabled && !visible && !conversation.alertedRequests[key] {
					alertTitle = i18n.SharedFormat(lang, "desktop.agents.alert.questionTitle", map[string]string{"agent": conversation.agent.DisplayName})
				}
			}
		}
		if len(active) == 0 {
			conversation.alertedRequests = nil
			continue
		}
		// Record every active request as seen so neither duplicate batches nor later visibility
		// or settings changes replay stale toasts for requests that were already present.
		conversation.alertedRequests = active
		if alertTitle != "" {
			target := conversation
			a.notifyActions(
				alertTitle,
				agentConversationTitle(target),
				ui.ToastWarning,
				i18n.Shared(lang, "desktop.agents.alert.open"),
				func(a *App) {
					a.performed("agents.alert.open", surfaceButton)
					a.focusAgentConversation(p, target)
				},
				i18n.Shared(lang, "desktop.agents.alert.dismiss"),
				func(*App) {},
			)
		}
	}
}
