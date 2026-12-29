package shortcuts

import "testing"

func TestFindDoesNotAllocateDuringPaint(t *testing.T) {
	const plugin = "dev.lithe.test.paint"
	SetPluginActions([]Action{{ID: plugin}})
	t.Cleanup(func() { SetPluginActions(nil) })
	for _, id := range []string{GoToLine, plugin, "unknown"} {
		got, ok := Find(id)
		if ok != (id != "unknown") || ok && got.ID != id {
			t.Fatalf("Find(%q) returned %q, %v", id, got.ID, ok)
		}
		if allocs := testing.AllocsPerRun(100, func() { Find(id) }); allocs != 0 {
			t.Errorf("Find(%q) allocated %g times per lookup", id, allocs)
		}
	}
}

func TestActionsKeepsOneSnapshotPerPass(t *testing.T) {
	const plugin = "dev.lithe.test.paint"
	SetPluginActions([]Action{{ID: plugin}})
	t.Cleanup(func() { SetPluginActions(nil) })
	want := All()
	count := 0
	for action := range Actions {
		if count == 0 {
			SetPluginActions(nil)
		}
		if count >= len(want) || action.ID != want[count].ID {
			t.Fatalf("unexpected action %q at position %d", action.ID, count)
		}
		count++
	}
	if count != len(want) {
		t.Fatalf("visited %d of %d actions", count, len(want))
	}
	for action := range Actions {
		if action.ID == plugin {
			t.Fatal("new pass retained a removed plugin command")
		}
	}
}

func TestFindTracksPluginCatalogReplacement(t *testing.T) {
	const plugin = "dev.lithe.test.paint"
	commands := []Action{{ID: plugin, Group: GroupEditor}}
	SetPluginActions(commands)
	t.Cleanup(func() { SetPluginActions(nil) })
	commands[0].ID = "dev.lithe.test.other"
	old := All()
	old[len(old)-1].ID = "changed"
	if a, ok := Find(plugin); !ok || a.Group != GroupEditor || a.ID != plugin {
		t.Fatal("mutating the source or the returned list changed the published catalog")
	}
	SetPluginActions(commands)
	if _, ok := Find(plugin); ok {
		t.Fatal("removed plugin command still resolves")
	}
	if a, ok := Find(commands[0].ID); !ok || a.ID != commands[0].ID {
		t.Fatal("replacement plugin command missing")
	}
}
