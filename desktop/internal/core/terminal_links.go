package core

import "context"

// TerminalLinkTargetKind classifies a resolved terminal link target.
type TerminalLinkTargetKind string

const (
	// TerminalLinkFile is a file path (or provider URI) for the host to check and open.
	TerminalLinkFile TerminalLinkTargetKind = "file"
	// TerminalLinkExternal is a non-file URL for the host to filter and open externally.
	TerminalLinkExternal TerminalLinkTargetKind = "external"
)

// TerminalLinkTargetRequest asks Core's terminal.parseLinkTarget command to interpret
// candidate link texts without inspecting the filesystem or file extensions.
type TerminalLinkTargetRequest struct {
	Texts           []string `json:"texts"`
	BaseDirectory   string   `json:"baseDirectory,omitempty"`
	HomeDirectory   string   `json:"homeDirectory,omitempty"`
	ProviderSchemes []string `json:"providerSchemes,omitempty"`
}

// TerminalLinkTarget is one resolved terminal link entry. For TerminalLinkFile, Line and
// Column are 1-based when present, and Explicit is true when the text itself identifies a
// path (separator, tilde, file://, provider URI, or line suffix).
type TerminalLinkTarget struct {
	Kind     TerminalLinkTargetKind `json:"kind"`
	Path     string                 `json:"path,omitempty"`
	Line     *int                   `json:"line,omitempty"`
	Column   *int                   `json:"column,omitempty"`
	Explicit bool                   `json:"explicit,omitempty"`
	URL      string                 `json:"url,omitempty"`
}

// ParseTerminalLinkTargets resolves candidate terminal link texts via Core. The returned
// slice has the same length and order as request.Texts, with nil entries for rejected texts.
func (c *Client) ParseTerminalLinkTargets(ctx context.Context, request TerminalLinkTargetRequest) ([]*TerminalLinkTarget, error) {
	if request.Texts == nil {
		request.Texts = []string{}
	}
	var response struct {
		Targets []*TerminalLinkTarget `json:"targets"`
	}
	if err := c.Execute(ctx, "terminal.parseLinkTarget", request, &response); err != nil {
		return nil, err
	}
	return response.Targets, nil
}
