package main

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/remote"
)

const (
	previewOpenFunction = "preview.open"
	markdownEditorID    = "dev.lithe.markdown.editor"
)

type documentSnapshot struct {
	selection      *editSelection
	editSelections bool
	DocumentID     string
	Path           string
	Version        uint64
	Text           string
	ReadOnly       bool `json:"isReadOnly"`
}

type module struct {
	backend  *lithe.Backend
	guest    *remote.Guest
	settings *settingsStore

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
			if !w.closed {
				w.laidWidth = -1
				w.wakes.Invalidate()
			}
		}
	})
}

func (m *module) applyRemoteImagePolicy(disabled bool) {
	m.mu.Lock()
	wins := make([]*previewWindow, 0, len(m.windows))
	for w := range m.windows {
		wins = append(wins, w)
	}
	m.mu.Unlock()
	apply := func() {
		for _, w := range wins {
			if !w.closed {
				w.applyRemoteImagePolicy(disabled)
			}
		}
	}
	if m.guest != nil {
		m.guest.Post(apply)
		return
	}
	for _, w := range wins {
		if !w.closed {
			w.post(func() {
				if !w.closed {
					w.applyRemoteImagePolicy(disabled)
				}
			})
		}
	}
}

// A root ID is stable across workspace sessions. The document summary does
// not disambiguate multiple roots, so only use a known root for file settings.
func (m *module) workspaceRoot(ref lithe.WorkspaceContext) (rootID, rootPath string) {
	raw, err := m.host().Workspace().GetFolders(ref)
	var result struct {
		Folders []struct {
			RootID string
			Path   string
		}
	}
	if err != nil || json.Unmarshal(raw, &result) != nil || len(result.Folders) != 1 {
		return "", ""
	}
	return result.Folders[0].RootID, result.Folders[0].Path
}

// Each part is a slice of the same live UTF-8 document, including unsaved edits.
func (m *module) readMarkdownSnapshot(ref lithe.WorkspaceContext, id string) (*documentSnapshot, error) {
	params := map[string]any{"documentID": id, "offset": 0}
	var text strings.Builder
	var version uint64
	var size int
	for {
		raw, err := m.host().Documents().GetSnapshot(ref, params)
		if err != nil {
			var sdkErr *lithe.SdkError
			if errors.As(err, &sdkErr) && sdkErr.Code() == "plugin.host.notFound" {
				return nil, nil
			}
			return nil, err
		}
		var part struct {
			Document   documentSnapshot
			Text       string
			ByteCount  int
			NextOffset *int
		}
		if err := json.Unmarshal(raw, &part); err != nil {
			return nil, err
		}
		doc := part.Document
		if text.Len() == 0 {
			size = part.ByteCount
			version = doc.Version
			params["expectedVersion"] = version
		}
		if doc.DocumentID != id || doc.Version != version || size != part.ByteCount {
			return nil, errors.New("Markdown document changed during snapshot")
		}
		text.WriteString(part.Text)
		if part.NextOffset == nil {
			if size != text.Len() {
				return nil, errors.New("incomplete Markdown snapshot")
			}
			doc.Text = text.String()
			// The watch stream can coalesce updates. Never combine a selection
			// from a later revision with the text just read.
			raw, err := m.host().Editor().GetSelections(ref, map[string]any{"documentID": id})
			var result struct {
				DocumentID             string
				Version                uint64
				SupportsEditSelections bool
				Selections             []editSelection
				PrimaryIndex           int
			}
			if err == nil {
				err = json.Unmarshal(raw, &result)
			}
			if err != nil {
				m.moveDiagnostic("selectionRead")
			} else if result.DocumentID == id && result.SupportsEditSelections {
				doc.editSelections = true
				if result.Version == version && result.PrimaryIndex >= 0 && result.PrimaryIndex < len(result.Selections) {
					doc.selection = &result.Selections[result.PrimaryIndex]
				}
			}
			return &doc, nil
		}
		if part.Text == "" || *part.NextOffset != text.Len() || text.Len() >= size {
			return nil, errors.New("invalid Markdown snapshot offset")
		}
		params["offset"] = text.Len()
	}
}

func (m *module) applyEdit(ref lithe.WorkspaceContext, id string, version uint64, edit editorview.Edit) (uint64, error) {
	// editorview reports zero-based UTF-16 coordinates. The host uses one-based positions.
	start := map[string]int{"line": edit.StartLine + 1, "column": edit.StartColumn + 1}
	end := map[string]int{"line": edit.EndLine + 1, "column": edit.EndColumn + 1}
	return m.applyBatch(ref, id, map[string]any{
		"documentID": id, "expectedVersion": version,
		"edits": []map[string]any{{"range": map[string]any{"start": start, "end": end}, "text": edit.Text}},
	})
}

func (m *module) applyBatch(ref lithe.WorkspaceContext, id string, params map[string]any) (uint64, error) {
	raw, err := m.host().Editor().ApplyEdits(ref, params)
	if err != nil {
		return 0, err
	}
	var result struct {
		DocumentID string
		Version    uint64
		Applied    bool
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return 0, err
	}
	if !result.Applied || result.DocumentID != id {
		return 0, errors.New("Markdown edit was not applied")
	}
	return result.Version, nil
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
