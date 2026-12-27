package library

import (
	"cmp"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// portableEvents are the events every CLI may have, with the matchers that narrow them. Their names
// have a "-", which no name of a CLI has.
var portableEvents = []agents.PortableHookEvent{
	{Event: "turn-end", Matchers: []string{}},
	{Event: "after-tool", Matchers: []string{"shell", "edit"}},
	{Event: "before-tool", Matchers: []string{"shell", "edit"}},
	{Event: "prompt-submit", Matchers: []string{}},
	{Event: "session-start", Matchers: []string{"startup", "resume", "clear", "compact", "fork"}},
}

const (
	reasonHooksUndeclared = "agentLibrary.hooksNotDeclared"
	reasonEvent           = "agentLibrary.unsupportedEvent"
	reasonMatcher         = "agentLibrary.unsupportedMatcher"
)

func portableEvent(event string) *agents.PortableHookEvent {
	at := slices.IndexFunc(portableEvents, func(known agents.PortableHookEvent) bool { return known.Event == event })
	if at < 0 {
		return nil
	}
	return &portableEvents[at]
}

func validCLIEvent(event string) bool { return event != "" && len(event) <= 64 && only(event, "_") }

func validHookBody(matcher, command string, timeout uint32) bool {
	return fitsBytes(matcher, maxText) && !blank(command) && fitsBytes(command, maxText) && timeout <= maxTimeout
}

func brokenHook(hook *agents.LibraryHook) string {
	known := portableEvent(hook.Event)
	switch {
	case !validID(hook.ID):
		return "id"
	case !validOptionalName(hook.Name):
		return "name"
	case !fits(hook.Description, maxDescription):
		return "description"
	case known == nil && !validCLIEvent(hook.Event):
		return "event"
	case known != nil && hook.Matcher != "" && !slices.Contains(known.Matchers, hook.Matcher):
		return "matcher"
	case !validHookBody(hook.Matcher, hook.Command, hook.TimeoutSeconds):
		return "command"
	}
	return ""
}

// writtenHook is hook in the words of the CLI of an agent, or why the agent cannot have it. Without
// the matcher it would run where the user said not to.
func writtenHook(hook *agents.LibraryHook, declared *agents.HookSupport) (written agents.HookSpec, blocked string) {
	written = agents.HookSpec{Event: hook.Event, Matcher: hook.Matcher, Command: hook.Command, TimeoutSeconds: hook.TimeoutSeconds}
	if portableEvent(hook.Event) == nil {
		return written, ""
	}
	if declared == nil {
		return written, reasonHooksUndeclared
	}
	event, ok := declared.Events[hook.Event]
	if !ok {
		return written, reasonEvent
	}
	written.Event = event.Event
	if hook.Matcher != "" {
		if written.Matcher, ok = event.Matchers[hook.Matcher]; !ok {
			return written, reasonMatcher
		}
	}
	return written, ""
}

func hookRefused(reason string) error {
	message := "The agent does not run hooks for this event."
	switch reason {
	case reasonHooksUndeclared:
		message = "The agent plugin declares no portable hook events."
	case reasonMatcher:
		message = "The agent cannot narrow this event to these tools or starts."
	}
	return agents.Refuse(coreapi.CodeNotSupported, reason, message)
}

// portableHook is what an agent's hook is in the library's words, nil when it has none.
func portableHook(hook *agents.AgentHook, declared *agents.HookSupport) *agents.PortableHook {
	if declared == nil {
		return nil
	}
	for _, known := range portableEvents {
		event, ok := declared.Events[known.Event]
		if !ok || event.Event != hook.Event {
			continue
		}
		if hook.Matcher == "" {
			return &agents.PortableHook{Event: known.Event}
		}
		for _, matcher := range known.Matchers {
			if name, ok := event.Matchers[matcher]; ok && name == hook.Matcher {
				return &agents.PortableHook{Event: known.Event, Matcher: matcher}
			}
		}
		return nil
	}
	return nil
}

// sameHook says whether both run the same command for the same event. The time they may take is not
// what tells them apart.
func sameHook(hook *agents.AgentHook, spec *agents.HookSpec) bool {
	return hook.Event == spec.Event && hook.Matcher == spec.Matcher && hook.Command == spec.Command
}

func hookInLibrary(hook *agents.AgentHook, hooks []agents.LibraryHook, declared *agents.HookSupport) bool {
	return slices.ContainsFunc(hooks, func(kept agents.LibraryHook) bool {
		written, blocked := writtenHook(&kept, declared)
		return blocked == "" && sameHook(hook, &written)
	})
}

// supportsEvent says whether the CLI runs hooks for an event it names itself.
func (s *snapshot) supportsEvent(event string) bool {
	return len(s.HookEvents) == 0 || slices.Contains(s.HookEvents, event)
}

func hookState(hook *agents.LibraryHook, seen *view) (string, agents.ItemDetail) {
	written, blocked := writtenHook(hook, seen.hooks)
	on := blocked == "" && slices.ContainsFunc(seen.snapshot.Hooks, func(held agents.AgentHook) bool { return sameHook(&held, &written) })
	if blocked == "" && !seen.snapshot.supportsEvent(written.Event) {
		blocked = reasonEvent
	}
	state, reason := itemState(on, false, seen.snapshot.Targets.Hooks != "", blocked)
	return state, agents.ItemDetail{Reason: reason}
}

// hookTerms are the event and the matcher an agent's hook is found and imported by.
func hookTerms(hook *agents.AgentHook, declared *agents.HookSupport) agents.PortableHook {
	return *cmp.Or(portableHook(hook, declared), &agents.PortableHook{Event: hook.Event, Matcher: hook.Matcher})
}
