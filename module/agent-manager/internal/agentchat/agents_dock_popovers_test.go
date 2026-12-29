package agentchat

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func TestAgentDockPopPrototypeTriggerRowText(t *testing.T) {
	a := Chat{host: newWindow(i18n.English, true)}
	for _, tt := range []struct {
		name   string
		item   agents.ComposerItem
		sub    string
		height float32
	}{
		{"skill with no description", agents.ComposerItem{Kind: "skill"}, "Skill", 43.5},
		{"command with hint", agents.ComposerItem{Kind: "command", ArgumentHint: "[path]"}, "[path]", 43.5},
		{"command with hint and description", agents.ComposerItem{Kind: "command", ArgumentHint: "[path]", Description: "Review changes"}, "[path] · Review changes", 43.5},
		{"command with no subline", agents.ComposerItem{Kind: "command"}, "", 29},
	} {
		t.Run(tt.name, func(t *testing.T) {
			row := agentComposerRow{item: &agents.ComposerSuggestion{ComposerItem: tt.item}}
			if _, sub := a.agentTriggerRowText(nil, row); sub != tt.sub {
				t.Errorf("subline = %q, want %q", sub, tt.sub)
			}
			if height := a.agentTriggerRowHeight(nil, row); height != tt.height {
				t.Errorf("row height = %g, want %g", height, tt.height)
			}
		})
	}
}
