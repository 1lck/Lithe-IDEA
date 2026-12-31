package pluginpkg

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
)

const (
	// stagingDirectory and trashDirectory are reserved names below the plugin
	// root. A directory whose name starts with a dot is never an installed
	// plugin, which is also why a plugin ID may not start with one.
	stagingDirectory = ".staging"
	trashDirectory   = ".trash"
	stagingSweepLock = ".staging-sweep.lock"
	// StateDirectory is where the programs of installed plugins keep their
	// writable state, one directory per plugin ID; see RemoveState.
	StateDirectory = ".state"
)

// StateRoot returns the writable state directory of one installed plugin.
// It is outside every installed version, and RemoveState owns its cleanup.
// The caller must supply a validated plugin identity.
func StateRoot(root, pluginID string) string {
	return filepath.Join(root, StateDirectory, pluginID)
}

// DataRoot returns the plugin-wide writable ${stateDir} of one installed
// plugin. It survives disabling and version updates, stays isolated from
// host-managed subdirectories under StateRoot, and is removed by RemoveState
// when the plugin is uninstalled. The caller must supply a validated plugin ID.
func DataRoot(root, pluginID string) string {
	return filepath.Join(StateRoot(root, pluginID), "data")
}

// Installed is one plugin package version present in the root.
type Installed struct {
	// ID is the plugin identifier the package was installed under.
	ID string
	// Version is the package version.
	Version string
	// Path is the directory this version occupies.
	Path string
}

// ProtectStaging holds the temporary package directories against startup
// cleanup. Keep the lock from before creating any files until publication or
// cleanup. Other installations can still prepare their own directories.
func ProtectStaging(ctx context.Context, root string) (func() error, error) {
	if err := checkRoot(root); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	return filelock.AcquireShared(ctx, filepath.Join(root, stagingSweepLock))
}

// Sweep removes what an interrupted install or uninstall left behind when
// no operation in any desktop process is using the temporary directories.
//
// Nothing else cleans the staging and trash areas: a process killed mid-install, or
// a delete that failed, leaves a complete extracted package there. A busy
// sweep waits for a later process startup rather than blocking this one.
func Sweep(root string) (err error) {
	if err := checkRoot(root); err != nil {
		return err
	}
	var release func() error
	defer func() {
		if release != nil {
			err = errors.Join(err, release())
		}
	}()
	var failures []error
	for _, name := range []string{stagingDirectory, trashDirectory} {
		directory := filepath.Join(root, name)
		entries, err := os.ReadDir(directory)
		if err == nil && len(entries) != 0 && release == nil {
			release, err = filelock.TryAcquire(filepath.Join(root, stagingSweepLock))
			if errors.Is(err, filelock.ErrBusy) {
				return errors.Join(failures...)
			}
			if err != nil {
				return errors.Join(append(failures, err)...)
			}
			// An owner may have created, removed or published a package
			// between the unlocked probe and acquisition.
			entries, err = os.ReadDir(directory)
		}
		// log-exempt: 预期的缺失：插件根目录还没有该临时目录。
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		for _, entry := range entries {
			if err := removeAllWithRetry(filepath.Join(directory, entry.Name())); err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

// NewStaging creates a fresh staging directory below root.
//
// It lives under the root so that Install can rename it into place atomically:
// a rename across file systems is a copy, and an interrupted copy would leave a
// partial package behind.
func NewStaging(root string) (string, error) {
	if err := checkRoot(root); err != nil {
		return "", err
	}
	staging := filepath.Join(root, stagingDirectory)
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(staging, "package-")
}

// Install moves the validated staging directory into root as one plugin version.
// Staging must be on the same file system as root, which it is when it was
// created below the root's staging directory, because a rename across file
// systems is a copy and would not be atomic.
//
// Install does not read the manifest, check a signature or approve execution;
// callers do that before they get here, and the archive is already extracted
// into staging by then.
func Install(root, id, version, staging string) (Installed, error) {
	if err := checkRoot(root); err != nil {
		return Installed{}, err
	}
	if err := CheckIdentity("plugin ID", id); err != nil {
		return Installed{}, err
	}
	if err := CheckIdentity("plugin version", version); err != nil {
		return Installed{}, err
	}
	if staging == "" || !filepath.IsAbs(staging) {
		return Installed{}, fmt.Errorf("%w: staging directory must be an absolute path", ErrUnsafePath)
	}
	target := filepath.Join(root, id, version)
	switch _, err := os.Lstat(target); {
	case err == nil:
		return Installed{}, fmt.Errorf("%w: %s", ErrPackageExists, target)
	case !errors.Is(err, fs.ErrNotExist):
		return Installed{}, err
	}
	if err := os.MkdirAll(filepath.Join(root, id), 0o700); err != nil {
		return Installed{}, err
	}
	if err := renameWithRetry(staging, target); err != nil {
		return Installed{}, fmt.Errorf("install %s %s: %w", id, version, err)
	}
	return Installed{ID: id, Version: version, Path: target}, nil
}

// Uninstall removes one installed plugin version from root. The plugin's state
// directory is left untouched; RemoveState removes it when the whole plugin goes.
//
// The version directory is renamed into the trash area before it is deleted, so
// a failed delete never leaves a half-removed package that still looks installed.
func Uninstall(root, id, version string) error {
	_, scratch, err := moveToTrash(root, id, version)
	if err != nil {
		return err
	}
	removeErr := removeAllWithRetry(scratch)
	// The version is gone even when the delete failed, so drop the ID directory
	// instead of leaving an empty one behind. It only succeeds when it is empty.
	// log-exempt: 预期失败：同一插件仍有其他版本时目录非空，仅在目录为空时移除。
	_ = removeEmptyDirWithRetry(filepath.Join(root, id))
	return removeErr
}

// moveToTrash renames one installed version to a fresh name in the trash area.
func moveToTrash(root, id, version string) (target, scratch string, err error) {
	if err := checkRoot(root); err != nil {
		return "", "", err
	}
	if err := CheckIdentity("plugin ID", id); err != nil {
		return "", "", err
	}
	if err := CheckIdentity("plugin version", version); err != nil {
		return "", "", err
	}
	target = filepath.Join(root, id, version)
	switch _, err := os.Lstat(target); {
	case errors.Is(err, fs.ErrNotExist):
		return "", "", fmt.Errorf("%w: %s", ErrNotInstalled, target)
	case err != nil:
		return "", "", err
	}
	trash := filepath.Join(root, trashDirectory)
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return "", "", err
	}
	// A unique name that does not exist yet, so the rename cannot merge into an
	// earlier failure's leftovers.
	scratch, err = os.MkdirTemp(trash, "uninstall-")
	if err != nil {
		return "", "", err
	}
	if err := os.Remove(scratch); err != nil {
		return "", "", err
	}
	if err := renameWithRetry(target, scratch); err != nil {
		return "", "", fmt.Errorf("uninstall %s %s: %w", id, version, err)
	}
	return target, scratch, nil
}

// Aside is an installed version moved out of the way by SetAside.
type Aside struct{ target, scratch string }

// SetAside moves one installed version into the trash area, so another build of
// the same version can take its place. The caller holds ProtectStaging until it
// calls Restore or Discard: a sweep would otherwise delete the only copy.
func SetAside(root, id, version string) (Aside, error) {
	target, scratch, err := moveToTrash(root, id, version)
	return Aside{target, scratch}, err
}

// Restore puts the version back after its replacement could not be published.
func (a Aside) Restore() error { return renameWithRetry(a.scratch, a.target) }

// Discard deletes the replaced version. After a failure, Sweep collects it.
func (a Aside) Discard() error { return removeAllWithRetry(a.scratch) }

// RemoveState removes the state directory of plugin id below root, which its
// programs wrote while it was installed. The user's plugin settings live in the
// application preferences, not here. A missing directory is not an error.
//
// Like Uninstall, it renames the directory into the trash area before deleting
// it, so a failed delete never leaves half the state where a later installation
// of the plugin would read it.
func RemoveState(root, id string) error {
	if err := checkRoot(root); err != nil {
		return err
	}
	if err := CheckIdentity("plugin ID", id); err != nil {
		return err
	}
	target := StateRoot(root, id)
	switch info, err := os.Lstat(target); {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case !info.IsDir():
		// Only a plugin's directory is its state; anything else below the state
		// root belongs to the host.
		return fmt.Errorf("plugin state %s is not a directory", target)
	}
	trash := filepath.Join(root, trashDirectory)
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(trash, "state-")
	if err != nil {
		return err
	}
	if err := os.Remove(scratch); err != nil {
		return err
	}
	if err := renameWithRetry(target, scratch); err != nil {
		return fmt.Errorf("remove the state of %s: %w", id, err)
	}
	return removeAllWithRetry(scratch)
}

// List reports every installed plugin version, ordered by ID then version.
func List(root string) ([]Installed, error) {
	if err := checkRoot(root); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var installed []Installed
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		versions, err := os.ReadDir(filepath.Join(root, entry.Name()))
		if err != nil {
			return nil, err
		}
		for _, version := range versions {
			if !version.IsDir() || strings.HasPrefix(version.Name(), ".") {
				continue
			}
			installed = append(installed, Installed{
				ID:      entry.Name(),
				Version: version.Name(),
				Path:    filepath.Join(root, entry.Name(), version.Name()),
			})
		}
	}
	sort.Slice(installed, func(i, j int) bool {
		if installed[i].ID != installed[j].ID {
			return installed[i].ID < installed[j].ID
		}
		return installed[i].Version < installed[j].Version
	})
	return installed, nil
}

// checkRoot refuses a root that is not an absolute path, because every directory
// this package writes is derived from it.
func checkRoot(root string) error {
	if root == "" || !filepath.IsAbs(root) {
		return fmt.Errorf("%w: plugin root must be an absolute path", ErrUnsafePath)
	}
	return nil
}

// CheckIdentity refuses a plugin ID or version that cannot be a directory name.
// what names the value in the error, such as "plugin ID".
func CheckIdentity(what, value string) error {
	if value == "" {
		return fmt.Errorf("%w: empty %s", ErrInvalidIdentity, what)
	}
	if strings.HasPrefix(value, ".") {
		return fmt.Errorf("%w: %s %q starts with a dot", ErrInvalidIdentity, what, value)
	}
	if strings.ContainsAny(value, `/\`) {
		return fmt.Errorf("%w: %s %q contains a path separator", ErrInvalidIdentity, what, value)
	}
	if _, err := ValidatePath(value); err != nil {
		return fmt.Errorf("%w: %s %q is not a safe path segment", ErrInvalidIdentity, what, value)
	}
	return nil
}
