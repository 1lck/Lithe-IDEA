package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bgra"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"golang.org/x/image/draw"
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
	maxImages      = 48
	maxImageBytes  = 48 << 20
	maxImagePixels = 4 << 20
	// Decode a full desktop screenshot, but cache only its preview.
	maxSourcePixels     = 16 << 20
	maxPreviewPixels    = 1 << 20
	maxLocalImageBytes  = 32 << 20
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
		w.imageQueue = slices.DeleteFunc(w.imageQueue, func(job imageJob) bool { return job.remote })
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
	w.imageQueue = nil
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
		dim = image.Point{X: targetW, Y: max(targetW*9/16, 1)}
	}
	return imagePlaceholderBitmap(dim.X, dim.Y, w.paintDark), true
}

var placeholderIDs = [2]uint64{nextImageID.Add(1), nextImageID.Add(1)}

// imagePlaceholderBitmap is one pixel laid out at the size of the picture it
// stands for, so nothing moves when the picture arrives.
func imagePlaceholderBitmap(width, height int, dark bool) gfx.Bitmap {
	pix, id := []byte{0xee, 0xec, 0xea, 0xff}, placeholderIDs[0]
	if dark {
		pix, id = []byte{0x3a, 0x36, 0x33, 0xff}, placeholderIDs[1]
	}
	return gfx.Bitmap{ID: id, Width: width, Height: height, Stride: 4, Pix: pix}
}

func (w *previewWindow) cacheImageBitmap(key string, bmp gfx.Bitmap) {
	if key == "" || bmp.Width <= 0 || len(bmp.Pix) == 0 {
		return
	}
	if w.images == nil {
		w.images = make(map[string]*gfx.Bitmap)
	}
	previous := w.images[key]
	if previous == nil && len(w.images) >= maxImages {
		return
	}
	size := w.imageBytes + len(bmp.Pix)
	if previous != nil {
		size -= len(previous.Pix)
	}
	if size > maxImageBytes {
		return
	}
	w.images[key] = &bmp
	w.imageBytes = size
	w.recordImageDim(key, bmp.Width, bmp.Height)
	w.setImageState(key, imgStateReady)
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

func (w *previewWindow) invalidateImageBlockLayouts() {
	w.laidWidth = -1
	if w.live == nil || w.sourceView == nil {
		return
	}
	w.sourceView.InvalidateDocBlockLayouts(func(startLine, _ int) bool {
		b := w.flowBlock(startLine)
		return b != nil && b.hasImage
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
	if picture, ok := strings.CutPrefix(destination, pictureScheme); ok {
		src, fallback := pictureSource(picture, w.paintDark)
		width := w.imageWidths[fallback]
		key := w.imageKey(src)
		if key == "" || w.imageStates[key] == imgStateFailed {
			key = w.imageKey(fallback)
		}
		return w.queueImage(key, width)
	}
	if isRemoteHTTPURL(destination) {
		return w.previewRemoteImage(destination)
	}
	return w.queueImage(w.relativePath(destination), w.imageWidths[destination])
}

func (w *previewWindow) remoteImagesDisabled() bool {
	return w.m != nil && w.m.settings != nil && w.m.settings.get().DisableRemoteImages
}

func (w *previewWindow) imageKey(src string) string {
	if !isRemoteHTTPURL(src) {
		return w.relativePath(src)
	}
	if w.remoteImagesDisabled() {
		return ""
	}
	return src
}

func (w *previewWindow) previewRemoteImage(rawURL string) (gfx.Bitmap, bool) {
	if w.remoteImagesDisabled() {
		return gfx.Bitmap{}, false
	}
	return w.queueImage(rawURL, w.imageWidths[rawURL])
}

type imageJob struct {
	key    string
	width  int
	remote bool
	slot   *gfx.Bitmap
}

// Queued and active requests share the bounded cache. Repeated layouts
// join the same slot instead of issuing a second read.
func (w *previewWindow) queueImage(key string, width int) (gfx.Bitmap, bool) {
	if key == "" {
		return gfx.Bitmap{}, false
	}
	if width == 0 {
		width = w.imageWidths[key]
	}
	if cached := w.images[key]; cached != nil {
		if cached.Width > 0 {
			return *cached, true
		}
		if w.imageStates[key] == imgStateLoading {
			w.startQueuedImages()
			return w.loadingImagePlaceholder(key, width)
		}
		return gfx.Bitmap{}, false
	}
	if len(w.images) >= maxImages || w.imageBytes >= maxImageBytes {
		return gfx.Bitmap{}, false
	}
	if w.images == nil {
		w.images = make(map[string]*gfx.Bitmap)
	}
	job := imageJob{key: key, width: width, remote: isRemoteHTTPURL(key), slot: new(gfx.Bitmap)}
	w.images[key] = job.slot
	w.setImageState(key, imgStateLoading)
	w.imageQueue = append(w.imageQueue, job)
	w.startQueuedImages()
	return w.loadingImagePlaceholder(key, width)
}

// Keep one local read available even if every network slot is waiting
// on a slow server. Start the next download as soon as a worker finishes.
func (w *previewWindow) startQueuedImages() {
	for len(w.imageQueue) > 0 && w.loadingImages <= maxConcurrentImages {
		i := 0
		if w.loadingImages == maxConcurrentImages {
			if w.loadingLocal > 0 {
				return
			}
			i = slices.IndexFunc(w.imageQueue, func(j imageJob) bool { return !j.remote })
			if i < 0 {
				return
			}
		}
		job := w.imageQueue[i]
		w.imageQueue = slices.Delete(w.imageQueue, i, i+1)
		if w.images[job.key] != job.slot {
			continue
		}
		w.loadingImages++
		if job.remote {
			w.startRemoteImage(job)
		} else {
			w.loadingLocal++
			w.startLocalImage(job)
		}
	}
}

func (w *previewWindow) startLocalImage(job imageJob) {
	resource := map[string]string{"rootID": w.rootID, "path": job.key}
	root := w.rootPath
	go func() {
		raw, err := w.m.host().Workspace().ReadFile(w.ref, map[string]any{"resource": resource})
		var bitmap gfx.Bitmap
		reason := ""
		if err != nil {
			reason = "workspace_read_failed"
		} else {
			bitmap = decodeImage(raw, root, job.key, job.width)
			if bitmap.Width == 0 {
				reason = "decode_failed"
			}
		}
		if reason != "" {
			log.Printf("markdown: local image unavailable reason=%s", reason)
		}
		w.post(func() { w.finishImage(job, bitmap, false) })
	}()
}

func (w *previewWindow) startRemoteImage(job imageJob) {
	if w.remoteImgCtx == nil {
		w.remoteImgCtx, w.remoteImgCancel = context.WithCancel(context.Background())
	}
	ctx := w.remoteImgCtx
	fetchCtx := w.fetchRemoteImageCtx
	fetchLegacy := w.fetchRemoteImage
	go func() {
		var (
			data []byte
			err  error
		)
		switch {
		case fetchCtx != nil:
			data, _, err = fetchCtx(ctx, job.key)
		case fetchLegacy != nil:
			data, _, err = fetchLegacy(job.key)
		default:
			data, _, err = fetchRemoteImageHTTP(ctx, job.key)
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
			bitmap = decodeImageBytes(data, job.width)
			if bitmap.Width == 0 {
				reason = "decode_failed"
			}
		}
		if reason != "" && reason != "canceled" {
			log.Printf("markdown: remote image unavailable reason=%s", reason)
		}
		w.post(func() { w.finishImage(job, bitmap, ctx.Err() != nil || w.remoteImagesDisabled()) })
	}()
}

func (w *previewWindow) finishImage(job imageJob, bitmap gfx.Bitmap, canceled bool) {
	w.loadingImages--
	if !job.remote {
		w.loadingLocal--
	}
	if w.closed {
		return
	}
	if w.images[job.key] == job.slot {
		if canceled {
			delete(w.images, job.key)
			delete(w.imageStates, job.key)
		} else {
			w.setImageState(job.key, imgStateFailed)
			w.cacheImageBitmap(job.key, bitmap)
		}
	}
	// After an off/on cycle retry from the new layout, with its current policy.
	if !canceled {
		w.startQueuedImages()
	}
	w.invalidateImageBlockLayouts()
	if w.wakes != nil {
		w.wakes.Invalidate()
	}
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

func decodeImage(raw json.RawMessage, root, file string, targetW int) gfx.Bitmap {
	var reply struct {
		IsTruncated bool
		Base64      []byte
		Text        string
	}
	if json.Unmarshal(raw, &reply) != nil {
		return gfx.Bitmap{}
	}
	data := reply.Base64
	if reply.IsTruncated {
		// Only complete a read the workspace already authorized. OpenRoot also
		// confines symlinks when a file changes between the two reads.
		dir, err := os.OpenRoot(root)
		if err != nil {
			return gfx.Bitmap{}
		}
		defer dir.Close()
		f, err := dir.Open(filepath.FromSlash(file))
		if err != nil {
			return gfx.Bitmap{}
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxLocalImageBytes {
			return gfx.Bitmap{}
		}
		data, err = io.ReadAll(io.LimitReader(f, maxLocalImageBytes+1))
		if err != nil || len(data) > maxLocalImageBytes {
			return gfx.Bitmap{}
		}
	} else if len(data) == 0 {
		data = []byte(reply.Text) // SVGs are usually returned as UTF-8 text.
	}
	return decodeImageBytes(data, targetW)
}

func decodeImageBytes(data []byte, targetW int) gfx.Bitmap {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return gfx.Bitmap{}
	}
	if trimmed[0] == '<' {
		if len(trimmed) > maxRemoteImageBytes {
			return gfx.Bitmap{}
		}
		return decodeSVG(trimmed, targetW)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > maxSourcePixels/cfg.Height {
		return gfx.Bitmap{}
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}
	}
	width, height := cfg.Width, cfg.Height
	if targetW > 0 && width > targetW*imageDensity {
		width = targetW * imageDensity
		height = max(1, (cfg.Height*width+cfg.Width/2)/cfg.Width)
	}
	// Unsized screenshots share the tab cache with other images. Keep
	// roughly 1365×768 pixels at 16:9, preserving narrow, tall images too.
	limit := maxImagePixels
	if targetW == 0 {
		limit = maxPreviewPixels
	}
	if width*height > limit || max(width, height) > 8192 {
		scale := min(math.Sqrt(float64(limit)/float64(width*height)), 8192/float64(max(width, height)))
		width, height = max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))
	}
	if width != cfg.Width || height != cfg.Height {
		scaled := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), decoded, decoded.Bounds(), draw.Src, nil)
		decoded = scaled
	}
	return layoutBitmap(imageBitmap(decoded), targetW)
}

// The decoder owns this buffer. Convert it in place when it is already
// tightly packed premultiplied RGBA, including all downsampled images.
func imageBitmap(src image.Image) gfx.Bitmap {
	img, ok := src.(*image.RGBA)
	if !ok || img.Stride != img.Rect.Dx()*4 {
		return bgra.Bitmap(src, nextImageID.Add(1))
	}
	for i := 0; i+3 < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
	}
	return gfx.Bitmap{ID: nextImageID.Add(1), Version: 1, Width: img.Rect.Dx(), Height: img.Rect.Dy(), Stride: img.Stride, Pix: img.Pix}
}
