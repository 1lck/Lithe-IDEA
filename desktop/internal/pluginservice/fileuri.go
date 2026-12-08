package pluginservice

import (
	"net/url"
	"path/filepath"
	"strings"
)

// FileURILocalPath converts a parsed file:// URI into a local absolute native path for goos.
// It returns "" when target is nil, carries userinfo, is not a file URI, targets a non-local
// authority on POSIX, or does not name an absolute path for goos.
func FileURILocalPath(target *url.URL, goos string) string {
	if target == nil || target.User != nil || !strings.EqualFold(target.Scheme, "file") {
		return ""
	}
	path := target.Path
	if goos == "windows" {
		if target.Host != "" && !strings.EqualFold(target.Host, "localhost") {
			if strings.ContainsAny(target.Host, `:/\`) || !hasWindowsUNCShare(path) {
				return ""
			}
			return strings.ReplaceAll("//"+target.Host+path, "/", `\`)
		}
		if strings.HasPrefix(path, "//") {
			host, rest, ok := strings.Cut(path[2:], "/")
			if host == "" || !ok || strings.ContainsAny(host, `:/\`) || !hasWindowsUNCShare("/"+rest) {
				return ""
			}
			return strings.ReplaceAll(path, "/", `\`)
		}
		// Go's url.Parse keeps the leading slash on file:///D:/... drive URIs.
		if len(path) >= 3 && path[0] == '/' && isASCIIAlpha(path[1]) && path[2] == ':' {
			path = path[1:]
		}
		if !isWindowsDriveAbs(path) {
			return ""
		}
		return strings.ReplaceAll(path, "/", `\`)
	}
	if target.Host != "" && !strings.EqualFold(target.Host, "localhost") {
		return ""
	}
	if !strings.HasPrefix(path, "/") {
		return ""
	}
	return filepath.FromSlash(path)
}

func isASCIIAlpha(b byte) bool {
	return ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z')
}

func isWindowsDriveAbs(path string) bool {
	return len(path) >= 3 && isASCIIAlpha(path[0]) && path[1] == ':' && (path[2] == '/' || path[2] == '\\')
}

func hasWindowsUNCShare(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}
	rest := path[1:]
	if i := strings.IndexAny(rest, `/\`); i >= 0 {
		rest = rest[:i]
	}
	return rest != "" && rest != "." && rest != ".." && !strings.ContainsRune(rest, ':')
}
