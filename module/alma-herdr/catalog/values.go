package catalog

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// object is a parsed JSON object, nil-safe to read.
type object map[string]any

func (o object) Val(k string) any { return o[k] }

func (o object) Get(k string) (any, bool) {
	v, ok := o[k]
	return v, ok
}

func (o object) Keys() []string {
	keys := make([]string, 0, len(o))
	for k := range o {
		keys = append(keys, k)
	}
	return keys
}

func parseJSON(b []byte) (any, error) {
	var v any
	err := json.Unmarshal(b, &v)
	return v, err
}

func asObject(v any) (object, bool) {
	m, ok := v.(map[string]any)
	return m, ok && m != nil
}

func objOf(v any) object {
	o, _ := asObject(v)
	return o
}

func ccGet(v any, k string) any { return objOf(v).Val(k) }

func asAnyList(v any) []any {
	l, _ := v.([]any)
	return l
}

func jsStrings(v any) []string {
	out := []string{}
	for _, x := range asAnyList(v) {
		if s, ok := x.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// isJSSpace also takes the byte order mark JavaScript's trim() takes.
func isJSSpace(r rune) bool { return r == 0xFEFF || (unicode.IsSpace(r) && r != 0x85) }

func trimJS(s string) string { return strings.TrimFunc(s, isJSSpace) }

// decodeUTF8 replaces what isn't UTF-8, such as a character cut at the end
// of the bytes read.
func decodeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return strings.ToValidUTF8(string(b), "\uFFFD")
}
