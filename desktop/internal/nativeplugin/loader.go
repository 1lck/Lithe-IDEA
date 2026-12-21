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
	"slices"
	"sort"
	"strconv"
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
	// Most package libraries one view may declare besides its entry library.
	maxDependencies = 32
	// Most bytes one snapshot marker may record.
	maxSnapshotRecord = 64 << 10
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
	// dependencyNames records the file name each staged dependency is mapped
	// under, with the digest this process verified for it. Serialized by
	// loadGate: an image is never unloaded, so a later declaration of the same
	// name with other bytes would silently run the first one instead.
	dependencyNames = make(map[string]string)
	// Serialized by loadGate. Do not allocate another copy buffer on each hit.
	copyBuffer [32 << 10]byte
)

const (
	snapshotPrefix = "lithe-native-"
	snapshotMarker = ".lithe-snapshot"
	// Another running client may be between writing and mapping its snapshot.
	// That takes seconds, so anything this old was left by a finished process or
	// is mapped, and the OS refuses to delete a mapped one.
	snapshotStaleAge = time.Hour
)

func (o Options) checkLibrary() error {
	name := o.Library
	if !filepath.IsAbs(o.Package) || !fs.ValidPath(name) || len(name) > 256 ||
		strings.ContainsAny(name, `\:`) || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		path.Ext(name) != libraryExt || path.Base(name) == libraryExt {
		return errors.New("invalid package or native library path")
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.TrimSpace(part) != part {
			return errors.New("invalid library path component")
		}
	}
	if len(o.SHA256) != sha256.Size*2 || strings.ToLower(o.SHA256) != o.SHA256 {
		return errors.New("invalid library SHA-256")
	}
	if _, err := hex.DecodeString(o.SHA256); err != nil {
		return fmt.Errorf("invalid library SHA-256: %w", err)
	}
	return nil
}

func (o Options) openLibrary() (*os.File, int64, error) {
	src, err := openSource(filepath.Clean(o.Package), o.Library)
	if err != nil {
		return nil, 0, err
	}
	info, err := src.Stat()
	if err == nil && (!info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxImageBytes) {
		err = errors.New("expected a non-empty regular library within the size limit")
	}
	if err != nil {
		return nil, 0, errors.Join(err, src.Close())
	}
	return src, info.Size(), nil
}

// libraryPath checks one package-relative library path: portable components,
// the platform's library suffix and no spelling the OS could read as another
// file.
func libraryPath(name string) error {
	if !fs.ValidPath(name) || len(name) > 256 ||
		strings.ContainsAny(name, `\:`) || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		path.Ext(name) != libraryExt || path.Base(name) == libraryExt {
		return errors.New("invalid package or native library path")
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.TrimSpace(part) != part {
			return errors.New("invalid library path component")
		}
	}
	return nil
}

// libraryDigest checks one declared SHA-256: exactly 64 lowercase hexadecimal
// digits.
func libraryDigest(digest string) error {
	if len(digest) != sha256.Size*2 || strings.ToLower(digest) != digest {
		return errors.New("invalid library SHA-256")
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return fmt.Errorf("invalid library SHA-256: %w", err)
	}
	return nil
}

// declaredDependencies checks the declarations themselves. Dependencies are
// staged side by side under their own file names, so they stay distinct from
// each other and from the entry library on every platform.
func declaredDependencies(o Options) error {
	if len(o.Dependencies) > maxDependencies {
		return errors.New("too many native dependencies")
	}
	paths := make(map[string]struct{}, len(o.Dependencies))
	names := make(map[string]struct{}, len(o.Dependencies))
	for _, dependency := range o.Dependencies {
		if err := libraryPath(dependency.Library); err != nil {
			return fmt.Errorf("invalid native dependency: %w", err)
		}
		if err := libraryDigest(dependency.SHA256); err != nil {
			return fmt.Errorf("invalid native dependency: %w", err)
		}
		if dependency.Library == o.Library {
			return errors.New("invalid native dependency: the entry library itself")
		}
		if _, repeated := paths[dependency.Library]; repeated {
			return errors.New("invalid native dependency: repeated path")
		}
		paths[dependency.Library] = struct{}{}
		file := strings.ToLower(path.Base(dependency.Library))
		if _, repeated := names[file]; repeated {
			return errors.New("invalid native dependency: repeated file name")
		}
		names[file] = struct{}{}
	}
	return nil
}

// imageKey identifies one verified set of bytes: the entry library together
// with the dependencies it is loaded with, so a changed dependency never reuses
// an image that was mapped with other files.
func imageKey(o Options) string {
	if len(o.Dependencies) == 0 {
		return o.SHA256
	}
	// The entry keeps its own identity: sorting it together with the dependencies
	// would give A-with-B and B-with-A the same key. Only the dependency order is
	// irrelevant, so sort the dependencies alone.
	deps := make([]string, 0, len(o.Dependencies))
	for _, dependency := range o.Dependencies {
		deps = append(deps, dependency.Library+"@"+dependency.SHA256)
	}
	sort.Strings(deps)
	sum := sha256.Sum256([]byte(o.Library + "@" + o.SHA256 + "\n" + strings.Join(deps, "\n")))
	return hex.EncodeToString(sum[:])
}

// dependencySource is one opened dependency, still pinned to the file its
// digest was declared for.
type dependencySource struct {
	file       *os.File
	info       os.FileInfo
	dependency Dependency
}

// openDependencies opens every declared dependency from the package without
// following links, and reports the bytes they add to the mapped total.
func openDependencies(root string, dependencies []Dependency) ([]dependencySource, int64, error) {
	sources := make([]dependencySource, 0, len(dependencies))
	var total int64
	for _, dependency := range dependencies {
		file, err := openSource(root, dependency.Library)
		if err != nil {
			return nil, 0, errors.Join(err, closeDependencies(sources))
		}
		info, err := file.Stat()
		if err != nil {
			return nil, 0, errors.Join(err, file.Close(), closeDependencies(sources))
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxImageBytes {
			return nil, 0, errors.Join(
				errors.New("expected a non-empty regular dependency library within the size limit"),
				file.Close(), closeDependencies(sources))
		}
		sources = append(sources, dependencySource{file: file, info: info, dependency: dependency})
		total += info.Size()
	}
	return sources, total, nil
}

// closeDependencies closes every opened dependency and reports the failures.
func closeDependencies(sources []dependencySource) error {
	var err error
	for _, source := range sources {
		err = errors.Join(err, source.file.Close())
	}
	return err
}

// stageDependency verifies one opened dependency and, when dir is not empty,
// writes the verified bytes beside the entry image under the file name the
// entry library imports. It never reopens the package path after verification:
// the digest covers exactly the bytes written.
func stageDependency(ctx context.Context, source dependencySource, dir string, staged *[]string, pending map[string]string) (int64, error) {
	name := path.Base(source.dependency.Library)
	var target string
	if dir != "" {
		if err := dependencyName(name); err != nil {
			return 0, err
		}
		// An image stays mapped for the process lifetime, and the OS resolves
		// an import by name before it looks at the staged directory. Refuse a
		// name another verified library already owns, or one a module of some
		// other origin is already mapped under.
		key := strings.ToLower(name)
		if digest, taken := dependencyNames[key]; taken && digest != source.dependency.SHA256 {
			return 0, errors.New("another verified native library already occupies this dependency file name")
		}
		if _, taken := dependencyNames[key]; !taken && moduleLoaded(name) {
			return 0, errors.New("a module with this dependency file name is already loaded in this process")
		}
		target = filepath.Join(dir, name)
	}
	hash := sha256.New()
	var dst io.Writer = hash
	var snapshot *os.File
	if target != "" {
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return 0, err
		}
		snapshot = file
		totals.Snapshots++
		// Record the file before it is verified, so a failed verification still
		// leaves nothing behind in the private directory.
		*staged = append(*staged, target)
		dst = io.MultiWriter(snapshot, hash)
	}
	n, err := io.CopyBuffer(dst, io.LimitReader(sourceReader{ctx, source.file}, source.info.Size()+1), copyBuffer[:])
	clear(copyBuffer[:])
	if snapshot != nil {
		err = errors.Join(err, snapshot.Close())
	}
	if err != nil {
		return 0, err
	}
	if n != source.info.Size() || hex.EncodeToString(hash.Sum(nil)) != source.dependency.SHA256 {
		return 0, errors.New("native dependency SHA-256 mismatch")
	}
	if target != "" {
		pending[strings.ToLower(name)] = source.dependency.SHA256
	}
	return n, nil
}

func load(ctx context.Context, o Options) (m module, err error) {
	if err := errors.Join(o.Execution.checkLoad(), o.checkLibrary()); err != nil {
		return m, err
	}
	if err := declaredDependencies(o); err != nil {
		return m, err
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
	src, size, err := o.openLibrary()
	if err != nil {
		return m, err
	}
	defer func() { err = errors.Join(err, src.Close()) }()
	sources, dependencyBytes, err := openDependencies(filepath.Clean(o.Package), o.Dependencies)
	if err != nil {
		return m, err
	}
	defer func() { err = errors.Join(err, closeDependencies(sources)) }()
	key := imageKey(o)
	cached, hit := images[key]
	hash := sha256.New()
	var dst io.Writer = hash
	var snapshot *os.File
	var dir string
	var staged []string
	var mapped, marked bool
	// pending holds dependency names staged by this load. They are committed to
	// dependencyNames only once the load reaches the OS loader, so a staging
	// failure or cancellation before openLibrary never leaves a name permanently
	// owned; a loader attempt (even a failed one) does own the names it staged.
	pending := make(map[string]string)
	if !hit {
		if totals.CleanupFailures != 0 {
			return m, errors.New("native snapshot cleanup failed; restart required")
		}
		if !totals.admits(size + dependencyBytes) {
			return m, errors.New("native library count or byte budget reached; restart required")
		}
		// Never reopen the package path after verification. Hash exactly the
		// bytes written into a fresh, private image with a unique loader name.
		roots, rootErr := snapshotRoots()
		if rootErr != nil {
			return m, rootErr
		}
		dir, err = snapshotDir(roots, snapshotExecutable)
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
				if marked && cleanup == nil {
					cleanup = removeSnapshot(snapshot.Name() + snapshotMarker)
				}
			}
			for _, dependency := range staged {
				cleanup = errors.Join(cleanup, removeSnapshot(dependency))
			}
			if cleanup = errors.Join(cleanup, os.Remove(dir)); cleanup != nil {
				// Do not keep staging fresh files if the OS cannot unlink them.
				totals.CleanupFailures++
				err = errors.Join(err, fmt.Errorf("native snapshot cleanup: %w", cleanup))
				if entry, loaded := images[key]; loaded {
					entry.err = errors.Join(entry.err, errors.New("native snapshot cleanup failed"))
					images[key] = entry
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
	n, err := io.CopyBuffer(dst, io.LimitReader(sourceReader{ctx, src}, size+1), copyBuffer[:])
	clear(copyBuffer[:])
	if snapshot != nil {
		err = errors.Join(err, snapshot.Close())
	}
	if err != nil {
		return m, err
	}
	if n != size || hex.EncodeToString(hash.Sum(nil)) != o.SHA256 {
		return m, errors.New("native library SHA-256 mismatch")
	}
	if err := ctx.Err(); err != nil {
		return m, err
	}
	// Declared dependencies are verified on every open, and staged beside the
	// entry image only when this open has to map a new image.
	var dependencyMapped int64
	for _, source := range sources {
		stagedBytes, err := stageDependency(ctx, source, dir, &staged, pending)
		if err != nil {
			return m, err
		}
		dependencyMapped += stagedBytes
	}
	if err := ctx.Err(); err != nil {
		return m, err
	}
	if hit {
		totals.VerifiedHits++
		return cached.module, cached.err
	}
	if retainMappedSnapshot {
		// Record the exact verified filename before mapping. A failed load
		// removes every recorded file; a mapped DLL keeps the record until a
		// later start.
		if err := markSnapshot(snapshot.Name(), staged...); err != nil {
			return m, err
		}
		marked = true
	}
	// Only memoize OS loader outcomes after verifying the entire snapshot.
	// Cancellation, changed sources and transient staging errors are not hits.
	totals.LoadAttempts++
	for name, digest := range pending {
		dependencyNames[name] = digest
	}
	handle, err := openLibrary(snapshot.Name())
	if err != nil {
		images[key] = image{err: ErrLaunch}
		return m, fmt.Errorf("%w: %w", ErrLaunch, err)
	}
	mapped = true
	totals.Mappings++
	totals.MappedFileBytes += n + dependencyMapped
	m.handle, m.snapshot = handle, filepath.Base(snapshot.Name())
	m.open, err = symbol(handle, "viva_plugin_open")
	if err != nil || m.open == 0 {
		images[key] = image{err: ErrEntry}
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
	images[key] = image{module: m}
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

// The marker records every file this snapshot staged, so a later start can
// reclaim the whole private directory without reading any image. Never
// truncate an existing file to make a marker.
func markSnapshot(name string, staged ...string) error {
	marker, err := os.OpenFile(name+snapshotMarker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(staged)+1)
	names = append(names, filepath.Base(name))
	for _, dependency := range staged {
		names = append(names, filepath.Base(dependency))
	}
	_, err = io.WriteString(marker, strings.Join(names, "\n")+"\n")
	err = errors.Join(err, marker.Close())
	if err != nil {
		return errors.Join(err, removeSnapshot(marker.Name()))
	}
	return nil
}

// SweepSnapshots deletes the snapshots finished processes had to leave behind on
// systems that keep a mapped file. Call it once at startup, off the UI thread.
// An error names what stayed, for example because another client still maps it;
// the next start tries again, and loading does not depend on it.
func SweepSnapshots() error {
	if !retainMappedSnapshot {
		return nil
	}
	roots, err := snapshotRoots()
	if err != nil {
		return err
	}
	return sweepSnapshots(roots, time.Now().Add(-snapshotStaleAge))
}

// A directory or library name alone is not evidence of ownership. Leave
// incomplete snapshots and unrelated files alone, even if their names match.
func sweepSnapshots(roots []string, before time.Time) error {
	var failures []error
	for _, root := range roots {
		info, err := os.Lstat(root)
		// log-exempt: 预期的缺失：没有快照缓存时无须回收，也不进入链接目录。
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
			continue
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = append(failures, err)
		}
		for _, entry := range entries {
			suffix, ok := strings.CutPrefix(entry.Name(), snapshotPrefix)
			if ok && entry.IsDir() && snapshotNumber(suffix) {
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
	var marker os.DirEntry
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), snapshotMarker) {
			continue
		}
		if marker != nil {
			// Two markers cannot both describe this directory; leave it alone.
			return nil
		}
		marker = file
	}
	if marker == nil {
		return nil
	}
	recorded, ok := snapshotRecord(dir, marker, files)
	if !ok || len(files) != len(recorded)+1 {
		return nil
	}
	byName := make(map[string]os.DirEntry, len(files))
	for _, file := range files {
		byName[file.Name()] = file
	}
	entry, ok := byName[strings.TrimSuffix(marker.Name(), snapshotMarker)]
	if !ok || !isSnapshot(entry) {
		return nil
	}
	for _, name := range recorded {
		if file, ok := byName[name]; !ok || !file.Type().IsRegular() {
			return nil
		}
	}
	// Never remove the marker first: a mapped image must remain eligible for
	// retry, and only its own record says which files belong to it.
	for _, name := range recorded {
		if err := removeSnapshot(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	if err := removeSnapshot(filepath.Join(dir, marker.Name())); err != nil {
		return err
	}
	return os.Remove(dir)
}

// snapshotRecord reads the file names one marker recorded. An empty marker is
// the record older builds wrote: the single image it sits beside.
func snapshotRecord(dir string, marker os.DirEntry, files []os.DirEntry) ([]string, bool) {
	if !marker.Type().IsRegular() {
		return nil, false
	}
	info, err := marker.Info()
	if err != nil {
		return nil, false
	}
	image := strings.TrimSuffix(marker.Name(), snapshotMarker)
	if info.Size() == 0 {
		if len(files) != 2 {
			return nil, false
		}
		return []string{image}, true
	}
	if info.Size() > maxSnapshotRecord {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(dir, marker.Name()))
	if err != nil {
		return nil, false
	}
	names := make([]string, 0, 4)
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" || line == "." || line == ".." || line != filepath.Base(line) ||
			strings.ContainsAny(line, `/\`) || strings.HasSuffix(line, snapshotMarker) {
			return nil, false
		}
		names = append(names, line)
	}
	if !slices.Contains(names, image) {
		return nil, false
	}
	return names, true
}

// MkdirTemp and CreateTemp append a decimal uint32. Prefer leaving an
// unrecognized name behind to deleting a neighbour's file or empty directory.
func snapshotNumber(s string) bool {
	n, err := strconv.ParseUint(s, 10, 32)
	return err == nil && strconv.FormatUint(n, 10) == s
}

func isSnapshot(file os.DirEntry) bool {
	stem, ext := strings.CutSuffix(file.Name(), libraryExt)
	digest, suffix, sep := strings.Cut(stem, "-")
	if !ext || !sep || !file.Type().IsRegular() || !snapshotNumber(suffix) || len(digest) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil && digest == strings.ToLower(digest)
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
