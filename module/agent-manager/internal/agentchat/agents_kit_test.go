package agentchat

import (
	"testing"
)

// TestAgentBadgeTintIndexIsStable pins the tint each key gets, so an agent's badge keeps its color
// across releases and computers: changing the hash or the number of tints would recolor every
// agent.
func TestAgentBadgeTintIndexIsStable(t *testing.T) {
	if len(agentBadgeTintsDark) != len(agentBadgeTintsLight) {
		t.Fatalf("%d dark badge tints but %d light ones", len(agentBadgeTintsDark), len(agentBadgeTintsLight))
	}
	for key, want := range map[string]int{
		"dev.lithe.test.agent/sample": 4,
		"dev.lithe.test.other/other":  0,
	} {
		if got := agentBadgeTintIndex(key); got != want {
			t.Fatalf("agentBadgeTintIndex(%q) = %d, want %d", key, got, want)
		}
	}
}
