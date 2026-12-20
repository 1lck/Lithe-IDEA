package syntax

import (
	"bytes"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// These match the Core command's limits for variable candidates.
	rainbowVariableMaxCount     = 10_000
	rainbowVariableMaxNameBytes = 256
)

// Variable identifies one variable candidate's exact spelling and absolute UTF-8 byte range.
type Variable struct {
	Start, End uint32
	Name       string
}

// CandidateRules is grammar metadata, independent of the language's ID. Empty rules use
// only generic variable classes; custom grammars inherit the bundled metadata they extend.
type CandidateRules struct {
	ExcludedNames, IdentifierPrefixes []string
	QualifierScopes                   []string
}

type candidateLexState struct {
	afterAccessor bool
}

type variableCandidates struct {
	limit  int
	ranges []Variable
	roles  []uint8
	rules  *CandidateRules
	state  candidateLexState
}

const (
	candidateDeclaration uint8 = 1 << iota
	candidateNeedsDeclaration
	candidateQualifier
)

func (v *variableCandidates) appendLine(line []byte, tokens []lexToken, lineStart int) bool {
	complete := true
	rules := v.rules
	if rules == nil {
		rules = &CandidateRules{}
	}
	for i, token := range tokens {
		end := len(line)
		if i+1 < len(tokens) {
			end = int(tokens[i+1].Start)
		}
		startCol := int(token.Start)
		if startCol >= end || startCol < 0 || end > len(line) {
			continue
		}
		raw := line[startCol:end]
		word := bytes.TrimSpace(raw)
		if len(word) == 0 || token.Class == lexLiteral {
			continue
		}
		member := v.state.afterAccessor
		v.state.afterAccessor = token.Class == lexAccessor
		if member || token.Class != lexVariable || slices.Contains(rules.ExcludedNames, string(word)) || len(word) > rainbowVariableMaxNameBytes {
			continue
		}
		identifier := word
		for _, prefix := range rules.IdentifierPrefixes {
			if bytes.HasPrefix(identifier, []byte(prefix)) {
				identifier = identifier[len(prefix):]
				break
			}
		}
		if !rainbowVariableName(identifier) {
			continue
		}
		// Skip PascalCase type qualifiers before a member accessor (e.g. ReflectUtil.getFieldValue).
		if len(rules.QualifierScopes) > 0 && nextNonSpaceClass(line, tokens, i+1) == lexAccessor {
			if first, _ := utf8.DecodeRune(identifier); unicode.IsUpper(first) {
				continue
			}
		}
		if len(v.ranges) == v.limit {
			complete = false
			continue
		}
		start := uint32(lineStart + startCol + len(raw) - len(bytes.TrimLeftFunc(raw, unicode.IsSpace)))
		v.ranges = append(v.ranges, Variable{Start: start, End: start + uint32(len(word)), Name: string(word)})
		v.roles = append(v.roles, 0)
	}
	return complete
}

func nextNonSpaceClass(line []byte, tokens []lexToken, from int) uint8 {
	for j := from; j < len(tokens); j++ {
		end := len(line)
		if j+1 < len(tokens) {
			end = int(tokens[j+1].Start)
		}
		startCol := int(tokens[j].Start)
		if startCol >= 0 && startCol < end && end <= len(line) && len(bytes.TrimSpace(line[startCol:end])) > 0 {
			return tokens[j].Class
		}
	}
	return lexCode
}

func rainbowVariableScope(scope string) bool {
	if !scopeMatches(scope, "variable") {
		return false
	}
	// The grammar uses nested variable scopes for properties, labels and language built-ins.
	// Filter by whole segments so forms such as variable.other.constant.object.property match.
	for part := range strings.SplitSeq(scope, ".") {
		switch part {
		case "property", "enummember", "import", "label", "language", "type", "metavariable", "regexp":
			return false
		}
	}
	return true
}

func rainbowVariableName(word []byte) bool {
	for offset, r := range string(word) {
		if !(r == '_' || r == '$' || unicode.IsLetter(r) || offset > 0 && (unicode.IsDigit(r) || unicode.IsMark(r))) {
			return false
		}
	}
	return len(word) > 0
}
