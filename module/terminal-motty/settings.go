package main

import (
	"bytes"
	"encoding/json"
	"runtime"
	"strconv"
	"strings"
)

type settingsColors struct {
	Text   [4]uint8 `json:"text"`
	Muted  [4]uint8 `json:"muted"`
	Card   [4]uint8 `json:"card"`
	Line   [4]uint8 `json:"line"`
	Accent [4]uint8 `json:"accent"`
}

type settingsLabels struct {
	FontTitle            string `json:"fontTitle"`
	FontHelp             string `json:"fontHelp"`
	FontFamily           string `json:"fontFamily"`
	FontSize             string `json:"fontSize"`
	FontWeight           string `json:"fontWeight"`
	FontWeightHelp       string `json:"fontWeightHelp"`
	FontSpacing          string `json:"fontSpacing"`
	FontLigatures        string `json:"fontLigatures"`
	FontLigaturesHelp    string `json:"fontLigaturesHelp"`
	FontNext             string `json:"fontNext"`
	FontPrevious         string `json:"fontPrevious"`
	DefaultShellTitle    string `json:"defaultShellTitle"`
	DefaultShellHelp     string `json:"defaultShellHelp"`
	DefaultShellLabel    string `json:"defaultShellLabel"`
	BehaviorTitle        string `json:"behaviorTitle"`
	ShellIntegration     string `json:"shellIntegration"`
	ShellIntegrationHelp string `json:"shellIntegrationHelp"`
	ClickMove            string `json:"clickMove"`
	ClickMoveHelp        string `json:"clickMoveHelp"`
	OptionAsMeta         string `json:"optionAsMeta"`
	OptionAsMetaHelp     string `json:"optionAsMetaHelp"`
	CtrlVPaste           string `json:"ctrlVPaste"`
	CtrlVPasteHelp       string `json:"ctrlVPasteHelp"`
	WordWrap             string `json:"wordWrap"`
	WordWrapHelp         string `json:"wordWrapHelp"`
	ScrollbackTitle      string `json:"scrollbackTitle"`
	ScrollbackHelp       string `json:"scrollbackHelp"`
	ScrollbackLines      string `json:"scrollbackLines"`
	ScrollbackLess       string `json:"scrollbackLess"`
	ScrollbackMore       string `json:"scrollbackMore"`
	ScrollbackDefault    string `json:"scrollbackDefault"`
	CursorTitle          string `json:"cursorTitle"`
	CursorHelp           string `json:"cursorHelp"`
	CursorShape          string `json:"cursorShape"`
	CursorShapeBlock     string `json:"cursorShapeBlock"`
	CursorShapeBar       string `json:"cursorShapeBar"`
	CursorShapeUnderline string `json:"cursorShapeUnderline"`
	CursorThickness      string `json:"cursorThickness"`
	CursorThin           string `json:"cursorThin"`
	CursorNormal         string `json:"cursorNormal"`
	CursorThick          string `json:"cursorThick"`
}

type settingsShellChoice struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

type settingsBehavior struct {
	DisableShellIntegration bool `json:"disableShellIntegration,omitempty"`
	DisableClickMove        bool `json:"disableClickMove,omitempty"`
	OptionAsMeta            bool `json:"optionAsMeta,omitempty"`
	CtrlVSendsToProgram     bool `json:"ctrlVSendsToProgram,omitempty"`
	DisableWordWrap         bool `json:"disableWordWrap,omitempty"`
}

type settingsScrollback struct {
	Value   int `json:"value"`
	Min     int `json:"min"`
	Max     int `json:"max"`
	Default int `json:"default"`
	Step    int `json:"step"`
}

type settingsCursor struct {
	Shape     string `json:"shape"`
	Thickness string `json:"thickness"`
}

type settingsConfig struct {
	fontSettings
	Title               string                `json:"title"`
	Badge               string                `json:"badge"`
	Dark                bool                  `json:"dark"`
	Colors              settingsColors        `json:"colors"`
	Labels              settingsLabels        `json:"labels"`
	ShellsLoaded        bool                  `json:"shellsLoaded"`
	Shells              []settingsShellChoice `json:"shells"`
	ShellAutoLabel      string                `json:"shellAutoLabel"`
	ShellMissingLabel   string                `json:"shellMissingLabel"`
	Shell               string                `json:"shell"`
	Behavior            settingsBehavior      `json:"behavior"`
	OptionAsMetaOffered bool                  `json:"optionAsMetaOffered"`
	CtrlVOffered        bool                  `json:"ctrlVOffered"`
	Scrollback          settingsScrollback    `json:"scrollback"`
	Cursor              settingsCursor        `json:"cursor"`
}

type settingsPatch struct {
	Font       *settingsFont     `json:"font,omitempty"`
	FontPage   *int              `json:"fontPage,omitempty"`
	Shell      *string           `json:"shell,omitempty"`
	Behavior   *settingsBehavior `json:"behavior,omitempty"`
	Scrollback *int              `json:"scrollback,omitempty"`
	Cursor     *settingsCursor   `json:"cursor,omitempty"`
}

type settingsEventState struct {
	fontEvents
	shellChanged             bool
	shellIndex               int
	shellIntegrationChanged  bool
	shellIntegrationOn       bool
	clickMoveChanged         bool
	clickMoveOn              bool
	optionAsMetaChanged      bool
	optionAsMetaOn           bool
	ctrlVChanged             bool
	ctrlVOn                  bool
	wordWrapChanged          bool
	wordWrapOn               bool
	scrollbackLessClicked    bool
	scrollbackMoreClicked    bool
	scrollbackDefaultClicked bool
	scrollbackTextChanged    bool
	scrollbackTextSubmitted  bool
	scrollbackTextFocused    bool
	scrollbackText           string
	cursorShapeChanged       bool
	cursorShapeIndex         int
	cursorThicknessChanged   bool
	cursorThicknessIndex     int
}

type settingsSession struct {
	weightField
	cfg                settingsConfig
	configured         bool
	scrollbackText     string
	scrollbackEditing  bool
	scrollbackSyncText bool
}

func newSettingsSession() *settingsSession {
	s := &settingsSession{}
	s.applyDefaults()
	s.scrollbackText = strconv.Itoa(s.cfg.Scrollback.Value)
	s.scrollbackSyncText = true
	return s
}

func (s *settingsSession) applyDefaults() {
	if s.cfg.Title == "" {
		s.cfg.Title = "Terminal"
	}
	if s.cfg.Badge == "" {
		s.cfg.Badge = "Motty"
	}
	l := &s.cfg.Labels
	if l.DefaultShellTitle == "" {
		l.DefaultShellTitle = "Default Shell"
	}
	if l.DefaultShellLabel == "" {
		l.DefaultShellLabel = "Default shell"
	}
	if l.BehaviorTitle == "" {
		l.BehaviorTitle = "Behavior"
	}
	if l.ShellIntegration == "" {
		l.ShellIntegration = "Shell integration"
	}
	if l.ClickMove == "" {
		l.ClickMove = "Click to move cursor"
	}
	if l.OptionAsMeta == "" {
		l.OptionAsMeta = "Use Option as Meta key"
	}
	if l.CtrlVPaste == "" {
		l.CtrlVPaste = "Paste with Ctrl+V"
	}
	if l.WordWrap == "" {
		l.WordWrap = "Wrap lines"
	}
	if l.ScrollbackTitle == "" {
		l.ScrollbackTitle = "Scrollback"
	}
	if l.ScrollbackLines == "" {
		l.ScrollbackLines = "Scrollback lines"
	}
	if l.ScrollbackLess == "" {
		l.ScrollbackLess = "Decrease scrollback"
	}
	if l.ScrollbackMore == "" {
		l.ScrollbackMore = "Increase scrollback"
	}
	if l.ScrollbackDefault == "" {
		l.ScrollbackDefault = "Default"
	}
	if l.CursorTitle == "" {
		l.CursorTitle = "Cursor"
	}
	if l.CursorShape == "" {
		l.CursorShape = "Shape"
	}
	if l.CursorShapeBlock == "" {
		l.CursorShapeBlock = "Block"
	}
	if l.CursorShapeBar == "" {
		l.CursorShapeBar = "Bar"
	}
	if l.CursorShapeUnderline == "" {
		l.CursorShapeUnderline = "Underline"
	}
	if l.CursorThickness == "" {
		l.CursorThickness = "Thickness"
	}
	if l.CursorThin == "" {
		l.CursorThin = "Thin"
	}
	if l.CursorNormal == "" {
		l.CursorNormal = "Normal"
	}
	if l.CursorThick == "" {
		l.CursorThick = "Thick"
	}
	if s.cfg.ShellAutoLabel == "" {
		s.cfg.ShellAutoLabel = "Automatic"
	}
	if s.cfg.Scrollback.Step <= 0 {
		s.cfg.Scrollback.Step = 500
	}
	if s.cfg.Scrollback.Max <= 0 {
		s.cfg.Scrollback.Max = 100000
	}
	if s.cfg.Scrollback.Default <= 0 {
		s.cfg.Scrollback.Default = 10000
	}
	if s.cfg.Scrollback.Value == 0 && !s.configured {
		s.cfg.Scrollback.Value = s.cfg.Scrollback.Default
	}
}

func (s *settingsSession) configure(raw []byte) int {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return invalid
	}
	var cfg settingsConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil || !cfg.fontSettings.valid() {
		return invalid
	}
	s.weightField.configure(cfg.Font.Weight, s.cfg.Font.Weight)
	prevVal := s.cfg.Scrollback.Value
	s.cfg = cfg
	s.configured = true
	s.applyDefaults()
	if !s.scrollbackEditing || s.cfg.Scrollback.Value != prevVal {
		s.scrollbackEditing = false
		s.scrollbackText = strconv.Itoa(s.cfg.Scrollback.Value)
		s.scrollbackSyncText = true
	}
	return ok
}

func sameShellPath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (s *settingsSession) shellOptions() (values []string, labels []string, selected int) {
	values = make([]string, 0, len(s.cfg.Shells)+2)
	labels = make([]string, 0, len(s.cfg.Shells)+2)
	values = append(values, "")
	labels = append(labels, s.cfg.ShellAutoLabel)
	selected = 0
	stored := s.cfg.Shell
	found := stored == ""
	for _, choice := range s.cfg.Shells {
		values = append(values, choice.Path)
		lbl := choice.Label
		if lbl == "" {
			lbl = choice.Path
		}
		labels = append(labels, lbl)
		if stored != "" && sameShellPath(choice.Path, stored) {
			selected = len(values) - 1
			found = true
		}
	}
	if !found {
		values = append(values, stored)
		missing := s.cfg.ShellMissingLabel
		if missing == "" {
			missing = stored
		}
		labels = append(labels, missing)
		selected = len(values) - 1
	}
	return values, labels, selected
}

func cursorShapeIndex(shape string) int {
	switch shape {
	case "bar":
		return 1
	case "underline":
		return 2
	default:
		return 0
	}
}

func cursorShapeValue(index int) string {
	switch index {
	case 1:
		return "bar"
	case 2:
		return "underline"
	default:
		return ""
	}
}

func cursorThicknessIndex(thickness string) int {
	switch thickness {
	case "thin":
		return 0
	case "thick":
		return 2
	default:
		return 1
	}
}

func cursorThicknessValue(index int) string {
	switch index {
	case 0:
		return "thin"
	case 2:
		return "thick"
	default:
		return ""
	}
}

func (s *settingsSession) applyEvents(ev settingsEventState) []byte {
	s.scrollbackSyncText = false
	var patch settingsPatch
	s.applyFontEvents(ev.fontEvents, &patch)
	dirty := patch.Font != nil || patch.FontPage != nil

	if ev.shellChanged {
		values, _, _ := s.shellOptions()
		if ev.shellIndex >= 0 && ev.shellIndex < len(values) {
			next := values[ev.shellIndex]
			if !sameShellPath(next, s.cfg.Shell) {
				s.cfg.Shell = next
				patch.Shell = &next
				dirty = true
			}
		}
	}

	beh := s.cfg.Behavior
	behDirty := false
	if ev.shellIntegrationChanged {
		beh.DisableShellIntegration = !ev.shellIntegrationOn
		behDirty = true
	}
	if ev.clickMoveChanged {
		beh.DisableClickMove = !ev.clickMoveOn
		behDirty = true
	}
	if ev.optionAsMetaChanged {
		beh.OptionAsMeta = ev.optionAsMetaOn
		behDirty = true
	}
	if ev.ctrlVChanged {
		beh.CtrlVSendsToProgram = !ev.ctrlVOn
		behDirty = true
	}
	if ev.wordWrapChanged {
		beh.DisableWordWrap = !ev.wordWrapOn
		behDirty = true
	}
	if behDirty && beh != s.cfg.Behavior {
		s.cfg.Behavior = beh
		b := beh
		patch.Behavior = &b
		dirty = true
	}

	sb := s.cfg.Scrollback
	commitScrollback := func(next int) {
		if next < sb.Min {
			next = sb.Min
		}
		if sb.Max > 0 && next > sb.Max {
			next = sb.Max
		}
		s.scrollbackEditing = false
		s.scrollbackText = strconv.Itoa(next)
		s.scrollbackSyncText = true
		if next != sb.Value {
			s.cfg.Scrollback.Value = next
			v := next
			patch.Scrollback = &v
			dirty = true
		}
	}

	switch {
	case ev.scrollbackLessClicked:
		commitScrollback(sb.Value - sb.Step)
	case ev.scrollbackMoreClicked:
		commitScrollback(sb.Value + sb.Step)
	case ev.scrollbackDefaultClicked:
		commitScrollback(sb.Default)
	default:
		if ev.scrollbackTextChanged {
			s.scrollbackText = ev.scrollbackText
			if strings.TrimSpace(ev.scrollbackText) != strconv.Itoa(sb.Value) {
				s.scrollbackEditing = true
			}
		}
		if ev.scrollbackTextSubmitted || (s.scrollbackEditing && !ev.scrollbackTextFocused) {
			text := s.scrollbackText
			if ev.scrollbackText != "" {
				text = ev.scrollbackText
			}
			if n, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
				commitScrollback(n)
			} else {
				s.scrollbackEditing = false
				s.scrollbackText = strconv.Itoa(sb.Value)
				s.scrollbackSyncText = true
			}
		}
	}

	cur := s.cfg.Cursor
	curDirty := false
	if ev.cursorShapeChanged {
		cur.Shape = cursorShapeValue(ev.cursorShapeIndex)
		curDirty = true
	}
	if ev.cursorThicknessChanged {
		cur.Thickness = cursorThicknessValue(ev.cursorThicknessIndex)
		curDirty = true
	}
	if curDirty && cur != s.cfg.Cursor {
		s.cfg.Cursor = cur
		c := cur
		patch.Cursor = &c
		dirty = true
	}

	if !dirty {
		return nil
	}
	data, err := json.Marshal(patch)
	if err != nil {
		return nil
	}
	return data
}
