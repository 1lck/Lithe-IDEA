package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	maxCandidates = 2
	maxChanges    = 8
	maxAdvisories = 8
)

type candidate struct {
	Version string `json:"version"`
	Kind    string `json:"kind"`
	URL     string `json:"url"`
}

type compatibility struct {
	Version        string `json:"version"`
	MinimumRuntime string `json:"minimumRuntime"`
	URL            string `json:"url"`
}

type change struct {
	Version string `json:"version"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
	URL     string `json:"url"`
}

type advisory struct {
	Version string `json:"version"`
	Title   string `json:"title"`
	URL     string `json:"url"`
}

// Versions are opaque identifiers. Only the provider knows ordering and ranges.
var versionToken = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+!~-]*$`)

var markup = regexp.MustCompile(`</?[A-Za-z][^>]*>`)

func metadataVersion(s string) bool {
	return len(s) <= 1024 && versionToken.MatchString(s) && strings.ContainsAny(s, "0123456789")
}

func metadataText(s string, limit int) bool {
	return plain(s, limit) && strings.TrimSpace(s) == s && strings.ContainsFunc(s, substantive) && !markup.MatchString(s) &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) })
}

func (v result) matchesVersion(s string) bool {
	return metadataVersion(s) && (s == v.Latest || s == v.Suggested ||
		slices.ContainsFunc(v.Candidates, func(c candidate) bool { return c.Version == s }))
}

// Bound work even for large arrays of malformed entries. Decode each element
// independently so that a wrong field type cannot erase its valid siblings.
func entries[T comparable](raw json.RawMessage, limit int, valid func(T) bool) []T {
	var items []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return nil
	}
	var out []T
	for _, item := range items[:min(limit, len(items))] {
		var x T
		if json.Unmarshal(item, &x) == nil && valid(x) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func (v *result) addMetadata(candidates, runtime, changes, advisories json.RawMessage) {
	seen := make(map[string]bool)
	v.Candidates = entries(candidates, maxCandidates, func(c candidate) bool {
		if seen[c.Kind] || !metadataVersion(c.Version) || !safeSource(c.URL) {
			return false
		}
		if !(c.Kind == "latest" && c.Version == v.Latest || c.Kind == "sameMinor" && c.Version != v.Latest) {
			return false
		}
		seen[c.Kind] = true
		return true
	})
	// Check the actual escaped JSON. Preserve the original v1 response first,
	// and never retain metadata whose only version anchor was removed.
	fits := func() bool {
		data, err := json.Marshal(v)
		return err == nil && len(data) <= maxUpdate
	}
	for len(v.Candidates) > 0 && !fits() {
		v.Candidates = v.Candidates[:len(v.Candidates)-1]
	}
	var c compatibility
	if len(runtime) > 0 && json.Unmarshal(runtime, &c) == nil && v.matchesVersion(c.Version) && metadataText(c.MinimumRuntime, 256) && safeSource(c.URL) {
		v.Compatibility = &c
		if !fits() {
			v.Compatibility = nil
		}
	}
	v.Advisories = entries(advisories, maxAdvisories, func(a advisory) bool {
		return v.matchesVersion(a.Version) && metadataText(a.Title, 512) && safeSource(a.URL)
	})
	for len(v.Advisories) > 0 && !fits() {
		v.Advisories = v.Advisories[:len(v.Advisories)-1]
	}
	v.Changes = entries(changes, maxChanges, func(c change) bool {
		switch c.Kind {
		case "breaking", "feature", "fix", "security":
			return v.matchesVersion(c.Version) && metadataText(c.Summary, 4096) && safeSource(c.URL)
		}
		return false
	})
	for len(v.Changes) > 0 && !fits() {
		v.Changes = v.Changes[:len(v.Changes)-1]
	}
}
