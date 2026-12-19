package pluginservice

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// Note: .agents/notes/implemented/architecture/2026-12-19-native-view-admission.md
// Only the packager supplies trust roots. The executable contains no archives.
var packagedDistribution distribution

type distribution struct {
	catalog  nativeCatalog
	bundles  []plugininstall.Bundle
	sidecars func() (string, error)
}

type nativeCatalog struct {
	keys     map[string]string
	releases []nativeRelease
}

type nativeRelease struct {
	id, version, keyID, treeSHA256 string
}

func readDistribution(data []byte, sidecars func() (string, error)) (distribution, error) {
	var index []plugininstall.Bundle
	if err := json.Unmarshal(data, &index); err != nil {
		return distribution{}, err
	}
	d := distribution{sidecars: sidecars, catalog: nativeCatalog{keys: make(map[string]string)}}
	for _, b := range index {
		if old, ok := d.catalog.keys[b.KeyID]; ok && old != b.PublicKey {
			return distribution{}, ErrPackageRead
		}
		d.catalog.keys[b.KeyID] = b.PublicKey
		d.catalog.releases = append(d.catalog.releases, nativeRelease{b.ID, b.Version, b.KeyID, b.TreeSHA256})
		if !b.UpdateOnly {
			d.bundles = append(d.bundles, b)
		}
	}
	return d, nil
}

func (c nativeCatalog) selected(id, version string) bool {
	for _, r := range c.releases {
		if r.id == id && r.version == version {
			return true
		}
	}
	return false
}

// PinBundle is the build-time boundary. The publisher document selects a key
// ID, never a key. Verify the extracted bytes, not a source directory before ZIP.
func PinBundle(ctx context.Context, plan plugininstall.Plan, keys map[string]string) (plugininstall.Bundle, error) {
	tree, err := plugininstall.InspectInstalled(ctx, plan.Staging)
	if err != nil || tree.ContentDigest != plan.ContentDigest {
		return plugininstall.Bundle{}, errors.Join(ErrPackageRead, err)
	}
	data, err := pluginpkg.ReadFile(plan.Staging, []string{publisherFile}, plugininstall.MaxManifestBytes)
	if err != nil {
		return plugininstall.Bundle{}, err
	}
	var doc publisherSignature
	if err := json.Unmarshal(data, &doc); err != nil {
		return plugininstall.Bundle{}, err
	}
	pin := hashHex([]byte(packageLines(tree.Files, "")))
	catalog := nativeCatalog{keys: keys, releases: []nativeRelease{{plan.ID, plan.Version, doc.KeyID, pin}}}
	if err := catalog.verifyPackage(plan.ID, plan.Version, plan.Staging, plan.Review, tree); err != nil {
		return plugininstall.Bundle{}, err
	}
	return plugininstall.Bundle{ID: plan.ID, Version: plan.Version, SHA256: plan.ArchiveSHA256,
		KeyID: doc.KeyID, PublicKey: keys[doc.KeyID], TreeSHA256: pin}, nil
}

func (c nativeCatalog) verifyPackage(id, version, path string, review plugintrust.Review, tree plugininstall.InstalledTree) error {
	manifest, err := pluginpkg.ReadFile(path, []string{pluginpkg.ManifestFile}, plugininstall.MaxManifestBytes)
	var declared struct {
		Vendor struct {
			Requirement string `json:"signatureRequirement"`
		} `json:"vendor"`
	}
	if err != nil || tree.Files[pluginpkg.ManifestFile] != hashHex(manifest) || json.Unmarshal(manifest, &declared) != nil || declared.Vendor.Requirement != "publisherPackage" {
		return errors.Join(ErrPackageRead, err)
	}
	for _, program := range review.Programs {
		if library, digest, native := plugintrust.NativeProgram(program); native && (digest == "" || tree.Files[library] != digest) {
			return ErrPackageRead
		}
	}
	return c.verify(NativeSource{PluginID: id, Package: path}, version, hashHex([]byte(packageLines(tree.Files, ""))), tree)
}
