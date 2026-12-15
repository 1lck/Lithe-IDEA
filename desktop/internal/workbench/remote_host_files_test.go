package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// remoteHostRowNames are the names of the rows Open File on Host shows, a folder's with its "/".
func remoteHostRowNames(f *remoteHostFiles) []string {
	names := make([]string, 0, len(f.rows))
	for _, at := range f.rows {
		entry := f.entries[at]
		name := entry.name
		if entry.folder {
			name += "/"
		}
		names = append(names, name)
	}
	return names
}

// openHostFilesFromMenu opens Open File on Host from the connection's menu and waits for the
// listing of the folder its field names.
func (h *harness) openHostFilesFromMenu(t *testing.T, p *project) *remoteHostFiles {
	t.Helper()
	lang := h.app.language()
	h.clickFront(i18n.Shared(lang, "desktop.remote.status.label"))
	h.settle()
	h.clickFront(i18n.Shared(lang, "desktop.remote.status.openHostFile"))
	f := &p.remote.hostFiles
	h.awaitHostListing(t, f)
	return f
}

// awaitHostListing waits for the popup's listing to finish and paints its rows.
func (h *harness) awaitHostListing(t *testing.T, f *remoteHostFiles) {
	t.Helper()
	h.redraw()
	h.await("the host folder's listing", func() bool { return f.open && !f.loading })
	h.settle()
}

// Open File on Host lists the folder its field names, filtering by what follows the last "/",
// folders first and hidden entries only once "." is typed. Enter enters a folder and opens a
// file. A file in the workspace's folder opens for editing; one outside it opens read-only,
// stays so, cannot be saved, and the status bar names its host path. A path that is not
// absolute says what to type. Neither the host nor its paths are logged.
func TestRemoteOpenFileOnHost(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	lang := h.app.language()
	k.put(remoteTestReadme, "# Project\n")
	k.put(remoteTestHome+"/notes.txt", "host notes\n")
	p := h.openRemoteTestProject(t)

	f := h.openHostFilesFromMenu(t, p)
	if got := f.query.Text(); got != "~/" {
		t.Fatalf("the field starts with %q, want the home directory", got)
	}
	if got, want := remoteHostRowNames(f), []string{"linked/", "project/", "notes.txt"}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want the home folder's entries without hidden ones, folders first", got)
	}
	if !h.shows(i18n.Shared(lang, "desktop.remote.hostFile.readOnlyNote")) {
		t.Fatal("the popup does not say files outside the folder open read-only")
	}
	h.typeText(".")
	if got := remoteHostRowNames(f); !slices.Equal(got, []string{".cache/"}) {
		t.Fatalf("rows %q for \".\", want the hidden folder", got)
	}
	f.query.SetText("~/PRO")
	h.redraw()
	if got := remoteHostRowNames(f); !slices.Equal(got, []string{"project/"}) {
		t.Fatalf("rows %q for \"PRO\", want the folder whose name starts with it, ignoring case", got)
	}

	h.key(gfx.KeyEnter)
	h.awaitHostListing(t, f)
	if got := f.query.Text(); got != "~/project/" || f.dir != remoteTestHome+"/project" {
		t.Fatalf("field %q: Enter did not enter the folder", got)
	}
	if got := remoteHostRowNames(f); !slices.Equal(got, []string{"src/", "README.md"}) {
		t.Fatalf("rows %q, want the project folder's entries", got)
	}
	h.typeText("R")
	h.key(gfx.KeyTab)
	h.redraw()
	if got := f.query.Text(); got != "~/project/README.md" {
		t.Fatalf("field %q: Tab did not complete the name", got)
	}
	h.key(gfx.KeyEnter)
	inside := filepath.Join(p.root, "README.md")
	awaitDocumentState(t, h, func() bool { return p.docs.byPath(inside) != nil })
	h.settle()
	if f.open {
		t.Fatal("opening a file did not close the popup")
	}
	if d := p.docs.byPath(inside); d.hostOutside || d.view.ReadOnly() {
		t.Fatal("a file of the workspace's folder opened read-only")
	}

	f = h.openHostFilesFromMenu(t, p)
	h.typeText("notes")
	h.key(gfx.KeyEnter)
	outside := filepath.Join(p.root+remoteplaceholder.HostSuffix, "home", "dev", "notes.txt")
	awaitDocumentState(t, h, func() bool { _, opening := p.docs.opening[outside]; return p.docs.byPath(outside) != nil && !opening })
	h.settle()
	d := p.docs.byPath(outside)
	if text, _ := d.view.Text(); string(text) != "host notes\n" {
		t.Fatalf("opened %q, want the host file's text", text)
	}
	if !d.hostOutside || !d.view.ReadOnly() {
		t.Fatal("a host file outside the workspace's folder opened editable")
	}
	h.app.toggleReadOnly(d)
	if !d.view.ReadOnly() || !h.notified(i18n.Shared(lang, "desktop.remote.hostFile.readOnly")) {
		t.Fatal("the file outside the folder could be made editable")
	}
	if crumbs := h.app.statusFileCrumbs(p, d.path, d.name); crumbs.name != "~/notes.txt" || crumbs.rel != "" {
		t.Fatalf("the status bar names the file %+v, want its host path under ~", crumbs)
	}
	docs := h.app.remoteDocuments(p)
	var refused *remoteFileError
	if err := docs.save(context.Background(), outside, []byte("changed"), []byte("host notes\n")); !errors.As(err, &refused) || !errors.Is(refused.reason, errRemoteReadOnly) {
		t.Fatalf("saving the file outside the folder ended with %v, want it refused", err)
	}
	if err := docs.create(context.Background(), outside+".new", []byte("new")); !errors.As(err, &refused) || !errors.Is(refused.reason, errRemoteReadOnly) {
		t.Fatalf("creating a file outside the folder ended with %v, want it refused", err)
	}
	if got, _ := k.file(remoteTestHome + "/notes.txt"); got != "host notes\n" {
		t.Fatalf("host file %q: the file outside the folder was written", got)
	}
	if _, ok := k.file(remoteTestHome + "/notes.txt.new"); ok {
		t.Fatal("a file outside the folder was created on the host")
	}
	if _, err := os.Lstat(outside); err == nil {
		t.Fatal("the file was read from or written below the placeholder")
	}

	f = h.openHostFilesFromMenu(t, p)
	f.query.SetText("notes.txt")
	h.redraw()
	h.key(gfx.KeyEnter)
	if !f.open || f.readErr != i18n.Shared(lang, "desktop.remote.hostFile.pathHint") {
		t.Fatalf("a path that is not absolute shows %q, want what to type", f.readErr)
	}
	h.key(gfx.KeyEscape)
	h.redraw()
	if f.open {
		t.Fatal("Escape did not close the popup")
	}
	if event := loggedAny(t, logger, remoteTestHost, remoteTestHome, "notes", "README"); event != "" {
		t.Fatalf("logged the host or its paths: %s", event)
	}
}

func TestRemoteHostFilesQueryArrowsSelectAndOpen(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	k.put(remoteTestReadme, "# Project\n")
	k.put(remoteTestHome+"/notes.txt", "host notes\n")
	p := h.openRemoteTestProject(t)

	f := h.openHostFilesFromMenu(t, p)
	if got := f.query.Text(); got != "~/" {
		t.Fatalf("field starts with %q, want ~/", got)
	}
	if got, want := remoteHostRowNames(f), []string{"linked/", "project/", "notes.txt"}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	if f.selected != 0 {
		t.Fatalf("initial selected %d, want 0", f.selected)
	}
	if got := h.driver.Snapshot().Focused; got != remoteHostFilesQueryID {
		t.Fatalf("initial focus %v, want %v", got, remoteHostFilesQueryID)
	}

	assertOptionSelected := func(wantRow int) {
		t.Helper()
		wantLabel := f.entries[f.rows[wantRow]].name
		options := 0
		matched := false
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Role != gfx.RoleOption {
				continue
			}
			options++
			want := hit.Label == wantLabel
			if want {
				matched = true
			}
			if hit.Selected != want {
				t.Fatalf("option %q Selected = %v, want %v (row %d)", hit.Label, hit.Selected, want, wantRow)
			}
		}
		if options != len(f.rows) || !matched {
			t.Fatalf("option hits %d (matched=%v), want %d matching %q", options, matched, len(f.rows), wantLabel)
		}
	}

	// Send keys through the focused path field to exercise Viva's input routing.
	for _, step := range []struct {
		key  gfx.Key
		want int
	}{
		{gfx.KeyUp, 0},
		{gfx.KeyDown, 1},
		{gfx.KeyDown, 2},
		{gfx.KeyDown, 2},
		{gfx.KeyUp, 1},
	} {
		if err := h.driver.Key(step.key, 0); err != nil {
			t.Fatal(err)
		}
		if f.selected != step.want {
			t.Fatalf("after %v selected %d, want %d", step.key, f.selected, step.want)
		}
		if got := f.list.Selected(); got != step.want {
			t.Fatalf("after %v list.Selected() = %d, want %d", step.key, got, step.want)
		}
		assertOptionSelected(step.want)
		if got := h.driver.Snapshot().Focused; got != remoteHostFilesQueryID || f.query.Text() != "~/" {
			t.Fatalf("arrow changed focus (%v) or query (%q)", got, f.query.Text())
		}
	}

	// Modified arrows move the caret or selection in the field without changing the selected row.
	input := h.app.root.TextInput(app.TextInputContext{ID: remoteHostFilesQueryID})
	if input == nil || input.Editor == nil {
		t.Fatal("missing TextInput editor for remoteHostFilesQueryID")
	}
	editor := input.Editor
	end := editor.RuneCount()
	primary := primaryModifier()
	moves := []gfx.Modifiers{primary, gfx.ModifierShift, primary | gfx.ModifierShift}
	if primary == gfx.ModifierMeta {
		moves = append(moves, gfx.ModifierAlt, gfx.ModifierAlt|gfx.ModifierShift)
	}
	for _, mods := range moves {
		for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown} {
			editor.MoveTo(1, false)
			if err := h.driver.Key(key, mods); err != nil {
				t.Fatal(err)
			}
			caret := 0
			if key == gfx.KeyDown {
				caret = end
			}
			anchor := caret
			if mods&gfx.ModifierShift != 0 {
				anchor = 1
			}
			if got := editor.Selection(); got.Start != min(anchor, caret) || got.End != max(anchor, caret) || editor.Caret() != caret {
				t.Fatalf("mods %v key %v: selection %v caret %d, want anchor %d caret %d", mods, key, got, editor.Caret(), anchor, caret)
			}
			if f.selected != 1 || h.driver.Snapshot().Focused != remoteHostFilesQueryID || f.query.Text() != "~/" {
				t.Fatal("modified arrow changed row selection, focus, or query")
			}
		}
	}

	unsupported := gfx.ModifierControl
	if primary != gfx.ModifierMeta {
		unsupported = gfx.ModifierAlt
	}
	for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown} {
		editor.MoveTo(1, false)
		if err := h.driver.Key(key, unsupported); err != nil {
			t.Fatal(err)
		}
		if got := editor.Selection(); got.Start != 1 || got.End != 1 || editor.Caret() != 1 {
			t.Fatalf("unsupported mods %v key %v moved caret: selection %v caret %d", unsupported, key, got, editor.Caret())
		}
		if f.selected != 1 {
			t.Fatalf("unsupported mods %v key %v changed selected to %d", unsupported, key, f.selected)
		}
	}

	// Enter enters the newly selected folder ("project/") and resets selection inside it.
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.awaitHostListing(t, f)
	if got := f.query.Text(); got != "~/project/" || f.dir != remoteTestHome+"/project" {
		t.Fatalf("after Enter on project/: query %q dir %q", got, f.dir)
	}
	if f.selected != 0 {
		t.Fatalf("after entering folder selected %d, want 0", f.selected)
	}
	if got, want := remoteHostRowNames(f), []string{"src/", "README.md"}; !slices.Equal(got, want) {
		t.Fatalf("project rows %q, want %q", got, want)
	}
	if got := h.driver.Snapshot().Focused; got != remoteHostFilesQueryID {
		t.Fatalf("after entering folder focus %v, want %v", got, remoteHostFilesQueryID)
	}

	// Move down to README.md and open it with Enter.
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if f.selected != 1 {
		t.Fatalf("after Down in project/: selected %d, want 1", f.selected)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(p.root, "README.md")
	awaitDocumentState(t, h, func() bool { return p.docs.byPath(inside) != nil })
	h.settle()
	if f.open {
		t.Fatal("opening README.md did not close the popup")
	}

	// Arrows with no matching rows do not move selection negative or panic.
	f = h.openHostFilesFromMenu(t, p)
	h.typeText("zzz")
	if len(f.rows) != 0 {
		t.Fatalf("rows %d for zzz, want 0", len(f.rows))
	}
	for _, key := range []gfx.Key{gfx.KeyDown, gfx.KeyUp} {
		if err := h.driver.Key(key, 0); err != nil {
			t.Fatal(err)
		}
		if f.selected != 0 || !f.open {
			t.Fatalf("key %v with empty rows: selected=%d open=%v", key, f.selected, f.open)
		}
	}
}

func TestRemoteHostFilesLeavesCompositionKeysToInputMethod(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	k.put(remoteTestReadme, "# Project\n")
	k.put(remoteTestHome+"/notes.txt", "host notes\n")
	p := h.openRemoteTestProject(t)

	f := h.openHostFilesFromMenu(t, p)
	if err := h.driver.Compose("候选"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if f.selected != 0 || !f.open {
		t.Fatalf("composition Down moved selection to %d (open=%v)", f.selected, f.open)
	}
	for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown, gfx.KeyTab, gfx.KeyEnter, gfx.KeyEscape} {
		result := h.app.remoteHostFilesKey(p, gfx.KeyEvent{Target: remoteHostFilesQueryID, Key: key})
		if result.Handled || !f.open {
			t.Fatalf("composition key %v was intercepted", key)
		}
	}
}
