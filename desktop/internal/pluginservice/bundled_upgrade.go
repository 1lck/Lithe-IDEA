package pluginservice

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

// Note: .agents/notes/implemented/architecture/2026-12-19-native-view-admission.md

// upgradeIntent records that this host is replacing a bundled package. It lives
// beside the proof, so whatever ends the proof (an uninstall, a manual install)
// ends the intent too. No proof has this name: those are SHA-256 digests.
const upgradeIntent = "upgrading"

func (s *Service) upgradeIntentPath(id string) string {
	return filepath.Join(s.Root, ".bundled", id, "native", upgradeIntent)
}

func (s *Service) bundleUpgradeBegun(id string) (bool, error) {
	if err := pluginpkg.CheckIdentity("plugin ID", id); err != nil {
		return false, err
	}
	return exists(s.upgradeIntentPath(id))
}

func (s *Service) beginBundleUpgrade(id string) error {
	return os.MkdirAll(s.upgradeIntentPath(id), 0o700)
}

// bundleSettled answers the usual start without taking a lock or hashing a
// package: the shipped archive is what is installed, or the user removed it.
func (s *Service) bundleSettled(b plugininstall.Bundle) (bool, error) {
	if begun, err := s.bundleUpgradeBegun(b.ID); err != nil || begun {
		return false, err
	}
	if installed, err := exists(filepath.Join(s.Root, b.ID)); err != nil || !installed {
		return !installed, err
	}
	if installed, err := exists(filepath.Join(s.Root, b.ID, b.Version)); err != nil || !installed {
		return false, err
	}
	record, found, err := s.Manager.Approval(b.ID, b.Version)
	return found && record.ArchiveSHA256 == b.SHA256, err
}

// wantsBundle decides whether b replaces what is installed. Only an unchanged
// installation made by this host follows the client. A removed plugin, a manual
// installation and a newer version stay as they are.
func (s *Service) wantsBundle(ctx context.Context, b plugininstall.Bundle) (bool, error) {
	if begun, err := s.bundleUpgradeBegun(b.ID); err != nil || begun {
		return begun, err
	}
	entries, err := s.CurrentInstalled(ctx)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		base := entry.Installed
		if base.ID != b.ID {
			continue
		}
		record, found, err := s.Manager.Approval(b.ID, base.Version)
		if err != nil || !found {
			return false, err
		}
		if base.Version != b.Version {
			// Core orders versions, as it does when it selects the current one.
			choice, err := s.kernel.SelectInstalledPluginVersions(ctx, []core.InstalledPluginFact{
				{PluginID: b.ID, Version: base.Version}, {PluginID: b.ID, Version: b.Version},
			}, true)
			if err != nil || len(choice.Selected) != 1 || choice.Selected[0] != 1 {
				return false, err
			}
		} else if record.ArchiveSHA256 == b.SHA256 {
			return false, nil
		}
		return s.hostInstalled(ctx, base.Path, record)
	}
	return false, nil
}

// upgradeBundle runs inside the plugin's lifecycle lane with staging protected.
// The version number alone does not identify a package: a rebuilt module may
// keep it while its bytes and signing key change, so the same version is replaced
// in place. The user's choice to disable the plugin is kept.
func (s *Service) upgradeBundle(ctx context.Context, b plugininstall.Bundle) (err error) {
	if wanted, err := s.wantsBundle(ctx, b); err != nil || !wanted {
		return err
	}
	plan, err := s.Installer.PrepareBundle(ctx, s.Root, s.distribution.archives, b)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Installer.Discard(plan)) }()
	// Nothing installed is touched until the replacement has fully verified.
	tree, err := s.verifiedTree(ctx, plan.ID, plan.Version, plan.Staging, plan.ContentDigest, plan.Review)
	if err != nil {
		return err
	}
	work, finish, err := s.beginRuntimeInstallation(ctx, b.ID)
	if err != nil {
		return err
	}
	defer finish()
	unlockChanges, err := s.lockPackageChanges(work)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlockChanges()) }()
	if err := work.Err(); err != nil {
		return err
	}
	// From here until the new proof, a killed process leaves the intent, and the
	// next start repeats the replacement instead of reading it as a removal.
	resumed, err := s.bundleUpgradeBegun(b.ID)
	if err != nil {
		return err
	}
	if err := s.beginBundleUpgrade(b.ID); err != nil {
		return err
	}
	// Nothing changed after all. An earlier process's intent still stands: what
	// it left installed is incomplete, so the next start has to try again.
	abandon := func() error {
		if resumed {
			return nil
		}
		return os.Remove(s.upgradeIntentPath(b.ID))
	}
	occupied, err := exists(filepath.Join(s.Root, b.ID, b.Version))
	if err != nil {
		return err
	}
	var previous pluginpkg.Aside
	if occupied {
		if previous, err = pluginpkg.SetAside(s.Root, b.ID, b.Version); err != nil {
			// Typically a running program of the old version. Nothing moved.
			return errors.Join(err, abandon())
		}
	}
	out := s.publishInstall(work, plan)
	if !out.Installed {
		if occupied {
			if err := previous.Restore(); err != nil {
				return errors.Join(out.CommitErr, err)
			}
		}
		return errors.Join(out.CommitErr, abandon())
	}
	if occupied {
		defer func() { err = errors.Join(err, previous.Discard()) }()
	}
	if err := errors.Join(out.ApprovalErr, out.EnableErr); err != nil {
		return err
	}
	if err := s.clearProof(b.ID); err != nil {
		return err
	}
	return s.bindProof(work, plan.ID, plan.Version, tree.Directory)
}
