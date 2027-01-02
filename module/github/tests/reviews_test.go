package nativeplugin

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const reviewedHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const reviewedDetail = `{"title":"Add keyboard navigation","body":"Navigate the list with arrow keys.","state":"open","author":"alex","url":"https://github.com/demo/repo/pull/73","headSha":"` + reviewedHead + `","headRef":"keys","baseRef":"main","mergeable":"mergeable"}`
const reviewRows = `{"repo":"demo/repo","viewer":"dev","hasNext":false,"items":[
 {"number":73,"title":"Add keyboard navigation","state":"open","author":"alex","url":"","pull":true,"reviewStatus":"reviewRequested","additions":687,"deletions":65},
 {"number":88,"title":"Restore input focus","state":"open","author":"lee","url":"","pull":true,"reviewStatus":"none","additions":12,"deletions":3,"conflict":true},
 {"number":90,"title":"Keep the icon cache small when a repository has many labels","state":"open","author":"maya","url":"","pull":true,"reviewStatus":"none","additions":210,"deletions":8,"checks":"failure"},
 {"number":91,"title":"Broken tab","state":"open","author":"lee","url":""}]}`
const agentList = `{"agents":[{"id":"dev.codex/codex","name":"Codex"},{"id":"dev.claude/claude","name":"Claude Code"}]}`
const reviewBody = "## AI review\n\n**Conclusion**: not ready, one case loses focus.\n\n- [severe] `list.go:42` The selection is dropped when the list is empty."

// reviewState is what the backend answers once it has the records, newest first.
func reviewState(auto bool, records ...map[string]any) string {
	state := map[string]any{}
	_ = json.Unmarshal([]byte(noReviews), &state)
	state["settings"].(map[string]any)["auto"] = auto
	state["records"] = append([]map[string]any{}, records...)
	data, _ := json.Marshal(state)
	return string(data)
}

func record(number int, state string, more map[string]any) map[string]any {
	r := map[string]any{"id": fmt.Sprintf("id-%d", number), "repo": "demo/repo", "number": number, "title": "t", "headSha": reviewedHead,
		"state": state, "reason": "", "body": "", "event": "", "created": 1, "provider": "", "run": "run-1", "owner": "o"}
	for key, value := range more {
		r[key] = value
	}
	return r
}

func (p *panel) request(t *testing.T, name string, want map[string]any) requestProbe {
	t.Helper()
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != name || !reflect.DeepEqual(args, want) {
		t.Fatalf("want %s %v, got %s %s", name, want, r.name, r.args)
	}
	return r
}

// openReviewed is the tab of a pull request with one AI review.
func openReviewed(t *testing.T, locale string, dark bool, r map[string]any) *panel {
	t.Helper()
	p := openSurface(t, locale, dark, "PR #73 · demo/repo")
	p.answer(t, receive(t, p.requests), reviewedDetail, "Navigate the list with arrow keys.")
	deliverChange(t, p, "reviews")
	check(t, p.Frame())
	p.answer(t, p.request(t, "github.review", map[string]any{"action": "list"}), reviewState(false, r), "")
	return p
}

// openList is the sidebar with the rows a review can start from.
func openList(t *testing.T, locale string, dark bool) *panel {
	t.Helper()
	p := openPanel(t, locale, dark)
	p.answer(t, p.answerRepos(t, noRepos), reviewRows, "Restore input focus")
	return p
}

func TestSelectedPullRequestsAreReviewed(t *testing.T) {
	for _, tc := range []struct{ locale, review, view, everything, start, hint, count, auto, reading string }{
		{"en-US", "AI review", "View", "Everything", "Start review", "Select pull requests to review", "2/20 selected", "Automatic (Codex)  ·  Let me read it first", "AI reviewing"},
		{"zh-CN", "AI 评审", "视图", "全部", "开始评审", "选择要评审的拉取请求", "已选 2/20", "自动 (Codex)  ·  先由我阅读", "AI 评审中"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			p := openList(t, tc.locale, tc.locale == "zh-CN")
			p.icon(t, tc.view)
			p.icon(t, tc.everything)
			check(t, p.Rest())
			p.expect(t, "Broken tab")
			p.shot(t, tc.locale+"-review-list")
			p.icon(t, tc.review)
			p.answer(t, p.request(t, "github.review", map[string]any{"action": "agents"}), agentList, tc.auto)
			p.expect(t, tc.hint)
			// A row is selected instead of opened. An issue is neither.
			for _, title := range []string{"Add keyboard navigation", "Keep the icon cache small when a repository has many labels", "Keep the icon cache small when a repository has many labels", "Broken tab", "Restore input focus"} {
				if p.lists(title) {
					p.open(t, title)
				}
			}
			p.quiet(t)
			p.expect(t, tc.count)
			p.shot(t, tc.locale+"-review-select")
			p.press(t, tc.start)
			started := p.request(t, "github.review", map[string]any{"action": "start", "items": []any{
				map[string]any{"repo": "demo/repo", "number": 73.0, "title": "Add keyboard navigation"},
				map[string]any{"repo": "demo/repo", "number": 88.0, "title": "Restore input focus"}}})
			p.answer(t, started, reviewState(false, record(73, "running", nil), record(88, "ready", nil)), tc.reading)
			if p.shows(t, tc.count) || p.hasButton(tc.start) {
				t.Fatal("still selecting")
			}
			p.shot(t, tc.locale+"-review-running")
			// The backend announces progress. A change during a request is not lost.
			deliverChange(t, p, "reviews")
			check(t, p.Frame())
			list := p.request(t, "github.review", map[string]any{"action": "list"})
			deliverChange(t, p, "reviews")
			check(t, p.Frame())
			p.answer(t, list, reviewState(false, record(73, "running", nil)), "")
			p.answer(t, p.request(t, "github.review", map[string]any{"action": "list"}), reviewState(false), "")
			if p.shows(t, tc.reading) {
				t.Fatal("old review state")
			}
		})
	}
}

func TestReviewSaysWhatIsMissing(t *testing.T) {
	p := openList(t, "en-US", false)
	p.icon(t, "AI review")
	why := "AI review depends on the Lithe Agent Manager module. Install and enable it first."
	p.answer(t, p.request(t, "github.review", map[string]any{"action": "agents"}), fmt.Sprintf(`{"ok":false,"message":%q}`, why), "")
	if !p.says(why) {
		t.Fatal("no reason:", p.Texts())
	}
	p.icon(t, "Close")
	if p.says("depends on") {
		t.Fatal("the message stays")
	}
}

func TestReviewSettings(t *testing.T) {
	for _, tc := range []struct{ locale, review, settings, asking, prompt, auto, save, summary string }{
		{"en-US", "AI review", "AI review settings", "Run without asking for permission", "Review instructions", "Send it to GitHub automatically", "Save", "Automatic (Codex)  ·  Send it to GitHub automatically"},
		{"zh-CN", "AI 评审", "AI 评审设置", "不询问权限，直接执行", "评审提示词", "自动发送到 GitHub", "保存", "自动 (Codex)  ·  自动发送到 GitHub"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			p := openList(t, tc.locale, tc.locale == "zh-CN")
			p.icon(t, tc.review)
			p.answer(t, p.request(t, "github.review", map[string]any{"action": "agents"}), agentList, "")
			p.icon(t, tc.settings)
			check(t, p.Resize(360, 640))
			check(t, p.Frame())
			p.expect(t, "Look for defects.")
			check(t, p.ClickLabel(tc.prompt))
			check(t, p.Keys("cmd+a"))
			check(t, p.Type("Be strict."))
			check(t, p.Frame())
			p.press(t, tc.auto)
			p.shotHeight(t, tc.locale+"-review-settings", 640)
			p.press(t, tc.asking)
			p.press(t, tc.save)
			saved := p.request(t, "github.review", map[string]any{"action": "save", "prompt": "Be strict.", "format": "**Conclusion**", "agent": "", "ask": true, "auto": true})
			p.answer(t, saved, reviewState(true), tc.summary)
			if p.hasButton(tc.save) {
				t.Fatal("the dialog stays")
			}
		})
	}
}

func TestReviewIsReadThenSent(t *testing.T) {
	for _, tc := range []struct{ locale, edit, changes, sent, show string }{
		{"en-US", "Edit", "Request changes", "Sent to GitHub", "Show review"},
		{"zh-CN", "编辑", "要求修改", "已发送到 GitHub", "展开内容"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			p := openReviewed(t, tc.locale, tc.locale == "zh-CN", record(73, "ready", nil))
			text, err := json.Marshal(map[string]any{"id": "id-73", "body": reviewBody})
			check(t, err)
			get := map[string]any{"action": "get", "id": "id-73"}
			p.answer(t, p.request(t, "github.review", get), string(text), tc.edit)
			check(t, p.Resize(360, 800))
			p.shotHeight(t, tc.locale+"-review-read", 800)
			p.press(t, tc.edit)
			check(t, p.Frame())
			check(t, p.ClickLabel(map[string]string{"en-US": "AI review", "zh-CN": "AI 评审"}[tc.locale]))
			check(t, p.Keys("cmd+a"))
			check(t, p.Type("Keep the selection."))
			check(t, p.Frame())
			p.shotHeight(t, tc.locale+"-review-edit", 800)
			p.press(t, tc.changes)
			act := p.request(t, "github.act", map[string]any{"repo": "demo/repo", "action": "review", "number": 73.0,
				"event": "REQUEST_CHANGES", "body": "Keep the selection.", "headSha": reviewedHead, "reviewId": "id-73"})
			p.answer(t, act, `{"ok":true,"number":73}`, "")
			p.answer(t, receive(t, p.requests), reviewedDetail, "Navigate the list with arrow keys.")
			deliverChange(t, p, "reviews")
			check(t, p.Frame())
			posted := reviewState(false, record(73, "posted", map[string]any{"event": "REQUEST_CHANGES"}))
			p.answer(t, p.request(t, "github.review", map[string]any{"action": "list"}), posted, tc.sent)
			p.press(t, tc.show)
			// What was sent is not what the agent wrote.
			p.answer(t, p.request(t, "github.review", get), `{"id":"id-73","body":"Keep the selection."}`, "Keep the selection.")
		})
	}
}

func TestReviewInProgressAndOutdated(t *testing.T) {
	p := openReviewed(t, "en-US", false, record(73, "waiting", nil))
	check(t, p.Resize(360, 800))
	check(t, p.Frame())
	p.expect(t, "Needs your answer")
	if p.hasButton("Send as comment") {
		t.Fatal("nothing to send yet")
	}
	p.press(t, "Open conversation")
	gone := "The conversation is no longer open."
	p.answer(t, p.request(t, "github.review", map[string]any{"action": "open", "id": "id-73"}), fmt.Sprintf(`{"ok":false,"message":%q}`, gone), gone)
	p.press(t, "Stop")
	stopped := reviewState(false, record(73, "failed", map[string]any{"reason": "No credit"}))
	p.answer(t, p.request(t, "github.review", map[string]any{"action": "cancel", "id": "id-73"}), stopped, "No credit")
	p.press(t, "Review again")
	again := p.request(t, "github.review", map[string]any{"action": "start", "items": []any{
		map[string]any{"repo": "demo/repo", "number": 73.0, "title": "Add keyboard navigation"}}})
	p.answer(t, again, reviewState(false, record(73, "ready", map[string]any{"headSha": strings.Repeat("b", 40)})), "")
	if !p.says("This is about bbbbbbb. Newer commits were pushed since.") {
		t.Fatal("no outdated hint:", p.Texts())
	}
	p.answer(t, receive(t, p.requests), `{"id":"id-73","body":"Fine."}`, "Send as comment")
	p.press(t, "Discard")
	p.answer(t, p.request(t, "github.review", map[string]any{"action": "remove", "repo": "demo/repo", "number": 73.0}), noReviews, "AI review")
	p.more(t, "More actions", "Explain this PR")
	p.expect(t, "Opening a conversation…")
	explain := p.request(t, "github.review", map[string]any{"action": "explain", "repo": "demo/repo", "number": 73.0})
	p.answer(t, explain, `{"ok":true}`, "")
	if p.shows(t, "Opening a conversation…") {
		t.Fatal("still opening")
	}
}
