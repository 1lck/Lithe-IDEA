package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"dev.lithe/dependencies/tests/provider/internal/inventory"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

type manifestMeta struct {
	private  bool
	local    map[string]bool
	invalid  bool
	replaced map[module.Version]bool
	locks    map[string]json.RawMessage
	prefix   string
}

func metadata(name, text string, ws workspace, ctx lithe.WorkspaceContext, root string) manifestMeta {
	var m manifestMeta
	if name == "go.mod" {
		f, err := modfile.Parse(name, []byte(text), func(_, version string) (string, error) { return version, nil })
		if err != nil {
			return manifestMeta{invalid: true}
		}
		m.replaced = make(map[module.Version]bool)
		for _, r := range f.Replace {
			m.replaced[r.Old] = true
		}
		return m
	}
	var project struct {
		Private    bool
		Workspaces json.RawMessage
	}
	m.private = json.Unmarshal([]byte(text), &project) != nil || project.Private || project.Workspaces != nil
	raw, err := ws.ReadFile(ctx, map[string]any{"resource": map[string]string{"rootID": root, "path": "package-lock.json"}})
	if hostCode(err) == "plugin.host.notFound" {
		return m
	}
	var file struct {
		Text        string
		IsTruncated *bool
	}
	var lock struct {
		LockfileVersion        int
		Dependencies, Packages map[string]json.RawMessage
	}
	// An unreadable lock could hide a workspace link or a private registry.
	if err != nil || json.Unmarshal(raw, &file) != nil || file.IsTruncated == nil || *file.IsTruncated || len(file.Text) > maxManifestBytes || json.Unmarshal([]byte(file.Text), &lock) != nil {
		m.invalid = true
		return m
	}
	switch lock.LockfileVersion {
	case 1:
		m.locks = lock.Dependencies
	case 2, 3:
		m.locks, m.prefix = lock.Packages, "node_modules/"
	default:
		m.invalid = true
	}
	return m
}

func (m manifestMeta) describe(row inventory.Row) declaration {
	d := declaration{Name: cell(row.Name), Version: cell(row.Version), Kind: row.Kind, Source: row.Source}
	if d.Source == "go.mod" {
		host, _, _ := strings.Cut(d.Name, "/")
		switch {
		case m.replaced[module.Version{Path: d.Name}] || m.replaced[module.Version{Path: d.Name, Version: d.Version}]:
			d.Reason = "replaced"
		case d.Name == "[redacted]" || host == "example.com" || host == "example.org" || host == "example.net":
			d.Reason = "private"
		case module.Check(d.Name, d.Version) != nil || !strings.Contains(d.Name, "/"):
			d.Reason = "unsupported"
		}
	} else {
		var entry struct {
			Name, Version, Resolved string
			Link                    bool
		}
		if raw, ok := m.locks[m.prefix+d.Name]; ok {
			switch {
			case json.Unmarshal(raw, &entry) != nil:
				d.Reason = "unsupported"
			case entry.Link || entry.Name != "" && entry.Name != d.Name:
				d.Reason = "private"
			default:
				if npmVersion(entry.Version) {
					d.Locked = entry.Version
				} else {
					d.Reason = "unsupported"
				}
				if entry.Resolved != "" && !strings.HasPrefix(entry.Resolved, "https://registry.npmjs.org/") {
					d.Reason = "private"
				}
			}
		}
		if m.private || m.local[row.Name] {
			d.Reason = "private"
		} else if len(d.Name) > 214 || d.Name != strings.ToLower(d.Name) {
			d.Reason = "unsupported"
		}
	}
	if m.invalid || row.Name != d.Name || row.Version != d.Version {
		d.Reason = "unsupported"
	}
	if d.Reason == "" {
		b, _ := json.Marshal([]string{d.Source, d.Name, d.Version, d.Kind, d.Locked})
		sum := sha256.Sum256(b)
		d.Lookup = hex.EncodeToString(sum[:])
	}
	return d
}
