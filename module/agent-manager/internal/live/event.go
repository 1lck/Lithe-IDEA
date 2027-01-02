package live

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The bounds of what a plugin reports.
const (
	maxReport          = 256
	maxLongText        = 1 << 20
	maxLabel           = 1 << 10
	maxOptions         = 8
	maxPending         = 16
	maxLocations       = 64
	maxPlan            = 256
	maxWindows         = 8
	maxSettings        = 16
	maxSettingValues   = 128
	maxQuestions       = 8
	maxQuestionOptions = 16
	maxQuestionText    = 16 << 10
	maxDescription     = 4 << 10
	maxItems           = 512
)

// reported is an event of a plugin.
type reported struct {
	agents.Event
	steering, questions bool
	question            *agents.QuestionRequest
}

// shapes are the fields of each event a plugin reports. A * marks one it must have, a # a name: short
// and, when it is there, not empty.
var shapes = map[string]string{
	"session":                 "*#agentSessionID #model #effort #agentVersion",
	"message":                 "*turn *role *#messageID *text delta",
	"toolCall":                "*turn *#toolCallID *status toolKind #title command locations diff output",
	"plan":                    "*turn *entries",
	"permissionRequested":     "*turn *#permission *title #toolCallID *options",
	"usage":                   "turn #model tokens contextUsed contextWindow costUsd",
	"rateLimits":              "*windows #plan",
	"turnEnded":               "*turn *reason message",
	"notice":                  "*level *text #code",
	"configOptions":           "*configOptions",
	"composerItems":           "*items",
	"interactionCapabilities": "steering questions",
	"questionRequested":       "*turn *#request *questions",
	"questionClosed":          "*turn *#request",
	"questionAnswered":        "*turn *#request *accepted",
	"inputResolved":           "*turn *#input *accepted code message",
}

// The words the events use, by what they are for.
var (
	roles           = []string{"assistant", "thought"}
	toolKinds       = []string{"", "read", "edit", "delete", "move", "search", "execute", "think", "fetch", "other"}
	planStatuses    = []string{"pending", "inProgress", "completed"}
	toolStatuses    = append([]string{"failed"}, planStatuses...)
	permissionKinds = []string{"allowOnce", "allowAlways", "rejectOnce", "rejectAlways"}
	turnEnds        = []string{"completed", "cancelled", "maxTokens", "maxTurns", "refused", "failed"}
	noticeLevels    = []string{"info", "warning", "error"}
	settingKinds    = []string{"", "model", "thoughtLevel", "mode"}
	settingAccess   = []string{"", agents.AccessAsk, agents.AccessEdit, agents.AccessPlan, agents.AccessAuto, agents.AccessFull, agents.AccessDeny}
	resolutionCodes = []string{"", "plugin_error", "internal_error", "panic", "cancelled"}
)

var strict = json.RejectUnknownMembers(true)

// problem is why an event is refused; its message continues "Event 3 of the report".
func problem(code, message string) *adapter.Failure {
	return &adapter.Failure{Code: code, Message: message}
}

func malformed(message string) *adapter.Failure { return problem(adapter.HostInvalid, message) }

func decodeEvent(data jsontext.Value) (reported, *adapter.Failure) {
	var event reported
	wrong := malformed("is malformed")
	var fields map[string]jsontext.Value
	if json.Unmarshal(data, &fields) != nil || json.Unmarshal(fields["kind"], &event.Kind) != nil {
		return event, wrong
	}
	shape, ok := shapes[event.Kind]
	if !ok {
		return event, wrong
	}
	delete(fields, "kind")
	known := 0
	for name := range strings.FieldsSeq(shape) {
		name, required := strings.CutPrefix(name, "*")
		name, label := strings.CutPrefix(name, "#")
		value, ok := fields[name]
		if ok {
			known++
		}
		if ok = ok && value.Kind() != 'n'; !ok {
			if required {
				return event, wrong
			}
			continue
		}
		if label {
			var text string
			if json.Unmarshal(value, &text) != nil {
				return event, wrong
			}
			if !validLabel(text) {
				return event, malformed("has an empty or overlong " + name)
			}
		}
	}
	if known != len(fields) {
		return event, wrong
	}
	switch event.Kind {
	case "interactionCapabilities":
		var can struct {
			Kind      string `json:"kind"`
			Steering  bool   `json:"steering"`
			Questions bool   `json:"questions"`
		}
		if json.Unmarshal(data, &can, strict) != nil {
			return event, wrong
		}
		event.steering, event.questions = can.Steering, can.Questions
		return event, nil
	case "questionRequested":
		var asked struct {
			Kind string `json:"kind"`
			agents.QuestionRequest
		}
		if json.Unmarshal(data, &asked, strict) != nil {
			return event, wrong
		}
		event.Turn, event.question = asked.Turn, &asked.QuestionRequest
	default:
		if json.Unmarshal(data, &event.Event, strict) != nil {
			return event, wrong
		}
	}
	return event, event.check()
}

func validLabel(text string) bool { return text != "" && len(text) <= maxLabel }

// validExtra is for a label that may be missing.
func validExtra(text string) bool { return len(text) <= maxLabel }

// unique says whether the name of every item is a label that no other has.
func unique[T any](items []T, name func(T) string) bool {
	seen := map[string]bool{}
	for _, item := range items {
		text := name(item)
		if !validLabel(text) || seen[text] {
			return false
		}
		seen[text] = true
	}
	return true
}

// check checks what the shape of the event does not say.
func (e *reported) check() *adapter.Failure {
	long := func(texts ...string) bool {
		return slices.ContainsFunc(texts, func(text string) bool { return len(text) > maxLongText })
	}
	if long(e.Text, e.Command, e.Output, e.Message, e.Title) {
		return malformed("has a text longer than 1 MiB")
	}
	unknown := malformed("has an unknown word")
	switch e.Kind {
	case "message":
		if !slices.Contains(roles, e.Role) {
			return unknown
		}
	case "toolCall":
		if !slices.Contains(toolStatuses, e.Status) || !slices.Contains(toolKinds, e.ToolKind) {
			return unknown
		}
		if len(e.Locations) > maxLocations {
			return malformed("has too many locations")
		}
		for _, location := range e.Locations {
			if long(location.Path) {
				return malformed("has a location path longer than 1 MiB")
			}
		}
		if e.Diff != nil && (long(e.Diff.Path, e.Diff.NewText) || e.Diff.OldText != nil && long(*e.Diff.OldText)) {
			return malformed("has a diff longer than 1 MiB")
		}
	case "plan":
		if len(e.Entries) > maxPlan {
			return malformed("has too many plan entries")
		}
		for _, entry := range e.Entries {
			if long(entry.Content) {
				return malformed("has a plan entry longer than 1 MiB")
			}
			if !slices.Contains(planStatuses, entry.Status) {
				return unknown
			}
		}
	case "permissionRequested":
		if len(e.Options) == 0 || len(e.Options) > maxOptions {
			return malformed("needs one to eight options")
		}
		if !unique(e.Options, func(option agents.PermissionOption) string { return option.ID }) {
			return malformed("has an invalid or repeated option ID")
		}
		for _, option := range e.Options {
			if !validLabel(option.Label) {
				return malformed("has an empty or overlong option label")
			}
			if !slices.Contains(permissionKinds, option.OptionKind) {
				return unknown
			}
		}
	case "usage":
		if e.CostUSD != nil && *e.CostUSD < 0 {
			return malformed("has an invalid cost")
		}
	case "rateLimits":
		if len(e.Windows) == 0 || len(e.Windows) > maxWindows {
			return malformed("needs one to eight rate-limit windows")
		}
		for _, window := range e.Windows {
			if !validLabel(window.ID) || !validExtra(window.Label) || window.Alert != nil {
				return malformed("has an invalid rate-limit window")
			}
			if window.UsedPercent < 0 || window.UsedPercent > 100 {
				return malformed("has a used percentage outside 0 to 100")
			}
		}
	case "turnEnded":
		if !slices.Contains(turnEnds, e.Reason) {
			return unknown
		}
	case "notice":
		if !slices.Contains(noticeLevels, e.Level) {
			return unknown
		}
	case "configOptions":
		return checkSettings(e.ConfigOptions)
	case "composerItems":
		return checkItems(e.Items)
	case "questionRequested":
		return checkQuestions(e.question.Questions)
	case "inputResolved":
		if !slices.Contains(resolutionCodes, e.Code) {
			return malformed("has an invalid SDK input failure category")
		}
	}
	return nil
}

func checkSettings(settings []agents.ConfigOption) *adapter.Failure {
	if len(settings) > maxSettings {
		return malformed("has more than 16 settings")
	}
	if !unique(settings, func(setting agents.ConfigOption) string { return setting.ID }) {
		return malformed("has an invalid or repeated setting ID")
	}
	for _, setting := range settings {
		if !validLabel(setting.Name) || !validExtra(setting.Description) || !slices.Contains(settingKinds, setting.Category) {
			return malformed("has a setting with an invalid name, description or category")
		}
		if len(setting.Options) == 0 || len(setting.Options) > maxSettingValues {
			return malformed("has a setting without 1 to 128 values")
		}
		if !unique(setting.Options, func(value agents.ConfigValue) string { return value.Value }) {
			return malformed("has an invalid or repeated setting value")
		}
		for _, value := range setting.Options {
			if !validLabel(value.Name) || !validExtra(value.Description) {
				return malformed("has a setting value with an empty or overlong label")
			}
			if !slices.Contains(settingAccess, value.Access) {
				return malformed("has a setting value with an unknown access")
			}
		}
		if setting.Current() < 0 {
			return malformed("has a setting whose current value is not one of its values")
		}
	}
	return nil
}

func checkItems(items []agents.ComposerItem) *adapter.Failure {
	if len(items) > maxItems {
		return problem(adapter.HostLimit, "exceeds 512 composer items")
	}
	seen := map[[2]string]bool{}
	for _, item := range items {
		identity := [2]string{item.Kind, item.ID}
		if !item.Valid() || seen[identity] {
			return malformed("has an invalid or repeated composer item")
		}
		seen[identity] = true
	}
	return nil
}

func checkQuestions(questions []agents.Question) *adapter.Failure {
	if len(questions) == 0 || len(questions) > maxQuestions {
		return malformed("needs one to eight questions")
	}
	if !unique(questions, func(question agents.Question) string { return question.ID }) {
		return malformed("has an invalid or repeated question")
	}
	for _, question := range questions {
		if !validLabel(question.Title) || len(question.Text) > maxQuestionText || len(question.Options) > maxQuestionOptions ||
			len(question.Options) == 0 && !question.AllowText {
			return malformed("has an invalid or repeated question")
		}
		if !unique(question.Options, func(option agents.QuestionOption) string { return option.ID }) {
			return malformed("has an invalid or repeated question option")
		}
		for _, option := range question.Options {
			if !validLabel(option.Label) || len(option.Description) > maxDescription {
				return malformed("has an invalid or repeated question option")
			}
		}
	}
	return nil
}
