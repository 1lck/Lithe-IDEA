package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

func TestMarkdownStatsMatchesSharedContractCases(t *testing.T) {
	type statsExpected struct {
		CJKChars        int `json:"cjkChars"`
		EnglishWords    int `json:"englishWords"`
		Chars           int `json:"chars"`
		CharsWithSpaces int `json:"charsWithSpaces"`
		Paragraphs      int `json:"paragraphs"`
		Lines           int `json:"lines"`
		CodeLines       int `json:"codeLines"`
		ReadMinutes     int `json:"readMinutes"`
	}
	type statsCase struct {
		Name     string        `json:"name"`
		Source   string        `json:"source"`
		Expected statsExpected `json:"expected"`
	}

	cases := []statsCase{
		{
			Name:   "empty",
			Source: "",
		},
		{
			Name:     "whitespace_only",
			Source:   "  \n\t\n\r\n",
			Expected: statsExpected{Lines: 3},
		},
		{
			Name:     "front_matter_excluded",
			Source:   "---\ntitle: Hello 世界\ntags:\n  - rust\n---\n\n你好 world\n",
			Expected: statsExpected{2, 1, 7, 8, 1, 7, 0, 1},
		},
		{
			Name:     "unclosed_front_matter_preserved",
			Source:   "---\n正文保留\n",
			Expected: statsExpected{4, 0, 4, 4, 1, 2, 0, 1},
		},
		{
			Name:     "mixed_cjk_english_punctuation_and_emoji",
			Source:   "中文写作 don't cross-platform v1.2 🙂。\n",
			Expected: statsExpected{4, 3, 29, 33, 1, 1, 0, 1},
		},
		{
			Name:     "markup_links_images_and_inline_code",
			Source:   "# 标题 Title\n\n**加粗** *italic* ~~del~~ ==mark== [链接文字](https://example.com/a_(b)) ![图注](img.png) `let x = 1;` end\n",
			Expected: statsExpected{10, 5, 31, 38, 1, 3, 0, 1},
		},
		{
			Name:     "fenced_and_indented_code_excluded",
			Source:   "第一段\n\n```go\nfunc main() { println(\"中文\") }\n```\n\n    indented code line\n\n第二段\n",
			Expected: statsExpected{6, 0, 6, 6, 2, 9, 4, 1},
		},
		{
			Name:     "unclosed_fence_and_comments",
			Source:   "<!-- 注释里不计字\nstill comment -->\n正文\n\n~~~\nnever closed\n",
			Expected: statsExpected{2, 0, 2, 2, 1, 6, 2, 1},
		},
		{
			Name:     "lists_quotes_rules_and_crlf",
			Source:   "> 引用段\r\n\r\n- [ ] 任务一\r\n- [x] 任务二\r\n\r\n---\r\n\r\n[ref]: https://example.com\r\n",
			Expected: statsExpected{9, 0, 9, 9, 3, 8, 0, 1},
		},
	}

	if dir := os.Getenv("LITHE_CORE_RUST_DIR"); dir != "" {
		fixturePath := filepath.Join(dir, "rust", "fixtures", "editor", "markdown-stats-v1.json")
		if raw, err := os.ReadFile(fixturePath); err != nil {
			t.Fatalf("read requested Core fixture: %v", err)
		} else {
			var decoded struct {
				Cases []statsCase `json:"cases"`
			}
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("decode Core fixture %s: %v", fixturePath, err)
			}
			cases = decoded.Cases
		}
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			got := computeMarkdownStatsString(tc.Source)
			checkStats := func(label string, s docStats) {
				t.Helper()
				if s.cjkChars != tc.Expected.CJKChars ||
					s.englishWords != tc.Expected.EnglishWords ||
					s.chars != tc.Expected.Chars ||
					s.charsWithSpaces != tc.Expected.CharsWithSpaces ||
					s.paragraphs != tc.Expected.Paragraphs ||
					s.lines != tc.Expected.Lines ||
					s.codeLines != tc.Expected.CodeLines ||
					s.readMins != tc.Expected.ReadMinutes {
					t.Fatalf("%s mismatch:\n got=%+v\nwant=%+v", label, s, tc.Expected)
				}
			}
			checkStats("string", got)

			ropeGot, ok := computeMarkdownStatsRope(context.Background(), rope.FromString(tc.Source))
			if !ok {
				t.Fatal("rope stats unexpectedly cancelled")
			}
			checkStats("rope", ropeGot)

			var byteScanner mdStatsScanner
			for i := 0; i < len(tc.Source); i++ {
				byteScanner.feedString(tc.Source[i : i+1])
			}
			checkStats("1-byte", byteScanner.finish())
		})
	}
}

func TestMarkdownStatsRopeHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := computeMarkdownStatsRope(ctx, rope.FromString("hello 世界\n")); ok {
		t.Fatal("expected cancelled context to abort stats scan")
	}
}

func TestSettingsViewPersistsFocusAndTypewriterModes(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &module{settings: store, windows: map[*previewWindow]struct{}{}}
	if _, err := m.settingsView(&lithe.ViewEvent{Kind: lithe.ViewChange, Node: settingFocusMode, Value: true, Language: "zh-Hans"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.settingsView(&lithe.ViewEvent{Kind: lithe.ViewChange, Node: settingTypewriterMode, Value: true, Language: "zh-Hans"}, nil); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadSettingsStore(filepath.Dir(store.path))
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.get()
	if !got.FocusMode || !got.TypewriterMode {
		t.Fatalf("persisted modes = %+v, want both true", got)
	}

	res, err := m.settingsView(&lithe.ViewEvent{Kind: lithe.ViewOpen, Language: "zh-Hans"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"专注模式", "打字机模式", tr(i18n.Chinese, "settings.focusModeHelp"), tr(i18n.Chinese, "settings.typewriterModeHelp")} {
		encoded, _ := json.Marshal(want)
		needle := strings.Trim(string(encoded), `"`)
		if !strings.Contains(text, needle) {
			t.Fatalf("settings view missing %q", want)
		}
	}
}

func TestStatsSchedulerCoalescesAndCancelsOnClose(t *testing.T) {
	done := make(chan struct{}, 8)
	w := &previewWindow{
		loaded:    true,
		docSeq:    1,
		rawSource: "你好 world",
		statsDebounce: func(int) time.Duration {
			return 0
		},
	}
	w.statsJob.onDone = func() {
		select {
		case done <- struct{}{}:
		default:
		}
	}
	defer w.closeStats()

	w.scheduleStats(true)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial async stats")
	}
	got := w.pollStats()
	if !got.ready || got.cjkChars != 2 || got.englishWords != 1 || got.paragraphs != 1 {
		t.Fatalf("unexpected initial stats: %+v", got)
	}

	w.docSeq++
	w.rawSource = "新内容 updated"
	w.scheduleStats(true)
	w.close()
	got = w.pollStats()
	if got.cjkChars != 2 {
		t.Fatalf("closed window accepted stale stats: %+v", got)
	}
}

func TestMarkdownStatsLongLinesKeepWordsAndCodeAcrossChunks(t *testing.T) {
	word := strings.Repeat("a", statsMaxLineBytes+13)
	prose := word + "  中文 " + word + "\r\n"
	data := strings.Repeat("字", statsMaxLineBytes)
	for _, tt := range []struct {
		text string
		want docStats
	}{
		{prose, docStats{cjkChars: 2, englishWords: 2, paragraphs: 1, lines: 1, chars: 2*len(word) + 2, charsWithSpaces: 2*len(word) + 5}},
		{"~~~\n" + data + "\n~~~\n", docStats{lines: 3, codeLines: 3}},
		{"    " + data + "\n", docStats{lines: 1, codeLines: 1}},
	} {
		for _, size := range []int{1, 7, 32768, 65536, len(tt.text)} {
			var scanner mdStatsScanner
			for i := 0; i < len(tt.text); i += size {
				scanner.feedString(tt.text[i:min(i+size, len(tt.text))])
			}
			got, want := scanner.finish(), tt.want
			if got.chars != want.chars || got.charsWithSpaces != want.charsWithSpaces ||
				got.cjkChars != want.cjkChars || got.englishWords != want.englishWords ||
				got.lines != want.lines || got.codeLines != want.codeLines || got.paragraphs != want.paragraphs {
				t.Errorf("chunk size %d: got %+v, want %+v", size, got, want)
			}
		}
	}
}

func TestMarkdownStatsOnlyCountsVisibleNestedLinkLabels(t *testing.T) {
	for _, tc := range []struct{ markdown, visible string }{
		{"[![中文](image.png) news](https://example.com)", "中文 news"},
		{"[![中文][picture] news][page]", "中文 news"},
		{strings.Repeat("![", 256) + "label" + strings.Repeat("](img)", 256), "label"},
	} {
		if got, want := computeMarkdownStatsString(tc.markdown), computeMarkdownStatsString(tc.visible); got != want {
			t.Fatalf("nested label: got %+v, want %+v", got, want)
		}
	}
}

// A repeated host snapshot can race the next frame after the worker publishes.
func TestStatsRepeatedSnapshotConsumesCompletedResult(t *testing.T) {
	w := &previewWindow{loaded: true, docID: "same", rawSource: "hello", docSeq: 7}
	defer w.closeStats()
	done := make(chan struct{}, 1)
	w.statsJob.onDone = func() {
		select {
		case done <- struct{}{}:
		default:
		}
	}
	w.scheduleStats(true)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stats job did not publish")
	}
	w.applySnapshot(&documentSnapshot{DocumentID: w.docID, Text: w.rawSource})
	if !w.stats.ready || w.stats.computing || w.stats.englishWords != 1 || w.stats.seq != w.docSeq {
		t.Fatalf("repeated snapshot discarded completed statistics: %+v", w.stats)
	}
}

func TestStatsResetOnDocumentSwitchAndStalePollClearsComputing(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{
		m:             &module{settings: store},
		loaded:        true,
		docID:         "doc-a",
		docSeq:        3,
		rawSource:     "旧文档内容",
		stats:         docStats{ready: true, cjkChars: 5, seq: 3},
		statsOpen:     true,
		statsInfoOpen: true,
		statsDebounce: func(int) time.Duration { return time.Hour },
	}
	defer w.closeStats()

	w.applySnapshot(&documentSnapshot{DocumentID: "doc-b", Path: "b.md", Text: "new doc", Version: 1})
	if w.stats.ready || w.stats.cjkChars != 0 || w.statsOpen || w.statsInfoOpen {
		t.Fatalf("switching document kept stale stats or open popover: stats=%+v open=%v info=%v", w.stats, w.statsOpen, w.statsInfoOpen)
	}

	// Simulate a completed worker result that becomes stale before pollStats runs:
	// pollStats must drop the stale result and clear computing so scheduling cannot stall.
	w.stopStats()
	w.stats = docStats{computing: true}
	w.statsJob.mu.Lock()
	w.statsJob.hasResult = true
	w.statsJob.result = docStats{ready: true, seq: w.docSeq - 1, cjkChars: 99}
	w.statsJob.scheduled = false
	w.statsJob.mu.Unlock()

	polled := w.pollStats()
	if polled.ready || polled.computing || polled.cjkChars != 0 {
		t.Fatalf("stale poll left computing stuck or accepted stale stats: %+v", polled)
	}
}

func TestWritingCountsUseNeutralEnglishLabels(t *testing.T) {
	for _, n := range []string{"0", "1", "2"} {
		got := trFormat(i18n.English, "fm.count", map[string]string{"count": n})
		if want := "Properties " + n; got != want {
			t.Errorf("fm.count = %q, want %q", got, want)
		}
		summary := trFormat(i18n.English, "status.statsSummary", map[string]string{"cjk": n, "en": n, "chars": n, "paras": n})
		if want := "ZH " + n + " · EN " + n + " · Chars " + n + " · ¶ " + n; summary != want {
			t.Errorf("status.statsSummary = %q, want %q", summary, want)
		}
	}
}
