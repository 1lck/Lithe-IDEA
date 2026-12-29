package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// TestRemoteURLsMatchTheCoreFixture checks that the setRemoteUrls request the client sends and
// the remotes and connection tests it reads have the shape Core's shared fixture gives them.
func TestRemoteURLsMatchTheCoreFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("git/remote-urls-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Request       json.RawMessage `json:"request"`
		ClearPushURLs json.RawMessage `json:"clearPushUrls"`
		Remotes       struct {
			Remotes []GitRemote `json:"remotes"`
		} `json:"remotes"`
		TestRemote map[string]GitRemoteTest `json:"testRemote"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}

	remote := fixture.Remotes.Remotes[0]
	request := gitWriteRequest{Operation: "setRemoteUrls", Remote: remote.Name, URLs: remote.URLs, PushURLs: remote.PushURLs}
	if !remote.Editable || !sameRequestJSON(t, request, fixture.Request) {
		t.Fatalf("remote %+v does not round-trip to the fixture request %s", remote, fixture.Request)
	}
	// No push URL leaves the field out, which Core reads as clearing them.
	cleared := gitWriteRequest{Operation: "setRemoteUrls", Remote: remote.Name, URLs: []string{remote.URLs[1]}}
	var clear map[string]any
	if err := json.Unmarshal(fixture.ClearPushURLs, &clear); err != nil {
		t.Fatal(err)
	}
	delete(clear, "pushUrls")
	if !sameRequestJSON(t, cleared, clear) {
		t.Fatalf("clearing request %+v differs from %v", cleared, clear)
	}

	reachable, unreachable := fixture.TestRemote["reachable"], fixture.TestRemote["unreachable"]
	if !reachable.Reachable || reachable.Branches == nil || *reachable.Branches != 1 || reachable.Message != nil {
		t.Fatalf("reachable = %+v", reachable)
	}
	if unreachable.Reachable || unreachable.Branches != nil || unreachable.Message == nil || unreachable.AuthenticationFailed {
		t.Fatalf("unreachable = %+v", unreachable)
	}
}

// sameRequestJSON reports whether value encodes to the same JSON object as want.
func sameRequestJSON(t *testing.T, value, want any) bool {
	t.Helper()
	encode := func(v any) map[string]any {
		data, err := json.Marshal(v)
		if raw, ok := v.(json.RawMessage); ok {
			data, err = raw, nil
		}
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		delete(out, "root")
		return out
	}
	return reflect.DeepEqual(encode(value), encode(want))
}
