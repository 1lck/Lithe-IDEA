package nativeplugin

import "testing"

// TestImageKeyKeepsEntryIdentity guards #3324 review P1: the entry library must
// keep its own identity in the cache key, so A-with-B and B-with-A are distinct
// images, while the order of the dependencies alone is irrelevant.
func TestImageKeyKeepsEntryIdentity(t *testing.T) {
	a := Dependency{Library: "a" + libraryExt, SHA256: "aa"}
	b := Dependency{Library: "b" + libraryExt, SHA256: "bb"}
	entryA := Options{Library: a.Library, SHA256: a.SHA256, Dependencies: []Dependency{b}}
	entryB := Options{Library: b.Library, SHA256: b.SHA256, Dependencies: []Dependency{a}}
	if imageKey(entryA) == imageKey(entryB) {
		t.Fatal("swapping entry and dependency produced the same image key")
	}
	c := Dependency{Library: "c" + libraryExt, SHA256: "cc"}
	forward := Options{Library: a.Library, SHA256: a.SHA256, Dependencies: []Dependency{b, c}}
	reversed := Options{Library: a.Library, SHA256: a.SHA256, Dependencies: []Dependency{c, b}}
	if imageKey(forward) != imageKey(reversed) {
		t.Fatal("reordering dependencies changed the image key")
	}
	if imageKey(Options{Library: a.Library, SHA256: a.SHA256}) != a.SHA256 {
		t.Fatal("dependency-less key must stay the entry digest")
	}
}
