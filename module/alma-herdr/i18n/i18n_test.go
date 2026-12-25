package i18n

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestT(t *testing.T) {
	defer Use(Current())
	Use(English)
	if got := T("herdr.pr.open", "Open PR #{{number}}", "number", "5"); got != "Open PR #5" {
		t.Error(got)
	}
	if got := N("herdr.sidebar.wsMore", 1, "{{count}} other", "{{count}} others"); got != "1 other" {
		t.Error(got)
	}
	Use(Chinese)
	if got := T("herdr.pr.open", "Open PR #{{number}}", "number", "5"); got != "打开 PR #5" {
		t.Error(got)
	}
	if got := T("no such key", "English"); got != "English" {
		t.Error(got)
	}
	if Parse("zh_CN.UTF-8") != Chinese || Parse("en-US") != English || Parse("") != English {
		t.Error("Parse")
	}
}

var (
	call  = regexp.MustCompile(`i18n\.[TN]\(\s*"([^"]+)"`)
	value = regexp.MustCompile(`\{\{\w+\}\}`)
)

// Every text of the views has its Chinese, with the same values in it.
func TestEveryKeyIsTranslated(t *testing.T) {
	used := map[string]bool{}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range call.FindAllSubmatchIndex(src, -1) {
			key := string(src[m[2]:m[3]])
			used[key] = true
			zh, ok := chinese()[key]
			if !ok {
				t.Errorf("%s: %s has no Chinese", path, key)
			}
			english, _, _ := strings.Cut(string(src[m[3]:]), "\n")
			for _, v := range value.FindAllString(zh, -1) {
				if !strings.Contains(english, v) && v != "{{count}}" {
					t.Errorf("%s: %s: the Chinese has %s, which it is not given", path, key, v)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range chinese() {
		if !used[key] {
			t.Errorf("%s is not used", key)
		}
	}
}
