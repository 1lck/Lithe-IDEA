package pluginmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

// MaxManifestBytes is the installer's limit for one package.
const MaxManifestBytes = 8 << 20

// ErrPackageRead reports an unreadable or rejected installed manifest.
var ErrPackageRead = errors.New("plugin package cannot be read")

// An inventory owns its read-only bytes and catalog; never keep a service-wide
// cache across install, uninstall or enablement operations.
type inventory struct {
	catalog core.InstalledContributions
	err     error
}

type capturedManifest struct {
	installed pluginpkg.Installed
	bytes     json.RawMessage
	err       error
	inventory *inventory
	index     int
}

// Capture binds one entry to the bytes read for this operation. Entries can
// also be provided directly by a caller, without a lifecycle inventory.
func (e Entry) Capture() Entry {
	if e.capture == nil || e.capture.installed != e.Installed {
		data, err := pluginpkg.ReadFile(e.Installed.Path, []string{pluginpkg.ManifestFile}, MaxManifestBytes)
		if err != nil {
			data = nil
			err = fmt.Errorf("read installed manifest for %s@%s: %w: %w", e.Installed.ID, e.Installed.Version, ErrPackageRead, err)
		}
		e.capture = &capturedManifest{installed: e.Installed, bytes: data, err: err}
	}
	return e
}

// Manifest returns the read-only bytes or the failure of the same bounded read.
func (e Entry) Manifest() (json.RawMessage, error) {
	c := e.Capture().capture
	return c.bytes, c.err
}

// Contributions returns this entry's validated lifecycle projection, without
// attributing the rejection of an unrelated package to this entry.
func (e Entry) Contributions() (core.PluginContributions, error) {
	c := e.capture
	if c == nil || c.installed != e.Installed || c.inventory == nil {
		return core.PluginContributions{}, ErrPackageRead
	}
	if c.err != nil {
		return core.PluginContributions{}, c.err
	}
	declared := c.inventory.catalog.Plugins[c.index]
	if declared.Identity.ID == "" {
		for _, rejection := range c.inventory.catalog.Rejected {
			if rejection.Index == c.index {
				return core.PluginContributions{}, errors.Join(ErrPackageRead, rejection.Err(e.Installed.ID))
			}
		}
		return core.PluginContributions{}, ErrPackageRead
	}
	return declared, nil
}

func capturedCatalog(entries []Entry) (core.InstalledContributions, error, bool) {
	var batch *inventory
	for i, e := range entries {
		c := e.capture
		if c == nil || c.installed != e.Installed || c.inventory == nil || c.index != i || (batch != nil && c.inventory != batch) {
			return core.InstalledContributions{}, nil, false
		}
		batch = c.inventory
	}
	if batch == nil || len(batch.catalog.Plugins) != len(entries) {
		return core.InstalledContributions{}, nil, false
	}
	return batch.catalog, batch.err, true
}

// Project asks Core once for the contribution catalog of the read manifests. A
// manifest that fails JSON transport validation is sent as unreadable; one Core rejects
// contributes nothing. Both are named in the error, and the others still count.
func Project(ctx context.Context, kernel Kernel, entries []Entry) (core.InstalledContributions, error) {
	return ProjectWithLocalization(ctx, kernel, entries, "", nil)
}

type localizedContributionsKernel interface {
	InstalledContributionsLocalized(ctx context.Context, plugins []core.InstalledPluginManifest, language string) (core.InstalledContributions, error)
}

// ProjectWithLocalization behaves like Project and, when language is non-empty and kernel supports
// localized UI contributions, sends language and any pre-read per-entry packaged translations.
func ProjectWithLocalization(ctx context.Context, kernel Kernel, entries []Entry, language string, localizations map[int]map[string]string) (core.InstalledContributions, error) {
	if len(entries) == 0 {
		return core.InstalledContributions{}, nil
	}
	if kernel == nil {
		return core.InstalledContributions{}, errors.New("project installed plugin contributions: no kernel")
	}
	localizedKernel, canLocalize := kernel.(localizedContributionsKernel)
	useLanguage := language != "" && canLocalize
	// A filtered or re-ordered selection needs its own cross-plugin order and
	// indices. Re-project the captured bytes in that case; never reopen a package.
	if !useLanguage {
		if catalog, err, ok := capturedCatalog(entries); ok {
			return catalog, err
		}
	}
	var failures []error
	request := make([]core.InstalledPluginManifest, len(entries))
	nonNilManifests := 0
	for index, entry := range entries {
		if err := ctx.Err(); err != nil {
			return core.InstalledContributions{}, err
		}
		manifest, readErr := entry.Manifest()
		if readErr != nil {
			failures = append(failures, readErr)
		}
		request[index].PluginID = entry.Installed.ID
		if useLanguage {
			if files, ok := localizations[index]; ok {
				request[index].Localizations = files
			}
		}
		if manifest == nil {
			continue
		}
		if err := validateCoreManifestJSON(manifest); err != nil {
			// One malformed file must not fail the whole request.
			failures = append(failures, fmt.Errorf("decode installed manifest for %s@%s: %w: %w",
				entry.Installed.ID, entry.Installed.Version, ErrPackageRead, err))
			continue
		}
		request[index].Manifest = manifest
		nonNilManifests++
	}
	query := func(req []core.InstalledPluginManifest) (core.InstalledContributions, error) {
		if useLanguage {
			return localizedKernel.InstalledContributionsLocalized(ctx, req, language)
		}
		return kernel.InstalledContributionsOf(ctx, req)
	}
	catalog, err := query(request)
	if err != nil && ctx.Err() == nil && nonNilManifests > 0 && isCoreInvalidRequest(err) {
		// Isolate any manifest that passed Go JSON checks but was rejected by Core's JSON parser
		// (for example, excessive nesting depth) so healthy plugins keep their contributions.
		var poisoned []int
		for index := range request {
			if request[index].Manifest == nil {
				continue
			}
			_, probeErr := query([]core.InstalledPluginManifest{request[index]})
			if ctx.Err() != nil {
				return core.InstalledContributions{}, errors.Join(append(failures, ctx.Err())...)
			}
			if probeErr == nil {
				continue
			}
			if isCoreInvalidRequest(probeErr) {
				poisoned = append(poisoned, index)
				installed := entries[index].Installed
				failures = append(failures, fmt.Errorf("decode installed manifest for %s@%s: %w: %w",
					installed.ID, installed.Version, ErrPackageRead, probeErr))
			}
		}
		// Retry even if every package was malformed. Otherwise a single
		// deeply nested file would prevent listing or uninstalling that package.
		if len(poisoned) > 0 {
			for _, index := range poisoned {
				request[index].Manifest = nil
			}
			catalog, err = query(request)
		}
	}
	if err != nil {
		return core.InstalledContributions{}, errors.Join(append(failures, fmt.Errorf("project installed plugin contributions: %w", err))...)
	}
	for _, rejected := range catalog.Rejected {
		installed := entries[rejected.Index].Installed
		failures = append(failures, fmt.Errorf("%s@%s: %w: %w", installed.ID, installed.Version, ErrPackageRead, rejected.Err(installed.ID)))
	}
	return catalog, errors.Join(failures...)
}

func isCoreInvalidRequest(err error) bool {
	var coreErr *core.Error
	return errors.As(err, &coreErr) && coreErr.Code == core.CodeInvalidRequest
}

// validateCoreManifestJSON rejects invalid JSON, invalid UTF-8, and unpaired UTF-16 surrogate
// escapes that Go's json.Valid accepts but Rust's serde_json rejects at the outer request boundary.
func validateCoreManifestJSON(raw json.RawMessage) error {
	if !json.Valid(raw) {
		return json.Unmarshal(raw, new(struct{}))
	}
	if !utf8.Valid(raw) {
		return errors.New("manifest is not valid UTF-8")
	}
	inString := false
	for i := 0; i < len(raw); {
		if !inString {
			if raw[i] == '"' {
				inString = true
			}
			i++
			continue
		}
		switch raw[i] {
		case '"':
			inString = false
			i++
		case '\\':
			if i+1 >= len(raw) {
				i++
				continue
			}
			if raw[i+1] != 'u' {
				i += 2
				continue
			}
			if i+6 > len(raw) {
				return errors.New("invalid Unicode escape")
			}
			r, ok := parseHex4(raw[i+2 : i+6])
			if !ok {
				return errors.New("invalid Unicode escape")
			}
			if 0xD800 <= r && r <= 0xDBFF {
				if i+12 <= len(raw) && raw[i+6] == '\\' && raw[i+7] == 'u' {
					if low, ok := parseHex4(raw[i+8 : i+12]); ok && 0xDC00 <= low && low <= 0xDFFF {
						i += 12
						continue
					}
				}
				return fmt.Errorf("invalid Unicode escape: unpaired high surrogate \\u%04X", r)
			}
			if 0xDC00 <= r && r <= 0xDFFF {
				return fmt.Errorf("invalid Unicode escape: unpaired low surrogate \\u%04X", r)
			}
			i += 6
		default:
			i++
		}
	}
	return nil
}

func parseHex4(b []byte) (uint16, bool) {
	if len(b) != 4 {
		return 0, false
	}
	var out uint16
	for _, c := range b {
		out <<= 4
		switch {
		case '0' <= c && c <= '9':
			out |= uint16(c - '0')
		case 'a' <= c && c <= 'f':
			out |= uint16(c-'a') + 10
		case 'A' <= c && c <= 'F':
			out |= uint16(c-'A') + 10
		default:
			return 0, false
		}
	}
	return out, true
}
