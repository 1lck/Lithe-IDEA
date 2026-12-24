// Package buildconfig manages host-side validation, private staging, and
// conflict-checked publication for build-provider native configuration files.
// It never interprets native build-tool file formats; Core validates the
// projection and edit receipt, and the owning build provider reads and edits
// the file bytes through a host-owned staging file.
package buildconfig

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// MaxSourceBytes bounds reads of native build configuration sources and staged replacements.
const MaxSourceBytes int64 = 2 << 20

const maxSymlinkHops = 40

var (
	// ErrConflict reports that the native source or staged output changed or disagreed with its revision.
	ErrConflict = errors.New("native build configuration source changed after it was read")
	// ErrReadOnly reports an attempted edit against a read-only, installation, aliased, or protected source.
	ErrReadOnly = errors.New("native build configuration source is read-only")
	// ErrUnreadable reports a native source whose URI or path cannot be resolved safely.
	ErrUnreadable = errors.New("native build configuration source could not be read")
	// ErrCommitted reports that replacement bytes landed on disk, but post-commit refresh or verification failed.
	ErrCommitted = errors.New("native build configuration was written, but refreshing the snapshot failed")
	// ErrStale reports that the workspace, build instance, trust, or options changed since reading the snapshot.
	ErrStale = errors.New("native build configuration draft is stale")
	// ErrExplicitReadRequired reports that automatic reading stopped before invoking a project-supplied build tool.
	ErrExplicitReadRequired = errors.New("reading native build configuration requires explicit confirmation to run the workspace build tool")
)

// CapturedSource pairs a Core-validated native source with its resolved host path and editability.
type CapturedSource struct {
	Source        core.BuildConfigurationSource
	DisplayPath   string
	CanonicalPath string
	Editable      bool
	Before        *configfile.Snapshot
}

// CapturedSnapshot is the host-bound copy of a decoded BuildConfigurationSnapshot.
type CapturedSnapshot struct {
	Snapshot   core.BuildConfigurationSnapshot
	Sources    []CapturedSource
	CapturedAt time.Time
}

// Staging holds the private host-owned output file prepared for one provider edit call.
type Staging struct {
	SourceID          string
	SourceURI         string
	TargetPath        string
	CanonicalStateDir string
	OutputFile        string
	Before            configfile.Snapshot
	ProtectedRoots    []string
}

// PreparedWrite holds validated replacement bytes ready for atomic conditional publication.
type PreparedWrite struct {
	SourceID       string
	SourceURI      string
	TargetPath     string
	Revision       string
	Before         configfile.Snapshot
	Replacement    []byte
	ProtectedRoots []string
}

// FileURIPath converts a strict local file:// URI into a cleaned absolute host path.
func FileURIPath(rawURI string) (string, error) {
	if rawURI == "" || strings.ContainsRune(rawURI, 0) {
		return "", ErrUnreadable
	}
	parsed, err := url.Parse(rawURI)
	if err != nil {
		return "", fmt.Errorf("%w: invalid file URI", ErrUnreadable)
	}
	if !strings.EqualFold(parsed.Scheme, "file") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: unsupported URI", ErrUnreadable)
	}
	if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
		return "", fmt.Errorf("%w: remote file URI host", ErrUnreadable)
	}
	path := parsed.Path
	if path == "" || strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("%w: empty file URI path", ErrUnreadable)
	}
	if runtime.GOOS == "windows" {
		if len(path) >= 3 && path[0] == '/' && isASCIIAlpha(path[1]) && path[2] == ':' {
			path = path[1:]
		}
		path = filepath.FromSlash(path)
	} else {
		path = filepath.Clean(filepath.FromSlash(path))
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: file URI is not absolute", ErrUnreadable)
	}
	return filepath.Clean(path), nil
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// CanonicalPath cleans an absolute path and resolves symlinks through the nearest existing
// ancestor without creating any directories. Broken symlinks fail closed.
func CanonicalPath(path string) (string, error) {
	return canonicalPathDepth(path, 0)
}

func canonicalPathDepth(path string, depth int) (string, error) {
	if depth > maxSymlinkHops {
		return "", fmt.Errorf("%w: too many symlink hops", ErrUnreadable)
	}
	if path == "" || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: path must be absolute", ErrUnreadable)
	}
	clean := filepath.Clean(path)
	var tail []string
	current := clean
	for {
		info, err := os.Lstat(current)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				target, readErr := os.Readlink(current)
				if readErr != nil {
					return "", fmt.Errorf("%w: %w", ErrUnreadable, readErr)
				}
				if !filepath.IsAbs(target) {
					target = filepath.Join(filepath.Dir(current), target)
				}
				rebuilt := target
				for i := len(tail) - 1; i >= 0; i-- {
					rebuilt = filepath.Join(rebuilt, tail[i])
				}
				return canonicalPathDepth(rebuilt, depth+1)
			}
			resolved, evalErr := filepath.EvalSymlinks(current)
			if evalErr != nil {
				return "", fmt.Errorf("%w: %w", ErrUnreadable, evalErr)
			}
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved), nil
		}
		// log-exempt: 预期的缺失：未创建的目标文件需沿最近现存祖先解析真实路径。
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: %w", ErrUnreadable, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("%w: no existing ancestor", ErrUnreadable)
		}
		tail = append(tail, filepath.Base(current))
		current = parent
	}
}

// AllowSourcePath resolves path canonically and rejects any target equal to or inside protectedRoots.
func AllowSourcePath(path string, protectedRoots []string) (string, error) {
	canonical, err := CanonicalPath(path)
	if err != nil {
		return "", err
	}
	for _, root := range protectedRoots {
		if root == "" {
			continue
		}
		canonicalRoot, err := CanonicalPath(root)
		if err != nil {
			// If a configured protected root cannot be resolved cleanly, fail closed only if the raw cleaned path matches.
			if isPathWithin(filepath.Clean(path), filepath.Clean(root)) {
				return "", ErrReadOnly
			}
			continue
		}
		if isPathWithin(canonical, canonicalRoot) {
			return "", ErrReadOnly
		}
	}
	return canonical, nil
}

func isPathWithin(target, root string) bool {
	if runtime.GOOS == "windows" {
		target = strings.ToLower(target)
		root = strings.ToLower(root)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// Digest returns Core's revision format: "missing" or "sha256:<lowercase hex>".
func Digest(snapshot configfile.Snapshot) string {
	if !snapshot.Exists() {
		return core.BuildConfigurationRevisionMissing
	}
	sum := sha256.Sum256(snapshot.Bytes())
	return "sha256:" + hex.EncodeToString(sum[:])
}

// CaptureSnapshot binds each Core-validated source to a host path and determines whether
// it is safe to edit. Writable sources inside protected roots or aliased to another source
// through symlinks fail closed to read-only.
func CaptureSnapshot(ctx context.Context, snapshot core.BuildConfigurationSnapshot, protectedRoots []string) (CapturedSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return CapturedSnapshot{}, err
	}
	copied := make([]CapturedSource, len(snapshot.Sources))
	pathOwners := make(map[string][]int, len(snapshot.Sources))
	for i, source := range snapshot.Sources {
		displayPath, err := FileURIPath(source.URI)
		if err != nil {
			return CapturedSnapshot{}, err
		}
		entry := CapturedSource{
			Source:      source,
			DisplayPath: displayPath,
		}
		canonical, canonErr := CanonicalPath(displayPath)
		if canonErr == nil {
			entry.CanonicalPath = canonical
			key := pathKey(canonical)
			pathOwners[key] = append(pathOwners[key], i)
		}
		copied[i] = entry
	}
	aliased := make(map[int]bool)
	for _, owners := range pathOwners {
		if len(owners) <= 1 {
			continue
		}
		anyWritable := false
		for _, idx := range owners {
			if copied[idx].Source.Writable {
				anyWritable = true
				break
			}
		}
		if anyWritable {
			for _, idx := range owners {
				aliased[idx] = true
			}
		}
	}
	for i := range copied {
		entry := &copied[i]
		if !entry.Source.Writable || entry.Source.Scope == core.BuildConfigurationScopeInstallation || aliased[i] || entry.CanonicalPath == "" {
			continue
		}
		allowed, allowErr := AllowSourcePath(entry.DisplayPath, protectedRoots)
		if allowErr != nil {
			// Protected or unresolvable paths remain viewable as read-only.
			continue
		}
		baseline, captureErr := configfile.Capture(ctx, filepath.Dir(allowed), filepath.Base(allowed), MaxSourceBytes)
		if captureErr != nil {
			// log-exempt: 预期的降级：目标文件不可读或超限时保持只读展示，禁止写入。
			if errors.Is(captureErr, context.Canceled) || errors.Is(captureErr, context.DeadlineExceeded) {
				return CapturedSnapshot{}, captureErr
			}
			continue
		}
		if Digest(baseline) != entry.Source.Revision {
			return CapturedSnapshot{}, ErrConflict
		}
		entry.CanonicalPath = allowed
		entry.Editable = true
		entry.Before = &baseline
	}
	return CapturedSnapshot{
		Snapshot:   snapshot,
		Sources:    copied,
		CapturedAt: time.Now(),
	}, nil
}

func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// ValuesEqual reports whether two JSON field values represent the same normalized value.
func ValuesEqual(left, right json.RawMessage) bool {
	if len(bytes.TrimSpace(left)) == 0 {
		left = json.RawMessage("null")
	}
	if len(bytes.TrimSpace(right)) == 0 {
		right = json.RawMessage("null")
	}
	var a, b any
	if err := json.Unmarshal(left, &a); err != nil {
		return bytes.Equal(bytes.TrimSpace(left), bytes.TrimSpace(right))
	}
	if err := json.Unmarshal(right, &b); err != nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}

// Prepare re-checks editability and the on-disk revision before allocating a private empty
// staging file inside stateDir/outputs. It returns (nil, nil) when no field actually changed.
func Prepare(ctx context.Context, captured CapturedSnapshot, edits core.BuildConfigurationEdits, stateDir string, protectedRoots []string) (*Staging, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var target *CapturedSource
	for i := range captured.Sources {
		if captured.Sources[i].Source.ID == edits.SourceID {
			target = &captured.Sources[i]
			break
		}
	}
	if target == nil {
		return nil, ErrStale
	}
	if !target.Editable || !target.Source.Writable || target.Source.Scope == core.BuildConfigurationScopeInstallation {
		return nil, ErrReadOnly
	}
	if edits.Revision != target.Source.Revision {
		return nil, ErrConflict
	}
	changed := false
	for id, nextValue := range edits.Values {
		found := false
		for _, field := range target.Source.Fields {
			if field.ID != id {
				continue
			}
			found = true
			if !ValuesEqual(field.Value, nextValue) {
				changed = true
			}
			break
		}
		if !found {
			return nil, ErrStale
		}
	}
	if !changed {
		return nil, nil
	}
	displayPath, err := FileURIPath(target.Source.URI)
	if err != nil {
		return nil, err
	}
	targetPath, err := AllowSourcePath(displayPath, protectedRoots)
	if err != nil {
		return nil, err
	}
	if target.CanonicalPath != "" && pathKey(targetPath) != pathKey(target.CanonicalPath) {
		return nil, ErrConflict
	}
	before, err := configfile.Capture(ctx, filepath.Dir(targetPath), filepath.Base(targetPath), MaxSourceBytes)
	if err != nil {
		return nil, err
	}
	if Digest(before) != target.Source.Revision {
		return nil, ErrConflict
	}
	if stateDir == "" || !filepath.IsAbs(stateDir) {
		return nil, ErrUnreadable
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	canonicalStateDir, err := CanonicalPath(stateDir)
	if err != nil {
		return nil, err
	}
	outputsDir := filepath.Join(canonicalStateDir, "outputs")
	if err := os.MkdirAll(outputsDir, 0o700); err != nil {
		return nil, err
	}
	var outputFile string
	for attempt := 0; attempt < 8; attempt++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, err
		}
		candidate := filepath.Join(outputsDir, "config-"+hex.EncodeToString(random[:])+".tmp")
		if pathKey(candidate) == pathKey(targetPath) || !isPathWithin(candidate, canonicalStateDir) {
			return nil, ErrConflict
		}
		file, openErr := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(openErr, os.ErrExist) {
			continue
		}
		if openErr != nil {
			return nil, openErr
		}
		if closeErr := file.Close(); closeErr != nil {
			// log-exempt: 预期的缺失：清理新建的暂存文件失败时仅保留原关闭错误。
			_ = os.Remove(candidate)
			return nil, closeErr
		}
		outputFile = candidate
		break
	}
	if outputFile == "" {
		return nil, ErrUnreadable
	}
	rootsCopy := append([]string(nil), protectedRoots...)
	return &Staging{
		SourceID:          target.Source.ID,
		SourceURI:         target.Source.URI,
		TargetPath:        targetPath,
		CanonicalStateDir: canonicalStateDir,
		OutputFile:        outputFile,
		Before:            before,
		ProtectedRoots:    rootsCopy,
	}, nil
}

// Discard removes the host-owned staging file created by Prepare.
func Discard(staging *Staging) {
	if staging == nil || staging.OutputFile == "" {
		return
	}
	// log-exempt: 预期的缺失：暂存文件已被移除或尚未创建。
	if err := os.Remove(staging.OutputFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
}

// Complete verifies the provider's receipt against the private staging file bytes.
// It returns (nil, nil) when the provider reported no change or produced identical bytes.
func Complete(ctx context.Context, staging *Staging, receipt core.BuildConfigurationEdit) (*PreparedWrite, error) {
	if staging == nil {
		return nil, ErrConflict
	}
	if receipt.SourceID != staging.SourceID {
		return nil, ErrConflict
	}
	if !receipt.Changed {
		if receipt.Revision != Digest(staging.Before) {
			return nil, ErrConflict
		}
		return nil, nil
	}
	staged, err := configfile.Capture(ctx, filepath.Dir(staging.OutputFile), filepath.Base(staging.OutputFile), MaxSourceBytes)
	if err != nil {
		return nil, err
	}
	if !staged.Exists() || Digest(staged) != receipt.Revision {
		return nil, ErrConflict
	}
	replacement := staged.Bytes()
	if staging.Before.Exists() && bytes.Equal(replacement, staging.Before.Bytes()) {
		return nil, nil
	}
	return &PreparedWrite{
		SourceID:       staging.SourceID,
		SourceURI:      staging.SourceURI,
		TargetPath:     staging.TargetPath,
		Revision:       receipt.Revision,
		Before:         staging.Before,
		Replacement:    replacement,
		ProtectedRoots: append([]string(nil), staging.ProtectedRoots...),
	}, nil
}

// Commit re-checks source identity and protected roots before atomically publishing the
// validated replacement bytes through configfile.Snapshot.Replace.
func Commit(ctx context.Context, write *PreparedWrite, check func() error) (bool, error) {
	if write == nil {
		return false, ErrConflict
	}
	guard := func() error {
		displayPath, err := FileURIPath(write.SourceURI)
		if err != nil {
			return err
		}
		targetPath, err := AllowSourcePath(displayPath, write.ProtectedRoots)
		if err != nil {
			return err
		}
		if pathKey(targetPath) != pathKey(write.TargetPath) {
			return ErrConflict
		}
		if check != nil {
			return check()
		}
		return nil
	}
	if err := guard(); err != nil {
		return false, err
	}
	committed, err := write.Before.Replace(ctx, write.Replacement, guard)
	if errors.Is(err, configfile.ErrConflict) {
		return committed, errors.Join(ErrConflict, err)
	}
	return committed, err
}
