package library

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The instruction file of an agent is the user's. The library only has a block of its own in it,
// between these lines.
const (
	blockBegin  = "<!-- lithe:begin (written by Lithe from the agent library) -->"
	blockEnd    = "<!-- lithe:end -->"
	beginPrefix = "<!-- lithe:begin"
	endPrefix   = "<!-- lithe:end"

	maxInstructionsFile = 1 << 20

	reasonOtherInstructions = "agentLibrary.otherInstructions"
	reasonNoInstructions    = "agentLibrary.noInstructions"
	reasonInstructionsOff   = "agentLibrary.instructionsOff"
)

// block is the text the library has for an agent: the sets that are on for it and its own extra. A
// line of it cannot end the block early.
func block(library *agents.Library, agent string) string {
	var parts []string
	add := func(text string) {
		if text != "" {
			parts = append(parts, text)
		}
	}
	for _, set := range library.Instructions.Sets {
		if set.On && (len(set.Agents) == 0 || slices.Contains(set.Agents, agent)) {
			add(strings.TrimRightFunc(set.Text, unicode.IsSpace))
		}
	}
	add(strings.TrimSpace(library.Instructions.Agents[agent].Extra))
	if len(parts) == 0 {
		return ""
	}
	return strings.NewReplacer("\r\n", "\n", "<!-- lithe:", "<!-- lithe :").Replace(strings.Join(parts, "\n\n")) + "\n"
}

func isMarker(line, prefix string) bool {
	line = strings.TrimSpace(line)
	return strings.HasPrefix(line, prefix) && strings.HasSuffix(line, "-->")
}

// layout is an instruction file taken apart.
type layout struct {
	// before and after are what the user has before and after the first block.
	before, after string
	blocks        []string
	// strays says that there is a marker without its other one.
	strays bool
}

func layoutOf(text string) layout {
	var found layout
	lines := strings.SplitAfter(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if isMarker(line, beginPrefix) {
			end := slices.IndexFunc(lines[i+1:], func(line string) bool { return isMarker(line, endPrefix) })
			if end < 0 {
				found.strays = true
				continue
			}
			inner := strings.Join(lines[i+1:i+1+end], "")
			found.blocks = append(found.blocks, strings.ReplaceAll(inner, "\r\n", "\n"))
			i += 1 + end
		} else if isMarker(line, endPrefix) {
			found.strays = true
		} else if len(found.blocks) == 0 {
			found.before += line
		} else {
			found.after += line
		}
	}
	return found
}

func notSpace(r rune) bool { return !unicode.IsSpace(r) }

// trimEnd is text without the blank lines at its end, trimStart without those at its start.
func trimEnd(text string) string {
	last := strings.LastIndexFunc(text, notSpace)
	if last < 0 {
		return ""
	}
	if end := strings.IndexByte(text[last:], '\n'); end >= 0 {
		return text[:last+end+1]
	}
	return text
}

func trimStart(text string) string {
	first := strings.IndexFunc(text, notSpace)
	if first < 0 {
		return ""
	}
	return text[strings.LastIndexByte(text[:first], '\n')+1:]
}

// own is the text of the user around the block.
func (f *layout) own() string {
	var parts []string
	for _, part := range []string{f.before, f.after} {
		if part = trimEnd(trimStart(part)); part != "" {
			parts = append(parts, strings.TrimRight(strings.ReplaceAll(part, "\r\n", "\n"), "\n"))
		}
	}
	return strings.Join(parts, "\n\n")
}

// rewrite is the file with wanted as its only block, "" for none, and the user's text when keepOwn.
func rewrite(text, wanted string, keepOwn bool) string {
	held, newline := layoutOf(text), "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	if wanted != "" {
		wanted = blockBegin + "\n" + strings.TrimSuffix(wanted, "\n") + "\n" + blockEnd + "\n"
		wanted = strings.ReplaceAll(wanted, "\n", newline)
	}
	parts := []string{wanted}
	if keepOwn {
		parts = []string{trimEnd(held.before), wanted, trimStart(held.after)}
	}
	var next strings.Builder
	for _, part := range parts {
		if blank(part) {
			continue
		}
		if next.Len() > 0 {
			if !strings.HasSuffix(next.String(), "\n") {
				next.WriteString(newline)
			}
			next.WriteString(newline)
		}
		next.WriteString(part)
	}
	return next.String()
}

// assessed is how an instruction file is compared with the block the library has for it.
type assessed struct {
	state string
	// own is the user's text.
	own string
	// whole says that Lithe wrote the whole file, as it did before it had a block in it.
	whole bool
}

func assess(text *string, wanted, written string) assessed {
	if text == nil {
		return assessed{state: agents.InstructionsAbsent}
	}
	held := layoutOf(*text)
	wrote := func(text string) bool { return written != "" && written == digest([]byte(text)) }
	if len(held.blocks) == 0 && !held.strays && !blank(*text) && wrote(*text) {
		return assessed{state: agents.InstructionsStale, whole: true}
	}
	found := assessed{state: agents.InstructionsStale, own: held.own()}
	switch {
	case len(held.blocks) == 0 && wanted == "" && !held.strays:
		found.state = agents.InstructionsCurrent
	case len(held.blocks) == 0:
		found.state = agents.InstructionsNoBlock
	case len(held.blocks) == 1 && !held.strays && held.blocks[0] == wanted:
		found.state = agents.InstructionsCurrent
	case slices.ContainsFunc(held.blocks, func(block string) bool { return block != wanted && !wrote(block) }):
		found.state = agents.InstructionsEdited
	}
	return found
}

// readText reads an instruction file, nil when there is none.
func readText(path string) (*string, error) {
	data, err := readFile(path, maxInstructionsFile)
	if err != nil {
		return nil, readRefused(err)
	}
	if data == nil {
		return nil, nil
	}
	if !utf8.Valid(data) {
		return nil, unreadable()
	}
	text := string(data)
	return &text, nil
}

func instructionsFile(path, wanted, written string) *agents.AgentInstructionsFile {
	answer := &agents.AgentInstructionsFile{Path: path}
	text, err := readText(path)
	switch {
	case err != nil && refusalCode(err) == refusalCode(tooLarge()):
		answer.State = agents.InstructionsTooLarge
	case err != nil:
		answer.State = agents.InstructionsUnreadable
	default:
		found := assess(text, wanted, written)
		answer.State = found.state
		if found.own != "" {
			answer.OwnLines = uint64(strings.Count(found.own, "\n") + 1)
		}
	}
	return answer
}

func otherInstructions() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, reasonOtherInstructions, "Lithe's part of the instruction file holds text Lithe did not write.")
}

// writeInstructions brings the block of an agent up to date and says whether its file changed. Only
// replace goes over a block somebody else changed.
func (l *Library) writeInstructions(to *target, replace bool) (bool, error) {
	if to.instructions == "" {
		return false, noInstructions()
	}
	l.writing.Lock()
	defer l.writing.Unlock()
	library, _, err := to.at.load()
	if err != nil {
		return false, err
	}
	key := to.agent.Key
	if !library.Instructions.Agents[key].Enabled {
		return false, agents.Refuse(coreapi.CodeInvalidRequest, reasonInstructionsOff, "The library's instructions are off for this agent.")
	}
	real, err := realFile(to.instructions)
	if err != nil {
		return false, err
	}
	text, err := readText(real)
	if err != nil {
		return false, err
	}
	wanted := block(library, key)
	found := assess(text, wanted, to.at.loadState().Instructions[key])
	if found.state == agents.InstructionsCurrent {
		return false, nil
	}
	if found.state == agents.InstructionsEdited && !replace {
		return false, otherInstructions()
	}
	next := rewrite(deref(text), wanted, !found.whole)
	if next == deref(text) {
		return false, nil
	}
	if _, err := l.replaceInstructions(to, real, text, next); err != nil {
		return false, err
	}
	return true, to.at.recordInstructions(key, wanted)
}

func noInstructions() error {
	return agents.Refuse(coreapi.CodeNotSupported, reasonNoInstructions, "The agent keeps no instruction file.")
}

func (l *Library) replaceInstructions(to *target, real string, text *string, next string) (*taken, error) {
	if len(next) > maxInstructionsFile {
		return nil, tooLarge()
	}
	var original []byte
	if text != nil {
		original = []byte(*text)
	}
	return l.write(to.at, to.agent.Key, to.backupID(to.instructions, instructionsBackup), real, original, []byte(next))
}

// syncInstructions brings the block of every agent that follows the library up to date, without the
// one of key except.
func (l *Library) syncInstructions(at *place, library *agents.Library, except string) []agents.InstructionSync {
	synced := []agents.InstructionSync{}
	for _, agent := range l.configurable() {
		if agent.Key == except || !library.Instructions.Agents[agent.Key].Enabled {
			continue
		}
		wrote, err := false, error(nil)
		if agent.MayConfigure {
			wrote, err = l.writeInstructions(at.target(agent), false)
		} else {
			err = notGranted()
		}
		did := agents.InstructionSync{Agent: agent.Key, Result: agents.SyncUnchanged}
		if wrote {
			did.Result = agents.SyncWritten
		}
		if err != nil {
			did.Result, did.Reason = agents.SyncFailed, refusalCode(err)
			switch did.Reason {
			case reasonOtherInstructions, reasonNoInstructions, reasonInstructionsOff, refusalCode(notGranted()):
				did.Result = agents.SyncSkipped
			}
		}
		synced = append(synced, did)
	}
	return synced
}

// importInstructions moves the user's text in the file of an agent into a set of the library.
func (l *Library) importInstructions(to *target, change *agents.LibraryChange) (changed, error) {
	switch {
	case to.instructions == "":
		return changed{}, noInstructions()
	case !validID(change.ID):
		return changed{}, invalidChange("Importing instructions names a set by its ID.")
	case !validOptionalName(change.Name):
		return changed{}, invalidChange("The name of the new set is invalid.")
	}
	moved, library, err := l.moveInstructions(to, change)
	if err != nil || !moved.Changed {
		return moved, err
	}
	moved.Instructions = append([]agents.InstructionSync{{Agent: to.agent.Key, Result: agents.SyncWritten}},
		l.syncInstructions(to.at, library, to.agent.Key)...)
	return moved, nil
}

func (l *Library) moveInstructions(to *target, change *agents.LibraryChange) (moved changed, library *agents.Library, err error) {
	l.writing.Lock()
	defer l.writing.Unlock()
	key := to.agent.Key
	library, revision, err := to.at.load()
	if err != nil {
		return moved, nil, err
	}
	if revision != change.Revision {
		return moved, nil, revisionChanged()
	}
	moved.Revision = revision
	real, err := realFile(to.instructions)
	if err != nil {
		return moved, nil, err
	}
	text, err := readText(real)
	if err != nil {
		return moved, nil, err
	}
	found := assess(text, block(library, key), to.at.loadState().Instructions[key])
	if found.own == "" {
		return moved, library, nil
	}
	if found.state == agents.InstructionsEdited && !change.Replace {
		return moved, nil, otherInstructions()
	}
	if err := takeInstructions(&library.Instructions, key, change, found.own); err != nil {
		return moved, nil, err
	}
	if err := check(library); err != nil {
		return moved, nil, err
	}
	wanted := block(library, key)
	backup, err := l.replaceInstructions(to, real, text, rewrite(*text, wanted, false))
	if err != nil {
		return moved, nil, err
	}
	if moved.Revision, err = to.at.store(library); err != nil {
		// The text would be nowhere but in the backup.
		return moved, nil, errors.Join(err, backup.revert(real, []byte(*text)))
	}
	moved.Changed = true
	return moved, library, to.at.recordInstructions(key, wanted)
}

// takeInstructions puts text into a new set for the agent, or at the end of the set there is.
func takeInstructions(into *agents.LibraryInstructions, agent string, change *agents.LibraryChange, text string) error {
	at := slices.IndexFunc(into.Sets, func(set agents.InstructionSet) bool { return set.ID == change.ID })
	if change.Name != "" {
		if at >= 0 {
			return agents.Refuse(coreapi.CodeEntryExists, "agentLibrary.setExists", "The library already has an instruction set with this ID.")
		}
		into.Sets = append(into.Sets, agents.InstructionSet{ID: change.ID, Name: change.Name, Text: text, On: true, Agents: []string{agent}})
	} else {
		if at < 0 {
			return unknownItem()
		}
		set := &into.Sets[at]
		if !strings.Contains(set.Text, text) {
			set.Text = strings.TrimLeft(strings.TrimRightFunc(set.Text, unicode.IsSpace)+"\n\n"+text, "\n")
		}
		set.On = true
		if len(set.Agents) > 0 && !slices.Contains(set.Agents, agent) {
			set.Agents = append(set.Agents, agent)
		}
	}
	follows := into.Agents[agent]
	follows.Enabled = true
	into.Agents[agent] = follows
	return nil
}

// stopFollowing switches the library's instructions off for an agent and says whether they were on.
func (at *place) stopFollowing(agent string) (bool, error) {
	if err := at.recordInstructions(agent, ""); err != nil {
		return false, err
	}
	library, _, err := at.load()
	if err != nil {
		// Without a library that can be read the agent follows nothing.
		if refusalCode(err) == "agentLibrary.invalidLibraryFile" {
			err = nil
		}
		return false, err
	}
	follows := library.Instructions.Agents[agent]
	if !follows.Enabled {
		return false, nil
	}
	follows.Enabled = false
	library.Instructions.Agents[agent] = follows
	_, err = at.store(library)
	return err == nil, err
}
