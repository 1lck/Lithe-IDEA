package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
)

// moduleSettings holds preferences persisted under ${stateDir}/settings.json.
type moduleSettings struct {
	DisableCodeWrapByDefault bool            `json:"disableCodeWrapByDefault,omitempty"`
	CodeLineNumbersByDefault bool            `json:"codeLineNumbersByDefault,omitempty"`
	FrontMatterExpanded      bool            `json:"frontMatterExpanded,omitempty"`
	ContentWidthPreset       string          `json:"contentWidthPreset,omitempty"`
	CustomContentWidth       int             `json:"customContentWidth,omitempty"`
	SplitPlacement           string          `json:"splitPlacement,omitempty"`
	SplitRatioH              float64         `json:"splitRatioH,omitempty"`
	SplitRatioV              float64         `json:"splitRatioV,omitempty"`
	DefaultViewMode          string          `json:"defaultViewMode,omitempty"`
	RememberFileMode         bool            `json:"rememberFileMode,omitempty"`
	FileModes                []fileModeEntry `json:"fileModes,omitempty"`
	DisableSyncScroll        bool            `json:"disableSyncScroll,omitempty"`
	ShowSourceLineNumbers    bool            `json:"showSourceLineNumbers,omitempty"`
	ShowFormattingToolbar    bool            `json:"showFormattingToolbar,omitempty"`
	ShowMiniTOC              bool            `json:"showMiniTOC,omitempty"`
	HideFloatingBar          bool            `json:"hideFloatingBar,omitempty"`
	HideBlockHandle          bool            `json:"hideBlockHandle,omitempty"`
	HideEquationNumbers      bool            `json:"hideEquationNumbers,omitempty"`
	DisableSlashMenu         bool            `json:"disableSlashMenu,omitempty"`
	FocusMode                bool            `json:"focusMode,omitempty"`
	TypewriterMode           bool            `json:"typewriterMode,omitempty"`
	DisableImagePaste        bool            `json:"disableImagePaste,omitempty"`
	ImagePasteMode           string          `json:"imagePasteMode,omitempty"`
	ImagePasteDir            string          `json:"imagePasteDir,omitempty"`
	ImagePasteSyntax         string          `json:"imagePasteSyntax,omitempty"`
	DisableRemoteImages      bool            `json:"disableRemoteImages,omitempty"`
}

type settingsStore struct {
	mu       sync.RWMutex
	path     string
	data     moduleSettings
	reverted atomic.Uint64
}

func loadSettingsStore(stateDir string) (*settingsStore, error) {
	s := &settingsStore{path: filepath.Join(stateDir, "settings.json")}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *settingsStore) get() moduleSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data
}

func (s *settingsStore) update(fn func(*moduleSettings)) error {
	s.mu.Lock()
	next := s.data
	fn(&next)
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		s.mu.Unlock()
		return err
	}
	if err := atomicfile.Write(s.path, append(raw, '\n'), 0o600); err != nil {
		s.mu.Unlock()
		return err
	}
	s.data = next
	s.mu.Unlock()
	return nil
}
