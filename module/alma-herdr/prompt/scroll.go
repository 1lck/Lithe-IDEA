package prompt

import (
	"strconv"
	"strings"

	"alma-herdr/core"
)

// MergeScrolled combines two overlapping/adjacent scrolled windows of the same
// numbered list (such as Claude Code's /model picker showing 10 models at a time
// with "… +N models"). Returns now unchanged when prev and now are not windows
// of the same list.
func MergeScrolled(prev, now *core.PendingPrompt) *core.PendingPrompt {
	m, _ := scrollUnion(prev, now)
	return m
}

// SameScrolledList reports whether a and b are windows of the same scrollable
// numbered list (used by IsSameAsk during confirm-before-send).
func SameScrolledList(a, b *core.PendingPrompt) bool {
	if a == nil || b == nil || a.MoreAbove+a.MoreBelow+b.MoreAbove+b.MoreBelow == 0 {
		return false
	}
	_, ok := scrollUnion(a, b)
	return ok
}

func scrollUnion(prev, now *core.PendingPrompt) (*core.PendingPrompt, bool) {
	if now == nil || prev == nil || now.Bare || now.FromCall || now.Submit != nil || prev.Submit != nil ||
		len(now.Options) == 0 || len(prev.Options) == 0 || !strPtrEq(prev.Question, now.Question) {
		return now, false
	}
	num := func(o core.PromptOption) int {
		n, err := strconv.Atoi(o.Number)
		if err != nil {
			return -1
		}
		return n
	}
	nowFirst, prevFirst := num(now.Options[0]), num(prev.Options[0])
	nowLast, prevLast := nowFirst+len(now.Options)-1, prevFirst+len(prev.Options)-1
	if nowFirst < 1 || prevFirst < 1 || prevLast+1 < nowFirst || nowLast+1 < prevFirst {
		return now, false
	}
	for _, o := range now.Options {
		if k := num(o) - prevFirst; k >= 0 && k < len(prev.Options) && scrollLabel(prev.Options[k].Label) != scrollLabel(o.Label) {
			return now, false
		}
	}
	if nowFirst <= prevFirst && nowLast >= prevLast {
		return now, true
	}
	first, last := min(nowFirst, prevFirst), max(nowLast, prevLast)
	out := *now
	out.Options = make([]core.PromptOption, 0, last-first+1)
	for n := first; n <= last; n++ {
		if k := n - nowFirst; k >= 0 && k < len(now.Options) {
			out.Options = append(out.Options, now.Options[k])
			continue
		}
		o := prev.Options[n-prevFirst]
		o.Selected = false
		out.Options = append(out.Options, o)
	}
	out.MoreAbove = first - 1
	out.MoreBelow = max(0, nowLast+now.MoreBelow-last)
	out.Cursor = -1
	for i, o := range out.Options {
		if o.Selected {
			out.Cursor = out.RowOfOption(i)
			break
		}
	}
	return &out, true
}

func scrollLabel(s string) string {
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), "✓✔"))
}
