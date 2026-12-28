package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/remote"
)

const (
	previewOpenFunction = "preview.open"
	previewWindowID     = "dev.lithe.markdown.preview"
	openTabCommandID    = "dev.lithe.markdown.open-tab"
)

type documentSnapshot struct {
	DocumentID string
	Path       string
	Version    uint64
	Text       string
	ReadOnly   bool
	LineEnding string
}

type module struct {
	backend  *lithe.Backend
	guest    *remote.Guest
	settings *settingsStore
	stateDir string

	mu      sync.Mutex
	windows map[*previewWindow]struct{}

	// theme belongs to the Viva window thread.
	theme sharedTheme
}

func newModule(backend *lithe.Backend, guest *remote.Guest, stateDir string) (*module, error) {
	store, err := loadSettingsStore(stateDir)
	if err != nil {
		return nil, err
	}
	return &module{
		backend:  backend,
		guest:    guest,
		settings: store,
		stateDir: stateDir,
		windows:  make(map[*previewWindow]struct{}),
	}, nil
}

func (m *module) host() *lithe.Host { return m.backend.Handle().Host() }

func (m *module) shutdown() {
	m.mu.Lock()
	wins := make([]*previewWindow, 0, len(m.windows))
	for w := range m.windows {
		wins = append(wins, w)
	}
	m.mu.Unlock()
	for _, w := range wins {
		if w.shown != nil {
			w.shown.Close()
		}
	}
}

func (m *module) invalidateAll() {
	if m.guest == nil {
		return
	}
	m.mu.Lock()
	wins := make([]*previewWindow, 0, len(m.windows))
	for w := range m.windows {
		wins = append(wins, w)
	}
	m.mu.Unlock()
	m.guest.Post(func() {
		for _, w := range wins {
			if !w.around.hidden {
				w.laidWidth = -1
				w.wakes.Invalidate()
			}
		}
	})
}

func isMarkdownPath(path, languageID string) bool {
	if strings.EqualFold(languageID, "markdown") {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdown":
		return true
	}
	return false
}

type markdownDocument struct {
	DocumentID string `json:"documentID"`
	Path       string `json:"path"`
	LanguageID string `json:"languageID"`
	Version    uint64 `json:"version"`
	ReadOnly   bool   `json:"isReadOnly"`
	LineEnding string `json:"lineEnding"`
}

func (d markdownDocument) matches(target string) bool {
	return d.DocumentID != "" && isMarkdownPath(d.Path, d.LanguageID) && (target == "" || filepath.ToSlash(d.Path) == filepath.ToSlash(target))
}

// The document may change between discovery and the snapshot. Use the
// metadata paired with the live text, and never retarget a pinned tab.
func decodeSnapshot(raw json.RawMessage, id, target string) (*documentSnapshot, error) {
	var snapshot struct {
		Document markdownDocument `json:"document"`
		Text     string           `json:"text"`
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, err
	}
	doc := snapshot.Document
	if doc.DocumentID != id || !doc.matches(target) {
		return nil, nil
	}
	return &documentSnapshot{DocumentID: doc.DocumentID, Path: doc.Path, Version: doc.Version, Text: snapshot.Text, ReadOnly: doc.ReadOnly, LineEnding: doc.LineEnding}, nil
}

func isHostNotFound(err error) bool {
	var sdkErr *lithe.SdkError
	return errors.As(err, &sdkErr) && sdkErr.Code() == "plugin.host.notFound"
}

func previewKey(id, path string) string {
	return "md:" + base64.RawURLEncoding.EncodeToString([]byte(id)) + ":" + filepath.ToSlash(path)
}

func pinnedDocumentID(docs []markdownDocument, key string) string {
	var id string
	for _, doc := range docs {
		if !doc.matches("") {
			continue
		}
		if strings.HasPrefix(key, "md:") {
			if key == previewKey(doc.DocumentID, doc.Path) {
				return doc.DocumentID
			}
			continue
		}
		if !doc.matches(key) {
			continue
		}
		// Legacy path-only keys cannot disambiguate workspace roots.
		if key != "" && id != "" && id != doc.DocumentID {
			return ""
		}
		id = doc.DocumentID
		if key == "" {
			break
		}
	}
	return id
}

// readMarkdownSnapshot fetches the pinned document for an editor tab, or the
// active Markdown document for the tool window, falling back to an open file.
func (m *module) readMarkdownSnapshot(ref lithe.WorkspaceContext, tabKey string) (*documentSnapshot, error) {
	host := m.host()
	var id string
	var targetPath string
	if tabKey == "" {
		raw, err := host.Editor().GetActive(ref)
		if err != nil {
			if !isHostNotFound(err) {
				return nil, err
			}
		} else {
			var active markdownDocument
			if err := json.Unmarshal(raw, &active); err != nil {
				return nil, err
			}
			if active.matches("") {
				id = active.DocumentID
			}
		}
	}
	if id == "" {
		raw, err := host.Documents().List(ref)
		if err != nil {
			return nil, err
		}
		var listed struct {
			Documents []markdownDocument `json:"documents"`
		}
		if err := json.Unmarshal(raw, &listed); err != nil {
			return nil, err
		}
		id = pinnedDocumentID(listed.Documents, tabKey)
		targetPath = tabKey
		if strings.HasPrefix(tabKey, "md:") {
			_, targetPath, _ = strings.Cut(tabKey[3:], ":")
		}
	}
	if id == "" {
		return nil, nil
	}
	raw, err := host.Documents().GetSnapshot(ref, map[string]any{"documentID": id})
	if err != nil {
		if isHostNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return decodeSnapshot(raw, id, targetPath)
}

// Editor.Reveal uses the host-issued root and one-based UTF-16 coordinates.
// Document summaries have no root ID, so a multi-root path is ambiguous.
func headingTarget(raw json.RawMessage, path string, line int) (map[string]any, error) {
	var roots struct {
		Folders []struct {
			RootID string `json:"rootID"`
		} `json:"folders"`
	}
	if err := json.Unmarshal(raw, &roots); err != nil {
		return nil, err
	}
	if len(roots.Folders) != 1 || roots.Folders[0].RootID == "" || path == "" || line < 1 {
		return nil, nil
	}
	caret := map[string]int{"line": line, "column": 1}
	return map[string]any{
		"resource": map[string]string{"rootID": roots.Folders[0].RootID, "path": filepath.ToSlash(path)},
		"range":    map[string]any{"start": caret, "end": caret},
	}, nil
}

func (m *module) revealSourceLine(ref lithe.WorkspaceContext, path string, line int, lang i18n.Language) {
	// An unbound preview can still scroll locally. Revealing a source
	// location in the host requires a live workspace reference.
	if m == nil || m.backend == nil || ref.ID() == "" || path == "" || line < 1 {
		return
	}
	go func() {
		raw, err := m.host().Workspace().GetFolders(ref)
		if err == nil {
			var target map[string]any
			target, err = headingTarget(raw, path, line)
			if err == nil && target != nil {
				_, err = m.host().Editor().Reveal(ref, target)
			}
		}
		if err != nil {
			m.notifyError(ref, tr(lang, "preview.revealFailed"))
		}
	}()
}

func (m *module) openPreviewTab(ref lithe.WorkspaceContext, id, path string) error {
	title := filepath.Base(path)
	if title == "" || title == "." {
		title = tr(i18n.English, "preview.title")
	}
	_, err := m.host().Editor().OpenView(ref, map[string]any{
		"viewID": previewWindowID,
		"key":    previewKey(id, path),
		"title":  title,
	})
	return err
}

func (m *module) openActiveTab(_ string, ref *lithe.WorkspaceContext) error {
	if ref == nil {
		return nil
	}
	snap, err := m.readMarkdownSnapshot(*ref, "")
	if err != nil || snap == nil {
		return err
	}
	return m.openPreviewTab(*ref, snap.DocumentID, snap.Path)
}

func (m *module) notifyInfo(ref lithe.WorkspaceContext, msg string) {
	if m == nil || m.backend == nil || ref.ID() == "" {
		return
	}
	go func() {
		_, _ = m.host().Window().ShowInformation(ref, map[string]any{"text": msg})
	}()
}

func (m *module) notifyError(ref lithe.WorkspaceContext, msg string) {
	if m == nil || m.backend == nil || ref.ID() == "" {
		return
	}
	go func() {
		_, _ = m.host().Window().ShowError(ref, map[string]any{"text": msg})
	}()
}
