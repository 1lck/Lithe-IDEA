package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type recordedBuildLog struct {
	level  core.LogLevel
	event  string
	op     string
	fields map[string]any
}

type buildOptionLogRecorder struct {
	*treeRecordingLog
	mu      sync.Mutex
	records []recordedBuildLog
}

func newBuildOptionLogRecorder() *buildOptionLogRecorder {
	return &buildOptionLogRecorder{treeRecordingLog: &treeRecordingLog{}}
}

func (l *buildOptionLogRecorder) Emit(level core.LogLevel, event, op string, fields map[string]any) {
	l.treeRecordingLog.Emit(level, event, op, fields)
	copied := make(map[string]any, len(fields))
	for k, v := range fields {
		copied[k] = v
	}
	l.mu.Lock()
	l.records = append(l.records, recordedBuildLog{level: level, event: event, op: op, fields: copied})
	l.mu.Unlock()
}

func (l *buildOptionLogRecorder) matching(event, operation string) []recordedBuildLog {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []recordedBuildLog
	for _, r := range l.records {
		if r.event != event {
			continue
		}
		if operation != "" && r.fields["operation"] != operation {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (l *buildOptionLogRecorder) lastPerformedOp(action string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.records) - 1; i >= 0; i-- {
		r := l.records[i]
		if r.event == "app.action.performed" && r.fields["action"] == action {
			return r.op
		}
	}
	return ""
}

type controllableBuildPrefsStore struct {
	inner   *store.Store
	mu      sync.Mutex
	loadErr error
	saveErr error
}

func (s *controllableBuildPrefsStore) Dir() string {
	return s.inner.Dir()
}

func (s *controllableBuildPrefsStore) Path(name string) string {
	return s.inner.Path(name)
}

func (s *controllableBuildPrefsStore) Load(name string, value any) (bool, error) {
	s.mu.Lock()
	err := s.loadErr
	s.mu.Unlock()
	if name == buildprefs.LocalFile && err != nil {
		return false, err
	}
	return s.inner.Load(name, value)
}

func (s *controllableBuildPrefsStore) Save(name string, value any) error {
	s.mu.Lock()
	err := s.saveErr
	s.mu.Unlock()
	if name == buildprefs.LocalFile && err != nil {
		return err
	}
	return s.inner.Save(name, value)
}

func (s *controllableBuildPrefsStore) setErrors(loadErr, saveErr error) {
	s.mu.Lock()
	s.loadErr = loadErr
	s.saveErr = saveErr
	s.mu.Unlock()
}

type buildOptionErrorKernel struct {
	*testKernel
	mu              sync.Mutex
	resolveErr      error
	editErr         error
	editIgnoredErr  error
	planErr         error
	nextProjectPath string
}

func (k *buildOptionErrorKernel) ResolveBuildOptions(ctx context.Context, manifest json.RawMessage, buildSystemID string, req core.BuildResolveOptionsRequest) (core.BuildResolvedOptions, error) {
	k.mu.Lock()
	err := k.resolveErr
	k.mu.Unlock()
	if err != nil {
		return core.BuildResolvedOptions{}, err
	}
	return k.testKernel.ResolveBuildOptions(ctx, manifest, buildSystemID, req)
}

func (k *buildOptionErrorKernel) EditStoredBuildOption(ctx context.Context, manifest json.RawMessage, buildSystemID string, req core.BuildOptionEditRequest) (core.BuildOptionEdit, error) {
	k.mu.Lock()
	err := k.editErr
	k.mu.Unlock()
	if err != nil {
		return core.BuildOptionEdit{}, err
	}
	return k.testKernel.EditStoredBuildOption(ctx, manifest, buildSystemID, req)
}

func (k *buildOptionErrorKernel) EditBuildIgnoredPaths(ctx context.Context, req core.BuildIgnoredPathsEditRequest) (core.BuildIgnoredPathsEdit, error) {
	k.mu.Lock()
	err := k.editIgnoredErr
	k.mu.Unlock()
	if err != nil {
		return core.BuildIgnoredPathsEdit{}, err
	}
	return k.testKernel.EditBuildIgnoredPaths(ctx, req)
}

func (k *buildOptionErrorKernel) PlanBuildInvocation(ctx context.Context, manifest json.RawMessage, buildSystemID string, req core.BuildInvocationRequest) (core.BuildInvocation, error) {
	k.mu.Lock()
	err := k.planErr
	k.mu.Unlock()
	if err != nil {
		return core.BuildInvocation{}, err
	}
	return k.testKernel.PlanBuildInvocation(ctx, manifest, buildSystemID, req)
}

func (k *buildOptionErrorKernel) DetectBuildSystemsWithOptions(ctx context.Context, root string, manifests []json.RawMessage, options core.BuildDetectOptions) (core.BuildDetection, error) {
	k.mu.Lock()
	injectPath := k.nextProjectPath
	k.nextProjectPath = ""
	k.mu.Unlock()
	detection, derr := k.testKernel.DetectBuildSystemsWithOptions(ctx, root, manifests, options)
	if derr != nil || injectPath == "" {
		return detection, derr
	}
	for i := range detection.Instances {
		if len(detection.Instances[i].Model) == 0 || string(detection.Instances[i].Model) == "null" {
			continue
		}
		var model core.BuildModel
		if json.Unmarshal(detection.Instances[i].Model, &model) != nil {
			continue
		}
		model.Projects = append(model.Projects, core.BuildProject{ID: "blocked", Name: "blocked", Path: injectPath})
		if encoded, merr := json.Marshal(model); merr == nil {
			detection.Instances[i].Model = encoded
		}
	}
	return detection, nil
}

func (k *buildOptionErrorKernel) setErrors(resolveErr, editErr, editIgnoredErr, planErr error) {
	k.mu.Lock()
	k.resolveErr = resolveErr
	k.editErr = editErr
	k.editIgnoredErr = editIgnoredErr
	k.planErr = planErr
	k.mu.Unlock()
}

func (k *buildOptionErrorKernel) injectProjectPathOnce(path string) {
	k.mu.Lock()
	k.nextProjectPath = path
	k.mu.Unlock()
}

func assertLoggedWithoutPath(t *testing.T, log *buildOptionLogRecorder, event string, level core.LogLevel, operation, secret string, wantOp string, wantCount int) {
	t.Helper()
	got := log.matching(event, operation)
	if len(got) != wantCount {
		t.Fatalf("%s operation=%q count = %d, want %d (%+v)", event, operation, len(got), wantCount, got)
	}
	if wantCount == 0 {
		return
	}
	last := got[len(got)-1]
	if last.level != level {
		t.Fatalf("%s operation=%q level = %s, want %s", event, operation, last.level, level)
	}
	if wantOp != "" && last.op != wantOp {
		t.Fatalf("%s operation=%q op = %q, want %q", event, operation, last.op, wantOp)
	}
	if msg, _ := last.fields["error"].(string); secret != "" && strings.Contains(msg, secret) {
		t.Fatalf("%s operation=%q leaked secret path %q in error field %q", event, operation, secret, msg)
	}
}

func runPosted(t *testing.T, h *harness, fn func(*App)) {
	t.Helper()
	done := make(chan struct{})
	h.app.post(func(a *App) {
		defer close(done)
		fn(a)
	})
	awaitStateWithin(t, h, 8*time.Second, "posted callback executes", func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
}

func openBuildOptionLoggingHarness(t *testing.T, manifest string) (*harness, *project, *controllableBuildPrefsStore, *buildOptionErrorKernel, *buildOptionLogRecorder, string) {
	t.Helper()
	storeDir := t.TempDir()
	_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", manifest, map[string]string{
		"fixture.toml": treeOptionsFixtureTOML,
	})
	preferences := store.At(storeDir)
	prefs := &controllableBuildPrefsStore{inner: preferences}
	kernel := &buildOptionErrorKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"en-US"},
	})
	log := newBuildOptionLogRecorder()
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	h.app.buildPrefs = prefs
	h.open(root)
	p := h.app.project
	h.app.reduceChrome(core.ToggleChrome(itemBuild))
	h.awaitBuildDetection(p)
	h.settleUntil("tree and watch ready", func() bool {
		return !p.runConfigs.loading &&
			len(p.build.instances) > 0 &&
			p.build.instances[0].trees.whole != nil &&
			p.build.watchReady &&
			!p.build.markerRefreshing
	})
	h.settle()
	return h, p, prefs, kernel, log, storeDir
}

func TestBuildOptionUserFailuresLogOnceWithoutLocalPaths(t *testing.T) {
	const secretSegment = "secret-build-options-dir"
	h, p, prefs, kernel, log, storeDir := openBuildOptionLoggingHarness(t, treeOptionsToolbarManifest)
	secretPath := filepath.Join(storeDir, secretSegment, buildprefs.LocalFile)
	pathErr := &os.PathError{Op: "open", Path: secretPath, Err: syscall.EACCES}

	// 1. Tree option toggle failure during option resolution logs build_tree_option without leaking paths.
	runPosted(t, h, func(a *App) { a.notifications.list = nil })
	kernel.setErrors(pathErr, nil, nil, nil)
	runPosted(t, h, func(a *App) {
		a.performed("build.optionChoice.toggle", surfaceButton)
		a.toggleBuildTreeOptionChoice(p, 0, "profiles", "local")
	})
	h.settleChain()
	toggleOp := log.lastPerformedOp("build.optionChoice.toggle")
	assertLoggedWithoutPath(t, log, operationFailedEvent, operationFailedLevel, "build_tree_option", secretSegment, toggleOp, 1)

	// 2. Tree option toggle failure during buildprefs.UpdateLocal logs build_tree_option without leaking paths.
	runPosted(t, h, func(a *App) { a.notifications.list = nil })
	kernel.setErrors(nil, nil, nil, nil)
	prefs.setErrors(pathErr, nil)
	runPosted(t, h, func(a *App) {
		a.performed("build.optionChoice.toggle", surfaceButton)
		a.toggleBuildTreeOptionChoice(p, 0, "profiles", "local")
	})
	h.settleChain()
	toggleOp = log.lastPerformedOp("build.optionChoice.toggle")
	assertLoggedWithoutPath(t, log, operationFailedEvent, operationFailedLevel, "build_tree_option", secretSegment, toggleOp, 2)

	// 3. Toolbar option toggle failure logs build_toolbar_option without leaking paths.
	runPosted(t, h, func(a *App) { a.notifications.list = nil })
	instanceID := p.selectedBuildInstance().ID
	runPosted(t, h, func(a *App) {
		a.performed("build.toolbarOption.toggle", surfaceButton)
		a.toggleBuildToolbarOption(p, instanceID, "offline")
	})
	h.settleChain()
	toolbarOp := log.lastPerformedOp("build.toolbarOption.toggle")
	assertLoggedWithoutPath(t, log, operationFailedEvent, operationFailedLevel, "build_toolbar_option", secretSegment, toolbarOp, 1)

	// 4. Build options dialog read failure + runtime/dropped background failures sanitize paths.
	localWithDropped := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/opt/legacy"}}}}}`)
	prefs.setErrors(nil, nil)
	if err := buildprefs.WriteLocal(context.Background(), prefs, p.root, localWithDropped); err != nil {
		t.Fatal(err)
	}
	runPosted(t, h, func(a *App) { a.reloadBuildSystems(p) })
	h.awaitBuildDetection(p)
	h.settle()

	prefs.setErrors(pathErr, nil)
	kernel.setErrors(pathErr, nil, nil, pathErr)
	runPosted(t, h, func(a *App) {
		a.performed("build.options.open", surfaceButton)
		a.openBuildOptions(p, p.selectedBuildInstance())
	})
	h.settleChain()
	openOp := log.lastPerformedOp("build.options.open")
	assertLoggedWithoutPath(t, log, operationFailedEvent, operationFailedLevel, "build_options_read", secretSegment, openOp, 1)
	assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_options_resolve", secretSegment, openOp, 1)
	assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_options_dropped", secretSegment, openOp, 1)
	assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_options_runtime", secretSegment, openOp, 1)

	// 5. Reopen cleanly, then fail saveBuildOptions and clearDroppedBuildOptions.
	prefs.setErrors(nil, nil)
	kernel.setErrors(nil, nil, nil, nil)
	runPosted(t, h, func(a *App) {
		p.build.options = buildOptionsEditor{}
		a.performed("build.options.open", surfaceButton)
		a.openBuildOptions(p, p.selectedBuildInstance())
	})
	awaitStateWithin(t, h, 8*time.Second, "dialog reopened cleanly", func() bool {
		e := &p.build.options
		return e.open && !e.loading && e.runtimesLoaded && len(e.dropped) == 1
	})
	h.settle()

	prefs.setErrors(nil, pathErr)
	h.typeIgnoredPaths(p, ".*\nvendor/")
	runPosted(t, h, func(a *App) {
		a.performed("build.options.save", surfaceButton)
		a.saveBuildOptions(p)
	})
	h.settleChain()
	saveOp := log.lastPerformedOp("build.options.save")
	assertLoggedWithoutPath(t, log, operationFailedEvent, operationFailedLevel, "build_options_save", secretSegment, saveOp, 1)

	runPosted(t, h, func(a *App) {
		a.performed("build.options.clearDropped", surfaceButton)
		a.clearDroppedBuildOptions(p)
	})
	h.settleChain()
	clearOp := log.lastPerformedOp("build.options.clearDropped")
	assertLoggedWithoutPath(t, log, operationFailedEvent, operationFailedLevel, "build_options_clear_dropped", secretSegment, clearOp, 1)

	// 6. clearDroppedBuildOptions succeeds on write.
	prefs.setErrors(nil, nil)
	runPosted(t, h, func(a *App) {
		a.performed("build.options.clearDropped", surfaceButton)
		a.clearDroppedBuildOptions(p)
	})
	awaitStateWithin(t, h, 8*time.Second, "clearDroppedBuildOptions succeeds", func() bool {
		return !p.build.options.saving && !p.build.optionSaving && len(p.build.options.dropped) == 0
	})
	h.awaitBuildDetection(p)
	h.settle()

	// 7. loadBuildSystems failure (buildprefs.Read pathErr) logs build_detection without leaking paths.
	prefs.setErrors(pathErr, nil)
	runPosted(t, h, func(a *App) { a.loadBuildSystems(p) })
	h.settleChain()
	assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_detection", secretSegment, "", 1)

	// 8. loadBuildSystems diagnostic error containing *os.PathError logs build_marker_refresh without leaking paths.
	// A NUL byte in a module project path causes os.Stat to return *os.PathError{Err: syscall.EINVAL}
	// uniformly on macOS, Linux, and Windows (never matching fs.ErrNotExist).
	const diagSecret = "secret-diag-blocker"
	prefs.setErrors(nil, nil)
	// Recovering from step 7 can re-register the watch. Its catch-up detection
	// must not inherit the bad path or the read failure from the next step.
	kernel.injectProjectPathOnce(diagSecret + "\x00/sub")
	runPosted(t, h, func(a *App) { a.loadBuildSystems(p) })
	h.awaitBuildDetection(p)
	h.awaitBuildWatchIdle(p)
	assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_marker_refresh", diagSecret, "", 1)

	// 9. refreshBuildMarkers failure via finishBuildMarkerRefresh also strips local path wrappers.
	prefs.setErrors(pathErr, nil)
	runPosted(t, h, func(a *App) { a.refreshBuildMarkers(p) })
	h.settleChain()
	assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_marker_refresh", secretSegment, "", 2)
}

func TestBuildOptionClearDroppedFollowUpReadAndCancellations(t *testing.T) {
	const secretSegment = "secret-followup-read"
	h, p, prefs, kernel, log, storeDir := openBuildOptionLoggingHarness(t, treeOptionsToolbarManifest)
	secretPath := filepath.Join(storeDir, secretSegment, buildprefs.LocalFile)
	pathErr := &os.PathError{Op: "open", Path: secretPath, Err: syscall.EACCES}

	// Put a dropped option in local store and reopen dialog.
	localWithDropped := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/opt/legacy"}}}}}`)
	if err := buildprefs.WriteLocal(context.Background(), prefs, p.root, localWithDropped); err != nil {
		t.Fatal(err)
	}
	runPosted(t, h, func(a *App) { a.reloadBuildSystems(p) })
	h.awaitBuildDetection(p)
	h.settle()

	runPosted(t, h, func(a *App) { a.openBuildOptions(p, p.selectedBuildInstance()) })
	awaitStateWithin(t, h, 8*time.Second, "dialog opens with dropped option", func() bool {
		e := &p.build.options
		return e.open && !e.loading && e.runtimesLoaded && len(e.dropped) == 1
	})
	h.settle()

	hooked := &saveThenFailLoadStore{
		inner:   prefs.inner,
		loadErr: pathErr,
	}
	runPosted(t, h, func(a *App) {
		a.buildPrefs = hooked
		a.performed("build.options.clearDropped", surfaceButton)
		a.clearDroppedBuildOptions(p)
	})
	h.settleChain()
	clearOp := log.lastPerformedOp("build.options.clearDropped")
	assertLoggedWithoutPath(t, log, backgroundFailedEvent, backgroundFailedLevel, "build_options_dropped", secretSegment, clearOp, 1)

	// Reset and verify pure context.Canceled never logs failures or shows user error toasts, while DeadlineExceeded logs.
	prefs.setErrors(nil, nil)
	if err := buildprefs.WriteLocal(context.Background(), prefs, p.root, localWithDropped); err != nil {
		t.Fatal(err)
	}
	runPosted(t, h, func(a *App) {
		a.buildPrefs = prefs
		p.build.options = buildOptionsEditor{}
		a.reloadBuildSystems(p)
	})
	h.awaitBuildDetection(p)
	h.settle()
	if inst := p.selectedBuildInstance(); inst == nil || len(inst.DroppedOptions) == 0 {
		t.Fatalf("expected dropped options preserved before canceled dialog read, got %+v", inst)
	}
	runPosted(t, h, func(a *App) { a.notifications.list = nil })

	beforeOpFails := len(log.matching(operationFailedEvent, ""))
	beforeBgFails := len(log.matching(backgroundFailedEvent, ""))

	// 1. Tree option canceled (ResolveBuildOptions).
	kernel.setErrors(context.Canceled, nil, nil, nil)
	runPosted(t, h, func(a *App) {
		a.performed("build.optionChoice.toggle", surfaceButton)
		a.toggleBuildTreeOptionChoice(p, 0, "profiles", "local")
	})
	h.settleChain()

	// 2. Tree option canceled (UpdateLocal).
	kernel.setErrors(nil, nil, nil, nil)
	prefs.setErrors(context.Canceled, nil)
	runPosted(t, h, func(a *App) {
		a.performed("build.optionChoice.toggle", surfaceButton)
		a.toggleBuildTreeOptionChoice(p, 0, "profiles", "local")
	})
	h.settleChain()

	// 3. Toolbar option canceled (EditStoredBuildOption).
	prefs.setErrors(nil, nil)
	kernel.setErrors(nil, context.Canceled, nil, nil)
	instanceID := p.selectedBuildInstance().ID
	runPosted(t, h, func(a *App) {
		a.performed("build.toolbarOption.toggle", surfaceButton)
		a.toggleBuildToolbarOption(p, instanceID, "offline")
	})
	h.settleChain()

	// 4. readBuildIgnoredPaths + readBuildInstanceDetails canceled.
	prefs.setErrors(context.Canceled, nil)
	kernel.setErrors(context.Canceled, nil, nil, context.Canceled)
	runPosted(t, h, func(a *App) {
		a.performed("build.options.open", surfaceButton)
		a.openBuildOptions(p, p.selectedBuildInstance())
	})
	h.settleChain()

	// 5. saveBuildOptions canceled.
	prefs.setErrors(nil, nil)
	kernel.setErrors(nil, nil, context.Canceled, nil)
	runPosted(t, h, func(a *App) {
		p.build.options = buildOptionsEditor{}
		a.openBuildOptions(p, p.selectedBuildInstance())
	})
	h.awaitIgnoredPathsLoaded(p)
	h.typeIgnoredPaths(p, ".*\ncanceled-test/")
	runPosted(t, h, func(a *App) {
		a.performed("build.options.save", surfaceButton)
		a.saveBuildOptions(p)
	})
	h.settleChain()

	// 6. loadBuildSystems canceled.
	prefs.setErrors(context.Canceled, nil)
	runPosted(t, h, func(a *App) { a.loadBuildSystems(p) })
	h.settleChain()

	var remainingNotices int
	runPosted(t, h, func(a *App) { remainingNotices = len(a.notifications.list) })
	if remainingNotices != 0 {
		t.Fatalf("pure context.Canceled produced %d error notifications, want 0", remainingNotices)
	}
	if got := len(log.matching(operationFailedEvent, "")); got != beforeOpFails {
		t.Fatalf("pure context.Canceled logged %d operationFailed events, want 0 (%+v)", got-beforeOpFails, log.matching(operationFailedEvent, ""))
	}
	if got := len(log.matching(backgroundFailedEvent, "")); got != beforeBgFails {
		t.Fatalf("pure context.Canceled logged %d backgroundFailed events, want 0 (%+v)", got-beforeBgFails, log.matching(backgroundFailedEvent, ""))
	}

	// Verify context.DeadlineExceeded is NOT treated as cancellation and IS logged.
	prefs.setErrors(nil, nil)
	kernel.setErrors(nil, nil, context.DeadlineExceeded, nil)
	runPosted(t, h, func(a *App) {
		a.performed("build.options.save", surfaceButton)
		a.saveBuildOptions(p)
	})
	h.settleChain()
	assertLoggedWithoutPath(t, log, operationFailedEvent, operationFailedLevel, "build_options_save", "", "", 1)

	// Verify buildLogError strips context.Canceled and path wrappers from joined errors while retaining DeadlineExceeded.
	if got := buildLogError(errors.Join(pathErr, context.Canceled)); !errors.Is(got, syscall.EACCES) || errors.Is(got, context.Canceled) || strings.Contains(got.Error(), secretSegment) {
		t.Fatalf("buildLogError(pathErr+Canceled) = %v, want EACCES without secret path or Canceled", got)
	}
	if got := buildLogError(errors.Join(context.DeadlineExceeded, context.Canceled)); !errors.Is(got, context.DeadlineExceeded) || errors.Is(got, context.Canceled) {
		t.Fatalf("buildLogError(DeadlineExceeded+Canceled) = %v, want DeadlineExceeded only", got)
	}
}

type saveThenFailLoadStore struct {
	inner     *store.Store
	mu        sync.Mutex
	savedOnce bool
	loadErr   error
}

func (s *saveThenFailLoadStore) Dir() string             { return s.inner.Dir() }
func (s *saveThenFailLoadStore) Path(name string) string { return s.inner.Path(name) }
func (s *saveThenFailLoadStore) Save(name string, value any) error {
	err := s.inner.Save(name, value)
	if err == nil && name == buildprefs.LocalFile {
		s.mu.Lock()
		s.savedOnce = true
		s.mu.Unlock()
	}
	return err
}
func (s *saveThenFailLoadStore) Load(name string, value any) (bool, error) {
	s.mu.Lock()
	fail := s.savedOnce && name == buildprefs.LocalFile
	err := s.loadErr
	s.mu.Unlock()
	if fail && err != nil {
		return false, err
	}
	return s.inner.Load(name, value)
}
