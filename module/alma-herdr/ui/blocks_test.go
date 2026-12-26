package ui

import (
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/i18n"
)

var t0 = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

func at(id string, kind core.ChatItemKind, seconds int, text string) core.ChatItem {
	return core.ChatItem{ID: id, Kind: kind, Time: t0.Add(time.Duration(seconds) * time.Second), Text: text}
}

func call(id string, seconds int, name, path string, input map[string]any) core.ChatItem {
	it := at(id, core.ItemTool, seconds, "")
	it.Tool = &core.ToolCall{ID: id, Name: name, FilePath: path, Summary: path, Input: input, Done: true, FinishedAt: it.Time.Add(time.Second)}
	return it
}

func TestChatBlocksFoldRunsAndEndTurns(t *testing.T) {
	edit := func(old, new string) map[string]any {
		return map[string]any{"file_path": "a.go", "old_string": old, "new_string": new}
	}
	items := []core.ChatItem{
		at("u1", core.ItemUser, 0, "Fix auth"),
		at("th1", core.ItemThinking, 2, "Inspecting files"),
		call("t1", 3, "Read", "a.go", nil),
		call("t2", 5, "Read", "b.go", nil),
		call("t3", 7, "Grep", "", nil),
		call("t4", 10, "Edit", "a.go", edit("one\ntwo", "one\n2")),
		call("t5", 14, "Edit", "a.go", edit("three", "three\nfour")),
		at("a1", core.ItemAssistant, 242, "Done!"),
		call("sub", 243, "Task", "", nil),
		at("a2", core.ItemAssistant, 250, "And checked."),
		at("u2", core.ItemUser, 300, "Thanks"),
		at("a3", core.ItemAssistant, 301, "Sure"),
	}
	blocks := chatBlocks(items, true)
	var ids []string
	for _, b := range blocks {
		ids = append(ids, b.key())
	}
	if got, want := len(blocks), 7; got != want {
		t.Fatalf("%d blocks %v, want %d", got, ids, want)
	}
	run := blocks[1]
	if !run.steps() || len(run.items) != 6 || run.span != 242*time.Second || run.thoughts[0] != 2*time.Second {
		t.Fatalf("run = %d items over %v, thought for %v", len(run.items), run.span, run.thoughts[0])
	}
	if blocks[3].steps() && len(blocks[3].items) != 1 {
		t.Fatal("a subagent is a line of its own")
	}
	if blocks[2].end != nil {
		t.Fatal("only the last reply ends a turn")
	}
	end := blocks[4].end
	if end == nil || end.text != "Done!\n\nAnd checked." || end.worked != 250*time.Second {
		t.Fatalf("end of the first turn = %+v", end)
	}
	if len(end.files) != 1 || end.files[0].add != 2 || end.files[0].del != 1 || len(end.files[0].diffs) != 2 {
		t.Fatalf("changed files = %+v", end.files)
	}
	if blocks[6].end != nil {
		t.Fatal("a turn that goes on has no end")
	}
	if got := chatBlocks(items, false)[6].end; got == nil || got.text != "Sure" {
		t.Fatalf("end of the last turn = %+v", got)
	}
}

func TestStepsSummary(t *testing.T) {
	tools := func(calls ...core.ChatItem) (out []*core.ToolCall) {
		for _, c := range calls {
			out = append(out, c.Tool)
		}
		return out
	}
	mixed := tools(call("1", 0, "Read", "a.go", nil), call("2", 0, "Edit", "a.go", nil), call("3", 0, "Edit", "a.go", nil),
		call("4", 0, "exec_command", "", nil), call("5", 0, "Grep", "", nil))
	other := func(id, name, summary string) *core.ToolCall {
		return &core.ToolCall{ID: id, Name: name, Summary: summary}
	}
	for _, c := range []struct {
		tools  []*core.ToolCall
		en, zh string
	}{
		// A file edited twice counts once.
		{mixed, "Ran 1 command, edited 1 file, read 1 file, searched once", "运行了 1 条命令，编辑了 1 个文件，读了 1 个文件，搜索了 1 次"},
		{[]*core.ToolCall{other("1", "mcp__github__list_pull_requests", "")}, "List pull requests", "List pull requests"},
		{[]*core.ToolCall{other("1", "ToolSearch", "select:Read"), other("2", "ToolSearch", "")}, "ToolSearch ×2", "ToolSearch ×2"},
	} {
		if got := stepsSummary(c.tools); got != c.en {
			t.Errorf("summary = %q, want %q", got, c.en)
		}
		i18n.Use(i18n.Chinese)
		if got := stepsSummary(c.tools); got != c.zh {
			t.Errorf("summary = %q, want %q", got, c.zh)
		}
		i18n.Use(i18n.English)
	}
}

func TestParseNotice(t *testing.T) {
	for _, c := range []struct {
		text  string
		name  string
		state noticeState
		label string
	}{
		{`Background command "make test" completed (exit code 0)`, "make test", noticeDone, "completed"},
		{`Background command "make test" failed with exit code 2`, "make test", noticeFailed, "exited with code 2"},
		{`Agent "Review the diff" finished`, "Review the diff", noticeDone, "finished"},
		{`Monitor "CI" was stopped.`, "CI", noticeStopped, "stopped"},
		{`Agent "Review" is waiting on background tasks`, "Review", noticeWaiting, "waiting on its background work"},
	} {
		ev, ok := parseNotice(c.text)
		if !ok || ev.name != c.name || ev.state != c.state || ev.stateLabel() != c.label {
			t.Errorf("%q = %+v (%v), %q", c.text, ev, ok, ev.stateLabel())
		}
	}
	if _, ok := parseNotice("Interrupted"); ok {
		t.Error("a plain line is no news of a job")
	}

	items := []core.ChatItem{
		at("n1", core.ItemNotice, 0, `Agent "Review" is waiting on background tasks`),
		at("n2", core.ItemNotice, 1, `Agent "Other" is waiting on background tasks`),
		at("n3", core.ItemNotice, 2, `Agent "Review" finished`),
	}
	if stale := staleNotices(items); !stale["n1"] || len(stale) != 1 {
		t.Errorf("stale = %v, want only n1", stale)
	}
}

func TestPastedTagsAreNotShown(t *testing.T) {
	for text, want := range map[string]string{
		"  plain <b>text</b> ": "plain <b>text</b>",
		"Look:\n<pasted_content id=\"dda4\">\nline\n</pasted_content id=\"dda4\">": "Look:\n\nline",
	} {
		if got := sentText(text); got != want {
			t.Errorf("sentText(%q) = %q, want %q", text, got, want)
		}
	}
}
