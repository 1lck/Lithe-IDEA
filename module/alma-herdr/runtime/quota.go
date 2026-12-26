package runtime

import (
	"context"

	"alma-herdr/core"
	"alma-herdr/quota"
)

// Quotas are what is left on the accounts the agents run on; pending says that
// some are still being read.
func (b *LiveBackend) Quotas(ctx context.Context, how core.QuotaRead) (accounts []core.QuotaAccount, pending bool) {
	return quota.Of(b.cfg.DiscoverOptions.HomeDir).Accounts(ctx, how)
}
