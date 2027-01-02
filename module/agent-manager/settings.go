package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
)

// The module's settings are its own file, not values Lithe stores: they start as what the built-in
// AI had, which only the module can read. The page that shows them is in settings_view.go.
const (
	alertsPanel      = "panel"
	alertsIndicators = "indicators"
	alertsToast      = "toast"

	placeEditor  = "editor"
	placeSidebar = "sidebar"

	// permissionsAgent leaves a new conversation to what its CLI is set to.
	permissionsAgent = "agent"

	idleNever   = "off"
	idleDefault = "15"

	// keySwitchTimeout bounds moving the keys. A keychain may ask the user first.
	keySwitchTimeout = time.Minute
)

// agentSettingKeys are the fields of the file the settings page changes.
var agentSettingKeys = [...]string{"agentSessionsMcpSearch", "agentAlertsMode", "agentIdleMinutes", "agentVersionCheckOff", "providerKeyStorage", "agentConversationPlace", "agentStartPermissions", "agentFavoriteModels", "agentLastAgent"}

var errKeySwitchRunning = errors.New("the keys are still being moved")

// preferences are the settings in force and the file they are kept in.
type preferences struct {
	current atomic.Pointer[agentSettings]
	// changing is held while a change is written.
	changing sync.Mutex
	// keys is the switch of the key storage under way or done last, nil once its
	// failure was shown.
	keys atomic.Pointer[keySwitch]
	// reverted counts the changes the page has to take back; see settingID.
	reverted atomic.Uint32
}

// get is the settings in force. They are never changed in place.
func (p *preferences) get() *agentSettings {
	if settings := p.current.Load(); settings != nil {
		return settings
	}
	return &agentSettings{}
}

// keySwitch is one move of the provider keys; err may be read once done is closed.
type keySwitch struct {
	target string
	done   chan struct{}
	err    error
}

func (s *keySwitch) running() bool {
	if s == nil {
		return false
	}
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

// loadSettings reads the module's settings, with what the built-in AI had on the first start.
func loadSettings(state string) (*agentSettings, error) {
	settings, err := desktopSettings(state)
	if err != nil || settings != nil {
		return settings, err
	}
	root, err := os.OpenRoot(state)
	if errors.Is(err, os.ErrNotExist) {
		return &agentSettings{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	settings, err = readAgentSettings(root, managerSettings)
	if settings == nil {
		settings = &agentSettings{}
	}
	return settings, err
}

// changeSettings writes the settings after edit and then puts them in force.
func (m *module) changeSettings(edit func(*agentSettings)) error {
	m.settings.changing.Lock()
	defer m.settings.changing.Unlock()
	next := *m.settings.get()
	edit(&next)
	if err := os.MkdirAll(m.state, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(m.state)
	if err != nil {
		return err
	}
	defer root.Close()
	before, err := importRead(root, managerSettings, maxImportBytes)
	if err != nil {
		return err
	}
	// Fields the module does not know stay as they are.
	fields, changed := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if before != nil {
		if err := json.Unmarshal(before, &fields); err != nil {
			return err
		}
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &changed); err != nil {
		return err
	}
	for _, key := range agentSettingKeys {
		delete(fields, key)
		if value, ok := changed[key]; ok {
			fields[key] = value
		}
	}
	if err := importJSON(root, managerSettings, before, fields); err != nil {
		return err
	}
	m.settings.current.Store(&next)
	return nil
}

// setMCPSearch starts or stops answering MCP clients. The switch is on only once the server runs.
func (m *module) setMCPSearch(on bool) error {
	if on {
		if err := m.startMCP(); err != nil {
			return err
		}
	}
	err := m.changeSettings(func(s *agentSettings) { s.MCPSearch = on })
	if !on || err != nil {
		m.closeMCP()
	}
	return err
}

// switchKeyStorage moves the provider keys to mode without waiting for them. They are copied first
// and leave the old place only once the file names the new one, so an interruption loses none.
func (m *module) switchKeyStorage(mode string) (*keySwitch, error) {
	// Not the store's own mode: asking for it waits for a keychain that is asking the user.
	if credentials.NormalizeProviderKeyStorage(m.settings.get().KeyStorage) == mode {
		return nil, nil
	}
	before := m.settings.keys.Load()
	next := &keySwitch{target: mode, done: make(chan struct{})}
	if before.running() || !m.settings.keys.CompareAndSwap(before, next) {
		return nil, errKeySwitchRunning
	}
	go func() {
		defer close(next.done)
		ctx, cancel := context.WithTimeout(context.Background(), keySwitchTimeout)
		defer cancel()
		if next.err = m.providerKeys.Stage(ctx, mode); next.err == nil {
			if next.err = m.changeSettings(func(s *agentSettings) { s.KeyStorage = mode }); next.err != nil {
				next.err = errors.Join(next.err, m.providerKeys.Discard())
			} else {
				next.err = m.providerKeys.Complete(ctx, mode)
			}
		}
		m.failed("provider_key_storage", next.err)
	}()
	return next, nil
}

// resumeKeySwitch finishes a move that ended with the process.
func (m *module) resumeKeySwitch() {
	ctx, cancel := context.WithTimeout(context.Background(), keySwitchTimeout)
	defer cancel()
	m.failed("provider_key_storage", m.providerKeys.Resume(ctx))
}

func newProviderKeys(state string, settings *agentSettings) *credentials.ProviderKeyStore {
	return credentials.NewProviderKeyStore(filepath.Join(state, managerKeys), nil, settings.KeyStorage)
}
