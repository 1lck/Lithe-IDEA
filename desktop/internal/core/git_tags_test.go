package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func initTagTestRepo(t *testing.T) string {
	t.Helper()
	root := initIndexingGitRepo(t)
	runGit(t, root, "config", "core.autocrlf", "false")
	runGit(t, root, "config", "user.email", "test@example.com")
	runGit(t, root, "config", "user.name", "Lithe Test")
	if err := os.WriteFile(filepath.Join(root, "example.txt"), []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "example.txt")
	runGit(t, root, "commit", "-qm", "initial")
	return root
}

// TestGitTagsMatchesCoreFixture verifies git.tags against the shared Core
// fixture setup from rust/crates/core/src/tests/git.rs, including nested
// annotated tags peeled all the way to the target commit.
func TestGitTagsMatchesCoreFixture(t *testing.T) {
	root := initTagTestRepo(t)
	runGit(t, root, "-c", "tag.gpgSign=false", "tag", "-a", "shared", "-m", "annotated subject")
	runGit(t, root, "-c", "tag.gpgSign=false", "tag", "-a", "nested", "refs/tags/shared", "-m", "nested subject")
	runGit(t, root, "tag", "v-light")
	commit := runGit(t, root, "rev-parse", "HEAD")

	raw, err := os.ReadFile(contractfixture.CoreFixture("git/remote-tag-catalog-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Expected struct {
			Tags []struct {
				Name        string  `json:"name"`
				IsAnnotated bool    `json:"isAnnotated"`
				Message     *string `json:"message"`
			} `json:"tags"`
		} `json:"expected"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}

	tags, err := NewClient().GitTags(testContext(t), root)
	if err != nil {
		t.Fatalf("GitTags: %v", err)
	}
	byName := make(map[string]GitTag, len(tags))
	for _, tag := range tags {
		byName[tag.Name] = tag
	}
	if len(fixture.Expected.Tags) == 0 {
		t.Fatal("fixture has no expected tags")
	}
	for _, want := range fixture.Expected.Tags {
		got, ok := byName[want.Name]
		if !ok {
			t.Fatalf("missing tag %q in %+v", want.Name, tags)
		}
		if got.IsAnnotated != want.IsAnnotated {
			t.Errorf("tag %q IsAnnotated = %v, want %v", want.Name, got.IsAnnotated, want.IsAnnotated)
		}
		if got.TargetID != commit {
			t.Errorf("tag %q TargetID = %q, want %q", want.Name, got.TargetID, commit)
		}
		if got.ObjectID == "" {
			t.Errorf("tag %q has empty ObjectID", want.Name)
		}
		if got.IsAnnotated && got.ObjectID == got.TargetID {
			t.Errorf("annotated tag %q ObjectID == TargetID (%q), want distinct tag object ID", want.Name, got.ObjectID)
		}
		if !got.IsAnnotated && got.ObjectID != got.TargetID {
			t.Errorf("lightweight tag %q ObjectID = %q != TargetID = %q", want.Name, got.ObjectID, got.TargetID)
		}
		if got.Date == "" {
			t.Errorf("tag %q has empty Date", want.Name)
		}
		switch {
		case want.Message != nil && (got.Message == nil || *got.Message != *want.Message):
			t.Errorf("tag %q Message = %v, want %q", want.Name, got.Message, *want.Message)
		case want.Message == nil && !got.IsAnnotated && (got.Message == nil || *got.Message != "initial"):
			// Core formats %(contents:subject), which returns the target commit subject for lightweight tags.
			t.Errorf("lightweight tag %q Message = %v, want commit subject %q", want.Name, got.Message, "initial")
		}
	}
}

func TestGitTagsEmptyRepoAndInvalidRoot(t *testing.T) {
	root := initTagTestRepo(t)
	tags, err := NewClient().GitTags(testContext(t), root)
	if err != nil {
		t.Fatalf("GitTags on repo without tags: %v", err)
	}
	if tags == nil || len(tags) != 0 {
		t.Fatalf("GitTags on repo without tags = %#v, want non-nil empty slice", tags)
	}

	if _, err := NewClient().GitTags(testContext(t), t.TempDir()); err == nil {
		t.Fatal("GitTags on non-git directory returned nil error")
	} else {
		var coreErr *Error
		if !errors.As(err, &coreErr) {
			t.Fatalf("GitTags error = %T (%v), want *core.Error", err, err)
		}
	}
}

func TestDecodeGitTagsRejectsMalformedPayload(t *testing.T) {
	cases := []struct {
		name string
		tags *[]GitTag
	}{
		{name: "nil list", tags: nil},
		{name: "empty name", tags: &[]GitTag{{ObjectID: "abc", TargetID: "def"}}},
		{name: "empty objectId", tags: &[]GitTag{{Name: "v1", TargetID: "def"}}},
		{name: "empty targetId", tags: &[]GitTag{{Name: "v1", ObjectID: "abc"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeGitTags(tc.tags)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeParseFailed || coreErr.Command != "git.tags" {
				t.Fatalf("decodeGitTags(%s) err = %#v, want CodeParseFailed on git.tags", tc.name, err)
			}
		})
	}
}
