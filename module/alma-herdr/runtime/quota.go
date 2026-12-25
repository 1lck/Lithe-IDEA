package runtime

import (
	"context"

	"alma-herdr/core"
	"alma-herdr/quota"
)

// Quotas are what is left on the accounts the agents run on; pending says that
// some are still being read. refresh asks for new figures now.
func (b *LiveBackend) Quotas(ctx context.Context, refresh bool) (accounts []core.QuotaAccount, pending bool) {
	return quota.Of(b.cfg.DiscoverOptions.HomeDir).Accounts(ctx, refresh)
}
