package library

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	maxFullDescription = 8192
	maxBody            = 128 << 10
	maxField           = 512
	maxDocumentFile    = 1 << 20
	// maxReported is how many documents of a category a plugin may tell of, its own ones included.
	maxReported = 512

	reasonFileTaken  = "agentLibrary.fileTaken"
	reasonItemExists = "agentLibrary.itemExists"
)

// category is what the documents of one category have.
type category struct {
	// change is the name of a document in a change the plugin is asked for.
	change string
	// described and needsDescription say whether a document may and must have a description.
	described, needsDescription bool
	fields                      []string
}

var categories = map[string]category{
	agents.CategorySubagents: {"subagent", true, true, []string{agents.FieldModel, agents.FieldEffort, agents.FieldTools, agents.FieldSkills, agents.FieldMCPServers}},
	agents.CategoryCommands:  {"command", true, false, []string{agents.FieldArgumentHint, agents.FieldModel}},
	agents.CategoryRules:     {"rule", false, false, []string{agents.FieldPaths}},
}

// narrowing are the fields without which a document would do more than the user said.
var narrowing = []string{agents.FieldTools, agents.FieldPaths}

// agentDocument is a document in the directory of an agent, as its plugin reports it. The body and
// the fields are only there when the plugin was asked for them.
type agentDocument struct {
	Name        string                `json:"name"`
	Origin      string                `json:"origin"`
	File        string                `json:"file"`
	Description string                `json:"description"`
	Provider    string                `json:"provider"`
	Body        *string               `json:"body"`
	Fields      agents.DocumentFields `json:"fields"`
}

func validDocumentName(name string) bool {
	return validID(strings.ReplaceAll(name, "_", "-")) && strings.Trim(name, "-_") == name && portable(name)
}

// valuesOf are the fields a document has, a text being a list of one.
func valuesOf(fields *agents.DocumentFields) map[string][]string {
	values := map[string][]string{}
	for name, text := range map[string]string{agents.FieldModel: fields.Model, agents.FieldEffort: fields.Effort, agents.FieldArgumentHint: fields.ArgumentHint} {
		if text != "" {
			values[name] = []string{text}
		}
	}
	for name, list := range map[string][]string{agents.FieldTools: fields.Tools, agents.FieldSkills: fields.Skills, agents.FieldMCPServers: fields.MCPServers, agents.FieldPaths: fields.Paths} {
		if len(list) > 0 {
			values[name] = list
		}
	}
	return values
}

func brokenDocument(document *agents.LibraryDocument, of string) string {
	kind := categories[of]
	switch {
	case document.Description == "" && kind.needsDescription, document.Description != "" && (!kind.described || blank(document.Description) || !fits(document.Description, maxFullDescription)):
		return "description"
	case blank(document.Body) || !fitsBytes(document.Body, maxBody):
		return "body"
	}
	for name, values := range valuesOf(&document.Fields) {
		if !slices.Contains(kind.fields, name) || len(values) > maxSmallList || repeats(values) ||
			slices.ContainsFunc(values, func(line string) bool {
				return line == "" || strings.TrimSpace(line) != line || !fits(line, maxField) || hasControl(line)
			}) {
			return "fields"
		}
	}
	return ""
}

// check says whether a plugin may report the document from the listed files. With content it was
// asked for the bodies.
func (d *agentDocument) check(of string, listed []documentFile, content bool) bool {
	full := content && d.Origin == agents.OriginUser
	longest := maxDescription
	if content {
		longest = maxFullDescription
	}
	filed := d.Origin == agents.OriginAgent && d.File == "" || d.Origin == agents.OriginUser &&
		slices.ContainsFunc(listed, func(file documentFile) bool { return file.Category == of && file.File == d.File })
	return filed && validName(d.Name) && fits(d.Description, longest) && validOptionalName(d.Provider) &&
		full == (d.Body != nil) && fitsBytes(deref(d.Body), maxBody) && (full || len(valuesOf(&d.Fields)) == 0)
}

// writtenDocument is document with only the fields an agent keeps, or why the agent cannot have it.
func writtenDocument(document *agents.LibraryDocument, declared *adapter.Documents) (written agents.LibraryDocument, blocked string) {
	if declared == nil {
		return written, reasonNoTarget
	}
	for name := range valuesOf(&document.Fields) {
		if slices.Contains(narrowing, name) && !slices.Contains(declared.Fields, name) {
			return written, reasonField
		}
	}
	keep := func(name string) bool { return slices.Contains(declared.Fields, name) }
	written = agents.LibraryDocument{Name: document.Name, Description: document.Description, Body: document.Body}
	from, to := &document.Fields, &written.Fields
	for _, text := range []struct {
		name     string
		from, to *string
	}{{agents.FieldModel, &from.Model, &to.Model}, {agents.FieldEffort, &from.Effort, &to.Effort}, {agents.FieldArgumentHint, &from.ArgumentHint, &to.ArgumentHint}} {
		if keep(text.name) {
			*text.to = *text.from
		}
	}
	for _, list := range []struct {
		name     string
		from, to *[]string
	}{{agents.FieldTools, &from.Tools, &to.Tools}, {agents.FieldSkills, &from.Skills, &to.Skills}, {agents.FieldMCPServers, &from.MCPServers, &to.MCPServers}, {agents.FieldPaths, &from.Paths, &to.Paths}} {
		if keep(list.name) {
			*list.to = *list.from
		}
	}
	return written, ""
}

func documentRefused(reason string) error {
	if reason == reasonField {
		return agents.Refuse(coreapi.CodeNotSupported, reason, "The agent does not keep a field the item needs.")
	}
	return agents.Refuse(coreapi.CodeNotSupported, reason, "The agent keeps no editable file for this kind of item.")
}

// is says whether the copy, read with its body, is written for an agent that keeps the declared
// fields.
func (d *agentDocument) is(written *agents.LibraryDocument, declared *adapter.Documents) bool {
	mine, theirs := valuesOf(&d.Fields), valuesOf(&written.Fields)
	return d.Name == written.Name && strings.TrimSpace(d.Description) == strings.TrimSpace(written.Description) &&
		strings.TrimSpace(deref(d.Body)) == strings.TrimSpace(written.Body) &&
		!slices.ContainsFunc(declared.Fields, func(name string) bool {
			return !slices.Equal(slices.Sorted(slices.Values(mine[name])), slices.Sorted(slices.Values(theirs[name])))
		})
}

// documentRecord is what was last written of a document into an agent. The formats of the CLIs are
// only known to the plugins, so this is how a file is told to still hold the library's document.
type documentRecord struct {
	File string `json:"file"`
	// Written is the digest of the file, Document that of the document the plugin was given.
	Written  string `json:"written"`
	Document string `json:"document"`
}

func recordKey(of, name string) string { return of + "/" + name }

// documentDigest identifies what a plugin was given. Records on disk have it, so its form stays.
func documentDigest(written *agents.LibraryDocument) string {
	fields := map[string]any{}
	for name, values := range valuesOf(&written.Fields) {
		fields[name] = values
		if name == agents.FieldModel || name == agents.FieldEffort || name == agents.FieldArgumentHint {
			fields[name] = values[0]
		}
	}
	data, err := json.Marshal(struct {
		Name        string         `json:"name"`
		Description string         `json:"description,omitempty"`
		Body        string         `json:"body"`
		Fields      map[string]any `json:"fields,omitempty"`
	}{written.Name, written.Description, written.Body, fields}, json.Deterministic(true))
	if err != nil {
		return ""
	}
	return digest(data)
}

// documentFile is a file of a directory of documents as the plugin is told it.
type documentFile struct {
	Category string `json:"category"`
	File     string `json:"file"`
	Path     string `json:"path"`
}

// directory is the directory an agent has for one category.
type directory struct {
	category string
	path     string
	declared *adapter.Documents
	// digests are of the documents in it by the name of the file, "" for one that cannot be read. It is
	// nil for a directory that cannot be read.
	digests map[string]string
}

func (d *directory) fileOf(name string) string { return name + "." + d.declared.Extension }

func (d *directory) files() []documentFile {
	var files []documentFile
	for name := range d.digests {
		files = append(files, documentFile{d.category, name, filepath.Join(d.path, name)})
	}
	slices.SortFunc(files, func(a, b documentFile) int { return strings.Compare(a.File, b.File) })
	return files
}

// openDirectory lists a directory of documents. The first ones by name are taken of too many.
func openDirectory(of, path string, declared *adapter.Documents) (*directory, error) {
	opened := &directory{category: of, path: path, declared: declared}
	entries, err := os.ReadDir(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return opened, unreadable()
	}
	opened.digests = map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if len(opened.digests) == maxItems {
			break
		}
		if stem, ok := strings.CutSuffix(name, "."+declared.Extension); !ok || stem == "" || name[0] == '.' || len(name) > 255 || !fits(name, 255) || hasControl(name) {
			continue
		}
		file := filepath.Join(path, name)
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			continue
		}
		opened.digests[name] = fileDigest(file)
	}
	return opened, nil
}

func fileDigest(path string) string {
	data, err := readFile(path, maxDocumentFile)
	if err != nil || data == nil {
		return "" // it is like no other then
	}
	return digest(data)
}

// ownDocument is the first document of name in a file of the user, nil without one.
func (s *snapshot) ownDocument(of, name string) *agentDocument {
	for i := range s.documents(of) {
		if copy := &s.documents(of)[i]; copy.Name == name && copy.Origin == agents.OriginUser {
			return copy
		}
	}
	return nil
}

// isWritten says whether copy is still the document as it was written into the agent.
func (v *view) isWritten(copy *agentDocument, document *agents.LibraryDocument, in *directory) bool {
	written, blocked := writtenDocument(document, in.declared)
	record, ok := v.records[recordKey(in.category, document.Name)]
	return ok && blocked == "" && copy.Name == document.Name && copy.Origin == agents.OriginUser && record.File == copy.File &&
		record.Written == in.digests[copy.File] && record.Document == documentDigest(&written)
}

func (v *view) documentInLibrary(copy *agentDocument, documents []agents.LibraryDocument, in *directory) bool {
	return slices.ContainsFunc(documents, func(document agents.LibraryDocument) bool { return v.isWritten(copy, &document, in) })
}

// documentState is "" when the directory cannot be read.
func documentState(document *agents.LibraryDocument, of string, seen *view) (string, agents.ItemDetail) {
	in := seen.directories[of]
	if in != nil && in.digests == nil {
		return "", agents.ItemDetail{}
	}
	var declared *adapter.Documents
	var detail agents.ItemDetail
	if in != nil {
		declared = in.declared
		used := valuesOf(&document.Fields)
		for _, name := range categories[of].fields {
			if len(used[name]) > 0 && !slices.Contains(declared.Fields, name) {
				detail.UnsupportedFields = append(detail.UnsupportedFields, name)
			}
		}
	}
	on, held := false, false
	for i := range seen.snapshot.documents(of) {
		if copy := &seen.snapshot.documents(of)[i]; copy.Name == document.Name {
			held, on = true, on || in != nil && seen.isWritten(copy, document, in)
		}
	}
	_, blocked := writtenDocument(document, declared)
	if !held && blocked == "" && exists(filepath.Join(in.path, in.fileOf(document.Name))) {
		blocked = reasonFileTaken
	}
	var state string
	state, detail.Reason = itemState(on, held, true, blocked)
	return state, detail
}

// changeDocument puts a document of the library into an agent, takes it out or imports the agent's.
func (l *Library) changeDocument(to *target, change *agents.LibraryChange) (changed, error) {
	of, name := change.Category, change.Name
	if name == "" {
		return changed{}, invalidChange("A subagent, command or rule change names the item.")
	}
	in := to.directories()[of]
	if in == nil {
		return changed{}, documentRefused(reasonNoTarget)
	}
	if in.digests == nil {
		return changed{}, unreadable()
	}
	if change.Op != opImport && to.configuration.Edit == "" {
		return changed{}, notEditable()
	}
	now, err := l.readAgent(to, to.files, in.files(), false)
	if err != nil {
		return changed{}, err
	}
	switch change.Op {
	case opImport:
		return l.importDocument(to, in, now, name, change.Revision)
	case opPut:
		done, err := l.putDocument(to, in, now, name)
		return changed{Changed: done}, err
	}
	done, err := l.removeDocument(to, in, now, name)
	return changed{Changed: done}, err
}

// content is the user's document of name in file, read from path with its body. It is nil when the
// plugin finds none there.
func (l *Library) content(to *target, of, file, path, name string) (*agentDocument, error) {
	read, err := l.readAgent(to, to.files, []documentFile{{of, file, path}}, true)
	if err != nil {
		return nil, err
	}
	if copy := read.ownDocument(of, name); copy != nil && copy.File == file {
		return copy, nil
	}
	return nil, nil
}

func (l *Library) putDocument(to *target, in *directory, now *snapshot, name string) (bool, error) {
	of := in.category
	kept, _, err := to.at.load()
	if err != nil {
		return false, err
	}
	documents := kept.Documents(of)
	at := slices.IndexFunc(documents, func(document agents.LibraryDocument) bool { return document.Name == name })
	if at < 0 {
		return false, unknownItem()
	}
	written, blocked := writtenDocument(&documents[at], in.declared)
	if blocked != "" {
		return false, documentRefused(blocked)
	}
	// The agent's own document of the name is replaced where it is.
	file := in.fileOf(name)
	if own := now.ownDocument(of, name); own != nil {
		file = own.File
	} else if exists(filepath.Join(in.path, file)) {
		return false, agents.Refuse(coreapi.CodeEntryExists, reasonFileTaken, "The agent's file for this item holds something else.")
	}
	path := filepath.Join(in.path, file)
	real, err := realFile(path)
	if err != nil {
		return false, err
	}
	if _, err := readFile(real, maxDocumentFile); err != nil {
		return false, readRefused(err)
	}
	holds := func(path string) error {
		copy, err := l.content(to, of, file, path, name)
		if err == nil && (copy == nil || !copy.is(&written, in.declared)) {
			err = editNotApplied()
		}
		return err
	}
	done, err := l.edit(&edit{
		at: to.at, owner: to.agent.Key, path: path, id: to.backupID(path, of+":"+file),
		change: func(staging string, exists bool) (bool, error) {
			return l.callEdit(to, map[string]any{
				"agentID":  to.agent.AgentID,
				"document": map[string]any{"category": of, "file": file, "staging": staging, "exists": exists},
				"change":   map[string]any{"category": of, "op": opPut, categories[of].change: written},
			})
		},
		shows: holds,
	})
	if err != nil {
		return false, err
	}
	record := &documentRecord{File: file, Written: fileDigest(real), Document: documentDigest(&written)}
	if done != nil {
		record.Written = done.digest
	}
	l.writing.Lock()
	defer l.writing.Unlock()
	return done != nil, to.at.record(to.agent.Key, recordKey(of, name), record)
}

func (l *Library) removeDocument(to *target, in *directory, now *snapshot, name string) (bool, error) {
	var files []string
	for _, copy := range now.documents(in.category) {
		if copy.Name == name && copy.Origin == agents.OriginUser && !slices.Contains(files, copy.File) {
			files = append(files, copy.File)
		}
	}
	if len(files) == 0 {
		return false, notInAgent()
	}
	l.writing.Lock()
	defer l.writing.Unlock()
	for _, file := range files {
		path := filepath.Join(in.path, file)
		data, err := readFile(path, maxDocumentFile)
		if err != nil {
			return false, readRefused(err)
		}
		if data == nil || digest(data) != in.digests[file] {
			return false, fileChanged()
		}
		taken, err := l.backUp(to.at, to.agent.Key, to.backupID(path, in.category+":"+file), data, nil)
		if err != nil {
			return false, backupFailed()
		}
		// Of a link the link itself goes, not the file it leads to.
		if os.Remove(path) != nil {
			taken.undo()
			return false, writeFailed()
		}
	}
	return true, to.at.record(to.agent.Key, recordKey(in.category, name), nil)
}

func (l *Library) importDocument(to *target, in *directory, now *snapshot, name, revision string) (changed, error) {
	own := now.ownDocument(in.category, name)
	if own == nil {
		return changed{}, notInAgent()
	}
	path, err := realFile(filepath.Join(in.path, own.File))
	if err != nil {
		return changed{}, err
	}
	copy, err := l.content(to, in.category, own.File, path, name)
	if err != nil {
		return changed{}, err
	}
	if copy == nil {
		return changed{}, notInAgent()
	}
	document := agents.LibraryDocument{Name: copy.Name, Description: copy.Description, Body: deref(copy.Body), Fields: copy.Fields}
	return l.importItem(to.at, revision, func(library *agents.Library) error {
		documents := library.Documents(in.category)
		if slices.ContainsFunc(documents, func(kept agents.LibraryDocument) bool { return kept.Name == name }) {
			return itemExists()
		}
		if len(documents) >= maxItems {
			return libraryFull()
		}
		library.SetDocuments(in.category, append(slices.Clone(documents), document))
		return nil
	}, func() error {
		// The file is what a put would have written, as long as neither changes.
		written, blocked := writtenDocument(&document, in.declared)
		held := fileDigest(path)
		if blocked != "" || held == "" {
			return nil
		}
		return to.at.record(to.agent.Key, recordKey(in.category, name), &documentRecord{own.File, held, documentDigest(&written)})
	})
}
