// Command dev-sign-plugin signs a local plugin package directory with an
// ephemeral Ed25519 key for local development injection (`make run plugin`).
// It writes lithe-plugin-signature.json into the package directory and prints
// a LITHE_PLUGIN_PUBLISHER_KEYS JSON object to stdout.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	keyID         = "dev-local"
	signatureFile = "lithe-plugin-signature.json"
)

type manifestMeta struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

func token(value string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: dev-sign-plugin PACKAGE_DIR...")
		os.Exit(2)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintln(os.Stderr, "generate key:", err)
		os.Exit(1)
	}
	for _, dir := range os.Args[1:] {
		if err := signDir(dir, priv); err != nil {
			fmt.Fprintf(os.Stderr, "sign %s: %v\n", dir, err)
			os.Exit(1)
		}
	}
	out, err := json.Marshal(map[string]string{keyID: hex.EncodeToString(pub)})
	if err != nil {
		fmt.Fprintln(os.Stderr, "encode keys:", err)
		os.Exit(1)
	}
	fmt.Println(string(out))
}

func signDir(dir string, priv ed25519.PrivateKey) error {
	rawManifest, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return fmt.Errorf("read plugin.json: %w", err)
	}
	var meta manifestMeta
	if err := json.Unmarshal(rawManifest, &meta); err != nil || meta.ID == "" || meta.Version == "" {
		return fmt.Errorf("invalid plugin.json id/version")
	}
	files := make(map[string]string)
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == signatureFile {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		files[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		return err
	}
	var payload strings.Builder
	payload.WriteString("schemaVersion=1\nalgorithm=ed25519\nkeyID=" + keyID +
		"\npluginID=" + token(meta.ID) + "\npluginVersion=" + token(meta.Version) + "\n")
	for _, name := range slices.Sorted(maps.Keys(files)) {
		payload.WriteString("file=" + token(name) + "=" + files[name] + "\n")
	}
	sig := ed25519.Sign(priv, []byte(payload.String()))
	envelope, err := json.MarshalIndent(map[string]any{
		"schemaVersion": 1,
		"algorithm":     "ed25519",
		"keyID":         keyID,
		"pluginID":      meta.ID,
		"pluginVersion": meta.Version,
		"files":         files,
		"signature":     base64.StdEncoding.EncodeToString(sig),
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, signatureFile), envelope, 0o600)
}
