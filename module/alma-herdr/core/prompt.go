package core

import (
	"strconv"
	"strings"
	"time"
)

// PromptOption is one selectable choice in an interactive CLI prompt.
type PromptOption struct {
	Number   string     `json:"number"`
	Label    string     `json:"label"`
	Selected bool       `json:"selected,omitempty"`
	Checked  *bool      `json:"checked,omitempty"` // nil for single-choice; non-nil for multi-select checkbox
	Value    string     `json:"value,omitempty"`   // setting value beside name (←/→)
	Cycles   bool       `json:"cycles,omitempty"`  // drawn as ‹ value ›
	Free     bool       `json:"free,omitempty"`    // ←/→ adjusts without moving cursor onto this row
	Detail   string     `json:"detail,omitempty"`  // description from transcript (AskUserQuestion)
	Keys     [][]string `json:"keys,omitempty"`    // multi-keystroke batches with pause between them
}

// PromptContext carries the action preview above an interactive prompt's question.
type PromptContext struct {
	Title    string   `json:"title,omitempty"`
	Detail   []string `json:"detail,omitempty"`
	Command  *string  `json:"command,omitempty"`
	Notes    []string `json:"notes,omitempty"`
	Queue    string   `json:"queue,omitempty"`   // e.g. "2 of 5"
	Clipped  bool     `json:"clipped,omitempty"` // panel extends above top of screen
	Raw      *string  `json:"raw,omitempty"`     // fallback screen text when unparsed
	FromCall bool     `json:"-"`                 // true if command was restored from transcript ToolCall
}

// PromptSubmit describes the closing submit row of a multi-select prompt.
type PromptSubmit struct {
	Label string `json:"label"`
	Row   int    `json:"row"`
}

// PendingPrompt models an interactive permission, question, or picker prompt on screen.
type PendingPrompt struct {
	Agent        AgentKind      `json:"agent,omitempty"`
	Header       *string        `json:"header,omitempty"`
	Question     *string        `json:"question,omitempty"`
	Options      []PromptOption `json:"options"`
	Context      *PromptContext `json:"context,omitempty"`
	Submit       *PromptSubmit  `json:"submit,omitempty"`
	Cursor       int            `json:"cursor"` // current cursor row on screen, -1 when unknown
	Bare         bool           `json:"bare,omitempty"`
	Cancel       bool           `json:"cancel,omitempty"`
	Hints        *string        `json:"hints,omitempty"`
	FromCall     bool           `json:"from_call,omitempty"`
	SpaceToggles bool           `json:"space_toggles,omitempty"`
	MoreAbove    int            `json:"more_above,omitempty"`
	MoreBelow    int            `json:"more_below,omitempty"`
}

// ToggleKey returns the key that toggles a multi-select checkbox under the cursor.
func (p *PendingPrompt) ToggleKey() string {
	if p != nil && p.SpaceToggles {
		return "space"
	}
	return "enter"
}

// SubmitsByEnter reports whether pressing Enter submits a multi-select prompt directly.
func (p *PendingPrompt) SubmitsByEnter() bool {
	return p != nil && p.Submit == nil && p.SpaceToggles
}

// RowOfOption returns the terminal cursor row index for option i.
func (p *PendingPrompt) RowOfOption(i int) int {
	if p != nil && p.Submit != nil && i >= p.Submit.Row {
		return i + 1
	}
	return i
}

// StepsTo computes signed cursor steps from the current cursor to target row.
func (p *PendingPrompt) StepsTo(row int) (int, bool) {
	if p == nil || p.Cursor < 0 {
		return 0, false
	}
	return row - p.Cursor, true
}

// IsFreeText reports whether option i opens a free-text input ("Type something").
func (p *PendingPrompt) IsFreeText(i int) bool {
	if p == nil || i < 0 || i >= len(p.Options) {
		return false
	}
	o := p.Options[i]
	if strings.HasPrefix(o.Label, "Type something") {
		return true
	}
	if p.Submit == nil || o.Checked == nil {
		return false
	}
	last := -1
	for k, x := range p.Options {
		if x.Checked != nil {
			last = k
		}
	}
	return i == last
}

// HasCheckboxes reports whether any option carries multi-select checkbox state.
func (p *PendingPrompt) HasCheckboxes() bool {
	if p == nil {
		return false
	}
	for _, o := range p.Options {
		if o.Checked != nil {
			return true
		}
	}
	return false
}

// SelectedIndex returns the currently selected option index, or -1 if none.
func (p *PendingPrompt) SelectedIndex() int {
	if p == nil {
		return -1
	}
	for i, o := range p.Options {
		if o.Selected {
			return i
		}
	}
	if p.Cursor >= 0 && p.Cursor < len(p.Options) {
		return p.Cursor
	}
	return -1
}

// QueuePos parses the 1-based queue position N from Context.Queue ("N of M"), or 0.
func (p *PendingPrompt) QueuePos() int {
	if p == nil || p.Context == nil {
		return 0
	}
	before, after, ok := strings.Cut(strings.TrimSpace(p.Context.Queue), " of ")
	if !ok {
		return 0
	}
	n, err1 := strconv.Atoi(strings.TrimSpace(before))
	total, err2 := strconv.Atoi(strings.TrimSpace(after))
	if err1 != nil || err2 != nil || n < 1 || total < 2 || n > total {
		return 0
	}
	return n
}

// PromptAnswer carries the user's response from the UI to the backend/PTY driver.
type PromptAnswer struct {
	OptionIndex int    `json:"option_index"`
	Checked     []int  `json:"checked,omitempty"`
	FreeText    string `json:"free_text,omitempty"`
	Cancel      bool   `json:"cancel,omitempty"`
	SubmitOnly  bool   `json:"submit_only,omitempty"`
	Turn        string `json:"turn,omitempty"`   // "left" or "right": changes the value of the option
	Reveal      int    `json:"reveal,omitempty"` // moves the cursor so many rows past the list, or above it, to scroll it
}

// StatusLine captures live working status, spinner, and footer telemetry parsed from a CLI screen.
type StatusLine struct {
	Working bool          `json:"working,omitempty"`
	Text    string        `json:"text,omitempty"`
	Elapsed time.Duration `json:"elapsed,omitempty"`
	Raw     string        `json:"raw,omitempty"`
	Spinner string        `json:"spinner,omitempty"`
	Mode    string        `json:"mode,omitempty"`
	Model   string        `json:"model,omitempty"`
	Tokens  string        `json:"tokens,omitempty"`
}
