package agentchat

import (
	"fmt"
	"strings"
)

// fileURI is the file URI of an absolute path: of a drive or a share in the syntax of Windows,
// of any other path in that of POSIX. Its dot segments are resolved.
func fileURI(path string) (string, error) {
	invalid := fmt.Errorf("no file URI: the path is not absolute")
	drive := func(path string) bool {
		return len(path) >= 2 && path[1] == ':' && (path[0]|0x20 >= 'a' && path[0]|0x20 <= 'z')
	}
	host, rest, root := "", "", 0
	if windows := strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") || drive(path); windows {
		path = strings.ReplaceAll(path, `\`, "/")
		// The verbatim forms of a drive and of a share name the same files as the plain ones.
		if long, ok := strings.CutPrefix(path, "//?/"); ok {
			if share, ok := strings.CutPrefix(long, "UNC/"); ok {
				path = "//" + share
			} else {
				path = long
			}
		}
		// The drive or the share is the root, which .. does not leave.
		root = 1
		if share, ok := strings.CutPrefix(path, "//"); ok {
			if host, rest, ok = strings.Cut(share, "/"); !ok || host == "" || rest == "" {
				return "", invalid
			}
		} else if rest = path; !drive(path) || len(path) < 3 || path[2] != '/' {
			return "", invalid
		}
	} else if strings.HasPrefix(path, "/") {
		rest = path[1:]
	} else {
		return "", invalid
	}
	var kept []string
	for _, segment := range strings.Split(rest, "/") {
		switch segment {
		case "", ".":
		case "..":
			if len(kept) > root {
				kept = kept[:len(kept)-1]
			}
		default:
			kept = append(kept, segment)
		}
	}
	var uri strings.Builder
	uri.WriteString("file://" + strings.ToLower(host))
	for _, segment := range kept {
		uri.WriteByte('/')
		for i := range len(segment) {
			if c := segment[i]; c <= ' ' || c >= 0x7f || strings.IndexByte("\\\"#%<>?^`{}", c) >= 0 {
				fmt.Fprintf(&uri, "%%%02X", c)
			} else {
				uri.WriteByte(c)
			}
		}
	}
	if len(kept) == 0 || strings.HasSuffix(rest, "/") || strings.HasSuffix(rest, "/.") || strings.HasSuffix(rest, "/..") {
		uri.WriteByte('/')
	}
	return uri.String(), nil
}
