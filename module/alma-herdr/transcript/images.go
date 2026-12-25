package transcript

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// uploaded is a picture that the message box of Alma attached: the path it was
// saved at, quoted when it has a space.
var uploaded = regexp.MustCompile(`(?i)"[^"\n]*[\\/]herdr[\\/]uploads[\\/][^"\n]*\.(?:png|jpe?g|gif|webp|heic)"|[^\s"]*[\\/]herdr[\\/]uploads[\\/][^\s"]*\.(?:png|jpe?g|gif|webp|heic)`)

// UploadImagesIn finds the pictures attached to a message and gives its text
// without their paths.
func UploadImagesIn(text string) (paths []string, rest string) {
	if !strings.Contains(text, "uploads") {
		return nil, text
	}
	rest = uploaded.ReplaceAllStringFunc(text, func(path string) string {
		paths = append(paths, strings.Trim(path, `"`))
		return ""
	})
	if paths == nil {
		return nil, text
	}
	return paths, strings.TrimSpace(rest)
}

var imageExts = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic"}

// ImagePathsIn finds the paths of pictures that text mentions, each once. A path
// starts at ~/ or / (not //) or at a Windows drive, where the character before is
// not part of a word or a path; it runs to a space or a closing mark, and ends in
// the extension of a picture.
func ImagePathsIn(text string) []string {
	lower := strings.ToLower(text)
	if !strings.ContainsAny(text, `/\`) || !slices.ContainsFunc(imageExts, func(ext string) bool { return strings.Contains(lower, ext) }) {
		return nil
	}
	const stops = "`)]\"'<>，。；、！？）」》"
	word := func(r rune) bool { return r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	rs := []rune(text)
	var out []string
	for i := 0; i < len(rs); i++ {
		if i > 0 && (word(rs[i-1]) || strings.ContainsRune(`_./~\-`, rs[i-1])) {
			continue
		}
		root, drive := i, false
		if rs[i] == '~' {
			root++
		} else if rs[i] < 128 && unicode.IsLetter(rs[i]) && i+2 < len(rs) && rs[i+1] == ':' && (rs[i+2] == '\\' || rs[i+2] == '/') {
			root, drive = i+2, true
		}
		if root >= len(rs) || rs[root] != '/' && !(drive && rs[root] == '\\') || root+1 < len(rs) && (rs[root+1] == '/' || rs[root+1] == '\\') {
			continue
		}
		end := root
		for end < len(rs) && !unicode.IsSpace(rs[end]) && !strings.ContainsRune(stops, rs[end]) {
			end++
		}
		// The longest part that ends in an extension and is not cut out of a
		// longer name.
		for ; end > root+1; end-- {
			if end < len(rs) && (word(rs[end]) || rs[end] == '_' || rs[end] == '-' || rs[end] == '.' && end+1 < len(rs) && word(rs[end+1])) {
				continue
			}
			tail := strings.ToLower(string(rs[max(root+1, end-6):end]))
			if slices.ContainsFunc(imageExts, func(ext string) bool { return len(tail) > len(ext) && strings.HasSuffix(tail, ext) }) {
				break
			}
		}
		if end <= root+1 {
			continue
		}
		if path := string(rs[i:end]); !slices.Contains(out, path) {
			out = append(out, path)
		}
		i = end - 1
	}
	return out
}
