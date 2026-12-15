package credentials

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/sandboxprofile"
)

// profileBackend keeps secrets in the preview profile of scripts/desktop/sandbox.mjs instead of
// the platform secret store. The platform store is the user's, not the application's: on Windows
// and Linux it is one Credential Manager or Secret Service under the machine account, so a
// preview signing out would delete the token the installed application saved. Everything this
// backend writes is inside the profile directory, which the launcher wipes at the next fresh
// start and keeps when it starts with keep=1, so a preview starts with no sign-in and leaves no
// trace on the machine.
//
// The files are owner-only and named by a digest of the service and the account, so neither a
// plugin ID nor a key becomes a path. This is a secret store for a throwaway profile, not the
// platform's protection: the profile directory is the same one the preview keeps its settings,
// history and logs in.
type profileBackend struct{}

// profileDirectory is where the secrets of a preview profile are kept.
func profileDirectory() string { return filepath.Join(sandboxprofile.Directory(), "credentials") }

// platformStore is the secret store of a normal run, and the profile's own store in a preview.
func platformStore() Backend {
	if sandboxprofile.Active() {
		return profileBackend{}
	}
	return platformBackend()
}

func (profileBackend) path(service, account string) (string, error) {
	directory := sandboxprofile.Directory()
	if directory == "" {
		return "", errors.New("no sandbox profile is active")
	}
	digest := sha256.Sum256([]byte(service + "\x00" + account))
	return filepath.Join(profileDirectory(), hex.EncodeToString(digest[:])), nil
}

func (b profileBackend) Get(service, account string) (string, error) {
	file, err := b.path(service, account)
	if err != nil {
		return "", err
	}
	secret, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return string(secret), nil
}

func (b profileBackend) Set(service, account, secret string) error {
	file, err := b.path(service, account)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	// The file is written whole and renamed into place, so a preview that is killed while
	// signing in leaves either the old secret or the new one, never half of one.
	temp, err := os.CreateTemp(filepath.Dir(file), ".credential-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		_ = os.Remove(name)
		return err
	}
	if _, err := temp.WriteString(secret); err != nil {
		_ = temp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, file); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func (b profileBackend) Delete(service, account string) error {
	file, err := b.path(service, account)
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	return nil
}
