package cli

import (
	"crypto/rand"
	"strings"
	"testing"
)

func TestThemeSelectionAcceptsOnlyBoundedSetRequests(t *testing.T) {
	nonce := rand.Text()
	const set = `{"operation":"set","slot":"dark","id":"midnight"}`
	command, reply, ok := ThemeSelection([]string{themeRequest, nonce, set})
	if !ok || reply != nonce || command.ID != "midnight" || command.Slot != "dark" {
		t.Fatalf("handoff: %+v, %v", command, ok)
	}
	for _, args := range [][]string{
		{themeRequest, nonce},
		{"--", nonce, set},
		{themeRequest, "../" + nonce, set},
		{themeRequest, strings.Repeat("X", 65), set},
		{themeRequest, nonce, `{"operation":"delete","id":"night"}`},
		{themeRequest, nonce, `{"operation":"set","id":"night","path":"night.json"}`},
		{themeRequest, nonce, strings.Repeat(" ", 2049) + set},
	} {
		if _, _, accepted := ThemeSelection(args); accepted {
			t.Errorf("accepted invalid request: %.90q", args)
		}
	}
}
