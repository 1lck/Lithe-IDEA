package workbench

import (
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
)

type memoryCredentialBackend struct {
	mu     sync.Mutex
	items  map[string]string
	getErr error
	setErr error
}

func (m *memoryCredentialBackend) Get(service, account string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getErr != nil {
		return "", m.getErr
	}
	if v, ok := m.items[service+"|"+account]; ok {
		return v, nil
	}
	return "", credentials.ErrNotFound
}

func (m *memoryCredentialBackend) Set(service, account, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.setErr != nil {
		return m.setErr
	}
	if m.items == nil {
		m.items = map[string]string{}
	}
	m.items[service+"|"+account] = secret
	return nil
}

func (m *memoryCredentialBackend) Delete(service, account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[service+"|"+account]; !ok {
		return credentials.ErrNotFound
	}
	delete(m.items, service+"|"+account)
	return nil
}
