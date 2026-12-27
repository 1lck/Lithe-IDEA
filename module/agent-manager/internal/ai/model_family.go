package ai

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
)

// modelRank orders the models of one family: by version numbers, then by date. "latest" ranks
// above every date, and no date below.
type modelRank struct {
	version []uint64
	date    uint64
}

func (r modelRank) compare(other modelRank) int {
	return cmp.Or(slices.Compare(r.version, other.version), cmp.Compare(r.date, other.date))
}

// NewestModels are the newest model of each family among ids.
func NewestModels(ids []string) map[string]bool {
	type member struct {
		id   string
		rank modelRank
	}
	newest := map[string]member{}
	for _, id := range ids {
		family, rank := modelFamily(id)
		best, known := newest[family]
		if order := rank.compare(best.rank); !known || order > 0 || (order == 0 && id < best.id) {
			newest[family] = member{id, rank}
		}
	}
	out := make(map[string]bool, len(newest))
	for _, model := range newest {
		out[model.id] = true
	}
	return out
}

// modelFamily splits a model ID into its family and its rank there. The family is the words of
// the ID: claude-sonnet-4-5-20250929 and claude-sonnet-4-20250514 are both claude-sonnet, and
// the first ranks higher. A vendor before a slash is part of the family.
func modelFamily(id string) (string, modelRank) {
	id = strings.ToLower(id)
	slash := strings.LastIndexByte(id, '/') + 1
	tokens := strings.FieldsFunc(id[slash:], func(c rune) bool { return strings.ContainsRune("-_.:@", c) })
	var words []string
	var rank modelRank
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		switch {
		case token == "latest":
			rank.date = math.MaxUint64
		case !isNumber(token):
			words = append(words, token)
		case len(token) == 8 && strings.HasPrefix(token, "20"):
			rank.date = number(token)
		// 2024-08-06 is three tokens and one date.
		case len(token) == 4 && strings.HasPrefix(token, "20") && i+2 < len(tokens) &&
			len(tokens[i+1]) == 2 && isNumber(tokens[i+1]) && len(tokens[i+2]) == 2 && isNumber(tokens[i+2]):
			rank.date = number(token + tokens[i+1] + tokens[i+2])
			i += 2
		default:
			rank.version = append(rank.version, number(token))
		}
	}
	return id[:slash] + strings.Join(words, "-"), rank
}

func isNumber(token string) bool {
	return !strings.ContainsFunc(token, func(c rune) bool { return c < '0' || c > '9' })
}

// number is the value of a token of digits; one too long for a uint64 is the largest.
func number(token string) uint64 {
	n, err := strconv.ParseUint(token, 10, 64)
	if err != nil {
		return math.MaxUint64
	}
	return n
}
