package ui

import (
	"slices"
	"strconv"
	"testing"

	"alma-herdr/core"
)

func TestFoldWorkspaces(t *testing.T) {
	var list []core.Workspace
	var sessions []core.Session
	for i := range 15 { // the higher the number, the longer nothing happened there
		id := strconv.Itoa(i)
		list = append(list, core.Workspace{ID: id, Folder: "/" + id})
		sessions = append(sessions, core.Session{WorkspaceID: id, LastActive: t0.AddDate(0, 0, -i)})
	}
	slices.Reverse(list)
	ids := func(list []core.Workspace) (out []string) {
		for _, w := range list {
			out = append(out, w.ID)
		}
		return out
	}
	for _, c := range []struct {
		n              int
		home, selected string
		want           []string
	}{
		{n: 9, want: []string{"14", "13", "12", "11", "10", "9", "8", "7", "6"}}, // room for all of them
		{n: 15, want: []string{"7", "6", "5", "4", "3", "2", "1", "0"}},
		{n: 15, home: "/12", selected: "14", want: []string{"14", "12", "5", "4", "3", "2", "1", "0"}},
	} {
		shown, hidden := foldWorkspaces(list[:c.n], sessions, c.home, c.selected)
		if got := ids(shown); !slices.Equal(got, c.want) {
			t.Errorf("%d workspaces: shown %v, want %v", c.n, got, c.want)
		}
		if len(shown)+len(hidden) != c.n {
			t.Errorf("%d workspaces: %d shown and %d hidden", c.n, len(shown), len(hidden))
		}
	}
}
