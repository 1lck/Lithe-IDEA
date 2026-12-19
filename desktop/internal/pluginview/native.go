package pluginview

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/ui"
)

// NativeHost checks a memory-only hint on the UI thread. All I/O runs on workers.
type NativeHost interface {
	NativeCandidate(pluginservice.NativeSource) bool
	ResolveNative(context.Context, pluginservice.NativeSource, pluginservice.NativeConsent) (pluginservice.NativeAdmission, error)
	RecordOperation(context.Context, core.PluginOperation)
}

type NativeOptions struct {
	Source   pluginservice.NativeSource
	Host     NativeHost
	Language i18n.Language
	Context  context.Context
	Wake     func()
	Failed   func(error)
	Go       func(func())
}

type nativeSession interface {
	View() error
	Close() error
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
	session  nativeSession
	err      error
}

// Native is a single showing of one surface. Only the UI thread owns mounted
// sessions. Background workers see the immutable options and their mailbox.
type Native struct {
	opts                    NativeOptions
	key                     string
	load                    *nativeLoad
	session                 nativeSession
	checked, failed, closed bool
	open                    func(context.Context, nativeplugin.Options) (nativeSession, error)
}

var nativeSequence atomic.Uint64

func NewNative(opts NativeOptions) *Native {
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if opts.Go == nil {
		opts.Go = func(work func()) { go work() }
	}
	return &Native{opts: opts, key: "native-consent:" + strconv.FormatUint(nativeSequence.Add(1), 10), open: func(ctx context.Context, o nativeplugin.Options) (nativeSession, error) {
		return nativeplugin.Open(ctx, o)
	}}
}

func (v *Native) authorize(mode pluginservice.NativeConsent) {
	if v.closed || v.load != nil || v.opts.Context.Err() != nil {
		return
	}
	o := v.opts
	ctx, cancel := context.WithCancel(o.Context)
	load := &nativeLoad{ctx: ctx, cancel: cancel, attempt: core.StartPluginAttempt(o.Source.PluginID, core.OperationNativeViewOpen, "")}
	v.load, v.failed = load, false
	o.Go(func() {
		if ctx.Err() != nil {
			return
		}
		admission, err := o.Host.ResolveNative(ctx, o.Source, mode)
		var session nativeSession
		if err == nil && ctx.Err() == nil {
			session, err = v.open(ctx, nativeplugin.Options{
				PluginID: o.Source.PluginID, Package: o.Source.Package, Surface: o.Source.Surface,
				Library: o.Source.View.Library, SHA256: o.Source.View.SHA256, MaxPending: o.Source.View.MaxPending, Locale: o.Language.Code(),
				Wake: o.Wake, Invoke: admission.Invoke, Failed: func(error) { o.Failed(errors.New("native view backend call failed")) },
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
			load.session, load.remember = session, admission.Remember
		}
		load.mu.Unlock()
		o.Wake()
	})
}

func (v *Native) dispose(session nativeSession) {
	if session != nil {
		if err := session.Close(); err != nil {
			v.opts.Failed(errors.New("native view close failed"))
		}
	}
}

func (v *Native) retire() {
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
		if err := v.session.View(); err != nil {
			v.opts.Failed(errors.New("native view draw failed"))
			v.failed = true
			v.retire()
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
	if errors.Is(err, pluginservice.ErrNativeConsent) {
		load.attempt.Abandon()
		v.retire()
		v.opts.Wake()
		return
	}
	stage := core.StageResolve
	switch {
	case err == nil:
		stage, err = core.StageInitialize, v.session.View()
	case errors.Is(err, nativeplugin.ErrLaunch):
		stage = core.StageLaunch
	case errors.Is(err, nativeplugin.ErrEntry):
		stage = core.StageInitialize
	}
	if err == nil && load.remember != nil {
		load.remember()
	}
	if result, ok := load.attempt.Ended(load.ctx, stage, err); ok {
		v.opts.Go(func() { v.opts.Host.RecordOperation(context.WithoutCancel(load.ctx), result) })
	}
	if err != nil {
		v.failed = true
		v.retire()
		v.opts.Wake()
	}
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
	language, source := v.opts.Language, v.opts.Source
	consent := func() {
		ui.Column().FillWidth().Gap(8).Pad(12).Children(func() {
			ui.Wrap(i18n.Shared(language, "desktop.nativeView.risk")).FillWidth().Bold().Color(p.Warning)
			ui.Wrap(i18n.Shared(language, "desktop.nativeView.plugin")).Color(p.TextSecondary)
			ui.Wrap(source.PluginID).FillWidth().Mono().Color(p.Text)
			if source.Version != "" {
				ui.Wrap(source.Version).FillWidth().Mono().Color(p.Text)
			}
			ui.Wrap(i18n.Shared(language, "desktop.nativeView.library")).Color(p.TextSecondary)
			ui.Wrap(source.View.Library).FillWidth().Mono().Color(p.Text)
			ui.Wrap(i18n.Shared(language, "desktop.nativeView.digest")).Color(p.TextSecondary)
			ui.Wrap(source.View.SHA256).FillWidth().Mono().Color(p.Text)
			if v.failed {
				ui.Wrap(i18n.Shared(language, "desktop.nativeView.failed")).FillWidth().Color(p.Error)
			}
			ui.Key(v.key)
			if ui.Button(i18n.Shared(language, "desktop.nativeView.allow")).Outline().Clicked() {
				v.authorize(pluginservice.NativeOnce)
			}
			ui.Key(v.key + ":session")
			if ui.Button(i18n.Shared(language, "desktop.nativeView.session")).Outline().Clicked() {
				v.authorize(pluginservice.NativeSession)
			}
		})
	}
	if fill {
		ui.Scroll().Scrollbars().Fill().Children(consent)
	} else {
		consent()
	}
}
