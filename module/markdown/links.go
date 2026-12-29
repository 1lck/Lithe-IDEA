package main

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"path"
	"strings"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bgra"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Resolve relative URLs against this tab, including escaped spaces and ../
// links to a sibling folder. The host checks containment again on access.
func (w *previewWindow) relativePath(destination string) string {
	if w.rootID == "" || w.path == "" {
		return ""
	}
	u, err := url.Parse(destination)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" || path.IsAbs(u.Path) || strings.ContainsAny(u.Path, "\\:\x00") {
		return ""
	}
	file := path.Join(path.Dir(w.path), u.Path)
	if file == "." || file == ".." || strings.HasPrefix(file, "../") {
		return ""
	}
	return file
}

func (w *previewWindow) followLink(destination string) {
	link, err := url.Parse(destination)
	if err != nil {
		return
	}
	switch link.Scheme {
	case "http", "https", "mailto":
		if err := app.OpenURL(link.String()); err != nil {
			w.m.notifyError(w.ref, tr(w.lang, "preview.linkFailed"))
		}
	case "":
		if strings.HasPrefix(destination, "#") {
			w.jumpAnchor(link.Fragment)
			return
		}
		file := w.relativePath(destination)
		if file == "" {
			return
		}
		if file == w.path && link.Fragment != "" {
			w.jumpAnchor(link.Fragment)
			return
		}
		resource := map[string]string{"rootID": w.rootID, "path": file}
		go func() {
			if _, err := w.m.host().Editor().Open(w.ref, map[string]any{"resource": resource}); err != nil {
				w.m.notifyError(w.ref, tr(w.lang, "preview.linkFailed"))
			}
		}()
	}
}

// Limit both decoded pixels and concurrent work per tab. Viva displays the
// alternate text while loading and for unsupported or truncated images.
const (
	maxImages      = 32
	maxImageBytes  = 32 << 20
	maxImagePixels = 4 << 20
)

var nextImageID atomic.Uint64

func (w *previewWindow) resetImages() {
	w.images = nil
	w.imageBytes = 0
	w.invalidateImageLayouts()
}

func (w *previewWindow) invalidateImageLayouts() {
	w.laidWidth = -1
	if w.live != nil {
		w.sourceView.ClearDocBlocks()
		w.live.installed = false
	}
}

func (w *previewWindow) previewImage(destination string) (gfx.Bitmap, bool) {
	file := w.relativePath(destination)
	if file == "" {
		return gfx.Bitmap{}, false
	}
	if cached := w.images[file]; cached != nil {
		return *cached, cached.Width > 0
	}
	if len(w.images) >= maxImages || w.imageBytes >= maxImageBytes || w.loadingImages >= 2 {
		return gfx.Bitmap{}, false
	}
	if w.images == nil {
		w.images = make(map[string]*gfx.Bitmap)
	}
	slot := new(gfx.Bitmap)
	w.images[file] = slot
	w.loadingImages++
	resource := map[string]string{"rootID": w.rootID, "path": file}
	go func() {
		raw, err := w.m.host().Workspace().ReadFile(w.ref, map[string]any{"resource": resource})
		var bitmap gfx.Bitmap
		if err == nil {
			bitmap = decodeImage(raw)
		}
		w.post(func() {
			w.loadingImages--
			if w.closed {
				return
			}
			if w.images[file] == slot && w.imageBytes+len(bitmap.Pix) <= maxImageBytes {
				*slot = bitmap
				w.imageBytes += len(bitmap.Pix)
			}
			w.invalidateImageLayouts()
			w.wakes.Invalidate()
		})
	}()
	return gfx.Bitmap{}, false
}

func decodeImage(raw json.RawMessage) gfx.Bitmap {
	var file struct {
		IsTruncated bool
		Base64      []byte
	}
	if json.Unmarshal(raw, &file) != nil || file.IsTruncated {
		return gfx.Bitmap{}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(file.Base64))
	if err != nil || cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > maxImagePixels/cfg.Height {
		return gfx.Bitmap{}
	}
	decoded, _, err := image.Decode(bytes.NewReader(file.Base64))
	if err != nil {
		return gfx.Bitmap{}
	}
	return bgra.Bitmap(decoded, nextImageID.Add(1))
}
