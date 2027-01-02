package appearance

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
)

// Edit belongs to a single settings action. Before identifies the exact
// selections and override file that the user saw. Done runs on the owner.
type Edit struct {
	Command core.ThemeCommand
	Before  *Publication
	Done    func(bool)
}

// Publication is shared by the workbenches subscribed to a preference
// directory. A broken document keeps the last render resources for its slot.
// Diagnostics always describe the attempted reload, including on cold start.
type Publication struct {
	PreviewMode      string
	files            map[string]configfile.Revision
	plugins          []core.ThemePlugin
	syntaxOverrides  map[string]string
	readErrors       map[string]string
	Directory        string
	Saved            core.ThemeConfig
	Revision         uint64
	Catalog          core.ThemeCatalog
	Light, Dark      *Snapshot
	OverrideRevision configfile.Revision
	Failure          error
}

// Matches checks the original identities even after an atomic replacement
// with the same bytes. A preview may remain visible during an outside edit,
// but saving must not silently use a different document.
func (p *Publication) Matches(s *Sources) bool {
	if !maps.Equal(p.syntaxOverrides, s.Input.SyntaxOverrides) || p.Saved != s.Input.Config || !p.OverrideRevision.Equal(s.Overrides.Revision()) ||
		len(p.files) != len(s.files) || !reflect.DeepEqual(p.plugins, s.Input.Plugins) {
		return false
	}
	for path, revision := range p.files {
		file, ok := s.files[path]
		if !ok || !revision.Equal(file.Revision()) {
			return false
		}
	}
	return true
}

func (p *Publication) Look(dark bool) *Snapshot {
	if p == nil {
		return nil
	}
	if dark {
		return p.Dark
	}
	return p.Light
}

func compile(p *Publication, previous *Publication) error {
	for _, slot := range []*core.ThemeSlot{&p.Catalog.Light, &p.Catalog.Dark} {
		old := previous.Look(slot.Dark)
		var next *Snapshot
		switch {
		case old != nil && !slot.Valid && old.Slot.Valid && old.Slot.Requested == slot.Requested &&
			reflect.DeepEqual(p.plugins, previous.plugins):
			next = old
		case old != nil && reflect.DeepEqual(old.Slot, *slot):
			next = old
		default:
			var err error
			next, err = Compile(*slot)
			if err != nil {
				return err
			}
		}
		if slot.Dark {
			p.Dark = next
		} else {
			p.Light = next
		}
	}
	return nil
}

// Runtime owns one non-recursive directory watch and one serial worker.
// The parent preference watch reports creation/replacement of themes/ and
// overrides. Coalesced callbacks only signal, never read files or touch UI.
type Runtime struct {
	dir            string
	notify         func()
	latest         atomic.Pointer[Publication]
	wake           chan struct{}
	done           chan struct{}
	cancel         context.CancelFunc
	generation     atomic.Uint64
	reattach       atomic.Bool
	refresh        atomic.Bool
	mu             sync.Mutex
	plugins        []core.ThemePlugin
	registered     []*core.ThemePlugin
	pluginSource   func(context.Context) []core.ThemePlugin
	pluginRevision uint64
	preview        *core.ThemeConfig
	previewMode    string
}

// Single-file windows supply a reader for enabled static declarations. It
// runs on the worker at startup and after a change to the plugin choices.
func Start(dir string, notify func(), pluginSource func(context.Context) []core.ThemePlugin) *Runtime {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runtime{dir: dir, notify: notify, cancel: cancel, wake: make(chan struct{}, 1), done: make(chan struct{})}
	r.pluginSource = pluginSource
	go r.run(ctx)
	r.Reload(true)
	return r
}

func (r *Runtime) Close() {
	if r != nil {
		r.cancel()
	}
}
func (r *Runtime) Done() <-chan struct{} { return r.done }
func (r *Runtime) Load() *Publication {
	if r == nil {
		return nil
	}
	return r.latest.Load()
}

// Reload returns the last revision that could have started before this
// request. A writer can use it to discard reads still in flight at commit.
func (r *Runtime) Reload(reattach bool) uint64 {
	if r == nil {
		return 0
	}
	previous := r.generation.Load()
	if reattach {
		r.reattach.Store(true)
	}
	r.refresh.Store(true)
	r.signal()
	return previous
}

func (r *Runtime) signal() {
	r.generation.Add(1)
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Runtime) SetPlugins(plugins []core.ThemePlugin) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.plugins = plugins
	// A live inventory, even an empty one, supersedes queued and
	// in-flight reads. A later external change can request a fresh read.
	r.pluginRevision++
	r.pluginSource = nil
	r.mu.Unlock()
	r.Reload(false)
}

func (r *Runtime) Plugins() []core.ThemePlugin {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pluginsLocked()
}

// pluginsLocked is the declared themes followed by the ones running plugins registered, so that a
// registered theme stands in for a declared one with its ID. r.mu is held.
func (r *Runtime) pluginsLocked() []core.ThemePlugin {
	if len(r.registered) == 0 {
		return r.plugins
	}
	plugins := slices.Clone(r.plugins)
	for _, themes := range r.registered {
		plugins = append(plugins, *themes)
	}
	return plugins
}

// Register offers themes next to the declared ones until withdraw is called. Every window of the
// preferences directory shares them.
func (r *Runtime) Register(themes core.ThemePlugin) (withdraw func()) {
	entry := &themes
	r.mu.Lock()
	r.registered = append(r.registered, entry)
	r.mu.Unlock()
	r.Reload(false)
	return func() {
		r.mu.Lock()
		r.registered = slices.DeleteFunc(r.registered, func(held *core.ThemePlugin) bool { return held == entry })
		r.mu.Unlock()
		r.Reload(false)
	}
}

func (r *Runtime) Preview(config *core.ThemeConfig, mode string) {
	r.mu.Lock()
	r.preview = config
	r.previewMode = mode
	r.mu.Unlock()
	r.Reload(false)
}

// Changes to editor swap files should not reopen every theme document.
// Core still owns the portable basename and ID grammar for all candidates.
func themeFileChanged(names []string) bool {
	for _, name := range names {
		if strings.HasSuffix(name, ".json") && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "~") {
			return true
		}
	}
	return false
}

// ReloadPlugins queues a single read for the shared worker. The caller
// supplies a live subscriber so the runtime need not retain a closed tab.
func (r *Runtime) ReloadPlugins(source func(context.Context) []core.ThemePlugin) {
	if r == nil || source == nil {
		return
	}
	r.mu.Lock()
	r.pluginRevision++
	r.pluginSource = source
	r.mu.Unlock()
	r.Reload(false)
}

func (r *Runtime) readPlugins(ctx context.Context) {
	r.mu.Lock()
	source, revision := r.pluginSource, r.pluginRevision
	r.pluginSource = nil
	r.mu.Unlock()
	if source == nil {
		return
	}
	plugins := source(ctx)
	r.mu.Lock()
	if revision == r.pluginRevision {
		r.plugins = plugins
	}
	r.mu.Unlock()
}

func (r *Runtime) run(ctx context.Context) {
	defer close(r.done)
	// The last non-preview publication owns the saved selection's last
	// good colors. Hovering a different card must not evict them.
	var saved *Publication
	var watch *app.DirectoryWatch
	defer func() {
		if watch != nil {
			watch.Close()
		}
	}()
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	var fire <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
			if timer == nil {
				timer = time.NewTimer(40 * time.Millisecond)
			} else {
				timer.Reset(40 * time.Millisecond)
			}
			fire = timer.C
		case <-fire:
			fire = nil
			generation := r.generation.Load()
			reattach := r.reattach.Swap(false)
			reread := r.refresh.Swap(false)
			if watch != nil {
				changes := watch.Changes(nil)
				reattach = reattach || changes.Resync
				if !reread && !reattach && !themeFileChanged(changes.Names) {
					continue
				}
				if reattach {
					watch.Close()
					watch = nil
				}
			}
			r.readPlugins(ctx)
			task, cancel := context.WithTimeout(ctx, 5*time.Second)
			var watchErr error
			if reattach || watch == nil {
				path := filepath.Join(r.dir, "themes")
				info, err := os.Lstat(path)
				switch {
				case err == nil && info.IsDir():
					watch, watchErr = app.WatchDirectory(path, r.signal)
				case errors.Is(err, os.ErrNotExist):
					// log-exempt: 预期的缺失：尚未创建 themes 目录，父目录的监听会通知首次创建。
				case err != nil:
					watchErr = err
				default:
					watchErr = configfile.ErrTarget
				}
			}
			r.mu.Lock()
			plugins, preview, previewMode := r.pluginsLocked(), r.preview, r.previewMode
			r.mu.Unlock()
			sources, err := Read(task, r.dir, plugins, NativeANSI(), false)
			last := r.Load()
			previous := last
			if preview == nil {
				previous = saved
			}
			next := Publication{Directory: filepath.Join(r.dir, "themes"), PreviewMode: previewMode, plugins: plugins}
			if err == nil {
				next.Saved = sources.Input.Config
				next.syntaxOverrides = sources.Input.SyntaxOverrides
				next.readErrors = sources.Input.ReadErrors
				next.files = make(map[string]configfile.Revision, len(sources.files))
				for key, doc := range sources.files {
					next.files[key] = doc.Revision()
				}
				sameSources := last != nil && last.Matches(sources)
				if preview != nil {
					sources.Input.Config = *preview
				}
				next.OverrideRevision = sources.Overrides.Revision()
				if sameSources && last.PreviewMode == next.PreviewMode && last.Failure == nil && watchErr == nil && last.Catalog.Mode == sources.Input.Mode &&
					last.Catalog.Config == sources.Input.Config && maps.Equal(last.readErrors, sources.Input.ReadErrors) {
					cancel()
					continue
				}
				next.Catalog, err = core.NewClient().ResolveTheme(task, sources.Input)
				if err == nil {
					err = compile(&next, previous)
				}
			}
			cancel()
			if ctx.Err() != nil {
				return
			}
			if generation != r.generation.Load() {
				// A later signal may refer only to a transient file. The
				// superseded generation still needs a full read.
				r.refresh.Store(true)
				continue
			}
			if saved != nil && !reflect.DeepEqual(saved.plugins, plugins) {
				saved = nil
			}
			if err != nil {
				if previous != nil && reflect.DeepEqual(previous.plugins, plugins) {
					next = *previous
				}
			} else if preview == nil {
				saved = &next
			}
			next.Failure = errors.Join(err, watchErr)
			next.Revision = generation
			r.latest.Store(&next)
			r.notify()
		}
	}
}
