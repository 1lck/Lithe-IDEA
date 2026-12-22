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
	DeferredSnapshots                                uint64 // Windows images moved aside since startup.
	LoadAttempts, Mappings                           int
	MappedFileBytes                                  int64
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
	open, bind, editorTitle, find uintptr
	terminalBind                  uintptr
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
			var cleanup error
			if snapshot != nil {
				cleanup = removeSnapshot(snapshot.Name(), mapped)
			}
			if cleanup = errors.Join(cleanup, os.Remove(dir)); cleanup != nil {
				// Stop staging if the image could neither be removed nor retired.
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
		dir, err := os.MkdirTemp(abs, "lithe-native-*")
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
