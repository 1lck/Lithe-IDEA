package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeroot"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// The marker is a tombstone, not a grant. Only the first publication and a
// verified upgrade can link the signed envelope into this host-owned directory.
// A fresh extraction (even of identical bytes) cannot reuse the file identity.
// Bind the name to the root and reviewed receipt as well as the file itself.
func (s *Service) proofPath(record plugintrust.Record) (string, error) {
	if err := pluginpkg.CheckIdentity("plugin ID", record.PluginID); err != nil {
		return "", err
	}
	if err := pluginpkg.CheckIdentity("version", record.Version); err != nil {
		return "", err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	name := hashHex(append([]byte(s.normalizedRoot+"\x00"), data...))
	return filepath.Join(".bundled", record.PluginID, "native", name), nil
}

func (s *Service) hasProof(record plugintrust.Record) (bool, error) {
	name, err := s.proofPath(record)
	if err != nil {
		return false, err
	}
	link, err := os.Lstat(filepath.Join(s.Root, name))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !link.Mode().IsRegular() {
		return false, errors.Join(ErrPackageRead, err)
	}
	doc, err := os.Lstat(filepath.Join(s.Root, record.PluginID, record.Version, publisherFile))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil && doc.Mode().IsRegular() && os.SameFile(link, doc), err
}

func (s *Service) clearProof(id string) (err error) {
	if err := pluginpkg.CheckIdentity("plugin ID", id); err != nil {
		return err
	}
	root, err := nativeroot.Open(s.Root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return root.RemoveAll(filepath.Join(".bundled", id, "native"))
}

func (s *Service) verifiedTree(ctx context.Context, id, version, path, digest string, review plugintrust.Review) (plugininstall.InstalledTree, error) {
	tree, err := plugininstall.InspectInstalled(ctx, path)
	if err != nil || tree.ContentDigest != digest {
		return plugininstall.InstalledTree{}, errors.Join(ErrPackageRead, err)
	}
	return tree, s.distribution.catalog.verifyPackage(id, version, path, review, tree)
}

// Called under the publication locks, after the reviewed package was renamed
// and its approval saved. A failed link leaves a normal, unprivileged install.
func (s *Service) bindProof(ctx context.Context, id, version string, directory os.FileInfo) (err error) {
	record, ok, err := s.Manager.Approval(id, version)
	if err != nil || !ok || record.PluginID != id || record.Version != version {
		return errors.Join(ErrPackageRead, err)
	}
	name, err := s.proofPath(record)
	if err != nil {
		return err
	}
	root, err := nativeroot.Open(s.Root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	pkg := filepath.Join(id, version)
	current, err := root.Lstat(pkg)
	if err != nil || !os.SameFile(directory, current) {
		return errors.Join(ErrPackageRead, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := root.Mkdir(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	return root.Link(filepath.Join(pkg, publisherFile), name)
}

// hostInstalled reports whether path is still the installation this host made and
// verified: the live proof names it and its bytes match the receipt. It does not
// ask the current catalog, because a newer client need not pin the old version
// or its key. The package that replaces it is what has to verify.
func (s *Service) hostInstalled(ctx context.Context, path string, record plugintrust.Record) (bool, error) {
	if ok, err := s.hasProof(record); err != nil || !ok {
		return false, err
	}
	tree, err := plugininstall.InspectInstalled(ctx, path)
	if err != nil || tree.ContentDigest != record.ContentDigest {
		return false, errors.Join(ErrPackageRead, err)
	}
	return true, nil
}

// Capture continuity before publication. Neither an old receipt nor a new
// signed package alone is an upgrade. Core selects the base even when disabled.
func (s *Service) updateBase(ctx context.Context, id, version string) (bool, error) {
	if !s.distribution.catalog.selected(id, version) {
		return false, nil
	}
	entries, err := s.CurrentInstalled(ctx)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		base := entry.Installed
		if base.ID != id || base.Version == version {
			continue
		}
		record, found, err := s.Manager.Approval(id, base.Version)
		if err != nil || !found || record.PluginID != id || record.Version != base.Version {
			return false, err
		}
		return s.hostInstalled(ctx, base.Path, record)
	}
	return false, nil
}

// Both interactive commits and pending activation run this inside their existing
// installation locks. A successful non-official replacement ends continuity.
func (s *Service) prepareNativeUpdate(ctx context.Context, id, version, path, digest string, review plugintrust.Review) (func(bool) error, error) {
	marker, err := exists(filepath.Join(s.Root, ".bundled", id, "native"))
	if err != nil || !marker {
		return func(bool) error { return nil }, err
	}
	continuous, err := s.updateBase(ctx, id, version)
	if err != nil {
		return nil, err
	}
	var tree plugininstall.InstalledTree
	if continuous {
		tree, err = s.verifiedTree(ctx, id, version, path, digest, review)
		if err != nil {
			return nil, err
		}
	}
	return func(approved bool) error {
		if err := s.clearProof(id); err != nil || !approved || !continuous {
			return err
		}
		current, err := s.settingsEntry(ctx, id)
		if err != nil || current.Installed.Version != version {
			return err
		}
		return s.bindProof(ctx, id, version, tree.Directory)
	}, nil
}

// Reconcile manual deletion even if this build no longer ships the plugin.
// Re-read under the same locks as CommitInstall so a reinstall cannot lose its
// new receipt. Never remove the per-ID marker itself.
func (s *Service) pruneRemovedBundles(ctx context.Context) (err error) {
	if seen, err := exists(filepath.Join(s.Root, ".bundled")); err != nil || !seen {
		return err
	}
	approvals := plugintrust.New(s.preferences)
	unlock, err := s.lockPackageChanges(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	records, err := approvals.List()
	if err != nil {
		return err
	}
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A missing package is then this host's doing, not a manual deletion.
		if interrupted, err := s.bundleUpgradeBegun(record.PluginID); err != nil {
			return err
		} else if interrupted {
			continue
		}
		name, err := s.proofPath(record)
		if err != nil {
			return err
		}
		linked, err := exists(filepath.Join(s.Root, name))
		if err != nil {
			return err
		}
		if !linked && record.Source != plugintrust.Bundled {
			continue
		}
		if linked {
			if live, err := s.hasProof(record); err != nil {
				return err
			} else if live {
				continue
			}
			if err := s.clearProof(record.PluginID); err != nil {
				return err
			}
		} else if installed, err := exists(filepath.Join(s.Root, record.PluginID, record.Version)); err != nil {
			return err
		} else if installed {
			continue
		}
		if err := approvals.Forget(record.PluginID, record.Version); err != nil {
			return err
		}
	}
	return nil
}
