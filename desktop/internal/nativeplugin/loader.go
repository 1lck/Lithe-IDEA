package nativeplugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// Viva can retain callback addresses. Never unload, even after a bad entry
// point. Charge the verified file length, not virtual address space or RSS:
// dependencies, zero-fill sections and page residency are OS concerns.
const (
	maxImages          = 64
	maxImageBytes      = 256 << 20
	maxMappedFileBytes = 512 << 20
	maxLoadAttempts    = 2 * maxImages // includes sticky loader failures
)

// LoaderStats contains process totals, without paths, hashes or plugin data.
// Mappings counts successful OS loads, even if entry lookup subsequently fails.
type LoaderStats struct {
	Checks, VerifiedHits, Snapshots, CleanupFailures uint64
	LoadAttempts, Mappings                           int
	MappedFileBytes                                  int64
	// Retained counts snapshots the OS keeps on disk while their image is mapped.
	Retained uint64
}

// Stats waits for any in-progress load; call off the UI thread.
func Stats() LoaderStats {
	loadGate <- struct{}{}
	defer func() { <-loadGate }()
	return totals
}

func (s LoaderStats) admits(size int64) bool {
	return s.LoadAttempts < maxLoadAttempts && s.Mappings < maxImages && size <= maxMappedFileBytes-s.MappedFileBytes
}

type module struct {
	// Keep the original handle for terminal-only symbol checks, including
	// when a tool window populated the cache before terminal admission.
	handle                        uintptr
	snapshot                      string
	open, bind, editorTitle, find uintptr
	terminalBind                  uintptr
	terminalSettingsBind          uintptr
	multi                         bool
}

type image struct {
	module module
	err    error
}

var (
	// ErrLaunch and ErrEntry classify failures without exposing loader diagnostics.
	ErrLaunch = errors.New("native library load failed")
	ErrEntry  = errors.New("missing viva_plugin_open")
	loadGate  = make(chan struct{}, 1)
	images    = make(map[string]image)
	totals    LoaderStats
	// Serialized by loadGate. Do not allocate another copy buffer on each hit.
	copyBuffer [32 << 10]byte
)

const (
	snapshotPrefix = "lithe-native-"
	// Another running client may be between writing and mapping its snapshot.
	// That takes seconds, so anything this old was left by a finished process or
	// is mapped, and the OS refuses to delete a mapped one.
	snapshotStaleAge = time.Hour
)

func load(ctx context.Context, o Options) (m module, err error) {
	name := o.Library
	if !filepath.IsAbs(o.Package) || !fs.ValidPath(name) || len(name) > 256 ||
		strings.ContainsAny(name, `\:`) || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		path.Ext(name) != libraryExt || path.Base(name) == libraryExt {
		return m, errors.New("invalid package or native library path")
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.TrimSpace(part) != part {
			return m, errors.New("invalid library path component")
		}
	}
	if len(o.SHA256) != sha256.Size*2 || strings.ToLower(o.SHA256) != o.SHA256 {
		return m, errors.New("invalid library SHA-256")
	}
	if _, err := hex.DecodeString(o.SHA256); err != nil {
		return m, fmt.Errorf("invalid library SHA-256: %w", err)
	}
	// Serialize the cache miss and staging work, including concurrent opens
	// of the same digest. Do not let queued work outlive a closed project.
	select {
	case loadGate <- struct{}{}:
		defer func() { <-loadGate }()
	case <-ctx.Done():
		return m, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return m, err
	}
	src, err := openSource(filepath.Clean(o.Package), name)
	if err != nil {
		return m, err
	}
	defer func() { err = errors.Join(err, src.Close()) }()
	info, err := src.Stat()
	if err != nil {
		return m, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxImageBytes {
		return m, errors.New("expected a non-empty regular library within the size limit")
	}
	cached, hit := images[o.SHA256]
	hash := sha256.New()
	var dst io.Writer = hash
	var snapshot *os.File
	var mapped bool
	if !hit {
		if totals.CleanupFailures != 0 {
			return m, errors.New("native snapshot cleanup failed; restart required")
		}
		if !totals.admits(info.Size()) {
			return m, errors.New("native library count or byte budget reached; restart required")
		}
		// Never reopen the package path after verification. Hash exactly the
		// bytes written into a fresh, private image with a unique loader name.
		var dir string
		dir, err = snapshotDir(snapshotRoots(), snapshotExecutable)
		if err != nil {
			return m, err
		}
		defer func() {
			if mapped && retainMappedSnapshot {
				// The image budget bounds these; a later process deletes them.
				totals.Retained++
				return
			}
			var cleanup error
			if snapshot != nil {
				cleanup = removeSnapshot(snapshot.Name())
			}
			if cleanup = errors.Join(cleanup, os.Remove(dir)); cleanup != nil {
				// Do not keep staging fresh files if the OS cannot unlink them.
				totals.CleanupFailures++
				err = errors.Join(err, fmt.Errorf("native snapshot cleanup: %w", cleanup))
				if entry, loaded := images[o.SHA256]; loaded {
					entry.err = errors.Join(entry.err, errors.New("native snapshot cleanup failed"))
					images[o.SHA256] = entry
				}
			}
		}()
		snapshot, err = os.CreateTemp(dir, o.SHA256+"-*"+libraryExt)
		if err != nil {
			return m, err
		}
		totals.Snapshots++
		dst = io.MultiWriter(snapshot, hash)
	}
	totals.Checks++
	n, err := io.CopyBuffer(dst, io.LimitReader(sourceReader{ctx, src}, info.Size()+1), copyBuffer[:])
	clear(copyBuffer[:])
	if snapshot != nil {
		err = errors.Join(err, snapshot.Close())
	}
	if err != nil {
		return m, err
	}
	if n != info.Size() || hex.EncodeToString(hash.Sum(nil)) != o.SHA256 {
		return m, errors.New("native library SHA-256 mismatch")
	}
	if err := ctx.Err(); err != nil {
		return m, err
	}
	if hit {
		totals.VerifiedHits++
		return cached.module, cached.err
	}
	// Only memoize OS loader outcomes after verifying the entire snapshot.
	// Cancellation, changed sources and transient staging errors are not hits.
	totals.LoadAttempts++
	handle, err := openLibrary(snapshot.Name())
	if err != nil {
		images[o.SHA256] = image{err: ErrLaunch}
		return m, fmt.Errorf("%w: %w", ErrLaunch, err)
	}
	mapped = true
	totals.Mappings++
	totals.MappedFileBytes += n
	m.handle, m.snapshot = handle, filepath.Base(snapshot.Name())
	m.open, err = symbol(handle, "viva_plugin_open")
	if err != nil || m.open == 0 {
		images[o.SHA256] = image{err: ErrEntry}
		return m, fmt.Errorf("%w: %v", ErrEntry, err)
	}
	// log-exempt: 预期的缺失：only an explicit v2 export opts into concurrency.
	m.bind, _ = symbol(handle, "lithe_native_bind_v2")
	m.multi = m.bind != 0
	// log-exempt: 预期的缺失：editor presentation is optional for native views.
	m.editorTitle, _ = symbol(handle, "lithe_native_editor_title")
	// log-exempt: 预期的缺失：find presentation is optional for native views.
	m.find, _ = symbol(handle, "lithe_native_find")
	if !m.multi {
		// log-exempt: 预期的缺失：a plain Viva plugin needs no backend bridge.
		m.bind, _ = symbol(handle, "lithe_native_bind_v1")
	}
	// log-exempt: 预期的缺失：only OpenTerminal requires this extension.
	m.terminalBind, _ = symbol(handle, "lithe_native_terminal_bind_v1")
	// log-exempt: 预期的缺失：only OpenTerminalSettings requires this extension.
	m.terminalSettingsBind, _ = symbol(handle, "lithe_native_terminal_settings_bind_v1")
	images[o.SHA256] = image{module: m}
	return m, nil
}

// snapshotDir creates the private staging directory in the first root whose
// filesystem lets the OS map the verified image executable. Linux systems
// sometimes mount the default temp directory noexec, where dlopen refuses the
// snapshot after its digest already verified.
func snapshotDir(roots []string, executable func(string) error) (string, error) {
	var lastErr error
	for _, root := range roots {
		abs, err := filepath.Abs(root)
		if err != nil {
			lastErr = err
			continue
		}
		if err := os.MkdirAll(abs, 0o700); err != nil {
			lastErr = err
			continue
		}
		dir, err := os.MkdirTemp(abs, snapshotPrefix+"*")
		if err != nil {
			lastErr = err
			continue
		}
		if err := executable(dir); err != nil {
			if cleanup := os.Remove(dir); cleanup != nil {
				err = errors.Join(err, cleanup)
			}
			lastErr = err
			continue
		}
		return dir, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no native snapshot directory available")
	}
	return "", lastErr
}

// SweepSnapshots deletes the snapshots finished processes had to leave behind on
// systems that keep a mapped file. Call it once at startup, off the UI thread.
// An error names what stayed, for example because another client still maps it;
// the next start tries again, and loading does not depend on it.
func SweepSnapshots() error {
	if !retainMappedSnapshot {
		return nil
	}
	return sweepSnapshots(snapshotRoots(), time.Now().Add(-snapshotStaleAge))
}

// sweepSnapshots removes only what load itself creates: a real directory holding
// nothing but one library named after its digest.
func sweepSnapshots(roots []string, before time.Time) error {
	var failures []error
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = append(failures, err)
		}
		for _, entry := range entries {
			if entry.IsDir() && strings.HasPrefix(entry.Name(), snapshotPrefix) {
				failures = append(failures, sweepSnapshot(filepath.Join(root, entry.Name()), before))
			}
		}
	}
	return errors.Join(failures...)
}

func sweepSnapshot(dir string, before time.Time) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && (!info.IsDir() || !info.ModTime().Before(before))) {
		return nil
	}
	if err != nil {
		return err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(files) > 1 || (len(files) == 1 && !isSnapshot(files[0])) {
		return nil // Not written by this loader.
	}
	for _, file := range files {
		if err := removeSnapshot(filepath.Join(dir, file.Name())); err != nil {
			return err
		}
	}
	return os.Remove(dir)
}

func isSnapshot(file os.DirEntry) bool {
	digest, _, ok := strings.Cut(file.Name(), "-")
	raw, err := hex.DecodeString(digest)
	return ok && err == nil && len(raw) == sha256.Size && file.Type().IsRegular() && path.Ext(file.Name()) == libraryExt
}

type sourceReader struct {
	ctx  context.Context
	file *os.File
}

func (r sourceReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}
