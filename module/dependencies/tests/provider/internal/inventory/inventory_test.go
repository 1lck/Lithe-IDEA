package inventory

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestGoDeclarations(t *testing.T) {
	const data = `module example.com/app
// require example.com/ignored v1.0.0
require (
	example.com/z v1.2.3 // indirect
	example.com/a v1.0.0+build // ordinary comment
)
require git.private.internal/team/lib v0.1.0
replace (
	example.com/a => ../private-local
	example.com/z v1.2.3 => example.com/fork v1.9.9
)
`
	want := []Row{
		{"[redacted]", "v0.1.0", "direct", "go.mod"},
		{"example.com/a", "v1.0.0+build", "direct", "go.mod"},
		{"example.com/z", "v1.2.3", "indirect", "go.mod"},
	}
	got, err := Parse("go.mod", []byte(data))
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("unexpected declarations: %v, %v", got, err)
	}
}

func TestNPMDeclarations(t *testing.T) {
	const data = `{
		"dependencies":{"z":"^1.0.0","a":"workspace:*","@scope/lib":"~2.1.0-beta.1"},
		"devDependencies":{"z":"latest"},
		"peerDependencies":{"z":">=1.2 <2 || ^3"},
		"optionalDependencies":{"b":"1.x"},
		"scripts":{"install":"ignored"}
	}`
	want := []Row{
		{"@scope/lib", "~2.1.0-beta.1", "direct", "package.json"},
		{"a", "workspace:*", "direct", "package.json"},
		{"b", "1.x", "optional", "package.json"},
		{"z", "latest", "dev", "package.json"},
		{"z", "^1.0.0", "direct", "package.json"},
		{"z", ">=1.2 <2 || ^3", "peer", "package.json"},
	}
	got, err := Parse("package.json", []byte(data))
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("unexpected declarations: %v, %v", got, err)
	}
}

func TestLocatorRedaction(t *testing.T) {
	for _, spec := range []string{
		"git+https://user:" + "fixture" + "@private.invalid/repo#main",
		"https://private.invalid/pkg?token=secret", "git@private.invalid:repo",
		"file:../secret", "../secret", "private.invalid", "10.0.0.1",
	} {
		data := fmt.Sprintf(`{"dependencies":{"lib":%q}}`, spec)
		rows, err := Parse("package.json", []byte(data))
		if err != nil || len(rows) != 1 || rows[0] != (Row{"lib", "[redacted]", "direct", "package.json"}) {
			t.Fatal("expected a single sanitized declaration")
		}
	}
}

func TestNoDependencies(t *testing.T) {
	for name, data := range map[string]string{"package.json": `{}`, "go.mod": "module example.com/app\n"} {
		if rows, err := Parse(name, []byte(data)); err != nil || len(rows) != 0 {
			t.Errorf("%s: expected empty inventory", name)
		}
	}
}

func TestRejectedInput(t *testing.T) {
	for i, tc := range []struct{ name, data string }{
		{"./go.mod", "module example.com/app"},
		{"secret/package.json", `{}`},
		{`dir\package.json`, `{}`},
		{"package-lock.json", `{}`},
		{"go.mod", ""},
		{"go.mod", "// comment only"},
		{"go.mod", "module example.com/app\nrequire (\nsecret.invalid/lib bad\n)"},
		{"package.json", " \n"},
		{"package.json", `null`},
		{"package.json", `[]`},
		{"package.json", `{"secret":}`},
		{"package.json", `{"dependencies":null}`},
		{"package.json", `{"devDependencies":{"secret":null}}`},
		{"package.json", `{"peerDependencies":{"secret":42}}`},
		{"package.json", `{"optionalDependencies":{"https://secret.invalid":"1"}}`},
		{"package.json", `{}` + strings.Repeat(" ", maxBytes-1)},
	} {
		rows, err := Parse(tc.name, []byte(tc.data))
		if rows != nil || err == nil || (err.Error() != "invalid dependency manifest" && err.Error() != "unsupported dependency manifest") {
			t.Errorf("case %d: expected no rows and a sanitized error", i)
		}
	}
}

func TestLimitAfterSorting(t *testing.T) {
	var data strings.Builder
	data.WriteString(`{"dependencies":{`)
	for i := maxRows; i >= 0; i-- {
		if i != maxRows {
			data.WriteByte(',')
		}
		fmt.Fprintf(&data, `"pkg%04d":"*"`, i)
	}
	data.WriteString(`}}`)
	for range 3 {
		rows, err := Parse("package.json", []byte(data.String()))
		if err != nil || len(rows) != maxRows {
			t.Fatalf("got %d rows, %v", len(rows), err)
		}
		for i, row := range rows {
			if row.Name != fmt.Sprintf("pkg%04d", i) {
				t.Fatalf("unexpected row at %d", i)
			}
		}
	}
}
