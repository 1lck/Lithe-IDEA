package main

import (
	"encoding/json"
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
	openTabCommandID    = "dev.lithe.markdown.openTab"
)

type workspaceContextInfo struct {
	ref  lithe.WorkspaceContext
	root string
}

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

	mu         sync.Mutex
	workspaces map[string]*workspaceContextInfo
	windows    map[*previewWindow]struct{}

	// theme belongs to the Viva window thread.
	theme sharedTheme
}

func newModule(backend *lithe.Backend, guest *remote.Guest, stateDir string) (*module, error) {
	store, err := loadSettingsStore(stateDir)
	if err != nil {
		return nil, err
	}
	return &module{
		backend:    backend,
		guest:      guest,
		settings:   store,
		stateDir:   stateDir,
		workspaces: make(map[string]*workspaceContextInfo),
		windows:    make(map[*previewWindow]struct{}),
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
			_ = w.shown.Close()
		}
	}
}

func (m *module) invalidateAll() {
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

func (m *module) contextsChanged() {
	raw, err := m.host().Workspace().ListContexts()
	if err != nil {
		return
	}
	var listed struct {
		Contexts []struct {
			ContextID  string `json:"contextID"`
			Generation uint64 `json:"generation"`
			Folders    []struct {
				Path string `json:"path"`
			} `json:"folders"`
		} `json:"contexts"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		return
	}
	next := make(map[string]*workspaceContextInfo, len(listed.Contexts))
	for _, c := range listed.Contexts {
		root := ""
		if len(c.Folders) > 0 {
			root = c.Folders[0].Path
		}
		next[c.ContextID] = &workspaceContextInfo{
			ref:  lithe.WorkspaceContext{ContextID: c.ContextID, Generation: c.Generation},
			root: root,
		}
	}
	m.mu.Lock()
	m.workspaces = next
	m.mu.Unlock()
}

func (m *module) workspaceFor(contextID string) (*workspaceContextInfo, bool) {
	m.mu.Lock()
	info, ok := m.workspaces[contextID]
	m.mu.Unlock()
	if ok {
		return info, true
	}
	m.contextsChanged()
	m.mu.Lock()
	info, ok = m.workspaces[contextID]
	m.mu.Unlock()
	return info, ok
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

// readMarkdownSnapshot fetches either the pinned document (for editor tabs) or the currently active
// Markdown document in the workspace via the host plugin SDK.
func (m *module) readMarkdownSnapshot(ref lithe.WorkspaceContext, targetPath string) (*documentSnapshot, error) {
	host := m.host()
	var docID, docPath string
	var readOnly bool
	var version uint64

	if targetPath == "" {
		if raw, err := host.Editor().GetActive(ref); err == nil {
			var active struct {
				DocumentID string `json:"documentID"`
				Path       string `json:"path"`
				LanguageID string `json:"languageID"`
				Version    uint64 `json:"version"`
				IsReadOnly bool   `json:"isReadOnly"`
			}
			if json.Unmarshal(raw, &active) == nil && active.DocumentID != "" && isMarkdownPath(active.Path, active.LanguageID) {
				docID, docPath, version, readOnly = active.DocumentID, active.Path, active.Version, active.IsReadOnly
			}
		}
	}
	if docID == "" {
		raw, err := host.Documents().List(ref)
		if err != nil {
			return nil, err
		}
		var listed struct {
			Documents []struct {
				DocumentID string `json:"documentID"`
				Path       string `json:"path"`
				LanguageID string `json:"languageID"`
				Version    uint64 `json:"version"`
				IsReadOnly bool   `json:"isReadOnly"`
			} `json:"documents"`
		}
		if err := json.Unmarshal(raw, &listed); err != nil {
			return nil, err
		}
		for _, d := range listed.Documents {
			if !isMarkdownPath(d.Path, d.LanguageID) {
				continue
			}
			if targetPath == "" || filepath.ToSlash(d.Path) == filepath.ToSlash(targetPath) {
				docID, docPath, version, readOnly = d.DocumentID, d.Path, d.Version, d.IsReadOnly
				break
			}
		}
	}
	if docID == "" {
		return nil, nil
	}
	snapRaw, err := host.Documents().GetSnapshot(ref, map[string]any{"documentID": docID})
	if err != nil {
		return nil, err
	}
	var snap struct {
		Text       string `json:"text"`
		Version    uint64 `json:"version"`
		LineEnding string `json:"lineEnding"`
		IsReadOnly bool   `json:"isReadOnly"`
	}
	if err := json.Unmarshal(snapRaw, &snap); err != nil {
		return nil, err
	}
	if snap.Version > 0 {
		version = snap.Version
	}
	return &documentSnapshot{
		DocumentID: docID,
		Path:       docPath,
		Version:    version,
		Text:       snap.Text,
		ReadOnly:   readOnly || snap.IsReadOnly,
		LineEnding: snap.LineEnding,
	}, nil
}

func (m *module) revealSourceLine(ref lithe.WorkspaceContext, docID string, line1Based int) {
	if docID == "" || line1Based < 1 {
		return
	}
	line0 := line1Based - 1
	go func() {
		_, _ = m.host().Editor().Reveal(ref, map[string]any{
			"documentID": docID,
			"range": map[string]any{
				"start": map[string]any{"line": line0, "utf16Column": 0},
				"end":   map[string]any{"line": line0, "utf16Column": 0},
			},
		})
	}()
}

func (m *module) openActiveTab(call *lithe.Context) error {
	ref := call.WorkspaceContext()
	if ref == nil {
		return nil
	}
	snap, err := m.readMarkdownSnapshot(*ref, "")
	if err != nil || snap == nil {
		return err
	}
	title := filepath.Base(snap.Path)
	if title == "" {
		title = tr(i18n.LanguageEnglish, "preview.title")
	}
	_, err = m.host().Request("editor/openView", map[string]any{
		"context": ref,
		"viewID":  previewWindowID,
		"key":     filepath.ToSlash(snap.Path),
		"title":   title,
	})
	return err
}

func (m *module) notifyInfo(ref lithe.WorkspaceContext, msg string) {
	go func() {
		_, _ = m.host().Window().ShowInformation(ref, map[string]any{"message": msg})
	}()
}

func (m *module) notifyError(ref lithe.WorkspaceContext, msg string) {
	go func() {
		_, _ = m.host().Window().ShowError(ref, map[string]any{"message": msg})
	}()
}
