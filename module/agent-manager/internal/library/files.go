package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	maxLibraryFile       = 8 << 20
	maxConfigurationFile = 16 << 20
)

var errTooLarge = errors.New("the file is too large")

// digest is the SHA-256 of data in lowercase hex.
func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// readFile reads a file of at most limit bytes, nil when nothing is at path. An empty file is not nil.
func readFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(err, os.ErrInvalid)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errTooLarge
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// readRefused is the refusal for an error of readFile.
func readRefused(err error) error {
	if errors.Is(err, errTooLarge) {
		return tooLarge()
	}
	return unreadable()
}

func tooLarge() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.fileTooLarge", "A configuration file is larger than Lithe reads.")
}

func unreadable() error {
	return agents.Refuse(coreapi.CodePermissionDenied, "agentLibrary.unreadable", "A file of the agent library or an agent could not be read.")
}

func writeFailed() error {
	return agents.Refuse(coreapi.CodePermissionDenied, "agentLibrary.writeFailed", "A file of the agent library or an agent could not be written.")
}

// replaceFile replaces a file whole and keeps who may read it. A new one is only for the user.
func replaceFile(path string, data []byte) error {
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return atomicfile.Write(path, data, mode)
}

// readJSON reads one of the library's own files into value and says whether there was a readable one.
func readJSON(path string, value any) (bool, error) {
	data, err := readFile(path, maxLibraryFile)
	if err != nil || data == nil {
		return false, err
	}
	return true, json.Unmarshal(data, value)
}

func encodeJSON(value any) ([]byte, error) {
	return json.Marshal(value, jsontext.WithIndent("  "), json.Deterministic(true))
}

// writeJSON replaces one of the library's own files. Only the user may read them.
func writeJSON(path string, value any) error {
	data, err := encodeJSON(value)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}

// realFile is the file path names through links. A link that leads nowhere is refused, as replacing
// it would lose where it pointed.
func realFile(path string) (string, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return path, nil
	case err != nil:
		return "", unreadable()
	case info.Mode()&os.ModeSymlink == 0:
		return path, nil
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", agents.Refuse(coreapi.CodeEntryNotFound, "agentLibrary.brokenLink", "A configuration file is a link to nothing.")
	}
	return real, nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// leadsInto says whether the link leads into directory.
func leadsInto(link, directory string) bool {
	target, err := filepath.EvalSymlinks(link)
	directory, outer := filepath.EvalSymlinks(directory)
	if err != nil || outer != nil {
		return false
	}
	below, err := filepath.Rel(directory, target)
	return err == nil && filepath.IsLocal(below)
}

// remove removes a file or a directory the library does not need any more. One that stays may hold
// the user's configuration, so it is recorded.
func (l *Library) remove(path string) {
	l.leftBehind(os.RemoveAll(path))
}

func (l *Library) leftBehind(err error) {
	if err != nil {
		l.failed("library_cleanup", err)
	}
}

// portable says whether Windows keeps a file under this name.
func portable(name string) bool {
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || strings.ContainsAny(name, `<>:"|?*`) || hasControl(name) {
		return false
	}
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(base)
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	number, isPort := strings.CutPrefix(base, "COM")
	if !isPort {
		number, isPort = strings.CutPrefix(base, "LPT")
	}
	return !isPort || !strings.Contains("1 2 3 4 5 6 7 8 9 ¹ ² ³", number) || number == ""
}
