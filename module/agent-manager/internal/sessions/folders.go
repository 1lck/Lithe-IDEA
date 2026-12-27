package sessions

import (
	"slices"
	"strings"
)

// FolderCategory is why the working directory of a session is no project folder, "" for one that
// is. A list folds such directories together after the projects.
type FolderCategory string

const (
	// FolderRoot is the root of a disk or a network share.
	FolderRoot FolderCategory = "root"
	// FolderTemporary is a temporary directory of the system, or below one.
	FolderTemporary FolderCategory = "temporary"
	// FolderHidden is in a folder of a home directory that starts with ".", where agents run for
	// themselves.
	FolderHidden FolderCategory = "hidden"
)

var (
	posixTemporary   = []string{"/tmp", "/var/tmp", "/var/folders", "/private/tmp", "/private/var/tmp", "/private/var/folders", "/dev/shm"}
	windowsTemporary = []string{"/windows/temp", "/temp", "/tmp"}
)

// CategoryOf tells the category of the recorded directory cwd. The rule follows the form of the
// path and never the host, as a Linux path recorded inside WSL is read on Windows. It reads no
// file system: the directory may be gone.
func CategoryOf(cwd, userHome string) FolderCategory {
	path, ok := parseFolder(cwd)
	if !ok {
		return ""
	}
	if path.rest == "" {
		return FolderRoot
	}
	if path.temporary() {
		return FolderTemporary
	}
	below, found := "", false
	if home, ok := parseFolder(userHome); ok && home.drive == path.drive && home.rest != "" {
		below, found = strings.CutPrefix(path.rest, home.rest+"/")
	}
	if !found {
		below, _ = path.belowHome()
	}
	if strings.HasPrefix(below, ".") {
		return FolderHidden
	}
	return ""
}

// folder is an absolute path in a comparable form. drive is "c:" or "//server/share" in lowercase,
// and "" for a POSIX path; rest starts with "/" and is "" at the root.
type folder struct{ drive, rest string }

func parseFolder(path string) (folder, bool) {
	// "//server/…" names a share, while a bare "//" is the POSIX root.
	unc := len(path) > 2 && strings.HasPrefix(path, "//") && path[2] != '/'
	if !strings.Contains(path, `\`) && !unc && !startsWithDrive(path) {
		return folder{rest: strings.TrimRight(path, "/")}, strings.HasPrefix(path, "/")
	}
	text := strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
	if verbatim, ok := strings.CutPrefix(text, "//?/"); ok {
		if text, ok = ordinaryForm(verbatim); !ok {
			return folder{}, false
		}
	}
	text = strings.TrimRight(text, "/")
	if startsWithDrive(text) {
		// "C:folder" is relative to the current directory of the drive.
		return folder{text[:2], text[2:]}, len(text) == 2 || text[2] == '/'
	}
	share, ok := strings.CutPrefix(text, "//")
	server, share, _ := strings.Cut(share, "/")
	if !ok || server == "" {
		return folder{}, false
	}
	name, rest, below := strings.Cut(share, "/")
	if below {
		rest = "/" + rest
	}
	return folder{"//" + server + "/" + name, rest}, true
}

func startsWithDrive(path string) bool {
	return len(path) >= 2 && path[1] == ':' && (path[0]|0x20) >= 'a' && (path[0]|0x20) <= 'z'
}

// ordinaryForm is the path an extended-length path names without its prefix, in lowercase with
// "/". A path has none when Windows would read the ordinary form as something else, such as a
// device or a name whose last dot it drops.
func ordinaryForm(verbatim string) (string, bool) {
	parts := strings.Split(verbatim, "/")
	below := parts[1:]
	rest, unc := strings.CutPrefix(verbatim, "unc/")
	if unc {
		if len(parts) < 3 || slices.Contains([]string{"", ".", ".."}, parts[1]) || slices.Contains([]string{"", ".", ".."}, parts[2]) {
			return "", false
		}
		below, verbatim = parts[3:], "//"+rest
	} else if !startsWithDrive(verbatim) || len(verbatim) < 3 || verbatim[2] != '/' {
		return "", false
	}
	return verbatim, !slices.ContainsFunc(below, func(part string) bool {
		return strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || isDeviceName(part)
	})
}

func isDeviceName(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	switch base {
	case "con", "prn", "aux", "nul", "conin$", "conout$":
		return true
	}
	number, ok := strings.CutPrefix(base, "com")
	if !ok {
		number, ok = strings.CutPrefix(base, "lpt")
	}
	return ok && slices.Contains([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³"}, number)
}

func (f folder) temporary() bool {
	under := func(path string) func(string) bool {
		return func(base string) bool { return path == base || strings.HasPrefix(path, base+"/") }
	}
	switch {
	case f.drive == "":
		return slices.ContainsFunc(posixTemporary, under(f.rest))
	case strings.HasPrefix(f.drive, "//"):
		return false
	}
	below, _ := f.belowHome()
	return slices.ContainsFunc(windowsTemporary, under(f.rest)) || under(below)("appdata/local/temp")
}

// belowHome is the part of the path below a directory that has the form of a home directory:
// /Users/<name>, /home/<name>, /root, or \Users\<name> of a drive.
func (f folder) belowHome() (string, bool) {
	if f.drive == "" {
		if below, ok := strings.CutPrefix(f.rest, "/root/"); ok {
			return below, true
		}
	}
	top, after, _ := strings.Cut(strings.TrimPrefix(f.rest, "/"), "/")
	users := f.drive == "" && (top == "Users" || top == "home") ||
		f.drive != "" && !strings.HasPrefix(f.drive, "//") && top == "users"
	name, below, ok := strings.Cut(after, "/")
	return below, users && ok && name != ""
}
