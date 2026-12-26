package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// themeChoice is the look the user picked in the settings; themeSystem follows the
// system's light or dark appearance.
type themeChoice string

const (
	themeSystem themeChoice = ""
	themeLight  themeChoice = "light"
	themeDark   themeChoice = "dark"
)

// palette is the workbench's own surfaces on top of a Viva theme: an IDE has more
// layers than a document page (window chrome, tool windows, the editor), so they are
// named here once and every screen takes its colors from it.
type palette struct {
	// Chrome is the title bar, the tool stripes and the status bar.
	Chrome gfx.Color
	// Panel is the background of a tool window and of the start screen's sidebar.
	Panel gfx.Color
	// Editor is the editor area and the start screen's content. Panel and Editor are clear while
	// a workbench background image shows, so the image shows through them.
	Editor gfx.Color
	// Ground is the opaque editor color, which stays opaque under a background image: what
	// floats over the workbench, such as a dragged tab or a menu-like strip, the veil over the
	// image, and the terminal's own color.
	Ground gfx.Color
	// Line separates the chrome, panels and editor.
	Line gfx.Color
	// Hover is a quiet button or row under the pointer.
	Hover gfx.Color
	// Active is a stripe button whose tool window is open, and a pressed quiet button.
	Active gfx.Color
	// Selection is the selected row of a list or tree.
	Selection gfx.Color
	// SelectionIdle is that same row while another window has the keyboard: the row stays
	// marked, greyed, as IDEA dims the selection of an unfocused tree.
	SelectionIdle gfx.Color
	// Tab colors follow the original LitheToolWindowTabStyle, including window focus.
	Tab, TabBorder, TabIdle, TabIdleBorder gfx.Color
	// Text is ordinary text; Subtle is secondary text and inactive icons.
	Text   gfx.Color
	Subtle gfx.Color
	// Accent marks the drop place of a dragged button, links and the brand.
	Accent gfx.Color
	// Success and Warning tint status marks.
	Success gfx.Color
	Warning gfx.Color
	// Deleted is the name of a file a change deletes. It is red rather than the gray of
	// secondary text, which on the dark editor reads as dimmed instead of deleted.
	Deleted gfx.Color
	// Git* are the file-status colors of a change list, aligned with IDEA's expUI
	// schemes: modifications and renames are blue, a staged modification is the paler
	// blue of the index, additions are green, an untracked file is warm red, an ignored
	// file is yellow, a conflict is red, and a deleted file is grey. Deleted stays the
	// red of diff deletions and deletion counts.
	GitModified       gfx.Color
	GitModifiedStaged gfx.Color
	GitRenamed        gfx.Color
	GitAdded          gfx.Color
	GitFileDeleted    gfx.Color
	GitUntracked      gfx.Color
	GitIgnored        gfx.Color
	GitConflicted     gfx.Color
	// Gutter* mark the editor's change bar. They are lighter than the file-name colors
	// so a one-line mark does not read as loud as the text beside it.
	GutterAdded    gfx.Color
	GutterModified gfx.Color
	GutterDeleted  gfx.Color
	// Dark is set in the dark look, for the few colors that are not a theme surface, such
	// as the commit graph's lane colors.
	Dark bool
}

// look resolves the user's theme choice into the Viva theme the frame is laid out
// with and the workbench palette that goes with it.
func look(choice themeChoice) (gfx.Theme, palette) {
	return nativeLook(prefersDark(choice))
}

func prefersDark(choice themeChoice) bool {
	return choice == themeDark || choice == themeSystem && app.SystemAppearance() == app.AppearanceDark
}

func nativeLook(dark bool) (gfx.Theme, palette) {
	if dark {
		return darkLook()
	}
	return lightLook()
}

// applyLook settles the window's theme and palette and then picks the selection color the
// focus calls for, so every paint and every look change agree on it.
func (a *App) applyLook(choice themeChoice) {
	prevDark := a.colors.Dark
	publication := a.themes.published.Load()
	if publication != nil && publication.PreviewMode != "" {
		choice = themeChoice(publication.PreviewMode)
	}
	dark := prefersDark(choice)
	snapshot := publication.Look(dark)
	if snapshot == nil {
		a.theme, a.colors = nativeLook(dark)
	} else {
		if a.themes.rendered != snapshot {
			base, colors := nativeLook(dark)
			a.themes.base, a.themes.palette = applyThemeSnapshot(base, colors, snapshot)
		}
		a.theme, a.colors = a.themes.base, a.themes.palette
	}
	a.themes.rendered = snapshot
	if a.backdropShown() {
		// The panels and the editor area let the background image through. The theme keeps its
		// opaque surfaces: Viva's popovers, menus and cards paint them over the workbench.
		a.colors.Panel, a.colors.Editor = gfx.Color{}, gfx.Color{}
	}
	a.applySelectionFocus()
	if a.colors.Dark != prevDark {
		a.refreshEditorActionIcons()
	}
}

// applySelectionFocus greys the selection of every list while another window has the
// keyboard and restores it when this one comes back, the way IDEA dims an unfocused tree.
// Viva fills a selected tree row, and the row under the pointer in a menu or a sidebar, with
// the theme's Accent, so Accent takes the same color as Selection: the selected row shows in
// IDEA's selection blue instead of the faint grey Viva defaults to.
func (a *App) applySelectionFocus() {
	selection := a.colors.Selection
	if a.windowInactive {
		selection = a.colors.SelectionIdle
	}
	a.theme.Selection = selection
	a.theme.Accent = selection
}

func lightLook() (gfx.Theme, palette) {
	accent := gfx.RGB24(0x3574F0)
	p := palette{
		Tab: gfx.RGB24(0xE3EBFE), TabBorder: gfx.RGB24(0xA7C5FF), TabIdle: gfx.RGB24(0xE9EAEE), TabIdleBorder: gfx.RGB24(0xD1D3D9),
		Chrome:        gfx.RGB24(0xE8EBEF),
		Panel:         gfx.RGB24(0xFFFFFF),
		Editor:        gfx.RGB24(0xFFFFFF),
		Ground:        gfx.RGB24(0xFFFFFF),
		Line:          gfx.RGB24(0xEBECF0),
		Hover:         gfx.RGB24(0xEBECF0),
		Active:        gfx.RGB24(0xDFE1E5),
		Selection:     gfx.RGB24(0xD5E1FF),
		SelectionIdle: gfx.RGB24(0xE9EAEE),
		Text:          gfx.RGB24(0x1E1F22),
		Subtle:        gfx.RGB24(0x6C707E),
		Accent:        accent,
		Success:       gfx.RGB24(0x208A3C),
		Warning:       gfx.RGB24(0xC27D04),
		Deleted:       gfx.RGB24(0xDB3B4B),

		GitModified:       gfx.RGB24(0x0033B3),
		GitModifiedStaged: gfx.RGB24(0x2652BE),
		GitRenamed:        gfx.RGB24(0x0033B3),
		GitAdded:          gfx.RGB24(0x067D17),
		GitFileDeleted:    gfx.RGB24(0x6C707E),
		GitUntracked:      gfx.RGB24(0xB23247),
		GitIgnored:        gfx.RGB24(0x8C4F00),
		GitConflicted:     gfx.RGB24(0xDE1B2E),
		GutterAdded:       gfx.RGB24(0x7FC784),
		GutterModified:    gfx.RGB24(0x88ADF7),
		GutterDeleted:     gfx.RGB24(0x767A8A),
	}
	theme := gfx.LightTheme()
	theme.Background = p.Editor
	theme.Foreground = p.Text
	theme.Card = p.Panel
	theme.CardForeground = p.Text
	theme.PopoverForeground = p.Text
	theme.MutedForeground = p.Subtle
	theme.Border = gfx.RGB24(0xDFE1E5)
	theme.Hover = p.Hover
	theme.Input = gfx.RGB24(0xC9CCD6)
	theme.Primary = accent
	theme.PrimaryForeground = gfx.RGB24(0xFFFFFF)
	theme.Selection = p.Selection
	theme.Accent = p.Selection
	theme.Ring = accent
	theme.Success = p.Success
	theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	theme.Metrics.FontSizeS = 12
	theme.Transition.Duration = 0
	theme.Tooltip = uistyle.Tooltip(false)
	return theme, p
}

func darkLook() (gfx.Theme, palette) {
	accent := gfx.RGB24(0x3574F0)
	p := palette{
		Tab: gfx.RGB24(0x233558), TabBorder: gfx.RGB24(0x2E4D89), TabIdle: gfx.RGB24(0x26282C), TabIdleBorder: gfx.RGB24(0x40434A),
		Chrome:        gfx.RGB24(0x28292C),
		Panel:         gfx.RGB24(0x191A1C),
		Editor:        gfx.RGB24(0x191A1C),
		Ground:        gfx.RGB24(0x191A1C),
		Line:          gfx.RGB24(0x2E3036),
		Hover:         gfx.RGB24(0x393B40),
		Active:        gfx.RGB24(0x43454A),
		Selection:     gfx.RGB24(0x2E436E),
		SelectionIdle: gfx.RGB24(0x33353B),
		Text:          gfx.RGB24(0xDFE1E5),
		Subtle:        gfx.RGB24(0x868A91),
		Accent:        gfx.RGB24(0x548AF7),
		Success:       gfx.RGB24(0x5FB865),
		Warning:       gfx.RGB24(0xE0A33B),
		Deleted:       gfx.RGB24(0xDB5C5C),
		Dark:          true,

		GitModified:       gfx.RGB24(0x70AEFF),
		GitModifiedStaged: gfx.RGB24(0x85BAFF),
		GitRenamed:        gfx.RGB24(0x70AEFF),
		GitAdded:          gfx.RGB24(0x73BD79),
		GitFileDeleted:    gfx.RGB24(0x6F737A),
		GitUntracked:      gfx.RGB24(0xE88F89),
		GitIgnored:        gfx.RGB24(0xD69A6B),
		GitConflicted:     gfx.RGB24(0xDE6A66),
		GutterAdded:       gfx.RGB24(0x549159),
		GutterModified:    gfx.RGB24(0x375FAD),
		GutterDeleted:     gfx.RGB24(0x868A91),
	}
	theme := gfx.DarkTheme()
	theme.Background = p.Editor
	theme.Foreground = p.Text
	theme.Card = p.Panel
	theme.CardForeground = p.Text
	theme.Popover = gfx.RGB24(0x28292C)
	theme.PopoverForeground = p.Text
	theme.MutedForeground = p.Subtle
	theme.Border = gfx.RGB24(0x393B40)
	theme.Hover = p.Hover
	theme.Input = gfx.RGB24(0x4E5157)
	theme.Primary = accent
	theme.PrimaryForeground = gfx.RGB24(0xFFFFFF)
	theme.Selection = p.Selection
	theme.Accent = p.Selection
	theme.Ring = p.Accent
	theme.Success = p.Success
	theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	theme.Metrics.FontSizeS = 12
	theme.Transition.Duration = 0
	theme.Tooltip = uistyle.Tooltip(true)
	return theme, p
}

// gitStatusColor is the IDEA-aligned color of a changed file's name. staged picks the
// index side of the change, so a staged modification shows the paler blue instead of
// the worktree blue. Unknown letters keep the ordinary text color.
func (p palette) gitStatusColor(side byte, staged bool) gfx.Color {
	switch side {
	case 'A', 'C':
		return p.GitAdded
	case 'D':
		return p.GitFileDeleted
	case 'R':
		return p.GitRenamed
	case 'M':
		if staged {
			return p.GitModifiedStaged
		}
		return p.GitModified
	case 'T':
		return p.GitModified
	}
	return p.Text
}

// treeStatusColor is the color of a project-tree row whose VCS letter is letter. A
// conflict keeps the red the change list uses, an untracked path keeps the warm red of
// IDEA, an ignored path keeps the yellow of IDEA, and every other letter shares the
// change-list colors.
func (p palette) treeStatusColor(letter string) gfx.Color {
	switch letter {
	case "":
		return p.Text
	case "?":
		return p.GitUntracked
	case "!":
		return p.GitConflicted
	case "I":
		return p.GitIgnored
	}
	return p.gitStatusColor(letter[0], false)
}

// nativeAppearance is the appearance the system parts of the window (traffic lights,
// file dialogs) are pinned to for a theme choice.
func nativeAppearance(choice themeChoice) app.Appearance {
	switch choice {
	case themeLight:
		return app.AppearanceLight
	case themeDark:
		return app.AppearanceDark
	}
	return app.AppearanceUnknown
}
