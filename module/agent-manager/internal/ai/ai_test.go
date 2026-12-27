package ai

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// testContext ends with the test, or after a deadline that no exchange with a local server
// comes near.
func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// requireJSON fails the test unless got is the JSON value want, in any order of keys.
func requireJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var gotValue, wantValue any
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("expected JSON: %v", err)
	}
	if err := json.Unmarshal(got, &gotValue); err != nil || !reflect.DeepEqual(gotValue, wantValue) {
		t.Fatalf("got  %s (%v)\nwant %s", got, err, want)
	}
}
