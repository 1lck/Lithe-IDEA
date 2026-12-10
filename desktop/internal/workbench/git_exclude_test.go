package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestAppendInfoExcludeUsesCorePlan(t *testing.T) {
	commonDir := t.TempDir()
	file := filepath.Join(commonDir, "info", "exclude")
	client := core.NewClient()
	exclude := func(path string) {
		t.Helper()
		if err := appendInfoExclude(commonDir, func(existing []byte) (string, error) {
			return client.GitLocalExcludePlan(t.Context(), path, existing)
		}); err != nil {
			t.Fatalf("exclude %q: %v", path, err)
		}
	}
	check := func(want string) {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil || string(data) != want {
			t.Fatalf("read exclude file: %q, %v; want %q", data, err, want)
		}
	}
	exclude("build/")
	check("/build/\n")

	// Keep an older desktop rule and undecodable comment bytes intact.
	previous := "/file with space.txt\r\n# comment \xff"
	if err := os.WriteFile(file, []byte(previous), 0o644); err != nil {
		t.Fatal(err)
	}
	exclude("file with space.txt")
	check(previous)
	exclude("reports/file[1].txt")
	exclude("reports/file[1].txt")
	check(previous + "\n/reports/file\\[1\\].txt\n")
}
