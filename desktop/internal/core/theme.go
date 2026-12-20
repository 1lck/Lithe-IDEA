package core

import (
	"context"
	"encoding/json"
)

// ThemeConfig is the selection only. The actual palette and any user edits
// belong to the separate source files under the native preferences directory.
type ThemeConfig struct {
	LightTheme             string `json:"lightTheme,omitempty"`
	DarkTheme              string `json:"darkTheme,omitempty"`
	HighContrast           bool   `json:"highContrast,omitempty"`
	HighContrastLightTheme string `json:"highContrastLightTheme,omitempty"`
	HighContrastDarkTheme  string `json:"highContrastDarkTheme,omitempty"`
	PluginThemeID          string `json:"pluginThemeId,omitempty"`
}

type ThemeReadPlan struct {
	MaxBytes   int64                       `json:"maxBytes"`
	MaxTotal   int64                       `json:"maxTotal"`
	MaxEntries int                         `json:"maxEntries"`
	Directory  string                      `json:"directory"`
	Overrides  string                      `json:"overrides"`
	Files      []struct{ ID, Name string } `json:"files"`
}

// ThemePlugin carries only already selected, validated data. No backend handles.
type ThemePlugin struct {
	PluginID    string          `json:"pluginID"`
	Contributes json.RawMessage `json:"contributes"`
}

type ThemeInput struct {
	Mode            string            `json:"mode,omitempty"`
	Config          ThemeConfig       `json:"config,omitzero"`
	SystemDark      bool              `json:"systemDark,omitempty"`
	Files           map[string]string `json:"files,omitempty"`
	ReadErrors      map[string]string `json:"readErrors,omitempty"`
	Overrides       *string           `json:"overrides,omitempty"`
	Plugins         []ThemePlugin     `json:"plugins,omitempty"`
	NativeANSI      []*string         `json:"nativeAnsi,omitempty"`
	SyntaxOverrides map[string]string `json:"syntaxOverrides,omitempty"`
}

type ThemeChoice struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Dark         bool              `json:"dark"`
	HighContrast bool              `json:"highContrast"`
	Preview      map[string]string `json:"preview,omitempty"`
}

type ThemeDiagnostic struct {
	Code     string `json:"code"`
	Path     string `json:"path"`
	Severity string `json:"severity"`
}

type ThemeStyle struct {
	Foreground    string `json:"foreground"`
	FontStyle     string `json:"fontStyle"`
	SetsFontStyle bool   `json:"setsFontStyle"`
}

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

type ThemeCatalog struct {
	ColorIDs  []string                   `json:"colorIDs"`
	SyntaxIDs []string                   `json:"syntaxIDs"`
	Mode      string                     `json:"mode"`
	Config    ThemeConfig                `json:"config"`
	Active    string                     `json:"active"`
	Choices   []ThemeChoice              `json:"choices"`
	Errors    map[string]ThemeDiagnostic `json:"errors"`
	Light     ThemeSlot                  `json:"light"`
	Dark      ThemeSlot                  `json:"dark"`
}

// ThemeCommand is a checked CLI invocation or settings field edit.
type ThemeCommand struct {
	Operation    string `json:"operation"`
	ID           string `json:"id,omitempty"`
	Slot         string `json:"slot,omitempty"`
	HighContrast *bool  `json:"highContrast,omitempty"`
	Path         string `json:"path,omitempty"`
	Name         string `json:"name,omitempty"`
	Seed         string `json:"seed,omitempty"`
	JSON         bool   `json:"json,omitempty"`
	Resolved     bool   `json:"resolved,omitempty"`
	Key          string `json:"key,omitempty"`
	Value        string `json:"value,omitempty"`
}

type ThemeEdit struct {
	SyntaxOverrides map[string]string          `json:"syntaxOverrides,omitempty"`
	OK              bool                       `json:"ok"`
	Config          ThemeConfig                `json:"config,omitzero"`
	Slot            string                     `json:"slot,omitempty"`
	Active          string                     `json:"active,omitempty"`
	Theme           *ThemeSlot                 `json:"theme,omitempty"`
	Choices         []ThemeChoice              `json:"choices,omitempty"`
	Errors          map[string]ThemeDiagnostic `json:"errors,omitempty"`
	Diagnostics     []ThemeDiagnostic          `json:"diagnostics,omitempty"`
	Target          string                     `json:"target,omitempty"`
	Content         string                     `json:"content,omitempty"`
	Remove          bool                       `json:"remove,omitempty"`
	Document        json.RawMessage            `json:"document,omitempty"`
}

func (c *Client) ThemeReadPlan(ctx context.Context, names []string) (ThemeReadPlan, error) {
	var out ThemeReadPlan
	err := c.Execute(ctx, "theme.planRead", struct {
		Entries []string `json:"entries,omitempty"`
	}{names}, &out)
	return out, err
}
func (c *Client) ResolveTheme(ctx context.Context, in ThemeInput) (ThemeCatalog, error) {
	var out ThemeCatalog
	err := c.Execute(ctx, "theme.resolve", in, &out)
	return out, err
}
func (c *Client) PlanThemeEdit(ctx context.Context, in ThemeInput, command ThemeCommand, source *string) (ThemeEdit, error) {
	var out ThemeEdit
	err := c.Execute(ctx, "theme.planEdit", struct {
		Input   ThemeInput   `json:"input"`
		Command ThemeCommand `json:"command"`
		Source  *string      `json:"source,omitempty"`
	}{in, command, source}, &out)
	return out, err
}
func (c *Client) ThemeSchemas(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.Execute(ctx, "theme.schema", nil, &out)
	return out, err
}
