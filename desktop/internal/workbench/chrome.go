package workbench

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/encodingname"
	"github.com/1lck/Lithe-IDEA/desktop/internal/gitmetadata"
)

// gearMenuWidth is the minimum width of the settings button's menu, which holds five short items
// and their shortcuts; gearMenuMaxWidth lets longer plugin-contributed menu titles read without
// clipping when plugins add entries.
const (
	gearMenuWidth    = 224
	gearMenuMaxWidth = 320
)

// hiddenListWidth is the width of the list of hidden stripe buttons, which holds a tool
// window's name and its shortcut.
const hiddenListWidth = 240

const (
	// chromeIconButton is the side of a title bar icon button and the height of the
	// other title bar controls. It is even and fits its bar with a whole pixel above and
	// below, so nothing is laid out on a half pixel.
	chromeIconButton = 28
	chromeIconSize   = 16
	// A tool stripe button is laid out as in IntelliJ's New UI: a chromeToolButton square
	// highlight around a chromeToolIcon icon, chromeToolInset from the stripe's sides, and
	// chromeToolGap between two buttons, so a button follows every 40 points. The sizes are
	// even and the inset whole, so the icon too stands on whole pixels.
	chromeToolButton = 30
	chromeToolIcon   = 20
	chromeToolInset  = (stripeWidth - chromeToolButton) / 2
	chromeToolGap    = 10
	// chromeMarkSize is the size of a chevron or a status glyph.
	chromeMarkSize = 12
	chromeGap      = 4
	chromeEdge     = 8
	// chromeLineHeight is the height of a line of text in the chrome. The default is
	// the font size plus seven, which is odd for the 13 point body text, and an odd
	// line in an even button would sit on a half pixel.
	chromeLineHeight = 16
	chromeStatusItem = 20
	// chromeStatusPad is the space on each side of a status bar item's reading, inside its
	// hover highlight, and chromeStatusGap the space between two items' highlights. The
	// readings sit close, as IntelliJ's do: two of them are 2*chromeStatusPad apart.
	chromeStatusPad = 6
	chromeStatusGap = 0
	// chromeProjectMax and chromeRemoteNameMax cap the project and host labels in the title bar.
	chromeProjectMax    = 240
	chromeRemoteNameMax = 160
	// chromeDot is the status mark of the language server.
	chromeDot = 8
	// chromeAvatarTitle is the side of the project's badge in the title bar, and
	// chromeTitleGap the space between that badge, the name and the chevron, a little wider
	// than the space between the bar's controls.
	chromeAvatarTitle = 20
	chromeTitleGap    = 6

	// The project menu is chromeMenuWidth wide, hangs chromeMenuOffset under its button and is
	// at most chromeMenuMaxHeight tall: a longer list scrolls inside it. It lists at most
	// chromeMenuRecents recent projects besides the open one.
	chromeMenuWidth     = 320
	chromeMenuMaxHeight = 520
	chromeMenuOffset    = 4
	chromeMenuRecents   = 10
	// chromeMenuAvatar is the side of a project's badge in the menu, chromeMenuProject the
	// least height of a project's row and chromeMenuRowPad the room above and below its
	// text. A row with a branch line is taller than the least.
	chromeMenuAvatar  = 28
	chromeMenuProject = 46
	chromeMenuRowPad  = 6
	// chromeMenuTitle is the height of the line that names a section of the menu, and
	// chromeMenuClosing the side of the button that closes the open project.
	chromeMenuTitle   = 24
	chromeMenuClosing = 20
	// chromeMenuGap is the space between the parts of a row, and chromeMenuItems the space
	// between the rows.
	chromeMenuGap   = 8
	chromeMenuItems = 2
	// The project menu's padding and the height of its actions. The height matches the
	// branch popup's rows, so one dropdown row reads the same wherever it is opened.
	chromeMenuPadding = 6
	chromeMenuRow     = 24

	// chromeDragDim is the opacity the source of a drag keeps while its ghost follows
	// the pointer.
	chromeDragDim = 0.4
)

// titleState is what the title bar remembers between frames. The zero value is a title
// bar with its menus closed.
type titleState struct {
	// projectOpen says the project menu is open.
	projectOpen bool
	// gearOpen says the settings button's menu is open.
	gearOpen bool
	// runConfigOpen says the run configuration menu is open (title_run.go).
	runConfigOpen bool
	// menuOpen says the compact menu of the title bar is open (compact_menu.go).
	menuOpen bool
	// branches is the branch of each recent project the project menu has read, by path. The
	// empty string stands for a folder that is not a repository or whose metadata could not be
	// read. The map is allocated when the first answer arrives, and is dropped with the rest
	// of the state when the project closes.
	branches map[string]string
	// reading holds the paths whose branch is being read, so a menu opened again while an
	// answer is on its way does not ask a second time.
	reading map[string]bool
}

// chromeStatusText is the reading a status item shows, empty for the items that are only
// a glyph. The drag shows the same words on the ghost of the item.
func (a *App) chromeStatusText(i int) string {
	switch a.chrome.catalog[i].id {
	case itemCaret:
		if a.project != nil {
			if doc := a.project.selectedDocument(a.project.docs.group); doc != nil {
				line, column := doc.view.CaretUTF16()
				return fmt.Sprintf("%d:%d", line+1, column+1)
			}
		}
		return "1:1"
	case itemEncoding:
		if a.project != nil {
			if doc := a.project.selectedDocument(a.project.docs.group); doc != nil {
				return encodingname.DisplayName(doc.encodingID())
			}
		}
		return encodingname.DisplayName("utf-8")
	case itemIndent:
		if doc := a.selectedEditorDocument(); doc != nil {
			size, spaces := doc.view.IndentSettings()
			if spaces {
				return a.text.Status.IndentSpaces(size)
			}
			return a.text.Status.IndentTab(size)
		}
		return ""
	case itemEOL:
		if doc := a.selectedEditorDocument(); doc != nil {
			if doc.view.LineEnding() == "crlf" {
				return a.text.Status.LineEndingCRLF
			}
			return a.text.Status.LineEndingLF
		}
		return ""
	case itemVim:
		return a.vimStatusText()
	case itemLSP:
		// The count replaces the "not started" text only while a server has reported
		// something: an empty count would read as a problem of its own.
		if text := a.lspStatusText(); text != "" {
			return text
		}
		return a.text.Status.LSPNotStarted
	case itemMemory:
		if memoryShowsIcon() {
			return a.memoryTooltip()
		}
		return a.memoryStatusText()
	case itemFPS:
		// A bare number: the status bar has no room for a unit, which the tooltip names.
		return strconv.Itoa(a.sessions.frameRate())
	case itemChanges:
		if a.project != nil {
			if count := a.project.changedFiles(); count > 0 {
				return a.text.Status.Changes(count)
			}
		}
		return a.text.Status.NoChanges
	}
	return ""
}

// selectedEditorDocument is the document the editor shows, or nil when no file is open.
func (a *App) selectedEditorDocument() *document {
	if a.project == nil {
		return nil
	}
	return a.project.selectedDocument(a.project.docs.group)
}

// openProjectMenu opens the project menu and asks for the branch of each recent project it
// lists. The branches are read again on every opening, because a project's branch changes
// while the menu is shut; the ones read before are shown until the new answer arrives.
func (a *App) openProjectMenu() {
	a.closeRemoteHostMenu()
	a.title.projectOpen = true
	a.title.runConfigOpen = false
	a.closeBranches()
	var buf [chromeMenuRecents]int
	for _, i := range a.menuRecents(&buf) {
		// A folder that is gone has no branch to read, and the menu shows it faded.
		if entry := a.recent[i]; entry.Remote == nil && !a.missing[entry.Path] {
			a.loadMenuBranch(entry.Path)
		}
	}
}

// loadMenuBranch reads the branch of the project at path in the background and keeps it
// in the title state for the menu to show. A path whose answer is still on its way is not
// asked for again.
func (a *App) loadMenuBranch(path string) {
	if a.title.reading[path] {
		return
	}
	if a.title.reading == nil {
		a.title.reading = make(map[string]bool, chromeMenuRecents)
	}
	a.title.reading[path] = true
	kernel := a.kernel
	// The read belongs to the open project, so an answer that arrives after the project was
	// closed or replaced is dropped with the state it would have been written to.
	a.background(a.project, kernelCallTimeout, func(ctx context.Context) func(*App) {
		// The menu needs only checkout metadata, never a full status scan.
		// Bounded native IO and Core's shared HEAD/gitdir parsers are also used
		// by the welcome page, including linked worktrees and detached HEAD.
		branch, err := gitmetadata.ReadBranch(ctx, kernel, path)
		// Capture ctx.Err() before returning: background defers cancel() as soon as this
		// goroutine queues the UI callback, so ctx is always canceled by the time apply runs.
		ctxErr := ctx.Err()
		return func(a *App) {
			delete(a.title.reading, path)
			if ctxErr != nil {
				if errors.Is(ctxErr, context.DeadlineExceeded) {
					a.backgroundFailed("workspace_recent_branch", ctxErr)
				}
				return
			}
			if err != nil {
				a.backgroundFailed("workspace_recent_branch", documentLogError(err))
				branch = ""
			}
			if a.title.branches == nil {
				a.title.branches = make(map[string]string, chromeMenuRecents)
			}
			a.title.branches[path] = branch
		}
	})
}

// menuRecents returns the indexes into a.recent of the projects the menu lists under the
// recent ones: every recent project not open in a tab of this window, at most
// chromeMenuRecents of them. Open tabs belong to Current Workspace; recents remain for
// switching between windows and reopening closed projects. The result lives in buf, so a
// frame allocates nothing for it.
func (a *App) menuRecents(buf *[chromeMenuRecents]int) []int {
	n := 0
	for i := range a.recent {
		if n == len(buf) {
			break
		}
		if !a.recentProjectIsOpen(a.recent[i]) {
			buf[n] = i
			n++
		}
	}
	return buf[:n]
}
