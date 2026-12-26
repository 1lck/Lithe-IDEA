package runtime

import (
	"alma-herdr/core"
	"alma-herdr/hc"
)

// Busy reports whether closing the backend now would end something or let it go
// unnoticed: a CLI that ends with it, one that is at work, a message on its way,
// or a conversation that goes on once its usage limit is lifted.
func (b *LiveBackend) Busy() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, st := range b.sessions {
		if st.session.Connecting || len(st.live.outbox) > 0 || st.resume.Plan != nil {
			return true
		}
		if st.driver == nil || !st.driver.Alive() {
			continue
		}
		if _, held := st.driver.(*hc.Terminal); !held || st.session.Status == core.StatusWorking {
			return true
		}
	}
	return false
}
