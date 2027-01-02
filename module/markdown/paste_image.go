package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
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
	workspacePath string
	markdownLink  string
}

func resolveImagePasteTarget(s moduleSettings, rootPath, docPath string, now time.Time) (pastedImageTarget, error) {
	fileName := "Pasted image " + now.Format("20060102150405") + ".png"
	if normalizeImagePasteMode(s.ImagePasteMode) == imagePasteModeCustom {
		fileName = "image-" + now.Format("20060102-150405") + ".png"
	}
	return resolveImageTarget(s, rootPath, docPath, fileName, "Pasted image")
}

// resolveImageTarget is where an image added to a document is kept, and the
// Markdown that shows it.
func resolveImageTarget(s moduleSettings, rootPath, docPath, fileName, alt string) (pastedImageTarget, error) {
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

	wsRel := path.Join(targetDirRel, fileName)
	if !filepath.IsLocal(filepath.FromSlash(wsRel)) {
		return pastedImageTarget{}, errors.New("escapes workspace root")
	}
	return pastedImageTarget{workspacePath: wsRel, markdownLink: imageLink(s, cleanDoc, wsRel, alt)}, nil
}

func imageLink(s moduleSettings, doc, file, alt string) string {
	rel := relativeImagePath(doc, file)
	if normalizeImagePasteSyntax(s.ImagePasteSyntax) == imageSyntaxWikilink && !strings.ContainsAny(rel, "[]|\r\n") {
		return "![[" + rel + "]]"
	}
	return "![" + alt + "](" + encodeMarkdownPath(rel) + ")"
}

// relativeLink is the link from a document to a file, both relative to the
// workspace.
func relativeLink(doc, file string) string {
	return encodeMarkdownPath(relativeImagePath(doc, file))
}

func relativeImagePath(doc, file string) string {
	rel, err := filepath.Rel(filepath.FromSlash(path.Dir(doc)), filepath.FromSlash(file))
	if err != nil {
		rel = file
	}
	return filepath.ToSlash(rel)
}

func encodeMarkdownPath(rel string) string {
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			continue
		}
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// A file manager may publish both a file list and the names as plain text.
// Never open a path obtained from the plain text itself.
func looksLikeImageFile(text string) bool {
	return slices.Contains(droppedImageExts, strings.ToLower(filepath.Ext(strings.TrimSpace(text))))
}

type imagePaste struct {
	before     rope.Rope
	revision   int
	start, end int
	run        func()
}

// Keep an in-flight paste at the insertion point as typing continues. An
// external revision or an edit across the selection cancels its replacement.
func (p *imagePaste) move(v *editorview.View, edit editorview.Edit, inserting bool) {
	if v.Revision() != p.revision+1 {
		return
	}
	from, e1 := editorview.OffsetOfSnapshot(p.before, edit.StartLine, edit.StartColumn)
	to, e2 := editorview.OffsetOfSnapshot(p.before, edit.EndLine, edit.EndColumn)
	if e1 != nil || e2 != nil {
		return
	}
	switch {
	case inserting && from == p.start && to == p.end:
		// A second paste into the same selection follows the first one.
		p.start = from + len(edit.Text)
		p.end = p.start
	case from >= p.end:
	case to <= p.start:
		delta := len(edit.Text) - (to - from)
		p.start += delta
		p.end += delta
	default:
		return
	}
	p.before = v.TextSnapshot()
	p.revision = v.Revision()
}

func (w *previewWindow) tryPasteClipboardImage() bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	settings := w.m.settings.get()
	if settings.DisableImagePaste {
		return false
	}
	var paths []string
	read := w.clipboardImage
	if read == nil {
		var err error
		paths, err = app.ClipboardFiles()
		if err != nil && !errors.Is(err, app.ErrNoFiles) && !errors.Is(err, app.ErrUnsupported) {
			log.Print("markdown: clipboard file list unavailable")
		}
		for _, name := range paths {
			if !filepath.IsAbs(name) || !looksLikeImageFile(name) {
				return false
			}
		}
		read = app.ClipboardImagePNG
	}
	var png []byte
	if len(paths) == 0 {
		var err error
		png, err = read()
		if errors.Is(err, app.ErrNoImage) || errors.Is(err, app.ErrUnsupported) {
			return false
		}
		if err != nil {
			log.Print("markdown: clipboard image read failed")
			w.m.notifyError(w.ref, tr(w.lang, "paste.imageFailed"))
			return true
		}
		if len(png) == 0 {
			return false
		}
	}
	root, doc := w.rootPath, w.path
	if strings.TrimSpace(root) == "" {
		w.m.notifyError(w.ref, tr(w.lang, "paste.imageNoWorkspace"))
		return true
	}
	if len(w.imagePastes) >= maxConcurrentImages {
		w.m.notifyError(w.ref, tr(w.lang, "paste.imageFailed"))
		return true
	}
	now := time.Now()
	if w.nowFunc != nil {
		now = w.nowFunc()
	}
	start, end := v.Selection()
	pending := &imagePaste{before: v.TextSnapshot(), revision: v.Revision(), start: start, end: end}
	newline, docID := w.newline(), w.docID
	// Serialize writes in clipboard order. The UI owns all range updates.
	pending.run = func() {
		var target pastedImageTarget
		var img gfx.Bitmap
		var err error
		if len(paths) > 0 {
			target.markdownLink, err = droppedLinks(settings, root, doc, paths, newline)
		} else {
			target, err = resolveImagePasteTarget(settings, root, doc, now)
			if err == nil {
				target, err = saveImage(settings, root, doc, target, "Pasted image", png, false)
			}
			if err == nil {
				img = decodeImageBytes(png, 0)
			}
		}
		w.post(func() {
			if len(w.imagePastes) == 0 || w.imagePastes[0] != pending {
				return
			}
			w.imagePastes = slices.Delete(w.imagePastes, 0, 1)
			if w.closed || w.sourceView != v || w.path != doc || w.docID != docID {
				return
			}
			if err != nil {
				log.Print("markdown: clipboard image save failed")
				w.m.notifyError(w.ref, tr(w.lang, "paste.imageFailed"))
			}
			if target.markdownLink != "" && v.Revision() == pending.revision {
				w.cacheImageBitmap(target.workspacePath, img)
				w.insertImagePaste(pending, target.markdownLink)
			}
			if len(w.imagePastes) > 0 {
				go w.imagePastes[0].run()
			}
		})
	}
	w.imagePastes = append(w.imagePastes, pending)
	if len(w.imagePastes) == 1 {
		go pending.run()
	}
	return true
}

func (w *previewWindow) insertImagePaste(p *imagePaste, text string) {
	anchor, caret := w.sourceView.SelectionOffsets()
	move := func(pos int) int {
		if pos < p.start {
			return pos
		}
		return p.start + len(text) + max(0, pos-p.end)
	}
	w.insertingImage = true
	defer func() { w.insertingImage = false }()
	w.replaceSource(p.start, p.end, text, move(anchor), move(caret))
}

// File creation is exclusive, so concurrent pastes cannot replace one
// another or an existing attachment with the same timestamp.
func saveImage(settings moduleSettings, root, doc string, target pastedImageTarget, alt string, data []byte, reuse bool) (pastedImageTarget, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return pastedImageTarget{}, err
	}
	defer dir.Close()
	original := target.workspacePath
	ext := path.Ext(original)
	stem := strings.TrimSuffix(original, ext)
	if err := dir.MkdirAll(filepath.Dir(filepath.FromSlash(original)), 0755); err != nil {
		return pastedImageTarget{}, err
	}
	for i := range 100 {
		if i > 0 {
			target.workspacePath = fmt.Sprintf("%s-%d%s", stem, i, ext)
			target.markdownLink = imageLink(settings, doc, target.workspacePath, alt)
		}
		rel := filepath.FromSlash(target.workspacePath)
		f, err := dir.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if errors.Is(err, os.ErrExist) {
			if reuse {
				existing, err := dir.Lstat(rel)
				if err != nil {
					return pastedImageTarget{}, err
				}
				if existing.Mode().IsRegular() && existing.Size() == int64(len(data)) {
					same, err := dir.ReadFile(rel)
					if err != nil {
						return pastedImageTarget{}, err
					}
					if bytes.Equal(same, data) {
						return target, nil
					}
				}
			}
			continue
		}
		if err != nil {
			return pastedImageTarget{}, err
		}
		_, err = f.Write(data)
		if err = errors.Join(err, f.Close()); err != nil {
			return pastedImageTarget{}, errors.Join(err, dir.Remove(rel))
		}
		return target, nil
	}
	return pastedImageTarget{}, errors.New("too many files with this name")
}
