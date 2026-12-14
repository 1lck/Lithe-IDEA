package core

import "context"

// GitAutoFetchPlanRequest asks git.autoFetchPlan when the background fetch of a project runs
// next. IntervalSeconds is the user's interval, 0 for Core's default; ElapsedSeconds is the time
// since the last attempt ended; ConsecutiveFailures counts the attempts that failed in a row
// since the last success; AuthenticationFailed says the last attempt needed credentials.
type GitAutoFetchPlanRequest struct {
	IntervalSeconds      int  `json:"intervalSeconds,omitempty"`
	ElapsedSeconds       int  `json:"elapsedSeconds,omitempty"`
	ConsecutiveFailures  int  `json:"consecutiveFailures,omitempty"`
	AuthenticationFailed bool `json:"authenticationFailed,omitempty"`
}

// GitAutoFetchPlan is Core's answer: the interval in effect, Core's default and the choices a
// setting offers, and whether the fetch is paused, due now, or due after DelaySeconds. A paused
// plan has no delay: it runs again only after a fetch the user started succeeds.
type GitAutoFetchPlan struct {
	IntervalSeconds        int   `json:"intervalSeconds"`
	DefaultIntervalSeconds int   `json:"defaultIntervalSeconds"`
	Choices                []int `json:"choices"`
	Paused                 bool  `json:"paused"`
	Due                    bool  `json:"due"`
	DelaySeconds           *int  `json:"delaySeconds"`
}

// GitAutoFetchPlan asks Core when the background fetch runs next.
func (c *Client) GitAutoFetchPlan(ctx context.Context, request GitAutoFetchPlanRequest) (GitAutoFetchPlan, error) {
	var plan GitAutoFetchPlan
	err := c.Execute(ctx, "git.autoFetchPlan", request, &plan)
	return plan, err
}
