package syntax

import (
	"strings"
	"testing"
)

func TestTOMLInlineTableKeysAfterLongValues(t *testing.T) {
	s := testSyntax(t, "toml")
	line := `sdist = { url = "https://files.pythonhosted.org/packages/0b/7d/bdbf3062e5dae31da8b3de1e3269110beb93d268df4a7f6d22b167c6cee0/annotated_doc-0.0.7.tar.gz", hash = "sha256:0a30ef8f5322a4173720ae6712dc9a5e58f5a19868f3f167b4b5778db066c2b5", size = 10764, upload-time = "2026-11-18T11:06:55.181Z" }`
	tokens, _, stopped := s.Grammar().NewTokenizer().TokenizeLine(nil, []byte(line), nil, 0)
	if stopped {
		t.Fatal("tokenization stopped without a time limit")
	}
	for _, key := range []string{"sdist", "url", "hash", "size", "upload-time"} {
		start := strings.Index(line, key+" =")
		var scopes string
		for _, token := range tokens {
			if token.Start > start {
				break
			}
			scopes = token.Scopes.String()
		}
		if !strings.Contains(scopes, "support.type.property-name.toml") {
			t.Errorf("key %s at %d has scopes %s", key, start, scopes)
		}
	}
}
