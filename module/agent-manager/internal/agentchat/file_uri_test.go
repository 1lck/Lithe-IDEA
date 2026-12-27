package agentchat

import "testing"

func TestFileURI(t *testing.T) {
	for path, want := range map[string]string{
		"/":                         "file:///",
		"/work/a b/100%#1?.go":      "file:///work/a%20b/100%25%231%3F.go",
		"/work/\u9879\u76ee":        "file:///work/%E9%A1%B9%E7%9B%AE",
		"/work/./x/../y/":           "file:///work/y/",
		`/a\b"c`:                    "file:///a%5Cb%22c",
		"/..":                       "file:///",
		`C:\Users\me\..\..\..\x`:    "file:///C:/x",
		"c:/x":                      "file:///c:/x",
		`\\Server\share\x`:          "file://server/share/x",
		`\\?\C:\x`:                  "file:///C:/x",
		`\\?\UNC\Server\share\deep`: "file://server/share/deep",
		"":                          "",
		"work/x":                    "",
		`C:x`:                       "",
		`\\server`:                  "",
	} {
		got, err := fileURI(path)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("fileURI(%q) = %q, %v, want %q", path, got, err, want)
		}
	}
}
