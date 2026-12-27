package live

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func TestReportedEvents(t *testing.T) {
	long := strings.Repeat("x", maxLabel+1)
	many := func(count int, item string) string {
		return "[" + strings.TrimSuffix(strings.Repeat(item+",", count), ",") + "]"
	}
	numbered := func(count int, format string) string {
		var items []string
		for i := range count {
			items = append(items, fmt.Sprintf(format, i))
		}
		return "[" + strings.Join(items, ",") + "]"
	}
	setting := `{"id":"model","name":"Model","currentValue":"a","options":[{"value":"a","name":"A"}]}`
	question := `{"id":"q","title":"T","text":"","allowText":true}`
	for event, want := range map[string]string{
		`{"kind":"session","agentSessionID":"a","model":null}`: "",
		`{"kind":"session"}`:                                 adapter.HostInvalid,
		`{"kind":"session","agentSessionID":""}`:             adapter.HostInvalid,
		`{"kind":"session","agentSessionID":"` + long + `"}`: adapter.HostInvalid,
		`{"kind":"session","agentSessionID":"a","turn":1}`:   adapter.HostInvalid,
		`{"kind":"started"}`:                                 adapter.HostInvalid,
		`{"kind":7}`:                                         adapter.HostInvalid,
		`"text"`:                                             adapter.HostInvalid,
		`{"kind":"message","turn":1,"role":"assistant","messageID":"m","text":""}`:                                            "",
		`{"kind":"message","turn":1,"role":"user","messageID":"m","text":"x"}`:                                                adapter.HostInvalid,
		`{"kind":"message","turn":-1,"role":"assistant","messageID":"m","text":"x"}`:                                          adapter.HostInvalid,
		`{"kind":"message","turn":1,"role":"assistant","messageID":"m"}`:                                                      adapter.HostInvalid,
		`{"kind":"message","turn":1,"role":"assistant","messageID":"m","text":"` + strings.Repeat("x", maxLongText+1) + `"}`:  adapter.HostInvalid,
		`{"kind":"toolCall","turn":1,"toolCallID":"c","status":"completed","diff":{"path":"a","newText":"b","oldText":null}}`: "",
		`{"kind":"toolCall","turn":1,"toolCallID":"c","status":"completed","diff":{"path":"a","newText":"b","mode":1}}`:       adapter.HostInvalid,
		`{"kind":"toolCall","turn":1,"toolCallID":"c","status":"done"}`:                                                       adapter.HostInvalid,
		`{"kind":"toolCall","turn":1,"toolCallID":"c","status":"completed","title":""}`:                                       adapter.HostInvalid,
		`{"kind":"toolCall","turn":1,"toolCallID":"c","status":"completed","locations":` + many(65, `{"path":"a"}`) + `}`:     adapter.HostInvalid,
		`{"kind":"plan","turn":1,"entries":[{"content":"a","status":"pending"}]}`:                                             "",
		`{"kind":"plan","turn":1,"entries":[{"content":"a","status":"failed"}]}`:                                              adapter.HostInvalid,
		`{"kind":"permissionRequested","turn":1,"permission":"p","title":"T","options":[]}`:                                   adapter.HostInvalid,
		`{"kind":"permissionRequested","turn":1,"permission":"p","title":"T","options":` +
			many(2, `{"id":"a","label":"A","optionKind":"allowOnce"}`) + `}`: adapter.HostInvalid,
		`{"kind":"usage","tokens":{"input":1},"costUsd":0.5}`:                                                                        "",
		`{"kind":"usage","costUsd":-1}`:                                                                                              adapter.HostInvalid,
		`{"kind":"rateLimits","windows":[{"id":"w","usedPercent":100}],"plan":"pro"}`:                                                "",
		`{"kind":"rateLimits","windows":[{"id":"w","usedPercent":101}]}`:                                                             adapter.HostInvalid,
		`{"kind":"rateLimits","windows":[]}`:                                                                                         adapter.HostInvalid,
		`{"kind":"turnEnded","turn":1,"reason":"tired"}`:                                                                             adapter.HostInvalid,
		`{"kind":"notice","level":"fatal","text":"x"}`:                                                                               adapter.HostInvalid,
		`{"kind":"configOptions","configOptions":[` + setting + `]}`:                                                                 "",
		`{"kind":"configOptions","configOptions":[` + setting + `,` + setting + `]}`:                                                 adapter.HostInvalid,
		`{"kind":"configOptions","configOptions":[` + strings.Replace(setting, `"currentValue":"a"`, `"currentValue":"b"`, 1) + `]}`: adapter.HostInvalid,
		`{"kind":"composerItems","items":` + numbered(512, `{"kind":"skill","id":"%d","name":"ok"}`) + `}`:                           "",
		`{"kind":"composerItems","items":` + numbered(513, `{"kind":"skill","id":"%d","name":"ok"}`) + `}`:                           adapter.HostLimit,
		`{"kind":"composerItems","items":` + many(2, `{"kind":"skill","id":"a","name":"ok"}`) + `}`:                                  adapter.HostInvalid,
		`{"kind":"composerItems","turn":0,"items":[]}`:                                                                               adapter.HostInvalid,
		`{"kind":"interactionCapabilities","steering":true}`:                                                                         "",
		`{"kind":"interactionCapabilities","queue":true}`:                                                                            adapter.HostInvalid,
		`{"kind":"questionRequested","turn":1,"request":"r","questions":[` + question + `]}`:                                         "",
		`{"kind":"questionRequested","turn":1,"request":"r","questions":[` + question + `,` + question + `]}`:                        adapter.HostInvalid,
		`{"kind":"questionRequested","turn":1,"request":"r","questions":[{"id":"q","title":"T","text":""}]}`:                         adapter.HostInvalid,
		`{"kind":"inputResolved","turn":1,"input":"i","accepted":false,"code":"private details"}`:                                    adapter.HostInvalid,
		`{"kind":"inputResolved","turn":1,"input":"i","accepted":false,"code":"cancelled","message":"m"}`:                            "",
		`{"kind":"questionAnswered","turn":1,"request":"r"}`:                                                                         adapter.HostInvalid,
	} {
		code := ""
		if _, refused := decodeEvent([]byte(event)); refused != nil {
			if code = refused.Code; strings.Contains(refused.Message, "private") {
				t.Errorf("the refusal repeats the event: %s", refused.Message)
			}
		}
		if code != want {
			t.Errorf("%.200s was refused with %q, want %q", event, code, want)
		}
	}
}

func TestItemsForTheComposer(t *testing.T) {
	good := agents.ComposerItem{
		ID: strings.Repeat("i", 256), Kind: "skill", Name: strings.Repeat("中", 42), Description: strings.Repeat("d", 1024),
		ArgumentHint: strings.Repeat("h", 256), Source: strings.Repeat("s", 64),
	}
	if !good.Valid() {
		t.Fatal("an item at every limit is refused")
	}
	for _, change := range []func(*agents.ComposerItem){
		func(i *agents.ComposerItem) { i.ID = "" }, func(i *agents.ComposerItem) { i.ID += "i" },
		func(i *agents.ComposerItem) { i.Name += "中" }, func(i *agents.ComposerItem) { i.Name = "/a" }, func(i *agents.ComposerItem) { i.Name = "$a" },
		func(i *agents.ComposerItem) { i.Name = "a\u2003b" }, func(i *agents.ComposerItem) { i.Name = "a\x7f" }, func(i *agents.ComposerItem) { i.Name = "" },
		func(i *agents.ComposerItem) { i.Kind = "other" }, func(i *agents.ComposerItem) { i.Description += "d" },
		func(i *agents.ComposerItem) { i.ArgumentHint += "h" }, func(i *agents.ComposerItem) { i.Source += "s" },
	} {
		bad := good
		if change(&bad); bad.Valid() {
			t.Errorf("%+v is accepted", bad)
		}
	}
}

func TestSuggestions(t *testing.T) {
	f := newFixture(t)
	var shared struct{ Items []agents.ComposerItem }
	sharedFixture(t, "composer-v1.json", &shared)
	fromFiles := []agents.ComposerItem{{Kind: "skill", ID: "check", Name: "check", Source: "library"}}
	f.Items = func(agent string) ([]agents.ComposerItem, error) {
		if agent != sample {
			return nil, invalid("agents.unknownAgent", "")
		}
		return fromFiles, nil
	}
	suggest := func(request agents.ComposerSuggestRequest) agents.ComposerSuggestResult {
		t.Helper()
		request.Cursor = len(request.Text)
		answer, err := f.client.ComposerSuggest(t.Context(), request)
		f.ok(err)
		return answer
	}
	id := f.start()
	if answer := suggest(agents.ComposerSuggestRequest{Text: "¥ch", Session: id}); answer.Source != "library" || len(answer.Items) != 1 || answer.Items[0].InsertText != "$check " {
		t.Fatalf("answer = %+v", answer)
	}
	if answer := suggest(agents.ComposerSuggestRequest{Text: "$", Agent: sample}); len(answer.Items) != 1 {
		t.Fatalf("answer = %+v", answer)
	}
	for _, text := range []string{"@file", "/", "plain"} {
		if answer := suggest(agents.ComposerSuggestRequest{Text: text}); answer.Source != "none" || answer.Items == nil || len(answer.Items) != 0 {
			t.Fatalf("%q answers %+v", text, answer)
		}
	}
	for _, request := range []agents.ComposerSuggestRequest{{Text: "/", Agent: "p/other"}, {Text: "/", Agent: "p/other", Session: id}} {
		request.Cursor = 1
		_, err := f.client.ComposerSuggest(t.Context(), request)
		f.refused(err, "agents.unknownAgent")
	}

	f.reports(id, object{"kind": "composerItems", "items": shared.Items})
	f.equal(f.view(id).Header.ComposerItems, shared.Items)
	var names []string
	var spans [][][2]int
	for _, item := range suggest(agents.ComposerSuggestRequest{Text: "/rev", Session: id}).Items {
		names, spans = append(names, item.Name), append(spans, item.MatchSpans)
	}
	f.equal(names, list{"review", "zReview", "r-e-v"})
	f.equal(spans, json.RawMessage(`[[[0,3]],[[1,4]],[[0,1],[2,3],[4,5]]]`))
	if item := suggest(agents.ComposerSuggestRequest{Text: "¥检c", Session: id, Limit: 1}).Items[0]; item.InsertText != "$检查Changes " || !slices.Equal(item.MatchSpans, [][2]int{{0, 3}, {6, 7}}) {
		t.Fatalf("item = %+v", item)
	}

	var many []agents.ComposerItem
	for i := range 60 {
		many = append(many, agents.ComposerItem{Kind: "skill", ID: fmt.Sprint(i), Name: fmt.Sprintf("item%02d", 59-i)})
	}
	many = append(many, agents.ComposerItem{Kind: "skill", ID: "b", Name: "Ünit"}, agents.ComposerItem{Kind: "mcp", ID: "a", Name: "Ünit"}, agents.ComposerItem{Kind: "skill", ID: "a", Name: "Ünit"})
	f.reports(id, object{"kind": "composerItems", "items": many})
	if items := suggest(agents.ComposerSuggestRequest{Text: "$", Session: id}).Items; len(items) != maxSuggestions || items[0].Name != "item00" || items[49].Name != "item49" {
		t.Fatalf("items = %+v", items)
	}
	items := suggest(agents.ComposerSuggestRequest{Text: "$ü", Session: id}).Items
	if len(items) != 3 || items[0].Kind+items[0].ID+items[1].Kind+items[1].ID+items[2].Kind+items[2].ID != "skillaskillbmcpa" || items[0].MatchSpans[0] != [2]int{0, 2} {
		t.Fatalf("items = %+v", items)
	}
	// Having nothing to offer is an answer too.
	f.reports(id, object{"kind": "composerItems", "items": list{}})
	if answer := suggest(agents.ComposerSuggestRequest{Text: "$", Session: id}); answer.Source != "session" || len(answer.Items) != 0 {
		t.Fatalf("answer = %+v", answer)
	}
}

func TestReportedRateLimitsAreKept(t *testing.T) {
	f := newFixture(t)
	var kept []string
	f.KeepRateLimits = func(plugin, agent string, windows []agents.RateWindow, plan string) {
		kept = append(kept, plugin+"/"+agent+" "+windows[0].ID+" "+plan)
	}
	id := f.start()
	f.reports(id, object{"kind": "rateLimits", "windows": list{object{"id": "week", "usedPercent": 40}}, "plan": "pro"})
	if !slices.Equal(kept, []string{sample + " week pro"}) || f.view(id).Header.RatePlan != "pro" {
		t.Fatalf("kept %q", kept)
	}
}

func TestCuttingLines(t *testing.T) {
	var l lines
	for _, step := range []struct {
		text string
		want []string
	}{
		{"a", nil}, {"b\r\nc\n\nd\xff", []string{"ab", "c", ""}}, {"\n", []string{"d\uFFFD"}},
		{strings.Repeat("x", maxWriteBytes), nil}, {"y", nil}, {"still\nnext\n", []string{"next"}}, {"tail", nil},
	} {
		if got := l.take(step.text); !slices.Equal(got, step.want) {
			t.Fatalf("got %q, want %q", got, step.want)
		}
	}
	if l.lost() != 1 || l.lost() != 0 || !slices.Equal(l.end(), []string{"tail"}) || l.end() != nil {
		t.Fatal("the end is wrong")
	}
}
