// Inline mini video player for Markdown Studio (both Split Preview and Live Preview):
// - Detects <video src="..."> / <video><source src="..."></video>, local .mp4/.mov/.webm/.m4v
//   embeds (Markdown and Obsidian ![[...]]), direct remote video URLs, and GitHub README
//   video attachments (https://github.com/user-attachments/assets/<uuid>).
// - Reserves exact inline layout space via a shared transparent placeholder bitmap in
//   MarkdownView / editorview.DocBlock, then mounts a clipped native Viva mini player
//   directly at that position with Play/Pause, seek scrubber, timecode, mute, speed, loop,
//   source-jump, and browser fallback controls.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/video"
)

const (
	videoSlotScheme          = "lithe-video://"
	videoSlotBaseW   float32 = 480
	videoSlotBaseH   float32 = 306 // 270px (16:9 stage) + 36px control bar
	videoControlBarH float32 = 36
	videoLookahead           = 8
)

type videoBlock struct {
	key         string // stable across line shifts: src + occurrence index
	src         string
	label       string
	poster      string
	line        int // 0-based file line
	endLine     int // 0-based file end line
	docBlockIdx int // index in w.doc.Blocks (-1 if unbound)
	local       bool
	isGitHub    bool
	wantLoop    bool
	wantMuted   bool
}

type videoPlayerSlot struct {
	player  *video.Player
	seek    ui.SliderState
	loading bool
	failed  bool
	errText string
	muted   bool
	loop    bool
	rate    float64
}

var (
	htmlVideoTagRe    = regexp.MustCompile(`(?is)<video\b([^>]*)>(.*?)</video>|<video\b([^>]*)/?>`)
	htmlSourceTagRe   = regexp.MustCompile(`(?i)<source\b[^>]*\bsrc\s*=\s*(?:"([^"]+)"|'([^']+)'|([^\s>]+))`)
	htmlPosterAttrRe  = regexp.MustCompile(`(?i)\bposter\s*=\s*(?:"([^"]+)"|'([^']+)'|([^\s>]+))`)
	mdVideoEmbedRe    = regexp.MustCompile(`^!\[([^\]]*)\]\(([^)]+\.(?:mp4|mov|webm|m4v)(?:\?[^)]*)?)\)$`)
	obsidianVideoRe   = regexp.MustCompile(`^!\[\[([^\]|]+?\.(?:mp4|mov|webm|m4v))(?:\|[^\]]*)?\]\]$`)
	ghVideoURLRe      = regexp.MustCompile(`^https://github\.com/user-attachments/assets/[0-9a-fA-F-]{16,}$`)
	directVideoRe     = regexp.MustCompile(`^https?://\S+\.(?:mp4|mov|webm|m4v)(?:\?\S*)?$`)
	videoPlaybackRate = [...]float64{1.0, 1.25, 1.5, 2.0, 0.5}

	videoPlaceholderOnce sync.Once
	videoPlaceholderBmp  gfx.Bitmap

	remoteVideoClient = &http.Client{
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

// videoPlaceholderBitmap returns one shared transparent bitmap matching the mini
// player's default size so MarkdownView and DocBlock reserve exact vertical space.
func videoPlaceholderBitmap() gfx.Bitmap {
	videoPlaceholderOnce.Do(func() {
		w, h := int(videoSlotBaseW), int(videoSlotBaseH)
		videoPlaceholderBmp = gfx.Bitmap{
			ID:     nextImageID.Add(1),
			Width:  w,
			Height: h,
			Stride: w * 4,
			Pix:    make([]byte, w*h*4),
		}
	})
	return videoPlaceholderBmp
}

func videoSlotSize(colW float32) (w, h float32) {
	w, h = videoSlotBaseW, videoSlotBaseH
	if colW > 0 && w > colW {
		w = colW
		h = videoSlotBaseH * colW / videoSlotBaseW
	}
	return w, h
}

func isVideoExtension(p string) bool {
	clean := p
	if idx := strings.IndexAny(clean, "?#"); idx >= 0 {
		clean = clean[:idx]
	}
	switch strings.ToLower(path.Ext(clean)) {
	case ".mp4", ".mov", ".webm", ".m4v":
		return true
	default:
		return false
	}
}

func scanVideoBlocks(source string, baseLine int) []videoBlock {
	if !containsVideoSyntax(source) {
		return nil
	}
	return videosOutsideFences(source, baseLine, scanFenceBlocks(source))
}

func videosOutsideFences(source string, baseLine int, fences []fenceBlock) []videoBlock {
	lines := splitSourceLines(source, 0)
	var out []videoBlock
	seen := make(map[string]int)
	nextKey := func(src string) string {
		n := seen[src]
		seen[src] = n + 1
		return src + "#" + strconv.Itoa(n)
	}
	for i := 0; i < len(lines); i++ {
		for len(fences) > 0 && lines[i].start >= fences[0].End {
			fences = fences[1:]
		}
		if len(fences) > 0 && lines[i].start >= fences[0].Start {
			continue
		}
		raw := lines[i].text
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if ghVideoURLRe.MatchString(trimmed) {
			out = append(out, videoBlock{
				key:         nextKey(trimmed),
				src:         trimmed,
				label:       "GitHub Video",
				line:        baseLine + i,
				endLine:     baseLine + i,
				docBlockIdx: -1,
				isGitHub:    true,
			})
			continue
		}
		if directVideoRe.MatchString(trimmed) {
			out = append(out, videoBlock{
				key:         nextKey(trimmed),
				src:         trimmed,
				label:       videoDisplayName(trimmed),
				line:        baseLine + i,
				endLine:     baseLine + i,
				docBlockIdx: -1,
			})
			continue
		}
		if sub := mdVideoEmbedRe.FindStringSubmatch(trimmed); sub != nil {
			src := strings.TrimSpace(sub[2])
			lbl := strings.TrimSpace(sub[1])
			if lbl == "" {
				lbl = videoDisplayName(src)
			}
			out = append(out, videoBlock{
				key:         nextKey(src),
				src:         src,
				label:       lbl,
				line:        baseLine + i,
				endLine:     baseLine + i,
				docBlockIdx: -1,
				local:       !isRemoteHTTPURL(src),
			})
			continue
		}
		if sub := obsidianVideoRe.FindStringSubmatch(trimmed); sub != nil {
			src := strings.TrimSpace(sub[1])
			out = append(out, videoBlock{
				key:         nextKey(src),
				src:         src,
				label:       videoDisplayName(src),
				line:        baseLine + i,
				endLine:     baseLine + i,
				docBlockIdx: -1,
				local:       !isRemoteHTTPURL(src),
			})
			continue
		}
		if strings.Contains(strings.ToLower(trimmed), "<video") {
			chunk := trimmed
			j := i
			for !strings.Contains(strings.ToLower(chunk), "</video>") && !strings.HasSuffix(trimmed, "/>") && j+1 < len(lines) && j-i < videoLookahead {
				if len(fences) > 0 && lines[j+1].start >= fences[0].Start {
					break
				}
				j++
				chunk += "\n" + strings.TrimSpace(lines[j].text)
			}
			if src := extractHTMLVideoSrc(chunk); src != "" {
				lowerChunk := strings.ToLower(chunk)
				poster := ""
				if pm := htmlPosterAttrRe.FindStringSubmatch(chunk); pm != nil {
					poster = strings.TrimSpace(firstNonEmpty(pm[1], pm[2], pm[3]))
				}
				out = append(out, videoBlock{
					key:         nextKey(src),
					src:         src,
					label:       videoDisplayName(src),
					poster:      poster,
					line:        baseLine + i,
					endLine:     baseLine + j,
					docBlockIdx: -1,
					local:       !isRemoteHTTPURL(src),
					isGitHub:    ghVideoURLRe.MatchString(src),
					wantLoop:    hasHTMLBoolAttr(lowerChunk, "loop"),
					wantMuted:   hasHTMLBoolAttr(lowerChunk, "muted"),
				})
				i = j
			}
		}
	}
	return out
}

func hasHTMLBoolAttr(lowerTag, attr string) bool {
	openEnd := strings.IndexByte(lowerTag, '>')
	if openEnd < 0 {
		openEnd = len(lowerTag)
	}
	head := lowerTag[:openEnd]
	for _, field := range strings.Fields(head) {
		clean := strings.TrimRight(field, "/>")
		if clean == attr || strings.HasPrefix(clean, attr+"=") {
			return true
		}
	}
	return false
}

func videoDisplayName(src string) string {
	clean := src
	if idx := strings.IndexAny(clean, "?#"); idx >= 0 {
		clean = clean[:idx]
	}
	base := path.Base(clean)
	if base == "" || base == "." || base == "/" {
		return src
	}
	return base
}

func extractHTMLVideoSrc(chunk string) string {
	if m := htmlSrcAttrRe.FindStringSubmatch(chunk); m != nil {
		return strings.TrimSpace(firstNonEmpty(m[1], m[2], m[3]))
	}
	if m := htmlSourceTagRe.FindStringSubmatch(chunk); m != nil {
		return strings.TrimSpace(firstNonEmpty(m[1], m[2], m[3]))
	}
	return ""
}

// bindVideoDocBlocks matches each parsed lithe-video:// block in doc to its
// corresponding videoBlock entry in document order so Split Preview can position
// each inline mini player at its exact BlockAnchorTop coordinate.
func bindVideoDocBlocks(doc *markdown.Document, videos []videoBlock) {
	for i := range videos {
		videos[i].docBlockIdx = -1
	}
	if len(videos) == 0 || doc == nil {
		return
	}
	used := make([]bool, len(videos))
	for bi := range doc.Blocks {
		for _, sp := range doc.Spans(&doc.Blocks[bi]) {
			if !strings.HasPrefix(sp.Image, videoSlotScheme) {
				continue
			}
			encoded := strings.TrimPrefix(sp.Image, videoSlotScheme)
			decoded, err := url.QueryUnescape(encoded)
			if err != nil {
				decoded = encoded
			}
			for vi := range videos {
				if !used[vi] && videos[vi].src == decoded {
					videos[vi].docBlockIdx = bi
					used[vi] = true
					break
				}
			}
			break
		}
	}
}

func (w *previewWindow) closeVideoPlayers() {
	for _, slot := range w.videoPlayers {
		if slot != nil && slot.player != nil {
			slot.player.Close()
		}
	}
	w.videoPlayers = nil
}

func (w *previewWindow) ensureVideoSlot(vb videoBlock) *videoPlayerSlot {
	if w.videoPlayers == nil {
		w.videoPlayers = make(map[string]*videoPlayerSlot)
	}
	slot := w.videoPlayers[vb.key]
	if slot == nil {
		slot = &videoPlayerSlot{
			loop:  vb.wantLoop,
			muted: vb.wantMuted,
			rate:  1.0,
		}
		w.videoPlayers[vb.key] = slot
	}
	if slot.rate <= 0 {
		slot.rate = 1.0
	}
	return slot
}

func (w *previewWindow) toggleVideoPlayback(vb videoBlock) {
	slot := w.ensureVideoSlot(vb)
	if slot.player != nil {
		if slot.player.State() == video.Failed {
			slot.player.Close()
			slot.player = nil
			slot.failed = false
			slot.errText = ""
		} else if slot.player.Playing() {
			slot.player.Pause()
			w.wakes.Invalidate()
			return
		} else {
			if slot.player.State() == video.Ended {
				slot.player.Seek(0)
			}
			slot.player.Play()
			w.wakes.Invalidate()
			return
		}
	}
	if slot.loading {
		return
	}
	slot.loading = true
	slot.failed = false
	slot.errText = ""
	w.wakes.Invalidate()

	docID := w.docID
	if w.openVideo != nil {
		hook := w.openVideo
		go func() {
			p, err := hook(vb)
			w.post(func() {
				w.finishVideoOpen(slot, docID, p, err)
			})
		}()
		return
	}
	if vb.local {
		w.openLocalVideoAsync(vb, slot, docID)
		return
	}
	w.openRemoteVideoAsync(vb, slot, docID)
}

func (w *previewWindow) finishVideoOpen(slot *videoPlayerSlot, docID string, p *video.Player, err error) {
	slot.loading = false
	if w.closed || w.docID != docID {
		if p != nil {
			p.Close()
		}
		return
	}
	if err != nil || p == nil {
		slot.failed = true
		if err != nil {
			slot.errText = err.Error()
		}
		w.wakes.Invalidate()
		return
	}
	p.Fit(video.Contain)
	p.SetLoop(slot.loop)
	p.SetMuted(slot.muted)
	p.SetRate(slot.rate)
	p.Play()
	slot.player = p
	slot.failed = false
	slot.errText = ""
	w.wakes.Invalidate()
}

func (w *previewWindow) openLocalVideoAsync(vb videoBlock, slot *videoPlayerSlot, docID string) {
	relFile := w.relativePath(vb.src)
	if relFile == "" {
		w.finishVideoOpen(slot, docID, nil, errors.New("invalid local video path"))
		return
	}
	// Prefer direct file path open inside the local workspace so large MP4/MOV
	// files stream directly via AVFoundation / Media Foundation / GStreamer.
	if w.rootPath != "" {
		absRoot, err1 := filepath.Abs(w.rootPath)
		absFile := filepath.Join(absRoot, filepath.FromSlash(relFile))
		if err1 == nil && isVideoPathInside(absRoot, absFile) {
			if info, err := os.Stat(absFile); err == nil && !info.IsDir() {
				p, err := video.Open(absFile)
				w.finishVideoOpen(slot, docID, p, err)
				return
			}
		}
	}
	if w.m == nil || w.m.host() == nil {
		w.finishVideoOpen(slot, docID, nil, errors.New("workspace unavailable"))
		return
	}
	resource := map[string]string{"rootID": w.rootID, "path": relFile}
	go func() {
		raw, err := w.m.host().Workspace().ReadFile(w.ref, map[string]any{"resource": resource})
		var data []byte
		if err == nil {
			var f struct {
				IsTruncated bool
				Base64      []byte
			}
			if json.Unmarshal(raw, &f) == nil && !f.IsTruncated {
				data = f.Base64
			}
		}
		w.post(func() {
			if w.closed || w.docID != docID {
				slot.loading = false
				return
			}
			if len(data) == 0 {
				w.finishVideoOpen(slot, docID, nil, errors.New("video file unreadable"))
				return
			}
			p, openErr := video.OpenData(data)
			w.finishVideoOpen(slot, docID, p, openErr)
		})
	}()
}

func (w *previewWindow) openRemoteVideoAsync(vb videoBlock, slot *videoPlayerSlot, docID string) {
	rawURL := vb.src
	isGitHub := vb.isGitHub
	go func() {
		playURL := rawURL
		if isGitHub {
			if resolved, err := resolveRemoteVideoURL(rawURL); err == nil && resolved != "" {
				playURL = resolved
			}
		}
		w.post(func() {
			if w.closed || w.docID != docID {
				slot.loading = false
				return
			}
			p, err := video.OpenURL(playURL)
			w.finishVideoOpen(slot, docID, p, err)
		})
	}()
}

// resolveRemoteVideoURL follows redirects (such as GitHub user-attachments/assets
// links) to the direct signed media URL so every native decoder receives the
// final stream URL cleanly.
func resolveRemoteVideoURL(rawURL string) (string, error) {
	req, err := http.NewRequest(http.MethodHead, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Lithe-Markdown-Studio/0.1")
	resp, err := remoteVideoClient.Do(req)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 400 && resp.Request != nil && resp.Request.URL != nil {
			return resp.Request.URL.String(), nil
		}
	}
	// Fallback: some CDNs disallow HEAD; request only byte 0.
	req, err = http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Lithe-Markdown-Studio/0.1")
	req.Header.Set("Range", "bytes=0-0")
	resp, err = remoteVideoClient.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", errors.New(resp.Status)
	}
	if resp.Request != nil && resp.Request.URL != nil {
		return resp.Request.URL.String(), nil
	}
	return rawURL, nil
}

// reparse already handles changed fences. Check only the edited lines here:
// unchanged neighbors in the fragment may contain entire video examples.
func (w *previewWindow) noteLiveVideoEdit(edit editorview.Edit) {
	if w.live == nil || !w.previewDirty || w.videosDirty {
		return
	}
	i := sort.Search(len(w.videos), func(i int) bool { return w.videos[i].endLine >= edit.StartLine })
	src := w.sourceView.TextSnapshot()
	last := edit.StartLine + strings.Count(edit.Text, "\n")
	changed, _ := src.Substring(src.LineStart(edit.StartLine), src.LineEnd(last))
	if i < len(w.videos) && w.videos[i].line <= edit.EndLine || containsVideoSyntax(changed) || w.followsOpenVideoTag(edit.StartLine) {
		w.videosDirty = true
		return
	}
	if delta := last - edit.EndLine; delta != 0 {
		for ; i < len(w.videos); i++ {
			w.videos[i].line += delta
			w.videos[i].endLine += delta
		}
	}
}

// An incomplete <video> may acquire its first source on a later line.
func (w *previewWindow) followsOpenVideoTag(line int) bool {
	src := w.sourceView.TextSnapshot()
	before, _ := src.Substring(src.LineStart(max(w.fmLines, line-videoLookahead)), src.LineStart(line))
	if !strings.Contains(before, "<") {
		return false
	}
	before = strings.ToLower(before)
	open := strings.LastIndex(before, "<video")
	if open <= strings.LastIndex(before, "</video>") {
		return false
	}
	// A literal <video> in a preceding code example cannot span the fence.
	b := w.flowBlock(line - strings.Count(before[open:], "\n"))
	return b == nil || b.kind != markdown.Code || b.last >= line
}

func (w *previewWindow) syncLiveVideos() {
	if !w.videosDirty || !w.previewDirty || w.live == nil {
		return
	}
	w.videosDirty = false
	src := w.sourceView.TextSnapshot()
	body, _ := src.Substring(w.fmOffset, src.Len())
	if !containsVideoSyntax(body) {
		w.videos = nil
		return
	}
	// The live index already includes all edits, including shifted lines.
	// Use the same quote-depth correction as parsedFences.
	var fences []fenceBlock
	for _, b := range w.live.blocks {
		if b.kind != markdown.Code {
			continue
		}
		start := src.LineStart(b.first) - w.fmOffset
		end := src.LineStart(b.last+1) - w.fmOffset
		fences = append(fences, fenceBlock{Start: start, End: end, Line: b.first - w.fmLines + 1})
		if b.quote > 0 && correctQuotedFence(body, &fences[len(fences)-1], b.quote) {
			fences = resumeFences(body, fences)
			break
		}
	}
	w.videos = videosOutsideFences(body, w.fmLines, fences)
}

// declarePreviewVideoPlayers mounts interactive inline mini video players at
// their exact document positions inside Split Preview's clipped canvas Stack.
func (w *previewWindow) declarePreviewVideoPlayers(look windowLook) {
	if !w.loaded || w.laidSeq != w.docSeq || len(w.videos) == 0 || w.area.Width <= 0 || w.contentW <= 0 {
		return
	}
	localX := w.contentX - w.area.X
	pw, ph := videoSlotSize(w.contentW)
	for _, vb := range w.videos {
		if vb.docBlockIdx < 0 {
			continue
		}
		top, ok := w.view.BlockAnchorTop(vb.docBlockIdx)
		if !ok {
			continue
		}
		localY := previewPadding + top - w.scroll
		if localY+ph < -2 || localY > w.area.Height+2 {
			continue
		}
		w.declareInlineVideoPlayer(vb, localX, localY, pw, ph, look, false)
	}
}

// declareLiveVideoPlayers mounts interactive inline mini video players in-place
// over rendered video DocBlocks inside Live Preview's clipped source Stack.
func (w *previewWindow) declareLiveVideoPlayers(look windowLook) {
	v := w.sourceView
	if w.mode != modePreview || v == nil || w.live == nil || w.liveTooLarge() || w.sourceArea.Width < 180 {
		return
	}
	w.syncLiveVideos()
	if len(w.videos) == 0 {
		return
	}
	firstVis, lastVis, ok := v.VisibleLineRange()
	if !ok {
		return
	}
	textLeft := v.TextLeft()
	if textLeft <= 0 {
		return
	}
	localX := textLeft - w.sourceArea.X
	colW := max(w.sourceArea.Right()-textLeft-12, 160)
	pw, ph := videoSlotSize(colW)
	for _, vb := range w.videos {
		if vb.endLine < firstVis || vb.line > lastVis {
			continue
		}
		if !v.DocBlockRendered(vb.line) {
			continue
		}
		localY := v.LineTop(vb.line) - w.sourceArea.Y
		if localY+ph < -2 || localY > w.sourceArea.Height+2 {
			continue
		}
		w.declareInlineVideoPlayer(vb, localX, localY, pw, ph, look, true)
	}
}

func (w *previewWindow) declareInlineVideoPlayer(vb videoBlock, left, top, width, height float32, look windowLook, liveMode bool) {
	c := look.Colors
	slot := w.ensureVideoSlot(vb)
	p := slot.player
	playing := p != nil && p.Playing()
	var state video.State
	if p != nil {
		state = p.State()
	}
	stageH := max(height-videoControlBarH, 80)
	stageBg := c.Panel.Mix(gfx.RGB(0, 0, 0), 0.72)
	overlayInk := gfx.RGB(0xf5, 0xf7, 0xfc)
	overlayInkMuted := gfx.RGBA(0xf5, 0xf7, 0xfc, 0.75)
	overlayBorder := gfx.RGBA(0xf5, 0xf7, 0xfc, 0.28)
	overlayPillBg := gfx.RGBA(0x14, 0x17, 0x1f, 0.78)

	kindLabel := tr(w.lang, "video.remoteLabel")
	if vb.isGitHub {
		kindLabel = tr(w.lang, "video.githubLabel")
	} else if vb.local {
		kindLabel = tr(w.lang, "video.localLabel")
	}

	ui.Key("inline-video-" + vb.key)
	ui.Column().Absolute().Left(left).Top(top).Size(width, height).
		Radius(8).Background(c.Panel).Border(1, c.Line).Clip().Children(func() {
		// Video viewport stage (16:9 letterboxed).
		ui.Stack().FillWidth().Height(stageH).Background(stageBg).Clip().Children(func() {
			if p != nil {
				video.View(vb.label, p).Fill()
			} else if vb.poster != "" {
				if bmp, ok := w.previewImage(vb.poster); ok && bmp.Width > 0 && bmp.Height > 0 {
					ui.Slot().Fill().Draw(func(dc *ui.DrawContext) {
						drawPosterBitmap(dc.Canvas, dc.Rect, bmp)
					})
				}
			}

			// Clickable stage surface toggles play/pause.
			ui.Part("video-stage")
			stageBtn := ui.ButtonBase(vb.label).Absolute().Inset(0).
				Hover(ui.Look{}.Background(gfx.RGBA(0, 0, 0, 0.08)))
			if stageBtn.Clicked() {
				w.toggleVideoPlayback(vb)
			}

			// Top-left subtle info badge while idle or paused.
			if !playing {
				ui.Row().Absolute().Left(10).Top(10).MaxWidth(max(width-20, 80)).
					Height(24).PadSides(0, 8, 0, 8).Gap(6).Items(ui.Center).
					Radius(6).Background(overlayPillBg).Children(func() {
					ui.Text(kindLabel).FontSize(11).Weight(gfx.WeightMedium).Color(overlayInk).Shrink(0)
					if sub := videoBadgeSubtitle(vb); sub != "" {
						ui.Text(sub).FontSize(11).Color(overlayInkMuted).Ellipsis().Shrink(1)
					}
				})
			}

			// Center state indicator: Loading / Buffering / Failed / Play button.
			switch {
			case slot.loading || (p != nil && (state == video.Loading || state == video.Buffering)):
				statusKey := "video.loading"
				if p != nil && state == video.Buffering {
					statusKey = "video.buffering"
				}
				ui.Column().Absolute().Inset(0).Center().Children(func() {
					ui.Row().Height(30).PadSides(0, 12, 0, 10).Gap(6).Items(ui.Center).
						Radius(15).Background(overlayPillBg).Children(func() {
						ui.Icon(icons.LoaderCircle).Size(14, 14).Color(overlayInk)
						ui.Text(tr(w.lang, statusKey)).FontSize(12).Weight(gfx.WeightMedium).Color(overlayInk)
					})
				})
			case slot.failed || (p != nil && state == video.Failed):
				ui.Column().Absolute().Inset(0).Center().Pad(16).Gap(8).Children(func() {
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						ui.Icon(icons.CircleAlert).Size(15, 15).Color(overlayInk)
						ui.Text(tr(w.lang, "video.unsupported")).FontSize(12).Color(overlayInk)
					})
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Part("video-retry")
						retryLabel := tr(w.lang, "video.retry")
						retryBtn := ui.ButtonBase(retryLabel).Height(26).PadX(10).Center().Radius(5).
							Background(overlayPillBg).Border(1, overlayBorder).
							Hover(ui.Look{}.Background(c.Accent))
						retryBtn.Children(func() {
							ui.Text(retryLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(overlayInk)
						})
						if retryBtn.Clicked() {
							w.toggleVideoPlayback(vb)
						}
						if !vb.local {
							ui.Part("video-fallback-open")
							openLabel := tr(w.lang, "video.openBrowser")
							openBtn := ui.ButtonBase(openLabel).Height(26).PadX(10).Center().Radius(5).
								Background(c.Accent).
								Hover(ui.Look{}.Background(c.Accent.Mix(overlayInk, 0.14)))
							openBtn.Children(func() {
								ui.Row().Gap(4).Items(ui.Center).Children(func() {
									ui.Icon(icons.ExternalLink).Size(12, 12).Color(overlayInk)
									ui.Text(openLabel).FontSize(11.5).Weight(gfx.WeightMedium).Color(overlayInk)
								})
							})
							if openBtn.Clicked() {
								if err := app.OpenURL(vb.src); err != nil {
									w.m.notifyError(w.ref, tr(w.lang, "preview.linkFailed"))
								}
							}
						}
					})
				})
			case !playing:
				ui.Column().Absolute().Inset(0).Center().Children(func() {
					ui.Part("video-center-play")
					playBtn := ui.ButtonBase(tr(w.lang, "video.play")).Size(44, 44).Center().Radius(22).
						Background(c.Accent).
						Hover(ui.Look{}.Background(c.Accent.Mix(overlayInk, 0.16))).
						Focus(ui.Look{}.Ring(2, overlayInk)).
						Tooltip(tr(w.lang, "video.play"))
					playBtn.Children(func() {
						ui.Icon(icons.Play).Size(18, 18).Color(overlayInk)
					})
					if playBtn.Clicked() {
						w.toggleVideoPlayback(vb)
					}
				})
			}
		})

		// Compact bottom player control bar (IDEA / HTML5 style).
		ui.Row().FillWidth().Height(1).Background(c.Line)
		w.declareVideoControlBar(vb, slot, width, look, liveMode)
	})
}

func (w *previewWindow) declareVideoControlBar(vb videoBlock, slot *videoPlayerSlot, width float32, look windowLook, liveMode bool) {
	c := look.Colors
	p := slot.player
	playing := p != nil && p.Playing()
	var pos, dur time.Duration
	if p != nil {
		pos = p.Position()
		dur = p.Duration()
	}

	ui.Row().FillWidth().Height(videoControlBarH-1).PadSides(0, 8, 0, 8).Gap(6).Items(ui.Center).Children(func() {
		// Play / Pause toggle.
		playLabel := tr(w.lang, "video.play")
		playIcon := icons.Play
		if playing {
			playLabel = tr(w.lang, "video.pause")
			playIcon = icons.Pause
		}
		if w.codeButton("video-toggle", playLabel, playIcon, playing, false, look).Clicked() {
			w.toggleVideoPlayback(vb)
		}

		// Seek timeline slider.
		durSec := float32(dur.Seconds())
		sliderMax := durSec
		if sliderMax <= 0 {
			sliderMax = 1
		}
		if !slot.seek.Dragging() {
			if durSec > 0 {
				slot.seek.Value = min(max(float32(pos.Seconds()), 0), durSec)
			} else {
				slot.seek.Value = 0
			}
		}
		ui.Part("video-seek")
		slider := ui.Slider(&slot.seek).Range(0, sliderMax).Grow(1).Label(tr(w.lang, "video.seek")).Disabled(p == nil || durSec <= 0)
		if slider.Changed() && p != nil && durSec > 0 {
			p.Seek(time.Duration(float64(slot.seek.Value) * float64(time.Second)))
		}

		// Timecode (0:00 / 0:00).
		if width >= 300 {
			ui.Text(formatVideoClock(pos) + " / " + formatVideoClock(dur)).
				Mono().FontSize(11).Color(c.Subtle).Shrink(0)
		}

		// Mute / Unmute toggle.
		if width >= 360 {
			muteLabel := tr(w.lang, "video.mute")
			muteText := tr(w.lang, "video.soundOn")
			if slot.muted {
				muteLabel = tr(w.lang, "video.unmute")
				muteText = tr(w.lang, "video.soundOff")
			}
			ui.Part("video-mute")
			muteBtn := ui.ButtonBase(muteLabel).Height(22).PadX(6).Shrink(0).Center().Radius(4).
				Hover(ui.Look{}.Background(c.Hover)).
				Focus(ui.Look{}.Ring(2, c.Accent)).
				Tooltip(muteLabel)
			ink := c.Subtle
			if slot.muted {
				muteBtn = muteBtn.Background(c.Active)
				ink = c.Text
			}
			muteBtn.Children(func() {
				ui.Text(muteText).FontSize(11).Weight(gfx.WeightMedium).Color(ink)
			})
			if muteBtn.Clicked() {
				slot.muted = !slot.muted
				if p != nil {
					p.SetMuted(slot.muted)
				}
				w.wakes.Invalidate()
			}
		}

		// Playback speed cycle (1x -> 1.25x -> 1.5x -> 2x -> 0.5x).
		if width >= 410 {
			speedLabel := tr(w.lang, "video.speed")
			speedText := formatVideoRate(slot.rate)
			ui.Part("video-rate")
			rateBtn := ui.ButtonBase(speedLabel).Height(22).PadX(6).Shrink(0).Center().Radius(4).
				Hover(ui.Look{}.Background(c.Hover)).
				Focus(ui.Look{}.Ring(2, c.Accent)).
				Tooltip(speedLabel)
			ink := c.Subtle
			if slot.rate != 1.0 {
				rateBtn = rateBtn.Background(c.Active)
				ink = c.Text
			}
			rateBtn.Children(func() {
				ui.Text(speedText).Mono().FontSize(11).Weight(gfx.WeightMedium).Color(ink)
			})
			if rateBtn.Clicked() {
				slot.rate = nextVideoRate(slot.rate)
				if p != nil {
					p.SetRate(slot.rate)
				}
				w.wakes.Invalidate()
			}
		}

		// Loop toggle.
		if width >= 340 {
			if w.codeButton("video-loop", tr(w.lang, "video.loop"), icons.RotateCcw, slot.loop, false, look).Clicked() {
				slot.loop = !slot.loop
				if p != nil {
					p.SetLoop(slot.loop)
				}
				w.wakes.Invalidate()
			}
		}

		// Edit raw source line in Live Preview.
		if liveMode && !w.readOnly {
			if w.codeButton("video-edit", tr(w.lang, "video.editSource"), icons.Pencil, false, false, look).Clicked() {
				w.ensureSourceEditor().GoToLine(vb.line + 1)
				w.focusSource = true
				w.wakes.Invalidate()
			}
		}

		// Open remote/GitHub video in external browser.
		if !vb.local {
			if w.codeButton("video-open", tr(w.lang, "video.openBrowser"), icons.ExternalLink, false, false, look).Clicked() {
				if err := app.OpenURL(vb.src); err != nil {
					w.m.notifyError(w.ref, tr(w.lang, "preview.linkFailed"))
				}
			}
		}
	})
}

func videoBadgeSubtitle(vb videoBlock) string {
	if vb.isGitHub && vb.label == "GitHub Video" {
		base := path.Base(vb.src)
		if len(base) > 12 {
			return base[:8] + "…"
		}
		return base
	}
	return vb.label
}

func formatVideoClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Round(time.Second) / time.Second)
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, (sec%3600)/60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func formatVideoRate(rate float64) string {
	if rate <= 0 {
		rate = 1.0
	}
	if rate == float64(int(rate)) {
		return fmt.Sprintf("%dx", int(rate))
	}
	return fmt.Sprintf("%.3gx", rate)
}

func nextVideoRate(cur float64) float64 {
	for i, r := range videoPlaybackRate {
		if r == cur {
			return videoPlaybackRate[(i+1)%len(videoPlaybackRate)]
		}
	}
	return 1.0
}

func isVideoPathInside(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	if realRoot, err1 := filepath.EvalSymlinks(root); err1 == nil {
		if realTarget, err2 := filepath.EvalSymlinks(target); err2 == nil {
			rrel, err3 := filepath.Rel(realRoot, realTarget)
			if err3 != nil || rrel == ".." || strings.HasPrefix(rrel, ".."+string(filepath.Separator)) || filepath.IsAbs(rrel) {
				return false
			}
		}
	}
	return true
}

func drawPosterBitmap(canvas *gfx.Canvas, bounds gfx.Rect, bmp gfx.Bitmap) {
	if bmp.Width <= 0 || bmp.Height <= 0 || bounds.Width <= 0 || bounds.Height <= 0 {
		return
	}
	scaleX := bounds.Width / float32(bmp.Width)
	scaleY := bounds.Height / float32(bmp.Height)
	scale := min(scaleX, scaleY)
	w := float32(bmp.Width) * scale
	h := float32(bmp.Height) * scale
	dst := gfx.Rect{
		X:      bounds.X + (bounds.Width-w)*0.5,
		Y:      bounds.Y + (bounds.Height-h)*0.5,
		Width:  w,
		Height: h,
	}
	canvas.DrawBitmap(bmp, dst)
}
