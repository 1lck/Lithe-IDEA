package records

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

const (
	defaultExport = 1 << 20
	minExport     = 4 << 10
	maxExport     = 4 << 20
	// maxExportRead is how much of a session file an export reads. Most of it can be output of tools.
	maxExportRead = 64 << 20
	maxToolLine   = 200
	maxToolPlaces = 3
	maxUTCOffset  = 14 * 3600
)

// export is a session as Markdown: the prompts, the replies and a line for each tool.
func (r *Records) export(ctx context.Context, query agents.ExportQuery) (agents.Exported, error) {
	var none agents.Exported
	limit := query.MaxBytes
	if limit == 0 {
		limit = defaultExport
	}
	if limit < minExport || limit > maxExport || max(query.UTCOffsetSeconds, -query.UTCOffsetSeconds) > maxUTCOffset ||
		!slices.Contains([]string{"", "start", "end"}, query.Keep) || !validLabels(query.Labels) {
		return none, agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.invalidExport",
			"Give every label, and ask for 4 KiB to 4 MiB of text at a UTC offset of at most 14 hours.")
	}
	at, err := r.at()
	if err != nil {
		return none, err
	}
	if _, err := r.readable(query.Agent); err != nil {
		return none, err
	}
	session, err := at.session(ctx, query.Agent, query.SessionID)
	if err != nil {
		return none, err
	}
	file, err := r.locate(query.Agent, session.Path)
	if err != nil {
		return none, err
	}
	titles, err := r.sessionTitles(ctx, at, []sessions.SessionEntry{session})
	if err != nil {
		return none, err
	}
	backward := query.Keep == "end"
	messages, all, ok, err := r.exportMessages(ctx, file, session, backward, limit)
	if err != nil {
		return none, err
	}
	if !ok {
		return agents.Exported{Changed: true}, nil
	}
	text := markdown{query.Labels, time.FixedZone("", query.UTCOffsetSeconds)}
	var blocks []string
	for _, message := range foldTools(messages) {
		if block := text.block(message); block != "" {
			blocks = append(blocks, block)
		}
	}
	return text.assemble(text.header(titles[0], file.known, session), blocks, backward, limit, !all), nil
}

func validLabels(labels agents.ExportLabels) bool {
	words := reflect.ValueOf(labels)
	for i := range words.NumField() {
		label := words.Field(i).String()
		if strings.TrimSpace(label) == "" || len(label) > maxLabel || strings.ContainsFunc(label, unicode.IsControl) {
			return false
		}
	}
	return true
}

// exportMessages reads messages from the start or the end of the session until there are enough for
// limit. all says that there are no more, and ok that the file is still the same.
func (r *Records) exportMessages(ctx context.Context, file located, session sessions.SessionEntry, backward bool, limit int) (messages []agents.RecordedMessage, all, ok bool, err error) {
	cursor, end := uint64(0), session.ReadBytes
	if backward {
		cursor, end = end, 0
	}
	var windows [][]agents.RecordedMessage
	size, read := 0, 0
	for cursor != end && size < limit && read < maxExportRead {
		start, content, ok, err := file.window(ctx, session.Generation, session.ReadBytes, cursor, backward)
		if err != nil || !ok {
			return nil, false, false, err
		}
		if len(content) == 0 {
			break
		}
		cursor, read = start, read+len(content)
		if !backward {
			cursor += uint64(len(content))
		}
		var window []agents.RecordedMessage
		for _, batch := range lineBatches(content) {
			found, err := r.messagesOf(ctx, file.known, file.from, file.path, batch, true)
			if err != nil {
				return nil, false, false, err
			}
			window = append(window, found...)
		}
		for _, message := range window {
			switch message.Role {
			case "user", "assistant":
				size += len(message.Text) + 48
			case "tool":
				size += maxToolLine / 2
			}
		}
		windows = append(windows, window)
	}
	if backward {
		slices.Reverse(windows)
	}
	return slices.Concat(windows...), cursor == end, true, nil
}

// foldTools leaves out thoughts and what a file repeats, and makes one message of a tool call and its
// result.
func foldTools(messages []agents.RecordedMessage) []agents.RecordedMessage {
	type key struct{ role, id string }
	var folded []agents.RecordedMessage
	seen := map[key]int{}
	for _, message := range messages {
		if message.Role == "thought" {
			continue
		}
		of := key{message.Role, message.ID}
		if message.ToolCallID != "" {
			of = key{"call", message.ToolCallID}
		}
		at, repeated := seen[of]
		if !repeated || of.id == "" {
			seen[of] = len(folded)
			folded = append(folded, message)
			continue
		}
		if call := &folded[at]; message.Role == "tool" {
			call.Status = or(message.Status, call.Status)
			call.Title = or(call.Title, message.Title)
			call.Command = or(call.Command, message.Command)
			call.ToolName = or(call.ToolName, message.ToolName)
			if call.Locations == nil {
				call.Locations = message.Locations
			}
			if call.AtMs == 0 {
				call.AtMs = message.AtMs
			}
		}
	}
	return folded
}

func or(first, second string) string {
	if first != "" {
		return first
	}
	return second
}

// markdown writes an export in the words of labels.
type markdown struct {
	labels agents.ExportLabels
	zone   *time.Location
}

func (m markdown) time(at int64) string {
	return time.UnixMilli(at).In(m.zone).Format("2006-01-02 15:04")
}

func (m markdown) header(title string, known *agent, session sessions.SessionEntry) string {
	var text strings.Builder
	fmt.Fprintf(&text, "# %s\n\n", oneLine(or(title, m.labels.Untitled)))
	line := func(label, value string) { fmt.Fprintf(&text, "- %s: %s\n", label, value) }
	line(m.labels.Agent, oneLine(known.DisplayName)+" ("+codeSpan(known.Key)+")")
	line(m.labels.Session, codeSpan(session.SessionID))
	if session.CWD != "" {
		line(m.labels.Directory, codeSpan(session.CWD))
	}
	if session.StartedAtMs != nil {
		line(m.labels.Started, m.time(*session.StartedAtMs))
	}
	if session.UpdatedAtMs != nil {
		line(m.labels.LastActive, m.time(*session.UpdatedAtMs))
	}
	line(m.labels.TimeZone, zoneName(m.zone))
	return text.String()
}

func zoneName(zone *time.Location) string {
	if _, offset := time.UnixMilli(0).In(zone).Zone(); offset == 0 {
		return "UTC"
	}
	return "UTC" + time.UnixMilli(0).In(zone).Format("-07:00")
}

// block is a message, or "" for one with nothing to show.
func (m markdown) block(message agents.RecordedMessage) string {
	at := ""
	if message.AtMs != 0 {
		at = " · " + m.time(message.AtMs)
	}
	who := m.labels.Assistant
	switch message.Role {
	case "tool":
		return "\n- " + m.labels.Tool + at + ": " + m.toolLine(message) + "\n"
	case "user":
		who = m.labels.User
	}
	if text := strings.TrimSpace(message.Text); text != "" {
		return "\n## " + who + at + "\n\n" + text + "\n"
	}
	return ""
}

// toolLine is what a tool was called for, without its output.
func (m markdown) toolLine(message agents.RecordedMessage) string {
	var parts []string
	if message.ToolName != "" {
		parts = append(parts, codeSpan(firstLine(message.ToolName)))
	}
	switch {
	case message.Command != "":
		parts = append(parts, codeSpan(firstLine(message.Command)))
	case message.Title != "" && message.Title != message.ToolName:
		parts = append(parts, firstLine(message.Title))
	case message.ToolName == "":
		parts = append(parts, firstLine(message.Text))
	}
	var places []string
	for _, place := range message.Locations[:min(len(message.Locations), maxToolPlaces)] {
		places = append(places, codeSpan(firstLine(place.Path)))
	}
	parts = append(parts, strings.Join(places, ", "))
	if message.Status == "failed" {
		parts = append(parts, "("+m.labels.Failed+")")
	}
	parts = slices.DeleteFunc(parts, func(part string) bool { return strings.TrimSpace(part) == "" })
	return or(strings.Join(parts, " "), "-")
}

// assemble puts as many blocks as fit after the header, from the start or the end. more says that the
// session has others than blocks.
func (m markdown) assemble(header string, blocks []string, backward bool, limit int, more bool) agents.Exported {
	omitted := "\n*" + m.labels.LaterOmitted + "*\n"
	if backward {
		omitted = "\n*" + m.labels.EarlierOmitted + "*\n"
		slices.Reverse(blocks)
	}
	header = fit(header, limit/2)
	room := limit - len(header) - len(omitted)
	var kept []string
	for _, block := range blocks {
		if len(block) > room {
			// A single message that is too long is cut, for the export not to be empty.
			if len(kept) == 0 {
				kept = append(kept, fit(block, room))
			}
			more = true
			break
		}
		room -= len(block)
		kept = append(kept, block)
	}
	if backward {
		slices.Reverse(kept)
	}
	text := strings.Join(kept, "")
	switch {
	case more && backward:
		text = omitted + text
	case more:
		text += omitted
	}
	return agents.Exported{Markdown: header + text, Messages: uint64(len(kept)), Truncated: more}
}

// fit cuts text to size bytes.
func fit(text string, size int) string {
	if len(text) <= size {
		return text
	}
	const end = " …\n"
	return clip(text, max(size-len(end), 0)) + end
}

func oneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }), " ")
}

// codeSpan is text between more backticks than it has in a row.
func codeSpan(text string) string {
	text = oneLine(text)
	fence := "`"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		text = " " + text + " "
	}
	return fence + text + fence
}

// firstLine is the first line of text, with "…" when there is more or it is too long.
func firstLine(text string) string {
	line, _, more := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSuffix(line, "\r")
	if !more && len(line) <= maxToolLine {
		return line
	}
	return clip(line, maxToolLine-len("…")) + "…"
}
