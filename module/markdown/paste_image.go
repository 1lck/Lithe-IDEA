package main

import (
	"errors"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/vivaui/viva/app"
)

const (
	imagePasteModeObsidian = "obsidian"
	imagePasteModeCustom   = "custom"

	imageSyntaxMarkdown = "markdown"
	imageSyntaxWikilink = "wikilink"

	defaultCustomImageDir = "assets"
)

func normalizeImagePasteMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case imagePasteModeCustom:
		return imagePasteModeCustom
	default:
		return imagePasteModeObsidian
	}
}

func normalizeImagePasteSyntax(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case imageSyntaxWikilink:
		return imageSyntaxWikilink
	default:
		return imageSyntaxMarkdown
	}
}

func validateImagePasteDir(raw string) (string, error) {
	cleaned := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if cleaned == "" {
		return defaultCustomImageDir, nil
	}
	if strings.HasPrefix(cleaned, "/") || strings.ContainsAny(cleaned, ":\x00") {
		return "", errors.New("absolute path")
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == ".." {
			return "", errors.New("parent traversal")
		}
	}
	cleaned = strings.TrimRight(cleaned, "/")
	if cleaned == "" || cleaned == "." {
		return ".", nil
	}
	return cleaned, nil
}

type pastedImageTarget struct {
	absPath       string
	workspacePath string
	markdownLink  string
	fileName      string
}

func resolveImagePasteTarget(s moduleSettings, rootPath, docPath string, now time.Time) (pastedImageTarget, error) {
	if strings.TrimSpace(rootPath) == "" {
		return pastedImageTarget{}, errors.New("missing workspace root path")
	}
	cleanDoc := path.Clean(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(docPath)), "/"))
	if cleanDoc == "." || cleanDoc == "" || strings.HasPrefix(cleanDoc, "../") {
		cleanDoc = "untitled.md"
	}
	docDir := path.Dir(cleanDoc)
	if docDir == "." {
		docDir = ""
	}
	baseNoExt := strings.TrimSuffix(path.Base(cleanDoc), path.Ext(cleanDoc))
	if baseNoExt == "" {
		baseNoExt = "note"
	}

	mode := normalizeImagePasteMode(s.ImagePasteMode)
	var targetDirRel string
	if mode == imagePasteModeObsidian {
		targetDirRel = docDir
	} else {
		dirTmpl, err := validateImagePasteDir(s.ImagePasteDir)
		if err != nil {
			return pastedImageTarget{}, err
		}
		expanded := strings.ReplaceAll(dirTmpl, "${filename}", baseNoExt)
		if strings.HasPrefix(expanded, "./") || expanded == "." {
			sub := strings.TrimPrefix(expanded, "./")
			if sub == "." {
				sub = ""
			}
			targetDirRel = path.Join(docDir, sub)
		} else {
			targetDirRel = path.Clean(expanded)
		}
		if targetDirRel == "." {
			targetDirRel = ""
		}
		if strings.HasPrefix(targetDirRel, "../") || targetDirRel == ".." {
			return pastedImageTarget{}, errors.New("escapes workspace")
		}
	}

	fileName := "Pasted image " + now.Format("20060102150405") + ".png"
	if mode == imagePasteModeCustom {
		fileName = "image-" + now.Format("20060102-150405") + ".png"
	}
	wsRel := path.Join(targetDirRel, fileName)
	absRoot, err := filepath.Abs(rootPath)
	if err != nil {
		return pastedImageTarget{}, err
	}
	absPath := filepath.Join(absRoot, filepath.FromSlash(wsRel))
	if relCheck, err := filepath.Rel(absRoot, absPath); err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return pastedImageTarget{}, errors.New("escapes workspace root")
	}

	// Compute relative Markdown link from docDir to wsRel.
	fromDir := docDir
	if fromDir == "" {
		fromDir = "."
	}
	relFromDoc, err := filepath.Rel(filepath.FromSlash(fromDir), filepath.FromSlash(wsRel))
	if err != nil {
		relFromDoc = wsRel
	}
	relSlash := filepath.ToSlash(relFromDoc)
	encoded := encodeMarkdownPath(relSlash)

	var md string
	if normalizeImagePasteSyntax(s.ImagePasteSyntax) == imageSyntaxWikilink {
		if targetDirRel == docDir {
			md = "![[" + fileName + "]]"
		} else {
			md = "![[" + wsRel + "]]"
		}
	} else {
		md = "![Pasted image](" + encoded + ")"
	}

	return pastedImageTarget{
		absPath:       absPath,
		workspacePath: wsRel,
		markdownLink:  md,
		fileName:      fileName,
	}, nil
}

func encodeMarkdownPath(rel string) string {
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			continue
		}
		parts[i] = strings.ReplaceAll(url.PathEscape(part), "%20", "%20")
	}
	return strings.Join(parts, "/")
}

func (w *previewWindow) tryPasteClipboardImage() bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	settings := w.m.settings.get()
	if settings.DisableImagePaste {
		return false
	}
	var pngBytes []byte
	var err error
	if w.clipboardImage != nil {
		pngBytes, err = w.clipboardImage()
	} else {
		if !app.HasClipboardImage() {
			return false
		}
		pngBytes, err = app.ClipboardImagePNG()
	}
	if err != nil || len(pngBytes) == 0 {
		return false
	}
	if strings.TrimSpace(w.rootPath) == "" {
		w.m.notifyError(w.ref, tr(w.lang, "paste.imageNoWorkspace"))
		return true
	}
	now := time.Now()
	if w.nowFunc != nil {
		now = w.nowFunc()
	}
	target, err := resolveImagePasteTarget(settings, w.rootPath, w.path, now)
	if err != nil {
		w.m.notifyError(w.ref, tr(w.lang, "paste.imageFailed"))
		return true
	}
	start, end := v.Selection()
	rev := v.Revision()
	docID := w.docID
	go func() {
		if err := os.MkdirAll(filepath.Dir(target.absPath), 0o755); err != nil {
			w.post(func() { w.m.notifyError(w.ref, tr(w.lang, "paste.imageFailed")) })
			return
		}
		if err := atomicfile.Write(target.absPath, pngBytes, 0o644); err != nil {
			w.post(func() { w.m.notifyError(w.ref, tr(w.lang, "paste.imageFailed")) })
			return
		}
		bmp := decodeImageBytes(pngBytes, "image/png", "", 0)
		w.post(func() {
			if w.closed || w.docID != docID || w.sourceView == nil {
				return
			}
			if bmp.Width > 0 {
				w.cacheImageBitmap(target.workspacePath, bmp)
			}
			if w.sourceView.Revision() == rev {
				caret := start + len(target.markdownLink)
				w.replaceSource(start, end, target.markdownLink, caret, caret)
			}
			w.invalidateImageLayouts()
			w.wakes.Invalidate()
		})
	}()
	return true
}
