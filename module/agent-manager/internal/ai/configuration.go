package ai

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// The provider a CLI configuration names: which files hold it, which of its values win, and
// which credential belongs to it. provider.go reads the files.

// configurationFile is one file of a source and the key its text is kept under.
type configurationFile struct{ key, path string }

// Keys of the files of both sources.
const (
	fileConfig      = "config"
	fileAuth        = "auth"
	fileSettings    = "settings"
	fileCredentials = "credentials"
	fileRoot        = "root"
)

// configurationFiles are the files of source. CODEX_HOME and CLAUDE_CONFIG_DIR replace the
// directory; ~/.claude.json always stays in the home directory.
func configurationFiles(source, home string, environment map[string]string) []configurationFile {
	directory := func(variable, name string) string {
		if value := strings.TrimSpace(environment[variable]); value != "" {
			return value
		}
		return filepath.Join(home, name)
	}
	switch source {
	case "codex":
		directory := directory("CODEX_HOME", ".codex")
		return []configurationFile{
			{fileConfig, filepath.Join(directory, "config.toml")},
			{fileAuth, filepath.Join(directory, "auth.json")},
		}
	case "claude":
		directory := directory("CLAUDE_CONFIG_DIR", ".claude")
		return []configurationFile{
			{fileSettings, filepath.Join(directory, "settings.json")},
			{fileCredentials, filepath.Join(directory, ".credentials.json")},
			{fileRoot, filepath.Join(home, ".claude.json")},
		}
	}
	return nil
}

// parseConfiguration is the provider the files of source name. It reports false when there is
// none: nothing is configured, or a file cannot be parsed. A provider that is named but cannot
// be used has its Issue or MissingKey set.
func parseConfiguration(source string, files, environment map[string]string) (Provider, bool) {
	switch source {
	case "codex":
		return parseCodex(files[fileConfig], files[fileAuth], environment)
	case "claude":
		return parseClaude(files, environment)
	}
	return Provider{}, false
}

func parseCodex(config, auth string, environment map[string]string) (Provider, bool) {
	if strings.TrimSpace(config) == "" {
		return Provider{}, false
	}
	var document map[string]any
	if toml.Unmarshal([]byte(config), &document) != nil {
		return Provider{}, false
	}
	account, ok := jsonObject(auth)
	if !ok {
		return Provider{}, false
	}
	for _, key := range []string{"OPENAI_API_KEY", "api_key"} {
		// A ChatGPT login stores null here.
		if _, isText := account[key].(string); !isText && account[key] != nil {
			return Provider{}, false
		}
	}
	// A value of the selected profile wins over the top-level one.
	setting := func(key string) string {
		if value := at(document, "profiles", text(document["profile"]), key); value != nil {
			return text(value)
		}
		return text(document[key])
	}
	name := setting("model_provider")
	if name == "" {
		name = "openai"
	}
	settings, _ := at(document, "model_providers", name).(map[string]any)
	endpoint, model := text(settings["base_url"]), setting("model")
	if endpoint == "" && name == "openai" {
		endpoint = "https://api.openai.com/v1"
	}
	protocol := protocolResponses
	switch wire := settings["wire_api"]; wire {
	case nil, "responses":
	case "chat", "chat_completions":
		protocol = protocolChat
	default:
		return Provider{Source: "codex", Issue: issueInvalidConfig}, true
	}
	variable, declaresVariable := settings["env_key"].(string)
	variable = strings.TrimSpace(variable)
	if endpoint == "" || model == "" || (declaresVariable && variable == "") {
		return Provider{Source: "codex", Issue: issueInvalidConfig}, true
	}
	usesAccount, declared := settings["requires_openai_auth"].(bool)
	if !declared {
		usesAccount = name == "openai"
	}
	// A provider that says where its key is never falls back to the key of another account.
	key := ""
	if token, declaresToken := settings["experimental_bearer_token"].(string); declaresVariable {
		key = strings.TrimSpace(environment[variable])
	} else if declaresToken {
		key = strings.TrimSpace(token)
	} else if usesAccount {
		key = firstText(account["OPENAI_API_KEY"], account["api_key"], environment["OPENAI_API_KEY"])
	}
	return Provider{
		Source: "codex", Name: "Codex · " + name, Endpoint: endpoint, Model: model,
		Protocol: protocol, Authentication: "bearer", APIKey: key, MissingKey: key == "",
	}, true
}

func parseClaude(files, environment map[string]string) (Provider, bool) {
	configured := false
	for name := range environment {
		configured = configured || strings.HasPrefix(name, "ANTHROPIC_")
	}
	documents := map[string]map[string]any{}
	for _, file := range []string{fileSettings, fileCredentials, fileRoot} {
		document, ok := jsonObject(files[file])
		if !ok {
			return Provider{}, false
		}
		documents[file] = document
		configured = configured || strings.TrimSpace(files[file]) != ""
	}
	if !configured {
		return Provider{}, false
	}
	settings, root := documents[fileSettings], documents[fileRoot]
	// settings.env wins over the environment, as in Claude Code.
	env := func(key string) string { return firstText(at(settings, "env", key), environment[key]) }

	token := firstText(env("ANTHROPIC_AUTH_TOKEN"), settings["authToken"], root["authToken"])
	key := firstText(at(settings, "env", "ANTHROPIC_API_KEY"), settings["apiKey"], root["apiKey"],
		documents[fileCredentials]["apiKey"], environment["ANTHROPIC_API_KEY"])
	provider := Provider{Source: "claude", Name: "Claude", Protocol: protocolAnthropic, Authentication: "bearer", APIKey: token}
	if token == "" && key != "" {
		provider.Authentication, provider.APIKey = "apiKey", key
	}
	provider.MissingKey = provider.APIKey == ""
	// Claude Code prefers a cloud provider over any key, and asks its key helper only without
	// one. Neither can be used from here, so no key found counts then.
	cloud := slices.ContainsFunc([]string{"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"},
		func(name string) bool { value := env(name); return value != "" && value != "0" && value != "false" })
	if cloud || (provider.MissingKey && firstText(settings["apiKeyHelper"]) != "") {
		provider.Issue, provider.APIKey, provider.MissingKey = issueUnsupportedAuth, "", false
	}

	provider.Endpoint = firstText(env("ANTHROPIC_BASE_URL"), env("ANTHROPIC_API_URL"),
		settings["apiBaseUrl"], root["apiBaseUrl"], "https://api.anthropic.com/v1")
	provider.Model = firstText(env("ANTHROPIC_MODEL"), settings["model"], root["model"], "claude-sonnet-4-5")
	switch strings.ToLower(provider.Model) {
	case "sonnet", "opus", "haiku", "fable":
		alias := "ANTHROPIC_DEFAULT_" + strings.ToUpper(provider.Model) + "_MODEL"
		provider.Model = firstText(env(alias), env(alias+"_NAME"), provider.Model)
	}
	return provider, true
}

// firstText is the first value that is a text with more than spaces, trimmed.
func firstText(values ...any) string {
	for _, value := range values {
		if value := strings.TrimSpace(text(value)); value != "" {
			return value
		}
	}
	return ""
}

// jsonObject reads a JSON object; blank text is an empty one.
func jsonObject(value string) (map[string]any, bool) {
	if strings.TrimSpace(value) == "" {
		return nil, true
	}
	var document any
	if json.Unmarshal([]byte(value), &document) != nil {
		return nil, false
	}
	object, ok := document.(map[string]any)
	return object, ok
}
