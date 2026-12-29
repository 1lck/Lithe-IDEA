package ai

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestConfigurationFiles(t *testing.T) {
	paths := func(source string, environment map[string]string) []string {
		var out []string
		for _, file := range configurationFiles(source, "home", environment) {
			out = append(out, file.key+"="+filepath.ToSlash(file.path))
		}
		return out
	}
	overridden := map[string]string{"CODEX_HOME": "x", "CLAUDE_CONFIG_DIR": "c"}
	for _, test := range []struct {
		source      string
		environment map[string]string
		want        []string
	}{
		{"codex", nil, []string{"config=home/.codex/config.toml", "auth=home/.codex/auth.json"}},
		{"codex", overridden, []string{"config=x/config.toml", "auth=x/auth.json"}},
		{"claude", map[string]string{"CLAUDE_CONFIG_DIR": " "}, []string{"settings=home/.claude/settings.json", "credentials=home/.claude/.credentials.json", "root=home/.claude.json"}},
		{"claude", overridden, []string{"settings=c/settings.json", "credentials=c/.credentials.json", "root=home/.claude.json"}},
		{"other", nil, nil},
	} {
		if got := paths(test.source, test.environment); !slices.Equal(got, test.want) {
			t.Errorf("%s %v = %q, want %q", test.source, test.environment, got, test.want)
		}
	}
}

type configurationCase struct {
	name        string
	files       map[string]string
	environment map[string]string
	// want is nil when no provider may be found.
	want *Provider
}

func testConfigurations(t *testing.T, source string, cases []configurationCase) {
	t.Helper()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, found := parseConfiguration(source, test.files, test.environment)
			if found != (test.want != nil) {
				t.Fatalf("found = %v: %+v", found, got)
			}
			if found && got != *test.want {
				t.Fatalf("got  %+v\nwant %+v", got, *test.want)
			}
		})
	}
}

func TestParseCodex(t *testing.T) {
	const company = `
model = 'fixture-model'
model_provider = 'company'
[model_providers.company]
base_url = 'https://gateway.example.test/v1'
`
	codex := func(name, endpoint, model, protocol, key string) *Provider {
		return &Provider{
			Source: "codex", Name: "Codex · " + name, Endpoint: endpoint, Model: model,
			Protocol: protocol, Authentication: "bearer", APIKey: key, MissingKey: key == "",
		}
	}
	gateway := func(protocol, key string) *Provider {
		return codex("company", "https://gateway.example.test/v1", "fixture-model", protocol, key)
	}
	invalid := &Provider{Source: "codex", Issue: issueInvalidConfig}
	auth := `{"OPENAI_API_KEY":"auth-key"}`
	openAI := map[string]string{"OPENAI_API_KEY": "environment-key"}
	testConfigurations(t, "codex", []configurationCase{
		{"the profile wins", map[string]string{fileAuth: auth, fileConfig: `
model = 'unused'
profile = 'work'
[profiles.work]
model = 'fixture-model'
model_provider = 'company'
[model_providers.company]
base_url = 'https://gateway.example.test/v1'
requires_openai_auth = true
`}, openAI, gateway(protocolResponses, "auth-key")},
		{"OpenAI with a ChatGPT login uses the environment",
			map[string]string{fileConfig: "model = 'm'", fileAuth: `{"OPENAI_API_KEY":null,"tokens":{"access_token":"login"}}`}, openAI,
			codex("openai", "https://api.openai.com/v1", "m", protocolResponses, "environment-key")},
		{"a missing declared variable never falls back",
			map[string]string{fileConfig: company + "wire_api = 'chat'\nenv_key = 'COMPANY_KEY'", fileAuth: auth}, openAI,
			gateway(protocolChat, "")},
		{"a declared variable",
			map[string]string{fileConfig: company + "env_key = 'COMPANY_KEY'"}, map[string]string{"COMPANY_KEY": " company-key "},
			gateway(protocolResponses, "company-key")},
		{"a key in the file",
			map[string]string{fileConfig: company + "experimental_bearer_token = 'inline-key'"}, nil,
			gateway(protocolResponses, "inline-key")},
		{"the account's key is not sent to a provider that does not ask for it",
			map[string]string{fileConfig: company, fileAuth: auth}, openAI, gateway(protocolResponses, "")},
		{"a provider without an address", map[string]string{fileConfig: "model = 'm'\nmodel_provider = 'custom'"}, nil, invalid},
		{"an unknown wire", map[string]string{fileConfig: company + "wire_api = 'other'"}, nil, invalid},
		{"no model", map[string]string{fileConfig: "model_provider = 'openai'"}, nil, invalid},
		{"not configured", map[string]string{fileConfig: " \n", fileAuth: auth}, openAI, nil},
		{"broken TOML", map[string]string{fileConfig: "model = ["}, nil, nil},
		{"broken login", map[string]string{fileConfig: company, fileAuth: "[]"}, nil, nil},
		{"a key that is no text", map[string]string{fileConfig: company, fileAuth: `{"OPENAI_API_KEY":1}`}, nil, nil},
	})
}

func TestParseClaude(t *testing.T) {
	const official = "https://api.anthropic.com/v1"
	claude := func(endpoint, model, authentication, key string) *Provider {
		return &Provider{
			Source: "claude", Name: "Claude", Endpoint: endpoint, Model: model, Protocol: protocolAnthropic,
			Authentication: authentication, APIKey: key, MissingKey: key == "",
		}
	}
	unsupported := claude(official, "claude-sonnet-4-5", "bearer", "")
	unsupported.Issue, unsupported.MissingKey = issueUnsupportedAuth, false
	withKey := *unsupported
	withKey.Authentication = "apiKey"
	testConfigurations(t, "claude", []configurationCase{
		{"settings win over the environment and an alias is resolved", map[string]string{
			fileSettings: `{"env":{"ANTHROPIC_BASE_URL":"https://example.test/v1","ANTHROPIC_MODEL":"Sonnet","ANTHROPIC_DEFAULT_SONNET_MODEL":"fixture-model","ANTHROPIC_API_KEY":"settings-key"}}`,
			fileRoot:     `{"apiKey":"root-key"}`,
		}, map[string]string{"ANTHROPIC_API_KEY": "environment-key", "ANTHROPIC_BASE_URL": "https://ignored.example.test"},
			claude("https://example.test/v1", "fixture-model", "apiKey", "settings-key")},
		{"a blank value counts as none",
			map[string]string{fileSettings: `{"model":"fixture-model","apiKey":" "}`},
			map[string]string{"ANTHROPIC_API_URL": "https://environment.example.test/v1", "ANTHROPIC_API_KEY": "environment-key"},
			claude("https://environment.example.test/v1", "fixture-model", "apiKey", "environment-key")},
		{"a token wins over a key",
			map[string]string{fileSettings: `{"apiKey":"key","env":{"ANTHROPIC_AUTH_TOKEN":"token"}}`}, nil,
			claude(official, "claude-sonnet-4-5", "bearer", "token")},
		{"environment only", nil, map[string]string{"ANTHROPIC_API_KEY": "environment-key"},
			claude(official, "claude-sonnet-4-5", "apiKey", "environment-key")},
		{"a cloud provider hides every key",
			map[string]string{fileSettings: `{"env":{"CLAUDE_CODE_USE_BEDROCK":"1","ANTHROPIC_API_KEY":"key"}}`}, nil, &withKey},
		{"a key helper without a key", map[string]string{fileSettings: `{"apiKeyHelper":"/print-key"}`}, nil, unsupported},
		{"a key helper beside a key",
			map[string]string{fileSettings: `{"apiKeyHelper":"/print-key"}`, fileCredentials: `{"apiKey":"credentials-key"}`}, nil,
			claude(official, "claude-sonnet-4-5", "apiKey", "credentials-key")},
		{"no key", map[string]string{fileSettings: "{}"}, nil, claude(official, "claude-sonnet-4-5", "bearer", "")},
		{"not configured", map[string]string{fileCredentials: " "}, map[string]string{"OPENAI_API_KEY": "other"}, nil},
		{"broken JSON", map[string]string{fileSettings: "{"}, nil, nil},
	})
}
