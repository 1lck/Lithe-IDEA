package prompt

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"alma-herdr/core"
)

var (
	// ErrNoPrompt is returned when the live terminal no longer shows a prompt.
	ErrNoPrompt = errors.New("prompt: no active prompt on screen")
	// ErrPromptChanged is returned by safe confirm-before-send when the live
	// prompt does not match the prompt the user clicked on (different question,
	// command subject, or queue item).
	ErrPromptChanged = errors.New("prompt: screen prompt changed before send")
	// ErrInvalidOption is returned when the requested option index is out of range.
	ErrInvalidOption = errors.New("prompt: option index out of range")
	// ErrCursorUnknown is returned when cursor-relative navigation is required
	// but the prompt's cursor row could not be determined.
	ErrCursorUnknown = errors.New("prompt: cursor position unknown")
)

func strPtrEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func promptOptionKey(p *core.PendingPrompt) string {
	var b strings.Builder
	for _, o := range p.Options {
		c := "-"
		if o.Checked != nil {
			if *o.Checked {
				c = "true"
			} else {
				c = "false"
			}
		}
		b.WriteString(o.Number + "\x00" + o.Label + "\x00" + c + "\x01")
	}
	return b.String()
}

// IsSameQuestion reports whether a and b have the same question, submit row,
// and option list (including checkbox states).
func IsSameQuestion(a, b *core.PendingPrompt) bool {
	if a == nil || b == nil {
		return a == b
	}
	sa, sb := core.PromptSubmit{Row: -1}, core.PromptSubmit{Row: -1}
	if a.Submit != nil {
		sa = *a.Submit
	}
	if b.Submit != nil {
		sb = *b.Submit
	}
	return strPtrEq(a.Question, b.Question) && sa == sb && promptOptionKey(a) == promptOptionKey(b)
}

// IsSameSubject reports whether a and b ask about the same underlying action
// (command, raw preview, detail, and queue position). Queued permissions with
// identical "Do you want to proceed?" choices are distinguished by their
// subject and queue position N in "N of M".
func IsSameSubject(a, b *core.PendingPrompt) bool {
	if a == nil || b == nil {
		return a == b
	}
	ca, cb := a.Context, b.Context
	pa, pb := a.QueuePos(), b.QueuePos()
	if pa > 0 && pb > 0 && pa != pb {
		return false
	}
	clipped := (ca != nil && ca.Clipped) || (cb != nil && cb.Clipped)
	if !clipped && ((pa == 0 && pb > 1) || (pb == 0 && pa > 1)) {
		return false
	}
	if ca == nil || cb == nil {
		if ca == cb {
			return true
		}
		if ca != nil && ca.Command != nil && alignBare(*ca.Command) != "" {
			return false
		}
		if cb != nil && cb.Command != nil && alignBare(*cb.Command) != "" {
			return false
		}
		return true
	}
	sa, sb := "", ""
	if ca.Command != nil {
		sa = alignBare(*ca.Command)
	}
	if cb.Command != nil {
		sb = alignBare(*cb.Command)
	}
	if sa != "" || sb != "" {
		if sa == "" || sb == "" {
			return false
		}
		endOnly := func(c *core.PromptContext) bool { return c.Clipped && !c.FromCall }
		if endOnly(ca) || endOnly(cb) || ca.FromCall != cb.FromCall {
			ta, tb := trimPromptEllipsis(sa), trimPromptEllipsis(sb)
			if ta == "" || tb == "" {
				return false
			}
			if strings.Contains(ta, tb) || strings.Contains(tb, ta) {
				return true
			}
			if ca.FromCall && !cb.FromCall && !cb.Clipped && alignCommandMatches(*cb.Command, sa) {
				return true
			}
			if cb.FromCall && !ca.FromCall && !ca.Clipped && alignCommandMatches(*ca.Command, sb) {
				return true
			}
			return false
		}
		return sa == sb
	}
	if ca.Raw != nil || cb.Raw != nil {
		if ca.Raw == nil || cb.Raw == nil {
			return false
		}
		return alignBare(stripPromptQueueFromRaw(*ca.Raw, ca.Queue)) == alignBare(stripPromptQueueFromRaw(*cb.Raw, cb.Queue))
	}
	return alignBare(ca.Title) == alignBare(cb.Title) &&
		alignBare(strings.Join(ca.Detail, "\n")) == alignBare(strings.Join(cb.Detail, "\n"))
}

// IsSameAsk reports whether a and b are the same question about the same
// subject, ignoring checkbox tick differences so rapid multi-select clicks
// still match while distinct queued commands are rejected.
func IsSameAsk(a, b *core.PendingPrompt) bool {
	if a == nil || b == nil {
		return a == b
	}
	strip := func(p *core.PendingPrompt) *core.PendingPrompt {
		q := *p
		q.Options = make([]core.PromptOption, len(p.Options))
		for i, o := range p.Options {
			o.Checked = nil
			q.Options[i] = o
		}
		return &q
	}
	return (IsSameQuestion(strip(a), strip(b)) || SameScrolledList(a, b)) && IsSameSubject(a, b)
}

// SamePrompt checks full structural equality between two parsed prompts.
func SamePrompt(a, b *core.PendingPrompt) bool {
	if a == nil || b == nil {
		return a == b
	}
	ja, _ := json.Marshal(a.Context)
	jb, _ := json.Marshal(b.Context)
	oa, _ := json.Marshal(a.Options)
	ob, _ := json.Marshal(b.Options)
	return IsSameQuestion(a, b) && a.Cursor == b.Cursor && a.FromCall == b.FromCall &&
		strPtrEq(a.Header, b.Header) && strPtrEq(a.Hints, b.Hints) &&
		string(ja) == string(jb) && string(oa) == string(ob)
}

// AnswerPlan describes the validated keystrokes and optional free-text input to
// dispatch to a PTY driver to answer a live prompt.
type AnswerPlan struct {
	// KeyGroups are sequential batches of key names (with a short pause between
	// groups for multi-step UI transitions like agy's alt+j -> 2 -> esc).
	KeyGroups [][]string
	// Text is optional free-text typed after KeyGroups (for "Type something").
	Text string
	// AfterTextKeys are sent after Text (typically ["enter"]).
	AfterTextKeys []string
}

// PlanAnswer validates that live still matches seen (safe confirm-before-send)
// and computes the exact keystroke plan for ans.
func PlanAnswer(seen, live *core.PendingPrompt, ans core.PromptAnswer) (*AnswerPlan, error) {
	if live == nil {
		return nil, ErrNoPrompt
	}
	if seen != nil && !IsSameAsk(seen, live) {
		return nil, ErrPromptChanged
	}

	// 1. Cancel / dismiss
	if ans.Cancel {
		return &AnswerPlan{KeyGroups: [][]string{{"esc"}}}, nil
	}

	// Only moves, to see more of a list or to change a value in it.
	if ans.Reveal != 0 {
		target := ans.Reveal
		if target > 0 {
			target += len(live.Options) - 1
		}
		steps, ok := live.StepsTo(target)
		if !ok {
			return nil, ErrCursorUnknown
		}
		return &AnswerPlan{KeyGroups: [][]string{MoveKeys(steps)}}, nil
	}
	if ans.Turn != "" {
		if ans.OptionIndex < 0 || ans.OptionIndex >= len(live.Options) {
			return nil, fmt.Errorf("%w: %d (len=%d)", ErrInvalidOption, ans.OptionIndex, len(live.Options))
		}
		if live.Options[ans.OptionIndex].Free {
			return &AnswerPlan{KeyGroups: [][]string{{ans.Turn}}}, nil
		}
		steps, ok := live.StepsTo(live.RowOfOption(ans.OptionIndex))
		if !ok {
			return nil, ErrCursorUnknown
		}
		return &AnswerPlan{KeyGroups: [][]string{append(MoveKeys(steps), ans.Turn)}}, nil
	}

	// 2. Multi-select batch (toggle desired checkboxes and optionally submit)
	if len(ans.Checked) > 0 || (ans.SubmitOnly && live.HasCheckboxes()) {
		return planMultiSelect(live, ans)
	}

	// 3. Submit-only on non-checkbox prompt
	if ans.SubmitOnly {
		return &AnswerPlan{KeyGroups: [][]string{{"enter"}}}, nil
	}

	// 4. Single option selection (or free-text entry)
	idx := ans.OptionIndex
	if seen != nil && seen.FromCall && !live.FromCall {
		idx = PromptIndex(idx, seen, live)
	}
	if idx < 0 || idx >= len(live.Options) {
		return nil, fmt.Errorf("%w: %d (len=%d)", ErrInvalidOption, idx, len(live.Options))
	}
	opt := live.Options[idx]

	// 4a. Option with explicit multi-keystroke sequence (agy approval, omp strict/drafting)
	if keys := OptionKeys(live, opt.Number); len(keys) > 0 {
		copied := make([][]string, len(keys))
		for i, g := range keys {
			copied[i] = append([]string(nil), g...)
		}
		return &AnswerPlan{KeyGroups: copied}, nil
	}

	// 4b. Checkbox toggle for a single clicked option
	if opt.Checked != nil && ans.FreeText == "" && !live.IsFreeText(idx) {
		row := live.RowOfOption(idx)
		steps, ok := live.StepsTo(row)
		if !ok {
			return nil, ErrCursorUnknown
		}
		keys := append(MoveKeys(steps), live.ToggleKey())
		return &AnswerPlan{KeyGroups: [][]string{keys}}, nil
	}

	// 4c. Free-text option ("Type something")
	if ans.FreeText != "" || live.IsFreeText(idx) {
		selectKeys, err := planSelectOptionKeys(live, idx)
		if err != nil {
			return nil, err
		}
		plan := &AnswerPlan{KeyGroups: [][]string{selectKeys}}
		if ans.FreeText != "" {
			plan.Text = ans.FreeText
			plan.AfterTextKeys = []string{"enter"}
		}
		return plan, nil
	}

	// 4d. Plain numbered or bare cursor option
	selectKeys, err := planSelectOptionKeys(live, idx)
	if err != nil {
		return nil, err
	}
	return &AnswerPlan{KeyGroups: [][]string{selectKeys}}, nil
}

func planSelectOptionKeys(live *core.PendingPrompt, idx int) ([]string, error) {
	opt := live.Options[idx]
	// Bare dialogs, scrolled lists, or multi-digit numbers navigate by cursor + Enter.
	if live.Bare || live.MoreAbove > 0 || live.MoreBelow > 0 || len(opt.Number) != 1 {
		row := live.RowOfOption(idx)
		steps, ok := live.StepsTo(row)
		if !ok {
			if !live.Bare && opt.Number != "" {
				return []string{opt.Number}, nil
			}
			return nil, ErrCursorUnknown
		}
		return append(MoveKeys(steps), "enter"), nil
	}
	// Single-digit numbered option (1..9): direct number press, or enter if already highlighted.
	if opt.Number != "" {
		return []string{opt.Number}, nil
	}
	row := live.RowOfOption(idx)
	steps, ok := live.StepsTo(row)
	if !ok {
		return nil, ErrCursorUnknown
	}
	return append(MoveKeys(steps), "enter"), nil
}

func planMultiSelect(live *core.PendingPrompt, ans core.PromptAnswer) (*AnswerPlan, error) {
	if live.Cursor < 0 {
		return nil, ErrCursorUnknown
	}
	desired := make(map[int]bool, len(ans.Checked))
	for _, idx := range ans.Checked {
		if idx < 0 || idx >= len(live.Options) {
			return nil, fmt.Errorf("%w: %d", ErrInvalidOption, idx)
		}
		desired[idx] = true
	}

	// Determine which checkbox indices need toggling relative to current screen state.
	var toToggle []int
	if !ans.SubmitOnly {
		for i, o := range live.Options {
			if o.Checked == nil {
				continue
			}
			if *o.Checked != desired[i] {
				toToggle = append(toToggle, i)
			}
		}
	}
	sort.Ints(toToggle)

	cur := live.Cursor
	var keys []string
	toggleKey := live.ToggleKey()
	for _, idx := range toToggle {
		targetRow := live.RowOfOption(idx)
		keys = append(keys, MoveKeys(targetRow-cur)...)
		keys = append(keys, toggleKey)
		cur = targetRow
	}

	// Submit the multi-select prompt.
	if live.Submit != nil {
		keys = append(keys, MoveKeys(live.Submit.Row-cur)...)
		keys = append(keys, "enter")
	} else if live.SubmitsByEnter() {
		keys = append(keys, "enter")
	}

	if len(keys) == 0 {
		return &AnswerPlan{}, nil
	}
	return &AnswerPlan{KeyGroups: [][]string{keys}}, nil
}

// KeySender is the minimal PTY subset required to execute an AnswerPlan.
type KeySender interface {
	SendText(text string) error
	SendKeys(keys ...string) error
	SendKeyGroups(groups [][]string, pause time.Duration) error
}

// ExecutePlan dispatches a planned AnswerPlan to sender.
func ExecutePlan(sender KeySender, plan *AnswerPlan, groupPause time.Duration) error {
	if plan == nil {
		return nil
	}
	if len(plan.KeyGroups) > 0 {
		if err := sender.SendKeyGroups(plan.KeyGroups, groupPause); err != nil {
			return err
		}
	}
	if plan.Text != "" {
		if groupPause > 0 {
			time.Sleep(groupPause)
		}
		if err := sender.SendText(plan.Text); err != nil {
			return err
		}
	}
	if len(plan.AfterTextKeys) > 0 {
		if err := sender.SendKeys(plan.AfterTextKeys...); err != nil {
			return err
		}
	}
	return nil
}

// ConfirmAndSend re-parses liveScreen, verifies IsSameAsk(seen, live), plans
// the keystrokes, and dispatches them to sender.
func ConfirmAndSend(sender KeySender, seen *core.PendingPrompt, liveScreen string, ans core.PromptAnswer, groupPause time.Duration) (*AnswerPlan, error) {
	live := ParsePrompt(liveScreen)
	plan, err := PlanAnswer(seen, live, ans)
	if err != nil {
		return nil, err
	}
	if err := ExecutePlan(sender, plan, groupPause); err != nil {
		return nil, err
	}
	return plan, nil
}
