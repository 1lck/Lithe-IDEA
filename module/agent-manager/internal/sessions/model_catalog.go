package sessions

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// ModelInfo is a canonical model from models.dev: its standard ID and its official display name.
type ModelInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ModelCatalog maps model strings (raw IDs, routed/dated/suffixed variants, or display names) to
// canonical models.dev entries without hardcoded model tables.
type ModelCatalog struct {
	byFull map[string]ModelInfo
	byBare map[string]ModelInfo
	byKey  map[string]ModelInfo
	models []ModelInfo
}

// NewModelCatalog indexes models for lookup and formatting.
func NewModelCatalog(models []ModelInfo) *ModelCatalog {
	c := &ModelCatalog{
		byFull: make(map[string]ModelInfo, len(models)),
		byBare: make(map[string]ModelInfo, len(models)),
		byKey:  make(map[string]ModelInfo, len(models)*2),
	}
	seen := make(map[string]bool, len(models))
	for _, info := range models {
		info.ID = strings.TrimSpace(info.ID)
		info.Name = strings.TrimSpace(info.Name)
		if info.ID == "" {
			continue
		}
		if info.Name == "" {
			info.Name = info.ID
		}
		c.index(info.ID, info)
		if bare := bareName(info.ID); bare != "" {
			c.indexBare(bare, info)
		}
		if key := CanonicalModelKey(info.ID); key != "" {
			c.indexKey(key, info)
		}
		if key := CanonicalModelKey(info.Name); key != "" {
			c.indexKey(key, info)
		}
		folded := strings.ToLower(info.ID)
		if !seen[folded] {
			seen[folded] = true
			c.models = append(c.models, info)
		}
	}
	slices.SortFunc(c.models, func(a, b ModelInfo) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.ID), strings.ToLower(b.ID)), cmp.Compare(a.ID, b.ID))
	})
	return c
}

func (c *ModelCatalog) index(raw string, info ModelInfo) {
	if _, exists := c.byFull[raw]; !exists {
		c.byFull[raw] = info
	}
}

func (c *ModelCatalog) indexBare(bare string, info ModelInfo) {
	if _, exists := c.byBare[bare]; !exists {
		c.byBare[bare] = info
	}
}

func (c *ModelCatalog) indexKey(key string, info ModelInfo) {
	if _, exists := c.byKey[key]; !exists {
		c.byKey[key] = info
	}
}

// Models returns the sorted canonical models known to the catalog.
func (c *ModelCatalog) Models() []ModelInfo {
	if c == nil || len(c.models) == 0 {
		return nil
	}
	return slices.Clone(c.models)
}

// Resolve finds the canonical models.dev entry for model, matching exact IDs, normalized IDs
// (without route, vendor prefix, context window, effort, or snapshot date), and official names.
func (c *ModelCatalog) Resolve(model string) (ModelInfo, bool) {
	if c == nil {
		return ModelInfo{}, false
	}
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return ModelInfo{}, false
	}
	if info, ok := c.byFull[trimmed]; ok {
		return info, true
	}
	for _, name := range normalizedNames(trimmed) {
		if info, ok := c.byBare[name]; ok {
			return info, true
		}
	}
	for _, name := range normalizedNames(trimmed) {
		if key := CanonicalModelKey(name); key != "" {
			if info, ok := c.byKey[key]; ok {
				return info, true
			}
		}
	}
	if key := CanonicalModelKey(trimmed); key != "" {
		if info, ok := c.byKey[key]; ok {
			return info, true
		}
	}
	return ModelInfo{}, false
}

// MatchProviderModel resolves a provider-listed model against the catalog using its canonical ID,
// model ID, and display name in that order.
func (c *ModelCatalog) MatchProviderModel(id, displayName, canonicalID string) (ModelInfo, bool) {
	for _, candidate := range []string{canonicalID, id, displayName} {
		if info, ok := c.Resolve(candidate); ok {
			return info, true
		}
	}
	return ModelInfo{}, false
}

// Format formats model as its official display name (standardID == false) or canonical standard ID
// (standardID == true), falling back to the original model string when it is not in the catalog.
func (c *ModelCatalog) Format(model string, standardID bool) string {
	info, ok := c.Resolve(model)
	if !ok {
		return model
	}
	if standardID {
		return info.ID
	}
	if info.Name != "" {
		return info.Name
	}
	return info.ID
}

// vendorDotPrefixes are cloud inference-profile geography and maker prefixes such as
// "us.anthropic.claude-sonnet-4-6" or "global.openai.gpt-5".
var (
	geoPrefixes = []string{"global.", "us-gov.", "us.", "eu.", "ap.", "au.", "ca.", "jp.", "uk.", "kr.", "in."}
	makerDots   = []string{
		"anthropic.", "amazon.", "meta.", "mistral.", "cohere.", "ai21.", "deepseek.", "qwen.",
		"openai.", "google.", "moonshotai.", "moonshot.", "minimax.", "nvidia.", "writer.", "xai.", "zai.",
	}
)

// stripVendorDot removes cloud region and maker prefixes separated by dots.
func stripVendorDot(s string) string {
	rest := s
	for _, geo := range geoPrefixes {
		if after, ok := strings.CutPrefix(rest, geo); ok {
			rest = after
			break
		}
	}
	for _, maker := range makerDots {
		if after, ok := strings.CutPrefix(rest, maker); ok && after != "" {
			return after
		}
	}
	return s
}

// stripContextTail removes trailing context-window annotations such as "[1m]" or "@500k".
func stripContextTail(s string) string {
	if i := strings.LastIndexByte(s, '['); i > 0 && strings.HasSuffix(s, "]") {
		s = s[:i]
	}
	if i := strings.LastIndexByte(s, '@'); i > 0 {
		tail := s[i+1:]
		if isWindowSize(tail) {
			s = s[:i]
		}
	}
	return s
}

func isWindowSize(s string) bool {
	if len(s) == 0 {
		return false
	}
	if last := s[len(s)-1]; last == 'k' || last == 'm' {
		s = s[:len(s)-1]
	}
	if len(s) == 0 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// stripSnapshotDate strips trailing dated snapshot markers such as "-20260801", "@20260801",
// "-2026-08-01", or 6-digit YYMMDD "-260910".
func stripSnapshotDate(s string) string {
	// Dashed YYYY-MM-DD suffix, e.g. gpt-5-2025-08-07.
	if len(s) > 11 && s[len(s)-11] == '-' && isDashedDate(s[len(s)-10:]) {
		return s[:len(s)-11]
	}
	if i := strings.LastIndexAny(s, "-@"); i > 0 && isCompactDate(s[i+1:]) {
		return s[:i]
	}
	return s
}

func isDashedDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i := range len(s) {
		if i == 4 || i == 7 {
			continue
		}
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return strings.HasPrefix(s, "20")
}

func isCompactDate(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	switch len(s) {
	case 8:
		return strings.HasPrefix(s, "20")
	case 6:
		yy := int(s[0]-'0')*10 + int(s[1]-'0')
		mm := int(s[2]-'0')*10 + int(s[3]-'0')
		dd := int(s[4]-'0')*10 + int(s[5]-'0')
		return yy >= 23 && yy <= 39 && mm >= 1 && mm <= 12 && dd >= 1 && dd <= 31
	}
	return false
}

// CanonicalModelKey reduces a model ID or official display name to a separator-normalized key
// (lowercase, route/vendor/context/date stripped, version dots and "p" normalized to "-",
// whitespace/underscores collapsed to "-"), matching models across naming conventions.
func CanonicalModelKey(model string) string {
	k := strings.ToLower(strings.TrimSpace(model))
	if k == "" {
		return ""
	}
	k = stripContextTail(k)
	if i := strings.LastIndexByte(k, '/'); i >= 0 {
		k = k[i+1:]
	}
	k = stripVendorDot(k)
	var b strings.Builder
	b.Grow(len(k))
	prevDash := false
	for _, r := range k {
		if r == '-' || r == '_' || unicode.IsSpace(r) {
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
			continue
		}
		b.WriteRune(r)
		prevDash = false
	}
	out := []byte(strings.Trim(b.String(), "-"))
	for i := 1; i+1 < len(out); i++ {
		if (out[i] == '.' || out[i] == 'p') && isDigit(out[i-1]) && isDigit(out[i+1]) {
			out[i] = '-'
		}
	}
	k = stripSnapshotDate(string(out))
	return strings.Trim(k, "-")
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
