// Package termview hosts a native stream terminal. Only the provider owns the
// screen, input methods, keyboard protocols, selection and Viva controls.
// View methods run on the UI thread. Launches and notifications do not.
package termview

import (
	"context"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

var (
	ErrClosed       = errors.New("termview: terminal closed")
	ErrNoProvider   = errors.New("termview: no native terminal provider")
	errInputBacklog = errors.New("termview: the shell did not accept the input")
)

// Stream is an already started local or remote process. Drain consumes one
// bounded batch. Write copies the entire slice or refuses it without progress.
// Wake after new output, space following a refused write, errors and Done.
// Done closes only after all final bytes are drainable. Close must not wait.
type Stream interface {
	Drain([]byte) []byte
	Write([]byte) bool
	Resize(cols, rows int)
	Done() <-chan struct{}
	Err() error
	Busy() bool
	Close()
}

// Shell preserves the original remote opener signature.
type Shell = Stream
type shell = Stream

// Terminal mirrors only the native operations the host uses. Tests substitute
// an in-memory peer, never a parser or a second rendering path.
type Terminal interface {
	Mount() error
	Configure(json.RawMessage) error
	Viewport(nativeplugin.TerminalViewport) error
	Start(json.RawMessage) error
	Pump(uint32, uint32) error
	View() error
	Caret() (gfx.Rect, error)
	Features() nativeplugin.TerminalFeatures
	Prefill(string) error
	Snapshot(int) (string, error)
	Find() error
	Copy(int) (string, error)
	Clear() error
	BeginClose(uint32) error
	Close() error
}

var _ Terminal = (*nativeplugin.Terminal)(nil)
var _ Stream = (*localshell.Shell)(nil)

type Messages struct {
	Label, ScrollbarLabel, SessionEnded, RestartHint string
	SessionEndedStatus                               func(int) string
	StartFailed                                      func(string) string
}

type Failure struct {
	Event, Stage, Operation string
	Warn                    bool
	Err                     error
}

const (
	eventStartFailed      = "terminal.session.start_failed"
	eventInputFailed      = "terminal.input.failed"
	eventBackgroundFailed = "app.background.operation_failed"
	stageSpawn            = "spawn"
	stageSend             = "send"
	operationConPTY       = "terminal_conpty"
)

type Config struct {
	Context          context.Context
	OpenTerminal     OpenTerminal
	RequiredFeatures nativeplugin.TerminalFeatures
	// Notify must enqueue a window wake, never synchronously call Pump.
	Notify func()
	// Post schedules UI work even after the tab has been removed. Used only
	// when a native callback/lease is still draining during Close.
	Post func(func())
	// Event receives bounded, untrusted provider events on the UI thread.
	// Only the transport can report a PID or exit status.
	Event func(json.RawMessage)
	// OpenStream runs on a worker. It supersedes Open for remote transports
	// that can take a per-generation wake and cancellation context. It gets
	// the columns, the rows, what Env answered and the wake.
	OpenStream                 func(context.Context, int, int, []string, func()) (Stream, error)
	Open                       func(cols, rows int) (Shell, error)
	Dir, Shell, RawCommandLine string
	Args, Unset                []string
	// Env is asked on the UI thread before every start, once the provider
	// has said which terminal it is.
	Env        func(Program) []string
	Scrollback int
	Prefill    string
	// RetainBytes reads the current close override. Nil or zero disables
	// capture on Close. Live RetainedText calls have their own byte budget.
	RetainBytes            func() int
	Started                func(pid int, err error)
	Exited                 func(status *int)
	Failed                 func(Failure)
	Messages               Messages
	HitID, BarID, HBarID   gfx.ID
	Clipboard              func() (string, error)
	PasteImage             func() bool
	OpenLink, OpenTextLink func(string)
	Zoom                   func(int)
	start                  func(localshell.Config) (shell, error)
}

type View struct {
	cfg                 Config
	open                func(context.Context, OpenOptions) (Terminal, error)
	opening             *opening
	launching           *launch
	native              Terminal
	stream              *endpoint
	shell               Stream
	viewport            nativeplugin.TerminalViewport
	mounted, running    bool
	ended, closed       bool
	startSent, exitSent bool
	message, retained   string
	selectedSnapshot    string
	control             gfx.ID
	done                <-chan struct{}
	pendingClose        *retirement
	font                Font
	cursor              Cursor
	options             Options
	look                Look
	cellW, cellH        float32
	sent                style // the last one the provider was given, while configured
	configured          bool
	zoomWheel           float32
}

func New(cfg Config) *View {
	if cfg.Context == nil {
		cfg.Context = context.Background()
	}
	if cfg.Clipboard == nil {
		cfg.Clipboard = app.ClipboardText
	}
	if cfg.start == nil {
		cfg.start = func(c localshell.Config) (Stream, error) {
			s, err := localshell.Start(c)
			if err != nil {
				return nil, err
			}
			return s, nil
		}
	}
	v := &View{
		cfg: cfg, font: DefaultFont(),
		// A hidden start has no layout yet. The provider can resize the
		// stream before launch and again when real content bounds arrive.
		viewport: nativeplugin.TerminalViewport{Width: 640, Height: 384, WidthPX: 640, HeightPX: 384, Scale: 1},
	}
	if open := cfg.OpenTerminal; open != nil {
		v.open = func(ctx context.Context, o OpenOptions) (Terminal, error) {
			t, err := open(ctx, o)
			if t == nil {
				if err == nil {
					err = ErrNoProvider
				}
				return nil, err
			}
			return &binding{load: t}, err
		}
	}
	return v
}

func (v *View) SetMessages(m Messages) { v.cfg.Messages = m }

// Message is host status for the surrounding UI, never executable stream data.
func (v *View) Message() string { return v.message }
func (v *View) Bind(hit gfx.ID, parts gfx.Scope) {
	v.cfg.HitID, v.cfg.BarID, v.cfg.HBarID = hit, parts.At(0), parts.At(1)
}

func (v *View) BindControl(host, control gfx.ID) { v.cfg.HitID, v.control = host, control }

func (v *View) Owns(id gfx.ID) bool {
	return !id.IsZero() && (id == v.control || id == v.cfg.HitID || id == v.cfg.BarID || id == v.cfg.HBarID)
}

func (v *View) BusyProbe() func() bool {
	if v.shell == nil {
		return nil
	}
	return v.shell.Busy
}

func (v *View) failed(f Failure) {
	if v.cfg.Failed != nil {
		v.cfg.Failed(f)
	}
}

func (v *View) report(op string, err error) {
	if err != nil {
		v.failed(Failure{Event: eventBackgroundFailed, Operation: op, Warn: true, Err: err})
	}
}

func tail(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(text) > limit {
		text = text[len(text)-limit:]
		for len(text) > 0 && !utf8.RuneStart(text[0]) {
			text = text[1:]
		}
	}
	return text
}

// RetainedText reads only the provider's validated display snapshot. Never
// reconstruct it from output, paste, input, launch parameters or diagnostics.
func (v *View) RetainedText(budget int) string {
	if budget <= 0 {
		return ""
	}
	budget = min(budget, nativeplugin.TerminalMaxTextBytes)
	if v.native == nil || !v.running {
		return tail(v.retained, budget)
	}
	if v.Features()&nativeplugin.TerminalRetainedText == 0 {
		return ""
	}
	text, err := v.native.Snapshot(budget)
	if err != nil {
		v.report("terminal_snapshot", err)
		return ""
	}
	return tail(text, budget)
}
