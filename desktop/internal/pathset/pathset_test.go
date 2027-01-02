package pathset

import (
	"slices"
	"testing"
)

func TestHeldBy(t *testing.T) {
	set := Of([]string{"src/app", "docs/a.md"})
	for at, want := range map[string]bool{
		"src/app": true, "src/app/main.go": true, "src/app/deep/er/x": true, "docs/a.md": true,
		"src": false, "src/application": false, "src/app.go": false, "docs": false, "": false,
	} {
		if got := HeldBy(set, at); got != want {
			t.Errorf("HeldBy(%q) = %v, want %v", at, got, want)
		}
	}
	if !HeldBy(Of([]string{""}), "any/path") {
		t.Error("the root does not hold a path")
	}
	if HeldBy(Of(nil), "") || HeldBy(Of(nil), "a") {
		t.Error("an empty set holds a path")
	}
}

func TestUniqueKeepsTheFirstOfEachInOrder(t *testing.T) {
	if got := Unique([]string{"b", "a", "b", "c", "a"}); !slices.Equal(got, []string{"b", "a", "c"}) {
		t.Errorf("Unique = %v", got)
	}
}
