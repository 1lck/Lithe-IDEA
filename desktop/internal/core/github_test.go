package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// TestGitHubListReleasesByTagPrefix covers listReleases for one plugin of a repository that
// publishes several: with a tag prefix, Core plans the larger page, keeps only the releases
// tagged with that prefix, and gives each the version its tag ends with; without one every
// release is kept, as before.
func TestGitHubListReleasesByTagPrefix(t *testing.T) {
	client := NewClient()
	repository := GitHubRepo{Owner: "example", Name: "plugins"}
	prefix := "tools-v"
	plan, err := client.GitHubRequestPlan(testContext(t), GitHubRequest{Operation: "listReleases", Repository: &repository, TagPrefix: &prefix})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Path != "/repos/example/plugins/releases" || plan.Query["per_page"] != "100" {
		t.Fatalf("plan = %+v, want the releases path read 100 at a time", plan)
	}
	unfiltered, err := client.GitHubRequestPlan(testContext(t), GitHubRequest{Operation: "listReleases", Repository: &repository})
	if err != nil {
		t.Fatal(err)
	}
	if unfiltered.Query["per_page"] != "20" {
		t.Fatalf("plan without a prefix = %+v, want 20 at a time", unfiltered)
	}

	body := `[
		{"tag_name": "other-v0.0.2", "published_at": "2026-11-29T10:00:00Z", "html_url": "https://github.com/example/plugins/releases/tag/other-v0.0.2"},
		{"tag_name": "tools-v0.0.2", "published_at": "2026-11-28T10:00:00Z", "html_url": "https://github.com/example/plugins/releases/tag/tools-v0.0.2"},
		{"tag_name": "tools-v0.0.1", "published_at": "2026-11-27T10:00:00Z", "html_url": "https://github.com/example/plugins/releases/tag/tools-v0.0.1"},
		{"tag_name": "nightly", "published_at": "2026-11-26T10:00:00Z", "html_url": "https://github.com/example/plugins/releases/tag/nightly"}
	]`
	type release struct {
		TagName string  `json:"tagName"`
		Version *string `json:"version"`
	}
	read := func(tagPrefix *string) []release {
		t.Helper()
		raw, err := client.GitHubNormalizeResponse(testContext(t), "listReleases", tagPrefix, 200, body)
		if err != nil {
			t.Fatal(err)
		}
		var releases []release
		if err := json.Unmarshal(raw, &releases); err != nil {
			t.Fatal(err)
		}
		return releases
	}
	own := read(&prefix)
	if len(own) != 2 || own[0].TagName != "tools-v0.0.2" || own[1].TagName != "tools-v0.0.1" {
		t.Fatalf("releases with prefix %q = %+v, want the two tools releases newest first", prefix, own)
	}
	if own[0].Version == nil || *own[0].Version != "0.0.2" {
		t.Fatalf("version of %s = %v, want 0.0.2", own[0].TagName, own[0].Version)
	}
	every := read(nil)
	if len(every) != 4 {
		t.Fatalf("releases without a prefix = %+v, want all four", every)
	}
	if last := every[3]; last.TagName != "nightly" || last.Version != nil {
		t.Fatalf("a tag that ends in no version reads %+v, want version null", last)
	}
}

// TestGitHubDeviceAuthorizationTransitionUsesSharedFixture verifies the host bridge against
// Core's shared device-authorization state-machine fixture.
func TestGitHubDeviceAuthorizationTransitionUsesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("github/device-authorization-transition-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                  `json:"name"`
			Request  DeviceTransitionRequest `json:"request"`
			Expected DeviceTransition        `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("device-authorization-transition-v1.json has no test cases")
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.GitHubDeviceTransition(ctx, tc.Request)
			if err != nil {
				t.Fatalf("GitHubDeviceTransition(%s) error: %v", tc.Name, err)
			}
			if got != tc.Expected {
				t.Fatalf("transition = %+v, want %+v", got, tc.Expected)
			}
		})
	}
}

// TestGitHubDeviceFlowRequestPlansAndResponseNormalization covers Core planning and response
// normalization for deviceCode, deviceToken, and currentUser.
func TestGitHubDeviceFlowRequestPlansAndResponseNormalization(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)

	deviceCodePlan, err := client.GitHubRequestPlan(ctx, GitHubRequest{Operation: "deviceCode", ClientID: "client-123"})
	if err != nil {
		t.Fatalf("deviceCode plan: %v", err)
	}
	if deviceCodePlan.Host != "web" || deviceCodePlan.Method != "POST" || deviceCodePlan.Path != "/login/device/code" || deviceCodePlan.RequiresAuthentication || deviceCodePlan.Body == nil {
		t.Fatalf("unexpected deviceCode plan = %+v", deviceCodePlan)
	}
	var deviceCodeBody map[string]string
	if err := json.Unmarshal([]byte(*deviceCodePlan.Body), &deviceCodeBody); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"client_id": "client-123", "scope": "repo read:user"}; !reflect.DeepEqual(deviceCodeBody, want) {
		t.Fatalf("deviceCode body = %v, want %v", deviceCodeBody, want)
	}
	if _, err := client.GitHubRequestPlan(ctx, GitHubRequest{Operation: "deviceCode"}); err == nil {
		t.Fatal("deviceCode plan without clientId unexpectedly succeeded")
	}

	deviceTokenPlan, err := client.GitHubRequestPlan(ctx, GitHubRequest{Operation: "deviceToken", ClientID: "client-123", DeviceCode: "dev-abc"})
	if err != nil {
		t.Fatalf("deviceToken plan: %v", err)
	}
	if deviceTokenPlan.Host != "web" || deviceTokenPlan.Method != "POST" || deviceTokenPlan.Path != "/login/oauth/access_token" || deviceTokenPlan.RequiresAuthentication || deviceTokenPlan.Body == nil {
		t.Fatalf("unexpected deviceToken plan = %+v", deviceTokenPlan)
	}
	var deviceTokenBody map[string]string
	if err := json.Unmarshal([]byte(*deviceTokenPlan.Body), &deviceTokenBody); err != nil {
		t.Fatal(err)
	}
	wantTokenBody := map[string]string{
		"client_id":   "client-123",
		"device_code": "dev-abc",
		"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
	}
	if !reflect.DeepEqual(deviceTokenBody, wantTokenBody) {
		t.Fatalf("deviceToken body = %v, want %v", deviceTokenBody, wantTokenBody)
	}
	if _, err := client.GitHubRequestPlan(ctx, GitHubRequest{Operation: "deviceToken", ClientID: "client-123"}); err == nil {
		t.Fatal("deviceToken plan without deviceCode unexpectedly succeeded")
	}

	userPlan, err := client.GitHubRequestPlan(ctx, GitHubRequest{Operation: "currentUser"})
	if err != nil {
		t.Fatalf("currentUser plan: %v", err)
	}
	if userPlan.Host != "api" || userPlan.Method != "GET" || userPlan.Path != "/user" || !userPlan.RequiresAuthentication || userPlan.Body != nil {
		t.Fatalf("unexpected currentUser plan = %+v", userPlan)
	}

	rawCode, err := client.GitHubNormalizeResponse(ctx, "deviceCode", nil, 200, `{"device_code":"dev-1","user_code":"ABCD-EFGH","verification_uri":"https://github.com/login/device","expires_in":900,"interval":5}`)
	if err != nil {
		t.Fatalf("normalize deviceCode: %v", err)
	}
	var gotCode struct {
		DeviceCode      string `json:"deviceCode"`
		UserCode        string `json:"userCode"`
		VerificationURI string `json:"verificationURI"`
		ExpiresIn       uint64 `json:"expiresIn"`
		Interval        uint64 `json:"interval"`
	}
	if err := json.Unmarshal(rawCode, &gotCode); err != nil {
		t.Fatal(err)
	}
	if gotCode.DeviceCode != "dev-1" || gotCode.UserCode != "ABCD-EFGH" || gotCode.VerificationURI != "https://github.com/login/device" || gotCode.ExpiresIn != 900 || gotCode.Interval != 5 {
		t.Fatalf("normalized deviceCode = %+v", gotCode)
	}
	if _, err := client.GitHubNormalizeResponse(ctx, "deviceCode", nil, 200, `{invalid`); err == nil {
		t.Fatal("invalid deviceCode JSON unexpectedly succeeded")
	}
	if _, err := client.GitHubNormalizeResponse(ctx, "deviceCode", nil, 500, `{"message":"server error"}`); err == nil {
		t.Fatal("HTTP 500 deviceCode response unexpectedly succeeded")
	}

	for _, tc := range []struct {
		name     string
		body     string
		status   string
		token    string
		message  string
		interval uint64
	}{
		{name: "pending", body: `{"error":"authorization_pending"}`, status: "pending"},
		{name: "slow_down", body: `{"error":"slow_down","interval":10}`, status: "slowDown", interval: 10},
		{name: "expired", body: `{"error":"expired_token"}`, status: "expired"},
		{name: "denied", body: `{"error":"access_denied"}`, status: "denied"},
		{name: "failed", body: `{"error":"incorrect_client_credentials","error_description":"bad client"}`, status: "failed", message: "bad client"},
		{name: "authorized", body: `{"access_token":"gho_fixture","token_type":"bearer","scope":"repo read:user"}`, status: "authorized", token: "gho_fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := client.GitHubNormalizeResponse(ctx, "deviceToken", nil, 200, tc.body)
			if err != nil {
				t.Fatalf("normalize deviceToken(%s): %v", tc.name, err)
			}
			var got struct {
				Status      string  `json:"status"`
				AccessToken string  `json:"accessToken"`
				Message     *string `json:"message"`
				Interval    *uint64 `json:"interval"`
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if got.Status != tc.status || got.AccessToken != tc.token {
				t.Fatalf("normalized token = %+v, want status=%q token=%q", got, tc.status, tc.token)
			}
			if tc.message != "" && (got.Message == nil || *got.Message != tc.message) {
				t.Fatalf("message = %v, want %q", got.Message, tc.message)
			}
			if tc.interval != 0 && (got.Interval == nil || *got.Interval != tc.interval) {
				t.Fatalf("interval = %v, want %d", got.Interval, tc.interval)
			}
		})
	}

	rawUser, err := client.GitHubNormalizeResponse(ctx, "currentUser", nil, 200, `{"login":"octocat","html_url":"https://github.com/octocat","avatar_url":"https://avatars.example/octocat.png"}`)
	if err != nil {
		t.Fatalf("normalize currentUser: %v", err)
	}
	var gotUser struct {
		Login     string  `json:"login"`
		URL       string  `json:"url"`
		AvatarURL *string `json:"avatarUrl"`
	}
	if err := json.Unmarshal(rawUser, &gotUser); err != nil {
		t.Fatal(err)
	}
	if gotUser.Login != "octocat" || gotUser.URL != "https://github.com/octocat" || gotUser.AvatarURL == nil || *gotUser.AvatarURL != "https://avatars.example/octocat.png" {
		t.Fatalf("normalized user = %+v", gotUser)
	}
	if _, err := client.GitHubNormalizeResponse(ctx, "currentUser", nil, 401, `{"message":"Bad credentials"}`); err == nil {
		t.Fatal("HTTP 401 currentUser response unexpectedly succeeded")
	}
}
