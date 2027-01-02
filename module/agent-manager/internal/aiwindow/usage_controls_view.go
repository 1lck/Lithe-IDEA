package aiwindow

import (
	"slices"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/datepicker"
	"github.com/vivaui/viva/ui/inputnumber"
	"github.com/vivaui/viva/ui/timepicker"
)

const (
	// menuWidth is the width of the menus the filter buttons open.
	menuWidth = 240
	// menuListHeight is the tallest the list of a menu grows before it scrolls.
	menuListHeight = 260
	// dateFieldWidth and timeFieldWidth are the width of a date field and of a time field of the
	// custom range, and hoursFieldWidth of the field of the last hours.
	dateFieldWidth, timeFieldWidth, hoursFieldWidth = 132, 92, 104
	// filterSearchMin and filterSearchMax bound the width of the search field of the filters.
	filterSearchMin, filterSearchMax = 160, 380
)

// usageMenu is the menu of the window that is open: the Usage page's filters, the Library page's
// agent filter, or the Providers page's choice of a provider or a profile. Only one is open at a
// time.
type usageMenu uint8

const (
	menuNone usageMenu = iota
	menuAgents
	menuModels
	menuProviders
	menuPurposes
	menuInterval
	menuLibraryAgent
	menuCurrency
)

// usageControls is what the controls of the Usage page keep between two paints: the menu that is
// open and the date and time fields of the custom range.
type usageControls struct {
	menu usageMenu
	// from and to are the date fields, fromTime and toTime the time fields. They edit start, end,
	// startAt and endAt, which follow the model's range until the user picks one: seen is the range
	// they were last made equal to.
	from, to         *datepicker.DatePicker
	fromTime, toTime *timepicker.TimePicker
	start, end       time.Time
	startAt, endAt   timepicker.Value
	seen             dateRange
	// hours is the field of the last hours and hoursValue what it edits, which follows the model's
	// hours until the user commits one: seenHours is the hours it was last made equal to.
	hours      *inputnumber.InputNumber
	hoursValue float64
	seenHours  int
	// language is the language the fields' words were set for, once labeled.
	language i18n.Language
	labeled  bool
}

// usagePeriodOrder is the periods in the order the header lists them.
var usagePeriodOrder = []usagePeriod{periodToday, period24h, period7d, period30d, periodAll, periodHours, periodCustom}

// periodLabel is the name of a period on the header's choice.
func (w *window) periodLabel(period usagePeriod) string {
	switch period {
	case periodToday:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.periodToday")
	case period24h:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.period24h")
	case period7d:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.period7d")
	case period30d:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.period30d")
	case periodAll:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.periodAll")
	case periodHours:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.periodHours")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.periodCustom")
}

// usageHead is the row of the tabs and the periods, and under them the stretch of a custom period or
// of the last hours.
func (w *window) usageHead() {
	u := &w.model.usage
	ui.Row().FillWidth().Height(34).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		tabs := []segment{
			{label: w.usageTabName(usageOverview)},
			{label: w.usageTabName(usageRequests)},
			{label: w.usageTabName(usageSessions)},
		}
		ui.Part("tabs")
		if i, ok := w.segmented(tabs, int(u.tab)); ok {
			ui.After(func() { w.model.showUsageTab(usageTab(i)) })
		}
		ui.Spacer()
		periods := make([]segment, len(usagePeriodOrder))
		chosen := 0
		for i, period := range usagePeriodOrder {
			periods[i] = segment{label: w.periodLabel(period)}
			if period == u.period {
				chosen = i
			}
		}
		ui.Part("period")
		if i, ok := w.segmented(periods, chosen); ok {
			ui.After(func() { w.model.setPeriod(usagePeriodOrder[i]) })
		}
	})
	switch u.period {
	case periodCustom:
		ui.Part("range")
		w.rangeRow()
	case periodHours:
		ui.Part("hours")
		w.hoursRow()
	}
}

// minuteValue is a minute of the day as the time field holds it.
func minuteValue(minute int) timepicker.Value {
	return timepicker.Value{Hour: minute / 60, Minute: minute % 60, Valid: true}
}

// minuteOf is the minute of the day a time field holds, and whether it holds one.
func minuteOf(v timepicker.Value) (int, bool) {
	return v.Hour*60 + v.Minute, v.Valid
}

// rangeRow is the date and time fields of the custom period. A day or a time picked in any of them
// sums the stretch from the first to the last.
func (w *window) rangeRow() {
	u := &w.model.usage
	ctl := &w.controls
	if ctl.from == nil {
		today := func() time.Time { return civilDate(w.model.now()) }
		ctl.from = datepicker.New().Clock(today)
		ctl.to = datepicker.New().Clock(today)
		ctl.fromTime = timepicker.New()
		ctl.toTime = timepicker.New()
	}
	if !ctl.labeled || ctl.language != w.lang {
		labels := w.calendarLabels()
		placeholder := i18n.Shared(w.lang, "desktop.aiWindow.usage.datePlaceholder")
		ctl.from.Labels(labels).Placeholder(placeholder)
		ctl.to.Labels(labels).Placeholder(placeholder)
		hours, minutes := i18n.Shared(w.lang, "desktop.aiWindow.usage.timeHours"), i18n.Shared(w.lang, "desktop.aiWindow.usage.timeMinutes")
		timeHint := i18n.Shared(w.lang, "desktop.aiWindow.usage.timePlaceholder")
		ctl.fromTime.Units(hours, minutes, minutes).Placeholder(timeHint)
		ctl.toTime.Units(hours, minutes, minutes).Placeholder(timeHint)
		ctl.language, ctl.labeled = w.lang, true
	}
	// The fields edit their own copy of the range, so a pick is not overwritten before it is read;
	// the copy follows the model again as soon as the model's range is not the one it was made from.
	if !ctl.seen.equal(u.custom) {
		ctl.start, ctl.end, ctl.seen = u.custom.from, u.custom.to, u.custom
		ctl.startAt, ctl.endAt = minuteValue(u.custom.fromMin), minuteValue(u.custom.toMin)
	}
	today := civilDate(w.model.now())
	ctl.from.Max(today)
	ctl.to.Max(today)
	p := &w.pal
	from, to := i18n.Shared(w.lang, "desktop.aiWindow.usage.rangeFrom"), i18n.Shared(w.lang, "desktop.aiWindow.usage.rangeTo")
	ui.Row().FillWidth().Height(30).Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		ui.Spacer()
		ui.Text(from).FontSize(12).Color(p.muted)
		ui.Part("from")
		ctl.from.View(from, &ctl.start).Width(dateFieldWidth)
		ui.Part("fromTime")
		ctl.fromTime.View(from, &ctl.startAt).Width(timeFieldWidth)
		ui.Text(to).FontSize(12).Color(p.muted).PadSides(0, 0, 0, 4)
		ui.Part("to")
		ctl.to.View(to, &ctl.end).Width(dateFieldWidth)
		ui.Part("toTime")
		ctl.toTime.View(to, &ctl.endAt).Width(timeFieldWidth)
	})
	fromMin, fromOK := minuteOf(ctl.startAt)
	toMin, toOK := minuteOf(ctl.endAt)
	if !fromOK {
		fromMin = ctl.seen.fromMin
	}
	if !toOK {
		toMin = ctl.seen.toMin
	}
	edited := dateRange{from: ctl.start, to: ctl.end, fromMin: fromMin, toMin: toMin}
	if !edited.equal(ctl.seen) {
		ui.After(func() {
			// Whatever the model makes of the range, the fields follow it on the next paint.
			ctl.seen = dateRange{}
			w.model.setCustomWindow(edited.from, edited.to, edited.fromMin, edited.toMin)
		})
	}
}

// hoursRow is the field of the last hours: how many hours back the period reaches.
func (w *window) hoursRow() {
	u := &w.model.usage
	ctl := &w.controls
	if ctl.hours == nil {
		ctl.hours = inputnumber.New().Min(minHours).Max(maxHours).Step(1).Precision(0)
		ctl.seenHours = 0
	}
	if ctl.seenHours != u.hours {
		ctl.hoursValue, ctl.seenHours = float64(u.hours), u.hours
	}
	p := &w.pal
	label := i18n.Shared(w.lang, "desktop.aiWindow.usage.hoursBack")
	ui.Row().FillWidth().Height(30).Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		ui.Spacer()
		ui.Text(label).FontSize(12).Color(p.muted)
		ui.Part("n")
		ctl.hours.View(label, &ctl.hoursValue).Width(hoursFieldWidth)
	})
	if ctl.hours.Changed() {
		if hours := int(ctl.hoursValue); hours != u.hours {
			ctl.seenHours = 0
			w.model.setHours(hours)
			if canvas := ui.Canvas(); canvas != nil {
				canvas.RequestFrame()
			}
		}
	}
}

// calendarLabels are the words of the date fields' months in the window's language. Each is its
// own call so the check of the texts can see every key.
func (w *window) calendarLabels() datepicker.Labels {
	return datepicker.Labels{
		Months: [12]string{
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month1"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month2"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month3"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month4"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month5"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month6"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month7"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month8"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month9"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month10"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month11"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.month12"),
		},
		Weekdays: [7]string{
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday0"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday1"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday2"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday3"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday4"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday5"),
			i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.weekday6"),
		},
		Previous: i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.previous"),
		Next:     i18n.Shared(w.lang, "desktop.aiWindow.usage.calendar.next"),
	}
}

// dropdownSpec is a button that opens a menu under it.
type dropdownSpec struct {
	which usageMenu
	label string
	// icon leads the label; active tints the button's border, for a filter that is set.
	icon    gfx.Icon
	active  bool
	tooltip string
	// width is the menu's width; end opens it flush with the button's trailing edge.
	width float32
	end   bool
	// opened runs when a click opens the menu.
	opened func()
}

// dropdown declares the button of spec and, while its menu is open, the menu with body. A click
// on the button opens it, or closes it when it is open; a click outside closes it.
func (w *window) dropdown(spec dropdownSpec, body func()) {
	p := &w.pal
	ctl := &w.controls
	border := p.line
	ink := p.fg
	if spec.active {
		border = p.accent
	}
	button := ui.ButtonBase(spec.label).Height(27).Shrink(0).MaxWidth(200).PadX(10).Gap(6).Radius(7).
		Background(p.card).Border(1, border).Items(ui.Center).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing())
	if spec.tooltip != "" {
		button = button.Tooltip(spec.tooltip)
	}
	button.Children(func() {
		if hasIcon(spec.icon) {
			ui.Icon(spec.icon).Size(13, 13).Color(p.ctlFg).Shrink(0)
		}
		weight := float32(0)
		if spec.active {
			weight = gfx.WeightMedium
		}
		ui.Text(spec.label).FontSize(12).Weight(weight).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
		ui.Icon(icons.ChevronDown).Size(12, 12).Color(p.faint).Shrink(0)
	})
	clicked := button.Clicked()
	wasOpen := ctl.menu == spec.which
	if wasOpen {
		open := true
		pop := ui.PopoverSpec{Align: ui.Start, Offset: 4, Width: spec.width, Padding: 4, ConsumeOutsidePress: true}
		if spec.end {
			pop.Align = ui.End
		}
		ui.Popover(button, &open, pop, body)
		if !open {
			ctl.menu = menuNone
		}
	}
	if clicked && !wasOpen {
		ctl.menu = spec.which
		if spec.opened != nil {
			ui.After(spec.opened)
		}
	}
}

// menuRow is a row of a menu: a check while it is chosen, what leads its name, the name and, at the
// end, a note. It reports a click.
func (w *window) menuRow(name string, chosen bool, lead func(), note string) bool {
	p := &w.pal
	row := ui.ButtonBase(name).FillWidth().Height(28).Shrink(0).PadX(8).Gap(8).Radius(6).Items(ui.Center).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing())
	row.Children(func() {
		ui.Part("check")
		ui.Row().Size(14, 14).Shrink(0).Center().Children(func() {
			if chosen {
				ui.Icon(icons.Check).Size(13, 13).Color(p.accent)
			}
		})
		if lead != nil {
			lead()
		}
		weight := float32(0)
		if chosen {
			weight = gfx.WeightMedium
		}
		ui.Text(name).FontSize(12).Weight(weight).Color(p.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if note != "" {
			ui.Text(note).FontSize(11).Color(p.faint).Shrink(0)
		}
	})
	return row.Clicked()
}

// choice is one thing a filter menu offers: what the filter keeps it as, its name, and what leads
// the name.
type choice struct {
	id, label string
	lead      func()
}

// choiceMenu is the body of a filter menu: "All" to drop the filter, and each choice to add to it
// or take from it. status, when it is not empty, says why there are no choices yet.
func (w *window) choiceMenu(choices []choice, chosen []string, status string, toggle func(id string), clear func()) {
	p := &w.pal
	ui.Column().FillWidth().Gap(1).Children(func() {
		ui.Part("all")
		if w.menuRow(i18n.Shared(w.lang, "desktop.aiWindow.usage.menuAll"), len(chosen) == 0, nil, "") {
			ui.After(clear)
		}
		if status != "" {
			ui.Text(status).FontSize(11.5).Color(p.muted).PadSides(6, 8, 6, 8)
			return
		}
		ui.Part("list")
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(menuListHeight).Gap(1).Children(func() {
			for i, item := range choices {
				ui.KeyInt(i)
				if w.menuRow(item.label, slices.Contains(chosen, item.id), item.lead, "") {
					id := item.id
					ui.After(func() { toggle(id) })
				}
			}
		})
	})
}

// filterLabel is a filter button's text: the dimension alone while nothing is chosen, the chosen
// name when there is one, and the dimension with the number chosen otherwise.
func filterLabel(dimension string, chosen []string, show func(string) string) string {
	switch len(chosen) {
	case 0:
		return dimension
	case 1:
		return dimension + ": " + show(chosen[0])
	}
	return dimension + " · " + strconv.Itoa(len(chosen))
}

// withChosen is the names of a menu with the chosen ones that it does not list put first, so a
// filter that names a model gone from the period can still be taken off.
func withChosen(names, chosen []string) []string {
	var extra []string
	for _, name := range chosen {
		if !slices.Contains(names, name) {
			extra = append(extra, name)
		}
	}
	return slices.Concat(extra, names)
}

// filterBar is the two rows over the Overview, the Requests tab and the Sessions tab: the search, the tokens' basis
// and the export of what they sum, and under them the filters of agents, models, providers,
// purposes and outcome, and the stretch a click on a bar narrowed the page to.
func (w *window) filterBar() {
	u := &w.model.usage
	w.model.typedSearch()
	ui.Part("search")
	ui.Row().FillWidth().Height(28).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		w.usageSearch()
		ui.Spacer()
		w.exportStatus()
		ui.Part("modelName")
		w.modelNameControl()
		ui.Part("basis")
		w.basisControl()
		if w.model.opts.SaveFile != nil {
			label := i18n.Shared(w.lang, "desktop.aiWindow.usage.export")
			ui.Part("export")
			if w.textButton(label, icons.Download, buttonAction, u.export.phase == exportRunning) {
				ui.After(w.model.exportCSV)
			}
		}
	})
	ui.Part("filters")
	ui.Row().FillWidth().Height(27).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		ui.Part("agents")
		w.agentsFilter()
		ui.Part("models")
		w.namesFilter(menuModels, i18n.Shared(w.lang, "desktop.aiWindow.usage.filterModel"), u.filter.models,
			func(f *usageFilter, names []string) { f.models = names }, func(name string) string {
				if name == "" {
					return i18n.Shared(w.lang, "desktop.aiWindow.usage.noModel")
				}
				return w.displayModel(name)
			}, u.options.models, nil)
		ui.Part("providers")
		w.namesFilter(menuProviders, i18n.Shared(w.lang, "desktop.aiWindow.usage.filterProvider"), u.filter.providers,
			func(f *usageFilter, names []string) { f.providers = names }, func(name string) string {
				if name == "" {
					return i18n.Shared(w.lang, "desktop.aiWindow.usage.noProvider")
				}
				return name
			}, u.options.providers, w.gatewayMarks)
		ui.Part("purposes")
		w.namesFilter(menuPurposes, i18n.Shared(w.lang, "desktop.aiWindow.usage.filterPurpose"), u.filter.purposes,
			func(f *usageFilter, names []string) { f.purposes = names }, w.purposeName, u.options.purposes, nil)
		outcomes := []segment{
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.filterAll")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.filterSucceeded")},
			{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.filterFailed")},
		}
		ui.Part("outcome")
		if i, ok := w.segmented(outcomes, int(u.filter.outcome)); ok {
			ui.After(func() {
				filter := u.filter
				filter.outcome = outcome(i)
				w.model.setFilter(filter)
			})
		}
		if !u.filter.none() || u.searchText != "" {
			ui.Part("clear")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.clearFilters"), icons.X, buttonGhost, false) {
				ui.After(w.model.clearFilters)
			}
		}
		ui.Part("project")
		w.projectChip()
		ui.Part("focus")
		w.focusChip()
	})
}

// usageSearch is the field that narrows the Overview to the requests that hold every word typed
// in it, with a button that clears it.
func (w *window) usageSearch() {
	// An emptied field shows every request again on the next paint, see typedSearch.
	w.searchBox(&w.model.usage.searchText, searchBoxSpec{
		label: i18n.Shared(w.lang, "desktop.aiWindow.usage.searchPlaceholder"), minWidth: filterSearchMin, maxWidth: filterSearchMax,
	})
}

// agentsFilter is the button and the menu that keep the requests of some agents.
func (w *window) agentsFilter() {
	u := &w.model.usage
	name := func(key string) string { return w.agentName(key) }
	w.dropdown(dropdownSpec{
		which: menuAgents, label: filterLabel(i18n.Shared(w.lang, "desktop.aiWindow.usage.filterAgent"), u.filter.agents, name),
		active: len(u.filter.agents) > 0, width: menuWidth,
	}, func() {
		agents := w.model.agents()
		choices := make([]choice, 0, len(agents))
		for _, agent := range agents {
			key := agent.Key
			choices = append(choices, choice{id: key, label: w.agentName(key), lead: func() { w.agentIcon(key, 14) }})
		}
		w.choiceMenu(choices, u.filter.agents, "", func(id string) {
			filter := u.filter
			filter.agents = toggled(filter.agents, id)
			w.model.setFilter(filter)
		}, func() {
			filter := u.filter
			filter.agents = nil
			w.model.setFilter(filter)
		})
	})
}

// namesFilter is the button and the menu that keep the requests of some models, providers or
// purposes: names the period used, most used first. set puts the names on the filter, and more,
// when it is not nil, adds to the menu under the names.
func (w *window) namesFilter(which usageMenu, dimension string, chosen []string, set func(*usageFilter, []string), show func(string) string, names []string, more func()) {
	u := &w.model.usage
	w.dropdown(dropdownSpec{
		which: which, label: filterLabel(dimension, chosen, show), active: len(chosen) > 0, width: menuWidth,
		opened: w.model.loadOptions,
	}, func() {
		status := ""
		switch {
		case u.options.err != "" && !u.options.loaded:
			status = w.failureText(u.options.err)
		case !u.options.loaded:
			status = i18n.Shared(w.lang, "desktop.aiWindow.usage.menuLoading")
		case len(names) == 0 && len(chosen) == 0:
			status = i18n.Shared(w.lang, "desktop.aiWindow.usage.menuNone")
		}
		all := withChosen(names, chosen)
		choices := make([]choice, 0, len(all))
		for _, name := range all {
			choices = append(choices, choice{id: name, label: show(name)})
		}
		w.choiceMenu(choices, chosen, status, func(id string) {
			filter := u.filter
			set(&filter, toggled(chosen, id))
			w.model.setFilter(filter)
		}, func() {
			filter := u.filter
			set(&filter, nil)
			w.model.setFilter(filter)
		})
		if more != nil {
			more()
		}
	})
}

// gatewayMarks is the part of the providers' menu that marks the gateways: the providers whose
// calls count under the provider the model names before its first "/". It lists the marked ones
// first and then the providers the period used, each with a check while it is marked.
func (w *window) gatewayMarks() {
	p := &w.pal
	u := &w.model.usage
	pricing := &w.model.pricing
	if !pricing.loaded {
		return
	}
	names := slices.Clone(pricing.settings.Gateways)
	for _, name := range u.options.providers {
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return
	}
	ui.Part("gateways")
	ui.Column().FillWidth().Gap(1).Children(func() {
		ui.Row().FillWidth().Height(9).Shrink(0).Items(ui.Center).Children(func() { ui.Row().FillWidth().Height(1).Background(p.line) })
		ui.Row().FillWidth().Height(24).Shrink(0).PadX(8).Gap(4).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.gateways")).FontSize(11).Weight(gfx.WeightMedium).Color(p.muted)
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.gatewaysHelp"))
		})
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(menuListHeight / 2).Gap(1).Children(func() {
			for i, name := range names {
				ui.KeyInt(i)
				if w.menuRow(name, slices.Contains(pricing.settings.Gateways, name), nil, "") {
					ui.After(func() { w.model.markGateway(name, !slices.Contains(pricing.settings.Gateways, name)) })
				}
			}
		})
	})
}

// exportStatus is the line beside the export button: how far the file is, or how it ended.
func (w *window) exportStatus() {
	p := &w.pal
	e := &w.model.usage.export
	var text string
	color := p.muted
	switch e.phase {
	case exportRunning:
		text = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.exportRunning", map[string]string{"rows": count(uint64(e.rows))})
	case exportSaved:
		color = p.green
		text = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.exportSaved", map[string]string{"rows": count(uint64(e.rows))})
		if e.truncated() {
			color = p.amber
			text = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.exportTruncated", map[string]string{
				"rows": count(uint64(e.rows)), "total": count(e.total),
			})
		}
	case exportFailed:
		color = p.red
		text = w.failureText(e.code)
	default:
		return
	}
	ui.Text(text).FontSize(11.5).Color(color).Ellipsis().Shrink(1).MinWidth(0)
}

// intervalName is how often the shown tab reads again by itself, in words.
func (w *window) intervalName(every time.Duration) string {
	switch every {
	case 30 * time.Second:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.interval30s")
	case time.Minute:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.interval1m")
	case 5 * time.Minute:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.interval5m")
	case 15 * time.Minute:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.interval15m")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.intervalOff")
}

// usageHeaderTools are what the Usage page adds to the header: the cost of the period, the menu of
// the currency costs are shown in, the button of the models' prices and the menu of how often the
// page reads again by itself. They sit before the refresh button.
func (w *window) usageHeaderTools() {
	u := &w.model.usage
	p := &w.pal
	if u.tab == usageOverview && u.overview.answered && u.overview.priced {
		ui.Part("cost")
		ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.totalCost")).FontSize(12).Color(p.muted)
			ui.Text(w.money(u.overview.cost)).FontSize(13).Weight(gfx.WeightSemibold).Color(p.green)
		})
	}
	ui.Part("currency")
	w.currencyMenu()
	ui.Part("prices")
	if w.iconButton(icons.Tag, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTitle"), false) {
		ui.After(w.model.openPrices)
	}
	label := i18n.Shared(w.lang, "desktop.aiWindow.usage.intervalLabel")
	if u.refreshEvery > 0 {
		label = w.intervalName(u.refreshEvery)
	}
	ui.Part("interval")
	w.dropdown(dropdownSpec{
		which: menuInterval, label: label, icon: icons.Clock, active: u.refreshEvery > 0, end: true, width: 168,
		tooltip: i18n.Shared(w.lang, "desktop.aiWindow.usage.intervalTip"),
	}, func() {
		ui.Column().FillWidth().Gap(1).Children(func() {
			for i, every := range refreshIntervals {
				ui.KeyInt(i)
				if w.menuRow(w.intervalName(every), every == u.refreshEvery, nil, "") {
					ui.After(func() {
						w.model.setRefreshInterval(every)
						w.controls.menu = menuNone
					})
				}
			}
		})
	})
}
