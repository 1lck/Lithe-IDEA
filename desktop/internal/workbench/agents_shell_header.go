package workbench

// agentShellLayout reads the width assigned to the whole tool window by shellMain, which
// declares the header before the conversation. The stream measures the same width at its frame.
func (a *App) agentShellLayout() agentLayout {
	plan := a.layout.frame
	width := plan.width
	index := catalogIndex[itemAgents]
	for position, open := range a.chrome.open {
		if open != index {
			continue
		}
		switch slot(position) {
		case slotLeftTop, slotLeftBottom:
			width = plan.leftW
		case slotRightTop, slotRightBottom:
			width = plan.rightW
		case slotBottomLeft:
			if plan.bottomRight {
				width = plan.bottomLeftW
			}
		case slotBottomRight:
			if plan.bottomLeft {
				width = plan.bottomRoom - plan.bottomLeftW
			}
		}
		break
	}
	switch {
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
