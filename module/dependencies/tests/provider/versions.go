package main

import (
	"strings"

	"golang.org/x/mod/semver"
)

// x/mod accepts abbreviated Go versions. A registry version or lock must
// instead contain all three numeric components.
func npmVersion(s string) bool {
	v := "v" + s
	return len(s) <= 256 && semver.IsValid(v) && semver.Canonical(v)+semver.Build(v) == v
}

type npmSpec struct{ op, floor string }

func parseSpec(s string) (npmSpec, bool) {
	s = strings.TrimSpace(s)
	if s == "*" || s == "x" || s == "X" {
		return npmSpec{op: "*"}, true
	}
	var op string
	if len(s) > 0 && strings.ContainsAny(s[:1], "^~=") {
		op, s = s[:1], strings.TrimSpace(s[1:])
	}
	s = strings.TrimPrefix(s, "v")
	return npmSpec{op, "v" + s}, npmVersion(s)
}

func (s npmSpec) contains(v string) bool {
	if s.op == "*" {
		return true
	}
	if semver.Compare(v, s.floor) < 0 {
		return false
	}
	switch s.op {
	case "^":
		if semver.Major(s.floor) != "v0" {
			return semver.Major(v) == semver.Major(s.floor)
		}
		if semver.MajorMinor(s.floor) == "v0.0" {
			return v == s.floor
		}
		fallthrough
	case "~":
		return semver.MajorMinor(v) == semver.MajorMinor(s.floor)
	default:
		return semver.Compare(v, s.floor) == 0
	}
}

func recommend(d declaration, latest string) result {
	review := result{Latest: latest, Status: "review", Strategy: "review"}
	base, target := d.Version, latest
	strategy := "manifest"
	if d.Source == "package.json" {
		target = "v" + latest
		spec, ok := parseSpec(d.Version)
		if !ok || semver.Prerelease(spec.floor) != "" {
			return review
		}
		base = spec.floor
		inside := spec.contains(target)
		if d.Locked != "" {
			base = "v" + d.Locked
			if !spec.contains(base) {
				return review
			}
		} else if spec.op == "^" || spec.op == "~" || spec.op == "*" {
			// A lower bound is not evidence of the installed version.
			if inside {
				return result{Latest: latest, Status: "withinRange", Strategy: "none"}
			}
			if semver.Compare(target, base) < 0 {
				return review
			}
			review.Status = "changeRange"
			return review
		}
		if inside {
			strategy = "lock"
		}
	}
	if !semver.IsValid(base) || semver.Prerelease(base) != "" {
		return review
	}
	switch semver.Compare(base, target) {
	case 0:
		return result{Latest: latest, Status: "current", Strategy: "none"}
	case 1:
		return result{Latest: latest, Status: "ahead", Strategy: "none"}
	}
	status := "patch"
	if semver.Major(base) != semver.Major(target) {
		status, strategy = "major", "review"
	} else if semver.MajorMinor(base) != semver.MajorMinor(target) {
		status = "minor"
		if semver.Major(base) == "v0" {
			strategy = "review"
		}
	} else if semver.MajorMinor(base) == "v0.0" && d.Source == "package.json" {
		strategy = "review"
	}
	if d.Kind == "indirect" {
		strategy = "parent"
	}
	r := result{Latest: latest, Status: status, Strategy: strategy}
	if strategy == "lock" || strategy == "manifest" {
		r.Suggested = latest
	}
	return r
}
