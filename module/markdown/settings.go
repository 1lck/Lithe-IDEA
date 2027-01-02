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
	ShowHeadingNumbers       bool            `json:"showHeadingNumbers,omitempty"`
	ShowFormattingToolbar    bool            `json:"showFormattingToolbar,omitempty"`
	ShowMiniTOC              bool            `json:"showMiniTOC,omitempty"`
	HideFloatingBar          bool            `json:"hideFloatingBar,omitempty"`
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

type settingsSaveItem struct {
	gen       uint64
	data      moduleSettings
	raw       []byte
	callbacks []func(error)
}

type settingsStore struct {
	// mu protects only fast in-memory fields; disk I/O never runs under mu so
	// concurrent get() calls across preview windows never stall on storage.
	mu        sync.RWMutex
	writeMu   sync.Mutex
	path      string
	data      moduleSettings
	persisted moduleSettings
	gen       uint64
	reverted  atomic.Uint64

	writing bool
	pending *settingsSaveItem
	idleCh  chan struct{}

	// Optional test hook replacing disk write for deterministic ordering and error tests.
	writeFile func(path string, raw []byte) error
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
	s.persisted = s.data
	return s, nil
}

func (s *settingsStore) get() moduleSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data
}

func (s *settingsStore) writeBytes(raw []byte) error {
	if s.writeFile != nil {
		return s.writeFile(s.path, raw)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(s.path, raw, 0o600)
}

// update synchronously persists a settings mutation (used by off-UI settings RPC handlers
// and tests) while keeping get() lock-free during disk I/O and serialized with async writes.
func (s *settingsStore) update(fn func(*moduleSettings)) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.Lock()
	next := s.data
	fn(&next)
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()

	if err := s.writeBytes(append(raw, '\n')); err != nil {
		return err
	}

	s.mu.Lock()
	s.gen++
	s.data = next
	s.persisted = next
	s.mu.Unlock()
	return nil
}

// updateAsync applies fn in memory immediately without holding any lock across
// disk I/O, then persists asynchronously on a single serialized writer goroutine.
// Rapid consecutive toggles are written in strict generation order (or coalesced
// to the latest snapshot before write starts). If the final write fails, in-memory
// state reverts to the last persisted snapshot before onDone(err) is invoked.
func (s *settingsStore) updateAsync(fn func(*moduleSettings), onDone func(error)) {
	s.mu.Lock()
	next := s.data
	fn(&next)
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		s.mu.Unlock()
		if onDone != nil {
			onDone(err)
		}
		return
	}
	s.gen++
	gen := s.gen
	s.data = next
	payload := append(raw, '\n')
	if s.pending == nil {
		s.pending = &settingsSaveItem{gen: gen, data: next, raw: payload}
	} else {
		s.pending.gen = gen
		s.pending.data = next
		s.pending.raw = payload
	}
	if onDone != nil {
		s.pending.callbacks = append(s.pending.callbacks, onDone)
	}
	startWriter := !s.writing
	if startWriter {
		s.writing = true
		s.idleCh = make(chan struct{})
	}
	s.mu.Unlock()

	if startWriter {
		go s.runWriter()
	}
}

func (s *settingsStore) runWriter() {
	for {
		s.mu.Lock()
		item := s.pending
		s.pending = nil
		if item == nil {
			s.writing = false
			if s.idleCh != nil {
				close(s.idleCh)
				s.idleCh = nil
			}
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()

		s.writeMu.Lock()
		err := s.writeBytes(item.raw)
		s.writeMu.Unlock()

		s.mu.Lock()
		superseded := s.pending != nil || s.gen != item.gen
		if err == nil {
			s.persisted = item.data
		} else if !superseded {
			// Revert unpersisted value when no newer update is queued.
			s.data = s.persisted
		}
		s.mu.Unlock()

		for _, cb := range item.callbacks {
			cb(err)
		}
	}
}

// flush waits for any in-flight or queued background settings writes to finish.
func (s *settingsStore) flush() {
	s.mu.RLock()
	ch := s.idleCh
	s.mu.RUnlock()
	if ch != nil {
		<-ch
	}
}
