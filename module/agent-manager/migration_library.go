package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	providerListFile = "ai-providers.json"
	providerIconDir  = "ai-provider-icons"
	legacyKeys       = "ai-provider-keys.json"
)

type providerList struct {
	Version   int                     `json:"version,omitempty"`
	Providers []agents.GlobalProvider `json:"providers"`
}

type keyFile struct {
	Version int               `json:"version"`
	Keys    map[string]string `json:"keys"`
}

// Never rewrite a document whose schema we don't understand, including a
// newer module's data. Preserve the original bytes when no merge is needed.
func importDocument(root *os.Root, name string, value any) ([]byte, error) {
	data, err := importRead(root, name, maxImportBytes)
	if err != nil || data == nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !json.Valid(data) || decoder.Decode(value) != nil {
		return nil, errImport
	}
	return data, nil
}

func readProviders(root *os.Root) (providerList, []byte, error) {
	var list providerList
	data, err := importDocument(root, providerListFile, &list)
	if err != nil || data == nil {
		return list, data, err
	}
	if list.Providers == nil {
		return list, nil, errImport
	}
	seen := map[string]bool{}
	for _, p := range list.Providers {
		if p.ID == "" || seen[p.ID] || strings.ContainsAny(p.ID, `/\`) || p.IconPath != "" {
			return list, nil, errImport
		}
		seen[p.ID] = true
		for _, account := range p.Accounts {
			if account.ID == "" || strings.ContainsAny(account.ID, `/\`) {
				return list, nil, errImport
			}
		}
	}
	return list, data, nil
}

func readKeyFile(root *os.Root, name string) (keyFile, []byte, error) {
	var keys keyFile
	data, err := importDocument(root, name, &keys)
	if err == nil && data == nil {
		keys = keyFile{Version: 1, Keys: map[string]string{}}
	}
	if err != nil || keys.Version != 1 || keys.Keys == nil {
		return keyFile{}, nil, errImport
	}
	return keys, data, nil
}

func importLibrary(ctx context.Context, src, state *os.Root, old, current *agentSettings) error {
	dst, err := importDirectory(state, libraryDir, true)
	if err != nil {
		return err
	}
	defer dst.Close()
	providers, sourceData, err := readProviders(src)
	if err != nil {
		return err
	}
	list, before, err := readProviders(dst)
	if err != nil {
		return err
	}
	if before != nil && sourceData != nil && list.Version != providers.Version {
		return errImport
	}
	local := map[string]agents.GlobalProvider{}
	for _, p := range list.Providers {
		local[p.ID] = p
	}
	var imported []agents.GlobalProvider
	for _, p := range providers.Providers {
		// An ID alone is not proof of ownership of a key. In particular a
		// module provider can have a different endpoint, TLS or account scope.
		if existing, ok := local[p.ID]; ok {
			if !reflect.DeepEqual(existing, p) {
				// Switching an existing endpoint to the shared keychain would
				// expose a desktop credential to a different provider.
				if current.KeyStorage == credentials.ProviderKeyStorageKeychain {
					return errImport
				}
				if current == old && old.Generation.Provider == "global:"+p.ID {
					// Do not pin generation to an unrelated endpoint by ID.
					return errImport
				}
				continue
			}
		} else {
			list.Providers = append(list.Providers, p)
		}
		imported = append(imported, p)
	}
	if err := importIcons(src, dst, imported); err != nil {
		return err
	}
	if before == nil && sourceData != nil {
		if err := importWrite(dst, providerListFile, nil, sourceData); err != nil {
			return err
		}
	} else if len(list.Providers) > len(local) {
		if err := importJSON(dst, providerListFile, before, list); err != nil {
			return err
		}
	}
	// Core owns per-agent activations, visibility and renamed provider IDs.
	// Replaying activation commands would also edit the user's CLI files.
	for _, name := range []string{"models.json", "saved-providers.json"} {
		if err := importAgentDocument(src, dst, name); err != nil {
			return err
		}
	}
	// Publish credentials last: a failed provider write must never leave an
	// unbound secret usable by a different endpoint on a later attempt.
	return importKeys(ctx, src, state, imported, old, current)
}

func importKeys(ctx context.Context, src, dst *os.Root, providers []agents.GlobalProvider, old, current *agentSettings) error {
	if len(providers) == 0 {
		return nil
	}
	keys, before, err := readKeyFile(dst, managerKeys)
	if err != nil {
		return err
	}
	// The desktop and the module use the same platform service and account
	// IDs. Keep that mode without reading, staging or deleting a single item.
	// Never use a stale file left by an interrupted storage mode switch.
	if old.KeyStorage == credentials.ProviderKeyStorageKeychain {
		if current.KeyStorage != old.KeyStorage || len(keys.Keys) != 0 {
			return errImport
		}
		return nil
	}
	source, _, err := readKeyFile(src, legacyKeys)
	if err != nil {
		return err
	}
	count := len(keys.Keys)
	for _, p := range providers {
		for _, account := range p.Accounts {
			if err := ctx.Err(); err != nil {
				return err
			}
			key := p.ID + "/" + account.ID
			secret, found := source.Keys[key]
			if _, kept := keys.Keys[key]; kept || !found {
				continue
			}
			if current.KeyStorage == credentials.ProviderKeyStorageKeychain || credentials.ValidateProviderKeySecret(secret) != nil {
				return errImport
			}
			keys.Keys[key] = secret
		}
	}
	if len(keys.Keys) == count {
		return nil
	}
	return importJSON(dst, managerKeys, before, keys)
}

func importAgentDocument(src, dst *os.Root, name string) error {
	data, err := importRead(src, name, maxImportBytes)
	if err != nil || data == nil {
		return err
	}
	var old map[string]json.RawMessage
	if json.Unmarshal(data, &old) != nil || old == nil {
		return errImport
	}
	var incoming map[string]json.RawMessage
	if old["agents"] != nil {
		if json.Unmarshal(old["agents"], &incoming) != nil || incoming == nil {
			return errImport
		}
	} else if name == "models.json" {
		return errImport
	}
	before, err := importRead(dst, name, maxImportBytes)
	if err != nil {
		return err
	}
	if before == nil {
		return importWrite(dst, name, nil, data)
	}
	var current map[string]json.RawMessage
	if json.Unmarshal(before, &current) != nil || current == nil {
		return errImport
	}
	if incoming == nil {
		return nil
	}
	var kept map[string]json.RawMessage
	if json.Unmarshal(current["agents"], &kept) != nil || kept == nil {
		return errImport
	}
	count := len(kept)
	for id, entry := range incoming {
		if _, ok := kept[id]; !ok {
			kept[id] = entry
		}
	}
	if len(kept) == count {
		return nil
	}
	current["agents"], err = json.Marshal(kept)
	if err != nil {
		return err
	}
	return importJSON(dst, name, before, current)
}

func importIcons(src, dst *os.Root, providers []agents.GlobalProvider) error {
	icons, err := importDirectory(src, providerIconDir, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer icons.Close()
	for _, p := range providers {
		if p.Icon == nil || p.Icon.Kind != "file" {
			continue
		}
		switch p.Icon.Format {
		case "png", "jpeg", "jpg", "webp", "gif", "ico":
		default:
			return errImport
		}
		name := p.ID + "." + p.Icon.Format
		if !filepath.IsLocal(name) || strings.Contains(name, ":") {
			return errImportPath
		}
		data, err := importRead(icons, name, 256<<10)
		if err != nil {
			return err
		}
		if data == nil {
			continue
		}
		target, err := importDirectory(dst, providerIconDir, true)
		if err != nil {
			return err
		}
		before, err := importRead(target, name, 256<<10)
		if err == nil && before == nil {
			err = importWrite(target, name, nil, data)
		}
		if err := errors.Join(err, target.Close()); err != nil {
			return err
		}
	}
	return nil
}
