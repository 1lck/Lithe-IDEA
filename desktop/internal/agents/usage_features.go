package agents

import "context"

// RefreshRateLimits asks the agent's plugin for its rate limits now. Core keeps the answer as the
// agent's latest snapshot and answers it as agentSessions.stats gives it, alerts marked. It runs
// only for a context carrying the origin of a user action (core.WithOrigin) and refuses with
// agentUsage.notDeclared when the plugin does not implement it.
func (c *Client) RefreshRateLimits(ctx context.Context, pluginID, agentID string) (RateSnapshot, error) {
	var out struct {
		RateLimits RateSnapshot `json:"rateLimits"`
	}
	err := c.core.Execute(ctx, "agentUsage.refreshRateLimits", map[string]string{"pluginID": pluginID, "agentID": agentID}, &out)
	return out.RateLimits, err
}

// SetRateAlert sets the alert thresholds of one rate-limit window of an agent, at most four
// percentages from 1 to 100; none removes the alert. Core keeps them in the data directory and
// takes them only from a user action, and only for a plugin that declares rateLimitAlerts.
func (c *Client) SetRateAlert(ctx context.Context, pluginID, agentID, window string, thresholds []uint8) error {
	// The thresholds go as numbers: encoding/json writes a []uint8 as base64 text. None goes as
	// an empty list, which removes the alert.
	numbers := make([]int, len(thresholds))
	for i, t := range thresholds {
		numbers[i] = int(t)
	}
	payload := map[string]any{"pluginID": pluginID, "agentID": agentID, "window": window, "thresholds": numbers}
	return c.core.Execute(ctx, "agentUsage.setAlert", payload, nil)
}

// RateLimitHistory answers the readings Core kept of the agent's rate-limit windows from sinceMs
// (inclusive) to untilMs (exclusive), each window's oldest first; zero leaves a bound open.
func (c *Client) RateLimitHistory(ctx context.Context, pluginID, agentID string, sinceMs, untilMs int64) ([]RateHistory, error) {
	payload := map[string]any{"pluginID": pluginID, "agentID": agentID}
	if sinceMs > 0 {
		payload["sinceMs"] = sinceMs
	}
	if untilMs > 0 {
		payload["untilMs"] = untilMs
	}
	var out struct {
		Windows []RateHistory `json:"windows"`
	}
	err := c.core.Execute(ctx, "agentUsage.rateLimitHistory", payload, &out)
	return out.Windows, err
}
