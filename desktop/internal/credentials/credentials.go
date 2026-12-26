// Package credentials keeps plugin secrets in the platform secret store.
//
// Core owns the rules of the plugin contract (key alphabet, size limits,
// permissions); this package only does the I/O. It never logs a key or a secret,
// and of the installation it writes none to a file: a sandbox preview is the one
// run that keeps secrets on disk, inside the profile directory that is itself
// deleted at the next fresh start (profile.go).
//
// Each plugin gets a secret-store service of its own, so one query removes
// everything a plugin stored and no key a plugin chooses can reach another
// plugin's items. The contract names the plugin ID as the namespace, not the
// workspace, because credentials/get carries no context; a plugin that wants a
// per-project secret puts the project in the key.
package credentials

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// ServicePrefix is the secret-store service of the Viva client. The plugin ID is
// appended per plugin. It differs from the older clients' prefix on purpose: the
// two can be installed side by side and must not overwrite each other.
const ServicePrefix = "app.lithe.viva.plugin-credentials"

const (
	// MaxKeyBytes and MaxSecretBytes are the contract's limits.
	MaxKeyBytes    = 128
	MaxSecretBytes = 16 * 1024
)

var (
	// ErrNotFound reports that a backend holds nothing for the item.
	ErrNotFound = errors.New("credential not found")
	// ErrTooLarge reports a secret the platform store cannot hold (Windows
	// Credential Manager caps a blob at 2560 bytes).
	ErrTooLarge = errors.New("credential is too large for the platform secret store")
	// ErrInvalid reports a malformed plugin ID, key or secret.
	ErrInvalid = errors.New("invalid credential request")
)

// Backend is one platform secret store. Errors other than ErrNotFound and
// ErrTooLarge are returned as they are and never contain the secret.
type Backend interface {
	Get(service, account string) (string, error)
	Set(service, account, secret string) error
	Delete(service, account string) error
}

// Store is the credential service of one client.
type Store struct {
	backend Backend
	mu      sync.Mutex
}

// New returns a store over a backend.
func New(backend Backend) *Store {
	return &Store{backend: backend}
}

// Default uses the platform store, or the profile's own store in a sandbox preview.
func Default() *Store {
	return New(platformStore())
}

// Service is the secret-store service name of one plugin.
func Service(pluginID string) string { return ServicePrefix + "." + pluginID }

func validate(pluginID, key string) error {
	if pluginID == "" || len(pluginID) > 128 || strings.ContainsAny(pluginID, "\x00\r\n") {
		return fmt.Errorf("%w: plugin ID", ErrInvalid)
	}
	if key == "" || len(key) > MaxKeyBytes {
		return fmt.Errorf("%w: key", ErrInvalid)
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '_' || c == ':' || c == '-':
		default:
			return fmt.Errorf("%w: key", ErrInvalid)
		}
	}
	return nil
}

// run bounds a blocking platform call by the request's context. The call itself
// cannot be interrupted, so it finishes in the background and its result is dropped.
func run[T any](ctx context.Context, call func() (T, error)) (T, error) {
	type outcome struct {
		value T
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		value, err := call()
		done <- outcome{value, err}
	}()
	select {
	case result := <-done:
		return result.value, result.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

// Get reads a plugin's secret only from the Viva client's store.
func (s *Store) Get(ctx context.Context, pluginID, key string) (string, bool, error) {
	return s.get(ctx, pluginID, key, s.backend.Get)
}

// GetNoUI restores a saved credential without requesting Keychain authorization.
// Never retry a failed silent read with an interactive one.
func (s *Store) GetNoUI(ctx context.Context, pluginID, key string) (string, bool, error) {
	if b, ok := s.backend.(interface {
		GetNoUI(service, account string) (string, error)
	}); ok {
		return s.get(ctx, pluginID, key, b.GetNoUI)
	}
	return s.Get(ctx, pluginID, key)
}

func (s *Store) get(ctx context.Context, pluginID, key string, read func(string, string) (string, error)) (string, bool, error) {
	if err := validate(pluginID, key); err != nil {
		return "", false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	secret, err := run(ctx, func() (string, error) { return read(Service(pluginID), key) })
	switch {
	case err == nil:
		return secret, true, nil
	case errors.Is(err, ErrNotFound):
		return "", false, nil
	}
	return "", false, err
}

// Set stores a plugin's secret.
func (s *Store) Set(ctx context.Context, pluginID, key, secret string) error {
	if err := validate(pluginID, key); err != nil {
		return err
	}
	if len(secret) > MaxSecretBytes {
		return fmt.Errorf("%w: secret", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := run(ctx, func() (struct{}, error) { return struct{}{}, s.backend.Set(Service(pluginID), key, secret) })
	return err
}

// Delete removes a plugin's secret from the Viva client's store; an older client's item
// stays for that client. Deleting what is not there succeeds.
func (s *Store) Delete(ctx context.Context, pluginID, key string) error {
	if err := validate(pluginID, key); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := run(ctx, func() (struct{}, error) { return struct{}{}, s.backend.Delete(Service(pluginID), key) })
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}
