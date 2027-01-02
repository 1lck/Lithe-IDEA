package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bgra"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	_ "golang.org/x/image/webp"
)

// Viva keeps the label but drops non-web destinations. Match spans in source
// order within each cell/block: identical labels can point at different files.
func (w *previewWindow) restoreWorkspaceLinks(doc *markdown.Document, source string) {
	if !strings.Contains(source, "](") {
		return
	}
	restore := func(raw string, spans []markdown.Span) {
		for i, s := range spans {
			if s.Text == "" {
				continue
			}
			at := strings.Index(raw, s.Text)
			if at < 0 {
				return
			}
			rest := raw[at+len(s.Text):]
			if at > 0 && raw[at-1] == '[' && strings.HasPrefix(rest, "](") {
				if n := linkEnd(rest[2:]); n >= 0 {
					dest := workspaceLinkDestination(rest[2 : 2+n])
					rest = rest[3+n:]
					if s.Image == "" && s.Link == "" && s.Style&markdown.Mono == 0 && (strings.HasPrefix(dest, "#") || w.relativePath(dest) != "") {
						spans[i].Link = dest
					}
				}
			}
			raw = rest
		}
	}
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		raw := source[b.Start:b.End]
		if !strings.Contains(raw, "](") {
			continue
		}
		if b.Kind != markdown.Table {
			restore(raw, doc.Spans(b))
			continue
		}
		ranges := tableRanges(strings.TrimRight(raw, "\r\n"), b.Columns)
		cells := doc.Cells(b)
		if len(ranges) != len(cells) {
			continue
		}
		for j, c := range cells {
			r := ranges[j]
			restore(raw[r.start:r.end], doc.CellSpans(c))
		}
	}
}

// Keep only the destination of a parsed link. An optional title is not
// part of the path or fragment. URL decoding belongs to relativePath.
func workspaceLinkDestination(raw string) string {
	dest := linkDestinationSource(raw)
	if strings.HasPrefix(dest, "<") {
		return dest[1 : len(dest)-1]
	}
	return dest
}

// Keep the angle brackets when selecting the source for editing. The title
// belongs to the link and survives a change of destination.
func linkDestinationSource(raw string) string {
	raw = strings.TrimSpace(raw)
	if inner, ok := strings.CutPrefix(raw, "<"); ok {
		dest, _, closed := strings.Cut(inner, ">")
		if !closed {
			return ""
		}
		return raw[:len(dest)+2]
	}
	if i := strings.IndexAny(raw, " \t"); i >= 0 {
		title := strings.TrimSpace(raw[i:])
		if len(title) >= 2 && ((title[0] == '"' && title[len(title)-1] == '"') ||
			(title[0] == '\'' && title[len(title)-1] == '\'') ||
			(title[0] == '(' && title[len(title)-1] == ')')) {
			return raw[:i]
		}
	}
	return raw
}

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
			w.syncPreview()
			w.jumpAnchor(link.Fragment)
			return
		}
		file := w.relativePath(destination)
		if file == "" {
			return
		}
		if file == w.path && link.Fragment != "" {
			w.syncPreview()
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
	maxImages           = 48
	maxImageBytes       = 48 << 20
	maxImagePixels      = 4 << 20
	maxRemoteImageBytes = 8 << 20
	maxConcurrentImages = 4
)

var (
	nextImageID       atomic.Uint64
	remoteImageClient = &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return errors.New("unsupported redirect scheme")
			}
			return nil
		},
	}
)

type imageLoadState uint8

const (
	imgStateUnknown imageLoadState = iota
	imgStateLoading
	imgStateReady
	imgStateFailed
)

func (w *previewWindow) setImageState(key string, state imageLoadState) {
	if w.imageStates == nil {
		w.imageStates = make(map[string]imageLoadState)
	}
	w.imageStates[key] = state
}

func (w *previewWindow) cancelRemoteImages() {
	if w.remoteImgCancel != nil {
		w.remoteImgCancel()
		w.remoteImgCancel = nil
	}
	w.remoteImgCtx = nil
}

// applyRemoteImagePolicy updates an open window immediately when the remote
// image setting changes: disabling cancels in-flight fetches, drops cached
// remote bitmaps while keeping local images, and relayouts both preview and
// live-editing views.
func (w *previewWindow) applyRemoteImagePolicy(disabled bool) {
	if disabled {
		w.cancelRemoteImages()
		for key, bmp := range w.images {
			if isRemoteHTTPURL(key) {
				if bmp != nil {
					w.imageBytes = max(0, w.imageBytes-len(bmp.Pix))
				}
				delete(w.images, key)
			}
		}
		for key := range w.imageStates {
			if isRemoteHTTPURL(key) {
				delete(w.imageStates, key)
			}
		}
	} else {
		for key, st := range w.imageStates {
			if isRemoteHTTPURL(key) && st == imgStateFailed {
				delete(w.imageStates, key)
				delete(w.images, key)
			}
		}
	}
	w.invalidateImageLayouts()
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) resetImages() {
	w.cancelRemoteImages()
	w.images = nil
	w.imageStates = nil
	w.imageBytes = 0
	w.invalidateImageLayouts()
}

func (w *previewWindow) recordImageDim(key string, width, height int) {
	if key == "" || width <= 0 || height <= 0 {
		return
	}
	if w.imageDims == nil {
		w.imageDims = make(map[string]image.Point)
	}
	if len(w.imageDims) >= maxImages*2 {
		if _, exists := w.imageDims[key]; !exists {
			return
		}
	}
	w.imageDims[key] = image.Point{X: width, Y: height}
}

func (w *previewWindow) loadingImagePlaceholder(key string, targetW int) (gfx.Bitmap, bool) {
	dim := w.imageDims[key]
	if dim.X <= 0 || dim.Y <= 0 {
		if targetW <= 0 {
			return gfx.Bitmap{}, false
		}
		dim = image.Point{X: min(targetW, 800), Y: min(max(32, targetW*9/16), 450)}
	}
	return imagePlaceholderBitmap(dim.X, dim.Y, w.around.dark()), true
}

func imagePlaceholderBitmap(width, height int, dark bool) gfx.Bitmap {
	w := min(max(width, 16), 800)
	h := min(max(height, 16), 600)
	pix := make([]byte, w*h*4)
	var b, g, r, a byte = 0xe8, 0xe4, 0xe0, 0x90
	var bb, bg, br, ba byte = 0xd2, 0xce, 0xca, 0xc0
	if dark {
		b, g, r, a = 0x36, 0x33, 0x30, 0xa0
		bb, bg, br, ba = 0x4c, 0x48, 0x44, 0xc8
	}
	for y := range h {
		edgeY := y == 0 || y == h-1
		row := y * w * 4
		for x := range w {
			off := row + x*4
			if edgeY || x == 0 || x == w-1 {
				pix[off], pix[off+1], pix[off+2], pix[off+3] = bb, bg, br, ba
			} else {
				pix[off], pix[off+1], pix[off+2], pix[off+3] = b, g, r, a
			}
		}
	}
	return gfx.Bitmap{
		ID:     nextImageID.Add(1),
		Width:  w,
		Height: h,
		Stride: w * 4,
		Pix:    pix,
	}
}

func (w *previewWindow) cacheImageBitmap(key string, bmp gfx.Bitmap) {
	if key == "" || bmp.Width <= 0 || len(bmp.Pix) == 0 {
		return
	}
	if w.images == nil {
		w.images = make(map[string]*gfx.Bitmap)
	}
	if len(w.images) >= maxImages || w.imageBytes+len(bmp.Pix) > maxImageBytes {
		return
	}
	slot := new(gfx.Bitmap)
	*slot = bmp
	w.images[key] = slot
	w.imageBytes += len(bmp.Pix)
	w.recordImageDim(key, bmp.Width, bmp.Height)
}

func (w *previewWindow) invalidateImageLayouts() {
	w.laidWidth = -1
	if w.live != nil && w.sourceView != nil {
		w.sourceView.InvalidateDocBlockLayouts(nil)
	}
}

func (w *previewWindow) invalidateCodeBlockLayouts() {
	w.laidWidth = -1
	if w.live == nil || w.sourceView == nil {
		return
	}
	w.sourceView.InvalidateDocBlockLayouts(func(startLine, _ int) bool {
		b := w.flowBlock(startLine)
		return b != nil && b.kind == markdown.Code
	})
}

func (w *previewWindow) invalidateImageBlockLayouts(dest string) {
	w.laidWidth = -1
	if w.live == nil || w.sourceView == nil {
		return
	}
	src := w.sourceView.TextSnapshot()
	w.sourceView.InvalidateDocBlockLayouts(func(startLine, endLine int) bool {
		if startLine < 0 || endLine >= src.LineCount() || startLine > endLine {
			return true
		}
		from, to := src.LineStart(startLine), src.LineEnd(endLine)
		if to-from > maxLiveBlockBytes {
			return false
		}
		text, _ := src.Substring(from, to)
		if dest != "" && strings.Contains(text, dest) {
			return true
		}
		return strings.Contains(text, "![") || strings.Contains(text, "<img") || strings.Contains(text, "<IMG")
	})
}

func (w *previewWindow) invalidateTechnicalBlockLayouts(kind string) {
	w.laidWidth = -1
	if w.live == nil || w.sourceView == nil {
		return
	}
	src := w.sourceView.TextSnapshot()
	w.sourceView.InvalidateDocBlockLayouts(func(startLine, endLine int) bool {
		b := w.flowBlock(startLine)
		if b == nil {
			return true
		}
		switch kind {
		case "mermaid":
			return b.kind == markdown.Code
		case "math":
			if b.kind == markdown.Code {
				return true
			}
			if b.kind != markdown.Paragraph {
				return false
			}
		}
		if startLine < 0 || endLine >= src.LineCount() || startLine > endLine {
			return true
		}
		from, to := src.LineStart(startLine), src.LineEnd(endLine)
		if to-from > maxLiveBlockBytes {
			return false
		}
		text, _ := src.Substring(from, to)
		return strings.Contains(text, "$")
	})
}

func isRemoteHTTPURL(dest string) bool {
	u, err := url.Parse(strings.TrimSpace(dest))
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

func (w *previewWindow) previewImage(destination string) (gfx.Bitmap, bool) {
	if strings.HasPrefix(destination, technicalScheme) {
		return w.technicalImage(destination)
	}
	if strings.HasPrefix(destination, videoSlotScheme) {
		return videoPlaceholderBitmap(), true
	}
	if isRemoteHTTPURL(destination) {
		return w.previewRemoteImage(destination)
	}
	file := w.relativePath(destination)
	if file == "" {
		// Only bounded image slots own state, not intermediate paths typed by the user.
		return gfx.Bitmap{}, false
	}
	targetW := w.imageWidths[destination]
	if targetW == 0 {
		targetW = w.imageWidths[file]
	}
	if cached := w.images[file]; cached != nil {
		if cached.Width > 0 {
			return *cached, true
		}
		if w.imageStates[file] == imgStateLoading {
			return w.loadingImagePlaceholder(file, targetW)
		}
		return gfx.Bitmap{}, false
	}
	if len(w.images) >= maxImages || w.imageBytes >= maxImageBytes || w.loadingImages >= maxConcurrentImages {
		return gfx.Bitmap{}, false
	}
	if w.images == nil {
		w.images = make(map[string]*gfx.Bitmap)
	}
	slot := new(gfx.Bitmap)
	w.images[file] = slot
	w.setImageState(file, imgStateLoading)
	w.loadingImages++
	resource := map[string]string{"rootID": w.rootID, "path": file}
	go func() {
		raw, err := w.m.host().Workspace().ReadFile(w.ref, map[string]any{"resource": resource})
		var bitmap gfx.Bitmap
		reason := ""
		if err != nil {
			reason = "workspace_read_failed"
		} else {
			bitmap = decodeImage(raw, targetW)
			if bitmap.Width == 0 {
				reason = "decode_failed"
			}
		}
		if reason != "" {
			log.Printf("markdown: local image unavailable reason=%s", reason)
		}
		w.post(func() {
			w.loadingImages--
			if w.closed {
				return
			}
			if w.images[file] == slot {
				if bitmap.Width > 0 && w.imageBytes+len(bitmap.Pix) <= maxImageBytes {
					*slot = bitmap
					w.imageBytes += len(bitmap.Pix)
					w.recordImageDim(file, bitmap.Width, bitmap.Height)
					w.setImageState(file, imgStateReady)
				} else {
					w.setImageState(file, imgStateFailed)
				}
			}
			w.invalidateImageBlockLayouts(destination)
			w.wakes.Invalidate()
		})
	}()
	return w.loadingImagePlaceholder(file, targetW)
}

func (w *previewWindow) previewRemoteImage(rawURL string) (gfx.Bitmap, bool) {
	if w.m != nil && w.m.settings != nil && w.m.settings.get().DisableRemoteImages {
		return gfx.Bitmap{}, false
	}
	targetW := w.imageWidths[rawURL]
	if cached := w.images[rawURL]; cached != nil {
		if cached.Width > 0 {
			return *cached, true
		}
		if w.imageStates[rawURL] == imgStateLoading {
			return w.loadingImagePlaceholder(rawURL, targetW)
		}
		return gfx.Bitmap{}, false
	}
	if len(w.images) >= maxImages || w.imageBytes >= maxImageBytes || w.loadingImages >= maxConcurrentImages {
		return gfx.Bitmap{}, false
	}
	if w.images == nil {
		w.images = make(map[string]*gfx.Bitmap)
	}
	if w.remoteImgCtx == nil {
		w.remoteImgCtx, w.remoteImgCancel = context.WithCancel(context.Background())
	}
	ctx := w.remoteImgCtx
	slot := new(gfx.Bitmap)
	w.images[rawURL] = slot
	w.setImageState(rawURL, imgStateLoading)
	w.loadingImages++
	fetchCtx := w.fetchRemoteImageCtx
	fetchLegacy := w.fetchRemoteImage
	go func() {
		var (
			data        []byte
			contentType string
			err         error
		)
		switch {
		case fetchCtx != nil:
			data, contentType, err = fetchCtx(ctx, rawURL)
		case fetchLegacy != nil:
			data, contentType, err = fetchLegacy(rawURL)
		default:
			data, contentType, err = fetchRemoteImageHTTP(ctx, rawURL)
		}
		var bitmap gfx.Bitmap
		reason := ""
		if ctx.Err() != nil {
			reason = "canceled"
		} else if err != nil {
			reason = "fetch_failed"
		} else if len(data) == 0 {
			reason = "empty_response"
		} else {
			bitmap = decodeImageBytes(data, contentType, rawURL, targetW)
			if bitmap.Width == 0 {
				reason = "decode_failed"
			}
		}
		if reason != "" && reason != "canceled" {
			log.Printf("markdown: remote image unavailable reason=%s", reason)
		}
		w.post(func() {
			w.loadingImages--
			if w.closed || ctx.Err() != nil || (w.m != nil && w.m.settings != nil && w.m.settings.get().DisableRemoteImages) {
				if w.images[rawURL] == slot {
					delete(w.images, rawURL)
					delete(w.imageStates, rawURL)
				}
				// A quick off/on cycle can leave the new layout waiting for a
				// slot still held by a canceled request. Retry when one opens.
				if !w.closed && w.loadingImages == maxConcurrentImages-1 {
					w.invalidateImageBlockLayouts(rawURL)
					if w.wakes != nil {
						w.wakes.Invalidate()
					}
				}
				return
			}
			if w.images[rawURL] == slot {
				if bitmap.Width > 0 && w.imageBytes+len(bitmap.Pix) <= maxImageBytes {
					*slot = bitmap
					w.imageBytes += len(bitmap.Pix)
					w.recordImageDim(rawURL, bitmap.Width, bitmap.Height)
					w.setImageState(rawURL, imgStateReady)
				} else {
					w.setImageState(rawURL, imgStateFailed)
				}
			}
			w.invalidateImageBlockLayouts(rawURL)
			w.wakes.Invalidate()
		})
	}()
	return w.loadingImagePlaceholder(rawURL, targetW)
}

func fetchRemoteImageHTTP(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Lithe-Markdown-Studio/0.1")
	req.Header.Set("Accept", "image/webp,image/png,image/jpeg,image/gif,image/svg+xml,*/*;q=0.5")
	resp, err := remoteImageClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", errors.New(resp.Status)
	}
	limited := io.LimitReader(resp.Body, maxRemoteImageBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil || len(data) > maxRemoteImageBytes {
		return nil, "", errors.New("image too large")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func decodeImage(raw json.RawMessage, targetW int) gfx.Bitmap {
	var file struct {
		IsTruncated bool
		Base64      []byte
	}
	if json.Unmarshal(raw, &file) != nil || file.IsTruncated {
		return gfx.Bitmap{}
	}
	return decodeImageBytes(file.Base64, "", "", targetW)
}

func decodeImageBytes(data []byte, contentType, srcURL string, targetW int) gfx.Bitmap {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return gfx.Bitmap{}
	}
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "svg") || bytes.HasPrefix(trimmed, []byte("<svg")) ||
		(bytes.HasPrefix(trimmed, []byte("<?xml")) && bytes.Contains(trimmed[:min(len(trimmed), 256)], []byte("<svg"))) {
		return decodeSVGBadge(trimmed, srcURL, targetW)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > maxImagePixels/cfg.Height {
		return gfx.Bitmap{}
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}
	}
	if targetW > 0 && cfg.Width > targetW*imageDensity {
		decoded = downscaleNearestBox(decoded, targetW*imageDensity)
	}
	return layoutBitmap(bgra.Bitmap(decoded, nextImageID.Add(1)), targetW)
}

// downscaleNearestBox shrinks an image proportionally to dstW pixels wide so
// explicit HTML <img width="112"> / <img width="280"> attributes display cleanly.
func downscaleNearestBox(src image.Image, dstW int) image.Image {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || srcW <= dstW {
		return src
	}
	dstH := max(1, (srcH*dstW+srcW/2)/srcW)
	rgba := image.NewRGBA(image.Rect(0, 0, srcW, srcH))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	out := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy0 := y * srcH / dstH
		sy1 := max(sy0+1, (y+1)*srcH/dstH)
		for x := 0; x < dstW; x++ {
			sx0 := x * srcW / dstW
			sx1 := max(sx0+1, (x+1)*srcW/dstW)
			var r, g, bl, a uint32
			var n uint32
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					off := sy*rgba.Stride + sx*4
					r += uint32(rgba.Pix[off])
					g += uint32(rgba.Pix[off+1])
					bl += uint32(rgba.Pix[off+2])
					a += uint32(rgba.Pix[off+3])
					n++
				}
			}
			if n > 0 {
				doff := y*out.Stride + x*4
				out.Pix[doff] = byte(r / n)
				out.Pix[doff+1] = byte(g / n)
				out.Pix[doff+2] = byte(bl / n)
				out.Pix[doff+3] = byte(a / n)
			}
		}
	}
	return out
}
