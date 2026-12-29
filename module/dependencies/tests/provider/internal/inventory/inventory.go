// Package inventory lists manifest declarations without resolving dependencies.
package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Row describes a declared requirement, not an installed or replacement version.
type Row struct {
	Name, Version, Kind, Source string
}

const (
	maxBytes = 1 << 20
	maxRows  = 1000
	redacted = "[redacted]"
)

var errInvalid = errors.New("invalid dependency manifest")

// Parse accepts only root manifest names and at most 1 MiB of input.
// It returns the first 1000 declarations ordered by name, kind and version.
func Parse(name string, data []byte) ([]Row, error) {
	if len(data) > maxBytes || !utf8.Valid(data) || len(bytes.TrimSpace(data)) == 0 {
		return nil, errInvalid
	}
	var rows []Row
	var err error
	switch name {
	case "go.mod":
		rows, err = parseGo(data)
	case "package.json":
		rows, err = parseNPM(data)
	default:
		return nil, errors.New("unsupported dependency manifest")
	}
	if err != nil {
		return nil, errInvalid
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		return strings.Compare(a.Version, b.Version)
	})
	if len(rows) > maxRows {
		rows = slices.Clone(rows[:maxRows])
	}
	return rows, nil
}

func parseGo(data []byte) ([]Row, error) {
	// Validate versions without canonicalizing away the declared spelling.
	f, err := modfile.Parse("go.mod", data, func(_, version string) (string, error) {
		if !semver.IsValid(version) {
			return "", errInvalid
		}
		return version, nil
	})
	if err != nil || f.Module == nil {
		return nil, errInvalid
	}
	rows := make([]Row, 0, len(f.Require))
	for _, req := range f.Require {
		kind := "direct"
		if req.Indirect {
			kind = "indirect"
		}
		rows = append(rows, Row{moduleName(req.Mod.Path), req.Mod.Version, kind, "go.mod"})
	}
	return rows, nil
}

// A manifest cannot establish whether an arbitrary vanity host is private.
// Only display paths on known public hosts and reserved example domains.
func moduleName(path string) string {
	host, _, _ := strings.Cut(path, "/")
	switch host {
	case "github.com", "gitlab.com", "bitbucket.org", "golang.org", "google.golang.org",
		"gopkg.in", "go.uber.org", "k8s.io", "sigs.k8s.io", "example.com", "example.org", "example.net":
		if module.CheckPath(path) == nil {
			return path
		}
	}
	return redacted
}

var (
	npmName = regexp.MustCompile(`^(@[A-Za-z0-9_~-][A-Za-z0-9._~-]*/)?[A-Za-z0-9_~-][A-Za-z0-9._~-]*$`)
	// Do not display arbitrary locators, even if they lack a URL scheme.
	npmRange = regexp.MustCompile(`^(workspace:)?([~^<>=| -]+|[vV]?[0-9xX*]+(\.[0-9xX*]+){0,2}(-[A-Za-z0-9.-]+)?(\+[A-Za-z0-9.-]+)?)+$`)
	npmTag   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
)

func parseNPM(data []byte) ([]Row, error) {
	var manifest map[string]json.RawMessage
	if json.Unmarshal(data, &manifest) != nil || manifest == nil {
		return nil, errInvalid
	}
	rows := []Row{}
	for field, kind := range map[string]string{
		"dependencies":         "direct",
		"devDependencies":      "dev",
		"peerDependencies":     "peer",
		"optionalDependencies": "optional",
	} {
		raw, ok := manifest[field]
		if !ok {
			continue
		}
		var deps map[string]*string
		if json.Unmarshal(raw, &deps) != nil || deps == nil {
			return nil, errInvalid
		}
		for name, spec := range deps {
			if !npmName.MatchString(name) || spec == nil {
				return nil, errInvalid
			}
			version := *spec
			if !npmRange.MatchString(version) && !npmTag.MatchString(version) {
				version = redacted
			}
			rows = append(rows, Row{name, version, kind, "package.json"})
		}
	}
	return rows, nil
}
