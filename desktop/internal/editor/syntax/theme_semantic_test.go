package syntax

import "testing"

func TestThemeExplicitEditorColorKeepsSemanticFontAndOverridesImportedColors(t *testing.T) {
	opts := ThemeOptions{
		ChangedRoles: map[string]string{"functionCall": "#223344"},
		Custom:       &CustomTheme{Tokens: map[string]CustomTokenStyle{"keyword": {Foreground: "#110022"}}},
		Semantic:     map[string]CustomTokenStyle{"keyword.control": {Foreground: "#332244", FontStyle: "italic", SetsFontStyle: true}},
		EditorRoles:  map[string]string{"keyword": "#abcdef"},
	}
	theme := BuildTheme(opts, DefaultPalette())
	for _, name := range []Name{Intern("keyword"), Intern("keyword.control") | semanticName} {
		if style := theme.Style(name); style.Foreground != 0xabcdef || name&semanticName != 0 && style.Font&Italic == 0 {
			t.Errorf("wrong precedence for %v: %+v", name, style)
		}
	}
	if fg := theme.Match("function.call").Foreground; fg != 0x223344 {
		t.Fatalf("function call = %x", fg)
	}
}

func TestSemanticThemeDoesNotRestyleLexicalNames(t *testing.T) {
	theme := BuildTheme(ThemeOptions{
		Custom:   &CustomTheme{Tokens: map[string]CustomTokenStyle{"method": {Foreground: "#F09933"}}},
		Semantic: map[string]CustomTokenStyle{"method": {Foreground: "#BB4400", FontStyle: "italic", SetsFontStyle: true}},
	}, DefaultPalette())
	method := Intern("method")
	if got := theme.Style(method).Foreground; got != 0xF09933 {
		t.Fatalf("lexical: %x", got)
	}
	if got := theme.Style(method | semanticName); got.Foreground != 0xBB4400 || got.Font&Italic == 0 {
		t.Fatalf("semantic: %+v", got)
	}
	if (method | semanticName).String() != "method" {
		t.Fatal("marker escaped into token identity")
	}
}
