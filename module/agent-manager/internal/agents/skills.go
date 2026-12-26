package agents

import "context"

// A library skill is a folder in the library whose SKILL.md holds front matter with the skill's
// name and a one-line description, then the instructions an agent reads. Core makes, reads,
// checks and replaces the file, and copies a skill again from the folder it came from; the host
// shows the text and sends the user's edits whole.

// SkillSource is the folder a library skill was copied in from, and when it was copied.
type SkillSource struct {
	Path          string `json:"path"`
	InstalledAtMs int64  `json:"installedAtMs"`
}

// SkillCreated is agentLibrary.createSkill's answer: the skill's name and the revision of its
// SKILL.md.
type SkillCreated struct {
	Name     string `json:"name"`
	Revision string `json:"revision"`
}

// SkillFile is one of a skill's files other than SKILL.md, by its path in the skill's folder.
type SkillFile struct {
	Path string `json:"path"`
	Size uint64 `json:"size"`
}

// SkillText is agentLibrary.readSkill's answer: the skill's SKILL.md whole, its revision, which a
// write names, and the skill's other files, which Core lists without reading; Truncated says the
// list stops short.
type SkillText struct {
	Name      string      `json:"name"`
	Text      string      `json:"text"`
	Revision  string      `json:"revision"`
	Files     []SkillFile `json:"files"`
	Truncated bool        `json:"truncated,omitempty"`
}

// SkillWritten is agentLibrary.writeSkill's answer: whether the file changed, and its revision now.
type SkillWritten struct {
	Changed  bool   `json:"changed"`
	Revision string `json:"revision"`
}

// The states of the folder a library skill was copied from.
const (
	SkillSourceUnchanged   = "unchanged"
	SkillSourceChanged     = "changed"
	SkillSourceUnavailable = "unavailable"
)

// SkillSourceCheck is what checking the folder of one library skill found: State is a
// SkillSource state, Reason the refusal code a copy from an unavailable folder would give, and
// Edited says the library's copy changed since it was copied.
type SkillSourceCheck struct {
	Name          string `json:"name"`
	Path          string `json:"path"`
	InstalledAtMs int64  `json:"installedAtMs"`
	Edited        bool   `json:"edited"`
	State         string `json:"state"`
	Reason        string `json:"reason,omitempty"`
}

// SkillReinstalled is agentLibrary.reinstallSkill's answer: how many files were copied and left
// behind, and whether the library's copy changed.
type SkillReinstalled struct {
	Name    string `json:"name"`
	Files   uint64 `json:"files"`
	Skipped uint64 `json:"skipped"`
	Changed bool   `json:"changed"`
}

// CreateSkill makes a library skill called name with a one-line description and, unless body is
// empty, those instructions; Core starts an empty one with a heading of the name. Core takes it
// only from a request of the user's action.
func (c *Client) CreateSkill(ctx context.Context, name, description, body string) (SkillCreated, error) {
	payload := map[string]any{"name": name, "description": description}
	if body != "" {
		payload["body"] = body
	}
	var out SkillCreated
	err := c.core.Execute(ctx, "agentLibrary.createSkill", payload, &out)
	return out, err
}

// ReadSkill reads a library skill's SKILL.md whole and lists its other files. It writes nothing.
func (c *Client) ReadSkill(ctx context.Context, name string) (SkillText, error) {
	var out SkillText
	err := c.core.Execute(ctx, "agentLibrary.readSkill", map[string]any{"name": name}, &out)
	return out, err
}

// WriteSkill replaces a library skill's SKILL.md with text if the file is still at revision
// (agentLibrary.revisionChanged otherwise); Core checks the front matter and backs the file up
// first, and takes the request only from the user's action.
func (c *Client) WriteSkill(ctx context.Context, name, revision, text string) (SkillWritten, error) {
	var out SkillWritten
	err := c.core.Execute(ctx, "agentLibrary.writeSkill", map[string]any{"name": name, "revision": revision, "text": text}, &out)
	return out, err
}

// CheckSkillSources compares the folders library skills were copied from with what was copied:
// every such skill, or those of names. It reads every file of each folder and writes nothing.
func (c *Client) CheckSkillSources(ctx context.Context, names []string) ([]SkillSourceCheck, error) {
	payload := map[string]any{}
	if names != nil {
		payload["names"] = names
	}
	var out struct {
		Skills []SkillSourceCheck `json:"skills"`
	}
	err := c.core.Execute(ctx, "agentLibrary.checkSkillSources", payload, &out)
	return out.Skills, err
}

// ReinstallSkill copies a library skill again from the folder it came from. A copy edited in the
// library since is refused with agentLibrary.skillEdited unless discardEdits; Core keeps the copy
// it replaces with the skill's backups and takes the request only from the user's action.
func (c *Client) ReinstallSkill(ctx context.Context, name string, discardEdits bool) (SkillReinstalled, error) {
	payload := map[string]any{"name": name}
	if discardEdits {
		payload["discardEdits"] = true
	}
	var out SkillReinstalled
	err := c.core.Execute(ctx, "agentLibrary.reinstallSkill", payload, &out)
	return out, err
}
