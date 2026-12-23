package core

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestPluginHostAPISharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/host-api-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Authorization []struct {
			Name     string          `json:"name"`
			RawInput json.RawMessage `json:"input"`
			Expected struct {
				Allowed bool   `json:"allowed"`
				Code    string `json:"code"`
			} `json:"expected"`
		} `json:"authorization"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Authorization) == 0 {
		t.Fatal("host-api-v1.json has no authorization cases")
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Authorization {
		t.Run(tc.Name, func(t *testing.T) {
			var input struct {
				Method  string   `json:"method"`
				Service string   `json:"service"`
				Grants  []string `json:"grants"`
			}
			if err := json.Unmarshal(tc.RawInput, &input); err != nil {
				t.Fatalf("decode input: %v", err)
			}
			var rawResp struct {
				Allowed bool   `json:"allowed"`
				Code    string `json:"code"`
			}
			if err := client.Execute(ctx, "plugins.hostApi.authorize", tc.RawInput, &rawResp); err != nil {
				t.Fatalf("raw Execute failed: %v", err)
			}
			if rawResp.Allowed != tc.Expected.Allowed || rawResp.Code != tc.Expected.Code {
				t.Fatalf("raw got %+v, want %+v", rawResp, tc.Expected)
			}
			got, err := client.AuthorizePluginHostAPI(ctx, input.Method, input.Service, input.Grants)
			if err != nil {
				t.Fatalf("AuthorizePluginHostAPI failed: %v", err)
			}
			if got.Allowed != tc.Expected.Allowed || got.Code != tc.Expected.Code {
				t.Fatalf("typed got %+v, want %+v", got, tc.Expected)
			}
		})
	}
}

func TestDescribePluginHostAPICoversGrantsAndImplicitMethods(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	methods, err := client.DescribePluginHostAPI(ctx)
	if err != nil {
		t.Fatalf("DescribePluginHostAPI failed: %v", err)
	}
	byMethod := make(map[string]PluginHostAPIMethod, len(methods))
	for _, m := range methods {
		if _, dup := byMethod[m.Method]; dup {
			t.Fatalf("duplicate method %q in catalog", m.Method)
		}
		byMethod[m.Method] = m
	}
	for _, want := range []PluginHostAPIMethod{
		{Method: "lithe/host/workspace/listContexts", Service: "workspace", Grant: "workspace", CoreServed: false},
		{Method: "lithe/host/credentials/get", Service: "credentials", Grant: "credentials", CoreServed: false},
		{Method: "lithe/host/functions/invoke", Service: "functions", Grant: "functions", CoreServed: true},
		{Method: "lithe/host/agents/write", Service: "agents", Grant: "lithe/host/agents/write", CoreServed: true},
		{Method: "lithe/host/workspace/readFile", Service: "workspace", Grant: "lithe/host/workspace/readFile", CoreServed: false},
		{Method: "lithe/host/workspace/getHostPaths", Service: "workspace", Grant: "lithe/host/workspace/getHostPaths", CoreServed: false},
		{Method: "lithe/host/subscriptions/dispose", Service: "subscriptions", Grant: "", CoreServed: false},
		{Method: "lithe/host/getCapabilities", Service: "host", Grant: "", CoreServed: false},
	} {
		got, ok := byMethod[want.Method]
		if !ok {
			t.Fatalf("catalog missing %q", want.Method)
		}
		if got != want {
			t.Fatalf("%s: got %+v, want %+v", want.Method, got, want)
		}
	}
}

func TestAuthorizePluginHostAPINilGrantsAndInvalidRequests(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)

	// Nil grants serializes as [] so implicit methods work and guarded methods deny.
	got, err := client.AuthorizePluginHostAPI(ctx, "lithe/host/subscriptions/dispose", "subscriptions", nil)
	if err != nil || !got.Allowed || got.Code != "" {
		t.Fatalf("implicit with nil grants = %+v, %v", got, err)
	}
	got, err = client.AuthorizePluginHostAPI(ctx, "lithe/host/workspace/stat", "workspace", nil)
	if err != nil || got.Allowed || got.Code != "plugin.host.permissionDenied" {
		t.Fatalf("guarded with nil grants = %+v, %v", got, err)
	}

	// Non-empty describe payload is rejected.
	var ignored json.RawMessage
	err = client.Execute(ctx, "plugins.hostApi.describe", map[string]any{"extra": true}, &ignored)
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("non-empty describe payload err = %v, want %s", err, CodeInvalidRequest)
	}

	// Oversized method, service, and grants count are rejected.
	tooManyGrants := make([]string, 513)
	for i := range tooManyGrants {
		tooManyGrants[i] = "g"
	}
	for _, tc := range []struct {
		name    string
		method  string
		service string
		grants  []string
	}{
		{name: "oversized method", method: strings.Repeat("a", 257), service: "workspace"},
		{name: "oversized service", method: "lithe/host/workspace/stat", service: strings.Repeat("s", 129)},
		{name: "too many grants", method: "lithe/host/workspace/stat", service: "workspace", grants: tooManyGrants},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.AuthorizePluginHostAPI(ctx, tc.method, tc.service, tc.grants)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("err = %v, want %s", err, CodeInvalidRequest)
			}
		})
	}
}

func TestPluginHostAPIDisconnectedRemoteWorkspace(t *testing.T) {
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx := WithRemoteWorkspace(testContext(t), binding)
	client := NewClient()

	if methods, err := client.DescribePluginHostAPI(ctx); err != nil || len(methods) == 0 {
		t.Fatalf("DescribePluginHostAPI under detached remote = %d methods, %v", len(methods), err)
	}
	if decision, err := client.AuthorizePluginHostAPI(ctx, "lithe/host/subscriptions/dispose", "subscriptions", nil); err != nil || !decision.Allowed {
		t.Fatalf("AuthorizePluginHostAPI under detached remote = %+v, %v", decision, err)
	}
}

func TestPluginHostAPIDecodeRejectsMalformedPayloads(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{name: "empty methods", raw: `{"methods":[]}`},
		{name: "missing methods", raw: `{}`},
		{name: "empty method name", raw: `{"methods":[{"method":"","service":"workspace","grant":"workspace","coreServed":false}]}`},
		{name: "empty service name", raw: `{"methods":[{"method":"lithe/host/workspace/stat","service":"","grant":"workspace","coreServed":false}]}`},
		{name: "missing coreServed", raw: `{"methods":[{"method":"lithe/host/workspace/stat","service":"workspace","grant":"workspace"}]}`},
		{name: "empty non-null grant", raw: `{"methods":[{"method":"lithe/host/workspace/stat","service":"workspace","grant":"","coreServed":false}]}`},
		{name: "duplicate method", raw: `{"methods":[{"method":"lithe/host/a","service":"s","grant":null,"coreServed":false},{"method":"lithe/host/a","service":"s","grant":null,"coreServed":false}]}`},
	} {
		t.Run("describe/"+tc.name, func(t *testing.T) {
			_, err := decodePluginHostAPIDescribe(json.RawMessage(tc.raw))
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeParseFailed {
				t.Fatalf("err = %v, want %s", err, CodeParseFailed)
			}
		})
	}
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{name: "missing allowed", raw: `{}`},
		{name: "denied missing code", raw: `{"allowed":false}`},
		{name: "denied empty code", raw: `{"allowed":false,"code":""}`},
		{name: "allowed with code", raw: `{"allowed":true,"code":"plugin.host.permissionDenied"}`},
	} {
		t.Run("authorize/"+tc.name, func(t *testing.T) {
			_, err := decodePluginHostAPIAuthorize(json.RawMessage(tc.raw))
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeParseFailed {
				t.Fatalf("err = %v, want %s", err, CodeParseFailed)
			}
		})
	}
}
