package pluginservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeroot"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

const (
	methodKeymapImportListInputs = pluginhost.MethodPrefix + "keymapImport/listInputs"
	methodKeymapImportReadChunk  = pluginhost.MethodPrefix + "keymapImport/readChunk"
	keymapSnapshotTTL            = 5 * time.Minute
	keymapImportTimeout          = 60 * time.Second
)

var (
	// ErrKeymapImportUnrecognized reports that the chosen folder did not match
	// any recognition probe declared by the selected provider.
	ErrKeymapImportUnrecognized = errors.New("selected folder is not recognized by this shortcut import provider")
	// ErrKeymapImportProviderUnavailable reports that the plugin backend did not
	// negotiate the requested shortcut import provider.
	ErrKeymapImportProviderUnavailable = errors.New("plugin did not negotiate this shortcut import provider")
	// ErrKeymapImportSourceChanged reports that the selected folder or one of its
	// declared files changed, vanished, or exceeded limits after capture.
	ErrKeymapImportSourceChanged = errors.New("selected shortcut import source changed")

	keymapUserConfigDir = os.UserConfigDir
)

type keymapImportKernel interface {
	PlanKeymapImportSources(ctx context.Context, manifest json.RawMessage, providerID string) (core.KeymapImportSourcePlan, error)
	DecodeKeymapImport(ctx context.Context, commandIDs []string, reply json.RawMessage) (core.KeymapImportIncoming, error)
	RequestPluginKeymapImport(ctx context.Context, request core.PluginKeymapImportRequest) (string, error)
}

// KeymapImportProvider identifies one validated shortcut import provider
// declared by an enabled plugin.
type KeymapImportProvider struct {
	PluginID    string
	Version     string
	ProviderID  string
	DisplayName string
}

// KeymapImportOutcome is the validated result of one plugin shortcut import.
// Snapshot bytes served to the plugin are immutable point-in-time captures, so
// callers must invoke Revalidate before applying the returned bindings to user
// settings in order to reject files changed, added, or removed after capture.
type KeymapImportOutcome struct {
	Path       string
	Incoming   core.KeymapImportIncoming
	Revalidate func(context.Context) error
}

type manifestKeymapImportProvider struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

func manifestKeymapImportProviders(manifest json.RawMessage) []manifestKeymapImportProvider {
	var decoded struct {
		Providers []manifestKeymapImportProvider `json:"keymapImportProviders"`
	}
	if len(manifest) == 0 || json.Unmarshal(manifest, &decoded) != nil {
		return nil
	}
	return decoded.Providers
}

func manifestKeymapImportProviderIDs(manifest json.RawMessage) []string {
	decls := manifestKeymapImportProviders(manifest)
	if len(decls) == 0 {
		return nil
	}
	ids := make([]string, 0, len(decls))
	for _, decl := range decls {
		if decl.ID != "" {
			ids = append(ids, decl.ID)
		}
	}
	return ids
}

func (b *BackendSession) hasKeymapImportProvider(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.keymapImportProviders[id]
}

type keymapSnapshotFile struct {
	id        string
	path      string
	byteCount int64
	data      []byte
	identity  os.FileInfo
	digest    [32]byte
}

type keymapPathlessError struct {
	op    string
	cause error
}

func (e *keymapPathlessError) Error() string {
	return fmt.Sprintf("shortcut import %s failed: %s", e.op, e.cause)
}

func (e *keymapPathlessError) Unwrap() error {
	return e.cause
}

func stripKeymapPathError(op string, err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, ErrKeymapImportUnrecognized) || errors.Is(err, ErrKeymapImportSourceChanged) {
		return err
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Err != nil {
		return &keymapPathlessError{op: op, cause: pathErr.Err}
	}
	return &keymapPathlessError{op: op, cause: err}
}

type keymapSnapshot struct {
	id         string
	pluginID   string
	sessionID  string
	providerID string
	root       string
	plan       core.KeymapImportSourcePlan
	files      []keymapSnapshotFile
	byID       map[string]keymapSnapshotFile
	expiresAt  time.Time
}

type keymapSnapshotStore struct {
	mu    sync.Mutex
	items map[string]*keymapSnapshot
	now   func() time.Time
}

func newKeymapSnapshotStore() *keymapSnapshotStore {
	return &keymapSnapshotStore{items: make(map[string]*keymapSnapshot), now: time.Now}
}

func (s *keymapSnapshotStore) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *keymapSnapshotStore) purgeExpiredLocked(now time.Time) {
	for id, snap := range s.items {
		if !now.Before(snap.expiresAt) {
			delete(s.items, id)
		}
	}
}

func newKeymapSnapshotID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "snap-" + hex.EncodeToString(raw[:]), nil
}

func (s *keymapSnapshotStore) register(snap *keymapSnapshot) error {
	if s == nil {
		return ErrAssembly
	}
	id, err := newKeymapSnapshotID()
	if err != nil {
		return err
	}
	snap.id = id
	now := s.currentTime()
	snap.expiresAt = now.Add(keymapSnapshotTTL)
	snap.byID = make(map[string]keymapSnapshotFile, len(snap.files))
	for _, f := range snap.files {
		snap.byID[f.id] = f
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeExpiredLocked(now)
	// Per contract, a new snapshot for the same plugin/session/provider revokes the previous one.
	for oldID, existing := range s.items {
		if existing.pluginID == snap.pluginID && existing.sessionID == snap.sessionID && existing.providerID == snap.providerID {
			delete(s.items, oldID)
		}
	}
	s.items[id] = snap
	return nil
}

func (s *keymapSnapshotStore) lookup(snapshotID, pluginID, sessionID, providerID string) (*keymapSnapshot, bool) {
	if s == nil {
		return nil, false
	}
	now := s.currentTime()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeExpiredLocked(now)
	snap, ok := s.items[snapshotID]
	if !ok || snap.pluginID != pluginID || snap.sessionID != sessionID || snap.providerID != providerID {
		return nil, false
	}
	return snap, true
}

func (s *keymapSnapshotStore) revoke(snapshotID string) {
	if s == nil || snapshotID == "" {
		return
	}
	s.mu.Lock()
	delete(s.items, snapshotID)
	s.mu.Unlock()
}

func (s *keymapSnapshotStore) revokeSession(sessionID string) {
	if s == nil || sessionID == "" {
		return
	}
	s.mu.Lock()
	for id, snap := range s.items {
		if snap.sessionID == sessionID {
			delete(s.items, id)
		}
	}
	s.mu.Unlock()
}

func (s *keymapSnapshotStore) hasSession(sessionID string) bool {
	if s == nil || sessionID == "" {
		return false
	}
	now := s.currentTime()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeExpiredLocked(now)
	for _, snap := range s.items {
		if snap.sessionID == sessionID {
			return true
		}
	}
	return false
}

// KeymapImportProviders enumerates validated shortcut import providers across
// enabled installed plugins without starting any backend.
func (s *Service) KeymapImportProviders(ctx context.Context) ([]KeymapImportProvider, error) {
	if s == nil || s.Manager == nil || s.keymapKernel == nil {
		return nil, ErrAssembly
	}
	entries, err := s.Manager.Installed()
	if err != nil {
		return nil, err
	}
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	var errs []error
	if readErr != nil {
		errs = append(errs, readErr)
	}
	var providers []KeymapImportProvider
	for _, item := range snapshot.manifests {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(append(errs, err)...)
		}
		decls := manifestKeymapImportProviders(item.manifest)
		for _, decl := range decls {
			if _, err := s.keymapKernel.PlanKeymapImportSources(ctx, item.manifest, decl.ID); err != nil {
				if ctx.Err() != nil {
					return nil, errors.Join(append(errs, ctx.Err())...)
				}
				errs = append(errs, err)
				continue
			}
			providers = append(providers, KeymapImportProvider{
				PluginID:    item.entry.Installed.ID,
				Version:     item.entry.Installed.Version,
				ProviderID:  decl.ID,
				DisplayName: decl.DisplayName,
			})
		}
	}
	sort.Slice(providers, func(i, j int) bool {
		if providers[i].DisplayName != providers[j].DisplayName {
			return providers[i].DisplayName < providers[j].DisplayName
		}
		if providers[i].PluginID != providers[j].PluginID {
			return providers[i].PluginID < providers[j].PluginID
		}
		return providers[i].ProviderID < providers[j].ProviderID
	})
	return providers, errors.Join(errs...)
}

// ImportKeymapFromProvider checks Core recognition probes on sourceDir, captures
// a bounded revocable snapshot, runs lithe/keymap/import on the provider backend,
// and validates the reply via keymap.decodeImport.
func (s *Service) ImportKeymapFromProvider(ctx context.Context, pluginID, providerID, sourceDir string, commandIDs []string) (KeymapImportOutcome, error) {
	if s == nil || s.Manager == nil || s.Host == nil || s.keymapKernel == nil {
		return KeymapImportOutcome{}, ErrAssembly
	}
	if err := ctx.Err(); err != nil {
		return KeymapImportOutcome{}, err
	}
	entries, err := s.Manager.Installed()
	if err != nil {
		return KeymapImportOutcome{}, err
	}
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	if readErr != nil && len(snapshot.manifests) == 0 {
		return KeymapImportOutcome{}, readErr
	}
	var manifest json.RawMessage
	var version string
	for _, item := range snapshot.manifests {
		if item.entry.Installed.ID == pluginID {
			manifest = item.manifest
			version = item.entry.Installed.Version
			break
		}
	}
	if len(manifest) == 0 {
		if readErr != nil {
			return KeymapImportOutcome{}, readErr
		}
		return KeymapImportOutcome{}, ErrBackendUnavailable
	}
	plan, err := s.keymapKernel.PlanKeymapImportSources(ctx, manifest, providerID)
	if err != nil {
		return KeymapImportOutcome{}, err
	}
	// Check recognition probes before launching any backend process.
	matched, err := matchKeymapRecognition(ctx, sourceDir, plan.Recognition, plan.Limits)
	if err != nil {
		return KeymapImportOutcome{}, err
	}
	if !matched {
		return KeymapImportOutcome{}, ErrKeymapImportUnrecognized
	}
	files, err := captureKeymapSnapshot(ctx, sourceDir, plan)
	if err != nil {
		return KeymapImportOutcome{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, keymapImportTimeout)
	defer cancel()
	session, err := s.Host.ensureBackend(callCtx, pluginID, version)
	if err != nil {
		return KeymapImportOutcome{}, err
	}
	if err := session.waitFor(callCtx, func() bool { return session.ready && !session.ended }); err != nil {
		return KeymapImportOutcome{}, err
	}
	if !session.hasKeymapImportProvider(providerID) {
		return KeymapImportOutcome{}, ErrKeymapImportProviderUnavailable
	}
	session.touch()
	defer session.touch()
	captured := &keymapSnapshot{
		pluginID:   pluginID,
		sessionID:  session.Session.ID,
		providerID: providerID,
		root:       sourceDir,
		plan:       plan,
		files:      files,
	}
	if err := s.keymapSnapshots.register(captured); err != nil {
		return KeymapImportOutcome{}, err
	}
	defer s.keymapSnapshots.revoke(captured.id)

	opID := fmt.Sprintf("keymap-import-%d", s.Host.nextOp.Add(1))
	completed := make(chan core.BackendEvent, 1)
	session.mu.Lock()
	if session.ended {
		session.mu.Unlock()
		return KeymapImportOutcome{}, ErrBackendUnavailable
	}
	session.waiters[opID] = completed
	session.mu.Unlock()
	defer func() {
		session.mu.Lock()
		delete(session.waiters, opID)
		session.mu.Unlock()
	}()
	if _, err := s.keymapKernel.RequestPluginKeymapImport(callCtx, core.PluginKeymapImportRequest{
		SessionID:           session.Session.ID,
		OperationID:         opID,
		ProviderID:          providerID,
		SnapshotID:          captured.id,
		TimeoutMilliseconds: int(keymapImportTimeout / time.Millisecond),
	}); err != nil {
		return KeymapImportOutcome{}, err
	}
	var event core.BackendEvent
	select {
	case event = <-completed:
	case <-callCtx.Done():
		// Revoke snapshot access before waiting up to 5s for backend cancellation.
		s.keymapSnapshots.revoke(captured.id)
		cancelCtx, cancelDone := context.WithTimeout(context.WithoutCancel(callCtx), 5*time.Second)
		defer cancelDone()
		if err := s.kernel.CancelPluginOperation(cancelCtx, session.Session.ID, opID); err != nil && s.RecordFailed != nil {
			s.RecordFailed(cancelCtx, err)
		}
		return KeymapImportOutcome{}, callCtx.Err()
	}
	value, err := decodeCompletion(event)
	if err != nil {
		return KeymapImportOutcome{}, err
	}
	var envelope struct {
		Response struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		} `json:"response"`
	}
	if err := json.Unmarshal(value, &envelope); err != nil {
		return KeymapImportOutcome{}, errors.New("shortcut import provider returned an invalid envelope")
	}
	if len(envelope.Response.Error) != 0 && string(envelope.Response.Error) != "null" {
		return KeymapImportOutcome{}, errors.New("shortcut import provider failed")
	}
	reply := envelope.Response.Result
	if len(reply) == 0 {
		reply = json.RawMessage("null")
	}
	incoming, err := s.keymapKernel.DecodeKeymapImport(callCtx, commandIDs, reply)
	if err != nil {
		return KeymapImportOutcome{}, err
	}
	expected := keymapSnapshotMetadata(files)
	revalidate := func(rctx context.Context) error {
		return revalidateKeymapSnapshot(rctx, sourceDir, plan, expected)
	}
	return KeymapImportOutcome{Path: sourceDir, Incoming: incoming, Revalidate: revalidate}, nil
}

// keymapSnapshotMetadata copies only the fields needed for revalidation so the
// returned closure does not pin captured file bytes in memory while the user
// reviews the import preview (and without mutating slices read concurrently).
func keymapSnapshotMetadata(files []keymapSnapshotFile) []keymapSnapshotFile {
	meta := make([]keymapSnapshotFile, len(files))
	for i, f := range files {
		meta[i] = keymapSnapshotFile{
			id:        f.id,
			path:      f.path,
			byteCount: f.byteCount,
			identity:  f.identity,
			digest:    f.digest,
		}
	}
	return meta
}

func (s *Service) handleKeymapImportListInputs(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	caller, ok := pluginhost.CallerFrom(ctx)
	if !ok {
		return nil, failure(pluginhost.CodePermissionDenied, "missing caller identity")
	}
	var request struct {
		SnapshotID string `json:"snapshotID"`
		ProviderID string `json:"providerID"`
	}
	decoder := json.NewDecoder(bytes.NewReader(params))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return nil, invalidParams(err)
	}
	snap, ok := s.keymapSnapshots.lookup(request.SnapshotID, caller.PluginID, caller.SessionID, request.ProviderID)
	if !ok {
		return nil, failure(pluginhost.CodePermissionDenied, "shortcut import snapshot is unavailable or expired")
	}
	type listedFile struct {
		ID        string `json:"id"`
		Path      string `json:"path"`
		ByteCount int64  `json:"byteCount"`
	}
	files := make([]listedFile, len(snap.files))
	for i, f := range snap.files {
		files[i] = listedFile{ID: f.id, Path: f.path, ByteCount: f.byteCount}
	}
	encoded, err := json.Marshal(struct {
		Files []listedFile `json:"files"`
	}{Files: files})
	if err != nil {
		return nil, failure(pluginhost.CodeHostFailure, err.Error())
	}
	return encoded, nil
}

func (s *Service) handleKeymapImportReadChunk(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	caller, ok := pluginhost.CallerFrom(ctx)
	if !ok {
		return nil, failure(pluginhost.CodePermissionDenied, "missing caller identity")
	}
	var request struct {
		SnapshotID   string `json:"snapshotID"`
		ProviderID   string `json:"providerID"`
		FileID       string `json:"fileID"`
		Offset       int64  `json:"offset"`
		MaximumBytes int64  `json:"maximumBytes"`
	}
	decoder := json.NewDecoder(bytes.NewReader(params))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return nil, invalidParams(err)
	}
	snap, ok := s.keymapSnapshots.lookup(request.SnapshotID, caller.PluginID, caller.SessionID, request.ProviderID)
	if !ok {
		return nil, failure(pluginhost.CodePermissionDenied, "shortcut import snapshot is unavailable or expired")
	}
	file, ok := snap.byID[request.FileID]
	if !ok {
		return nil, failure(CodeNotFound, "shortcut import file not found in snapshot")
	}
	if request.Offset < 0 || request.Offset > file.byteCount || request.MaximumBytes < 1 || request.MaximumBytes > int64(snap.plan.Limits.ChunkBytes) {
		return nil, failure(CodeInvalidParams, "shortcut import chunk range is out of bounds")
	}
	if err := ctx.Err(); err != nil {
		return nil, failure(pluginhost.CodeCancelled, err.Error())
	}
	end := min(int64(len(file.data)), request.Offset+request.MaximumBytes)
	encoded, err := json.Marshal(struct {
		Data string `json:"data"`
	}{Data: base64.StdEncoding.EncodeToString(file.data[request.Offset:end])})
	if err != nil {
		return nil, failure(pluginhost.CodeHostFailure, err.Error())
	}
	return encoded, nil
}

func validateSelectedKeymapRoot(root string) (os.FileInfo, error) {
	if root == "" || !filepath.IsAbs(root) {
		return nil, ErrKeymapImportUnrecognized
	}
	info, err := os.Lstat(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrKeymapImportUnrecognized
		}
		return nil, stripKeymapPathError("stat root", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, ErrKeymapImportUnrecognized
	}
	return info, nil
}

func validKeymapRelPath(rel string) ([]string, bool) {
	if rel == "" || strings.ContainsAny(rel, "\\:*?") {
		return nil, false
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return nil, false
		}
	}
	return parts, true
}

// lstatInRoot checks every relative segment under rootHandle using os.Root so
// symlinks/reparse points in intermediate directories or at the leaf are rejected
// cross-platform while symlinks above root (such as macOS /var -> /private/var)
// remain allowed.
func lstatInRoot(rootHandle *nativeroot.Root, rel string) (os.FileInfo, bool, error) {
	parts, ok := validKeymapRelPath(rel)
	if !ok {
		return nil, false, ErrKeymapImportSourceChanged
	}
	current := ""
	var info os.FileInfo
	for i, part := range parts {
		if i == 0 {
			current = part
		} else {
			current += "/" + part
		}
		var err error
		info, err = rootHandle.Lstat(current)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, false, nil
			}
			// os.Root returns an escape error if an intermediate component is a symlink/reparse point.
			if strings.Contains(err.Error(), "escapes from parent") {
				return nil, false, ErrKeymapImportSourceChanged
			}
			return nil, false, stripKeymapPathError("stat entry", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, false, ErrKeymapImportSourceChanged
		}
	}
	return info, true, nil
}

func matchKeymapRecognition(ctx context.Context, root string, probes []core.KeymapImportRecognitionProbe, limits core.KeymapImportSourceLimits) (matched bool, err error) {
	if _, err := validateSelectedKeymapRoot(root); err != nil {
		return false, err
	}
	if len(probes) > limits.Probes {
		return false, ErrKeymapImportUnrecognized
	}
	rootHandle, err := nativeroot.Open(root)
	if err != nil {
		return false, stripKeymapPathError("open root", err)
	}
	defer func() {
		if closeErr := rootHandle.Close(); closeErr != nil && err == nil {
			matched, err = false, stripKeymapPathError("close root", closeErr)
		}
	}()
	for _, probe := range probes {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		switch probe.Kind {
		case "file":
			info, exists, err := lstatInRoot(rootHandle, probe.Path)
			if err != nil {
				return false, err
			}
			if exists && info.Mode().IsRegular() {
				return true, nil
			}
		case "directory":
			info, exists, err := lstatInRoot(rootHandle, probe.Path)
			if err != nil {
				return false, err
			}
			if exists && info.IsDir() {
				return true, nil
			}
		case "root":
			if probe.Base != "userConfig" {
				continue
			}
			matched, err := matchUserConfigRootProbe(root, probe.Components)
			if err != nil {
				return false, err
			}
			if matched {
				return true, nil
			}
		}
	}
	return false, nil
}

func matchUserConfigRootProbe(selectedRoot string, components []string) (bool, error) {
	if len(components) == 0 {
		return false, nil
	}
	base, err := keymapUserConfigDir()
	if err != nil || base == "" {
		return false, nil
	}
	canonBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return false, nil
	}
	canonRoot, err := filepath.EvalSymlinks(selectedRoot)
	if err != nil {
		return false, ErrKeymapImportUnrecognized
	}
	rel, err := filepath.Rel(canonBase, canonRoot)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return false, nil
	}
	actual := strings.Split(filepath.ToSlash(rel), "/")
	if len(actual) != len(components) {
		return false, nil
	}
	for i, want := range components {
		if i == len(components)-1 && want == "*" {
			if actual[i] == "" {
				return false, nil
			}
			continue
		}
		if runtime.GOOS == "windows" {
			if !strings.EqualFold(actual[i], want) {
				return false, nil
			}
		} else if actual[i] != want {
			return false, nil
		}
	}
	return true, nil
}

func captureKeymapSnapshot(ctx context.Context, root string, plan core.KeymapImportSourcePlan) (files []keymapSnapshotFile, err error) {
	if _, err := validateSelectedKeymapRoot(root); err != nil {
		return nil, err
	}
	limits := plan.Limits
	if len(plan.Inputs) > limits.Selectors {
		return nil, ErrKeymapImportSourceChanged
	}
	rootHandle, err := nativeroot.Open(root)
	if err != nil {
		return nil, stripKeymapPathError("open root", err)
	}
	defer func() {
		if closeErr := rootHandle.Close(); closeErr != nil && err == nil {
			files, err = nil, stripKeymapPathError("close root", closeErr)
		}
	}()
	var totalBytes int64
	seen := make(map[string]bool)
	addFile := func(rel string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if seen[rel] {
			return nil
		}
		if len(files) >= limits.Files {
			return ErrKeymapImportSourceChanged
		}
		content, opened, digest, err := readVerifiedKeymapFile(ctx, rootHandle, rel, int64(limits.FileBytes))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		size := int64(len(content))
		if totalBytes+size > int64(limits.TotalBytes) {
			return ErrKeymapImportSourceChanged
		}
		totalBytes += size
		seen[rel] = true
		files = append(files, keymapSnapshotFile{
			path:      rel,
			byteCount: size,
			data:      content,
			identity:  opened,
			digest:    digest,
		})
		return nil
	}
	for _, sel := range plan.Inputs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		switch sel.Kind {
		case "file":
			if err := addFile(sel.Path); err != nil {
				return nil, err
			}
		case "directory":
			info, exists, err := lstatInRoot(rootHandle, sel.Path)
			if err != nil {
				return nil, err
			}
			if !exists {
				continue
			}
			if !info.IsDir() {
				return nil, ErrKeymapImportSourceChanged
			}
			dir, err := rootHandle.Open(sel.Path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if strings.Contains(err.Error(), "escapes from parent") {
					return nil, ErrKeymapImportSourceChanged
				}
				return nil, stripKeymapPathError("open directory", err)
			}
			entries, readErr := dir.ReadDir(limits.DirectoryEntries + 1)
			closeErr := dir.Close()
			if readErr != nil && !errors.Is(readErr, io.EOF) {
				return nil, stripKeymapPathError("read directory", readErr)
			}
			if closeErr != nil {
				return nil, stripKeymapPathError("close directory", closeErr)
			}
			if len(entries) > limits.DirectoryEntries {
				return nil, ErrKeymapImportSourceChanged
			}
			wantExt := "." + sel.Extension
			var matches []string
			for _, entry := range entries {
				name := entry.Name()
				if filepath.Ext(name) != wantExt {
					continue
				}
				if entry.Type()&os.ModeSymlink != 0 {
					return nil, ErrKeymapImportSourceChanged
				}
				if entry.IsDir() {
					continue
				}
				matches = append(matches, sel.Path+"/"+name)
			}
			if len(matches) > limits.DirectoryMatches {
				return nil, ErrKeymapImportSourceChanged
			}
			slices.Sort(matches)
			for _, match := range matches {
				if err := addFile(match); err != nil {
					return nil, err
				}
			}
		default:
			return nil, ErrKeymapImportSourceChanged
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	for i := range files {
		files[i].id = fmt.Sprintf("file-%d", i+1)
	}
	return files, nil
}

func readVerifiedKeymapFile(ctx context.Context, rootHandle *nativeroot.Root, rel string, maxBytes int64) (content []byte, opened os.FileInfo, digest [32]byte, err error) {
	if err = ctx.Err(); err != nil {
		return nil, nil, digest, err
	}
	before, exists, err := lstatInRoot(rootHandle, rel)
	if err != nil {
		return nil, nil, digest, err
	}
	if !exists {
		return nil, nil, digest, os.ErrNotExist
	}
	if !before.Mode().IsRegular() || before.Size() > maxBytes {
		return nil, nil, digest, ErrKeymapImportSourceChanged
	}
	file, err := openKeymapImportFile(rootHandle, rel)
	if err != nil {
		return nil, nil, digest, ErrKeymapImportSourceChanged
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			content, opened, digest, err = nil, nil, [32]byte{}, ErrKeymapImportSourceChanged
		}
	}()
	opened, err = file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return nil, nil, digest, ErrKeymapImportSourceChanged
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		return nil, nil, digest, ErrKeymapImportSourceChanged
	}
	after, err := file.Stat()
	if err != nil || opened.Size() != after.Size() || !opened.ModTime().Equal(after.ModTime()) {
		return nil, nil, digest, ErrKeymapImportSourceChanged
	}
	if err = ctx.Err(); err != nil {
		return nil, nil, digest, err
	}
	return data, opened, sha256.Sum256(data), nil
}

func revalidateKeymapSnapshot(ctx context.Context, root string, plan core.KeymapImportSourcePlan, expected []keymapSnapshotFile) error {
	matched, err := matchKeymapRecognition(ctx, root, plan.Recognition, plan.Limits)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return ErrKeymapImportSourceChanged
	}
	if !matched {
		return ErrKeymapImportSourceChanged
	}
	current, err := captureKeymapSnapshot(ctx, root, plan)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return ErrKeymapImportSourceChanged
	}
	if len(current) != len(expected) {
		return ErrKeymapImportSourceChanged
	}
	for i := range expected {
		if expected[i].path != current[i].path ||
			expected[i].byteCount != current[i].byteCount ||
			!os.SameFile(expected[i].identity, current[i].identity) ||
			expected[i].digest != current[i].digest {
			return ErrKeymapImportSourceChanged
		}
	}
	return nil
}
