package agents

// CategoryEnvironment is the library's environment variables: variables the user keeps once and
// puts into the agents whose CLI gives them to the processes it starts, in the file the agent's
// plugin names for them. Their values are secrets: Core keeps them in the library file, which it
// writes owner-only, and no read, answer or log carries one.
const CategoryEnvironment = "environment"

// LibraryVariable is an environment variable of the library. Name is 1 to 128 ASCII letters, digits
// and "_", not starting with a digit. A read gives ValueSet, whether the library holds a value, and
// never the value; a save gives Value to set one, or none to keep the value the library holds for
// the name, or for RenamedFrom, only in a save, when the user renamed the variable. Note is the
// user's own word on it, which never reaches an agent. The fields the host does not edit are kept
// as Core answered them.
type LibraryVariable struct {
	Name        string  `json:"name"`
	Value       *string `json:"value,omitempty"`
	ValueSet    bool    `json:"valueSet,omitempty"`
	Note        string  `json:"note,omitempty"`
	RenamedFrom string  `json:"renamedFrom,omitempty"`
	rest        kept
}

// Edit is the variable as the host edited it: edit's name, value and note, with every other key v
// holds kept. A variable that changes its name is saved with RenamedFrom, so Core keeps its value
// when edit gives none.
func (v LibraryVariable) Edit(edit LibraryVariable) LibraryVariable {
	edit.rest = v.rest.copy()
	if edit.Name != v.Name {
		edit.RenamedFrom = v.Name
	}
	return edit
}

type variableFields LibraryVariable

func (v *LibraryVariable) UnmarshalJSON(data []byte) error {
	var fields variableFields
	rest, err := decodeKeeping(data, &fields)
	if err == nil {
		*v = LibraryVariable(fields)
		v.rest = rest
	}
	return err
}

func (v LibraryVariable) MarshalJSON() ([]byte, error) {
	return encodeKeeping(variableFields(v), v.rest)
}

// AgentVariable is an environment variable an agent's plugin reported: whether it reported the
// value, never the value, whether it is in one of the user's own files or one the CLI holds from
// elsewhere (Provider names where), and whether the library holds the variable with that value.
type AgentVariable struct {
	Name      string `json:"name"`
	ValueSet  bool   `json:"valueSet,omitempty"`
	Origin    string `json:"origin"`
	Provider  string `json:"provider,omitempty"`
	InLibrary bool   `json:"inLibrary,omitempty"`
}

// FoundVariable is one environment variable agents hold that the library does not hold with its
// value, once however many agents hold it, grouped and imported as a server is: by name, the copies
// whose values differ as distinct variants, a copy whose value the plugin did not report the same
// as no other. Each copy's DiffersFromLibrary is true while the library holds a variable of the
// name.
type FoundVariable = FoundServer
