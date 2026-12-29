package core

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestDebugValidateAdapterEndpointSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("debug/adapter-endpoints-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		SchemaVersion int `json:"schemaVersion"`
		Cases         []struct {
			Input  json.RawMessage `json:"input"`
			Remote *bool           `json:"remote"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.SchemaVersion != 1 || len(fixture.Cases) == 0 {
		t.Fatalf("unexpected fixture header: schemaVersion=%d cases=%d", fixture.SchemaVersion, len(fixture.Cases))
	}

	client := NewClient()
	ctx := debugContext(t)
	for i, tc := range fixture.Cases {
		var rawResp DebugAdapterEndpoint
		err := client.Execute(ctx, "debug.validateAdapterEndpoint", tc.Input, &rawResp)
		if tc.Remote != nil {
			if err != nil {
				t.Fatalf("case %d (%s): raw Execute failed: %v", i, tc.Input, err)
			}
			if rawResp.Remote != *tc.Remote {
				t.Fatalf("case %d (%s): raw remote = %v, want %v", i, tc.Input, rawResp.Remote, *tc.Remote)
			}
		} else {
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("case %d (%s): raw Execute err = %v, want %s", i, tc.Input, err, CodeInvalidRequest)
			}
		}

		// Replay the typed helper for every case whose payload is strictly {host: string, port: integer}.
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(tc.Input, &fields); err != nil {
			t.Fatalf("case %d: decode input map: %v", i, err)
		}
		if len(fields) != 2 {
			continue
		}
		rawHost, hasHost := fields["host"]
		rawPort, hasPort := fields["port"]
		if !hasHost || !hasPort {
			continue
		}
		var host string
		var port int
		if err := json.Unmarshal(rawHost, &host); err != nil {
			continue
		}
		if err := json.Unmarshal(rawPort, &port); err != nil {
			continue
		}
		got, err := client.ValidateDebugAdapterEndpoint(ctx, host, port)
		if tc.Remote != nil {
			if err != nil {
				t.Fatalf("case %d (%s:%d): ValidateDebugAdapterEndpoint failed: %v", i, host, port, err)
			}
			if got.Host != host || got.Port != port || got.Remote != *tc.Remote {
				t.Fatalf("case %d (%s:%d): got %+v, want remote=%v", i, host, port, got, *tc.Remote)
			}
		} else {
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("case %d (%s:%d): ValidateDebugAdapterEndpoint err = %v, want %s", i, host, port, err, CodeInvalidRequest)
			}
		}
	}
}

func TestValidateDebugAdapterEndpointResponseRejectsIncompletePayloads(t *testing.T) {
	host := "127.0.0.1"
	emptyHost := ""
	port := 5678
	zeroPort := 0
	highPort := 65536
	remote := false
	for _, tc := range []struct {
		name string
		raw  debugAdapterEndpointResponse
	}{
		{name: "nil host", raw: debugAdapterEndpointResponse{Port: &port, Remote: &remote}},
		{name: "empty host", raw: debugAdapterEndpointResponse{Host: &emptyHost, Port: &port, Remote: &remote}},
		{name: "nil port", raw: debugAdapterEndpointResponse{Host: &host, Remote: &remote}},
		{name: "zero port", raw: debugAdapterEndpointResponse{Host: &host, Port: &zeroPort, Remote: &remote}},
		{name: "out of range port", raw: debugAdapterEndpointResponse{Host: &host, Port: &highPort, Remote: &remote}},
		{name: "nil remote", raw: debugAdapterEndpointResponse{Host: &host, Port: &port}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateDebugAdapterEndpointResponse(tc.raw)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeParseFailed {
				t.Fatalf("err = %v, want %s", err, CodeParseFailed)
			}
		})
	}
}
