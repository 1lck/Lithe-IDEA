package workbench

import (
	"context"
	"errors"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
)

// This file attaches files, folders and pictures to the next prompt of an agent conversation, as
// the agents' own command-line clients do. The + button picks files, files dragged from the
// system onto the conversation are attached, and a paste into the prompt field attaches the files
// a file manager copied, or a picture the clipboard holds and no text. An attachment is only its
// absolute path, at any size: Core passes a picture of a type the agent declares as a picture and
// anything else as a link to the file, as the Agent Client Protocol does (agents.Client.Prompt).
//
// A pasted picture has no file of its own, so it is saved as a PNG in the user's cache directory
// (Library/Caches/Lithe/agent-paste on macOS, %LocalAppData%\Lithe\agent-paste on Windows), in a
// folder only the user can read, and never in the application bundle or the installation
// directory, so code signing and update deltas do not see it. The window owns the folder: each
// paste writes one file and removes the pasted pictures older than terminalPasteKeep, which gives
// the agent a week to read a picture it was handed (savePastedImage).
//
// Neither the paths nor the pictures are logged.

const (
	// agentAttachmentLimit is the most attachments a prompt carries, as many as Core takes.
	agentAttachmentLimit = 64
	// agentThumbEdge is the side, in pixels, of an attached picture's square thumbnail: twice
	// the largest it shows, for a Retina screen.
	agentThumbEdge = 64
	// agentThumbLimit is the most previews kept; the least recently shown go first.
	agentThumbLimit = 128
	// agentThumbTimeout bounds reading one preview.
	agentThumbTimeout = 30 * time.Second
	// agentThumbBitmap marks the bitmap IDs of the thumbnails ("Agen").
	agentThumbBitmap = 0x4167656e00000000
	// agentChipHeight is the height of an attachment's chip, agentChipThumb the side of the
	// thumbnail in it and agentChipNameWidth the widest its name gets.
	agentChipHeight    = 22
	agentChipThumb     = 16
	agentChipNameWidth = 180
)

// agentPasteDirectory is where pictures pasted into a prompt are saved: the user's cache
// directory.
func agentPasteDirectory() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Lithe", "agent-paste"), nil
}

// attach adds paths after the attachments there, each once, and answers how many did not fit
// under agentAttachmentLimit.
func (conversation *agentConversation) attach(paths ...string) (left int) {
	for _, path := range paths {
		if path == "" || slices.Contains(conversation.attachments, path) {
			continue
		}
		if len(conversation.attachments) >= agentAttachmentLimit {
			left++
			continue
		}
		conversation.attachments = append(conversation.attachments, path)
	}
	return left
}

// detach removes path from the attachments.
func (conversation *agentConversation) detach(path string) {
	conversation.attachments = slices.DeleteFunc(conversation.attachments, func(each string) bool { return each == path })
}

// addAttachments attaches paths the user picked, dropped or pasted to the next prompt, and says
// so when some did not fit.
func (a *App) addAttachments(conversation *agentConversation, paths []string) {
	a.addAgentAttachments(conversation, paths, false)
}

func (a *App) addAgentAttachments(conversation *agentConversation, paths []string, fromMention bool) {
	if !fromMention {
		for i := range conversation.composer.mentions {
			if slices.Contains(paths, conversation.composer.mentions[i].path) {
				conversation.composer.mentions[i].owned = false
			}
		}
	}
	if left := conversation.attach(paths...); left > 0 {
		a.operationRejected("agents_attach", "too_many_attachments")
		a.notify(i18n.SharedFormat(a.language(), "desktop.agents.attachmentsFull", map[string]string{"count": strconv.Itoa(agentAttachmentLimit)}))
	}
}

// chooseAttachments opens the system's file picker and attaches the files the user picks.
func (a *App) chooseAttachments(conversation *agentConversation) {
	a.performed("agents.attach", surfaceButton)
	options := app.OpenFileOptions{Title: i18n.Shared(a.language(), "desktop.agents.attachTitle"), AllowMultiple: true}
	a.background(nil, 0, func(context.Context) func(*App) {
		paths, err := app.OpenFiles(options)
		if errors.Is(err, app.ErrCanceled) || err == nil && len(paths) == 0 {
			// log-exempt: 用户取消：关闭选择器或没有选文件，附件保持不变。
			return nil
		}
		return func(a *App) {
			if err != nil {
				a.operationFailed("agents_attach", documentLogError(err))
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.attachFailed", map[string]string{"reason": documentLogError(err).Error()}))
				return
			}
			a.addAttachments(conversation, paths)
		}
	})
}

// dropAttachments attaches the files dropped on the conversation since the last paint.
func (a *App) dropAttachments(conversation *agentConversation) {
	_, paths := conversation.drop.Dropped()
	if len(paths) == 0 {
		return
	}
	a.performed("agents.attach", surfaceDragDrop)
	a.addAttachments(conversation, paths)
}

// pasteIntoPrompt takes over a paste into the prompt field of conversation, whose clipboard
// holds text (empty when it holds none), and reports whether it did; false leaves the paste to
// the field. The files a file manager copied are attached in place of their names, which it puts
// on the clipboard as text too; a picture with no text is saved and attached. The clipboard is
// read when the user pastes and not before, as asking the program that owns it is not free.
func (a *App) pasteIntoPrompt(conversation *agentConversation, text string) bool {
	if paths, err := app.ClipboardFiles(); err == nil && len(paths) > 0 {
		a.performed("agents.attach", surfaceShortcut)
		a.addAttachments(conversation, paths)
		return true
	}
	if text != "" {
		return false
	}
	read := a.clipboardImage
	if read == nil {
		read = app.ClipboardImagePNG
	}
	data, err := read()
	switch {
	case errors.Is(err, app.ErrNoImage), errors.Is(err, app.ErrUnsupported):
		return false
	case errors.Is(err, app.ErrTooLarge):
		a.operationRejected("agents_paste_image", "image_too_large")
		a.notify(i18n.Shared(a.language(), "desktop.agents.pasteImageTooLarge"))
		return true
	case err != nil:
		a.operationFailed("agents_paste_image", err)
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.pasteImageFailed", map[string]string{"reason": err.Error()}))
		return true
	}
	a.performed("agents.pasteImage", surfaceShortcut)
	if len(conversation.attachments)+conversation.pasting >= agentAttachmentLimit {
		a.operationRejected("agents_attach", "too_many_attachments")
		a.notify(i18n.SharedFormat(a.language(), "desktop.agents.attachmentsFull", map[string]string{"count": strconv.Itoa(agentAttachmentLimit)}))
		return true
	}
	conversation.pasting++
	directory := a.pasteDirectory
	if directory == nil {
		directory = agentPasteDirectory
	}
	now := a.now()
	a.background(nil, terminalPasteTimeout, func(context.Context) func(*App) {
		path, err := savePastedImage(directory, data, now)
		return func(a *App) {
			conversation.pasting--
			if err != nil {
				a.operationFailed("agents_paste_image", documentLogError(err))
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.pasteImageFailed", map[string]string{"reason": documentLogError(err).Error()}))
				return
			}
			a.addAttachments(conversation, []string{path})
		}
	})
	return true
}

// agentThumbKind is what an attachment is, as its chip shows it.
type agentThumbKind int

const (
	// agentThumbLoading is an attachment not looked at yet.
	agentThumbLoading agentThumbKind = iota
	agentThumbFile
	agentThumbFolder
	// agentThumbImage is a picture, with a thumbnail when it could be decoded.
	agentThumbImage
	// agentThumbMissing is a path where nothing is.
	agentThumbMissing
)

// agentThumb is what an attachment's chip shows of a path: what it is and a picture's
// thumbnail, nil Pix when it has none. used is when a chip last showed it, by the previews'
// clock.
type agentThumb struct {
	kind   agentThumbKind
	bitmap gfx.Bitmap
	used   uint64
}

// agentThumbs keeps the previews of the attachments the window shows, by path, at most
// agentThumbLimit of them.
type agentThumbs struct {
	byPath map[string]*agentThumb
	clock  uint64
	serial uint64
}

// preview is the preview of path, nil when it is not read yet; want says to read it.
func (v *agentThumbs) preview(path string) (preview *agentThumb, want bool) {
	v.clock++
	if preview := v.byPath[path]; preview != nil {
		preview.used = v.clock
		return preview, false
	}
	if v.byPath == nil {
		v.byPath = map[string]*agentThumb{}
	}
	if len(v.byPath) >= agentThumbLimit {
		oldest := ""
		for each, preview := range v.byPath {
			if oldest == "" || preview.used < v.byPath[oldest].used {
				oldest = each
			}
		}
		delete(v.byPath, oldest)
	}
	v.byPath[path] = &agentThumb{used: v.clock}
	return v.byPath[path], true
}

// loadThumb reads what path is and a picture's thumbnail off the window thread.
func (a *App) loadThumb(path string) {
	v := &a.agentsView.thumbs
	v.serial++
	id := agentThumbBitmap | v.serial
	a.background(nil, agentThumbTimeout, func(context.Context) func(*App) {
		kind, bitmap := readAgentThumb(path, id)
		return func(a *App) {
			if preview := a.agentsView.thumbs.byPath[path]; preview != nil {
				preview.kind, preview.bitmap = kind, bitmap
			}
		}
	})
}

// readAgentThumb tells what path is: a folder, a picture with its thumbnail (cut square from
// its middle, agentThumbEdge on a side) when it decodes within the viewer's pixel limit, any
// other file, or nothing.
func readAgentThumb(path string, id uint64) (agentThumbKind, gfx.Bitmap) {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return agentThumbMissing, gfx.Bitmap{}
	case info.IsDir():
		return agentThumbFolder, gfx.Bitmap{}
	}
	file, err := os.Open(path)
	if err != nil {
		return agentThumbFile, gfx.Bitmap{}
	}
	defer file.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	if !strings.HasPrefix(http.DetectContentType(head[:n]), "image/") {
		return agentThumbFile, gfx.Bitmap{}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return agentThumbImage, gfx.Bitmap{}
	}
	config, _, err := image.DecodeConfig(file)
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width*config.Height > viewerImagePixels {
		return agentThumbImage, gfx.Bitmap{}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return agentThumbImage, gfx.Bitmap{}
	}
	decoded, _, err := image.Decode(file)
	if err != nil {
		return agentThumbImage, gfx.Bitmap{}
	}
	pix, width, height, err := scaleToBGRA(squareMiddle(decoded), agentThumbEdge)
	if err != nil {
		return agentThumbImage, gfx.Bitmap{}
	}
	return agentThumbImage, gfx.Bitmap{Pix: pix, Width: width, Height: height, Stride: width * 4, ID: id}
}

// squareMiddle is the largest square in the middle of picture, which a thumbnail shows.
func squareMiddle(picture image.Image) image.Image {
	bounds := picture.Bounds()
	side := min(bounds.Dx(), bounds.Dy())
	cut, ok := picture.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || side <= 0 {
		return picture
	}
	x, y := bounds.Min.X+(bounds.Dx()-side)/2, bounds.Min.Y+(bounds.Dy()-side)/2
	return cut.SubImage(image.Rect(x, y, x+side, y+side))
}

// agentAttachmentName is how a chip names an attached path: a pasted picture as such, anything
// else after an @, as the agents' clients mention a file, by its path in the project or, outside
// it, its file name.
func (a *App) agentAttachmentName(lang i18n.Language, p *project, path string) string {
	directory := a.pasteDirectory
	if directory == nil {
		directory = agentPasteDirectory
	}
	if folder, err := directory(); err == nil && filepath.Dir(path) == folder && strings.HasPrefix(filepath.Base(path), "paste-") {
		return i18n.Shared(lang, "desktop.agents.pastedImage")
	}
	if p != nil && p.remote == nil && within(p.root, path) && path != p.root {
		return "@" + filepath.ToSlash(agentShownPath(p, path))
	}
	return "@" + filepath.Base(path)
}

// agentAttachments declares the chips of paths in a flow that wraps; remove, when not nil, gives
// each chip a button that removes its path. A click on a file's chip opens it in the project.
func (a *App) agentAttachments(c ui.C, p *project, paths []string, remove func(string)) {
	if len(paths) == 0 {
		return
	}
	lang := a.language()
	home, _ := os.UserHomeDir()
	ui.Flow(c).FillWidth().Gap(6).Children(func() {
		for i, path := range paths {
			a.agentAttachmentChip(c.KeyInt(i), p, lang, home, path, remove)
		}
	})
}

// agentAttachmentChip declares one attached path's chip: its thumbnail or icon and name, with the
// path, home written as ~, on hover.
func (a *App) agentAttachmentChip(c ui.C, p *project, lang i18n.Language, home, path string, remove func(string)) {
	preview, want := a.agentsView.thumbs.preview(path)
	if want {
		// Started here, not in c.After, which runs only after a paint that delivers input: a
		// chip often first shows in a paint a finished paste or pick asked for.
		a.loadThumb(path)
	}
	name := a.agentAttachmentName(lang, p, path)
	tooltip := agentHomePath(path, home)
	color := a.colors.Text
	if preview.kind == agentThumbMissing {
		tooltip = i18n.SharedFormat(lang, "desktop.agents.attachmentMissing", map[string]string{"path": tooltip})
		color = a.colors.Subtle
	}
	small := a.theme.Metrics.FontSizeS
	tones := a.agentTones()
	code := strings.HasPrefix(name, "@")
	ui.Row(c).Height(agentChipHeight).Shrink(1).MinWidth(0).Radius(6).Background(tones.surface2).
		PadSides(0, 2, 0, 2).Gap(0).Items(ui.Center).Children(func() {
		chip := ui.ButtonBase(c.Part("open"), name).Height(agentChipHeight - 4).Shrink(1).MinWidth(0).PadX(6).Gap(5).Radius(5).
			Items(ui.Center).Tooltip(tooltip).Hover(ui.Look{}.Background(tones.active)).Pressed(ui.Look{}.Background(tones.active))
		chip.Children(func() {
			// A path reads as the code it names, in the code font with no icon; a picture shows
			// itself, and a pasted picture's name is words.
			switch {
			case preview.kind == agentThumbImage && preview.bitmap.Pix != nil:
				ui.Image(c, preview.bitmap).Size(agentChipThumb, agentChipThumb).Radius(4).Shrink(0)
			case preview.kind == agentThumbImage:
				ui.Icon(c, icons.Image).Size(13, 13).Color(a.colors.Subtle).Shrink(0)
			case !code && preview.kind == agentThumbFolder:
				ui.Icon(c, fileicons.ForDirectory(filepath.Base(path), a.colors.Dark)).Size(13, 13).Shrink(0)
			case !code:
				ui.Icon(c, fileicons.ForFile(filepath.Base(path), a.colors.Dark)).Size(13, 13).Shrink(0)
			}
			label := ui.Text(c, name).FontSize(small).Color(color).Ellipsis().Shrink(1).MinWidth(0).MaxWidth(agentChipNameWidth)
			if code {
				label.Mono().FontSize(small - 0.5)
			}
		})
		if chip.Clicked() && preview.kind != agentThumbFolder && preview.kind != agentThumbMissing {
			c.After(func() { a.openAgentFile(p, path, 0) })
		}
		if remove != nil {
			label := i18n.SharedFormat(lang, "desktop.agents.removeAttachment", map[string]string{"name": name})
			button := ui.ButtonBase(c.Part("remove"), label).Size(16, 16).Radius(8).Shrink(0).Items(ui.Center).Justify(ui.Center).
				Tooltip(label).Hover(ui.Look{}.Background(a.colors.Active)).Pressed(ui.Look{}.Background(a.colors.Active))
			button.Children(func() {
				ui.Icon(c, icons.X).Size(10, 10).Color(a.colors.Subtle)
			})
			if button.Clicked() {
				c.After(func() { remove(path) })
			}
		}
	})
}
