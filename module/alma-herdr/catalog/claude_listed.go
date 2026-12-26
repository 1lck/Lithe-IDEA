package catalog

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Claude Code's own /model list. It has no command that prints it, but it
// answers it to the handshake its SDK opens a session with: the aliases
// with the version each runs, and the other versions the account is offered
// (X: @liukaybee, whose /model had Sonnet 5.6 while ours had "Sonnet").
// The handshake sends no prompt and leaves no session behind.

const (
	claudeListKey     = "claude initialize"
	claudeListRequest = `{"type":"control_request","request_id":"alma-models","request":{"subtype":"initialize"}}` + "\n"
	// Each ask starts Claude Code for a moment, and its list seldom changes.
	claudeListTTL = 30 * time.Minute
	// How long an answer waits for the first list; without it, it has the
	// aliases, as it always had.
	claudeListWait = 8 * time.Second
)

// claudeListArgs start Claude Code for the handshake alone. Its hooks and
// the scripts that fetch keys or sign in to a cloud are off: they are the
// user's, some open a browser or ask for a fingerprint, and the list doesn't
// need them. No MCP server starts.
var claudeListArgs = []string{
	"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
	"--no-session-persistence", "--strict-mcp-config",
	"--settings", "{" + claudeNoScripts + "}",
}

const claudeNoScripts = `"disableAllHooks":true,"apiKeyHelper":"","awsAuthRefresh":"","awsCredentialExport":"","gcpAuthRefresh":"","otelHeadersHelper":""`

// Told to do without traffic that is not essential, Claude Code answers with the
// limits it noted last. This one request is wanted, so that setting is replaced by
// the ones it stands for.
var claudeUsageArgs = append(slices.Clone(claudeListArgs[:len(claudeListArgs)-1]), "{"+claudeNoScripts+
	`,"env":{"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC":"","DISABLE_TELEMETRY":"1","DISABLE_ERROR_REPORTING":"1","DISABLE_AUTOUPDATER":"1","ENABLE_CLAUDEAI_MCP_SERVERS":"false"}}`)

const claudeUsageRequest = `{"type":"control_request","request_id":"alma-usage","request":{"subtype":"get_usage","skip_behaviors":true}}` + "\n"

// ClaudeUsage has Claude Code ask what is left of its login's limits, which it then
// notes in its .claude.json. It sends no prompt, and the login stays its own affair.
func ClaudeUsage() error {
	_, err := runCommand("claude", claudeUsageRequest, claudeUsageArgs...)
	return err
}

// claudeVersionRE finds the version in a Claude model's id, whatever the
// provider writes around it: claude-sonnet-5-6, claude-haiku-4-5@20251001,
// us.anthropic.claude-opus-4-6-v1:0.
var claudeVersionRE = regexp.MustCompile(`(?i)claude-([a-z]+)-(\d+)(?:-(\d{1,2})(?:\D|$))?`)

// claudeOwnIDRE is a model's id as Anthropic writes it; a gateway's
// ("kiro/claude-opus-5-6") is another model, whatever version is in it.
var claudeOwnIDRE = regexp.MustCompile(`(?i)^claude-[a-z]+-\d+(?:-\d{1,2})?(?:-\d{8})?(?:\[1m\])?$`)

// claudeVersionName is a Claude model's id as a name ("Sonnet 5.6"), "" for
// any other.
func claudeVersionName(id string) string {
	m := claudeVersionRE.FindStringSubmatch(id)
	if m == nil {
		return ""
	}
	name := strings.ToUpper(m[1][:1]) + strings.ToLower(m[1][1:]) + " " + m[2]
	if m[3] != "" {
		name += "." + m[3]
	}
	if strings.HasSuffix(strings.ToLower(id), "[1m]") {
		name += " (1M context)"
	}
	return name
}

// ClaudeListedModels reads the answer to the handshake: Claude Code's /model
// rows in its order, without "Default". An alias is named by the version it
// runs ("Sonnet 5.6"), or, pointed at another model, as claudeModels' are
// ("Sonnet · glm-4.6"). A row with a model's id keeps the id, also where it
// is only called "Sonnet": on Bedrock that row is Sonnet 5.5 while the alias
// runs 4.5.
func ClaudeListedModels(text string) []AgentModel {
	out := []AgentModel{}
	for line := range strings.Lines(text) {
		if !strings.Contains(line, `"control_response"`) {
			continue
		}
		var d struct {
			Type     string `json:"type"`
			Response struct {
				Response struct {
					Models []struct {
						Value         string `json:"value"`
						ResolvedModel string `json:"resolvedModel"`
						DisplayName   string `json:"displayName"`
						Disabled      bool   `json:"disabled"`
					} `json:"models"`
				} `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(line), &d) != nil || d.Type != "control_response" {
			continue
		}
		for _, m := range d.Response.Response.Models {
			id, name := strings.TrimSpace(m.Value), strings.TrimSpace(m.DisplayName)
			if id == "" || id == "default" || m.Disabled || strings.ContainsAny(id, " \t\r\n") {
				continue
			}
			runs := strings.TrimSpace(m.ResolvedModel)
			if runs == "" {
				runs = id
			}
			version := claudeVersionName(runs)
			if i := slices.IndexFunc(claudeModels, func(a AgentModel) bool { return a.ID == id }); i >= 0 {
				alias := claudeModels[i].Label
				family, _, _ := strings.Cut(alias, " ")
				switch {
				case strings.HasPrefix(version, family+" "):
					name = version
				case name == "" || name == alias:
					name = alias
				default:
					name = alias + " · " + name
				}
			} else if version != "" && (name == "" || slices.ContainsFunc(claudeModels, func(a AgentModel) bool { return a.Label == name })) {
				name = version
			}
			if name == id {
				name = ""
			}
			out = addClaudeModels(out, []AgentModel{{ID: id, Label: name}})
		}
	}
	return out
}

// claudeBuiltIns is Claude Code's list before the user's own settings: the
// one it gave (none: an old Claude Code, or none yet), then the aliases it
// takes and doesn't list.
func claudeBuiltIns(listed []AgentModel) []AgentModel {
	return addClaudeModels(slices.Clone(listed), claudeModels)
}

// claudeListed is Claude Code's list, kept claudeListTTL and refreshed
// behind the last one, as listedModels; loading while there is none yet. A
// Claude Code that can't answer isn't asked again for piModelsTTL.
func (c *Catalog) claudeListed(fast bool) ([]AgentModel, bool) {
	m := &c.models
	m.mu.Lock()
	c.loadModelsDiskCacheLocked()
	entry, now := m.cached[claudeListKey], c.clock()
	failed, hasFailed := m.failed[claudeListKey]
	if len(entry.models) > 0 && now.Sub(entry.at) < claudeListTTL || hasFailed && now.Sub(failed) < piModelsTTL {
		m.mu.Unlock()
		return entry.models, false
	}
	run := c.startModelsRefreshLocked(claudeListKey, ClaudeListedModels, "claude", claudeListArgs)
	m.mu.Unlock()
	if len(entry.models) > 0 {
		return entry.models, false
	}
	if fast {
		return nil, true
	}
	select {
	case <-run.done:
		return run.models, false
	case <-time.After(claudeListWait):
		return nil, true
	}
}
