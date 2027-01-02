package pluginservice

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// bundledIconScheme addresses an icon inside the executable. No index can name one:
// Core accepts only web addresses there.
const bundledIconScheme = "lithe-bundled-icon:"

// BundledIcon is the SVG or PNG a BundledCatalog listing's Icon addresses, and whether
// address is such an address. Any other icon is read through the marketplace.
func (s *Service) BundledIcon(address string) ([]byte, bool) {
	id, ok := strings.CutPrefix(address, bundledIconScheme)
	if !ok {
		return nil, false
	}
	for _, b := range s.distribution.bundles {
		if b.ID == id && len(b.Icon) > 0 {
			return b.Icon, true
		}
	}
	return nil, false
}

// BundledCatalog reads only the executable's pins, never the installation
// inventory or the network. Update-only pins have no ZIP.
func (s *Service) BundledCatalog() []core.MarketplacePlugin {
	var plugins []core.MarketplacePlugin
	for _, b := range s.distribution.bundles {
		name := b.DisplayName
		if name == "" {
			name = b.ID
		}
		var icon *string
		if len(b.Icon) > 0 {
			address := bundledIconScheme + b.ID
			icon = &address
		}
		plugin := core.MarketplacePlugin{
			Bundled: true, Optional: b.Optional, ID: b.ID, Name: name, Author: b.Vendor, Icon: icon, LatestVersion: b.Version,
			Availability: core.MarketplaceAvailability{Status: "available", Version: b.Version},
		}
		if listing := b.Listing; listing != nil {
			plugin.Description, plugin.LocalizedDescriptions = listing.Description, listing.LocalizedDescriptions
			plugin.Overview, plugin.LocalizedOverviews = listing.Overview, listing.LocalizedOverviews
			plugin.Tags, plugin.License = listing.Tags, listing.License
			plugin.Experimental = listing.Experimental
			if listing.Homepage != "" {
				plugin.Homepage = &listing.Homepage
			}
		}
		plugins = append(plugins, plugin)
	}
	return plugins
}

// MatchesBundledArchive identifies an offline restore for display only. It
// cannot grant native consent or change the stored disk approval.
func (s *Service) MatchesBundledArchive(id, version, digest string) bool {
	if digest == "" {
		return false
	}
	for _, b := range s.distribution.bundles {
		if b.ID == id && b.Version == version && b.SHA256 == digest {
			return true
		}
	}
	return false
}

// PrepareBundledRestore runs under the review worker's staging guard. Resolve
// the archive and all trust material from the distribution, not the UI row.
func (s *Service) PrepareBundledRestore(ctx context.Context, id, version string) (plugininstall.Plan, error) {
	for _, b := range s.distribution.bundles {
		if b.ID != id || b.Version != version {
			continue
		}
		plan, err := s.Installer.PrepareBundle(ctx, s.Root, s.distribution.archives, b)
		if err != nil {
			return plugininstall.Plan{}, err
		}
		if _, err := s.verifiedTree(ctx, plan.ID, plan.Version, plan.Staging, plan.ContentDigest, plan.Review); err != nil {
			return plugininstall.Plan{}, errors.Join(err, s.Installer.Discard(plan))
		}
		// This is a user-reviewed local install, not a first-install receipt.
		// Never recreate the native proof or reuse the original approval.
		plan.Source, plan.Decision = plugintrust.Disk, plugintrust.Decision{}
		return plan, nil
	}
	return plugininstall.Plan{}, plugininstall.ErrRequest
}

// InstallBundled runs on the inventory worker before the first discovery. It
// installs a bundled plugin once, and afterwards keeps that installation at the
// version this client ships.
// No package is loaded or started here. One damaged archive cannot hide peers.
func (s *Service) InstallBundled(ctx context.Context) error {
	var failures []error
	if err := s.pruneRemovedBundles(ctx); err != nil {
		failures = append(failures, err)
	}
	if len(s.distribution.bundles) == 0 {
		return errors.Join(failures...)
	}
	for _, bundle := range s.distribution.bundles {
		if ctx.Err() != nil {
			return errors.Join(append(failures, ctx.Err())...)
		}
		if err := s.installBundle(ctx, bundle); err != nil {
			failures = append(failures, fmt.Errorf("bundle %s@%s: %w", bundle.ID, bundle.Version, err))
		}
	}
	return errors.Join(failures...)
}

func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *Service) installBundle(ctx context.Context, b plugininstall.Bundle) (err error) {
	if err := pluginpkg.CheckIdentity("plugin ID", b.ID); err != nil {
		return err
	}
	// The marker is per ID, not version. It must outlive package, state and
	// approval removal, including a manual deletion of the package directory.
	markers := filepath.Join(s.Root, ".bundled")
	marker := filepath.Join(markers, b.ID)
	if seen, err := exists(marker); err != nil {
		return err
	} else if seen {
		if settled, err := s.bundleSettled(b); settled || err != nil {
			return err
		}
	} else if b.Optional {
		// Optional official modules are offered in the offline official catalog
		// for on-demand installation and are never pre-installed on startup.
		return nil
	}
	ticket := s.ReserveLifecycle(b.ID)
	defer ticket.Release()
	if err := ticket.Acquire(ctx); err != nil {
		return err
	}
	release, err := pluginpkg.ProtectStaging(ctx, s.Root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	// Serialize with installs and removals in other processes. Do not hold the
	// global publication lock while hashing, extracting or reviewing a package.
	unlock, err := s.lockPluginLifecycle(ctx, b.ID)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	if seen, err := exists(marker); err != nil {
		return err
	} else if seen {
		return s.upgradeBundle(ctx, b)
	} else if b.Optional {
		return nil
	}
	if err := os.MkdirAll(markers, 0o700); err != nil {
		return err
	}
	if installed, err := exists(filepath.Join(s.Root, b.ID)); err != nil {
		return err
	} else if installed {
		// Any existing version, even disabled or manually installed, wins.
		return os.Mkdir(marker, 0o700)
	}
	plan, err := s.Installer.PrepareBundle(ctx, s.Root, s.distribution.archives, b)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Installer.Discard(plan)) }()
	// Verify before claiming the one-time marker. A bad signature must not
	// consume the claim, publish a package, or create an installation receipt.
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
	// Claim before publication so a crash after the rename cannot make a
	// subsequent uninstall reversible. A rejected commit remains retryable.
	if err := os.Mkdir(marker, 0o700); err != nil {
		return err
	}
	out := s.publishInstall(work, plan)
	if !out.Installed {
		return errors.Join(out.CommitErr, os.Remove(marker))
	}
	if err := errors.Join(out.ApprovalErr, out.EnableErr); err != nil {
		return err
	}
	return s.bindProof(work, plan.ID, plan.Version, tree.Directory)
}
