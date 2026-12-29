package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// pasteBody is the server dialog's view of a pasted configuration: the text, then what Core could
// not read of it and the servers it read when there are several, each with the name it goes into
// the library under, and the agents they also go into.
func (w *window) pasteBody() {
	p := &w.pal
	d := &w.model.library.server
	ui.Column().FillWidth().Gap(12).Children(func() {
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.pasteLabel")
		w.field(label, func() {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.pasteHelp")).FontSize(11.5).Color(p.muted).LineHeight(17).FillWidth()
			ui.Part("text")
			ui.TextArea(&d.pasted, label, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.pastePlaceholder")).
				Disabled(d.reading).FillWidth().Height(150).FontSize(12)
		})
		if d.failure != "" {
			ui.Part("failure")
			w.errorBanner(d.failure, w.model.readPasted)
		}
		if len(d.problems) > 0 {
			ui.Part("problems")
			ui.Column().FillWidth().Gap(4).Children(func() {
				for i, problem := range d.problems {
					ui.KeyInt(i)
					ui.Row().FillWidth().Gap(6).Items(ui.Start).Children(func() {
						ui.Icon(icons.CircleAlert).Size(13, 13).Color(p.amber).Shrink(0)
						ui.Wrap(w.parseProblemText(problem)).FontSize(12).Color(p.fg2).Grow(1).Shrink(1).MinWidth(0)
					})
				}
			})
		}
		if len(d.found) > 0 {
			ui.Part("found")
			w.pastedList()
			ui.Part("give")
			w.giveField()
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valuesNote")).FontSize(11.5).Color(p.faint).LineHeight(17).FillWidth()
		}
		if d.problem != "" {
			ui.Wrap(w.problemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
		}
	})
}

// pastedList lists the servers Core read from the pasted text, each with a checkbox that adds it,
// the name it goes into the library under, how it runs and why it cannot be added as named.
func (w *window) pastedList() {
	p := &w.pal
	l := &w.model.library
	d := &l.server
	ui.Column().FillWidth().Gap(6).Children(func() {
		title := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.pastedFound", map[string]string{"count": strconv.Itoa(len(d.found))})
		ui.Text(title).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2)
		for i := range d.found {
			row := &d.found[i]
			at := i
			ui.KeyInt(i)
			ui.Column().FillWidth().Gap(4).PadSides(8, 10, 8, 10).Radius(8).Border(1, p.line).Background(p.card).Children(func() {
				ui.Part("head")
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					on := row.pick
					name := strings.TrimSpace(row.name)
					ui.Part("pick")
					box := ui.Checkbox(&on, "").Label(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.pick.row", map[string]string{"name": name}))
					if box.Changed() {
						want := on
						ui.After(func() { d.found[at].pick = want })
					}
					ui.Icon(serverIcon(row.server.Transport)).Size(14, 14).Color(p.muted).Shrink(0)
					nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.name")
					ui.Part("name")
					ui.TextField(&row.name, nameLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.namePlaceholder")).
						Width(190).Shrink(0).Mono()
					ui.Part("tags")
					w.pastedTags(row.server)
				})
				line := w.serverLine(row.server.Transport, row.server.Command, row.server.Args, row.server.URL)
				ui.Text(line).Mono().FontSize(11.5).Color(p.muted).Ellipsis().FillWidth().Shrink(1).MinWidth(0).Hit(ui.ID(), line).Tooltip(line)
				// A server that starts unchecked says why, quietly; a checked one that cannot go in as
				// named says so in red.
				if problem := l.pastedProblem(at); problem != "" {
					ink := p.faint
					if row.pick {
						ink = p.red
					}
					ui.Wrap(w.problemText(problem)).FontSize(11.5).Color(ink).FillWidth()
				}
			})
		}
	})
}

// pastedTags count a listed server's variables or headers; their names are in the tooltip, never
// their values.
func (w *window) pastedTags(server agents.LibraryServer) {
	ui.Row().Gap(4).Items(ui.Center).Children(func() {
		if names := variableNames(server.Environment); len(names) > 0 {
			text := plural(len(names), i18n.Shared(w.lang, "desktop.aiWindow.library.servers.envCountOne"),
				i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.envCount", map[string]string{"count": strconv.Itoa(len(names))}))
			ui.Part("env")
			w.tipTag(text, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.env", map[string]string{"names": strings.Join(names, ", ")}), tagFaint)
		}
		if names := variableNames(server.Headers); len(names) > 0 {
			text := plural(len(names), i18n.Shared(w.lang, "desktop.aiWindow.library.servers.headersCountOne"),
				i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.headersCount", map[string]string{"count": strconv.Itoa(len(names))}))
			ui.Part("headers")
			w.tipTag(text, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.headers", map[string]string{"names": strings.Join(names, ", ")}), tagFaint)
		}
	})
}

// variableNames are the names of variables, in their order.
func variableNames(variables []agents.ServerVariable) []string {
	names := make([]string, 0, len(variables))
	for _, variable := range variables {
		names = append(names, variable.Name)
	}
	return names
}

// parseProblemText says in words what Core could not read of a pasted text, and where.
func (w *window) parseProblemText(problem agents.ParseProblem) string {
	path := problem.Path
	if path == "" {
		path = i18n.Shared(w.lang, "desktop.aiWindow.library.paste.root")
	}
	switch problem.Reason {
	case "syntax":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.paste.syntax", map[string]string{"line": strconv.Itoa(problem.Line), "column": strconv.Itoa(problem.Column)})
	case "end":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.paste.end", map[string]string{"line": strconv.Itoa(problem.Line), "column": strconv.Itoa(problem.Column)})
	case "noServers":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.paste.noServers")
	case "tooMany":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.paste.tooMany")
	case "noCommandOrUrl":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.paste.noCommandOrUrl", map[string]string{"path": path})
	case "invalidName":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.paste.invalidName", map[string]string{"path": path})
	case "duplicateName":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.paste.duplicateName", map[string]string{"path": path})
	case "invalidField":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.paste.invalidField", map[string]string{"path": path, "field": problem.Field})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.paste.other", map[string]string{"path": path})
}
