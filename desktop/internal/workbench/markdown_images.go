package workbench

import (
	"bytes"
	"context"
	"errors"
	"hash/fnv"
	"image"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bgra"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/webpreview"
	"github.com/vivaui/viva/gfx"
)

// The Markdown page Viva draws shows the images a file links (![alt](destination)) as Core
// resolves them (markdown.resolveReference): an image file inside the workspace, or an http or
// https address fetched through the application's proxy, the same images a web page of the file
// shows. Viva lays an image out from the bitmap the preview hands it (MarkdownStyle.Image) and
// shows the alt text until it is loaded or when it cannot be: a reference Core does not load, a
// format the standard decoders do not read (SVG among them), an image over the size limits or a
// failed download. Images are loaded off the window thread, kept for the document shown, and the
// page is laid out again as each arrives. Downloads are shared with the web pages and kept for
// all of them (webpreview.Remote).

const (
	// markdownImageTimeout bounds one download.
	markdownImageTimeout = 15 * time.Second
	// markdownImageBytes bounds what one image may take to download.
	markdownImageBytes = 16 << 20
)

// markdownImage is one image of the document shown: loading until its load ends, then
// either its bitmap or failed.
type markdownImage struct {
	bitmap  gfx.Bitmap
	loading bool
	failed  bool
	remote  bool
	cancel  context.CancelFunc
}

// markdownRemoteImagesAllowed reports whether external http/https images may be fetched in
// Markdown previews.
func (a *App) markdownRemoteImagesAllowed() bool {
	return !a.settings.DisableMarkdownRemoteImages
}

// setDisableMarkdownRemoteImages persists the Markdown network-image setting across every open
// workbench tab, cancelling in-flight loads and dropping remote bitmaps or reopening web pages
// with the new policy at once.
func (a *App) setDisableMarkdownRemoteImages(disabled bool) {
	tabs := a.openTabs()
	foundSelf := false
	for _, tab := range tabs {
		if tab == a {
			foundSelf = true
			break
		}
	}
	if !foundSelf {
		tabs = append(tabs, a)
	}
	changed := false
	for _, tab := range tabs {
		if tab.settings.DisableMarkdownRemoteImages != disabled {
			changed = true
			break
		}
	}
	if !changed {
		return
	}
	allow := !disabled
	for _, tab := range tabs {
		tab.settings.DisableMarkdownRemoteImages = disabled
		if tab.previews.remote != nil {
			tab.previews.remote.SetEnabled(allow)
		}
		tab.refreshMarkdownRemoteImages(allow)
		tab.invalidator.Invalidate()
	}
	a.saveSettings()
}

// refreshMarkdownRemoteImages drops remote/in-flight native image entries and closes open
// Markdown web pages whose image policy no longer matches allow. Leaving s.web non-nil lets
// markdownWebPage preserve the scroll line when reopening the page on the next frame.
func (a *App) refreshMarkdownRemoteImages(allow bool) {
	if a.project == nil {
		return
	}
	for _, d := range a.project.docs.list {
		if s := d.markdown; s != nil {
			s.resetRemoteImages()
			if w := s.web; w != nil && !w.entry.closed && w.remoteImages != allow {
				w.entry.close()
			}
		}
	}
}

// resetRemoteImages cancels in-flight image loads and drops cached remote/failed entries so a
// policy toggle applies immediately while keeping already-loaded local workspace bitmaps.
func (s *markdownPreviewState) resetRemoteImages() {
	s.imagesGen++
	for destination, img := range s.images {
		if img.loading || img.remote || img.failed {
			if img.cancel != nil {
				img.cancel()
				img.cancel = nil
			}
			delete(s.images, destination)
		}
	}
	s.laidRevision = -1
}

// cancelImages cancels every in-flight native image load and drops the cached map.
func (s *markdownPreviewState) cancelImages() {
	s.imagesGen++
	for _, img := range s.images {
		if img.cancel != nil {
			img.cancel()
			img.cancel = nil
		}
	}
	s.images = nil
}

// markdownImageBitmap answers the page's question for one destination of d: the bitmap when it is
// loaded, and otherwise false after starting its load.
func (a *App) markdownImageBitmap(p *project, d *document, s *markdownPreviewState, destination string) (gfx.Bitmap, bool) {
	destination = strings.TrimSpace(destination)
	if destination == "" {
		return gfx.Bitmap{}, false
	}
	if s.images == nil {
		s.images = map[string]*markdownImage{}
	}
	allowRemote := a.markdownRemoteImagesAllowed()
	if image := s.images[destination]; image != nil {
		if image.remote && !allowRemote {
			return gfx.Bitmap{}, false
		}
		return image.bitmap, !image.loading && !image.failed
	}
	kernel, ok := a.kernel.(markdownKernel)
	if !ok {
		return gfx.Bitmap{}, false
	}
	var remote *webpreview.Remote
	if allowRemote {
		remote = a.previewRemote()
	}
	reqCtx, reqCancel := context.WithCancel(p.ctx)
	image := &markdownImage{loading: true, cancel: reqCancel}
	s.images[destination] = image
	gen := s.imagesGen
	path, root := s.path, p.previewWorkspaceRoot()
	a.background(p, markdownImageTimeout, func(ctx context.Context) func(*App) {
		loadCtx, loadCancel := context.WithCancel(ctx)
		unlink := context.AfterFunc(reqCtx, loadCancel)
		defer unlink()
		defer loadCancel()
		if reqCtx.Err() != nil {
			loadCancel()
		}
		bitmap, isRemote, err := loadMarkdownImage(loadCtx, kernel, path, root, destination, remote)
		unlink()
		loadCancel()
		reqCancel()
		return func(a *App) {
			// The file may have been renamed, closed, or toggled while the image loaded.
			if d.markdown != s || s.imagesGen != gen || s.images[destination] != image {
				return
			}
			image.loading = false
			image.cancel = nil
			image.remote = isRemote
			if isRemote && !a.markdownRemoteImagesAllowed() {
				image.failed = true
				image.bitmap = gfx.Bitmap{}
				if err == nil {
					s.laidRevision = -1
				}
				return
			}
			if err != nil {
				image.failed = true
				return
			}
			image.bitmap = bitmap
			// The page makes room for the image the next time it is laid out.
			s.laidRevision = -1
		}
	})
	return gfx.Bitmap{}, false
}

// loadMarkdownImage resolves one image of a document through Core, reads or downloads it and
// decodes it. It also reports whether Core classified the destination as a remote URL.
func loadMarkdownImage(ctx context.Context, kernel markdownKernel, documentPath, workspaceRoot, destination string, remote *webpreview.Remote) (gfx.Bitmap, bool, error) {
	resolved, err := kernel.ResolveMarkdownReference(ctx, documentPath, workspaceRoot, destination, core.MarkdownResource)
	if err != nil {
		return gfx.Bitmap{}, false, err
	}
	isRemote := resolved.Kind == "remote"
	data, _, err := webpreview.LoadResource(ctx, resolved, remote)
	if err != nil {
		return gfx.Bitmap{}, isRemote, err
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(resolved.Path + "\x00" + resolved.URL))
	bitmap, err := decodeImageData(data, hash.Sum64()&0x00ffffffffffffff|0x4d00000000000000)
	return bitmap, isRemote, err
}

// downloadMarkdownImage fetches an image address for webpreview.Remote, which asks without a
// deadline; the default transport follows the application's proxy policy (netproxy).
func downloadMarkdownImage(ctx context.Context, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, markdownImageTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return nil, errors.New(response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, markdownImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > markdownImageBytes {
		return nil, errors.New("image is too large")
	}
	return data, nil
}

// decodeImageData decodes an image into premultiplied BGRA, refusing one over the viewer's
// pixel limit before decoding it.
func decodeImageData(data []byte, id uint64) (gfx.Bitmap, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width*config.Height > viewerImagePixels {
		return gfx.Bitmap{}, errors.New("image is too large to preview")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, err
	}
	return bgra.Bitmap(decoded, id), nil
}
