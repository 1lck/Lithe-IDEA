package transcript

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"alma-herdr/core"
)

// The turns read line by line are those of the items a chat shows, for the
// transcripts of every CLI.
func TestTurnsOfATranscript(t *testing.T) {
	for agent, name := range map[core.AgentKind]string{
		core.AgentClaude: "claude_session.jsonl", core.AgentCodex: "codex_session.jsonl", core.AgentPi: "pi_session.jsonl",
		core.AgentOmp: "omp_session.jsonl", core.AgentAgy: filepath.Join("agy", "transcript.jsonl"),
	} {
		r, err := DefaultRegistry().Open(agent, filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		page, err := r.ReadBefore(-1, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		want := AddTurns(nil, page.Items)
		if len(want) == 0 {
			t.Fatalf("%s: the sample has no turns", agent)
		}
		var turns Turns
		if got, err := turns.Read(r); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v\n got %+v\nwant %+v", agent, err, got, want)
		}
	}
}

func TestTurnsFollowTheTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	r, err := DefaultRegistry().Open(core.AgentClaude, path)
	if err != nil {
		t.Fatal(err)
	}
	line := func(role, id, block string) string {
		return fmt.Sprintf(`{"type":%q,"uuid":%q,"message":{"role":%q,"content":[%s]}}`, role, id, role, block) + "\n"
	}
	text := func(s string) string { return fmt.Sprintf(`{"type":"text","text":%q}`, s) }
	huge := strings.Repeat("x", 3*mb) // longer than what is read at once
	first := line("user", "u1", text("one")) +
		line("assistant", "a1", text("done")) +
		line("assistant", "a2", `{"type":"tool_use","id":"t1","name":"Bash","input":{}}`) +
		line("user", "u2", `{"type":"tool_result","tool_use_id":"t1","content":"`+huge+`"}`) +
		line("assistant", "a3", text("really"))
	half := line("user", "u3", text("two"))
	mustWrite(t, path, first+half[:20])

	var turns Turns
	check := func(want ...string) {
		t.Helper()
		got, err := turns.Read(r)
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, turn := range got {
			said = append(said, turn.Title+": "+cut(turn.Body, 20))
		}
		if !slices.Equal(said, want) {
			t.Fatalf("turns = %q, want %q", said, want)
		}
	}
	check("one: done really")
	mustWrite(t, path, first+half)
	check("one: done really", "two: ")
	mustWrite(t, path, first+half+line("assistant", "a4", text(huge)))
	check("one: done really", "two: xxxxxxxxxxxxxxxxxxxx")
	if got := turns.list[1]; got.Length != 3+3*mb || len(got.Body) >= turnText+1 {
		t.Fatalf("a long turn is %d long and keeps %d of it", got.Length, len(got.Body))
	}
	mustWrite(t, path, half)
	check("two: ")
}
