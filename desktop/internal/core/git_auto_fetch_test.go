package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitAutoFetchPlanFollowsTheSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/auto-fetch-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                  `json:"name"`
			Request  GitAutoFetchPlanRequest `json:"request"`
			Response *GitAutoFetchPlan       `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), testContext(t)
	ran := 0
	for _, c := range fixture.Cases {
		if c.Response == nil {
			continue
		}
		ran++
		plan, err := client.GitAutoFetchPlan(ctx, c.Request)
		if err != nil || !reflect.DeepEqual(plan, *c.Response) {
			t.Errorf("%s: plan = %#v, error = %v; want %#v", c.Name, plan, err, *c.Response)
		}
	}
	if ran == 0 {
		t.Fatal("the fixture holds no case with a response")
	}
}
