package main

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

const responseLimit = 128 << 10

type result struct {
	Latest    string `json:"latest"`
	Suggested string `json:"suggested"`
	Status    string `json:"status"`
	Strategy  string `json:"strategy"`
}

func outcome(status string) result { return result{Status: status, Strategy: "none"} }

type network interface {
	Request(lithe.WorkspaceContext, any) (json.RawMessage, error)
}

func checkDependency(params json.RawMessage, call *lithe.Context) (any, error) {
	call.SuppressSuccessDiagnostics()
	ctx := call.WorkspaceContext()
	if ctx == nil {
		return outcome("stale"), nil
	}
	host := call.Host()
	return checkOne(params, *ctx, host.Workspace(), host.Network(), call.CheckCancelled)
}

// A host request can be cancelled independently of the enclosing function.
// Never continue to a registry after such a workspace read.
type checkedWorkspace struct {
	workspace
	stopped bool
}

func (w *checkedWorkspace) ReadFile(ctx lithe.WorkspaceContext, params any) (json.RawMessage, error) {
	raw, err := w.workspace.ReadFile(ctx, params)
	w.stopped = errors.Is(err, lithe.ErrCancelled) || hostCode(err) == "plugin.host.cancelled"
	return raw, err
}

func (w *checkedWorkspace) GetFolders(ctx lithe.WorkspaceContext) (json.RawMessage, error) {
	raw, err := w.workspace.GetFolders(ctx)
	w.stopped = errors.Is(err, lithe.ErrCancelled) || hostCode(err) == "plugin.host.cancelled"
	return raw, err
}

func checkOne(params json.RawMessage, ctx lithe.WorkspaceContext, ws workspace, net network, cancelled func() error) (result, error) {
	if err := cancelled(); err != nil {
		return result{}, err
	}
	var input map[string]json.RawMessage
	var key string
	if json.Unmarshal(params, &input) != nil || len(input) != 2 || string(input["confirmed"]) != "true" || json.Unmarshal(input["lookup"], &key) != nil {
		return outcome("denied"), nil
	}
	if len(key) != 64 {
		return outcome("unsupported"), nil
	}
	reads := &checkedWorkspace{workspace: ws}
	stop := func() error {
		if reads.stopped {
			return lithe.ErrCancelled
		}
		return cancelled()
	}
	data := load(reads, ctx, stop)
	if err := stop(); err != nil {
		return result{}, err
	}
	for _, d := range data.Rows {
		if d.Lookup != key || d.Reason != "" {
			continue
		}
		url := "https://registry.npmjs.org/" + strings.ReplaceAll(d.Name, "/", "%2F") + "/latest"
		if d.Source == "go.mod" {
			path, err := module.EscapePath(d.Name)
			if err != nil {
				return outcome("unsupported"), nil
			}
			url = "https://proxy.golang.org/" + path + "/@v/list"
		}
		raw, err := net.Request(ctx, map[string]any{"method": "GET", "url": url, "timeoutMilliseconds": 5000, "maximumResponseBytes": responseLimit})
		if stop := cancelled(); stop != nil {
			return result{}, stop
		}
		if err != nil {
			if errors.Is(err, lithe.ErrCancelled) {
				return result{}, lithe.ErrCancelled
			}
			switch hostCode(err) {
			case "plugin.host.cancelled":
				return result{}, lithe.ErrCancelled
			case "plugin.host.permissionDenied":
				return outcome("denied"), nil
			case "plugin.host.timeout", "plugin.host.failed", "plugin.host.unavailable", "plugin.host.remoteDisconnected":
				return outcome("offline"), nil
			default:
				return outcome("failed"), nil
			}
		}
		return interpret(d, raw), nil
	}
	return outcome("stale"), nil
}

func hostCode(err error) string {
	var coded interface{ Code() string }
	if errors.As(err, &coded) {
		return coded.Code()
	}
	return ""
}

func interpret(d declaration, raw json.RawMessage) result {
	var reply struct {
		Status   int
		Encoding string
		Body     *string
	}
	if json.Unmarshal(raw, &reply) != nil {
		return outcome("failed")
	}
	switch reply.Status {
	case 404, 410:
		return outcome("notFound")
	case 401, 403:
		return outcome("denied")
	case 200:
	default:
		return outcome("failed")
	}
	if reply.Encoding != "utf8" || reply.Body == nil || len(*reply.Body) > responseLimit {
		return outcome("failed")
	}
	latest := ""
	if d.Source == "package.json" {
		var pkg struct{ Name, Version string }
		if json.Unmarshal([]byte(*reply.Body), &pkg) != nil || pkg.Name != d.Name || !npmVersion(pkg.Version) {
			return outcome("failed")
		}
		if semver.Prerelease("v"+pkg.Version) == "" {
			latest = pkg.Version
		}
	} else {
		for line := range strings.SplitSeq(*reply.Body, "\n") {
			v := strings.TrimSuffix(line, "\r")
			if v == "" {
				continue
			}
			if len(v) > 256 || module.CanonicalVersion(v) != v {
				return outcome("failed")
			}
			if module.Check(d.Name, v) == nil && semver.Prerelease(v) == "" && semver.Compare(v, latest) > 0 {
				latest = v
			}
		}
	}
	if latest == "" {
		return outcome("unknown")
	}
	return recommend(d, latest)
}
