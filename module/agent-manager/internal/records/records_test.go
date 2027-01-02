package records

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter/adaptertest"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	testPlugin = "io.example.agent"
	testKey    = testPlugin + "/sample"
	started    = 1_796_000_000_000
)

// line is what the sample agent writes: a message, a call or a thread of the session of its file.
type line struct {
	Role, Text, Title, Model, Thread string
	Input, Output                    uint64
	Limit                            float64
}

// sample is the plugin of an agent, and records over it. The lines of a file are lines, and the name
// of the file is the ID of its session.
type sample struct {
	*Records
	t         *testing.T
	plugins   *adapter.Plugins
	config    agents.RecordsConfig
	root      string
	functions map[string]func(params json.RawMessage) (any, error)
	asked     map[string]int
	failures  []string
	// agent is what the plugin declares.
	agent map[string]any
}

func newSample(t *testing.T, source map[string]any) *sample {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &sample{t: t, root: filepath.Join(base, "home", "sessions"), asked: map[string]int{}}
	s.config = agents.RecordsConfig{CacheDirectory: filepath.Join(base, "cache"), DataDirectory: filepath.Join(base, "data"), UserHome: filepath.Join(base, "home")}
	for _, directory := range []string{s.root, s.config.CacheDirectory} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s.functions = map[string]func(json.RawMessage) (any, error){"scan": scanLines, "read": readLines}
	s.plugins = adapter.New(s.call)
	s.Records = s.open()
	declared := map[string]any{"id": "sessions", "roots": []string{"${userHome}/sessions"}, "include": []string{"*.jsonl"}, "format": "jsonLines", "scan": "scan", "read": "read"}
	for name, value := range source {
		declared[name] = value
	}
	s.agent = map[string]any{
		"id": "sample", "displayName": "Sample", "sessionSources": []any{declared},
		"terminal": map[string]any{"resumeArguments": []string{"--resume", "${sessionID}"}},
		"usage":    map[string]any{"rateLimits": "limits", "exchangeRates": "rates", "customPrices": true, "rateLimitAlerts": true},
	}
	s.grant(agents.PermissionRun, agents.PermissionReadSessions)
	return s
}

func (s *sample) grant(permissions ...string) {
	s.t.Helper()
	s.plugins.Configure([]*adapter.Plugin{adaptertest.Declare(s.t, testPlugin, permissions, s.agent)})
}

// open is Lithe after a start.
func (s *sample) open() *Records {
	s.t.Helper()
	r := New(nil, s.plugins, func(operation string, err error) { s.failures = append(s.failures, operation+": "+err.Error()) })
	if err := r.Execute(s.t.Context(), "agentSessions.configure", s.config, nil); err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { r.place.Load().store.Close() })
	return r
}

func (s *sample) call(plugin, function string, params, result any, _ time.Duration) error {
	work := s.functions[function]
	if plugin != testPlugin || work == nil {
		return &adapter.Failure{Code: adapter.Unavailable, Message: "no such function"}
	}
	if params == nil {
		return nil
	}
	s.asked[function]++
	encoded, err := json.Marshal(params)
	if err != nil {
		return err
	}
	answer, err := work(encoded)
	if err != nil {
		return err
	}
	return agents.ConvertJSON(answer, result)
}

func (s *sample) write(name string, lines ...line) string {
	s.t.Helper()
	path := filepath.Join(s.root, name)
	if err := os.WriteFile(path, []byte(encodeLines(lines...)), 0o600); err != nil {
		s.t.Fatal(err)
	}
	return path
}

func encodeLines(lines ...line) string {
	var text strings.Builder
	for _, line := range lines {
		data, _ := json.Marshal(line)
		text.Write(append(data, '\n'))
	}
	return text.String()
}

func (s *sample) sync() agents.SyncReport {
	s.t.Helper()
	return run[agents.SyncReport](s, "agentSessions.sync", target{testPlugin, "sample"})
}

// run runs a command that must succeed.
func run[A any](s *sample, command string, payload any) (answer A) {
	s.t.Helper()
	if err := s.Execute(s.t.Context(), command, payload, &answer); err != nil {
		s.t.Fatalf("%s: %v", command, err)
	}
	return answer
}

// refused runs a command that must fail, and answers the name of its refusal.
func (s *sample) refused(command string, payload any) string {
	s.t.Helper()
	err := s.Execute(s.t.Context(), command, payload, &json.RawMessage{})
	if err == nil {
		s.t.Fatalf("%s did not fail", command)
	}
	return detailsOf(err)
}

func scanLines(params json.RawMessage) (any, error) {
	var request struct {
		Path  string
		Lines []scanLine
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	type object = map[string]any
	id := strings.TrimSuffix(filepath.Base(request.Path), ".jsonl")
	found, calls, spans, threads := []any{}, []any{}, []any{}, []any{}
	answer := object{}
	for _, raw := range request.Lines {
		var line line
		if err := json.Unmarshal([]byte(raw.Text), &line); err != nil {
			return nil, err
		}
		at, span := started+int64(raw.Offset), object{"start": raw.Offset, "end": raw.Offset + uint64(raw.Length)}
		session := object{"sessionID": id, "cwd": "/work/it's", "startedAtMs": at, "updatedAtMs": at}
		if line.Title != "" && line.Thread == "" {
			session["titleRange"] = span
		}
		found = append(found, session)
		if line.Thread != "" && line.Model == "" {
			threads = append(threads, object{"sessionID": id, "threadID": line.Thread, "startedAtMs": at, "titleRange": span})
		} else if line.Text != "" {
			spans = append(spans, object{"sessionID": id, "atMs": at, "range": span, "text": line.Text})
		}
		if line.Model != "" {
			call := object{"key": fmt.Sprint(id, raw.Offset), "sessionID": id, "model": line.Model, "startedAtMs": at, "range": span, "promptRange": object{"start": 0, "end": request.Lines[0].Length},
				"tokens": object{"input": line.Input, "output": line.Output}}
			if line.Thread != "" {
				call["threadID"] = line.Thread
			}
			calls = append(calls, call)
		}
		if line.Limit != 0 {
			answer["rateLimits"] = object{"atMs": at, "windows": []any{object{"id": "week", "usedPercent": line.Limit}}}
		}
	}
	answer["sessions"], answer["calls"], answer["spans"], answer["threads"] = found, calls, spans, threads
	return answer, nil
}

func readLines(params json.RawMessage) (any, error) {
	var request struct {
		Mode  string
		Items []readItem
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	items := []any{}
	for _, item := range request.Items {
		messages, title := []any{}, ""
		for _, raw := range item.Lines {
			var line line
			if err := json.Unmarshal([]byte(raw), &line); err != nil {
				return nil, err
			}
			if title += line.Title; line.Role != "" {
				messages = append(messages, map[string]any{"role": line.Role, "text": line.Text, "atMs": started})
			}
		}
		if request.Mode == "titles" {
			items = append(items, map[string]any{"title": title})
		} else {
			items = append(items, map[string]any{"messages": messages})
		}
	}
	return map[string]any{"items": items}, nil
}

var exportLabels = agents.ExportLabels{Untitled: "Untitled", Agent: "Agent", Session: "Session", Directory: "Directory", Started: "Started", LastActive: "Last active", TimeZone: "Time zone",
	User: "User", Assistant: "Assistant", Tool: "Tool", Failed: "failed", EarlierOmitted: "earlier", LaterOmitted: "later"}

func TestASessionIsReadThroughItsPlugin(t *testing.T) {
	s := newSample(t, nil)
	path := s.write("one.jsonl",
		line{Role: "user", Text: "fix the gate", Title: "Gate"},
		line{Role: "assistant", Text: "the gate works", Model: "m-1", Input: 60, Output: 40},
		line{Thread: "helper", Title: "Look around"},
		line{Thread: "helper", Model: "m-2", Input: 5, Output: 5},
	)
	if report := s.sync(); report.FilesRead != 1 || report.Calls != 2 || report.FilesFailed != 0 {
		t.Fatalf("synced %+v", report)
	}
	if report := s.sync(); report.FilesUnchanged != 1 || report.FilesRead != 0 {
		t.Fatalf("synced again %+v", report)
	}
	listed := run[agents.SessionList](s, "agentSessions.list", agents.ListQuery{Titles: true, Counts: true})
	if len(listed.Sessions) != 1 || listed.Total != 1 || listed.Sessions[0].Title != "Gate" || listed.Sessions[0].Path != path || listed.Sessions[0].AgentID != "sample" {
		t.Fatalf("listed %+v", listed)
	}
	session := listed.Sessions[0]

	hits := run[struct{ Hits []agents.SearchHit }](s, "agentSessions.search", agents.SearchQuery{Text: "works gate", Snippets: true}).Hits
	if len(hits) != 1 || hits[0].Snippet != "the gate works" || !reflect.DeepEqual(hits[0].SnippetMatches, [][2]int{{4, 8}, {9, 14}}) {
		t.Fatalf("found %+v", hits)
	}
	read := run[agents.ReadResult](s, "agentSessions.read", readRequest{testKey, path, hits[0].Range})
	if len(read.Messages) != 1 || read.Messages[0].Text != "the gate works" || read.End != hits[0].Range.End {
		t.Fatalf("read %+v", read)
	}
	page := run[agents.RecordPage](s, "agentSessions.page", map[string]any{
		"agent": testKey, "path": path, "size": session.ReadBytes, "generation": session.Generation, "cursor": session.ReadBytes, "direction": "before"})
	if len(page.Messages) != 2 || page.Start != 0 || page.End != session.ReadBytes || page.Changed {
		t.Fatalf("page %+v", page)
	}

	stats := run[agents.Stats](s, "agentSessions.stats", agents.StatsQuery{GroupBy: "model", OrderBy: "tokens", Limit: 1})
	if len(stats.Summaries) != 1 || stats.TotalSummaries != 2 || stats.Summaries[0].Key.Model != "m-1" || stats.Summaries[0].Tokens.Total() != 100 {
		t.Fatalf("stats %+v", stats)
	}
	calls := run[agents.CallList](s, "agentSessions.calls", agents.CallsQuery{Limit: 1, Offset: 1, Previews: true})
	if calls.Total != 2 || len(calls.Calls) != 1 || calls.Calls[0].Call.Model != "m-1" || calls.Calls[0].PromptPreview != "fix the gate" || calls.Calls[0].Context.Tokens != 60 {
		t.Fatalf("calls %+v", calls)
	}
	of := sessionRequest{testKey, "one"}
	threads := run[agents.Subagents](s, "agentSessions.subagents", of).Subagents
	if len(threads) != 1 || threads[0].Title != "Look around" || threads[0].Usage.Calls != 1 || len(threads[0].Calls) != 1 {
		t.Fatalf("subagents %+v", threads)
	}
	exported := run[agents.Exported](s, "agentSessions.export", agents.ExportQuery{Agent: testKey, SessionID: "one", Labels: exportLabels, UTCOffsetSeconds: -34200})
	want := "# Gate\n\n- Agent: Sample (`io.example.agent/sample`)\n- Session: `one`\n- Directory: `/work/it's`\n"
	if exported.Messages != 2 || !strings.HasPrefix(exported.Markdown, want) || !strings.Contains(exported.Markdown, "- Time zone: UTC-09:30\n") || !strings.HasSuffix(exported.Markdown, "\n\nthe gate works\n") {
		t.Fatalf("exported %+v", exported)
	}

	run[nothing](s, "agentSessions.archive", map[string]any{"agent": testKey, "sessionID": "one", "archived": true})
	s.Records = s.open()
	for archived, count := range map[string]int{"hide": 0, "only": 1, "include": 1} {
		if found := run[agents.SessionList](s, "agentSessions.list", agents.ListQuery{Archived: archived}).Sessions; len(found) != count {
			t.Errorf("%s after a restart lists %+v", archived, found)
		}
	}
	if s.failures != nil {
		t.Errorf("failures %v", s.failures)
	}
}

// Nothing of an agent the user did not let Lithe read may be answered, not even what the cache has.
func TestAWithdrawnGrantHidesTheRecords(t *testing.T) {
	s := newSample(t, nil)
	path := s.write("one.jsonl", line{Role: "user", Text: "secret", Model: "m-1", Input: 1, Output: 1})
	s.sync()
	s.grant(agents.PermissionRun)
	asked := s.asked["read"]
	if found := run[agents.SessionList](s, "agentSessions.list", agents.ListQuery{Titles: true, Counts: true}); len(found.Sessions) != 0 || found.Total != 0 {
		t.Errorf("listed %+v", found)
	}
	if found := run[agents.CallList](s, "agentSessions.calls", agents.CallsQuery{Limit: 5}); found.Total != 0 {
		t.Errorf("calls %+v", found)
	}
	if found := run[agents.Stats](s, "agentSessions.stats", agents.StatsQuery{GroupBy: "all"}); len(found.Summaries) != 0 {
		t.Errorf("stats %+v", found)
	}
	for command, payload := range map[string]any{
		"agentSessions.sync":      target{testPlugin, "sample"},
		"agentSessions.read":      readRequest{testKey, path, agents.ByteRange{End: 1}},
		"agentSessions.subagents": sessionRequest{testKey, "one"},
	} {
		if got := s.refused(command, payload); got != "agentSessions.readNotGranted" {
			t.Errorf("%s was refused as %q", command, got)
		}
	}
	if s.asked["read"] != asked {
		t.Error("the plugin was asked to read")
	}
}

func TestPathsOutsideTheSourcesAreNotRead(t *testing.T) {
	s := newSample(t, nil)
	outside := filepath.Join(s.config.UserHome, "private.jsonl")
	if err := os.WriteFile(outside, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, filepath.Join(s.root, "..", "private.jsonl")} {
		if got := s.refused("agentSessions.read", readRequest{testKey, path, agents.ByteRange{End: 2}}); got != "agentSessions.outsideSources" {
			t.Errorf("reading %s was refused as %q", path, got)
		}
	}
}

func TestAnswersWithUnknownFieldsAreRefused(t *testing.T) {
	s := newSample(t, nil)
	s.write("one.jsonl", line{Role: "user", Text: "hello"})
	s.functions["scan"] = func(json.RawMessage) (any, error) {
		return map[string]any{"sessions": []any{}, "calls": []any{}, "spans": []any{}, "surprise": 1}, nil
	}
	if report := s.sync(); report.FilesFailed != 1 || report.BytesRead != 0 || len(s.failures) != 1 {
		t.Fatalf("synced %+v, failures %v", report, s.failures)
	}
}

func TestTheUserSettingsOutliveARestart(t *testing.T) {
	s := newSample(t, nil)
	s.write("one.jsonl", line{Role: "user", Text: "hi", Model: "m-1", Input: 1_000_000, Limit: 70})
	s.sync()
	of := target{testPlugin, "sample"}
	run[nothing](s, "agentUsage.setPrice", map[string]any{"pluginID": of.PluginID, "agentID": of.AgentID, "model": "m-1", "price": agents.Price{Input: 3, Output: 4}})
	run[nothing](s, "agentUsage.setAlert", map[string]any{"pluginID": of.PluginID, "agentID": of.AgentID, "window": "week", "thresholds": []int{90, 60}})
	s.functions["rates"] = func(json.RawMessage) (any, error) {
		return map[string]any{"rates": map[string]float64{"CNY": 7}}, nil
	}
	run[json.RawMessage](s, "agentUsage.refreshExchangeRates", map[string]any{"pluginID": of.PluginID, "agentID": of.AgentID, "currencies": []string{"CNY"}})
	run[nothing](s, "agentUsage.setCurrency", map[string]any{"currency": "CNY"})
	if got := s.refused("agentUsage.setCurrency", map[string]any{"currency": "EUR"}); got == "" {
		t.Error("a currency without a rate was not refused by name")
	}
	s.KeepRateLimits(testPlugin, "sample", []agents.RateWindow{{ID: "week", UsedPercent: 95}}, "pro")

	s.Records = s.open()
	kept := run[agents.UsageSettings](s, "agentUsage.read", map[string]any{})
	if kept.Currency != "CNY" || len(kept.ExchangeRates) != 1 || len(kept.Agents) != 1 || kept.Agents[0].Prices[0].Input != 3 || !reflect.DeepEqual(kept.Agents[0].Alerts[0].Thresholds, []uint8{60, 90}) {
		t.Fatalf("kept %+v", kept)
	}
	stats := run[agents.Stats](s, "agentSessions.stats", agents.StatsQuery{GroupBy: "all"})
	if cost := stats.Summaries[0].Cost; cost == nil || cost.USD != 3 {
		t.Errorf("costs %+v", stats.Summaries[0].Cost)
	}
	if limits := stats.RateLimits; len(limits) != 1 || limits[0].Windows[0].UsedPercent != 95 || limits[0].Plan != "pro" || limits[0].Windows[0].Alert == nil {
		t.Errorf("limits %+v", limits)
	}
	history := run[rateHistories](s, "agentUsage.rateLimitHistory", of).Windows
	if len(history) != 1 || len(history[0].Points) != 2 {
		t.Errorf("history %+v", history)
	}
}

// A settings file nobody can read is set aside, for the user to rescue, and not overwritten.
func TestUnreadableSettingsAreSetAside(t *testing.T) {
	s := newSample(t, nil)
	run[nothing](s, "agentUsage.setGateway", map[string]any{"provider": "router", "gateway": true})
	files, err := filepath.Glob(filepath.Join(s.config.DataDirectory, "usage-settings.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if err := os.WriteFile(files[0], []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Records = s.open()
	run[nothing](s, "agentUsage.setGateway", map[string]any{"provider": "other", "gateway": true})
	aside, err := filepath.Glob(filepath.Join(s.config.DataDirectory, "*.unreadable.json"))
	if err != nil || len(aside) != 1 {
		t.Fatal(aside, err)
	}
	if data, err := os.ReadFile(aside[0]); err != nil || string(data) != "{broken" {
		t.Errorf("set aside %q, %v", data, err)
	}
	if kept := run[agents.UsageSettings](s, "agentUsage.read", map[string]any{}); !reflect.DeepEqual(kept.Gateways, []string{"other"}) {
		t.Errorf("kept %+v", kept)
	}
}

func TestConvertedFilesAreReadLikeAnyOther(t *testing.T) {
	for name, paged := range map[string]bool{"at once": false, "in pages": true} {
		t.Run(name, func(t *testing.T) {
			s := newSample(t, map[string]any{"include": []string{"*.db"}, "convert": "convert", "paged": paged})
			if err := os.WriteFile(filepath.Join(s.root, "store.db"), []byte("binary"), 0o600); err != nil {
				t.Fatal(err)
			}
			one, two := encodeLines(line{Role: "user", Text: "first words", Title: "One"}), encodeLines(line{Role: "user", Text: "second words", Title: "Two"})
			var known map[string]string
			changed := false
			s.functions["convert"] = func(params json.RawMessage) (any, error) {
				type object = map[string]any
				if !paged {
					files := []any{object{"name": "one.jsonl", "content": one}}
					if !changed {
						files = append(files, object{"name": "two.jsonl", "content": two})
					}
					return object{"files": files}, nil
				}
				var request struct {
					Known  map[string]string
					Cursor string
				}
				if err := json.Unmarshal(params, &request); err != nil {
					return nil, err
				}
				if request.Cursor != "" {
					return object{"files": []any{object{"name": "two.jsonl", "content": two}}}, nil
				}
				if known = request.Known; changed {
					return object{"files": []any{object{"name": "one.jsonl", "unchanged": true}}}, nil
				}
				return object{"files": []any{object{"name": "one.jsonl", "content": one}}, "nextCursor": "2"}, nil
			}
			titles := func() (found []string) {
				for _, session := range run[agents.SessionList](s, "agentSessions.list", agents.ListQuery{Titles: true}).Sessions {
					found = append(found, session.Title)
				}
				return found
			}
			if report := s.sync(); report.FilesRead != 2 || len(titles()) != 2 {
				t.Fatalf("synced %+v, listed %v", report, titles())
			}
			changed = true
			if report := s.sync(); report.FilesUnchanged != 1 || report.FilesRemoved != 1 {
				t.Fatalf("synced again %+v", report)
			}
			if paged && (len(known) != 2 || known["one.jsonl"] != digestOf(one)) {
				t.Errorf("the converter was told %v", known)
			}
			if got := titles(); !reflect.DeepEqual(got, []string{"One"}) {
				t.Errorf("listed %v", got)
			}
			files, err := filepath.Glob(filepath.Join(s.place.Load().convertedFiles(testKey), "*", "*", "*.jsonl"))
			if err != nil || len(files) != 1 {
				t.Errorf("left %v, %v", files, err)
			}
			run[forgotten](s, "agentSessions.forget", target{testPlugin, "sample"})
			if files, _ = filepath.Glob(filepath.Join(s.place.Load().convertedFiles(testKey), "*", "*", "*.jsonl")); files != nil {
				t.Errorf("forgetting left %v", files)
			}
		})
	}
}

func TestConvertersCannotNameFilesElsewhere(t *testing.T) {
	for _, name := range []string{"../x.jsonl", "a/b.jsonl", ".hidden.jsonl", "x.txt", "CON.jsonl", ""} {
		if err := checkConverted([]convertedFile{{name, "{}\n"}}); detailsOf(err) != "agentSessions.invalidConversion" {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, content := range []string{"", "{}", "{}\nnope\n", "\n"} {
		if err := checkConverted([]convertedFile{{"x.jsonl", content}}); detailsOf(err) != "agentSessions.invalidConversion" {
			t.Errorf("content %q: %v", content, err)
		}
	}
	if err := checkConverted([]convertedFile{{"x.jsonl", "{}\n"}, {"X.jsonl", "{}\n"}}); err == nil {
		t.Error("two names that are one on some disks were accepted")
	}
}

func TestResumeCommandsAreQuoted(t *testing.T) {
	posix, power := shellOf("darwin"), shellOf("windows")
	for _, test := range []struct {
		shell     shell
		directory string
		words     []string
		want      string
	}{
		{posix, "", []string{"/bin/sample", "--resume", "a1"}, "/bin/sample --resume a1"},
		{posix, "/work/it's", []string{"=ls", "%1", ""}, `cd '/work/it'\''s' && '=ls' '%1' ''`},
		{posix, "", []string{"a\nb"}, ""},
		{power, `C:\it's`, []string{`C:\x.exe`, "--resume", "0x10"}, `Set-Location -LiteralPath 'C:\it''s'; & 'C:\x.exe' --resume '0x10'`},
		{power, "", []string{`a"b`}, ""},
	} {
		if got := test.shell.commandLine(test.directory, test.words); got != test.want {
			t.Errorf("%s %q: %s, want %s", test.shell.name, test.words, got, test.want)
		}
	}
	for id, want := range map[string]bool{"a-1.b:c": true, "-x": false, "a b": false, "$(x)": false, "": false} {
		if resumable(id) != want {
			t.Errorf("resumable(%q) = %v", id, !want)
		}
	}
}

func TestExportedTextIsCutAndQuoted(t *testing.T) {
	for text, want := range map[string]string{"plain": "`plain`", "echo `date`": "`` echo `date` ``", "a\nb": "`a b`"} {
		if got := codeSpan(text); got != want {
			t.Errorf("codeSpan(%q) = %q", text, got)
		}
	}
	if got := fit("line one\nline two\n", 12); got != "line on …\n" {
		t.Errorf("fit = %q", got)
	}
	if got := clip("一二三四五", 10); got != "一二三" {
		t.Errorf("clip = %q", got)
	}
	words := markdown{exportLabels, time.UTC}
	blocks := func() []string { return []string{"\nfirst\n", "\nsecond\n", "\nthird\n"} }
	if got := words.assemble("# T\n", blocks(), false, 27, false); got.Markdown != "# T\n\nfirst\n\n*later*\n" || got.Messages != 1 || !got.Truncated {
		t.Errorf("kept from the start %+v", got)
	}
	if got := words.assemble("# T\n", blocks(), true, 29, false); got.Markdown != "# T\n\n*earlier*\n\nthird\n" {
		t.Errorf("kept from the end %+v", got)
	}
	folded := foldTools([]agents.RecordedMessage{
		{Role: "thought", Text: "hm"}, {Role: "tool", ToolCallID: "1", ToolName: "Bash", Command: "make\ntest"}, {Role: "tool", ToolCallID: "1", Status: "failed", Text: "output"},
	})
	if len(folded) != 1 || words.toolLine(folded[0]) != "`Bash` `make…` (failed)" {
		t.Errorf("folded %+v as %q", folded, words.toolLine(folded[0]))
	}
}

// other answers what is none of the records' business.
type other struct{ commands []string }

func (o *other) Execute(_ context.Context, command string, _, _ any) error {
	o.commands = append(o.commands, command)
	return nil
}

func TestOtherCommandsGoToCore(t *testing.T) {
	core := &other{}
	r := New(core, adapter.New(nil), nil)
	if err := r.Execute(t.Context(), "agents.start", nil, nil); err != nil || !reflect.DeepEqual(core.commands, []string{"agents.start"}) {
		t.Fatal(core.commands, err)
	}
	var refused *coreapi.Error
	if err := r.Execute(t.Context(), "agentSessions.list", 5, nil); !errors.As(err, &refused) || refused.Code != coreapi.CodeInvalidRequest {
		t.Errorf("a payload of another type: %v", err)
	}
	if err := r.Execute(t.Context(), "agentSessions.sync", target{"a", "b"}, nil); detailsOf(err) == "" {
		t.Errorf("before it is configured: %v", err)
	}
}

func TestModelAliasesPersistAndPriceCalls(t *testing.T) {
	s := newSample(t, nil)
	pricesPath := filepath.Join(t.TempDir(), "prices.json")
	if err := os.WriteFile(pricesPath, []byte(`{"openai":{"models":{"gpt-6.3-astra":{"name":"GPT-6.3 Astra","cost":{"input":2,"output":10}}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.config.PricesFile = pricesPath
	run[agents.RecordsConfigured](s, "agentSessions.configure", s.config)

	s.write("s1.jsonl", line{Role: "user", Text: "hello", Title: "Hello", Model: "group/astra", Input: 1_000_000, Output: 1_000_000})
	run[agents.SyncReport](s, "agentSessions.sync", target{testPlugin, "sample"})

	before := run[agents.CallList](s, "agentSessions.calls", agents.CallsQuery{Limit: 10})
	if len(before.Calls) != 1 || before.Calls[0].Call.Model != "group/astra" || before.Calls[0].Cost != nil {
		t.Fatalf("before alias = %+v", before.Calls)
	}

	run[nothing](s, "agentUsage.setModelAlias", map[string]any{"requested": "group/astra", "model": "gpt-6.3-astra"})

	settings := run[agents.UsageSettings](s, "agentUsage.read", map[string]any{})
	if len(settings.ModelAliases) != 1 || settings.ModelAliases[0] != (agents.ModelAlias{Requested: "group/astra", Model: "gpt-6.3-astra"}) {
		t.Fatalf("aliases = %+v", settings.ModelAliases)
	}
	if len(settings.Catalog) != 1 || settings.Catalog[0] != (agents.CatalogModel{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra"}) {
		t.Fatalf("catalog = %+v", settings.Catalog)
	}

	after := run[agents.CallList](s, "agentSessions.calls", agents.CallsQuery{Limit: 10})
	if len(after.Calls) != 1 || after.Calls[0].Call.RequestedModel != "group/astra" || after.Calls[0].Call.Model != "gpt-6.3-astra" || after.Calls[0].Cost == nil || after.Calls[0].Cost.USD != 12 {
		t.Fatalf("after alias = %+v", after.Calls)
	}

	// Reload from disk and verify persistence.
	s.Records = s.open()
	reloaded := run[agents.UsageSettings](s, "agentUsage.read", map[string]any{})
	if len(reloaded.ModelAliases) != 1 || reloaded.ModelAliases[0].Model != "gpt-6.3-astra" {
		t.Fatalf("reloaded aliases = %+v", reloaded.ModelAliases)
	}

	// Removing alias restores original state.
	run[nothing](s, "agentUsage.setModelAlias", map[string]any{"requested": "group/astra", "model": ""})
	cleared := run[agents.UsageSettings](s, "agentUsage.read", map[string]any{})
	if len(cleared.ModelAliases) != 0 {
		t.Fatalf("cleared aliases = %+v", cleared.ModelAliases)
	}
}
