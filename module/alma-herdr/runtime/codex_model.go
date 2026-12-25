package runtime

import "alma-herdr/prompt"

// CodexFooter uses the already polled screen. Taking another PTY snapshot on
// every composer paint would copy the entire cell grid just to read one row.
func (b *LiveBackend) CodexFooter(id string) (model, effort string) {
	b.mu.RLock()
	st := b.sessions[id]
	if st == nil || !st.session.Attached || st.session.Connecting ||
		(!st.lastTermCopy.UpdatedAt.IsZero() && st.lastTermCopy.UpdatedAt.Before(st.live.launchedAt)) {
		b.mu.RUnlock()
		return "", ""
	}
	screen := st.lastPlain
	b.mu.RUnlock()
	return prompt.CodexFooter(screen)
}
