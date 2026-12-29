package contractfixture

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// SignedPlugin writes an inert, one-manifest distribution fixture. The key is
// ephemeral and never added to the host's publisher catalog.
func SignedPlugin(t testing.TB, dir, id, version string) ed25519.PublicKey {
	t.Helper()
	manifest := []byte(`{"schemaVersion":0,"id":"` + id + `","displayName":"Fixture","version":"` + version + `","pluginAPIVersion":0,"requires":{"outputLinkMatchers":0},"outputLinkMatchers":[{"id":"frame","pattern":"at (?P<path>[a-z]+):(?P<line>[0-9]+)","scope":"run"}],"vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},"permissions":[],"activationEvents":[],"languages":[]}`)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(manifest))
	token := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	payload := "schemaVersion=1\nalgorithm=ed25519\nkeyID=test-v1\npluginID=" + token(id) +
		"\npluginVersion=" + token(version) + "\nfile=" + token("plugin.json") + "=" + digest + "\n"
	envelope, err := json.Marshal(map[string]any{
		"schemaVersion": 1, "algorithm": "ed25519", "keyID": "test-v1", "pluginID": id, "pluginVersion": version,
		"files":     map[string]string{"plugin.json": digest},
		"signature": base64.StdEncoding.EncodeToString(ed25519.Sign(private, []byte(payload))),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lithe-plugin-signature.json"), envelope, 0o600); err != nil {
		t.Fatal(err)
	}
	return public
}
