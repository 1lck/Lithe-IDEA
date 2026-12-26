package workbench

// The workbench background is an image of the user's own painted behind the whole window of an
// open project. There is no built-in image: until the user chooses one the workbench paints its
// usual colors.
//
// The chosen file is copied into the client's data folder (store.WriteFile), so moving or
// deleting the original leaves the background as it was, and the installed client is never
// written to. The settings keep only the copied file's original name and the strength. Reading,
// checking and decoding the image, and writing or deleting its copy, all run off the window
// thread; the image is scaled down to backgroundMaxEdge once, so a large photo costs one bitmap
// of at most 2560 pixels a side. A new choice replaces the shown image only once its copy is
// written, so a choice that fails at any step leaves the background as it was.
//
// While an image shows, the window's ground is painted over it with the strength's opacity (the
// veil), and the surfaces that would hide it (the page fill, the chrome, the editor and the
// terminal) leave their fill clear; popups, menus and dialogs stay opaque. The state is shared by
// every project tab of the window, as the settings window and the stripe popover set the same one.

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg" // the decoders the picker's filter lets through
	_ "image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bgra"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// backgroundFile is the copy of the chosen image in the client's data folder.
	backgroundFile = "workbench-background.img"
	// backgroundMaxBytes is the largest file accepted, checked before it is read.
	backgroundMaxBytes = 30 << 20
	// backgroundMaxPixels is the most pixels an image may have, checked from its header
	// before it is decoded, so a small file that claims a huge image is never expanded.
	backgroundMaxPixels = 64 << 20
	// backgroundMaxEdge is the longest side of the bitmap kept: no window is wider.
	backgroundMaxEdge = 2560
)

var (
	errBackgroundBytes  = errors.New("background: file too large")
	errBackgroundPixels = errors.New("background: too many pixels")
)

// backgroundImages numbers the decoded bitmaps, so the renderer uploads each one once and
// never confuses a new image with the texture of the last.
var backgroundImages atomic.Uint64

// backgroundStrength is how much of the image shows through the veil. The zero value is the
// default, so a saved state without a strength is the medium one.
type backgroundStrength int

const (
	bgMedium backgroundStrength = iota
	bgSubtle
	bgStrong
)

// backgroundStrengths is the order the choices are offered in.
var backgroundStrengths = []backgroundStrength{bgSubtle, bgMedium, bgStrong}

// opacity is the veil's alpha: the more of the ground over the image, the less of it shows.
func (s backgroundStrength) opacity() float32 {
	switch s {
	case bgSubtle:
		return 0.92
	case bgStrong:
		return 0.62
	}
	return 0.80
}

// saved is the strength's name in the settings file; the default is left out.
func (s backgroundStrength) saved() string {
	switch s {
	case bgSubtle:
		return "subtle"
	case bgStrong:
		return "strong"
	}
	return ""
}

// backgroundStrengthFromString reads a saved strength; anything else is the default.
func backgroundStrengthFromString(value string) backgroundStrength {
	switch value {
	case "subtle":
		return bgSubtle
	case "strong":
		return bgStrong
	}
	return bgMedium
}

// label is the strength's name in the interface.
func (s backgroundStrength) label(language i18n.Language) string {
	switch s {
	case bgSubtle:
		return i18n.Shared(language, "desktop.workbenchBackground.subtle")
	case bgStrong:
		return i18n.Shared(language, "desktop.workbenchBackground.strong")
	}
	return i18n.Shared(language, "desktop.workbenchBackground.medium")
}

// savedBackground is the background in the settings file: the name the chosen file had and
// the strength. The image itself is backgroundFile.
type savedBackground struct {
	Name     string `json:"name,omitempty"`
	Strength string `json:"strength,omitempty"`
	// CopyID orders replacements and removals across live windows.
	// A fresh process always decodes the copy on disk.
	CopyID uint64 `json:"-"`
}

// A removal carries only the in-memory CopyID. Keep it out of settings.json.
func (s savedBackground) IsZero() bool { return s.Name == "" && s.Strength == "" }

// One per preferences directory. Only workers lock writes. An older operation
// must not replace the last successful copy, even when its window is asleep.
// A failed choice leaves the previous successful operation in effect.
type backgroundCopies struct {
	writes        sync.Mutex
	next, current atomic.Uint64
}

func (c *backgroundCopies) accept(id uint64) {
	for previous := c.current.Load(); previous < id; previous = c.current.Load() {
		if c.current.CompareAndSwap(previous, id) {
			return
		}
	}
}

// workbenchBackground is the window's background image, shared by its project tabs. mu guards
// the state against the settings window, which reads it from its own thread; the window thread
// is the only writer. files orders this window's background reads and changes without
// making other windows wait for an image decode.
type workbenchBackground struct {
	mu sync.Mutex
	// set is whether an image is chosen; pix stays nil until its copy is decoded.
	set      bool
	name     string
	strength backgroundStrength
	pix      []byte
	width    int
	height   int
	id       uint64
	copyID   uint64
	// failure is why the last image chosen or restored cannot be shown, until the next choice.
	failure error
	// serial invalidates an unfinished restore when this window changes its image.
	serial uint64
	// The choosing window can reuse the decoded pixels on publication.
	pending *chosenBackground

	files sync.Mutex
}

// Serialize changes across stores for the same directory. A removal can
// supersede an in-flight write immediately, then delete its copy afterwards.
func (b *workbenchBackground) changeCopy(copies *backgroundCopies, id uint64, change func() error) error {
	b.files.Lock()
	defer b.files.Unlock()
	copies.writes.Lock()
	defer copies.writes.Unlock()
	if id < copies.current.Load() {
		return nil
	}
	if err := change(); err != nil {
		return err
	}
	copies.accept(id)
	return nil
}

// chosenBackground is a file checked and decoded as a background, before its copy is written.
type chosenBackground struct {
	id            uint64
	name          string
	data, pix     []byte
	width, height int
}

// backdropShown reports whether this paint shows the image: only behind an open project's
// workbench, and once its copy is decoded.
func (a *App) backdropShown() bool {
	if a.backdrop == nil || a.project == nil {
		return false
	}
	b := a.backdrop
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.set && b.pix != nil
}

// backdropOpacity is the veil's alpha for the chosen strength.
func (a *App) backdropOpacity() float32 {
	b := a.backdrop
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.strength.opacity()
}

// restoreBackground shows the image the settings name, from the copy kept in the data folder.
// The copy is read off the window thread: one that is missing leaves no image; one that cannot
// be decoded is deleted and the background switched off, with the reason told once.
func (a *App) restoreBackground() {
	saved := a.settings.WorkbenchBackground
	b := a.backdrop
	b.mu.Lock()
	b.serial++
	serial := b.serial
	b.set, b.name, b.strength, b.pix, b.width, b.height, b.failure = false, "", bgMedium, nil, 0, 0, nil
	b.copyID = saved.CopyID
	if saved.Name != "" && a.store != nil {
		b.set, b.name, b.strength = true, saved.Name, backgroundStrengthFromString(saved.Strength)
	}
	set := b.set
	b.mu.Unlock()
	if set {
		a.loadBackgroundCopy(serial)
	}
}

// loadBackgroundCopy decodes the copy in the data folder off the window thread and shows it,
// unless another choice, removal or restore came first.
func (a *App) loadBackgroundCopy(serial uint64) {
	path, b := a.store.Path(backgroundFile), a.backdrop
	a.background(nil, 0, func(context.Context) func(*App) {
		b.files.Lock()
		pix, width, height, err := loadBackgroundImage(path)
		b.files.Unlock()
		return func(a *App) { a.restoredBackground(serial, pix, width, height, err) }
	})
}

// restoredBackground shows the decoded copy, or switches the background off when there is no
// copy or it cannot be used.
func (a *App) restoredBackground(serial uint64, pix []byte, width, height int, err error) {
	b := a.backdrop
	b.mu.Lock()
	if b.serial != serial || b.copyID < a.settingsSaveState().background.current.Load() {
		b.mu.Unlock()
		return
	}
	switch {
	case err == nil:
		b.pix, b.width, b.height = pix, width, height
		b.id = 1<<62 | backgroundImages.Add(1)
	case errors.Is(err, fs.ErrNotExist):
		// log-exempt: 预期的缺失：数据目录里没有背景图副本，按未选择背景处理。
		b.set, b.name = false, ""
	default:
		id := b.copyID
		b.mu.Unlock()
		a.operationFailed("workbench_background", documentLogError(err))
		a.notifyError(backgroundFailureText(a.language(), err))
		// Cleaning up an unusable copy must not cancel a new choice.
		a.dropBackground(id, err)
		return
	}
	b.mu.Unlock()
	a.invalidateBackdrop()
}

// backgroundFailureText says, in language, why an image cannot be used.
func backgroundFailureText(language i18n.Language, err error) string {
	reason := err.Error()
	switch {
	case errors.Is(err, errBackgroundBytes):
		reason = i18n.Shared(language, "desktop.workbenchBackground.tooLarge")
	case errors.Is(err, errBackgroundPixels):
		reason = i18n.Shared(language, "desktop.workbenchBackground.tooManyPixels")
	case errors.Is(err, image.ErrFormat):
		reason = i18n.Shared(language, "desktop.workbenchBackground.unsupported")
	}
	return i18n.SharedFormat(language, "desktop.workbenchBackground.failed", map[string]string{"reason": reason})
}

// chooseBackground asks for an image and makes it the background. The picker, the checks and
// the decode run off the window thread; a file that cannot be used is told and leaves the
// background as it was.
func (a *App) chooseBackground() {
	a.performed("workspace.background.choose", surfaceButton)
	language := a.language()
	options := app.OpenFileOptions{
		Title: i18n.Shared(language, "native.chooseWorkbenchBackground"),
		Filters: []app.FileFilter{{
			Name:    i18n.Shared(language, "desktop.workbenchBackground.imageFilter"),
			Pattern: "*.png;*.jpg;*.jpeg",
		}},
	}
	copies := &a.settingsSaveState().background
	choose := a.chooseBackgroundImage
	if choose == nil {
		choose = app.OpenFiles
	}
	a.background(nil, 0, func(context.Context) func(*App) {
		paths, err := choose(options)
		if errors.Is(err, app.ErrCanceled) || err == nil && len(paths) == 0 {
			// log-exempt: 用户取消：关闭选择器或没有选文件，背景保持不变。
			return nil
		}
		if err != nil {
			return func(a *App) { a.backgroundChoiceFailed(err) }
		}
		// Order choices when the picker returns. Decoding a large image
		// and the next window wake can both lag behind a newer choice.
		id := copies.next.Add(1)
		path := paths[0]
		data, err := readBackgroundFile(path)
		if err != nil {
			return func(a *App) { a.backgroundChoiceFailed(err) }
		}
		pix, width, height, err := decodeBackgroundData(data)
		if err != nil {
			return func(a *App) { a.backgroundChoiceFailed(err) }
		}
		chosen := chosenBackground{id: id, name: filepath.Base(path), data: data, pix: pix, width: width, height: height}
		return func(a *App) { a.useBackground(chosen) }
	})
}

// readBackgroundFile reads the file at path if it can be a background: not too large, a PNG or
// JPEG by its header, and not too many pixels. It is checked whole before anything is replaced.
func readBackgroundFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > backgroundMaxBytes {
		return nil, errBackgroundBytes
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := checkBackgroundHeader(data); err != nil {
		return nil, err
	}
	return data, nil
}

// checkBackgroundHeader reads the image's size from its header and refuses one that is empty
// or has more than backgroundMaxPixels.
func checkBackgroundHeader(data []byte) error {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width*config.Height > backgroundMaxPixels {
		return errBackgroundPixels
	}
	return nil
}

// backgroundChoiceFailed tells why the chosen file cannot be used; the background is left as
// it was.
func (a *App) backgroundChoiceFailed(err error) {
	a.operationFailed("workbench_background", documentLogError(err))
	a.notifyError(backgroundFailureText(a.language(), err))
}

// useBackground writes the copy of chosen off the window thread and, once it is written, shows
// chosen in place of the last image. The strength is kept. A client without a data folder has
// nowhere to keep the copy and shows chosen until it quits.
func (a *App) useBackground(chosen chosenBackground) {
	b, files, state := a.backdrop, a.store, a.settingsSaveState()
	id, data := chosen.id, chosen.data
	if id < state.background.current.Load() {
		return
	}
	chosen.data = nil
	b.mu.Lock()
	saved := savedBackground{CopyID: id, Name: chosen.name, Strength: b.strength.saved()}
	if b.pending == nil || b.pending.id < id {
		b.pending = &chosen
	}
	b.mu.Unlock()
	if files == nil {
		state.background.accept(id)
		a.settings.WorkbenchBackground = saved
		a.syncPublishedBackground(saved)
		a.publishAppSettings()
		return
	}
	request := settingsSaveRequest{target: a, writer: a.settingsDiskWriter}
	a.background(nil, 0, func(ctx context.Context) func(*App) {
		err := b.changeCopy(&state.background, id, func() error { return files.WriteFile(backgroundFile, data) })
		if err != nil {
			return func(a *App) {
				b.mu.Lock()
				if b.pending != nil && b.pending.id == id {
					b.pending = nil
				}
				b.mu.Unlock()
				if id >= state.background.current.Load() {
					a.operationFailed("workbench_background_save", documentLogError(err))
					a.notifyError(a.text.Errors.SaveFailed(err.Error()))
				}
			}
		}
		request.ctx = ctx
		state.publishBackgroundCopy(files.Dir(), saved, request)
		return nil
	})
}

// Publish a successful write directly from the worker. A window may close
// without ever draining a callback. Only metadata crosses between windows.
func (state *editorPreferencesPublication) publishBackgroundCopy(dir string, saved savedBackground, request settingsSaveRequest) {
	state.Lock()
	if state.background.current.Load() != saved.CopyID {
		state.Unlock()
		return
	}
	if current := state.appLatest.values.WorkbenchBackground; current.Name != "" {
		saved.Strength = current.Strength
	}
	state.appLatest.values.WorkbenchBackground = saved
	state.appLatest.generation++
	if state.appDirty == nil {
		state.appDirty = make(map[string]uint64)
	}
	state.appDirty["WorkbenchBackground"] = state.appLatest.generation
	_, start := state.enqueueSettingsSaveLocked(request)
	state.Unlock()
	state.invalidate()
	if start {
		state.writeSettings(dir)
	}
}

// removeBackground takes the image away and deletes its copy. The strength stays for the next.
func (a *App) removeBackground() {
	a.performed("workspace.background.remove", surfaceButton)
	copies := &a.settingsSaveState().background
	id := copies.next.Add(1)
	copies.accept(id)
	a.dropBackground(id, nil)
}

// dropBackground switches the background off and deletes its copy; failure is why, or nil when
// the user removed it. The strength stays for the next image.
func (a *App) dropBackground(id uint64, failure error) {
	b := a.backdrop
	b.mu.Lock()
	b.serial++
	b.copyID = id
	if b.pending != nil && b.pending.id <= id {
		b.pending = nil
	}
	b.set, b.name, b.pix, b.width, b.height, b.failure = false, "", nil, 0, 0, failure
	b.mu.Unlock()
	a.saveSettings()
	a.invalidateBackdrop()
	a.deleteBackgroundCopy(id)
}

// deleteBackgroundCopy deletes the copy off the window thread, unless a later choice came first.
func (a *App) deleteBackgroundCopy(id uint64) {
	copies := &a.settingsSaveState().background
	b, files := a.backdrop, a.store
	if files == nil {
		return
	}
	a.background(nil, 0, func(context.Context) func(*App) {
		err := b.changeCopy(copies, id, func() error { return files.Remove(backgroundFile) })
		if err == nil {
			return nil
		}
		return func(a *App) {
			a.backgroundFailed("workbench_background_remove", documentLogError(err))
		}
	})
}

// setBackgroundStrength changes how much of the chosen image shows.
func (a *App) setBackgroundStrength(strength backgroundStrength) {
	b := a.backdrop
	b.mu.Lock()
	changed := b.set && b.strength != strength
	if changed {
		b.strength = strength
	}
	b.mu.Unlock()
	if !changed {
		return
	}
	a.performed("workspace.background.strength", surfaceButton)
	a.saveSettings()
	a.invalidateBackdrop()
}

// savedBackgroundState is the background as the settings file keeps it: nothing without an image.
func (a *App) savedBackgroundState() savedBackground {
	if a.backdrop == nil {
		return a.settings.WorkbenchBackground
	}
	b := a.backdrop
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.set {
		return savedBackground{CopyID: b.copyID}
	}
	return savedBackground{Name: b.name, Strength: b.strength.saved(), CopyID: b.copyID}
}

// syncPublishedBackground applies a published background preference change for windows whose
// shared backdrop is not yet in that state.
func (a *App) syncPublishedBackground(saved savedBackground) {
	if a.backdrop == nil || a.savedBackgroundState() == saved {
		return
	}
	b := a.backdrop
	b.mu.Lock()
	if pending := b.pending; pending != nil && pending.id <= saved.CopyID {
		b.pending = nil
		if pending.id == saved.CopyID && pending.name == saved.Name {
			b.serial++
			b.copyID = pending.id
			b.set, b.name, b.pix, b.width, b.height, b.failure = true, pending.name, pending.pix, pending.width, pending.height, nil
			b.id = 1<<62 | backgroundImages.Add(1)
		}
	}
	if saved.Name == "" {
		b.serial++
		b.set, b.name, b.pix, b.width, b.height, b.failure = false, "", nil, 0, 0, nil
		b.strength = backgroundStrengthFromString(saved.Strength)
		b.copyID = saved.CopyID
		b.mu.Unlock()
		a.invalidateBackdrop()
		return
	}
	sameDecoded := b.set && b.name == saved.Name && b.copyID == saved.CopyID && b.pix != nil
	if sameDecoded {
		b.strength = backgroundStrengthFromString(saved.Strength)
	}
	b.mu.Unlock()
	if sameDecoded {
		a.invalidateBackdrop()
		return
	}
	a.restoreBackground()
}

// invalidateBackdrop repaints every workbench of the window and the settings window, which all
// show the same background.
func (a *App) invalidateBackdrop() {
	a.invalidator.Invalidate()
	for _, session := range a.sessions.everyOne() {
		session.invalidator.Invalidate()
		if session.settingsWindow != nil {
			session.settingsWindow.Invalidate()
		}
	}
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
}

// paintBackdrop draws the image under everything the window paints, cropped to cover it: the
// image keeps its proportions and its middle stays in view.
func (a *App) paintBackdrop(canvas *gfx.Canvas, size gfx.Size) {
	b := a.backdrop
	b.mu.Lock()
	pix, width, height, id := b.pix, b.width, b.height, b.id
	b.mu.Unlock()
	if pix == nil || size.Width <= 0 || size.Height <= 0 {
		return
	}
	area := gfx.Rect{Width: size.Width, Height: size.Height}
	canvas.DrawBackdrop(gfx.Bitmap{Pix: pix, Width: width, Height: height, Stride: width * 4, ID: id}, settingswindow.CoverRegion(width, height, area), area)
}

// loadBackgroundImage reads, checks and decodes the image file at path; see decodeBackgroundData.
// The limits are checked before the pixels are.
func loadBackgroundImage(path string) (pix []byte, width, height int, err error) {
	data, err := readBackgroundFile(path)
	if err != nil {
		return nil, 0, 0, err
	}
	return decodeBackgroundData(data)
}

// decodeBackgroundData decodes checked image bytes into premultiplied BGRA, scaled down so its
// longer side is at most backgroundMaxEdge.
func decodeBackgroundData(data []byte) (pix []byte, width, height int, err error) {
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	return bgra.Scale(source, backgroundMaxEdge)
}

// backgroundSnapshot is the background as the settings window shows it, in language. It is
// read from the settings window's thread.
func (a *App) backgroundSnapshot(language i18n.Language) settingswindow.WorkbenchBackground {
	b := a.backdrop
	b.mu.Lock()
	defer b.mu.Unlock()
	snapshot := settingswindow.WorkbenchBackground{
		Set:      b.set,
		Name:     b.name,
		Width:    b.width,
		Height:   b.height,
		Loading:  b.set && b.pix == nil,
		Strength: b.strength.saved(),
		Status:   backgroundStatusText(language, b.set, b.name, b.pix != nil, b.width, b.height),
	}
	if b.failure != nil {
		snapshot.Failure = backgroundFailureText(language, b.failure)
	}
	if b.pix != nil {
		snapshot.Image = gfx.Bitmap{Pix: b.pix, Width: b.width, Height: b.height, Stride: b.width * 4, ID: b.id}
	}
	return snapshot
}

// backgroundStatusText says which image is in use, that it is being loaded, or that there is none.
func backgroundStatusText(language i18n.Language, set bool, name string, decoded bool, width, height int) string {
	switch {
	case set && decoded:
		return i18n.SharedFormat(language, "desktop.workbenchBackground.status", map[string]string{
			"name": name, "width": strconv.Itoa(width), "height": strconv.Itoa(height),
		})
	case set:
		return i18n.Shared(language, "desktop.workbenchBackground.loading")
	}
	return i18n.Shared(language, "native.noBackgroundImageSelected")
}

// backgroundPopover is the panel the stripe's background button opens: choose or remove the
// image and set how much of it shows. The same setting is in the settings window's Appearance.
func (a *App) backgroundPopover(anchor ui.Box) {
	language := a.language()
	b := a.backdrop
	b.mu.Lock()
	set, strength, failure := b.set, b.strength, b.failure
	status := backgroundStatusText(language, b.set, b.name, b.pix != nil, b.width, b.height)
	b.mu.Unlock()
	var chosen, removed, closed bool
	picked := strength
	spec := ui.PopoverSpec{Side: components.PopoverLeft, Align: ui.End, Width: 320, ConsumeOutsidePress: true}
	open := true
	ui.Key("workbenchBackground")
	ui.Popover(anchor, &open, spec, func() {
		ui.Column().Gap(8).FillWidth().Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Icon(icons.Image).Size(14, 14).Color(a.colors.Subtle)
				ui.Text(i18n.Shared(language, "native.workbenchBackground")).FontSize(13).Weight(gfx.WeightSemibold).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
				label := i18n.Shared(language, "desktop.workbenchBackground.close")
				ui.Part("close")
				closed = ui.Button(label).Icon(icons.X).IconOnly().Ghost().Size(18, 18).Tooltip(label).Clicked()
			})
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Part("choose")
				chosen = ui.Button(i18n.Shared(language, "native.chooseImage")).Secondary().Small().Clicked()
				if set {
					ui.Part("remove")
					removed = ui.Button(i18n.Shared(language, "desktop.workbenchBackground.remove")).Outline().Small().Clicked()
				}
			})
			ui.Text(status).FontSize(12).Color(a.colors.Subtle).MaxLines(0)
			if failure != nil {
				ui.Text(backgroundFailureText(language, failure)).FontSize(12).Color(a.colors.Warning).MaxLines(0)
			}
			// Without an image there is nothing to show more or less of, so the strength is left out.
			if set {
				ui.Text(i18n.Shared(language, "desktop.workbenchBackground.visibility")).FontSize(12).Color(a.colors.Subtle)
				ui.Part("strength")
				ui.Choice(&picked, backgroundStrengths, func(s backgroundStrength) string { return s.label(language) })
			}
		})
	})
	if !open || closed {
		a.backdropOpen = false
	}
	switch {
	case chosen:
		ui.After(a.chooseBackground)
	case removed:
		ui.After(a.removeBackground)
	case picked != strength:
		ui.After(func() { a.setBackgroundStrength(picked) })
	}
}
