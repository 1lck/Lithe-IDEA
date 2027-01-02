package nativeplugin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const noTarget = `{"number":0}`
const pageTarget = `{"repo":"demo/repo","kind":"pulls","number":73}`
const tabTitle = "PR #73 · demo/repo"
const commented = `{"id":"PR_73","title":"Add keyboard navigation","body":"Navigate the list with arrow keys.","state":"open","mergeable":"mergeable","headRef":"keys","baseRef":"main","headSha":"` + headSHA + `","url":"https://github.com/demo/repo/pull/73","author":"alex","updatedAt":"2026-12-20T00:00:00Z","additions":687,"deletions":65,"changedFiles":3,"checksTotal":3,"labels":["accessibility","ui"],"labelColors":["0075ca","d4c5f9"],"reviewers":["reviewer-one"],"assignees":["sam"],"milestone":"Release 2","linkedIssues":["#42 Keyboard focus"],"commits":[{"oid":"` + firstSHA + `","sha":"9b7d011","message":"Initial import","parents":[]},{"oid":"` + headSHA + `","sha":"0123456","message":"Improve focus handling\n\nDetails.","parents":[]}]}`
const firstSHA = "9b7d0119b7d0119b7d0119b7d0119b7d0119b7d0"
const otherDetail = `{"title":"Restore input focus","body":"Focus returns to the editor.","state":"draft","author":"lee","url":"","headSha":"` + reviewedHead + `"}`
const pageRows = `{"repo":"demo/repo","viewer":"dev","hasNext":false,"items":[
 {"number":73,"title":"Add keyboard navigation","state":"open","author":"alex","url":"","pull":true,"reviewStatus":"reviewRequested","additions":687,"deletions":65},
 {"number":91,"title":"Broken tab","state":"open","author":"lee","url":""}]}`
const sent = `{"ok":true,"number":73}`

// openTab is the editor tab of pull request 73.
func openTab(t *testing.T, locale string, dark bool, data string) *panel {
	t.Helper()
	p := openSurface(t, locale, dark, tabTitle)
	p.answer(t, receive(t, p.requests), data, "")
	p.resizeEditor(t, 960, 800)
	return p
}

// write types into the box behind the round button.
func (p *panel) write(t *testing.T, name, text string) {
	t.Helper()
	p.icon(t, name)
	check(t, p.Rest())
	check(t, p.ClickLabel(name))
	check(t, p.Type(text))
	check(t, p.Frame())
}

// settle draws until the panel asks for no other frame.
func (p *panel) settle(t *testing.T) {
	t.Helper()
	for range 10 {
		check(t, p.Rest())
		select {
		case <-p.wake:
			check(t, p.Frame())
		default:
			return
		}
	}
	t.Fatal("the panel never rests")
}

func (p *panel) quiet(t *testing.T) {
	t.Helper()
	if len(p.requests) != 0 {
		r := <-p.requests
		t.Fatalf("unexpected %s %s", r.name, r.args)
	}
}

func (p *panel) bounds(t *testing.T, value string) ui.Rect {
	t.Helper()
	for _, text := range p.Snapshot().Texts {
		if text.Value == value {
			return text.Bounds
		}
	}
	t.Fatalf("missing %q in %q", value, p.Texts())
	return ui.Rect{}
}

func (p *panel) clickRun(t *testing.T, text string) {
	t.Helper()
	b := p.bounds(t, text)
	check(t, p.Click(b.X+b.Width/2, b.Y+b.Height/2))
	check(t, p.Frame())
}

func capture(t *testing.T, p *panel, name string) {
	t.Helper()
	check(t, p.Rest())
	check(t, os.MkdirAll(os.Getenv("GITHUB_PANEL_SHOTS"), 0755))
	check(t, p.Screenshot(filepath.Join(os.Getenv("GITHUB_PANEL_SHOTS"), name+".png")))
}

func TestPageWidths(t *testing.T) {
	for _, tc := range []struct {
		locale, reviewers, command string
		buttons                    []string
		dark                       bool
	}{
		{"en-US", "Requested reviewers  reviewer-one", "Copy checkout command", []string{"Merge", "AI review", "Check out", "More actions"}, false},
		{"zh-CN", "待审查者  reviewer-one", "复制检出命令", []string{"合并", "AI 评审", "检出", "更多操作"}, true},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			p := openTab(t, tc.locale, tc.dark, commented)
			for i, width := range []int{1024, 760, 620, 480, 460, 360, 1024} {
				p.resizeEditor(t, width, 820)
				if width == 1024 || width == 460 {
					capture(t, p, fmt.Sprintf("%s-page-%d", tc.locale, i))
				}
				end := float32(0)
				for _, name := range tc.buttons {
					hit, ok := p.Hit(name)
					if !ok || hit.Label != name || hit.Bounds.X < end || hit.Bounds.X+hit.Bounds.Width > float32(width) {
						t.Fatalf("width %d: %q at %v", width, name, hit.Bounds)
					}
					end = hit.Bounds.X + hit.Bounds.Width
				}
				for _, text := range p.Snapshot().Texts {
					if text.Bounds.X < -1 || text.Bounds.X > float32(width) {
						t.Fatalf("width %d: %q at %v", width, text.Value, text.Bounds)
					}
				}
				if p.hasButton(tc.command) != (width >= 480) {
					t.Fatalf("width %d: %q", width, p.Texts())
				}
				body, ok := p.Hit("Markdown")
				if !ok || body.Bounds.Width < float32(width)-60 || body.Bounds.X+body.Bounds.Width > float32(width) {
					t.Fatalf("width %d: the description is at %v", width, body.Bounds)
				}
				for _, text := range []string{"alex", "main", "accessibility", tc.reviewers} {
					p.expect(t, text)
				}
				if !p.says("#42 Keyboard focus") {
					t.Fatal("no linked issue", p.Texts())
				}
			}
		})
	}
}

func TestPageBesideSidebar(t *testing.T) {
	sidebar := openPanel(t, "en-US", false)
	sidebar.answer(t, sidebar.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p := sidebar.editor(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), commented, "Navigate the list with arrow keys.")
	p.sidebar = sidebar
	p.split.Pos = 1040
	p.resizeEditor(t, 1378, 820)
	for _, width := range []float32{458, 1040} {
		start := p.split.Pos
		divider, err := p.Locate("Resize editor")
		check(t, err)
		x := divider.Bounds.X + divider.Bounds.Width/2
		check(t, p.Press(x, 400))
		for step := 1; step <= 6; step++ {
			check(t, p.Move(x+(width-start)*float32(step)/6, 400))
		}
		check(t, p.Release(x+width-start, 400))
		check(t, p.Frame())
		check(t, p.Rest())
		check(t, capi.LastError())
		if p.split.Pos != width {
			t.Fatalf("dragged to %v, want %v", p.split.Pos, width)
		}
		p.expect(t, "修复中文输入法焦点")
		body, ok := p.Hit("Markdown")
		if !ok || body.Bounds.Width < width-60 || body.Bounds.X+body.Bounds.Width > width {
			t.Fatalf("the description does not fill %v: %v", width, body.Bounds)
		}
		capture(t, p, fmt.Sprintf("en-US-beside-%d", int(width)))
	}
}

// The title moves into the first line once the reader scrolls.
func TestHeaderShrinks(t *testing.T) {
	body, err := json.Marshal(strings.Repeat("One more paragraph.\n\n", 120))
	check(t, err)
	p := openTab(t, "en-US", false, strings.Replace(commented, `"Navigate the list with arrow keys."`, string(body), 1))
	p.expect(t, "demo/repo #73")
	tall := p.bounds(t, "Summary").Y
	check(t, p.Scroll(gfx.ScrollEvent{X: 420, Y: 560, DeltaY: 400, Precise: true}))
	p.settle(t)
	p.expect(t, "#73")
	p.expect(t, "Add keyboard navigation")
	if p.HasText("demo/repo #73") || p.bounds(t, "Summary").Y >= tall {
		t.Fatal("the header stays tall")
	}
	check(t, p.Scroll(gfx.ScrollEvent{X: 420, Y: 560, DeltaY: -4000, Precise: true}))
	p.settle(t)
	p.expect(t, "demo/repo #73")
}

// Another page in the same window draws this one again. That must not go back
// and forth between them forever.
func TestScrolledPageComesToRest(t *testing.T) {
	body, err := json.Marshal(strings.Repeat("One more paragraph.\n\n", 120))
	check(t, err)
	p := openTab(t, "en-US", false, strings.Replace(commented, `"Navigate the list with arrow keys."`, string(body), 1))
	p.expect(t, "demo/repo #73")
	check(t, p.Scroll(gfx.ScrollEvent{X: 420, Y: 560, DeltaY: 400, Precise: true}))
	for quiet, frames := 0, 0; quiet < 10; frames++ {
		if frames == 200 {
			t.Fatal("the page asks for frames without an end")
		}
		check(t, p.Frame())
		select {
		case <-p.wake:
			quiet = 0
		case <-time.After(5 * time.Millisecond):
			quiet++
		}
	}
	p.expect(t, "#73")
}

func TestIssueCommentsPaging(t *testing.T) {
	p := openSurface(t, "en-US", false, "Issue #73 · demo/repo")
	p.resizeEditor(t, 560, 780)
	page := func(text string, more bool) string {
		return fmt.Sprintf(`{"title":"Broken tab","body":"Body","state":"open","url":"https://github.com/demo/repo/issues/73","author":"alex","comments":[{"author":"lee","body":%q,"created":"2026-12-18T09:00:00Z"}],"moreComments":%t}`, text, more)
	}
	p.answer(t, receive(t, p.requests), page("first page", true), "Load more comments")
	p.expect(t, "first page")
	p.press(t, "Load more comments")
	more := receive(t, p.requests)
	if args := decode(t, more); args["kind"] != "issues" || args["number"] != 73.0 || args["page"] != 2.0 {
		t.Fatalf("unexpected comment page request: %s", more.args)
	}
	p.answer(t, more, page("**second page**", false), "second page")
	if p.shows(t, "first page") || p.shows(t, "Load more comments") {
		t.Fatal("not the last page", p.Texts())
	}
	p.expect(t, "Body")
	capture(t, p, "en-US-comment-paging")
	p.press(t, "Previous comments")
	check(t, p.Rest())
	p.expect(t, "first page")
	p.quiet(t) // The first page came with the issue.
	p.write(t, "Leave a comment", "Thanks")
	p.press(t, "Send reply")
	p.request(t, "github.act", map[string]any{"repo": "demo/repo", "action": "comment", "number": 73.0, "body": "Thanks"})
}

func TestDescriptionLinks(t *testing.T) {
	p := openTab(t, "en-US", false, `{"title":"Add keyboard navigation","state":"open","url":"file:///tmp/invalid","author":"alex",`+
		`"body":"## Overview\nSee [Guide](HTTPS://docs.example.org/a_(b)?q=1#top)\n[Local](file:///tmp/x) [Empty](https:///bad)\n`+
		`~~~zig\n[Literal](https://example.org)\n~~~"}`)
	for _, text := range []string{"Overview", "Guide", "Local", "Empty", "[Literal](https://example.org)"} {
		p.expect(t, text)
	}
	for _, label := range []string{"Local", "Empty", "Literal"} {
		if _, err := p.LocateNode("button:" + label); err == nil {
			t.Fatalf("unexpected clickable %q", label)
		}
	}
	capture(t, p, "en-US-detail-markdown")
	p.clickRun(t, "Guide")
	p.request(t, "github.openUrl", map[string]any{"url": "https://docs.example.org/a_(b)?q=1#top"}).reply <- `{"ok":true}`
	p.press(t, "Description")
	if p.shows(t, "Overview") {
		t.Fatal("the description does not fold")
	}
}

func TestLongMarkdownSelection(t *testing.T) {
	body := "Start of discussion\n\n" + strings.Repeat("wrapped text ", 400) + "tail-marker"
	encoded, err := json.Marshal(body)
	check(t, err)
	p := openTab(t, "en-US", false, strings.Replace(detail, `"Navigate the list with arrow keys."`, string(encoded), 1))
	p.clickRun(t, "Start of discussion")
	check(t, p.Driver().Chord(ui.Primary, "a"))
	check(t, p.Driver().Chord(ui.Primary, "c"))
	if got := p.Driver().Clipboard(); !strings.Contains(got, "Start of discussion") || !strings.HasSuffix(strings.TrimSpace(got), "tail-marker") {
		t.Fatalf("Markdown selection truncated after %d bytes", len(got))
	}
	capture(t, p, "en-US-long-markdown-selection")
}

func TestIssueMarkdown(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	const list = `{"repo":"demo/repo","items":[{"number":8,"title":"问题详情","state":"open","author":"maya","url":"","pull":false}],"hasNext":false}`
	p.answer(t, p.answerRepos(t, noRepos), list, "")
	p.icon(t, "视图")
	p.icon(t, "议题")
	p = p.editor(t, "问题详情")
	d := receive(t, p.requests)
	if args := decode(t, d); args["kind"] != "issues" {
		t.Fatalf("expected issue detail: %s", d.args)
	}
	const data = `{"title":"问题详情","state":"open","url":"","author":"maya","body":"# 说明\n- [x] 已验证","comments":[{"author":"lee","body":"[参考](http://example.org/Doc)","created":"2026-12-19"}]}`
	p.answer(t, d, data, "说明")
	p.expect(t, "[x] 已验证")
	capture(t, p, "zh-CN-dark-issue-markdown")
	p.clickRun(t, "参考")
	p.request(t, "github.openUrl", map[string]any{"url": "http://example.org/Doc"}).reply <- `{"ok":true}`
}

func timeline(before string) map[string]any {
	return map[string]any{"repo": "demo/repo", "kind": "timeline", "number": 73.0, "before": before}
}

func TestActivity(t *testing.T) {
	p := openTab(t, "en-US", true, commented)
	p.resizeEditor(t, 720, 1100)
	p.press(t, "Activity")
	latest := `{"before":"cursor-1","events":[
 {"kind":"PullRequestCommit","actor":"alex","created":"2026-12-17T00:00:00Z","text":"Improve focus handling","sha":"` + headSHA + `","state":"failure"},
 {"kind":"LabeledEvent","actor":"alex","created":"2026-12-17T00:00:00Z","text":"ui"},
 {"kind":"ReviewRequestedEvent","actor":"alex","created":"2026-12-17T00:00:00Z","text":""},
 {"kind":"IssueComment","actor":"lee","created":"2026-12-18T00:00:00Z","body":"Looks **good** to me."},
 {"kind":"PullRequestReview","actor":"maya","created":"2026-12-18T00:00:00Z","state":"CHANGES_REQUESTED","body":"One question.","notes":[
  {"path":"src/a.zig","line":12,"author":"maya","body":"nit here","created":"2026-12-18T00:00:00Z","reply":false},
  {"path":"src/b.zig","line":0,"author":"maya","body":"old thread","created":"2026-12-17T00:00:00Z","reply":true}]}]}`
	p.answer(t, p.request(t, "github.list", timeline("")), latest, "Improve focus handling")
	capture(t, p, "en-US-activity")
	for _, text := range []string{"added the label ui", "asked a team for a review", "commented", "good", "requested changes", "One question.", "src/a.zig:12", "nit here", "src/b.zig", "old thread"} {
		p.expect(t, text)
	}
	p.press(t, "src/a.zig:12")
	p.answer(t, p.request(t, "github.openFile", map[string]any{"path": "src/a.zig", "line": 12.0}), `{"ok":true}`, "")
	p.press(t, "Load earlier activity")
	p.answer(t, p.request(t, "github.list", timeline("cursor-1")), `{"before":"","events":[{"kind":"PullRequestCommit","actor":"alex","created":"2026-12-16T00:00:00Z","text":"Initial import","sha":"`+firstSHA+`"}]}`, "Initial import")
	if p.shows(t, "Load earlier activity") || p.bounds(t, "Initial import").Y >= p.bounds(t, "Improve focus handling").Y {
		t.Fatal("the oldest is not first", p.Texts())
	}
	p.expect(t, "nit here")
	// A commit leads to its own changes.
	p.early(t, files("", true))
	p.press(t, "Initial import")
	check(t, p.Frame())
	p.answer(t, p.early(t, files(firstSHA, true)), fileRows, "src/list.go")
	p.expect(t, "9b7d011")

	// A failed reload says so and leaves what was there.
	p.press(t, "Activity")
	p.more(t, "More actions", "Refresh")
	p.answer(t, p.take(t, "github.detail"), commented, "")
	// Sent together, so they arrive in any order.
	changed, events := p.take(t, "github.list"), p.take(t, "github.list")
	if decode(t, changed)["kind"] == "timeline" {
		changed, events = events, changed
	}
	if got := []any{decode(t, changed), decode(t, events)}; !reflect.DeepEqual(got, []any{files(firstSHA, false), timeline("")}) {
		t.Fatalf("unexpected reload: %v", got)
	}
	p.answer(t, changed, fileRows, "")
	p.answer(t, events, "", "Could not load this. Click to retry.")
	p.expect(t, "nit here")
}

func TestCommentRefreshesDetail(t *testing.T) {
	p := openTab(t, "en-US", false, commented)
	p.press(t, "Activity")
	p.answer(t, p.request(t, "github.list", timeline("")), `{"before":"","events":[]}`, "Nothing happened yet.")
	// A blank comment is never sent.
	p.icon(t, "Leave a comment")
	check(t, p.Rest())
	p.press(t, "Comment")
	p.quiet(t)
	// Changes cannot be requested without a word either, and that is said.
	p.press(t, "Request changes")
	p.expect(t, "Enter a comment before requesting changes.")
	check(t, p.ClickLabel("Leave a comment"))
	check(t, p.Type("Ship it"))
	check(t, p.Frame())
	capture(t, p, "en-US-compose")
	p.press(t, "Comment")
	r := p.request(t, "github.act", map[string]any{"repo": "demo/repo", "action": "comment", "number": 73.0, "body": "Ship it"})
	p.expect(t, "Submitting…")
	p.answer(t, r, sent, "Comment posted.")
	p.answer(t, p.take(t, "github.detail"), commented, "")
	p.answer(t, p.request(t, "github.list", timeline("")), `{"before":"","events":[{"kind":"IssueComment","actor":"dev","created":"2026-12-18T00:00:00Z","body":"Ship it"}]}`, "Ship it")
	p.expect(t, "Comment posted.")
	if p.hasButton("Comment") {
		t.Fatal("the box stays open")
	}
	capture(t, p, "en-US-comment")
}

func TestMergeShowsGitHubReason(t *testing.T) {
	p := openTab(t, "en-US", false, commented)
	p.press(t, "Merge")
	p.expect(t, "Confirm merge")
	p.expect(t, "main ← keys")
	if !p.says("Merge #73 into main using Squash and merge?") {
		t.Fatal(p.Texts())
	}
	p.press(t, "Squash and merge")
	capture(t, p, "en-US-merge")
	p.press(t, "Confirm merge")
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.act" || args["action"] != "merge" || args["method"] != "squash" || args["number"] != 73.0 || args["repo"] != "demo/repo" || args["headSha"] != headSHA {
		t.Fatalf("unexpected merge: %s", r.args)
	}
	p.answer(t, r, `{"ok":false,"number":73,"url":"","message":"Pull Request is not mergeable"}`, "")
	if !p.says("GitHub rejected the request. Pull Request is not mergeable") {
		t.Fatal(p.Texts())
	}
	if p.shows(t, "Confirm merge") {
		t.Fatal("merge dialog stayed open")
	}
}

func TestMergeKeepsReviewedTarget(t *testing.T) {
	sidebar := openPanel(t, "en-US", false)
	all := strings.Replace(pulls, `"number":73`, `"number":73,"repo":"other/tool"`, 1)
	sidebar.answer(t, sidebar.everything(t, sidebar.answerRepos(t, noRepos)), all, "Add keyboard navigation")
	sidebar.icon(t, "Refresh")
	refresh := receive(t, sidebar.requests)
	// The previous rows can still be opened while the list refreshes.
	p := sidebar.editor(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), commented, "Merge")
	p.press(t, "Merge")
	p.expect(t, "Confirm merge")
	sidebar.answer(t, refresh, pulls, "Add keyboard navigation")
	p.press(t, "Confirm merge")
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.act" || args["action"] != "merge" || args["repo"] != "other/tool" || args["number"] != 73.0 || args["headSha"] != headSHA {
		t.Fatalf("changed merge target: %s %s", r.name, r.args)
	}
	p.answer(t, r, `{"ok":false,"number":73,"message":"Review again."}`, "Merge")
}

func TestMergeRequiresReviewedHead(t *testing.T) {
	p := openTab(t, "en-US", false, commented)
	for _, tc := range []struct{ state, mergeable, sha string }{
		{"open", "", headSHA}, {"open", "unknown", headSHA}, {"open", "conflicting", headSHA},
		{"draft", "mergeable", headSHA}, {"closed", "mergeable", headSHA},
		{"open", "mergeable", ""}, {"open", "mergeable", strings.Repeat("g", 40)},
	} {
		p.more(t, "More actions", "Refresh")
		check(t, p.Rest())
		data := strings.NewReplacer(`"state":"open"`, `"state":"`+tc.state+`"`, `:"mergeable"`, `:"`+tc.mergeable+`"`, `"headSha":"`+headSHA, `"headSha":"`+tc.sha).Replace(commented)
		p.answer(t, receive(t, p.requests), data, "")
		check(t, p.Rest())
		if p.hasButton("Merge") {
			t.Fatalf("offered merge for %+v", tc)
		}
		p.icon(t, "Check out")
		if p.hasButton("Check out in this project") != (tc.sha == headSHA && tc.state != "closed") {
			t.Fatalf("checkout for %+v: %q", tc, p.Texts())
		}
		check(t, p.ClickLabel("Dismiss popover"))
		check(t, p.Rest())
	}
}

const preview = `{"ok":true,"number":73,"branch":"pr/73-preview-keys","previewToken":"` + previewToken + `"}`

func (p *panel) checkoutRequest(t *testing.T, action, token string) requestProbe {
	t.Helper()
	r := receive(t, p.requests)
	args := decode(t, r)
	if r.name != "github.act" || args["action"] != action || args["number"] != 73.0 || args["repo"] != "demo/repo" || args["headSha"] != headSHA || args["headRef"] != "keys" {
		t.Fatalf("unexpected %s target: %s %s", action, r.name, r.args)
	}
	got, present := args["previewToken"]
	if (token == "" && present) || (token != "" && got != token) {
		t.Fatalf("unexpected token binding for %s", action)
	}
	return r
}

func TestCheckoutCancelIsUnknown(t *testing.T) {
	p := openTab(t, "zh-CN", false, commented)
	p.more(t, "检出", "检出到当前项目")
	if p.shows(t, "确认检出") {
		t.Fatal("checkout offered before preview")
	}
	p.answer(t, p.checkoutRequest(t, "checkoutPreview", ""), preview, "确认检出")
	p.expect(t, "pr/73-preview-keys")
	capture(t, p, "zh-CN-light-checkout")
	p.press(t, "确认检出")
	r := p.checkoutRequest(t, "checkout", previewToken)
	p.expect(t, "正在提交…")
	check(t, p.Rest())
	p.press(t, "取消")
	receive(t, r.cancelled)
	p.expect(t, "发送后已取消。请刷新查看是否已生效。")
}

func TestCheckoutPreviewLifecycle(t *testing.T) {
	p := openTab(t, "en-US", true, commented)
	start := func() requestProbe {
		t.Helper()
		check(t, p.Rest())
		p.more(t, "Check out", "Check out in this project")
		return p.checkoutRequest(t, "checkoutPreview", "")
	}
	for _, leave := range []string{"Cancel", "Refresh"} {
		r := start()
		check(t, p.Rest())
		if leave == "Refresh" {
			p.more(t, "More actions", leave)
		} else {
			p.press(t, leave)
		}
		receive(t, r.cancelled)
		if leave == "Refresh" {
			p.answer(t, receive(t, p.requests), commented, "")
		}
		if p.shows(t, "Confirm check out") || p.says("Cancelled after sending") {
			t.Fatalf("stale preview after %s: %q", leave, p.Texts())
		}
	}
	for _, invalid := range []string{
		strings.Replace(preview, `"number":73`, `"number":88`, 1),
		strings.Replace(preview, previewToken, "invalid", 1),
		strings.Replace(preview, "pr/73-preview-keys", "", 1),
		`{"ok":false,"number":73,"message":"Local branch conflict."}`,
	} {
		p.answer(t, start(), invalid, "Check out")
		if p.shows(t, "Confirm check out") {
			t.Fatal("invalid preview opened a confirmation")
		}
	}
	p.answer(t, start(), preview, "Confirm check out")
	p.press(t, "Cancel")
	if p.shows(t, "Confirm check out") {
		t.Fatal("dismissed preview still available")
	}
	p.answer(t, start(), preview, "Confirm check out")
	capture(t, p, "en-US-dark-checkout")
	p.press(t, "Confirm check out")
	p.answer(t, p.checkoutRequest(t, "checkout", previewToken), `{"ok":false,"number":73,"message":"Checkout changed. Review a new preview."}`, "Check out")
	if !p.says("Checkout changed.") || p.shows(t, "Confirm check out") {
		t.Fatalf("expired checkout: %q", p.Texts())
	}
	fresh := strings.Repeat("b", 64)
	p.answer(t, start(), strings.Replace(preview, previewToken, fresh, 1), "Confirm check out")
	p.press(t, "Confirm check out")
	p.answer(t, p.checkoutRequest(t, "checkout", fresh), sent, "Checked out in the project.")
	p.request(t, "github.notify", map[string]any{"level": "info", "text": "Checked out in the project."}).reply <- `{"ok":true}`
}

// What changes the state of the pull request itself, each with its own refresh.
func TestStateActions(t *testing.T) {
	draft := strings.Replace(commented, `"state":"open"`, `"state":"draft"`, 1)
	closed := strings.Replace(commented, `"state":"open"`, `"state":"closed"`, 1)
	p := openTab(t, "en-US", false, draft)
	answers := 0
	act := func(action, done, next string) {
		t.Helper()
		r := receive(t, p.requests)
		if args := decode(t, r); r.name != "github.act" || args["action"] != action || args["number"] != 73.0 || args["repo"] != "demo/repo" {
			t.Fatalf("want %s, got %s %s", action, r.name, r.args)
		}
		p.answer(t, r, sent, done)
		p.take(t, "github.notify").reply <- `{"ok":true}`
		answers++
		title := fmt.Sprintf("Title %d", answers)
		p.answer(t, p.take(t, "github.detail"), strings.Replace(next, "Add keyboard navigation", title, 1), title)
		p.settle(t)
	}
	p.press(t, "Ready for review")
	act("ready", "Ready for review.", commented)
	p.more(t, "More actions", "Convert to draft")
	act("draft", "Converted to a draft.", draft)
	p.more(t, "More actions", "Close pull request")
	check(t, p.Rest())
	if !p.says("You can reopen it later.") {
		t.Fatal("closes without asking", p.Texts())
	}
	p.quiet(t)
	p.press(t, "Close pull request")
	act("close", "Closed.", closed)
	if p.hasButton("Ready for review") || p.hasButton("AI review") {
		t.Fatal("still open")
	}
	p.more(t, "More actions", "Reopen")
	act("reopen", "Reopened.", commented)
	p.expect(t, "Merge")
}

const fileRows = `{"repo":"demo/repo","hasNext":false,"items":[
 {"number":1,"title":"src/list.go","state":"modified","url":"","author":"","additions":2,"deletions":1},
 {"number":2,"title":"src/list_test.go","state":"added","url":"","author":"","additions":9,"viewed":true},
 {"number":3,"title":"docs/guide/keys.md","state":"renamed","oldPath":"keys.md","url":"","author":""}]}`

const filePatches = `{"patches":[
 {"number":1,"title":"src/list.go","body":"@@ -1,2 +1,3 @@\n package list\n-var a int\n+var a int64\n+var b int"},
 {"number":2,"title":"src/list_test.go","body":"@@ -0,0 +1 @@\n+package list"},
 {"number":3,"title":"docs/guide/keys.md","body":""}]}`

func files(sha string, cached bool) map[string]any {
	return map[string]any{"repo": "demo/repo", "kind": "files", "number": 73.0, "sha": sha, "cached": cached}
}
func patches(sha, head string, page float64, cached bool) map[string]any {
	return map[string]any{"repo": "demo/repo", "kind": "patches", "number": 73.0, "sha": sha, "headSha": head, "page": page, "cached": cached}
}

// early is the next request for what nobody looks at yet.
func (p *panel) early(t *testing.T, want map[string]any) requestProbe {
	t.Helper()
	r := receive(t, p.ahead)
	if got := decode(t, r); !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %v, want %v", r.name, got, want)
	}
	return r
}
func pullDetail(cached bool) map[string]any {
	return map[string]any{"repo": "demo/repo", "kind": "pulls", "number": 73.0, "pr": 0.0, "cached": cached}
}
func patch(number float64, sha string) map[string]any {
	return map[string]any{"repo": "demo/repo", "kind": "files", "number": number, "pr": 73.0, "sha": sha}
}
func tick(action, path string) map[string]any {
	return map[string]any{"repo": "demo/repo", "action": action, "number": 73.0, "nodeId": "PR_73", "path": path}
}

func openCode(t *testing.T, locale string, dark bool, name string) *panel {
	t.Helper()
	p := openTab(t, locale, dark, commented)
	// The files are on their way before their tab is opened.
	list := p.early(t, files("", true))
	p.press(t, name)
	p.answer(t, list, fileRows, "src/list.go")
	return p
}

func TestCode(t *testing.T) {
	for _, tc := range []struct {
		locale, code, counts, split, diff, edit, hide string
		dark                                          bool
	}{
		{"en-US", "Code", "3 files · 1 / 3 Viewed", "Side by side", "Open in the diff viewer", "Open in editor", "Hide tests", false},
		{"zh-CN", "代码", "3 个文件 · 1 / 3 已查看", "并排视图", "在 Diff 查看器中打开", "在编辑器中打开", "隐藏测试文件", true},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			p := openCode(t, tc.locale, tc.dark, tc.code)
			p.expect(t, tc.counts)
			// So are the first patches, which one answer brings together.
			p.answer(t, p.early(t, patches("", headSHA, 1, true)), filePatches, "")
			p.press(t, "src/list.go")
			check(t, p.Rest())
			capture(t, p, tc.locale+"-code")
			for _, text := range []string{"package list", "var a int", "var a int64", "var b int"} {
				p.expect(t, text)
			}
			// Opening a file only shows its changes here. Other views are asked for.
			p.quiet(t)
			p.icon(t, tc.diff)
			diff := receive(t, p.requests)
			if args := decode(t, diff); diff.name != "github.showDiff" || args["title"] != "src/list.go" || args["originalTitle"] != "PR #73 (base)" {
				t.Fatalf("unexpected diff: %s %s", diff.name, diff.args)
			}
			p.answer(t, diff, `{"ok":true}`, "")
			p.icon(t, tc.edit)
			p.answer(t, p.request(t, "github.openFile", map[string]any{"path": "src/list.go", "line": 2.0}), `{"ok":true}`, "")
			before := p.bounds(t, "var a int64")
			p.icon(t, tc.split)
			check(t, p.Rest())
			capture(t, p, tc.locale+"-code-split")
			if left, right := p.bounds(t, "var a int"), p.bounds(t, "var a int64"); left.Y != right.Y || right.X <= left.X+200 || right.X == before.X {
				t.Fatalf("not side by side: %v %v", left, right)
			}
			p.icon(t, tc.hide)
			if p.hasButton("src/list_test.go") || !p.hasButton("src/list.go") {
				t.Fatal("tests are not hidden", p.Texts())
			}
		})
	}
}

func TestViewedFiles(t *testing.T) {
	p := openCode(t, "en-US", false, "Code")
	p.icon(t, "Viewed: src/list.go")
	// Shown at once, and taken back when GitHub refuses.
	p.expect(t, "3 files · 2 / 3 Viewed")
	p.answer(t, p.request(t, "github.act", tick("viewed", "src/list.go")), `{"ok":true}`, "")
	p.expect(t, "3 files · 2 / 3 Viewed")
	p.icon(t, "Viewed: src/list_test.go")
	p.expect(t, "3 files · 1 / 3 Viewed")
	p.answer(t, p.request(t, "github.act", tick("unviewed", "src/list_test.go")), `{"ok":false}`, "GitHub did not save which files you viewed.")
	p.expect(t, "3 files · 2 / 3 Viewed")
	p.quiet(t)
}

func TestCodeFolders(t *testing.T) {
	p := openCode(t, "en-US", false, "Code")
	p.icon(t, "Show folders")
	check(t, p.Rest())
	for _, text := range []string{"docs/guide", "keys.md", "src", "list.go", "list_test.go"} {
		p.expect(t, text)
	}
	capture(t, p, "en-US-code-folders")
	p.press(t, "src")
	if p.shows(t, "list.go") || !p.shows(t, "keys.md") {
		t.Fatal("the folder does not fold", p.Texts())
	}
	check(t, p.ClickLabel("Filter files"))
	check(t, p.Type("LIST_"))
	check(t, p.Frame())
	p.expect(t, "list_test.go")
	if p.shows(t, "list.go") || p.shows(t, "keys.md") {
		t.Fatal("the filter keeps too much", p.Texts())
	}
	p.icon(t, "Show folders")
	p.expect(t, "src/list.go")
}

func TestCodeLoads(t *testing.T) {
	const failed, changed = "Could not load this file. Click to retry.", "The pull request changed. Refresh to see this file."
	p := openCode(t, "en-US", false, "Code")
	first := p.early(t, patches("", headSHA, 1, true))
	p.icon(t, "Expand all")
	// They were asked for before, and fail together.
	p.answer(t, first, "", failed)
	p.press(t, failed)
	// The list has moved on, and the second file is not in the answer.
	p.answer(t, p.early(t, patches("", headSHA, 1, true)), `{"patches":[{"number":1,"title":"src/other.go","body":""},{"number":3,"title":"docs/guide/keys.md","body":""}]}`, changed)
	p.expect(t, "No text diff for this file.")
	alone := p.request(t, "github.detail", patch(2, ""))
	p.answer(t, alone, "", failed)
	p.press(t, failed)
	p.answer(t, p.request(t, "github.detail", patch(2, "")), `{"title":"src/list_test.go","body":"@@ -0,0 +1 @@\n+package list","state":"added","author":"","url":""}`, "package list")
	p.press(t, changed)
	p.answer(t, p.take(t, "github.detail"), strings.ReplaceAll(commented, headSHA, reviewedHead), "")
	p.answer(t, p.take(t, "github.list"), fileRows, "")
	// Newer commits: every open file is read again, and not from what the backend kept.
	p.answer(t, p.request(t, "github.list", patches("", reviewedHead, 1, false)), `{"patches":[
 {"number":1,"title":"src/list.go","body":"@@ -0,0 +1 @@\n+newer 1"},
 {"number":2,"title":"src/list_test.go","body":"@@ -0,0 +1 @@\n+newer 2"},
 {"number":3,"title":"docs/guide/keys.md","body":"@@ -0,0 +1 @@\n+newer 3"}]}`, "newer 1")
	p.expect(t, "newer 2")
	p.expect(t, "newer 3")
	p.quiet(t)
}

// Files beyond the first patches are read when they are opened, by the page.
func TestCodeLoadsByThePage(t *testing.T) {
	var rows, more []string
	for i := 1; i <= 12; i++ {
		rows = append(rows, fmt.Sprintf(`{"number":%d,"title":"f%02d.txt","state":"modified","url":"","author":""}`, i, i))
		more = append(more, fmt.Sprintf(`{"number":%d,"title":"f%02d.txt","body":"@@ -0,0 +1 @@\n+text %d"}`, i, i, i))
	}
	p := openTab(t, "en-US", false, commented)
	list := p.early(t, files("", true))
	p.press(t, "Code")
	p.answer(t, list, `{"repo":"demo/repo","hasNext":false,"items":[`+strings.Join(rows, ",")+`]}`, "f01.txt")
	p.answer(t, p.early(t, patches("", headSHA, 1, true)), `{"patches":[`+strings.Join(more[:10], ",")+`]}`, "")
	if len(p.ahead) != 0 {
		t.Fatal("reads files that nobody opened")
	}
	p.press(t, "f12.txt")
	p.answer(t, p.early(t, patches("", headSHA, 2, true)), `{"patches":[`+strings.Join(more[10:], ",")+`]}`, "text 12")
	p.press(t, "f11.txt")
	p.expect(t, "text 11")
	p.press(t, "f01.txt")
	p.expect(t, "text 1")
	p.quiet(t)
}

// Patches that are too large together are read one by one, but only for who opens them.
func TestLargePatchesWaitToBeOpened(t *testing.T) {
	p := openCode(t, "en-US", false, "Code")
	p.answer(t, p.early(t, patches("", headSHA, 1, true)), `{"patches":[]}`, "")
	p.quiet(t)
	p.press(t, "src/list_test.go")
	p.answer(t, p.request(t, "github.detail", patch(2, "")), `{"title":"src/list_test.go","body":"@@ -0,0 +1 @@\n+package list","state":"added","author":"","url":""}`, "package list")
	p.quiet(t)
}

// What the backend had kept shows at once, and gives way to what it reads behind it.
func TestStaleAnswersAreReadAgain(t *testing.T) {
	stale := func(data string) string { return strings.Replace(data, "{", `{"stale":true,`, 1) }
	p := openSurface(t, "en-US", false, tabTitle)
	p.answer(t, p.request(t, "github.detail", pullDetail(true)), stale(commented), "Navigate the list with arrow keys.")
	again := p.request(t, "github.detail", pullDetail(false))
	p.answer(t, p.early(t, files("", true)), stale(fileRows), "")
	list := p.request(t, "github.list", files("", false))
	p.answer(t, p.early(t, patches("", headSHA, 1, true)), filePatches, "")
	p.press(t, "Code")
	p.press(t, "src/list.go")
	p.expect(t, "var a int64")
	// The same commit: the patches stay.
	p.answer(t, list, fileRows, "")
	p.expect(t, "var a int64")
	// Other commits: the list and the patches are of the past.
	p.answer(t, again, strings.ReplaceAll(commented, headSHA, reviewedHead), "")
	p.answer(t, p.request(t, "github.list", files("", false)), fileRows, "")
	p.answer(t, p.early(t, patches("", reviewedHead, 1, true)), strings.Replace(filePatches, "int64", "int32", 1), "var a int32")
	p.quiet(t)
}

func TestCodeOfOneCommit(t *testing.T) {
	p := openCode(t, "en-US", false, "Code")
	p.early(t, patches("", headSHA, 1, true))
	p.press(t, "All commits")
	check(t, p.Rest())
	capture(t, p, "en-US-commits")
	// The newest commit is on top, by the first line of its message.
	if p.bounds(t, "Improve focus handling").Y >= p.bounds(t, "Initial import").Y {
		t.Fatal(p.Texts())
	}
	p.press(t, "Initial import")
	check(t, p.Frame())
	one := `{"repo":"demo/repo","hasNext":false,"items":[{"number":1,"title":"README.md","state":"added","url":"","author":"","additions":1}]}`
	p.answer(t, p.early(t, files(firstSHA, true)), one, "README.md")
	p.expect(t, "9b7d011")
	if p.shows(t, "src/list.go") {
		t.Fatal("files of another commit")
	}
	p.press(t, "README.md")
	p.answer(t, p.early(t, patches(firstSHA, headSHA, 1, true)), `{"patches":[{"number":1,"title":"README.md","body":"@@ -0,0 +1 @@\n+hello"}]}`, "hello")
	// The project has the newest version, not this one.
	if p.hasButton("Open in editor") {
		t.Fatal("opens another version")
	}
}

func TestChecks(t *testing.T) {
	failing := strings.Replace(commented, `"checksTotal":3`, `"checksTotal":3,"checksFailed":1`, 1)
	p := openTab(t, "en-US", false, failing)
	p.press(t, "1 of 3 failed")
	rows := `{"repo":"demo/repo","hasNext":false,"items":[
 {"number":11,"title":"Build","state":"success","author":"","url":""},
 {"number":12,"title":"Unit tests","state":"failure","author":"","url":"https://github.com/demo/repo/runs/12"}]}`
	p.answer(t, p.request(t, "github.list", map[string]any{"repo": "demo/repo", "kind": "checks", "number": 73.0}), rows, "Unit tests")
	if p.bounds(t, "Unit tests").Y >= p.bounds(t, "Build").Y {
		t.Fatal("the failure is not first")
	}
	p.press(t, "Unit tests")
	p.answer(t, p.request(t, "github.detail", map[string]any{"repo": "demo/repo", "kind": "checks", "number": 12.0, "pr": 73.0}),
		`{"title":"Unit tests","body":"### 2 tests failed","state":"failure","author":"","url":""}`, "2 tests failed")
	capture(t, p, "en-US-checks")
	p.press(t, "Open on GitHub")
	p.answer(t, p.request(t, "github.openUrl", map[string]any{"url": "https://github.com/demo/repo/runs/12"}), `{"ok":true}`, "")
	p.press(t, "Unit tests")
	if p.shows(t, "2 tests failed") {
		t.Fatal("the output does not fold")
	}
}

func TestArtifacts(t *testing.T) {
	p := openTab(t, "zh-CN", false, commented)
	p.press(t, "构件")
	list := p.request(t, "github.list", map[string]any{"repo": "demo/repo", "kind": "artifacts", "number": 73.0})
	p.answer(t, list, "", "加载失败，点击重试。")
	p.press(t, "加载失败，点击重试。")
	p.answer(t, receive(t, p.requests), `{"repo":"demo/repo","hasNext":false,"items":[
 {"number":1,"title":"logs","state":"available","author":"Desktop CI","url":"https://github.com/demo/repo/a/1","size":2048},
 {"number":2,"title":"coverage","state":"expired","author":"Desktop CI","url":"https://github.com/demo/repo/a/2","size":1}]}`, "logs")
	p.expect(t, "已过期")
	capture(t, p, "zh-CN-artifacts")
	p.press(t, "coverage")
	p.quiet(t)
	p.press(t, "logs")
	p.request(t, "github.openUrl", map[string]any{"url": "https://github.com/demo/repo/a/1"}).reply <- `{"ok":true}`
}

// openPage is the page that shows what is pressed in the sidebar.
func openPage(t *testing.T, locale string, dark bool, target string) *panel {
	t.Helper()
	title := "Pull Requests"
	if strings.HasPrefix(locale, "zh") {
		title = "拉取请求"
	}
	p := openSurface(t, locale, dark, title)
	p.answer(t, p.take(t, "github.page"), target, "")
	p.resizeEditor(t, 960, 800)
	return p
}

// answerPull gives the page the pull request it just started to show.
func (p *panel) answerPull(t *testing.T, number int, data, want string) {
	t.Helper()
	check(t, p.Frame())
	p.answer(t, p.take(t, "github.review"), noReviews, "")
	r := p.take(t, "github.detail")
	if got := decode(t, r)["number"]; got != float64(number) {
		t.Fatalf("shows %v, not %d", got, number)
	}
	p.answer(t, r, data, want)
}

// turnTo is what the sidebar does to a page that is open already.
func (p *panel) turnTo(t *testing.T, target string) {
	t.Helper()
	deliverChange(t, p, "page")
	check(t, p.Frame())
	p.answer(t, p.request(t, "github.page", map[string]any{}), target, "")
	check(t, p.Frame())
}

func TestSidebarOpensThePage(t *testing.T) {
	side := openPanel(t, "en-US", false)
	side.answer(t, side.answerRepos(t, noRepos), pageRows, "Add keyboard navigation")
	side.open(t, "Add keyboard navigation")
	item := map[string]any{"title": "Add keyboard navigation", "state": "open", "author": "alex", "url": "", "headRef": "", "baseRef": "", "updatedAt": "", "additions": 687.0, "deletions": 65.0}
	want := map[string]any{"onPage": true, "repo": "demo/repo", "kind": "pulls", "number": 73.0, "item": item}
	side.answer(t, side.request(t, "github.openEditor", want), `{"ok":true}`, "")
	side.icon(t, "View")
	side.icon(t, "Issues")
	side.open(t, "Broken tab")
	item["title"], item["author"], item["additions"], item["deletions"] = "Broken tab", "lee", 0.0, 0.0
	want = map[string]any{"onPage": true, "repo": "demo/repo", "kind": "issues", "number": 91.0, "item": item}
	side.answer(t, side.request(t, "github.openEditor", want), `{"ok":true}`, "")
}

// The page says what the list knew while it reads the rest.
func TestPageShowsTheListEntryFirst(t *testing.T) {
	for _, tc := range []struct{ locale, loading string }{{"en-US", "Loading…"}, {"zh-CN", "正在加载…"}} {
		t.Run(tc.locale, func(t *testing.T) {
			p := openPage(t, tc.locale, tc.locale == "zh-CN", noTarget)
			p.turnTo(t, strings.Replace(pageTarget, "{", `{"item":{"title":"Add keyboard navigation","state":"open","author":"alex","url":"https://github.com/demo/repo/pull/73","headRef":"keys","baseRef":"main","updatedAt":"2026-12-19T10:00:00Z","additions":687,"deletions":65},`, 1))
			for _, text := range []string{"Add keyboard navigation", "alex", "main", "keys", "+687", tc.loading} {
				p.expect(t, text)
			}
			// Nothing can be done with it before it was read.
			if p.hasButton("Merge") || p.hasButton("合并") {
				t.Fatal("offers to merge what was not read")
			}
			capture(t, p, tc.locale+"-page-first")
			p.answerPull(t, 73, commented, "Navigate the list with arrow keys.")
			p.expect(t, "Add keyboard navigation")
			// Without a usable entry the page waits as before.
			p.turnTo(t, `{"item":{"title":7},"repo":"demo/repo","kind":"pulls","number":88}`)
			p.expect(t, tc.loading)
			if p.shows(t, "Add keyboard navigation") {
				t.Fatal("the title of another pull request")
			}
			p.answerPull(t, 88, otherDetail, "Focus returns to the editor.")
		})
	}
}

func TestPageKeepsEachPullRequest(t *testing.T) {
	for _, tc := range []struct{ locale, empty, comment string }{
		{"en-US", "Select a pull request to read it here.", "Leave a comment"},
		{"zh-CN", "在侧栏选择一个拉取请求，在这里阅读。", "发表评论"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			p := openPage(t, tc.locale, tc.locale == "zh-CN", noTarget)
			if !p.says(tc.empty) {
				t.Fatal(p.Texts())
			}
			p.turnTo(t, pageTarget)
			p.answerPull(t, 73, commented, "Navigate the list with arrow keys.")
			capture(t, p, tc.locale+"-page")
			p.write(t, tc.comment, "unsent")
			p.turnTo(t, strings.Replace(pageTarget, "73", "88", 1))
			p.answerPull(t, 88, otherDetail, "Focus returns to the editor.")
			if p.shows(t, "unsent") || p.shows(t, "Navigate the list with arrow keys.") {
				t.Fatal("two pull requests at once")
			}
			// What was written is still there, and nothing loads again.
			p.turnTo(t, pageTarget)
			p.expect(t, "Navigate the list with arrow keys.")
			check(t, p.Rest())
			if !p.shows(t, "unsent") {
				p.icon(t, tc.comment)
				check(t, p.Rest())
				p.expect(t, "unsent")
			}
			p.quiet(t)
			p.turnTo(t, noTarget)
			p.expect(t, "Navigate the list with arrow keys.")
			p.quiet(t)
		})
	}
}

func TestPageMenu(t *testing.T) {
	p := openPage(t, "en-US", false, pageTarget)
	p.answerPull(t, 73, commented, "Navigate the list with arrow keys.")
	call := func(action string) map[string]any {
		return map[string]any{"action": action, "repo": "demo/repo", "number": 73.0}
	}
	copied := map[string]any{"level": "info", "text": "Copied"}
	for _, tc := range []struct {
		menu, row, name string
		want            map[string]any
		reply, copy     string
	}{
		{"More actions", "Open on GitHub", "github.openUrl", map[string]any{"url": "https://github.com/demo/repo/pull/73"}, `{"ok":true}`, ""},
		{"More actions", "Copy URL", "github.notify", copied, `{"ok":true}`, "https://github.com/demo/repo/pull/73"},
		{"More actions", "Copy number", "github.notify", copied, `{"ok":true}`, "#73"},
		{"Check out", "Copy checkout command", "github.notify", copied, `{"ok":true}`, "gh pr checkout 73"},
		{"Check out", "Copy branch name", "github.notify", copied, `{"ok":true}`, "keys"},
		{"More actions", "Open in its own tab", "github.openEditor", map[string]any{"repo": "demo/repo", "kind": "pulls", "number": 73.0}, `{"ok":true}`, ""},
		{"More actions", "Ask", "github.review", call("ask"), `{"ok":true}`, ""},
		{"More actions", "Explain this PR", "github.review", call("explain"), `{"ok":true}`, ""},
		{"More actions", "Fix problems in a conversation", "github.review", call("fix"), `{"ok":true}`, ""},
		{"More actions", "Refresh", "github.detail", pullDetail(false), commented, ""},
	} {
		p.icon(t, tc.menu)
		check(t, p.Rest())
		if tc.row == "Open on GitHub" {
			capture(t, p, "en-US-page-menu")
		}
		// Not a button of the page with the same name.
		var row ui.Rect
		for _, text := range p.Snapshot().Texts {
			if text.Value == tc.row {
				row = text.Bounds // The menu is drawn last.
			}
		}
		if row.Width == 0 {
			t.Fatalf("no menu row %q in %q", tc.row, p.Texts())
		}
		check(t, p.Click(row.X+row.Width/2, row.Y+row.Height/2))
		check(t, p.Frame())
		p.answer(t, p.request(t, tc.name, tc.want), tc.reply, "")
		check(t, p.Rest())
		if got := p.Driver().Clipboard(); tc.copy != "" && got != tc.copy {
			t.Fatalf("%s: %q", tc.row, got)
		}
	}
}

// Work on one pull request goes on while another one is shown.
func TestPageFinishesHiddenWrites(t *testing.T) {
	p := openPage(t, "en-US", false, pageTarget)
	p.answerPull(t, 73, commented, "Navigate the list with arrow keys.")
	p.write(t, "Leave a comment", "Looks good.")
	p.press(t, "Comment")
	act := p.request(t, "github.act", map[string]any{"repo": "demo/repo", "action": "comment", "number": 73.0, "body": "Looks good."})
	p.turnTo(t, strings.Replace(pageTarget, "73", "88", 1))
	p.answerPull(t, 88, otherDetail, "Focus returns to the editor.")
	p.answer(t, act, sent, "")
	check(t, p.Frame())
	if got := decode(t, p.take(t, "github.detail")); got["number"] != 73.0 {
		t.Fatal(got)
	}
	p.expect(t, "Focus returns to the editor.")
}
