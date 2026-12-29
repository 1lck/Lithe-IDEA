package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func normalizeNetworkPolicy(policy NetworkProxyPolicy) NetworkProxyPolicy {
	if policy.Exclusions == nil {
		policy.Exclusions = []string{}
	}
	if policy.ExclusionRules == nil {
		policy.ExclusionRules = []NetworkProxyExclusionRule{}
	}
	if policy.InvalidExclusions == nil {
		policy.InvalidExclusions = []string{}
	}
	return policy
}

// TestProxyPolicyReplaysTheSharedFixture replays every case in Core's shared
// network/proxy-policy-v1.json fixture through Client.ProxyPolicy.
func TestProxyPolicyReplaysTheSharedFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("network/proxy-policy-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string              `json:"name"`
			Request  NetworkProxyRequest `json:"request"`
			Expected NetworkProxyPolicy  `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the fixture has no cases")
	}
	client := NewClient()
	for _, tc := range fixture.Cases {
		got, err := client.ProxyPolicy(testContext(t), tc.Request)
		if err != nil {
			t.Fatalf("%s: ProxyPolicy failed: %v", tc.Name, err)
		}
		if !reflect.DeepEqual(normalizeNetworkPolicy(got), normalizeNetworkPolicy(tc.Expected)) {
			t.Fatalf("%s:\n got: %+v\nwant: %+v", tc.Name, got, tc.Expected)
		}
	}
}

// TestProxyPolicyNormalizesNilExclusions verifies that Client.ProxyPolicy handles nil
// exclusion slices across modes and reports invalid exclusions deterministically.
func TestProxyPolicyNormalizesNilExclusions(t *testing.T) {
	client := NewClient()
	for _, mode := range []string{"system", "direct"} {
		policy, err := client.ProxyPolicy(testContext(t), NetworkProxyRequest{Mode: mode})
		if err != nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
		if policy.Policy != mode || policy.Configured || len(policy.Exclusions) != 0 || len(policy.ExclusionRules) != 0 || len(policy.InvalidExclusions) != 0 {
			t.Fatalf("mode %q: got %+v", mode, policy)
		}
	}

	policy, err := client.ProxyPolicy(testContext(t), NetworkProxyRequest{
		Mode:       "custom",
		Host:       "proxy.example",
		Port:       8080,
		Exclusions: []string{"", " 10.0.0.0/8 ", "*", "a..b", "10.0.0.0/8"},
	})
	if err != nil {
		t.Fatalf("custom mode with invalid exclusions: %v", err)
	}
	wantRules := []NetworkProxyExclusionRule{{Kind: "cidr", Value: "10.0.0.0/8"}}
	wantInvalid := []string{"*", "a..b"}
	if policy.Policy != "custom" || !policy.Configured ||
		!reflect.DeepEqual(policy.ExclusionRules, wantRules) ||
		!reflect.DeepEqual(policy.InvalidExclusions, wantInvalid) {
		t.Fatalf("custom policy = %+v, want rules %+v and invalid %q", policy, wantRules, wantInvalid)
	}
}
