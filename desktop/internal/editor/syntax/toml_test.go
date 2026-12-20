package syntax

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

func TestTOMLInlineTableKeysAfterLongValues(t *testing.T) {
	s := testSyntax(t, "toml")
	line := `sdist = { url = "https://files.pythonhosted.org/packages/0b/7d/bdbf3062e5dae31da8b3de1e3269110beb93d268df4a7f6d22b167c6cee0/annotated_doc-0.0.7.tar.gz", hash = "sha256:0a30ef8f5322a4173720ae6712dc9a5e58f5a19868f3f167b4b5778db066c2b5", size = 10764, upload-time = "2026-11-18T11:06:55.181Z" }`
	got := reference(s, rope.FromString(line))[0]
	for _, key := range []string{"sdist", "url", "hash", "size", "upload-time"} {
		start := strings.Index(line, key+" =")
		var name Name
		for i := 0; i+1 < len(got); i += 2 {
			if int(got[i]) <= start {
				name = Name(got[i+1])
			}
		}
		if name.String() != "key.toml" {
			t.Errorf("key %s at %d has token %q, want key.toml", key, start, name)
		}
	}
}
