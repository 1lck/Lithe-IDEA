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
	handle                                                uintptr
	snapshot                                              string
	open, bind, editorTitle, editorDocument, find, notify uintptr
	terminalBind                                          uintptr
	terminalSettingsBind                                  uintptr
	multi                                                 bool
}

type image struct {
	module module
	err    error
}

var (
	// ErrLaunch and ErrEntry classify failures without exposing loader diagnostics.
	ErrLaunch = errors.New("native library load failed")
	ErrEntry  = errors.New("missing viva_plugin_open")
	// Mapping is told which library is about to be mapped into this process, and what it
	// returns gets the unique name of the mapped file, or "" when that failed. Both are called
	// in one goroutine, for one library at a time. The host sets it before it opens the first.
	Mapping  = func(Options) (mapped func(file string)) { return func(string) {} }
	loadGate = make(chan struct{}, 1)
	images   = make(map[string]image)
	totals   LoaderStats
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
)

func (o Options) checkLibrary() error {
	if !filepath.IsAbs(o.Package) {
		return errors.New("invalid package path")
	}
	if err := libraryPath(o.Library); err != nil {
		return err
	}
	if err := libraryDigest(o.SHA256); err != nil {
		return err
	}
	return declaredDependencies(o)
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
// staged under distinct file names. The entry gets its own generated name.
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
		if strings.EqualFold(dependency.Library, o.Library) {
			return errors.New("invalid native dependency: the entry library itself")
		}
		if _, repeated := paths[dependency.Library]; repeated {
			return errors.New("invalid native dependency: repeated path")
		}
		paths[dependency.Library] = struct{}{}
		if err := dependencyName(path.Base(dependency.Library)); err != nil {
			return err
		}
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

// librarySource keeps the package file open until verification and staging
// finish. The first file is the entry. Other files keep their import names.
type librarySource struct {
	file        *os.File
	size        int64
	declaration Dependency
}

type librarySet []librarySource

// openLibraries applies the same per-file and aggregate limits in both modes.
func (o Options) openLibraries() (librarySet, int64, error) {
	declarations := make([]Dependency, 1, len(o.Dependencies)+1)
	declarations[0] = Dependency{Library: o.Library, SHA256: o.SHA256}
	declarations = append(declarations, o.Dependencies...)
	files := make(librarySet, 0, len(declarations))
	var total int64
	for _, decl := range declarations {
		file, err := openSource(filepath.Clean(o.Package), decl.Library)
		if err != nil {
			return nil, 0, errors.Join(err, files.close())
		}
		info, err := file.Stat()
		if err == nil && (!info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxImageBytes || info.Size() > maxMappedFileBytes-total) {
			err = errors.New("expected a non-empty regular library within the size limit")
		}
		if err != nil {
			return nil, 0, errors.Join(err, file.Close(), files.close())
		}
		files = append(files, librarySource{file, info.Size(), decl})
		total += info.Size()
	}
	return files, total, nil
}

func (files librarySet) close() error {
	var err error
	for _, source := range files {
		err = errors.Join(err, source.file.Close())
	}
	return err
}

// verify hashes the exact bytes copied to dst. SectionReader lets a rejected
// cached copy be rebuilt from the original handles without reopening a path.
func (src librarySource) verify(ctx context.Context, dst io.Writer, buf []byte, entry bool) error {
	hash := sha256.New()
	from := sourceReader{ctx, io.NewSectionReader(src.file, 0, src.size+1)}
	count, err := io.CopyBuffer(io.MultiWriter(dst, hash), from, buf)
	clear(buf)
	if err != nil {
		return err
	}
	if count != src.size || hex.EncodeToString(hash.Sum(nil)) != src.declaration.SHA256 {
		if entry {
			return errors.New("native library SHA-256 mismatch")
		}
		return errors.New("native dependency SHA-256 mismatch")
	}
	return ctx.Err()
}

func (files librarySet) verify(ctx context.Context, buf []byte) error {
	for i, src := range files {
		if err := src.verify(ctx, io.Discard, buf, i == 0); err != nil {
			return err
		}
	}
	return nil
}

// A stagedLibrary owns exactly the paths created by one attempt, including
// a partially copied file on cancellation. No other files may be removed.
type stagedLibrary struct {
	dir    string
	files  []string
	marked bool
}

func (s *stagedLibrary) create(ctx context.Context, sources librarySet, buf []byte, mark bool) error {
	roots, err := snapshotRoots()
	if err != nil {
		return err
	}
	dir, err := snapshotDir(roots, snapshotExecutable)
	if err != nil {
		return err
	}
	s.dir = dir
	for i, src := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		var file *os.File
		if i == 0 {
			file, err = os.CreateTemp(dir, src.declaration.SHA256+"-*"+libraryExt)
		} else {
			name := filepath.Join(dir, path.Base(src.declaration.Library))
			file, err = os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		}
		if err != nil {
			return err
		}
		s.files = append(s.files, file.Name())
		if err = errors.Join(src.verify(ctx, file, buf, i == 0), file.Close()); err != nil {
			return err
		}
	}
	if mark {
		if err := markSnapshot(s.files[0], s.files[1:]...); err != nil {
			return err
		}
		s.marked = true
	}
	return ctx.Err()
}

func (s *stagedLibrary) remove() error {
	if s.dir == "" {
		return nil
	}
	var err error
	for _, file := range s.files {
		err = errors.Join(err, removeSnapshot(file))
	}
	if s.marked && err == nil {
		err = removeSnapshot(s.files[0] + snapshotMarker)
	}
	return errors.Join(err, os.Remove(s.dir))
}

// checkMappedNames runs only under loadGate. A mapped library can satisfy
// later imports by file name, even when a fresh directory is used.
func checkMappedNames(dependencies []Dependency) error {
	for _, dep := range dependencies {
		name := path.Base(dep.Library)
		digest, taken := dependencyNames[strings.ToLower(name)]
		if taken && digest != dep.SHA256 {
			return errors.New("another verified native library already occupies this dependency file name")
		}
		if !taken && moduleLoaded(name) {
			return errors.New("a module with this dependency file name is already loaded in this process")
		}
	}
	return nil
}

func load(ctx context.Context, o Options) (m module, err error) {
	if err := errors.Join(o.Execution.checkLoad(), o.checkLibrary()); err != nil {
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
	sources, size, err := o.openLibraries()
	if err != nil {
		return m, err
	}
	defer func() { err = errors.Join(err, sources.close()) }()
	key := imageKey(o)
	totals.Checks++
	if cached, hit := images[key]; hit {
		if err := sources.verify(ctx, copyBuffer[:]); err != nil {
			return m, err
		}
		totals.VerifiedHits++
		return cached.module, cached.err
	}
	if totals.CleanupFailures != 0 {
		return m, errors.New("native snapshot cleanup failed; restart required")
	}
	if !totals.admits(size) {
		return m, errors.New("native library count or byte budget reached; restart required")
	}
	if err := checkMappedNames(o.Dependencies); err != nil {
		return m, err
	}
	var snapshot stagedLibrary
	mapped := false
	defer func() {
		if mapped && retainMappedSnapshot {
			totals.Retained++
			return
		}
		if cleanup := snapshot.remove(); cleanup != nil {
			totals.CleanupFailures++
			err = errors.Join(err, fmt.Errorf("native snapshot cleanup: %w", cleanup))
			if entry, loaded := images[key]; loaded {
				entry.err = errors.Join(entry.err, errors.New("native snapshot cleanup failed"))
				images[key] = entry
			}
		}
	}()
	entry, err := keptSnapshot(ctx, sources, copyBuffer[:])
	if err != nil {
		return m, err
	}
	if entry == "" {
		err = snapshot.create(ctx, sources, copyBuffer[:], retainMappedSnapshot)
		totals.Snapshots += uint64(len(snapshot.files))
		if err != nil {
			return m, err
		}
		entry = snapshot.files[0]
	}
	// Reserve names only once the complete set reaches the OS loader.
	// Even a failed entry point may have left dependencies mapped.
	totals.LoadAttempts++
	for _, dep := range o.Dependencies {
		dependencyNames[strings.ToLower(path.Base(dep.Library))] = dep.SHA256
	}
	loaded := Mapping(o)
	handle, err := openLibrary(entry)
	if err != nil {
		loaded("")
		images[key] = image{err: ErrLaunch}
		return m, fmt.Errorf("%w: %w", ErrLaunch, err)
	}
	mapped = true
	totals.Mappings++
	totals.MappedFileBytes += size
	m.handle, m.snapshot = handle, filepath.Base(entry)
	loaded(m.snapshot)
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
	// log-exempt: 预期的缺失：only custom editors require it, and View reports its absence.
	m.editorDocument, _ = symbol(handle, "lithe_native_editor_document")
	// log-exempt: 预期的缺失：find presentation is optional for native views.
	m.find, _ = symbol(handle, "lithe_native_find")
	// log-exempt: 预期的缺失：backend notifications are optional for native views.
	m.notify, _ = symbol(handle, "lithe_native_notify")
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

// matchesSnapshot rejects extra files in the loader's search directory and
// reopens every image through the same no-links boundary as the package.
func (files librarySet) matchesSnapshot(ctx context.Context, name string, buf []byte) bool {
	dir := filepath.Dir(name)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !ownSnapshotDir(info) {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(files)+1 {
		return false
	}
	marker := filepath.Base(name) + snapshotMarker
	index := slices.IndexFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == marker })
	if index < 0 {
		return false
	}
	recorded, ok := snapshotRecord(dir, entries[index], entries)
	if !ok || len(recorded) != len(files) {
		return false
	}
	for i, src := range files {
		base := path.Base(src.declaration.Library)
		if i == 0 {
			base = filepath.Base(name)
		}
		if !slices.Contains(recorded, base) {
			return false
		}
		copy, err := openSource(dir, base)
		if err != nil {
			return false
		}
		src.file = copy
		info, statErr := copy.Stat()
		valid := statErr == nil && info.Mode().IsRegular() && src.verify(ctx, io.Discard, buf, i == 0) == nil
		if err := copy.Close(); err != nil || !valid {
			return false
		}
	}
	return ctx.Err() == nil
}

// keptSnapshot finds a snapshot an earlier run left that holds exactly the bytes of sources,
// which it checks first, so the package is verified on every load whether or not one is found.
// It returns "" when a new copy has to be made, always where the system examines a new file as
// fast as a known one (reuseSnapshots). A snapshot found counts as used now, which keeps it
// from being swept.
func keptSnapshot(ctx context.Context, sources librarySet, buf []byte) (string, error) {
	if !reuseSnapshots {
		return "", nil
	}
	if err := sources.verify(ctx, buf); err != nil {
		return "", err
	}
	roots, err := snapshotRoots()
	if err != nil {
		return "", err
	}
	for _, root := range roots {
		// log-exempt: 预期的缺失：读不到目录就没有可用的副本，随后新建副本时会报告真正的错误。
		dirs, _ := os.ReadDir(root)
		for _, dir := range dirs {
			suffix, ok := strings.CutPrefix(dir.Name(), snapshotPrefix)
			if !ok || !dir.IsDir() || !snapshotNumber(suffix) {
				continue
			}
			path := filepath.Join(root, dir.Name())
			// log-exempt: 预期的缺失：另一个客户端可能刚清理了这个目录。
			files, _ := os.ReadDir(path)
			for _, file := range files {
				if !isSnapshot(file) || !strings.HasPrefix(file.Name(), sources[0].declaration.SHA256) {
					continue
				}
				now := time.Now()
				name := filepath.Join(path, file.Name())
				if os.Chtimes(path, now, now) == nil && sources.matchesSnapshot(ctx, name, buf) {
					return name, nil
				}
			}
		}
	}
	return "", ctx.Err()
}

// SweepSnapshots deletes the snapshots that earlier runs left behind and that no run used for
// snapshotStaleAge: those their plugin processes loaded, and where retainMappedSnapshot is set
// also those Lithe itself mapped. Call it once at startup,
// off the UI thread. An error names what stayed, for example because another client still
// maps it; the next start tries again, and loading does not depend on it. A client that is
// still running makes a new copy when it needs one.
func SweepSnapshots() error {
	roots, err := snapshotRoots()
	if err != nil {
		return err
	}
	return sweepSnapshots(roots, time.Now().Add(-snapshotStaleAge))
}

// A directory or library name alone is not evidence of ownership. Only
// reclaim a recorded set or the prefix an interrupted sweep can leave.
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
	if errors.Is(err, fs.ErrNotExist) || (err == nil && (!info.IsDir() || !info.ModTime().Before(before) || !ownSnapshotDir(info))) {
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
	if !ok || len(files) < 2 || len(files) > len(recorded)+1 {
		return nil
	}
	// Keep the identifying image until every dependency is gone. If a
	// mapped DLL blocked a previous sweep, only an exact prefix of the
	// record may remain alongside the marker. Reject gaps and extra files.
	recorded = recorded[:len(files)-1]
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
	for _, name := range slices.Backward(recorded) {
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
		if len(names) >= maxDependencies+1 || libraryPath(line) != nil || dependencyName(line) != nil || slices.Contains(names, line) {
			return nil, false
		}
		names = append(names, line)
	}
	if len(names) == 0 || names[0] != image {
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
	file io.Reader
}

func (r sourceReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}
