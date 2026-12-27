package sessions

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCategoryOf(t *testing.T) {
	data, err := os.ReadFile("testdata/folder-categories.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			CWD, UserHome string
			Category      FolderCategory
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) < 30 {
		t.Fatalf("%d cases", len(fixture.Cases))
	}
	for _, test := range fixture.Cases {
		if got := CategoryOf(test.CWD, test.UserHome); got != test.Category {
			t.Errorf("CategoryOf(%q, %q) = %q, want %q", test.CWD, test.UserHome, got, test.Category)
		}
	}
	for path, want := range map[string]FolderCategory{
		// Relative paths have none.
		"": "", "project": "", "./tmp": "", "C:tmp": "", "~/.codex": "",
		// An extended-length path is classified like its ordinary form, when it has one.
		`\\?\C:\`:                         FolderRoot,
		`\\?\UNC\server\share`:            FolderRoot,
		`\\?\unc\SERVER\Share`:            FolderRoot,
		`\\?\C:\Windows\Temp\run`:         FolderTemporary,
		"//?/C:/Temp/run":                 FolderTemporary,
		`\\?\C:\Users\Me\.codex\work`:     FolderHidden,
		`\\?\C:\work\repo`:                "",
		`\\?\C:\Windows\Temp\run.`:        "",
		`\\?\C:\Windows\Temp\run `:        "",
		`\\?\C:\Windows\Temp\CON`:         "",
		`\\?\C:\Windows\Temp\..\run`:      "",
		`\\?\Volume{fixture}\Users\Me\.a`: "",
		`\\?\UNC\server`:                  "",
	} {
		if got := CategoryOf(path, "/Users/me"); got != want {
			t.Errorf("CategoryOf(%q) = %q, want %q", path, got, want)
		}
	}
}
