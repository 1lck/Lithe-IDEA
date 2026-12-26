package agentchat

// agentShellLayout is how the Agent tool window lays its header out in the width it has. The
// stream measures the same width at its frame.
func (a *Chat) agentShellLayout() agentLayout {
	switch width := a.host.ToolWindowWidth(); {
	case width >= agentBreakpointWide:
		return agentLayoutWide
	case width >= agentBreakpointTab:
		return agentLayoutTab
	case width >= agentBreakpointMedium:
		return agentLayoutMedium
	default:
		return agentLayoutNarrow
	}
}
