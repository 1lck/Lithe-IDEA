package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// NativeConsent is chosen by the host, never by a plugin declaration.
type NativeConsent uint8

const (
	NativeCheck NativeConsent = iota
	NativeOnce
	NativeSession
	// NativeAlways trusts every native view of the plugin at exactly the package
	// digest shown. Updating the plugin or any change to its code asks again;
	// uninstalling revokes it. Integrity checks still run each time.
	NativeAlways
)

// ErrNativeConsent means no reusable consent covers this showing.
var ErrNativeConsent = errors.New("native view needs consent")

// NativeAdmission may commit a session grant only after successful mounting.
// Remember runs on the UI thread and touches memory only; Persist does the file
// write of an always-trust grant and must run on a worker.
type NativeAdmission struct {
	Invoke    NativeInvoke
	Execution nativeplugin.Execution
	Remember  func()
	Persist   func() error
	// Watch subscribes one mounted native view to backend lithe/host/views/notify
	// broadcasts for its plugin and workspace, returning an unwatch function.
	Watch func(func(topic string, payload []byte) bool) func()

	// Terminal providers need the very same approval for the per-load Core check.
	permissions []string
	consented   bool
	generation  uint64
	grant       nativeGrant
}

// The lifecycle coordinator owns these in-memory grants across windows. Its
// existing root/ID lane revokes all surfaces on reservation or displacement.
type nativeGrant struct {
	directory                               os.FileInfo
	version, path, manifest, approval, tree string
	view                                    core.PluginNativeView
}

func (g nativeGrant) matches(other nativeGrant) bool {
	return g.directory != nil && os.SameFile(g.directory, other.directory) &&
		g.version == other.version && g.path == other.path && g.manifest == other.manifest &&
		g.approval == other.approval && g.tree == other.tree && g.view.SameView(other.view)
}

// NativeCandidate is a memory-only hint for Draw, never a load decision.
func (s *Service) NativeCandidate(source NativeSource) bool {
	if s == nil || s.normalizedRoot == "" {
		return false
	}
	if s.distribution.catalog.selected(source.PluginID, source.Version) {
		// A pin only schedules the worker; it cannot skip the consent check.
		return true
	}
	key := runtimePreparationKey{root: s.normalizedRoot, plugin: source.PluginID}
	lifecycleCoordinator.mu.Lock()
	defer lifecycleCoordinator.mu.Unlock()
	if _, ok := lifecycleCoordinator.native[key][source.Surface]; ok {
		return true
	}
	// Until a worker has read the always-trust file, ask the worker: a plugin
	// the user does not trust only returns to the consent dialog.
	trusted, loaded := plugintrust.NewNativeTrust(s.preferences).Known(source.PluginID)
	return trusted || !loaded
}

// NativeTrustedPlugins lists the plugin IDs the user granted an always-trust
// grant for native views. The plugin page shows a revoke entry for each.
func (s *Service) NativeTrustedPlugins() ([]string, error) {
	if s == nil {
		return nil, ErrAssembly
	}
	return plugintrust.NewNativeTrust(s.preferences).All()
}

// RevokeNativeTrust forgets the user's always-trust grant for a plugin's native
// views, so the next showing asks again. Revoking an untrusted plugin is a no-op.
func (s *Service) RevokeNativeTrust(id string) error {
	if s == nil {
		return ErrAssembly
	}
	return plugintrust.NewNativeTrust(s.preferences).Revoke(id)
}

// Normalize only the projected view identity, never the signed manifest bytes.
func nativeViewIdentity(view core.PluginNativeView) core.PluginNativeView {
	const defaultMaxPending = 64
	if view.MaxPending == 0 {
		view.MaxPending = defaultMaxPending
	}
	return view
}

// Cross-check the exact body behind the Core-projected surface. Approval of
// another program in the same package must not confer native load permission.
func (source NativeSource) declaresView(official bool) bool {
	type surface struct {
		ID   string                 `json:"id"`
		View *core.PluginNativeView `json:"nativeView"`
	}
	var manifest struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Vendor  struct {
			Requirement string `json:"signatureRequirement"`
		} `json:"vendor"`
		UI struct {
			Windows   []surface `json:"toolWindows"`
			Editors   []surface `json:"customEditors"`
			Terminals []surface `json:"terminalProviders"`
		} `json:"ui"`
		Regions []surface `json:"settingRegions"`
	}
	if json.Unmarshal(source.manifest, &manifest) != nil || manifest.ID != source.PluginID || manifest.Version != source.Version ||
		(official && manifest.Vendor.Requirement != "publisherPackage") {
		return false
	}
	kind, id, ok := strings.Cut(source.Surface, ":")
	if !ok || id == "" {
		return false
	}
	var items []surface
	switch kind {
	case "toolWindow":
		items = manifest.UI.Windows
	case "customEditor":
		items = manifest.UI.Editors
	case "terminalProvider":
		// A manual grant cannot waive a required publisher signature. Only
		// unsigned community packages can run without a distribution pin.
		if !official && manifest.Vendor.Requirement != "none" {
			return false
		}
		items = manifest.UI.Terminals
	case "settingRegion":
		items = manifest.Regions
	}
	for _, item := range items {
		if item.ID == id {
			return item.View != nil && nativeViewIdentity(*item.View).SameView(nativeViewIdentity(source.View))
		}
	}
	return false
}

func (c nativeCatalog) inspect(ctx context.Context, source NativeSource, official bool) (nativeGrant, string, error) {
	if !source.declaresView(official) {
		return nativeGrant{}, "", ErrPackageRead
	}
	tree, err := plugininstall.InspectInstalled(ctx, source.Package)
	if err != nil {
		return nativeGrant{}, "", err
	}
	manifest := hashHex(source.manifest)
	if tree.Files[pluginpkg.ManifestFile] != manifest || source.View.SHA256 == "" || tree.Files[source.View.Library] != source.View.SHA256 {
		return nativeGrant{}, "", ErrPackageRead
	}
	// Every declared dependency is part of what the load runs, so the package must
	// still hold exactly the bytes the manifest pins for each of them.
	for _, dependency := range source.View.Dependencies {
		if dependency.SHA256 == "" || tree.Files[dependency.Library] != dependency.SHA256 {
			return nativeGrant{}, "", ErrPackageRead
		}
	}
	// Pin an unambiguous package-trust digest over ALL files (including the
	// envelope), in addition to comparing the legacy installation receipt.
	pin := hashHex([]byte(packageLines(tree.Files, "")))
	if official {
		if err := c.verify(source, source.Version, pin, tree); err != nil {
			return nativeGrant{}, "", err
		}
	} else if source.isTerminal() && tree.Files[publisherFile] != "" {
		// Never ignore a present envelope just because the package says none.
		return nativeGrant{}, "", ErrPackageRead
	}
	view := nativeViewIdentity(source.View)
	view.Dependencies = slices.Clone(view.Dependencies)
	return nativeGrant{directory: tree.Directory, version: source.Version, path: source.Package,
		manifest: manifest, tree: pin, view: view}, tree.ContentDigest, nil
}

func (s *Service) checkNativeReceipt(ctx context.Context, source NativeSource, receipt string, approval plugintrust.Record) (string, error) {
	if approval.ContentDigest != receipt || approval.Validate() != nil {
		return "", ErrPackageRead
	}
	review, err := NewReviewer(s.kernel).ReviewPluginInstall(ctx, source.manifest, source.PluginID, source.Version, approval.ApprovedPrograms)
	if err != nil || !approval.CheckReview(review).Reuse {
		return "", errors.Join(ErrPackageRead, err)
	}
	record, err := json.Marshal(approval)
	if err != nil {
		return "", err
	}
	return hashHex(record), nil
}

// ResolveNative checks the full package on the worker before re-reading Core's
// enabled selection and the current approval. A pinned release cannot fall back
// to manual or session consent after a failed check.
func (s *Service) ResolveNative(ctx context.Context, source NativeSource, mode NativeConsent) (NativeAdmission, error) {
	if s == nil {
		return NativeAdmission{}, ErrAssembly
	}
	return s.resolveNative(ctx, source, mode, s.distribution.catalog)
}

func (s *Service) resolveNative(ctx context.Context, source NativeSource, mode NativeConsent, catalog nativeCatalog) (NativeAdmission, error) {
	if s == nil || s.Manager == nil || s.kernel == nil || mode > NativeAlways {
		return NativeAdmission{}, ErrAssembly
	}
	key := s.preparationKey(source.PluginID)
	pinned := catalog.selected(source.PluginID, source.Version)
	lifecycleCoordinator.mu.Lock()
	generation := lifecycleCoordinator.latest[key]
	busy := lifecycleCoordinator.lanes[key] != nil
	_, cached := lifecycleCoordinator.native[key][source.Surface]
	lifecycleCoordinator.mu.Unlock()
	if busy {
		return NativeAdmission{}, ErrBackendSuperseded
	}
	trust := plugintrust.NewNativeTrust(s.preferences)
	present, err := trust.Present(source.PluginID)
	if err != nil {
		return NativeAdmission{}, err
	}
	if !pinned && mode == NativeCheck && !cached && !present && !source.isTerminal() {
		return NativeAdmission{}, ErrNativeConsent
	}
	grant, receipt, err := catalog.inspect(ctx, source, pinned)
	var approval plugintrust.Record
	var result NativeAdmission
	if err == nil && ctx.Err() == nil {
		result.Invoke, err = s.resolveApproved(ctx, source, &approval)
	}
	if err == nil {
		grant.approval, err = s.checkNativeReceipt(ctx, source, receipt, approval)
	}
	// Always-trust binds to this exact package digest; a changed or updated
	// package keeps the id present but no longer trusted, so the dialog returns.
	var always bool
	if err == nil {
		always, err = trust.Trusted(source.PluginID, grant.tree)
	}
	var unplaced error
	if err == nil {
		result.Execution, unplaced = s.nativeExecution(ctx, source)
	}
	persistent := always
	if err == nil && pinned && !persistent {
		persistent, err = s.hasProof(approval)
	}
	lifecycleCoordinator.mu.Lock()
	defer lifecycleCoordinator.mu.Unlock()
	if ctx.Err() != nil {
		return NativeAdmission{}, ctx.Err()
	}
	if lifecycleCoordinator.latest[key] != generation || lifecycleCoordinator.lanes[key] != nil {
		return NativeAdmission{}, ErrBackendSuperseded
	}
	if err != nil {
		delete(lifecycleCoordinator.native, key)
		return NativeAdmission{}, err
	}
	if unplaced != nil {
		// The package is sound and keeps its grants. Do not ask for consent to a
		// library that cannot run either way.
		return NativeAdmission{}, unplaced
	}
	if source.isTerminal() {
		result.permissions, result.generation, result.grant = approval.Permissions, generation, grant
	}
	result.consented = persistent || mode != NativeCheck || lifecycleCoordinator.native[key][source.Surface].matches(grant)
	if !result.consented {
		if source.isTerminal() {
			// Discovery needs the verified identity for an explicit prompt, not
			// a grant. Probing another provider must not evict sibling grants.
			delete(lifecycleCoordinator.native[key], source.Surface)
			return result, ErrNativeConsent
		}
		delete(lifecycleCoordinator.native, key)
		return NativeAdmission{}, ErrNativeConsent
	}
	if mode == NativeAlways {
		result.Persist = func() error { return trust.Trust(source.PluginID, grant.tree) }
	}
	if !persistent && mode >= NativeSession {
		result.Remember = func() {
			lifecycleCoordinator.mu.Lock()
			defer lifecycleCoordinator.mu.Unlock()
			if ctx.Err() != nil || lifecycleCoordinator.latest[key] != generation || lifecycleCoordinator.lanes[key] != nil {
				return
			}
			if lifecycleCoordinator.native[key] == nil {
				lifecycleCoordinator.native[key] = make(map[string]nativeGrant)
			}
			lifecycleCoordinator.native[key][source.Surface] = grant
		}
	}
	if !source.isTerminal() {
		result.Watch = func(notify func(topic string, payload []byte) bool) func() {
			return s.WatchNativeView(source.PluginID, source.workspace, notify)
		}
	}
	return result, nil
}
