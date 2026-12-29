package settingswindow

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// fixedDirectoryMarks serves one snapshot and keeps what is saved.
type fixedDirectoryMarks struct{ snap DirectoryMarksSnapshot }

func (s *fixedDirectoryMarks) Load(context.Context) (DirectoryMarksSnapshot, error) {
	return cloneDirectoryMarksSnapshot(s.snap), nil
}

func (s *fixedDirectoryMarks) Save(_ context.Context, next DirectoryMarksSnapshot) (DirectoryMarksSnapshot, error) {
	s.snap = cloneDirectoryMarksSnapshot(next)
	return cloneDirectoryMarksSnapshot(s.snap), nil
}

func (s *fixedDirectoryMarks) ImportIcon(context.Context, DirectoryMarksSnapshot, string) (DirectoryMarksSnapshot, error) {
	return cloneDirectoryMarksSnapshot(s.snap), nil
}

func (s *fixedDirectoryMarks) DeleteIcon(context.Context, DirectoryMarksSnapshot, string) (DirectoryMarksSnapshot, error) {
	return cloneDirectoryMarksSnapshot(s.snap), nil
}

func (s *fixedDirectoryMarks) OpenFile(string) {}

// The plugin types the page lists are gathered from every session and context of every plugin,
// and a custom type can share an ID with one of them. The page lists the built-in, custom and
// plugin types in one column, so a type's ID alone does not name its row: each listed type keeps
// a row and the window keeps painting.
func TestDirectoryMarksListTypesThatShareAnID(t *testing.T) {
	shared := core.PluginDirectoryType{PluginID: "dev.lithe.test.generated", ID: "fixture.generated", Name: "Fixture Generated", Icon: "generated"}
	src := &fixedDirectoryMarks{snap: DirectoryMarksSnapshot{
		HasWorkspace: true,
		CustomTypes:  []core.CustomDirectoryType{{ID: "fixture.generated", Name: "Fixture Custom", Icon: "folder"}},
		PluginTypes:  []core.PluginDirectoryType{shared, shared},
	}}
	w := newWindow(NewController(Options{DirectoryMarks: src}), Values{})
	w.sess.page = pageDirectoryMarks
	d := openWindow(t, w)
	d.until("the directory marks page to load", func() bool { return w.dirMarksDraft.ready && !w.dirMarksDraft.busy })
	d.pump()

	rows := map[string]int{}
	for _, hit := range d.driver.Snapshot().Hits {
		if !hit.IsLabel && (hit.Label == "Fixture Generated" || hit.Label == "Fixture Custom") {
			rows[hit.Label]++
		}
	}
	if rows["Fixture Generated"] != 2 || rows["Fixture Custom"] != 1 {
		t.Fatalf("type rows = %v, want both plugin rows and the custom row", rows)
	}
}
