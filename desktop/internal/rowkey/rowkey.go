// Package rowkey names the rows of one list for ui.C.Key when the list's data does not itself
// promise unique keys.
//
// Viva requires the keys of siblings to be unique in each paint, and panics when two are the
// same: the whole window stops painting, and a window that cannot paint its first frame cannot
// open. A row keyed by data that comes from outside the code declaring the list (a plugin,
// a debug adapter, several plugin sessions merged into one list) is named through Keys, so
// a repeated value shows a second row instead of taking the window down.
//
// Note: 行名字的规则与原因见 .agents/notes/implemented/bug-fix/2026-12-04-viva-duplicate-row-keys.md
package rowkey

import "strconv"

// Keys hands out the keys of one list's rows in one paint. The zero value is ready to use;
// declare one for each list in each paint, next to the loop that declares the rows.
type Keys struct {
	taken map[string]struct{}
}

// Next is base for the first row that asks for it. A later row with the same base gets base
// followed by a NUL and the lowest number from 1 that no row of the list has taken yet, so
// the rows keep their names, focus and state while the list holds the same rows in the same
// order, and a generated name never repeats a base another row was given.
func (k *Keys) Next(base string) string {
	if k.taken == nil {
		k.taken = make(map[string]struct{})
	}
	key := base
	for n := 1; ; n++ {
		if _, taken := k.taken[key]; !taken {
			k.taken[key] = struct{}{}
			return key
		}
		key = base + "\x00" + strconv.Itoa(n)
	}
}
