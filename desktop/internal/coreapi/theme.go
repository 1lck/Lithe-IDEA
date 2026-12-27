package coreapi

// ThemeDiagnostic is a problem Core found in a theme source.
type ThemeDiagnostic struct {
	Code     string `json:"code"`
	Path     string `json:"path"`
	Severity string `json:"severity"`
}

// ThemeStyle is how a token of code is drawn.
type ThemeStyle struct {
	Foreground    string `json:"foreground"`
	FontStyle     string `json:"fontStyle"`
	SetsFontStyle bool   `json:"setsFontStyle"`
}

// ThemeSlot is one resolved theme, the light or the dark one, with every color it draws with.
type ThemeSlot struct {
	Selectable  []string                     `json:"selectable,omitempty"`
	ID          string                       `json:"id"`
	Requested   string                       `json:"requested"`
	Name        string                       `json:"name"`
	Dark        bool                         `json:"dark"`
	Valid       bool                         `json:"valid"`
	Colors      map[string]string            `json:"colors"`
	Origins     map[string]string            `json:"origins"`
	Tokens      map[string]ThemeStyle        `json:"tokens"`
	Semantic    map[string]ThemeStyle        `json:"semantic"`
	Diagnostics []ThemeDiagnostic            `json:"diagnostics"`
	Variables   map[string]map[string]string `json:"variables"`
}
