package core

import (
	"encoding/json"
	"hash/maphash"
	"maps"
	"slices"
	"sync"
)

// maxPluginCatalogs holds the catalogs of the enabled plugins and of all installed ones, each
// with and without its translations, and the single manifests an installation asks about.
const maxPluginCatalogs = 8

// pluginCatalogs keeps the contribution catalogs Core projected last, as the JSON it answered.
// A start, the settings window and every refresh of the workbench ask for the same ones many
// times over. A catalog depends only on the language and on the bytes the caller read for this
// request, which its key covers completely, so installing, updating or disabling a plugin asks
// Core again without anything to invalidate. Each caller decodes its own copy.
type pluginCatalogs struct {
	mu sync.Mutex
	// known holds the catalog used longest ago first.
	known []pluginCatalog
}

type pluginCatalog struct {
	key  pluginCatalogKey
	data json.RawMessage
}

// pluginCatalogKey is two independently seeded hashes of a request.
type pluginCatalogKey [2]uint64

var pluginCatalogSeeds = [2]maphash.Seed{maphash.MakeSeed(), maphash.MakeSeed()}

func catalogKey(plugins []InstalledPluginManifest, language string) pluginCatalogKey {
	var key pluginCatalogKey
	for i, seed := range pluginCatalogSeeds {
		var hash maphash.Hash
		hash.SetSeed(seed)
		// Lengths keep the end of one part from passing for the start of the next.
		part := func(length int, write func()) {
			maphash.WriteComparable(&hash, length)
			write()
		}
		text := func(value string) { part(len(value), func() { hash.WriteString(value) }) }
		text(language)
		for _, plugin := range plugins {
			text(plugin.PluginID)
			// A missing manifest is sent as null, which an empty one is not.
			maphash.WriteComparable(&hash, plugin.Manifest == nil)
			part(len(plugin.Manifest), func() { hash.Write(plugin.Manifest) })
			part(len(plugin.Localizations), func() {
				for _, path := range slices.Sorted(maps.Keys(plugin.Localizations)) {
					text(path)
					text(plugin.Localizations[path])
				}
			})
		}
		key[i] = hash.Sum64()
	}
	return key
}

// get returns the catalog with key, or nil. The bytes are shared: decode them, never change them.
func (c *pluginCatalogs) get(key pluginCatalogKey) json.RawMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	at := slices.IndexFunc(c.known, func(known pluginCatalog) bool { return known.key == key })
	if at < 0 {
		return nil
	}
	found := c.known[at]
	c.known = append(slices.Delete(c.known, at, at+1), found)
	return found.data
}

func (c *pluginCatalogs) keep(key pluginCatalogKey, data json.RawMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.ContainsFunc(c.known, func(known pluginCatalog) bool { return known.key == key }) {
		return
	}
	if len(c.known) >= maxPluginCatalogs {
		c.known = slices.Delete(c.known, 0, 1)
	}
	c.known = append(c.known, pluginCatalog{key: key, data: data})
}
