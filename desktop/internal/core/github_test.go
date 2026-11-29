package core

import (
	"encoding/json"
	"testing"
)

// TestGitHubListReleasesByTagPrefix covers listReleases for one plugin of a repository that
// publishes several: with a tag prefix, Core plans the larger page, keeps only the releases
// tagged with that prefix, and gives each the version its tag ends with; without one every
// release is kept, as before.
func TestGitHubListReleasesByTagPrefix(t *testing.T) {
	client := NewClient()
	repository := GitHubRepo{Owner: "Lithe-IDEA", Name: "lithe-ai-plugins"}
	prefix := "codex-v"
	plan, err := client.GitHubRequestPlan(testContext(t), GitHubRequest{Operation: "listReleases", Repository: &repository, TagPrefix: &prefix})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Path != "/repos/Lithe-IDEA/lithe-ai-plugins/releases" || plan.Query["per_page"] != "100" {
		t.Fatalf("plan = %+v, want the releases path read 100 at a time", plan)
	}
	unfiltered, err := client.GitHubRequestPlan(testContext(t), GitHubRequest{Operation: "listReleases", Repository: &repository})
	if err != nil {
		t.Fatal(err)
	}
	if unfiltered.Query["per_page"] != "20" {
		t.Fatalf("plan without a prefix = %+v, want 20 at a time", unfiltered)
	}

	body := `[
		{"tag_name": "claude-code-v0.0.2", "published_at": "2026-11-29T10:00:00Z", "html_url": "https://github.com/Lithe-IDEA/lithe-ai-plugins/releases/tag/claude-code-v0.0.2"},
		{"tag_name": "codex-v0.0.2", "published_at": "2026-11-28T10:00:00Z", "html_url": "https://github.com/Lithe-IDEA/lithe-ai-plugins/releases/tag/codex-v0.0.2"},
		{"tag_name": "codex-v0.0.1", "published_at": "2026-11-27T10:00:00Z", "html_url": "https://github.com/Lithe-IDEA/lithe-ai-plugins/releases/tag/codex-v0.0.1"},
		{"tag_name": "nightly", "published_at": "2026-11-26T10:00:00Z", "html_url": "https://github.com/Lithe-IDEA/lithe-ai-plugins/releases/tag/nightly"}
	]`
	type release struct {
		TagName string  `json:"tagName"`
		Version *string `json:"version"`
	}
	read := func(tagPrefix *string) []release {
		t.Helper()
		raw, err := client.GitHubNormalizeResponse(testContext(t), "listReleases", tagPrefix, 200, body)
		if err != nil {
			t.Fatal(err)
		}
		var releases []release
		if err := json.Unmarshal(raw, &releases); err != nil {
			t.Fatal(err)
		}
		return releases
	}
	own := read(&prefix)
	if len(own) != 2 || own[0].TagName != "codex-v0.0.2" || own[1].TagName != "codex-v0.0.1" {
		t.Fatalf("releases with prefix %q = %+v, want the two codex releases newest first", prefix, own)
	}
	if own[0].Version == nil || *own[0].Version != "0.0.2" {
		t.Fatalf("version of %s = %v, want 0.0.2", own[0].TagName, own[0].Version)
	}
	every := read(nil)
	if len(every) != 4 {
		t.Fatalf("releases without a prefix = %+v, want all four", every)
	}
	if last := every[3]; last.TagName != "nightly" || last.Version != nil {
		t.Fatalf("a tag that ends in no version reads %+v, want version null", last)
	}
}
