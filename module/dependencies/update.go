package main

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const maxUpdate = 16 << 10

type release struct {
	Version        string `json:"version"`
	Title          string `json:"title"`
	Summary        string `json:"summary"`
	Recommendation string `json:"recommendation"`
	URL            string `json:"url"`
}

type result struct {
	Latest        string         `json:"latest"`
	Suggested     string         `json:"suggested"`
	Status        string         `json:"status"`
	Strategy      string         `json:"strategy"`
	Advice        string         `json:"advice"`
	Release       *release       `json:"release,omitempty"`
	Candidates    []candidate    `json:"candidates,omitempty"`
	Compatibility *compatibility `json:"compatibility,omitempty"`
	Changes       []change       `json:"changes,omitempty"`
	Advisories    []advisory     `json:"advisories,omitempty"`
}

func outcome(status string) result { return result{Status: status, Strategy: "none"} }

func (r *request) check(key string) result {
	page, target := r.collect(key)
	if target.owner == "" {
		if page.Issue != "" || len(page.Warnings) != 0 || !r.ready() {
			return outcome("unavailable")
		}
		return outcome("stale")
	}
	raw, err := r.invoke(target.owner, update, map[string]any{"lookup": target.lookup, "confirmed": true})
	if err != nil {
		if code(err) == "plugin.host.permissionDenied" {
			return outcome("denied")
		}
		return outcome("unavailable")
	}
	return decodeUpdate(raw)
}

func (v result) valid() bool {
	if !plain(v.Latest, 1024) || !plain(v.Suggested, 1024) || !plain(v.Advice, 4096) {
		return false
	}
	switch v.Status {
	case "unavailable", "failed", "notFound", "denied", "offline", "unsupported", "stale", "unknown":
		return v.Strategy == "none" && v.Latest == "" && v.Suggested == ""
	case "current", "ahead", "withinRange":
		return required(v.Latest, 1024) && v.Strategy == "none" && v.Suggested == ""
	case "review", "changeRange":
		return required(v.Latest, 1024) && v.Strategy == "review" && v.Suggested == ""
	case "major", "minor", "patch":
		if !required(v.Latest, 1024) {
			return false
		}
		switch v.Strategy {
		case "manifest", "lock":
			return required(v.Suggested, 1024)
		case "parent", "review":
			return v.Suggested == ""
		}
	}
	return false
}

func decodeUpdate(raw json.RawMessage) result {
	// Decode optional metadata separately: even a wrong JSON type must not
	// invalidate an otherwise usable update.
	var wire struct {
		Latest, Suggested, Status, Strategy, Advice             string
		Release, Candidates, Compatibility, Changes, Advisories json.RawMessage
	}
	if len(raw) > maxIPC || json.Unmarshal(raw, &wire) != nil {
		return outcome("failed")
	}
	v := result{Latest: wire.Latest, Suggested: wire.Suggested, Status: wire.Status, Strategy: wire.Strategy, Advice: wire.Advice}
	if !v.valid() {
		return outcome("failed")
	}
	var notes release
	if json.Unmarshal(wire.Release, &notes) == nil && notes.valid(v) {
		v.Release = &notes
	}
	if encoded, _ := json.Marshal(v); len(encoded) > maxUpdate {
		v.Release = nil
		if encoded, _ := json.Marshal(v); len(encoded) > maxUpdate {
			return outcome("failed")
		}
	}
	if v.Latest != "" {
		v.addMetadata(wire.Candidates, wire.Compatibility, wire.Changes, wire.Advisories)
	}
	return v
}

func (n release) valid(v result) bool {
	return required(n.Version, 1024) && (n.Version == v.Latest || n.Version == v.Suggested) &&
		plain(n.Title, 512) && plain(n.Summary, 4096) && plain(n.Recommendation, 4096) &&
		(strings.ContainsFunc(n.Summary, substantive) || strings.ContainsFunc(n.Recommendation, substantive)) && safeSource(n.URL)
}

func substantive(c rune) bool { return unicode.IsLetter(c) || unicode.IsNumber(c) }

var (
	sourceURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(?:/[A-Za-z0-9._~+@/-]*)?$`)
	dnsLabel  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	tld       = regexp.MustCompile(`^[a-z]{2,63}$`)
)

// Display-only provenance. Accept canonical DNS names and simple paths, not
// IP literals, credentials, ports, escapes or browser-specific URL syntax.
func safeSource(s string) bool {
	if len(s) > 2048 || !sourceURL.MatchString(s) {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || len(u.Host) > 253 || strings.Contains(u.Path, "//") {
		return false
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	host := strings.ToLower(u.Host)
	labels := strings.Split(host, ".")
	last := labels[len(labels)-1]
	if len(labels) < 2 || !tld.MatchString(last) || host == "home.arpa" || strings.HasSuffix(host, ".home.arpa") {
		return false
	}
	switch last {
	case "localhost", "local", "internal", "lan", "home", "localdomain", "onion", "invalid":
		return false
	}
	for _, label := range labels {
		if !dnsLabel.MatchString(label) || strings.HasPrefix(label, "xn--") {
			return false
		}
	}
	return true
}
