package versions

import (
	"cmp"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// semantic is a version in the order of Semantic Versioning 2.0.0, section 11, without its build.
type semantic struct {
	// numbers are the dotted ones without leading zeros; missing ones are "".
	numbers [4]string
	// preRelease is nil for a release.
	preRelease []string
}

// compare says how installed relates to latest, as an agents.Version constant. A version that is not
// semantic has no order, only equality.
func compare(installed, latest string) string {
	installed, latest = withoutV(installed), withoutV(latest)
	left, ok := parse(installed)
	right, alsoOK := parse(latest)
	switch {
	case ok && alsoOK:
		return [...]string{agents.VersionOlder, agents.VersionSame, agents.VersionNewer}[left.compare(right)+1]
	case installed == latest:
		return agents.VersionSame
	}
	return agents.VersionDifferent
}

func withoutV(version string) string {
	if version != "" && (version[0] == 'v' || version[0] == 'V') {
		return version[1:]
	}
	return version
}

func parse(version string) (semantic, bool) {
	var out semantic
	version, build, hasBuild := strings.Cut(version, "+")
	core, preRelease, hasPreRelease := strings.Cut(version, "-")
	if hasBuild && !identifiers(strings.Split(build, ".")) {
		return out, false
	}
	if hasPreRelease {
		if out.preRelease = strings.Split(preRelease, "."); !identifiers(out.preRelease) {
			return out, false
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) > len(out.numbers) {
		return out, false
	}
	for i, part := range parts {
		// A longer number is a date or a hash, not a version.
		if !numeric(part) || len(part) > 19 {
			return out, false
		}
		out.numbers[i] = strings.TrimLeft(part, "0")
	}
	return out, true
}

func identifiers(all []string) bool {
	return !slices.ContainsFunc(all, func(each string) bool {
		return each == "" || strings.ContainsFunc(each, func(r rune) bool {
			return (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '-'
		})
	})
}

func numeric(text string) bool {
	return text != "" && !strings.ContainsFunc(text, func(r rune) bool { return r < '0' || r > '9' })
}

// compareNumbers orders decimal numbers without leading zeros.
func compareNumbers(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
}

func (s semantic) compare(other semantic) int {
	if order := slices.CompareFunc(s.numbers[:], other.numbers[:], compareNumbers); order != 0 {
		return order
	}
	switch {
	case s.preRelease == nil && other.preRelease == nil:
		return 0
	case s.preRelease == nil:
		return 1
	case other.preRelease == nil:
		return -1
	}
	return slices.CompareFunc(s.preRelease, other.preRelease, func(a, b string) int {
		switch {
		case numeric(a) && numeric(b):
			return compareNumbers(strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0"))
		case numeric(a):
			return -1
		case numeric(b):
			return 1
		}
		return cmp.Compare(a, b)
	})
}
