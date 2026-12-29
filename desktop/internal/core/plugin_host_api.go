package core

import (
	"context"
	"encoding/json"
	"strings"
)

// PluginHostAPIMethod describes one backend host-service method from Core's
// `plugins.hostApi.describe` catalog.
type PluginHostAPIMethod struct {
	Method     string
	Service    string
	Grant      string
	CoreServed bool
}

// PluginHostAPIAuthorization is Core's decision from `plugins.hostApi.authorize`.
type PluginHostAPIAuthorization struct {
	Allowed bool
	Code    string
}

type pluginHostAPIDescribeResponse struct {
	Methods []struct {
		Method     *string `json:"method"`
		Service    *string `json:"service"`
		Grant      *string `json:"grant"`
		CoreServed *bool   `json:"coreServed"`
	} `json:"methods"`
}

type authorizePluginHostAPIRequest struct {
	Method  string   `json:"method"`
	Service string   `json:"service"`
	Grants  []string `json:"grants"`
}

type pluginHostAPIAuthorizeResponse struct {
	Allowed *bool   `json:"allowed"`
	Code    *string `json:"code"`
}

// DescribePluginHostAPI returns Core's catalog of backend host methods, their
// owning services, required grants (empty for implicit methods), and whether
// Core itself answers them.
func (c *Client) DescribePluginHostAPI(ctx context.Context) ([]PluginHostAPIMethod, error) {
	const command = "plugins.hostApi.describe"
	var raw json.RawMessage
	if err := c.Execute(ctx, command, struct{}{}, &raw); err != nil {
		return nil, err
	}
	return decodePluginHostAPIDescribe(raw)
}

func decodePluginHostAPIDescribe(raw json.RawMessage) ([]PluginHostAPIMethod, error) {
	const command = "plugins.hostApi.describe"
	var resp pluginHostAPIDescribeResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, newParseError(command, "decode plugin host API catalog", err.Error())
	}
	if len(resp.Methods) == 0 {
		return nil, newParseError(command, "plugin host API catalog is empty", "")
	}
	out := make([]PluginHostAPIMethod, 0, len(resp.Methods))
	seen := make(map[string]struct{}, len(resp.Methods))
	for _, entry := range resp.Methods {
		if entry.Method == nil || strings.TrimSpace(*entry.Method) == "" {
			return nil, newParseError(command, "plugin host API method is empty", "")
		}
		if entry.Service == nil || strings.TrimSpace(*entry.Service) == "" {
			return nil, newParseError(command, "plugin host API service is empty", *entry.Method)
		}
		if entry.CoreServed == nil {
			return nil, newParseError(command, "plugin host API coreServed is missing", *entry.Method)
		}
		grant := ""
		if entry.Grant != nil {
			if strings.TrimSpace(*entry.Grant) == "" {
				return nil, newParseError(command, "plugin host API grant is empty", *entry.Method)
			}
			grant = *entry.Grant
		}
		if _, dup := seen[*entry.Method]; dup {
			return nil, newParseError(command, "plugin host API catalog contains duplicate method", *entry.Method)
		}
		seen[*entry.Method] = struct{}{}
		out = append(out, PluginHostAPIMethod{
			Method:     *entry.Method,
			Service:    *entry.Service,
			Grant:      grant,
			CoreServed: *entry.CoreServed,
		})
	}
	return out, nil
}

// AuthorizePluginHostAPI asks Core whether grants authorize method under service.
// It checks Core's method table and capability rules only; the host still
// enforces session identity, workspace context, and resource ownership.
func (c *Client) AuthorizePluginHostAPI(ctx context.Context, method, service string, grants []string) (PluginHostAPIAuthorization, error) {
	const command = "plugins.hostApi.authorize"
	if grants == nil {
		grants = []string{}
	}
	var raw json.RawMessage
	err := c.Execute(ctx, command, authorizePluginHostAPIRequest{
		Method:  method,
		Service: service,
		Grants:  grants,
	}, &raw)
	if err != nil {
		return PluginHostAPIAuthorization{}, err
	}
	return decodePluginHostAPIAuthorize(raw)
}

func decodePluginHostAPIAuthorize(raw json.RawMessage) (PluginHostAPIAuthorization, error) {
	const command = "plugins.hostApi.authorize"
	var resp pluginHostAPIAuthorizeResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return PluginHostAPIAuthorization{}, newParseError(command, "decode plugin host API authorization", err.Error())
	}
	if resp.Allowed == nil {
		return PluginHostAPIAuthorization{}, newParseError(command, "plugin host API authorization missing allowed", "")
	}
	code := ""
	if resp.Code != nil {
		code = *resp.Code
	}
	if *resp.Allowed {
		if code != "" {
			return PluginHostAPIAuthorization{}, newParseError(command, "allowed plugin host API authorization carries error code", code)
		}
		return PluginHostAPIAuthorization{Allowed: true}, nil
	}
	if strings.TrimSpace(code) == "" {
		return PluginHostAPIAuthorization{}, newParseError(command, "denied plugin host API authorization missing error code", "")
	}
	return PluginHostAPIAuthorization{Allowed: false, Code: code}, nil
}
