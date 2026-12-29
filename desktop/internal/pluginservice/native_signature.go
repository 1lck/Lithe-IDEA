package pluginservice

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

const publisherFile = "lithe-plugin-signature.json"

var publisherKeyID = regexp.MustCompile(`^[a-z0-9._-]+$`)

type publisherSignature struct {
	SchemaVersion int               `json:"schemaVersion"`
	Algorithm     string            `json:"algorithm"`
	KeyID         string            `json:"keyID"`
	PluginID      string            `json:"pluginID"`
	PluginVersion string            `json:"pluginVersion"`
	Files         map[string]string `json:"files"`
	Signature     string            `json:"signature"`
}

func hashHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func packageToken(value string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

// package-trust orders the original UTF-8 paths, not their encoded tokens.
func packageLines(files map[string]string, prefix string) string {
	var lines strings.Builder
	for _, name := range slices.Sorted(maps.Keys(files)) {
		lines.WriteString(prefix + packageToken(name) + "=" + files[name] + "\n")
	}
	return lines.String()
}

func (s publisherSignature) payload() []byte {
	return []byte("schemaVersion=1\nalgorithm=ed25519\nkeyID=" + s.KeyID +
		"\npluginID=" + packageToken(s.PluginID) + "\npluginVersion=" + packageToken(s.PluginVersion) +
		"\n" + packageLines(s.Files, "file="))
}

// Reject ambiguous JSON (including escaped duplicate keys and case aliases)
// rather than relying on encoding/json's last-key-wins struct decoding.
func uniqueObject(data []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if token, err := d.Token(); err != nil || token != json.Delim('{') || !utf8.Valid(data) {
		return nil, ErrPackageRead
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] != nil {
			return nil, ErrPackageRead
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, ErrPackageRead
		}
		fields[name] = value
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return nil, ErrPackageRead
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, ErrPackageRead
	}
	return fields, nil
}

func (c nativeCatalog) verify(source NativeSource, version, treeSHA256 string, tree plugininstall.InstalledTree) error {
	data, err := pluginpkg.ReadFile(source.Package, []string{publisherFile}, plugininstall.MaxManifestBytes)
	if err != nil || tree.Files[publisherFile] != hashHex(data) {
		return ErrPackageRead
	}
	fields, err := uniqueObject(data)
	if err != nil || len(fields) != 7 {
		return ErrPackageRead
	}
	for _, key := range []string{"schemaVersion", "algorithm", "keyID", "pluginID", "pluginVersion", "files", "signature"} {
		if fields[key] == nil {
			return ErrPackageRead
		}
	}
	if _, err := uniqueObject(fields["files"]); err != nil {
		return err
	}
	var doc publisherSignature
	if json.Unmarshal(data, &doc) != nil || doc.SchemaVersion != 1 || doc.Algorithm != "ed25519" ||
		doc.PluginID != source.PluginID || doc.PluginVersion != version || !publisherKeyID.MatchString(doc.KeyID) {
		return ErrPackageRead
	}
	// The signed list excludes only the envelope. The release pin includes
	// even its exact bytes, so changing the envelope also requires a new pin.
	files := maps.Clone(tree.Files)
	delete(files, publisherFile)
	if !maps.Equal(files, doc.Files) || !slices.Contains(c.releases, nativeRelease{source.PluginID, version, doc.KeyID, treeSHA256}) {
		return ErrPackageRead
	}
	key, err := hex.DecodeString(c.keys[doc.KeyID])
	if err != nil || len(key) != ed25519.PublicKeySize {
		return ErrPackageRead
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(doc.Signature)
	if err != nil || base64.StdEncoding.EncodeToString(sig) != doc.Signature || !ed25519.Verify(key, doc.payload(), sig) {
		return ErrPackageRead
	}
	return nil
}
