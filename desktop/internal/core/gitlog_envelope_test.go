package core

import (
	"context"
	"reflect"
	"testing"
)

// Decoding in one pass agrees with decoding the envelope first, including error classification.
func TestGraphResultEnvelope(t *testing.T) {
	const command = "git.graphProjection"
	for _, tc := range []struct {
		name, wire string
	}{
		{"graph", `{"data":{"rows":[{"commitHash":"abc","labels":[{"title":"主线"}],"parentEdges":[{"targetLane":0}],"printElements":[{"targetHash":"def","hasArrow":true}]}],"currentBranchHashes":["abc"]},"ok":true}`},
		{"empty", `{"ok":true,"data":{"rows":[]}}`},
		{"null", `{"ok":true,"data":null}`},
		{"missing", `{"ok":true}`},
		{"shape", `{"ok":true,"data":{"rows":[{"lane":"x"}]}}`},
		{"truncated", `{"ok":true,"data":{`},
		{"failure", `{"ok":false,"data":{},"error":{"code":"invalid_request","message":"failed"}}`},
		{"cancel", `{"ok":false,"error":{"code":"cancelled"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.name == "cancel" {
				cancel()
			}
			var want Graph
			var got Graph
			wantErr := decodeEnvelope(ctx, command, []byte(tc.wire), &want)
			gotErr := decodeResponse(ctx, command, []byte(tc.wire), &got)
			if !reflect.DeepEqual(gotErr, wantErr) || !reflect.DeepEqual(got, want) {
				t.Fatalf("graph reply = (%+v, %v), generic = (%+v, %v)", got, gotErr, want, wantErr)
			}
		})
	}
}
