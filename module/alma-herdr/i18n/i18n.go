// Package i18n gives the views their words in the language of the editor. The
// keys and the Chinese are Alma's (shared/locales, see catalog/LICENSE.alma), so
// that both programs say the same; keys that begin with "lithe." are our own.
package i18n

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Language is one the views are translated into.
type Language int32

const (
	English Language = iota
	Chinese
)

var current atomic.Int32

// Use speaks l from the next paint on.
func Use(l Language) { current.Store(int32(l)) }

// Current is the language in use.
func Current() Language { return Language(current.Load()) }

// Parse reads a language tag, such as "zh-CN" or "zh_CN.UTF-8".
func Parse(tag string) Language {
	if strings.HasPrefix(strings.ToLower(tag), "zh") {
		return Chinese
	}
	return English
}

//go:embed zh.json
var zhJSON []byte

var chinese = sync.OnceValue(func() map[string]string {
	words := map[string]string{}
	if err := json.Unmarshal(zhJSON, &words); err != nil {
		panic(err) // the file is part of the program
	}
	return words
})

// T is the text of key, which reads english in English, with each {{name}} in it
// replaced: T("key", "Open #{{number}}", "number", "5").
func T(key, english string, values ...string) string {
	text := english
	if Current() == Chinese {
		if zh, ok := chinese()[key]; ok {
			text = zh
		}
	}
	for i := 0; i+1 < len(values); i += 2 {
		text = strings.ReplaceAll(text, "{{"+values[i]+"}}", values[i+1])
	}
	return text
}

// N is T for a number of things: one is the English for a single one, other for
// any other number, and {{count}} stands for it.
func N(key string, count int, one, other string, values ...string) string {
	english := other
	if count == 1 {
		english = one
	}
	return T(key, english, append([]string{"count", strconv.Itoa(count)}, values...)...)
}
