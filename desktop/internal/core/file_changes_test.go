package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestClipboardCopyUsesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("workspace/clipboard-copy-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		SourceEntries map[string]string `json:"sourceEntries"`
		Copies        []struct {
			ID, Path, Target, Kind string
			CopiedFiles            map[string]string `json:"copiedFiles"`
		} `json:"copies"`
		InvalidSourcePaths []string `json:"invalidSourcePaths"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	source, target := t.TempDir(), t.TempDir()
	for name, text := range fixture.SourceEntries {
		writeFile(t, filepath.Join(source, filepath.FromSlash(name)), text)
	}
	client, ctx := NewClient(), testContext(t)
	for _, tc := range fixture.Copies {
		t.Run(tc.ID, func(t *testing.T) {
			entry, err := client.CopyWorkspaceEntryFrom(ctx, target, source, tc.Path, tc.Target)
			if err != nil || entry.Path != tc.Target || entry.Kind != tc.Kind || entry.FullPath != filepath.Join(target, filepath.FromSlash(tc.Target)) {
				t.Fatalf("copy receipt = %+v, %v", entry, err)
			}
			for name, want := range tc.CopiedFiles {
				got, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(name)))
				if err != nil || string(got) != want {
					t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
				}
			}
			_, err = client.CopyWorkspaceEntryFrom(ctx, target, source, tc.Path, tc.Target)
			requireCode(t, err, CodeEntryExists)
		})
	}
	for _, invalid := range fixture.InvalidSourcePaths {
		_, err := client.CopyWorkspaceEntryFrom(ctx, target, source, invalid, "refused")
		requireCode(t, err, CodeInvalidRequest)
	}
}

func TestPlanWorkspacePasteUsesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("workspace/file-copy-names-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Paste []struct {
			ID      string `json:"id"`
			Request struct {
				Items           []WorkspaceCopyItem `json:"items"`
				Existing        []string            `json:"existing"`
				CaseInsensitive bool                `json:"caseInsensitive"`
			} `json:"request"`
			Names []string `json:"names"`
		} `json:"paste"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fixture.Paste {
		t.Run(tc.ID, func(t *testing.T) {
			names, err := NewClient().PlanWorkspacePaste(testContext(t), tc.Request.Items, tc.Request.Existing, tc.Request.CaseInsensitive)
			if err != nil || !slices.Equal(names, tc.Names) {
				t.Fatalf("names = %v, %v; want %v", names, err, tc.Names)
			}
		})
	}
}

func TestPlanWorkspaceDuplicateUsesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("workspace/file-copy-names-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Duplicate []struct {
			ID      string `json:"id"`
			Request struct {
				Name            string   `json:"name"`
				IsDirectory     bool     `json:"isDirectory"`
				Existing        []string `json:"existing"`
				CaseInsensitive bool     `json:"caseInsensitive"`
			} `json:"request"`
			Name string `json:"name"`
		} `json:"duplicate"`
		InvalidNames []string `json:"invalidNames"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), testContext(t)
	for _, tc := range fixture.Duplicate {
		t.Run(tc.ID, func(t *testing.T) {
			name, err := client.PlanWorkspaceDuplicate(ctx, tc.Request.Name, tc.Request.IsDirectory, tc.Request.Existing, tc.Request.CaseInsensitive)
			if err != nil || name != tc.Name {
				t.Fatalf("name = %q, %v; want %q", name, err, tc.Name)
			}
		})
	}
	for _, invalid := range fixture.InvalidNames {
		_, err := client.PlanWorkspaceDuplicate(ctx, invalid, false, nil, false)
		requireCode(t, err, CodeInvalidRequest)
	}
}
