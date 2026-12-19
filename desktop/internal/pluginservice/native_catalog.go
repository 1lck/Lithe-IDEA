package pluginservice

// Note: .agents/notes/implemented/architecture/2026-12-19-native-view-admission.md
// Release inputs only. Never populate these from the plugin, approval store,
// environment, update signing keys or any other runtime configuration.
type nativeCatalog struct {
	keys     map[string]string // independent Ed25519 public keys, lowercase hex
	releases []nativeRelease
}

type nativeRelease struct {
	id, version, keyID, treeSHA256 string
}

// Each return is a fresh value, not a mutable process-wide trust store.
func officialNativeCatalog() nativeCatalog {
	return nativeCatalog{
		keys:     map[string]string{},
		releases: []nativeRelease{},
	}
}

func (c nativeCatalog) selected(id, version string) bool {
	for _, r := range c.releases {
		if r.id == id && r.version == version {
			return true
		}
	}
	return false
}
