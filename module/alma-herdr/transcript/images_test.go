package transcript

import (
	"slices"
	"testing"
)

func TestImagePathsIn(t *testing.T) {
	for text, want := range map[string][]string{
		"saved to /tmp/out/a.png.":                               {"/tmp/out/a.png"},
		"`~/shots/dark.PNG`，以及（/tmp/图 一.png）":                    {"~/shots/dark.PNG"},
		"![list](/tmp/list.jpeg) and /tmp/list.jpeg":             {"/tmp/list.jpeg"},
		"见/tmp/截图.webp。":                                         {"/tmp/截图.webp"},
		`C:\Users\me\a.png and D:/b.gif`:                         {`C:\Users\me\a.png`, "D:/b.gif"},
		"https://example.com/a.png docs/assets/b.png ./c.png":    nil,
		"/tmp/a.pngx /tmp/a.png.bak /tmp/a.png_old //host/a.png": nil,
		"/tmp/a.png.zip/b.png":                                   {"/tmp/a.png.zip/b.png"},
		"no picture in /etc/hosts":                               nil,
	} {
		if got := ImagePathsIn(text); !slices.Equal(got, want) {
			t.Errorf("ImagePathsIn(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestUploadImagesIn(t *testing.T) {
	const path = "/Users/me/Library/Application Support/alma/herdr/uploads/20261225-1.png"
	paths, text := UploadImagesIn(`看这里 "` + path + `" 这个功能加了吗`)
	if !slices.Equal(paths, []string{path}) || text != "看这里  这个功能加了吗" {
		t.Errorf("got %q, %q", paths, text)
	}
	if paths, text := UploadImagesIn("the uploads folder"); paths != nil || text != "the uploads folder" {
		t.Errorf("got %q, %q", paths, text)
	}
}
