package settingswindow

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/ui"
)

// LanguageServerSource reads and writes the user's language-server configuration for the
// Language Servers page. Every call runs off the window thread.
type LanguageServerSource interface {
	// Load reads the documents and the scripts they name. With previous, servers whose
	// configuration changed on disk since then restart.
	Load(ctx context.Context, previous *LanguageServerFiles) (LanguageServerFiles, error)
	// Preview resolves the request's languages as if its texts were on disk.
	Preview(ctx context.Context, request LanguageServerPreviewRequest) (LanguageServerPreview, error)
	// Edit applies edits to the text of a language's file and formats it; no edits only format.
	Edit(ctx context.Context, text string, edits []core.ServerConfigurationEdit) (string, error)
	// Save writes drafts in order and restarts the servers they change. It returns the
	// documents it wrote, also when a later one failed.
	Save(ctx context.Context, files LanguageServerFiles, drafts []LanguageServerDraft) ([]pluginservice.ServerDocument, error)
	// AskAgent opens a conversation with an agent about the server of a language.
	AskAgent(ctx context.Context, files LanguageServerFiles, row LanguageServerRow) error
}

// LanguageServerFiles is what the page read: each language's file in each scope and their scripts.
type LanguageServerFiles struct {
	// Workspace is the open project, empty without one.
	Workspace string
	// Trusted says whether the project's own documents may be read.
	Trusted bool
	// AgentReady says whether an enabled plugin runs agents.
	AgentReady bool
	Documents  []pluginservice.ServerDocument
	// Languages are the languages a file can exist for, in the order the page lists them.
	Languages        []LanguageServerLanguage
	ProjectLanguages map[string]bool
	// Optional languages are searchable, but only appear by default once configured or selected.
	Optional map[string]bool
}

// LanguageServerLanguage is a language the client knows. FileName is a name its files can have,
// which picks its icon.
type LanguageServerLanguage struct{ ID, Name, FileName string }

// ServerLanguages adds the common languages to those with a plugin or a configuration
// file and picks a representative file name for each icon.
func ServerLanguages(registry *syntax.Registry, names map[string]string) []LanguageServerLanguage {
	for _, id := range syntax.CommonLanguageIDs() {
		if _, present := names[id]; !present {
			names[id] = ""
		}
	}
	languages := make([]LanguageServerLanguage, 0, len(names))
	for id, name := range names {
		if name == "" {
			name = syntax.BundledLanguageName(id)
		}
		listed := LanguageServerLanguage{ID: id, Name: name}
		if language, ok := registry.Language(id); ok {
			switch {
			case len(language.Extensions) > 0:
				listed.FileName = "sample" + language.Extensions[0]
			case len(language.FileNames) > 0:
				listed.FileName = language.FileNames[0]
			}
		}
		languages = append(languages, listed)
	}
	slices.SortFunc(languages, func(a, b LanguageServerLanguage) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return languages
}

// LanguageServerDraft is an edited document and its new text.
type LanguageServerDraft struct {
	Document pluginservice.ServerDocument
	Text     string
}

// LanguageServerPreviewRequest is what Preview resolves.
type LanguageServerPreviewRequest struct {
	Files LanguageServerFiles
	// Layer is the scope the page shows, which LanguageServerRow.Fallback leaves out.
	Layer string
	// Texts are the files of the languages to resolve, by language and layer.
	Texts map[string]map[string]string
	// Scripts are scripts the texts name that the page has not read.
	Scripts []core.ServerScript
}

// LanguageServerPreview is the answer to a LanguageServerPreviewRequest.
type LanguageServerPreview struct {
	// Rows has one row for each language asked for.
	Rows    []LanguageServerRow
	Scripts []pluginservice.ServerDocument
}

// LanguageServerRow is one language: the server that runs and how it was chosen.
type LanguageServerRow struct {
	LanguageServerLanguage
	core.ServerConfiguration
	// Form omits layers stronger than the one being edited.
	Form core.ServerConfiguration
	// Fallback is the server the shown scope gets without a choice of its own, and
	// FallbackChosen whether a weaker scope chose it.
	Fallback       *core.ListedServer
	FallbackChosen bool
}

// serverDraft is what the page reads of a language's file. Core validates the document.
type serverDraft struct {
	Server  string                 `json:"server"`
	Servers map[string]serverEntry `json:"servers"`
}

// serverEntry is one server of a language's file by member, as written.
type serverEntry map[string]json.RawMessage

func parseServerDraft(text string) (draft serverDraft, ok bool) {
	if strings.TrimSpace(text) == "" {
		return draft, true
	}
	return draft, json.Unmarshal([]byte(text), &draft) == nil
}

// serverEntryMembers are an entry's members in the order the page writes them.
var serverEntryMembers = []string{"displayName", "command", "arguments", "environment", "initializationOptions", "workspaceConfiguration", "script"}

// encode is the entry as a JSON object, nil when it has no members.
func (e serverEntry) encode() (json.RawMessage, error) {
	var out bytes.Buffer
	for _, member := range serverEntryMembers {
		value, ok := e[member]
		if !ok {
			continue
		}
		if out.Len() == 0 {
			out.WriteByte('{')
		} else {
			out.WriteByte(',')
		}
		out.WriteString(strconv.Quote(member) + ":")
		if err := json.Compact(&out, value); err != nil {
			return nil, err
		}
	}
	if out.Len() == 0 {
		return nil, nil
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// member decodes one member, leaving the zero value for an absent or different one: Core
// reports what is wrong with the document.
func member[T any](e serverEntry, name string) (value T) {
	if raw, ok := e[name]; ok && json.Unmarshal(raw, &value) != nil {
		var zero T
		return zero
	}
	return value
}

// script is the script the entry of server names.
func (d serverDraft) script(server string) core.ServerScript {
	return member[core.ServerScript](d.Servers[server], "script")
}

// LanguageServerScripts are the paths of the scripts the text of a language's file names, sorted.
func LanguageServerScripts(text string) []string {
	draft, _ := parseServerDraft(text)
	return draft.scripts()
}

func (draft serverDraft) scripts() []string {
	var scripts []string
	for server := range draft.Servers {
		if path := draft.script(server).Path; path != "" {
			scripts = append(scripts, path)
		}
	}
	slices.Sort(scripts)
	return slices.Compact(scripts)
}

// serverFile names one file of the page: a language's, or a script, which languages can share.
type serverFile struct{ layer, language, script string }

// Both project scopes name the same scripts directory, so they share one editable buffer.
func scriptFile(layer, path string) serverFile {
	if layer == core.ServerLayerLocal {
		layer = core.ServerLayerProject
	}
	return serverFile{layer: layer, script: path}
}

func serverFileOf(document pluginservice.ServerDocument) serverFile {
	if document.Script != "" {
		return scriptFile(document.Layer, document.Script)
	}
	return serverFile{document.Layer, document.Language, document.Script}
}

// serverText is one document as the page edits it.
type serverText struct {
	field    ui.Field
	document pluginservice.ServerDocument
	// create says the page makes the file even when it stays empty: a new script.
	create     bool
	parsedText string
	parsed     serverDraft
	invalid    bool
	paths      []string
}

// Read each version once, including while the user is typing invalid JSON.
func (t *serverText) draft() (serverDraft, bool) {
	if value := t.field.Text(); value != t.parsedText {
		draft, ok := parseServerDraft(value)
		t.parsedText, t.parsed, t.invalid = value, draft, !ok
		t.paths = draft.scripts()
	}
	return t.parsed, !t.invalid
}

// set replaces the text and shows it from its start.
func (t *serverText) set(text string) {
	t.field.SetText(text)
	t.field.Select(0, 0)
}

func (t *serverText) dirty() bool {
	return t.field.Text() != t.document.Text || (t.create && !t.document.Exists())
}

// serverAdd is the row that adds a server of the user's own.
type serverAdd struct {
	open          bool
	name, program string
	problem       string
}

// serverFields are the form's fields of one server's entry in the shown file. Typing writes them
// into the file's text; the text changing another way reads them again.
type serverFields struct {
	layer, language, server string
	// text is the file's text the fields were read from or last written to.
	text string
	// pending says the fields hold typing the text does not have yet.
	pending bool
	// problem is why the fields cannot be written; the text keeps its last valid value.
	problem string
	// read are the fields' texts as the file's text has them. Only a field that differs is
	// written, so a value the field cannot show exactly stays as it is in the file.
	read [serverFieldCount]string

	values [serverFieldCount]ui.Field
}

// The form's fields.
const (
	serverProgram = iota
	serverArguments
	serverEnvironment
	serverOptions
	serverWorkspace
	serverScript
	serverInterpreter
	serverFieldCount
)

func (f *serverFields) texts() (texts [serverFieldCount]string) {
	for i := range f.values {
		texts[i] = f.values[i].Text()
	}
	return texts
}

// The page's tabs: the form, and the shown file.
const (
	serverTabForm = "form"
	serverTabFile = "file"
)

// languageServersState is the Language Servers page: the documents as read, the texts the user
// edits and the requests that are out. Only the window thread touches the fields; a request is
// an Effect whose key changes when it is made. The texts are the page's only drafts: a choice in
// a list and a form are edits of the language's text in the shown scope, so the editor always
// shows what Apply writes.
type languageServersState struct {
	source    LanguageServerSource
	downloads serverDownloads

	files            LanguageServerFiles
	texts            map[serverFile]*serverText
	loaded           bool
	providersChanged bool
	readFailed       error
	// layer is the shown scope, language the chosen language and script the shown file, empty for
	// the language's own.
	layer, language, script string
	// rows are the languages as resolved, by ID; stale are those a change outdated.
	rows   map[string]LanguageServerRow
	stale  map[string]bool
	viewed bool
	// tab is the open one: serverTabForm, or serverTabFile for the file script names.
	tab    string
	add    serverAdd
	fields serverFields
	// Reuse the three editable JSON views across languages and scopes.
	fileJSON, optionsJSON, workspaceJSON serverJSONView
	// query filters the language list, whose order is set when the files are read.
	query                      string
	order                      []string
	list                       ui.ListState
	configuredOnly             bool
	filtered                   []string
	filterQuery                string
	filterConfigured           bool
	scriptMenu                 bool
	launchClosed, scriptClosed bool
	optionsTab                 string
	dirty                      map[serverFile]*serverText
	submitted                  [serverFieldCount]string
	// failed is the last edit's, write's or conversation's error.
	failed error

	loadEffect   *ui.EffectState[LanguageServerFiles, int]
	loadKey      int
	loading      bool
	loadPrevious *LanguageServerFiles

	previewEffect  *ui.EffectState[LanguageServerPreview, *LanguageServerPreviewRequest]
	previewRequest *LanguageServerPreviewRequest

	editEffect *ui.EffectState[string, int]
	editKey    int
	editing    bool
	editFile   serverFile
	editText   string
	edits      []core.ServerConfigurationEdit
	// editFields says the edit writes the form's fields, which then are not read again.
	editFields bool

	saveEffect *ui.EffectState[languageServersSaved, int]
	saveKey    int
	saving     bool
	saveFiles  LanguageServerFiles
	saveDrafts []LanguageServerDraft

	askEffect *ui.EffectState[struct{}, int]
	askKey    int
	asking    bool
	askRow    LanguageServerRow
	askFiles  LanguageServerFiles
}

// languageServersSaved keeps what was written beside the failure that stopped the rest.
type languageServersSaved struct {
	written []pluginservice.ServerDocument
	err     error
}

func newLanguageServersState(source LanguageServerSource) *languageServersState {
	l := &languageServersState{source: source, layer: core.ServerLayerGlobal, tab: serverTabForm, texts: make(map[serverFile]*serverText), rows: make(map[string]LanguageServerRow), stale: make(map[string]bool), dirty: make(map[serverFile]*serverText)}
	if source == nil {
		return l
	}
	l.loadEffect = ui.NewEffect[LanguageServerFiles, int](func(ctx context.Context) (LanguageServerFiles, error) {
		return source.Load(ctx, l.loadPrevious)
	})
	l.previewEffect = ui.NewEffectKeyed(func(ctx context.Context, request *LanguageServerPreviewRequest) (LanguageServerPreview, error) {
		return source.Preview(ctx, *request)
	})
	l.editEffect = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
		return source.Edit(ctx, l.editText, l.edits)
	})
	l.saveEffect = ui.NewEffect[languageServersSaved, int](func(ctx context.Context) (languageServersSaved, error) {
		written, err := source.Save(ctx, l.saveFiles, l.saveDrafts)
		return languageServersSaved{written, err}, nil
	})
	l.askEffect = ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
		return struct{}{}, source.AskAgent(ctx, l.askFiles, l.askRow)
	})
	return l
}

func (l *languageServersState) available() bool { return l != nil && l.source != nil }

// busy reports a request that reads or changes the texts.
func (l *languageServersState) busy() bool { return l.loading || l.editing || l.saving }

func (l *languageServersState) ensureLoaded() {
	if !l.loaded && !l.loading && l.readFailed == nil {
		l.beginLoad(false)
	}
}

// beginLoad reads the documents; reload also restarts the servers whose files changed on disk.
func (l *languageServersState) beginLoad(reload bool) {
	l.loadPrevious = nil
	if reload && l.loaded {
		l.downloads.status = marketIdle
		l.downloads.upstream.status = marketIdle
		previous := l.current()
		l.loadPrevious = &previous
	}
	l.loadKey++
	l.loading, l.readFailed, l.failed = true, nil, nil
	l.previewRequest = nil
}

// current is the files with the documents as the page last read or wrote them.
func (l *languageServersState) current() LanguageServerFiles {
	files := l.files
	files.Documents = nil
	for _, text := range l.texts {
		files.Documents = append(files.Documents, text.document)
	}
	return files
}

// shown is the text the editor shows, nil while the page has none.
func (l *languageServersState) shown() *serverText {
	if l.script != "" {
		return l.texts[scriptFile(l.layer, l.script)]
	}
	return l.texts[serverFile{layer: l.layer, language: l.language}]
}

// target is the key of the server the form edits: the shown scope's choice, or what it gets
// without one.
func (l *languageServersState) target() string {
	if draft, ok := l.draft(l.language); ok && draft.Server != "" {
		return draft.Server
	}
	if row := l.rows[l.language]; row.Fallback != nil {
		return row.Fallback.Key
	}
	return ""
}

// Preserve alphabetical order within project, configured and other languages.
func (l *languageServersState) arrange() {
	l.filtered = nil
	var groups [3][]string
	for _, each := range l.files.Languages {
		row := l.rows[each.ID]
		group := 2
		if l.files.ProjectLanguages[each.ID] {
			group = 0
		} else if len(row.Servers) > 0 || row.MissingChoice != "" || len(row.Problems) > 0 {
			group = 1
		}
		groups[group] = append(groups[group], each.ID)
	}
	l.order = slices.Concat(groups[:]...)
}

// Keep the list stable while editing. Only a new query or preview changes its contents.
func (l *languageServersState) filteredLanguages() []string {
	query := foldQuery(l.query)
	if query == "" && !l.configuredOnly && len(l.files.Optional) == 0 {
		return l.order
	}
	if l.filtered != nil && l.filterQuery == query && l.filterConfigured == l.configuredOnly {
		return l.filtered
	}
	l.filterQuery, l.filterConfigured = query, l.configuredOnly
	l.filtered = l.filtered[:0]
	for _, id := range l.order {
		row := l.rows[id]
		if l.configuredOnly && row.Server == nil {
			continue
		}
		if query == "" && l.files.Optional[id] && !l.files.ProjectLanguages[id] && id != l.language && len(row.Servers) == 0 && row.MissingChoice == "" && len(row.Problems) == 0 {
			continue
		}
		if query == "" || strings.Contains(strings.ToLower(row.Name), query) || slices.ContainsFunc(l.downloads.upstream.offers[id], func(offer marketplace.ServerOffer) bool {
			return strings.Contains(strings.ToLower(offer.Name), query) || strings.Contains(offer.ID, query)
		}) || strings.Contains(id, query) || slices.ContainsFunc(row.Servers, func(server core.ListedServer) bool {
			return strings.Contains(strings.ToLower(server.DisplayName), query) || strings.Contains(strings.ToLower(server.Key), query)
		}) {
			l.filtered = append(l.filtered, id)
		}
	}
	return l.filtered
}

func (l *languageServersState) track(text *serverText) {
	file := serverFileOf(text.document)
	if text.dirty() {
		l.dirty[file] = text
	} else {
		delete(l.dirty, file)
	}
}

func (l *languageServersState) locked() bool { return l.writing() || l.fields.problem != "" }

func (l *languageServersState) hasChanges() bool {
	return l.available() && (len(l.dirty) > 0 || l.locked())
}

// draft is language's file in the shown scope as the page reads it.
func (l *languageServersState) draft(language string) (serverDraft, bool) {
	text := l.texts[serverFile{layer: l.layer, language: language}]
	if text == nil {
		return serverDraft{}, false
	}
	return text.draft()
}

// scripts are the scripts the chosen language's file names, and any other with unwritten edits
// that no file of the scope names any more.
func (l *languageServersState) scripts() []string {
	var scripts []string
	if text := l.texts[serverFile{layer: l.layer, language: l.language}]; text != nil {
		text.draft()
		scripts = slices.Clone(text.paths)
	}
	for file := range l.dirty {
		if file.script != "" && file == scriptFile(l.layer, file.script) && !slices.Contains(scripts, file.script) && !l.named(file) {
			scripts = append(scripts, file.script)
		}
	}
	slices.Sort(scripts)
	return slices.DeleteFunc(scripts, func(path string) bool { return l.texts[scriptFile(l.layer, path)] == nil })
}

// named says whether a language's file of the scope names the script file.
func (l *languageServersState) named(script serverFile) bool {
	for file, text := range l.texts {
		if file.language == "" || scriptFile(file.layer, script.script) != script {
			continue
		}
		text.draft()
		if slices.Contains(text.paths, script.script) {
			return true
		}
	}
	return false
}

// drafts are the edited files, scripts first so a configuration never names a missing one.
func (l *languageServersState) drafts() []LanguageServerDraft {
	if !l.available() {
		return nil
	}
	var drafts []LanguageServerDraft
	for _, text := range l.dirty {
		if text.dirty() {
			drafts = append(drafts, LanguageServerDraft{Document: text.document, Text: text.field.Text()})
		}
	}
	slices.SortFunc(drafts, func(a, b LanguageServerDraft) int {
		if (a.Document.Script == "") != (b.Document.Script == "") {
			if a.Document.Script == "" {
				return 1
			}
			return -1
		}
		return cmp.Or(strings.Compare(a.Document.Layer, b.Document.Layer), strings.Compare(a.Document.Language, b.Document.Language),
			strings.Compare(a.Document.Script, b.Document.Script))
	})
	return drafts
}

// showLayer switches the scope.
func (l *languageServersState) showLayer(layer string) {
	if layer == l.layer || l.locked() {
		return
	}
	l.layer, l.script, l.add, l.failed = layer, "", serverAdd{}, nil
	l.previewAll()
}

// show opens a language, keeping the open tab.
func (l *languageServersState) show(language string) {
	if language == l.language || l.locked() {
		return
	}
	l.language, l.script, l.add = language, "", serverAdd{}
	l.filtered = nil
	l.downloads.open = false
}

// writing says typed fields are on their way into the text, which takes a moment.
func (l *languageServersState) writing() bool { return l.fields.pending || l.editing }

// previewAll resolves every language again.
func (l *languageServersState) previewAll() {
	for _, each := range l.files.Languages {
		l.stale[each.ID] = true
	}
	l.preview()
}

// preview resolves languages, and those an unfinished request still owes, after a text changed.
func (l *languageServersState) preview(languages ...string) {
	for _, language := range languages {
		l.stale[language] = true
	}
	request := &LanguageServerPreviewRequest{Files: l.files, Layer: l.layer, Texts: make(map[string]map[string]string)}
	for language := range l.stale {
		request.Texts[language] = make(map[string]string)
	}
	for language, texts := range request.Texts {
		for _, layer := range []string{core.ServerLayerGlobal, core.ServerLayerProject, core.ServerLayerLocal} {
			file := serverFile{layer: layer, language: language}
			text := l.texts[file]
			if text == nil {
				continue
			}
			value := text.field.Text()
			if value != "" || text.document.Exists() {
				texts[file.layer] = value
			}
			l.track(text)
			text.draft()
			for _, path := range text.paths {
				if l.texts[scriptFile(file.layer, path)] == nil {
					request.Scripts = append(request.Scripts, core.ServerScript{Layer: file.layer, Path: path})
				}
			}
		}
	}
	l.previewRequest = request
}

// edit asks Core to change language's file in the shown scope.
func (l *languageServersState) edit(language string, edits ...core.ServerConfigurationEdit) bool {
	file := serverFile{layer: l.layer, language: language}
	text := l.texts[file]
	if text == nil || l.busy() {
		return false
	}
	l.editFile, l.editText, l.edits, l.editFields = file, text.field.Text(), edits, false
	l.editKey++
	l.editing, l.failed = true, nil
	return true
}

// choose makes server the shown scope's choice for language, empty for none.
func (l *languageServersState) choose(language, server string) {
	l.edit(language, core.ServerConfigurationEdit{Kind: "select", Server: server})
}

// remove deletes the entry of a server of the user's own, and the choice of it.
func (l *languageServersState) remove(server string) {
	edits := []core.ServerConfigurationEdit{{Kind: "setServer", Server: server}}
	if draft, ok := l.draft(l.language); ok && draft.Server == server {
		edits = append(edits, core.ServerConfigurationEdit{Kind: "select"})
	}
	l.edit(l.language, edits...)
}

// submitServer adds a server of the user's own and chooses it.
func (l *languageServersState) submitServer(language i18n.Language) {
	name, program := strings.TrimSpace(l.add.name), strings.TrimSpace(l.add.program)
	draft, ok := l.draft(l.language)
	if !ok {
		return
	}
	_, taken := draft.Servers[name]
	taken = taken || slices.ContainsFunc(l.rows[l.language].Form.Servers, func(server core.ListedServer) bool { return server.Key == name })
	switch {
	case name == "" || strings.Contains(name, ":") || taken:
		l.add.problem = i18n.Shared(language, "desktop.languageServers.nameInvalid")
		return
	case program == "":
		l.add.problem = i18n.Shared(language, "desktop.languageServers.programMissing")
		return
	}
	value, err := json.Marshal(map[string]string{"command": program})
	if err != nil {
		l.add.problem = err.Error()
		return
	}
	l.edit(l.language, core.ServerConfigurationEdit{Kind: "setServer", Server: name, Value: value},
		core.ServerConfigurationEdit{Kind: "select", Server: name})
}

// syncFields reads the form's fields again after another server was shown or the text changed
// other than by them.
func (l *languageServersState) syncFields() {
	f := &l.fields
	text := l.texts[serverFile{layer: l.layer, language: l.language}]
	server := l.target()
	if text == nil || l.writing() {
		return
	}
	value := text.field.Text()
	same := f.layer == l.layer && f.language == l.language && f.server == server
	if same && f.text == value {
		return
	}
	draft, ok := parseServerDraft(value)
	if !ok {
		return
	}
	f.layer, f.language, f.server, f.text, f.problem = l.layer, l.language, server, value, ""
	entry := draft.Servers[server]
	script := draft.script(server)
	f.read = [serverFieldCount]string{
		serverProgram:     member[string](entry, "command"),
		serverArguments:   strings.Join(member[[]string](entry, "arguments"), "\n"),
		serverEnvironment: environmentLines(member[map[string]string](entry, "environment")),
		serverOptions:     indented(entry["initializationOptions"]),
		serverWorkspace:   indented(entry["workspaceConfiguration"]),
		serverScript:      script.Path,
		serverInterpreter: strings.Join(script.Command, " "),
	}
	for i, text := range f.read {
		if f.values[i].Text() != text {
			f.values[i].SetText(text)
			if i == serverOptions || i == serverWorkspace {
				f.values[i].Select(0, 0)
			}
		}
	}
}

func environmentLines(environment map[string]string) string {
	lines := make([]string, 0, len(environment))
	for _, name := range slices.Sorted(maps.Keys(environment)) {
		lines = append(lines, name+"="+environment[name])
	}
	return strings.Join(lines, "\n")
}

func indented(raw json.RawMessage) string {
	var out bytes.Buffer
	if len(raw) == 0 || json.Indent(&out, raw, "", "  ") != nil {
		return ""
	}
	return out.String()
}

// writeFields writes the fields into the text when typing waits and no other edit is out.
func (l *languageServersState) writeFields(language i18n.Language) {
	f := &l.fields
	if !f.pending || l.busy() {
		return
	}
	f.pending = false
	text := l.texts[serverFile{layer: f.layer, language: f.language}]
	if text == nil || f.server == "" || f.layer != l.layer {
		return
	}
	draft, ok := parseServerDraft(text.field.Text())
	if !ok {
		return
	}
	entry, problem := f.entry(language, draft.Servers[f.server])
	if f.problem = problem; problem != "" {
		return
	}
	value, err := entry.encode()
	if err != nil {
		f.problem = err.Error()
		return
	}
	if l.edit(f.language, core.ServerConfigurationEdit{Kind: "setServer", Server: f.server, Value: value}) {
		l.editFields = true
		l.submitted = f.texts()
	}
}

// entry is the file's entry with the fields' values, or why they cannot be written.
func (f *serverFields) entry(language i18n.Language, current serverEntry) (serverEntry, string) {
	entry := maps.Clone(current)
	if entry == nil {
		entry = make(serverEntry)
	}
	texts := f.texts()
	var failed error
	set := func(name string, present bool, value any) {
		if !present {
			delete(entry, name)
			return
		}
		raw, err := json.Marshal(value)
		failed = errors.Join(failed, err)
		entry[name] = raw
	}
	program := strings.TrimSpace(texts[serverProgram])
	if program == "" && f.read[serverProgram] != "" && !strings.Contains(f.server, ":") {
		return nil, i18n.Shared(language, "desktop.languageServers.programMissing")
	}
	if texts[serverProgram] != f.read[serverProgram] {
		set("command", program != "", program)
	}
	if texts[serverArguments] != f.read[serverArguments] {
		arguments := filledLines(texts[serverArguments])
		set("arguments", len(arguments) > 0, arguments)
	}
	if texts[serverEnvironment] != f.read[serverEnvironment] {
		environment := make(map[string]string)
		for _, line := range filledLines(texts[serverEnvironment]) {
			name, value, ok := strings.Cut(line, "=")
			if name = strings.TrimSpace(name); !ok || name == "" {
				return nil, i18n.SharedFormat(language, "desktop.languageServers.environmentInvalid", map[string]string{"line": line})
			}
			environment[name] = value
		}
		set("environment", len(environment) > 0, environment)
	}
	for _, each := range []struct {
		field       int
		name, label string
	}{
		{serverOptions, "initializationOptions", i18n.Shared(language, "desktop.languageServers.initializationOptions")},
		{serverWorkspace, "workspaceConfiguration", i18n.Shared(language, "desktop.languageServers.workspaceConfiguration")},
	} {
		text := strings.TrimSpace(texts[each.field])
		var object map[string]json.RawMessage
		switch {
		case texts[each.field] == f.read[each.field]:
		case text == "":
			delete(entry, each.name)
		case json.Unmarshal([]byte(text), &object) != nil || object == nil:
			return nil, i18n.SharedFormat(language, "desktop.languageServers.objectInvalid", map[string]string{"field": each.label, "example": `{"key": "value"}`})
		default:
			entry[each.name] = json.RawMessage(text)
		}
	}
	if texts[serverScript] != f.read[serverScript] || texts[serverInterpreter] != f.read[serverInterpreter] {
		script := core.ServerScript{Path: strings.TrimSpace(texts[serverScript])}
		// An absolute path may contain spaces; anything else is a command with its arguments.
		if interpreter := strings.TrimSpace(texts[serverInterpreter]); filepath.IsAbs(interpreter) {
			script.Command = []string{interpreter}
		} else {
			script.Command = strings.Fields(interpreter)
		}
		set("script", script.Path != "", script)
	}
	if failed != nil {
		return nil, failed.Error()
	}
	return entry, ""
}

func filledLines(text string) []string {
	var filled []string
	for line := range strings.Lines(text) {
		if line = strings.TrimRight(line, "\r\n"); strings.TrimSpace(line) != "" {
			filled = append(filled, line)
		}
	}
	return filled
}

// openScript shows the form's script, creating it when it does not exist.
func (l *languageServersState) openScript() {
	path := strings.TrimSpace(l.fields.values[serverScript].Text())
	if text := l.texts[scriptFile(l.layer, path)]; path != "" && text != nil {
		text.create = !text.document.Exists()
		l.track(text)
		l.tab, l.script = serverTabFile, path
	}
}

// beginSave writes every draft.
func (l *languageServersState) beginSave() bool {
	drafts := l.drafts()
	if len(drafts) == 0 || l.busy() || l.fields.pending {
		return false
	}
	l.saveFiles, l.saveDrafts = l.current(), drafts
	l.saveKey++
	l.saving, l.failed = true, nil
	return true
}

// ask opens a conversation about row.
func (l *languageServersState) ask(row LanguageServerRow) {
	if l.asking {
		return
	}
	l.askRow, l.askFiles = row, l.files
	l.askKey++
	l.asking, l.failed = true, nil
}

// take applies the finished requests.
func (l *languageServersState) take(language i18n.Language) {
	if !l.available() {
		return
	}
	if files, err, ok := l.loadEffect.Take(); ok {
		l.loading = false
		if err != nil {
			l.readFailed = err
		} else {
			l.files, l.loaded = files, true
			clear(l.dirty)
			clear(l.rows)
			clear(l.stale)
			l.order = nil
			l.texts = make(map[serverFile]*serverText)
			for _, document := range files.Documents {
				l.keep(document)
			}
			if l.layer != core.ServerLayerGlobal && !(files.Trusted && files.Workspace != "") {
				l.layer = core.ServerLayerGlobal
			}
			if l.shown() == nil {
				l.script = ""
			}
			l.add, l.fields, l.viewed = serverAdd{}, serverFields{}, false
			l.previewAll()
		}
	}
	if text, err, ok := l.editEffect.Take(); ok {
		l.editing = false
		target := l.texts[l.editFile]
		switch {
		case err != nil && l.editFields:
			l.fields.problem = languageServersFailure(language, err)
		case err != nil:
			l.failed = err
		case target != nil:
			target.set(text)
			if l.editFields {
				l.fields.text, l.fields.read = text, l.submitted
			} else {
				l.add = serverAdd{}
			}
			l.preview(l.editFile.language)
		}
	}
	if view, err, ok := l.previewEffect.Take(); ok && !l.loading && l.previewRequest != nil {
		if err != nil && !l.viewed {
			l.readFailed = err
		} else if err != nil {
			l.failed = err
		} else {
			l.filtered = nil
			for _, row := range view.Rows {
				l.rows[row.ID] = row
			}
			clear(l.stale)
			if !l.viewed {
				l.viewed = true
				l.arrange()
			}
			if _, known := l.rows[l.language]; !known && len(l.order) > 0 {
				l.language = l.order[0]
			}
			for _, document := range view.Scripts {
				if l.texts[serverFileOf(document)] == nil {
					l.keep(document)
				}
			}
		}
	}
	if saved, _, ok := l.saveEffect.Take(); ok {
		l.saving = false
		l.failed = saved.err
		for _, document := range saved.written {
			if text := l.texts[serverFileOf(document)]; text != nil {
				text.document, text.create = document, false
				text.set(document.Text)
				l.track(text)
			}
		}
		l.previewAll()
	}
	if _, err, ok := l.askEffect.Take(); ok {
		l.asking = false
		if err != nil {
			l.failed = &agentConversationError{err}
		}
	}
	l.writeFields(language)
	if l.providersChanged && l.loaded && !l.busy() {
		l.providersChanged = false
		l.downloads.open = false
		if l.hasChanges() || l.add.open {
			l.previewAll()
		} else {
			l.beginLoad(false)
		}
	}
}

func (l *languageServersState) keep(document pluginservice.ServerDocument) {
	text := &serverText{document: document}
	text.set(document.Text)
	l.texts[serverFileOf(document)] = text
}

// declare keeps the requests that are out alive in every paint, so leaving the page does not
// cancel a write.
func (l *languageServersState) declare() {
	if !l.available() {
		return
	}
	if l.loadKey != 0 {
		ui.Effect(l.loadEffect, l.loadKey)
	}
	if l.editKey != 0 {
		ui.Effect(l.editEffect, l.editKey)
	}
	if l.previewRequest != nil {
		ui.Effect(l.previewEffect, l.previewRequest)
	}
	if l.saveKey != 0 {
		ui.Effect(l.saveEffect, l.saveKey)
	}
	if l.askKey != 0 {
		ui.Effect(l.askEffect, l.askKey)
	}
}

// agentConversationError is a conversation that could not be opened.
type agentConversationError struct{ err error }

func (e *agentConversationError) Error() string { return e.err.Error() }
func (e *agentConversationError) Unwrap() error { return e.err }

// languageServersError marks a failed write for the footer, whose other writes are toolchains'.
type languageServersError struct{ err error }

func (e *languageServersError) Error() string { return e.err.Error() }
func (e *languageServersError) Unwrap() error { return e.err }

// languageServersFailure is the page's words for err.
func languageServersFailure(language i18n.Language, err error) string {
	reason := err.Error()
	var function *pluginservice.FunctionError
	var rejection *core.MarketplaceRejection
	var refused *core.Error
	// Core says what is wrong with a document in the details of its refusal.
	var problem core.ServerConfigurationProblem
	switch {
	case errors.As(err, &refused) && json.Unmarshal([]byte(refused.Details), &problem) == nil && problem.Message != "":
		reason = serverProblemWords(language, problem)
	case errors.Is(err, configfile.ErrConflict):
		return i18n.Shared(language, "desktop.languageServers.conflict")
	case errors.As(err, &function):
		reason = function.Message
	case errors.As(err, &rejection):
		reason = rejection.Message
	}
	var conversation *agentConversationError
	if errors.As(err, &conversation) {
		return i18n.SharedFormat(language, "desktop.languageServers.askAgentFailed", map[string]string{"reason": reason})
	}
	return reason
}

func serverProblemWords(language i18n.Language, problem core.ServerConfigurationProblem) string {
	if problem.Line == 0 {
		return problem.Message
	}
	return i18n.SharedFormat(language, "desktop.languageServers.problem", map[string]string{"line": strconv.Itoa(problem.Line), "message": problem.Message})
}
