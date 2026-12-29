package core

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestGitCommitChecksAndSources(t *testing.T) {
	root := committedRepository(t)
	client := NewClient()
	runGit(t, root, "config", "user.email", "test@example.invalid")
	runGit(t, root, "config", "commit.template", "template.txt")
	writeFile(t, filepath.Join(root, "template.txt"), "# Instructions\nSummary\n\nBody\n")
	sources, err := client.GitCommitMessageSources(t.Context(), root, 1)
	if err != nil || sources.Template != "Summary\n\nBody" || !slices.Equal(sources.Recent, []string{"base"}) {
		t.Fatalf("sources = %+v, error = %v", sources, err)
	}
	for _, name := range []string{"a[1].txt", "a1.txt"} {
		writeFile(t, filepath.Join(root, name), "start\n// FIXME later\n")
	}
	runGit(t, root, "add", "--all")
	writeFile(t, filepath.Join(root, "a[1].txt"), "unstaged\n")
	message := "提交说明\nbody"
	result, err := client.GitCommitChecks(t.Context(), GitCommitChecksRequest{Root: root, Message: &message, Rules: &GitCommitMessageRules{SubjectLimit: 3, BlankLine: true}, TODO: true, Paths: []string{"a[1].txt"}})
	if err != nil || result.Truncated || len(result.Findings) != 3 {
		t.Fatalf("findings = %+v, error = %v", result, err)
	}
	f := result.Findings
	if f[0].Kind != CommitFindingSubjectTooLong || f[0].Length != 4 || f[0].Limit != 3 || f[1].Kind != CommitFindingMissingBlank || f[2].Kind != CommitFindingTODO || f[2].Path != "a[1].txt" || f[2].Line != 2 || f[2].Text != "// FIXME later" {
		t.Fatalf("findings = %+v", f)
	}
}
