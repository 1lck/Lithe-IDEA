package workbench

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestGitHubAgentReviewRounds(t *testing.T) {
	for _, lang := range i18n.Languages {
		d := newGitHubAgentReview(lang)
		initial := d.instructions().prompt.Text()
		reply := d.instructions().reply.Text()
		d.followUp = true
		if initial == "" || reply == "" || d.instructions().prompt.Text() == initial || d.instructions().reply.Text() == reply {
			t.Fatalf("missing distinct review instructions in %v", lang)
		}
		d.instructions().prompt.SetText("recheck")
		d.instructions().reply.SetText("open issues")
		d.followUp = false
		if d.instructions().prompt.Text() != initial || d.instructions().reply.Text() != reply {
			t.Fatal("follow-up changed the initial draft")
		}
	}
}

func TestGitHubAgentReviewManualHandoff(t *testing.T) {
	line := uint64(42)
	sha, patch := "abc123", "+new line"
	pr := &pullRequestTab{
		open: true, selected: 7, repo: &core.GitHubRepo{Owner: "team", Name: "service"},
		detail:   &githubapi.PullRequest{Number: 7, HeadSHA: &sha, Title: "Fix", BaseRef: "main", HeadRef: "topic"},
		comments: []githubapi.Comment{{Body: "old feedback"}},
		threads:  []githubapi.ReviewComment{{Path: "a.go", Line: &line, Body: "recheck here"}},
		checks:   []githubapi.CheckRun{{Name: "unit", Status: "pending"}},
		files:    []githubapi.PullRequestFile{{Path: "a.go", Patch: &patch}},
	}
	d := newGitHubAgentReview(i18n.English)
	pr.agentReview, pr.tab, pr.filesLoaded = d, pullRequestAgentReview, true
	pr.history = &githubReviewRead{repo: *pr.repo, number: 7, head: sha, rows: []string{"headSha=" + sha, "lastReviewSha=previous"}}
	d.selectSession("one")
	d.followUp = true
	d.skill = &agents.ComposerSuggestion{ComposerItem: agents.ComposerItem{Kind: "skill", ID: "opaque", Name: "review"}, InsertText: "$review "}
	c := &agentConversation{transcript: agents.NewTranscript("one", "test", "sample")}
	c.transcript.CanPrompt = true
	c.prompt = "keep"
	if d.stage(c, i18n.English, pr) || c.prompt != "keep" {
		t.Fatal("overwrote a user draft")
	}
	c.prompt = ""
	if !d.stage(c, i18n.English, pr) || len(c.references) != 1 || c.references[0].ID != "opaque" {
		t.Fatal("missing staged skill reference")
	}
	for _, want := range []string{"$review", d.repeat.prompt.Text(), d.repeat.reply.Text(), "team/service #7", "lastReviewSha=previous", sha, "old feedback", "a.go:42 recheck here", "unit: pending", patch} {
		if !strings.Contains(c.prompt, want) {
			t.Errorf("draft missing %q", want)
		}
	}
	if pr.replyField.Text() != "" || pr.replyPending || len(c.transcript.Entries) != 0 {
		t.Fatal("handoff must not send or publish")
	}
	d.selectSession("two")
	if d.skill != nil || d.canStage(c) {
		t.Fatal("session-specific skill or target leaked")
	}
}

func TestGitHubReviewExcerptUTF8(t *testing.T) {
	got := reviewExcerpt(strings.Repeat("评", 100), 32)
	if !utf8.ValidString(got) || got != strings.Repeat("评", 10)+"…" {
		t.Fatalf("invalid excerpt: %q", got)
	}
}

func TestGitHubReviewHistorySnapshot(t *testing.T) {
	var h githubReviewHistory
	if err := json.Unmarshal([]byte(`{"viewer":"me","headSha":"current","baseSha":"base","reviewStatus":"updatedSinceReview","lastReviewSha":"previous","reviews":[{"id":12,"state":"COMMENTED","submittedAt":"today","commitSha":"previous","body":"check this","url":"review-url"}],"threads":[{"id":"T","path":"x.go","line":3,"isResolved":true,"isOutdated":false,"comments":{"nodes":[{"author":{"login":"peer"},"body":"discussion","url":"comment-url"}]}}]}`), &h); err != nil {
		t.Fatal(err)
	}
	rows, partial := h.render()
	if partial {
		t.Fatal("unexpected truncation")
	}
	for _, want := range []string{"@me", "baseSha=base", "headSha=current", "lastReviewSha=previous", "review 12", "check this", "review-url", "x.go:3", "resolved=true outdated=false", "@peer", "discussion", "comment-url"} {
		if !strings.Contains(strings.Join(rows, "\n"), want) {
			t.Errorf("missing %s", want)
		}
	}
	h.Reviews[0].Body = strings.Repeat("评", 2000)
	if _, partial := h.render(); !partial {
		t.Fatal("truncation not reported")
	}
	repo := core.GitHubRepo{Owner: "team", Name: "repo"}
	pr := &pullRequestTab{repo: &repo, open: true, tab: pullRequestAgentReview, selected: 1, filesLoaded: true, detail: &githubapi.PullRequest{Number: 1, HeadSHA: &h.HeadSHA}}
	r := &githubReviewRead{repo: repo, number: 1, head: h.HeadSHA, rows: rows}
	pr.history = r
	if !pr.reviewReady() {
		t.Fatal("valid snapshot rejected")
	}
	h.HeadSHA = "new"
	if pr.reviewReady() {
		t.Fatal("wrong head accepted")
	}
	if text, _ := githubReviewContext(pr); strings.Contains(text, "previous") {
		t.Fatal("stale review leaked")
	}
	h.HeadSHA = r.head
	pr.detailGen++
	if r.current(pr) {
		t.Fatal("accepted earlier refresh")
	}
	pr.detailGen--
	canceled := false
	r.cancel = func() { canceled = true }
	pr.resetReviewHistory()
	if !canceled || r.current(pr) || pr.reviewReady() {
		t.Fatal("canceled read still active")
	}
}

func TestGitHubReviewPreferenceScope(t *testing.T) {
	repo := &core.GitHubRepo{Owner: "team", Name: "repo"}
	name := reviewPreferenceName(repo)
	repo.Owner = "TEAM"
	if name != reviewPreferenceName(repo) || name == reviewPreferenceName(nil) {
		t.Fatal("bad scope")
	}
	repo.Name = "other"
	if name == reviewPreferenceName(repo) {
		t.Fatal("shared repository settings")
	}
	d := newGitHubAgentReview(i18n.English)
	d.selectSession("ephemeral-session")
	d.repeat.reply.SetText("custom reply")
	v := d.preferences(nil)
	data, err := json.Marshal(v)
	if err != nil || strings.Contains(string(data), d.session) {
		t.Fatal("session persisted")
	}
	d.repeat.reply.SetText("changed")
	d.restore(v)
	if d.repeat.reply.Text() != "custom reply" || d.session != "" {
		t.Fatal("restore failed")
	}
	v.InitialPrompt = "token=private"
	if v.safe("", "") {
		t.Fatal("accepted secret")
	}
}
