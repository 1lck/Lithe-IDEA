package agentchat

import (
	"sort"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	agentSidebarDiffMaxHeight = 240
	agentSidebarDiffMaxShare  = 34
	agentSidebarDiffRowHeight = 24
)

// agentSidebarDiff declares the files the session changed, under the sidebar chat, once the
// agent's work has come to rest (agentSidebarDiffSettled). It is the chat column's last child,
// so the transcript and the composer above it keep their place and identity whether it shows
// or not, and its viewport is capped even when every file is expanded. While the agent works
// it declares nothing and gathers the files again when the work is done.
func (a *Chat) agentSidebarDiff(p *Project, conversation *Conversation) {
	s := conversation.sidebarDiff
	if !agentSidebarDiffSettled(conversation) {
		if s != nil {
			s.stale = true
		}
		return
	}
	t := conversation.transcript
	if s == nil {
		if len(t.Files.Session) == 0 && !agentTranscriptHasEdits(t.Entries) {
			return
		}
		s = &agentSidebarDiffState{}
		conversation.sidebarDiff = s
	}
	s.updateFiles(p, conversation)
	if len(s.files) == 0 {
		return
	}
	a.layoutAgentSidebarDiff(p, conversation, s)
	lang := a.language()
	label := i18n.Shared(lang, "desktop.agents.sidebarDiff.title")
	tokens := a.agentTokens()
	ui.Part("sidebar-diff")
	ui.Column().FillWidth().MinHeight(0).Shrink(1).MaxHeight(agentSidebarDiffMaxHeight).
		MaxHeightPercent(agentSidebarDiffMaxShare).Background(tokens.elevated).Clip().Children(func() {
		ui.Part("title")
		ui.Row().FillWidth().Height(agentSidebarDiffRowHeight).Shrink(0).PadX(12).Items(ui.Center).
			Background(tokens.surface).Children(func() {
			ui.Text(label).FontSize(11.5).Weight(gfx.WeightSemibold).Color(tokens.textSecondary).Ellipsis().Shrink(1).MinWidth(0)
			if changes, ok := a.host.(interface{ ShowWorkspaceChanges() }); ok && p != nil && !p.Remote {
				ui.Spacer()
				ui.Part("workspace-changes")
				if a.agentActionButton(i18n.Shared(lang, "desktop.git.showChanges"), icons.GitCompare, false, "", false) {
					ui.After(changes.ShowWorkspaceChanges)
				}
			}
		})
		if t.Missed || t.Dropped > 0 {
			ui.Part("partial")
			ui.Row().FillWidth().Shrink(0).PadSides(4, 12, 4, 12).Children(func() {
				ui.Wrap(i18n.Shared(lang, "desktop.agents.sidebarDiff.partial")).FontSize(11).Color(a.colors.Subtle)
			})
		}
		ui.Part("files")
		ui.List(&s.list, s.rows, func(row ui.ListRow) {
			file, edit, body := s.rowAt(row.Index)
			row.Element.FillWidth().Height(agentSidebarDiffRowHeight).Clip().Items(ui.Center).Children(func() {
				switch {
				case edit == nil:
					a.agentSidebarDiffFileRow(p, conversation, s, file)
				case body < 0:
					a.agentSidebarDiffEditRow(file, edit)
				default:
					a.agentSidebarDiffBodyRow(edit, body)
				}
			})
		}).FillWidth().Height(float32(s.rows) * agentSidebarDiffRowHeight).Grow(1).Shrink(1).MinHeight(0).
			Label(label).Scrollbars()
	})
}

// agentSidebarDiffFileRow is a file's header: a toggle showing its edits, with what they add and
// delete together once every one is compared, and a button opening the file.
func (a *Chat) agentSidebarDiffFileRow(p *Project, conversation *Conversation, s *agentSidebarDiffState, file *agentSidebarDiffFile) {
	lang := a.language()
	for j := range file.edits {
		edit := &file.edits[j]
		if d := a.ensureAgentEntryDiff(p, conversation, conversation.transcript.Entries[edit.entry]); edit.diff != d {
			edit.diff = d
			if file.open {
				s.dirty = true
			}
		}
	}
	added, deleted, counted := agentSidebarDiffTotals(file)
	ui.Row().FillWidth().Items(ui.Center).PadSides(0, 9, 0, 5).Gap(2).Children(func() {
		content := func() {
			if len(file.edits) > 0 {
				a.agentChevron(file.open, 12)
			}
			ui.Text(file.shown).FontSize(11.5).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			if counted {
				a.agentDiffCounts(added, deleted)
			}
		}
		if len(file.edits) == 0 {
			ui.Row().PadSides(0, 7, 0, 25).Grow(1).Shrink(1).MinWidth(0).Children(content)
		} else {
			ui.Part("toggle")
			toggle := a.agentRowHead(file.shown).Grow(1).Tooltip(file.shown)
			toggle.Children(content)
			if toggle.Clicked() {
				ui.After(func() {
					file.open = !file.open
					s.dirty = true
				})
			}
		}
		ui.Part("open")
		if a.agentActionButton(i18n.Shared(lang, "desktop.agents.diff.openFile"), icons.ArrowUpRight, false, "", p.Remote || !within(p.Root, file.path)) {
			ui.After(func() { a.openAgentFile(p, file.path, 0) })
		}
	})
}

// agentSidebarDiffEditRow numbers one of a file's several edits, in the order the agent made
// them, with what that edit added and deleted.
func (a *Chat) agentSidebarDiffEditRow(file *agentSidebarDiffFile, edit *agentSidebarDiffEdit) {
	tokens := a.agentTokens()
	index := 1
	for j := range file.edits {
		if &file.edits[j] == edit {
			index = j + 1
			break
		}
	}
	text := i18n.SharedFormat(a.language(), "desktop.agents.sidebarDiff.edit",
		map[string]string{"index": strconv.Itoa(index), "count": strconv.Itoa(len(file.edits))})
	ui.Row().FillWidth().Items(ui.Center).PadSides(0, 12, 0, 26).Gap(6).Children(func() {
		ui.Text(text).FontSize(11).Weight(gfx.WeightMedium).Color(tokens.textSecondary).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if d := edit.diff; d != nil && d.ready {
			a.agentDiffCounts(d.file.Additions, d.file.Deletions)
		}
	})
}

// agentSidebarDiffBodyRow is a row of an edit's lines: a hunk's header or one of its lines, or
// the one row saying the comparison is loading, failed or found no text changes.
func (a *Chat) agentSidebarDiffBodyRow(edit *agentSidebarDiffEdit, row int) {
	tokens := a.agentTokens()
	if len(edit.hunks) == 0 {
		lang := a.language()
		text := i18n.Shared(lang, "desktop.agents.sidebarDiff.unavailable")
		if d := edit.diff; d == nil || (!d.ready && !d.failed) {
			text = i18n.Shared(lang, "desktop.agents.diff.loading")
		} else if d.ready {
			text = i18n.Shared(lang, "desktop.agents.sidebarDiff.noTextChanges")
		}
		ui.Row().FillWidth().PadX(12).Children(func() {
			ui.Text(text).FontSize(11).Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
		})
		return
	}
	h := edit.hunks[sort.Search(len(edit.hunks), func(i int) bool { return edit.hunks[i].row > row })-1]
	if row == h.row {
		ui.Row().Fill().PadX(12).Background(tokens.diffHunkBg).Items(ui.Center).Children(func() {
			ui.Text(h.label).FontSize(10.5).Mono().Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
		})
		return
	}
	line := edit.diff.file.Lines[h.start+row-h.row-1]
	style := gfx.TextStyle{Size: agentDiffLineSize, Mono: true}
	a.agentDiffUnifiedLine(line, ui.Canvas().TextWidthStyle("00000", style)+12, ui.Canvas().TextWidthStyle("+", style)+4)
}
