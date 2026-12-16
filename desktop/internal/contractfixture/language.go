package contractfixture

import "encoding/json"

// ServerManifest builds an inert language-server declaration for lifecycle and
// dispatch tests. The command is synthetic and must never be executed.
func ServerManifest(id, version string, languages ...string) ([]byte, error) {
	servers := make([]any, 0, len(languages))
	declarations := make([]any, 0, len(languages))
	events := make([]string, 0, len(languages))
	for _, language := range languages {
		declarations = append(declarations, map[string]any{"id": language, "displayName": language, "fileExtensions": []string{language}})
		servers = append(servers, map[string]any{"languageID": language, "launch": map[string]any{"kind": "systemCommand", "commands": []string{"fixture-server"}}})
		events = append(events, "onLanguage:"+language)
	}
	return json.Marshal(map[string]any{
		"schemaVersion": 0, "pluginAPIVersion": 0, "id": id, "version": version, "displayName": "Fixture",
		"vendor":   map[string]string{"id": "dev.lithe.test", "displayName": "Fixture", "signatureRequirement": "publisherPackage"},
		"requires": map[string]int{"languages": 0, "languageServers": 0}, "permissions": []string{"languageServer.launch"},
		"languages": declarations, "activationEvents": events, "languageServers": servers,
	})
}
