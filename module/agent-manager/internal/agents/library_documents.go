package agents

// The document categories of the library: subagents, slash commands and rules, each a document the
// user keeps once and that goes into an agent as one file in its CLI's own format, in the directory
// the agent's plugin declares for the category. Core reads no CLI's format: the plugin's read says
// what each file holds, and its edit writes one document.
const (
	CategorySubagents = "subagents"
	CategoryCommands  = "commands"
	CategoryRules     = "rules"
)

// DocumentCategories are the document categories in the contract's order.
var DocumentCategories = [...]string{CategorySubagents, CategoryCommands, CategoryRules}

// The fields of a document beyond its name, description and body, as a plugin's declaration and
// Core's unsupportedFields name them: a subagent may have Model, Effort, Tools, Skills and
// MCPServers; a command ArgumentHint and Model; a rule Paths.
const (
	FieldModel        = "model"
	FieldEffort       = "effort"
	FieldTools        = "tools"
	FieldSkills       = "skills"
	FieldMCPServers   = "mcpServers"
	FieldArgumentHint = "argumentHint"
	FieldPaths        = "paths"
)

// LibraryDocument is a subagent, slash command or rule of the library. Name is 1 to 64 bytes of
// lowercase ASCII letters, digits, "-" and "_", starting and ending with a letter or digit, and
// names the document's file in an agent. Description is required of a subagent, which a CLI picks
// by it, optional for a command and absent from a rule. Body is the subagent's prompt, the
// command's text or the rule. Fields are the further fields of the category, whose values Core
// hands to the plugin as they are. The fields the host does not edit are kept as Core answered
// them.
type LibraryDocument struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Body        string         `json:"body"`
	Fields      DocumentFields `json:"fields,omitzero"`
	rest        kept
}

// DocumentFields are a document's further fields: text fields are one line, list fields one entry
// per line, each without surrounding spaces. Tools and Paths narrow what a document does, so Core
// puts a document that has one only into an agent that keeps it; any other field an agent does not
// keep is left out of what it receives. The fields the host does not edit are kept as Core
// answered them.
type DocumentFields struct {
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	Tools        []string `json:"tools,omitempty"`
	Skills       []string `json:"skills,omitempty"`
	MCPServers   []string `json:"mcpServers,omitempty"`
	ArgumentHint string   `json:"argumentHint,omitempty"`
	Paths        []string `json:"paths,omitempty"`
	rest         kept
}

// Edit is the document as the host edited it: edit's name, description, body and fields, with
// every other key d holds kept.
func (d LibraryDocument) Edit(edit LibraryDocument) LibraryDocument {
	edit.rest = d.rest.copy()
	edit.Fields.rest = d.Fields.rest.copy()
	return edit
}

type documentFields LibraryDocument

func (d *LibraryDocument) UnmarshalJSON(data []byte) error {
	var fields documentFields
	rest, err := decodeKeeping(data, &fields)
	if err == nil {
		*d = LibraryDocument(fields)
		d.rest = rest
	}
	return err
}

func (d LibraryDocument) MarshalJSON() ([]byte, error) {
	return encodeKeeping(documentFields(d), d.rest)
}

type fieldsFields DocumentFields

func (f *DocumentFields) UnmarshalJSON(data []byte) error {
	var fields fieldsFields
	rest, err := decodeKeeping(data, &fields)
	if err == nil {
		*f = DocumentFields(fields)
		f.rest = rest
	}
	return err
}

func (f DocumentFields) MarshalJSON() ([]byte, error) {
	return encodeKeeping(fieldsFields(f), f.rest)
}

// Documents are the library's documents of category, nil for a category that is not one.
func (l Library) Documents(category string) []LibraryDocument {
	switch category {
	case CategorySubagents:
		return l.Subagents
	case CategoryCommands:
		return l.Commands
	case CategoryRules:
		return l.Rules
	}
	return nil
}

// SetDocuments replaces the library's documents of category.
func (l *Library) SetDocuments(category string, documents []LibraryDocument) {
	switch category {
	case CategorySubagents:
		l.Subagents = documents
	case CategoryCommands:
		l.Commands = documents
	case CategoryRules:
		l.Rules = documents
	}
}

// Documents are the states of the library's documents of category, by name and agent key.
func (s LibraryStates) Documents(category string) map[string]map[string]string {
	switch category {
	case CategorySubagents:
		return s.Subagents
	case CategoryCommands:
		return s.Commands
	case CategoryRules:
		return s.Rules
	}
	return nil
}

// Documents are the details of the library's documents of category, by name and agent key.
func (s LibraryStateDetails) Documents(category string) map[string]map[string]ItemDetail {
	switch category {
	case CategorySubagents:
		return s.Subagents
	case CategoryCommands:
		return s.Commands
	case CategoryRules:
		return s.Rules
	}
	return nil
}

// Documents are the documents of category agents hold outside the library, by group.
func (f LibraryFound) Documents(category string) []FoundDocument {
	switch category {
	case CategorySubagents:
		return f.Subagents
	case CategoryCommands:
		return f.Commands
	case CategoryRules:
		return f.Rules
	}
	return nil
}

// Documents are the names of the library's documents of category a filtered read kept.
func (m LibraryMatches) Documents(category string) []string {
	switch category {
	case CategorySubagents:
		return m.Subagents
	case CategoryCommands:
		return m.Commands
	case CategoryRules:
		return m.Rules
	}
	return nil
}

// Documents are the agent's directory of category, nil when its plugin declares none or the
// directory does not resolve.
func (a LibraryAgent) Documents(category string) *AgentDocuments {
	switch category {
	case CategorySubagents:
		return a.Subagents
	case CategoryCommands:
		return a.Commands
	case CategoryRules:
		return a.Rules
	}
	return nil
}

// FoundDocument is one document of a category agents hold that the library does not, by name,
// however many agents hold it. Copies are where each agent holds it, Variants how many of them
// differ, and InLibrary whether the library holds a document of the name. Importable says Core can
// take the group in, from the agent ImportFrom, or Reason why not.
type FoundDocument struct {
	Name       string              `json:"name"`
	Copies     []FoundDocumentCopy `json:"copies"`
	Variants   int                 `json:"variants"`
	InLibrary  bool                `json:"inLibrary"`
	Importable bool                `json:"importable"`
	ImportFrom string              `json:"importFrom,omitempty"`
	Reason     string              `json:"reason,omitempty"`
}

// FoundDocumentCopy is one agent's copy of a found document: its place among the agent's items of
// the category, and the number of its distinct copy in the group.
type FoundDocumentCopy struct {
	Agent   string `json:"agent"`
	Index   int    `json:"index"`
	Variant int    `json:"variant"`
}

// AgentDocuments is an agent's directory of one document category: Fields are the fields its CLI
// keeps, and Items the documents its plugin's read reported; Error is agentLibrary.unreadable when
// Core could not list the directory.
type AgentDocuments struct {
	Path   string          `json:"path"`
	Fields []string        `json:"fields,omitempty"`
	Items  []AgentDocument `json:"items,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// AgentDocument is a document an agent holds. Origin is user, for one of the user's own files,
// which File names, or agent, for one the CLI installed itself, by Provider. InLibrary says it is
// a library document Core wrote there as it is now.
type AgentDocument struct {
	Name        string `json:"name"`
	Origin      string `json:"origin"`
	File        string `json:"file,omitempty"`
	Description string `json:"description,omitempty"`
	Provider    string `json:"provider,omitempty"`
	InLibrary   bool   `json:"inLibrary"`
}
