package ai

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Neither the home directory nor the environment comes from the developer's account.
func TestDiscoverProviders(t *testing.T) {
	const codexConfig = "model = 'fixture-model'\nmodel_provider = 'gateway'\n[model_providers.gateway]\nbase_url = 'https://example.test/v1'\nrequires_openai_auth = true\n"
	const codexAuth = `{"OPENAI_API_KEY":"codex-key"}`
	const claudeSettings = `{"env":{"ANTHROPIC_API_KEY":"claude-key"}}`
	for _, test := range []struct {
		name        string
		files       map[string]string
		environment map[string]string
		// keys are the keys of the providers found; pick is the one generation takes.
		keys map[string]string
		pick string
	}{
		{name: "no configuration"},
		{
			name:  "both sources",
			files: map[string]string{".codex/config.toml": codexConfig, ".codex/auth.json": codexAuth, ".claude/settings.json": claudeSettings},
			keys:  map[string]string{"codex": "codex-key", "claude": "claude-key"}, pick: "codex",
		},
		{
			name:        "environment without files",
			environment: map[string]string{"ANTHROPIC_API_KEY": "environment-key"},
			keys:        map[string]string{"claude": "environment-key"}, pick: "claude",
		},
		{
			name:        "directories from the environment",
			files:       map[string]string{"codex-home/config.toml": codexConfig, "codex-home/auth.json": codexAuth, "claude-home/settings.json": claudeSettings},
			environment: map[string]string{"CODEX_HOME": "codex-home", "CLAUDE_CONFIG_DIR": "claude-home"},
			keys:        map[string]string{"codex": "codex-key", "claude": "claude-key"}, pick: "codex",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			for name, contents := range test.files {
				path := filepath.Join(home, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			environment := maps.Clone(test.environment)
			for _, key := range []string{"CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
				if relative := environment[key]; relative != "" {
					environment[key] = filepath.Join(home, relative)
				}
			}
			providers := discoverProviders(home, environment)
			keys := map[string]string{}
			for source, provider := range providers {
				if keys[source] = provider.APIKey; !provider.Usable() {
					t.Errorf("%s cannot be used: %+v", source, provider)
				}
			}
			if !maps.Equal(keys, test.keys) {
				t.Fatalf("providers = %v, want %v", keys, test.keys)
			}
			if got, err := pick(providers, Sources()); got.Source != test.pick || (err == nil) != (test.pick != "") {
				t.Fatalf("picked %q %v, want %q", got.Source, err, test.pick)
			}
		})
	}
}

func TestDiscoverReportsAFileItCannotRead(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(strings.Repeat("#", configFileLimit+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, found := discover("codex", home, nil); !found || got.Issue != issueConfigRead || got.Usable() {
		t.Fatalf("got %+v %v", got, found)
	}
}

func TestPickTakesTheFirstUsableProvider(t *testing.T) {
	usable := Provider{Endpoint: "https://a", APIKey: "k"}
	issue, noKey := usable, usable
	issue.Issue = issueUnsupportedAuth
	noKey.APIKey, noKey.MissingKey = "", true
	for _, test := range []struct {
		name      string
		providers map[string]Provider
		sources   []string
		found     bool
	}{
		{"past one without a key", map[string]Provider{"codex": noKey, "claude": usable}, Sources(), true},
		{"past one with an issue", map[string]Provider{"codex": issue, "claude": usable}, Sources(), true},
		{"only the sources asked for", map[string]Provider{"claude": usable}, []string{"codex"}, false},
		{"none", nil, Sources(), false},
	} {
		got, err := pick(test.providers, test.sources)
		if test.found && (err != nil || got != usable) || !test.found && !errors.Is(err, ErrNoProvider) {
			t.Errorf("%s = %+v %v", test.name, got, err)
		}
	}
}
