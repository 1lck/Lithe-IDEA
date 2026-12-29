package treelist

import "testing"

func TestPreviewName(t *testing.T) {
	for _, tc := range []struct {
		value string
		limit int
		file  bool
		want  string
	}{
		{"a👨‍👩‍👧‍👦中.go", 6, true, "a👨‍👩‍👧‍👦中.go"},
		{"a👨‍👩‍👧‍👦中文件.go", 6, true, "a👨‍👩‍👧‍👦….go"},
		{"👩🏽‍💻🇨🇳e\u0301后面.txt", 8, true, "👩🏽‍💻🇨🇳e\u0301….txt"},
		{".gitignore", 4, true, ".gi…"},
		{"目录名字.foo", 6, false, "目录名字.…"},
		{"abcdef.long", 4, true, "abc…"},
		{"abc.tar.gz", 7, true, "abc….gz"},
		{"abcdef", 1, true, "…"},
		{"123456789012345678901234567890.go", 30, true, "12345678901234567890123456….go"},
	} {
		if got := previewName(tc.value, tc.limit, tc.file); got != tc.want {
			t.Errorf("previewName(%q, %d, %v) = %q, want %q", tc.value, tc.limit, tc.file, got, tc.want)
		}
	}
}
