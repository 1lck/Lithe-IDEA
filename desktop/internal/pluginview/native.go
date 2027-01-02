package pluginview

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// NativeHost checks a memory-only hint on the UI thread. All I/O runs on workers.
type NativeHost interface {
	NativeCandidate(pluginservice.NativeSource) bool
	ResolveNative(context.Context, pluginservice.NativeSource, pluginservice.NativeConsent) (pluginservice.NativeAdmission, error)
	RecordOperation(context.Context, core.PluginOperation)
}

type NativeOptions struct {
	EditorTitle string
	// EditorDocument names the document of a custom editor, as JSON; empty for any other view.
	EditorDocument string
	// EditorFailed reports an unconfirmed native call before delivering its reply.
	EditorFailed func(error)
	Source       pluginservice.NativeSource
	Host         NativeHost
	Language     i18n.Language
	Context      context.Context
	Wake         func()
	Post         func(func())
	Failed       func(error)
	// Refused runs while painting, with why, after the view could not open at its first frame. The
	// owner then shows something else in its place; without it the view says why itself.
	Refused func(reason string)
	// Persisted runs on the worker after an always-trust grant was written, so the
	// host can refresh what it shows about the plugin's trust.
	Persisted func()
	// Resume runs on the worker and lifts the pause of a plugin that crashed Lithe repeatedly
	// (pluginservice.ErrNativePaused). It reports its own failures. Nil offers no button.
	Resume func() error
	Go     func(func())
}

// nativeInitializationError deliberately has no cause: the loader and the
// plugin may include private data in their errors.
type nativeInitializationError struct {
	op, message string
}

func (e nativeInitializationError) Error() string { return e.message }

// NativeFailureContext links a first-frame diagnostic to its nativeView/open
// result without changing the origin of unrelated failures.
func NativeFailureContext(ctx context.Context, err error) context.Context {
	var failure nativeInitializationError
	if errors.As(err, &failure) {
		return core.WithOrigin(ctx, core.Origin{Operation: failure.op})
	}
	return ctx
}

// nativeDependencies projects the manifest declaration the host verified into
// the loader's own list, so the loader never has to reach back into Core types.
func nativeDependencies(view core.PluginNativeView) []nativeplugin.Dependency {
	if len(view.Dependencies) == 0 {
		return nil
	}
	dependencies := make([]nativeplugin.Dependency, 0, len(view.Dependencies))
	for _, dependency := range view.Dependencies {
		dependencies = append(dependencies, nativeplugin.Dependency{Library: dependency.Library, SHA256: dependency.SHA256})
	}
	return dependencies
}

// One mailbox per consent. Retirement and publication are serialized even
// when the window disappears and will never paint to collect a late result.
type nativeLoad struct {
	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	attempt  *core.PluginAttempt
	ready    bool
	remember func()
	persist  func() error
	watch    func(func(topic string, payload []byte) bool) func()
	session  nativeplugin.OpenedView
	err      error
}

// Native is a single showing of one surface. Only the UI thread owns mounted
// sessions. Background workers see the immutable options and their mailbox.
type Native struct {
	opts                   NativeOptions
	key                    string
	load                   *nativeLoad
	session                nativeplugin.OpenedView
	unwatch                func()
	checked, closed        bool
	failed                 string // why it is not shown: the ID of the text that says so
	paused                 bool   // not opened because the plugin crashed Lithe repeatedly
	consentOpen, dismissed bool
	copied                 string
	consentScrolls         [2]consentScroll
	consentScrollHandlers  [2]ui.Handlers
	open                   func(context.Context, nativeplugin.Options) (nativeplugin.OpenedView, error)
}

var nativeSequence atomic.Uint64

func NewNative(opts NativeOptions) *Native {
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if opts.Go == nil {
		opts.Go = func(work func()) { go work() }
	}
	opts.Source.View.Dependencies = slices.Clone(opts.Source.View.Dependencies)
	v := &Native{opts: opts, key: "native-consent:" + strconv.FormatUint(nativeSequence.Add(1), 10), consentOpen: true, open: nativeplugin.OpenView}
	for i := range v.consentScrollHandlers {
		i := i
		v.consentScrollHandlers[i].Pointer = func(event gfx.PointerEvent) gfx.EventResult { return v.consentScrollPointer(i, event) }
		v.consentScrollHandlers[i].Key = func(event gfx.KeyEvent) gfx.EventResult { return v.consentScrollKey(i, event) }
	}
	return v
}

func (v *Native) authorize(mode pluginservice.NativeConsent) { v.start(mode, nil) }

// start opens the view on a worker, after first when there is one.
func (v *Native) start(mode pluginservice.NativeConsent, first func() error) {
	if v.closed || v.load != nil || v.opts.Context.Err() != nil {
		return
	}
	o := v.opts
	ctx, cancel := context.WithCancel(o.Context)
	load := &nativeLoad{ctx: ctx, cancel: cancel, attempt: core.StartPluginAttempt(o.Source.PluginID, core.OperationNativeViewOpen, "")}
	v.load, v.failed, v.paused = load, "", false
	v.consentOpen, v.dismissed, v.copied = false, false, ""
	v.resetConsentScrolls()
	o.Go(func() {
		if ctx.Err() != nil {
			return
		}
		var admission pluginservice.NativeAdmission
		var err error
		if first != nil {
			err = first()
		}
		if err == nil {
			admission, err = o.Host.ResolveNative(ctx, o.Source, mode)
		}
		var session nativeplugin.OpenedView
		if err == nil && ctx.Err() == nil {
			session, err = v.open(ctx, nativeplugin.Options{
				PluginID: o.Source.PluginID, Version: o.Source.Version, Package: o.Source.Package, Surface: o.Source.Surface, EditorTitle: o.EditorTitle, EditorDocument: o.EditorDocument,
				Library: o.Source.View.Library, SHA256: o.Source.View.SHA256, MaxPending: o.Source.View.MaxPending, Locale: o.Language.Code(),
				Dependencies: nativeDependencies(o.Source.View), EditorFailed: o.EditorFailed,
				Wake: o.Wake, Post: o.Post, Invoke: admission.Invoke, Execution: admission.Execution, Failed: func(error) { o.Failed(errors.New("native view backend call failed")) },
			})
		}
		load.mu.Lock()
		if ctx.Err() != nil {
			load.mu.Unlock()
			// Not mounted: no Viva slot or UI resources exist yet.
			if err == nil {
				v.dispose(session)
			}
			return
		}
		load.ready, load.err = true, err
		if err == nil {
			load.session, load.remember, load.persist, load.watch = session, admission.Remember, admission.Persist, admission.Watch
		}
		load.mu.Unlock()
		o.Wake()
	})
}

func (v *Native) dispose(session nativeplugin.OpenedView) {
	if session != nil {
		if err := session.Close(); err != nil {
			v.opts.Failed(errors.New("native view close failed"))
		}
	}
}

func (v *Native) retire() {
	if v.unwatch != nil {
		v.unwatch()
		v.unwatch = nil
	}
	if load := v.load; load != nil {
		load.mu.Lock()
		load.cancel()
		pending := load.session
		load.session = nil
		load.mu.Unlock()
		v.dispose(pending)
		v.load = nil
	}
	v.dispose(v.session)
	v.session = nil
}

func (v *Native) Close() {
	if v != nil && !v.closed {
		v.closed = true
		v.retire()
	}
}

// frame consumes an open result only in its own generation. The first View
// completes the open attempt; later frames don't produce operation records.
func (v *Native) frame() {
	load := v.load
	if load.ctx.Err() != nil {
		v.Close()
		return
	}
	if v.session != nil {
		if err := v.view(); err != nil {
			v.opts.Failed(drawFailure(err))
			v.failed = failureText(err)
			v.retire()
			v.consentOpen, v.dismissed, v.copied = true, false, ""
		}
		return
	}
	load.mu.Lock()
	ready, err := load.ready, load.err
	v.session, load.session = load.session, nil
	load.mu.Unlock()
	if !ready {
		ui.Text(i18n.Shared(v.opts.Language, "native.loading"))
		return
	}
	// A failed or expired attempt returns to the consent dialog, showing why it
	// stopped even if the user had dismissed the previous prompt.
	reopen := func() {
		v.consentOpen, v.dismissed, v.copied = true, false, ""
		v.resetConsentScrolls()
	}
	if errors.Is(err, pluginservice.ErrNativeConsent) {
		load.attempt.Abandon()
		reopen()
		v.retire()
		v.opts.Wake()
		return
	}
	stage := core.StageResolve
	switch {
	case err == nil:
		stage, err = core.StageInitialize, v.view()
	case errors.Is(err, nativeplugin.ErrLaunch):
		stage = core.StageLaunch
	case nativeplugin.IsInitialization(err): // in a process of its own that is over before the first frame
		stage = core.StageInitialize
	}
	if err == nil && load.remember != nil {
		load.remember()
	}
	if err == nil && load.watch != nil && v.session != nil {
		v.unwatch = load.watch(v.session.Notify)
	}
	if persist := load.persist; err == nil && persist != nil {
		v.opts.Go(func() {
			if err := persist(); err != nil {
				if v.opts.Failed != nil {
					v.opts.Failed(errors.Join(errors.New("native view trust could not be saved"), err))
				}
				return
			}
			if v.opts.Persisted != nil {
				v.opts.Persisted()
			}
		})
	}
	if result, ok := load.attempt.Ended(load.ctx, stage, err); ok {
		if result.Stage == core.StageInitialize && v.opts.Failed != nil {
			surface := "native view"
			if v.opts.EditorTitle != "" || v.opts.EditorDocument != "" {
				surface = "native editor"
			}
			v.opts.Failed(nativeInitializationError{op: result.OperationID, message: surface + ": " + nativeplugin.InitializationStep(err)})
		}
		v.opts.Go(func() { v.opts.Host.RecordOperation(context.WithoutCancel(load.ctx), result) })
	}
	if errors.Is(err, pluginservice.ErrNativePaused) {
		// Consent would not change it, so there is nothing to ask.
		v.paused = true
		v.retire()
		v.opts.Wake()
		return
	}
	if err != nil && v.opts.Refused != nil {
		v.Close()
		v.opts.Refused(failureNotice(v.opts.Language, failureText(err)))
		return
	}
	if err != nil {
		v.failed = failureText(err)
		reopen()
		v.retire()
		v.opts.Wake()
	}
}

// view draws the session. Whether its library had to start again is for the log only.
func (v *Native) view() error {
	err := v.session.View()
	if restarted, ok := errors.AsType[*nativeplugin.RestartedError](err); ok {
		if v.opts.Failed != nil {
			v.opts.Failed(restarted)
		}
		return nil
	}
	return err
}

// drawFailure is what the log may have of a view that ended: what is known about its process,
// if it had one, and nothing that the plugin wrote.
func drawFailure(err error) error {
	if process, ok := errors.AsType[*nativeplugin.ProcessError](err); ok {
		return fmt.Errorf("native view draw failed: %w", process)
	}
	if unsupported, ok := errors.AsType[*nativeplugin.UnsupportedError](err); ok {
		return fmt.Errorf("native view draw failed: %w", unsupported)
	}
	return errors.New("native view draw failed")
}

func failureText(err error) string {
	unsupported := (*nativeplugin.UnsupportedError)(nil)
	switch {
	case errors.Is(err, nativeplugin.ErrIsolated):
		return "desktop.nativeView.isolated"
	case errors.As(err, &unsupported):
		return "desktop.nativeView.unsupported"
	case errors.Is(err, nativeplugin.ErrCrashing):
		return "desktop.nativeView.crashing"
	}
	return "desktop.nativeView.failed"
}

// failureNotice is what failureText named in language, empty for anything else.
func failureNotice(language i18n.Language, failure string) string {
	switch failure {
	case "desktop.nativeView.isolated":
		return i18n.Shared(language, "desktop.nativeView.isolated")
	case "desktop.nativeView.unsupported":
		return i18n.Shared(language, "desktop.nativeView.unsupported")
	case "desktop.nativeView.crashing":
		return i18n.Shared(language, "desktop.nativeView.crashing")
	case "desktop.nativeView.failed":
		return i18n.Shared(language, "desktop.nativeView.failed")
	}
	return ""
}

// Find asks the showing view to reveal its own find field, if it has one.
func (v *Native) Find() bool {
	if v == nil || v.session == nil {
		return false
	}
	return v.session.Find()
}

// EditorInputPending checks a mounted view before replacement without starting a save.
func (v *Native) EditorInputPending() bool {
	editor, ok := v.session.(interface{ EditorInputPending() bool })
	return ok && editor.EditorInputPending()
}

// BeginEditorSave orders a document snapshot with this showing's backend calls.
func (v *Native) BeginEditorSave() (<-chan error, func()) {
	if editor, ok := v.session.(nativeplugin.EditorView); ok {
		return editor.BeginEditorSave()
	}
	return nil, nil // no library mounted (for example, the consent prompt)
}

// Draw tries reusable admission at most once per showing. Failed attempts
// never automatically retry on repaint.
func (v *Native) Draw(p Palette, fill bool) {
	if v.closed || v.opts.Context.Err() != nil {
		v.Close()
		return
	}
	if !v.checked {
		v.checked = true
		if v.opts.Host.NativeCandidate(v.opts.Source) {
			v.authorize(pluginservice.NativeCheck)
		}
	}
	if v.load != nil {
		v.frame()
		return
	}
	if v.paused {
		v.pausedView(p, fill)
		return
	}
	if v.consentOpen {
		if v.consentDialog(p) {
			v.consentOpen, v.dismissed, v.copied = false, true, ""
			v.resetConsentScrolls()
		}
	}
	if v.dismissed {
		v.dismissedView(p, fill)
	}
}
