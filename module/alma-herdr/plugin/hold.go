package plugin

import (
	"encoding/json"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"

	"alma-herdr/i18n"
)

// hold keeps the process running, or lets it go, and returns the channel that does.
// Lithe ends a plugin that shows nothing for a while, unless it has a channel among
// the outputs of the run window. That is where the user reads why it still runs.
func (p *plugin) hold(at lithe.WorkspaceContext, channel string, on bool) (string, error) {
	output := p.host.Output()
	if !on {
		if channel == "" {
			return "", nil
		}
		_, err := output.Dispose(at, map[string]any{"channelID": channel})
		return "", err
	}
	answer, err := output.Create(at, map[string]any{"name": "Alma"})
	if err != nil {
		return "", err
	}
	var made struct{ ChannelID string }
	if err := json.Unmarshal(answer, &made); err != nil {
		return "", err
	}
	_, err = output.Append(at, map[string]any{"channelID": made.ChannelID, "text": i18n.T("lithe.notice.holding",
		"A conversation is still at work, or goes on by itself once its usage limit is lifted. This channel closes when that is done.") + "\n"})
	return made.ChannelID, err
}
