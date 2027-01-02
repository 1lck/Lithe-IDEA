package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
)

const maxDroppedImage = 64 << 20

var (
	droppedImageExts    = []string{".png", ".jpg", ".jpeg", ".jfif", ".gif", ".bmp", ".svg", ".webp", ".tif", ".tiff", ".avif", ".heic"}
	droppedDocumentExts = []string{".md", ".markdown", ".mdown", ".mdwn", ".mmd", ".txt", ".text"}
)

// takeDroppedFiles puts files dragged onto the page where they landed: images
// as images, other files as links. A document of the workspace is opened
// instead.
func (w *previewWindow) takeDroppedFiles() {
	_, paths := w.drop.Dropped()
	v := w.sourceView
	if len(paths) == 0 || v == nil || w.isReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return
	}
	if w.openDroppedDocument(paths[0]) {
		return
	}
	line, column, ok := v.PositionAt(w.drop.Position())
	if !ok {
		return
	}
	src := v.TextSnapshot()
	at, ok := src.UTF16Offset(src.LineStart(line), src.LineEnd(line), column)
	if !ok {
		return
	}
	settings, root, doc, nl := w.m.settings.get(), w.rootPath, w.path, w.newline()
	revision, docID := v.Revision(), w.docID
	go func() {
		links := make([]string, 0, len(paths))
		var failed error
		for _, path := range paths {
			link, err := droppedLink(settings, root, doc, path)
			if err != nil {
				failed = err
				continue
			}
			links = append(links, link)
		}
		w.post(func() {
			if failed != nil {
				w.m.notifyError(w.ref, tr(w.lang, "drop.failed"))
			}
			if w.closed || w.docID != docID || w.sourceView == nil || w.sourceView.Revision() != revision || len(links) == 0 {
				return
			}
			text := strings.Join(links, nl+nl)
			w.replaceSource(at, at, text, at+len(text), at+len(text))
		})
	}()
}

// openDroppedDocument opens a Markdown or text file of the workspace.
func (w *previewWindow) openDroppedDocument(path string) bool {
	if !slices.Contains(droppedDocumentExts, strings.ToLower(filepath.Ext(path))) {
		return false
	}
	rel, ok := insideFolder(w.rootPath, path)
	if !ok {
		return false
	}
	resource := map[string]string{"rootID": w.rootID, "path": rel}
	go func() {
		if _, err := w.m.host().Editor().Open(w.ref, map[string]any{"resource": resource}); err != nil {
			w.m.notifyError(w.ref, tr(w.lang, "preview.linkFailed"))
		}
	}()
	return true
}

// insideFolder is path relative to root with slashes, when root holds it.
func insideFolder(root, path string) (string, bool) {
	if root == "" {
		return "", false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// droppedLink is the Markdown for a dropped file. An image from outside the
// workspace is copied to where pasted images go, as the preview only reads
// files of the workspace.
func droppedLink(s moduleSettings, root, doc, path string) (string, error) {
	name := filepath.Base(path)
	label := strings.NewReplacer("[", `\[`, "]", `\]`).Replace(strings.TrimSuffix(name, filepath.Ext(name)))
	image := slices.Contains(droppedImageExts, strings.ToLower(filepath.Ext(name)))
	if rel, ok := insideFolder(root, path); ok {
		dest := relativeLink(doc, rel)
		if image {
			return "![" + label + "](" + dest + ")", nil
		}
		return "[" + label + "](" + dest + ")", nil
	}
	if !image {
		file := filepath.ToSlash(path)
		if !strings.HasPrefix(file, "/") {
			file = "/" + file
		}
		return "[" + label + "](" + (&url.URL{Scheme: "file", Path: file}).String() + ")", nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxDroppedImage {
		return "", errors.New("unsupported image file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	stem, ext := strings.TrimSuffix(name, filepath.Ext(name)), filepath.Ext(name)
	for i := range 100 {
		if i > 0 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		target, err := resolveImageTarget(s, root, doc, name, label)
		if err != nil {
			return "", err
		}
		existing, err := os.Lstat(target.absPath)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(target.absPath), 0o755); err != nil {
				return "", err
			}
			return target.markdownLink, atomicfile.Write(target.absPath, data, 0o644)
		}
		if err != nil {
			return "", err
		}
		if existing.Mode().IsRegular() && existing.Size() == int64(len(data)) {
			if same, err := os.ReadFile(target.absPath); err == nil && bytes.Equal(same, data) {
				return target.markdownLink, nil
			}
		}
	}
	return "", errors.New("too many files with this name")
}
