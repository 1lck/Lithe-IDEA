package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestIDEAPIRunHelperProcess is the self-contained subprocess started by
// process.executable run configurations in these tests, so every case runs
// deterministically without depending on external tools or concrete plugins.
func TestIDEAPIRunHelperProcess(t *testing.T) {
	mode := os.Getenv("LITHE_TEST_IDE_API_RUN_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "paged":
		runNumber := 1
		if counterPath := os.Getenv("LITHE_TEST_IDE_API_RUN_COUNTER"); counterPath != "" {
			if data, err := os.ReadFile(counterPath); err == nil {
				if parsed, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
					runNumber = parsed + 1
				}
			}
			if err := os.WriteFile(counterPath, []byte(strconv.Itoa(runNumber)), 0o600); err != nil {
				fmt.Fprintf(os.Stderr, "write counter: %v\n", err)
				os.Exit(2)
			}
		}
		fmt.Printf("run-%d\n", runNumber)
		for i := 0; i < 2000; i++ {
			fmt.Printf("%04d run-line %s\n", i, strings.Repeat("é", 20))
		}
		os.Exit(0)
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		fmt.Println("ready")
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		os.Exit(0)
	case "exit-fail":
		fmt.Println("failing-run")
		os.Exit(7)
	case "quick":
		fmt.Println("quick-run-ok")
		os.Exit(0)
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode %q\n", mode)
		os.Exit(3)
	}
}

// planBlockingRunKernel wraps testKernel so CreateRunLaunchPlan signals when
// preparation begins and blocks until its context ends.
type planBlockingRunKernel struct {
	*testKernel
	planning chan struct{}
}

func (k *planBlockingRunKernel) CreateRunLaunchPlan(ctx context.Context, _, _, _ string) (core.RunLaunchPlan, error) {
	k.planning <- struct{}{}
	<-ctx.Done()
	return core.RunLaunchPlan{}, ctx.Err()
}

func ideAPIRunExecutableConfig(id, name, category, program string, args []string, env map[string]string, allowMultiple bool) map[string]any {
	entry := map[string]any{
		"id":         id,
		"name":       name,
		"provider":   runProviderExecutable,
		"confidence": "declared",
		"extensions": map[string]any{
			"process": map[string]any{"program": program},
		},
	}
	if category != "" {
		entry["category"] = category
	}
	if len(args) > 0 {
		entry["args"] = args
	}
	if len(env) > 0 {
		entry["env"] = env
	}
	if allowMultiple {
		entry["allowMultipleInstances"] = true
	}
	return entry
}

func writeIDEAPIRunConfigs(t *testing.T, root, file string, configurations ...map[string]any) {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"version":        2,
		"configurations": configurations,
	})
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(root, ".lithe", "run")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, file), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func openIDEAPIRunProject(t *testing.T, root string) (*harness, *project, *ideAPIConnection) {
	t.Helper()
	temporary := t.TempDir()
	for _, variable := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(variable, temporary)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitStateWithin(t, h, 10*time.Second, "the project's build detection", func() bool { return !p.build.loading })
	h.settle()
	since := p.runConfigs.generation
	h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
	awaitRunConfigsAfter(t, h, p, since)
	if p.runConfigs.failure != "" {
		t.Fatalf("run configurations failed: %s", p.runConfigs.failure)
	}
	h.settle()
	return h, p, &ideAPIConnection{
		workspaceKey: p.root,
		permissions:  core.IDEPermissions{Configure: true, Execute: true},
	}
}

func ideAPIIntValue(t *testing.T, raw any) (int, bool) {
	t.Helper()
	if raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	default:
		t.Fatalf("unexpected exitCode type %T (%#v)", raw, raw)
		return 0, false
	}
}

func cleanupIDEAPIRunProcess(t *testing.T, h *harness, p *project) {
	t.Helper()
	t.Cleanup(func() {
		if h == nil || h.app == nil || p == nil {
			return
		}
		stopped := false
		h.app.post(func(a *App) {
			if p.build.active() {
				a.stopRunsForProject(p)
				a.stopBuildOperation(p)
			}
			stopped = true
		})
		awaitStateWithin(t, h, 10*time.Second, "run cleanup stop dispatch", func() bool { return stopped })
		awaitStateWithin(t, h, 10*time.Second, "running operations to stop", func() bool { return !p.build.active() })
	})
}

func TestIDEAPIRunListReportsReadinessAndNeverDisclosesSecrets(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p, conn := ideAPIProject(t, h)
	awaitStateWithin(t, h, 10*time.Second, "initial run configurations to settle", func() bool { return !p.runConfigs.loading })

	buildRef := json.RawMessage(`{"pluginID":"dev.lithe.test.builder","buildSystemID":"builder","root":".","run":"serve","projectID":"app","targetID":"bin"}`)
	h.app.post(func(*App) {
		p.build.instances = []buildInstance{{
			BuildInstance: core.BuildInstance{
				ID:            "builder",
				PluginID:      "dev.lithe.test.builder",
				BuildSystemID: "builder",
				DisplayName:   "Builder",
				Root:          ".",
			},
			PluginID:    "dev.lithe.test.builder",
			modelLoaded: false,
		}}
		p.runConfigs.loading = true
		p.runConfigs.list = []core.RunConfiguration{
			{
				ID:       "user:app",
				Name:     "App",
				Provider: runProviderExecutable,
				Category: "project",
				Args:     []string{"--password=secret-arg-99"},
				Env:      map[string]string{"API_SECRET": "top-secret-token-42"},
			},
			{
				ID:           "user:unavailable",
				Name:         "Unavailable",
				Provider:     runProviderExecutable,
				Category:     "project",
				Availability: &core.RunAvailability{Status: "unavailable", Code: "missingWorkingDirectory", Message: "missing"},
			},
			{
				ID:         "build:srv",
				Name:       "Serve",
				Provider:   "build.provider",
				Category:   "infrastructure",
				Extensions: map[string]json.RawMessage{"build": buildRef},
			},
			{
				ID:       "user:unknown",
				Name:     "Unknown",
				Provider: "other.unknown",
			},
		}
	})

	whileLoading := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_list", nil))
	if whileLoading["loading"] != true {
		t.Fatalf("loading = %v, want true", whileLoading["loading"])
	}
	encoded, err := json.Marshal(whileLoading)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-arg-99", "top-secret-token-42", "API_SECRET"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("lithe_run_list leaked secret %q in %s", secret, encoded)
		}
	}
	configs, ok := whileLoading["configurations"].([]map[string]any)
	if !ok || len(configs) != 4 {
		t.Fatalf("configurations = %#v, want 4 entries", whileLoading["configurations"])
	}
	wantReady := []bool{true, false, false, false}
	for i, cfg := range configs {
		if len(cfg) != 4 {
			t.Fatalf("entry %d has %d fields (%#v), want only 4 public fields", i, len(cfg), cfg)
		}
		if _, hasID := cfg["configurationID"]; !hasID {
			t.Fatalf("entry %d missing configurationID: %#v", i, cfg)
		}
		if _, hasName := cfg["name"]; !hasName {
			t.Fatalf("entry %d missing name: %#v", i, cfg)
		}
		if _, hasCategory := cfg["category"]; !hasCategory {
			t.Fatalf("entry %d missing category: %#v", i, cfg)
		}
		if cfg["ready"] != wantReady[i] {
			t.Fatalf("entry %d (%v) ready = %v, want %v", i, cfg["configurationID"], cfg["ready"], wantReady[i])
		}
	}

	h.app.post(func(*App) {
		p.runConfigs.loading = false
		p.build.instances[0].modelLoaded = true
	})
	afterLoad := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_list", nil))
	if afterLoad["loading"] != false {
		t.Fatalf("loading = %v, want false", afterLoad["loading"])
	}
	afterConfigs := afterLoad["configurations"].([]map[string]any)
	if afterConfigs[2]["ready"] != true {
		t.Fatalf("build provider ready after modelLoaded = %v, want true", afterConfigs[2]["ready"])
	}

	exposure := ideAPIToolExposure(false)
	readOnly, err := h.app.kernel.IDEHostValidate(context.Background(), "lithe_run_list", map[string]any{}, core.IDEPermissions{}, exposure)
	if err != nil || !readOnly.OK || readOnly.Mutation {
		t.Fatalf("validate lithe_run_list = %#v, %v", readOnly, err)
	}
	for _, tc := range []struct {
		tool         string
		args         map[string]any
		wantMutation bool
	}{
		{"lithe_run_start", map[string]any{"configurationID": "user:app"}, true},
		{"lithe_run_restart", map[string]any{"operationID": "ide-run-000000000000-1"}, true},
		// Core marks lithe_operation_stop non-mutating so stop calls are never blocked behind
		// an active mutation slot while still requiring Execute permission.
		{"lithe_operation_stop", map[string]any{"operationID": "ide-run-000000000000-1"}, false},
	} {
		denied, err := h.app.kernel.IDEHostValidate(context.Background(), tc.tool, tc.args, core.IDEPermissions{}, exposure)
		if err != nil || denied.OK || denied.Error == nil || denied.Error.Code != "PERMISSION_DENIED" {
			t.Fatalf("validate %s without execute = %#v, %v", tc.tool, denied, err)
		}
		allowed, err := h.app.kernel.IDEHostValidate(context.Background(), tc.tool, tc.args, core.IDEPermissions{Execute: true}, exposure)
		if err != nil || !allowed.OK || allowed.Mutation != tc.wantMutation {
			t.Fatalf("validate %s with execute = %#v (want mutation=%v), %v", tc.tool, allowed, tc.wantMutation, err)
		}
	}
}

func TestIDEAPIRunStartOutputPagingRestartAndExpiration(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	counterFile := filepath.Join(t.TempDir(), "counter.txt")
	writeIDEAPIRunConfigs(t, root, "local.yaml",
		ideAPIRunExecutableConfig("user:paged", "Paged", "project", executable,
			[]string{"-test.run=^TestIDEAPIRunHelperProcess$"},
			map[string]string{
				"LITHE_TEST_IDE_API_RUN_MODE":    "paged",
				"LITHE_TEST_IDE_API_RUN_COUNTER": counterFile,
			}, false),
		ideAPIRunExecutableConfig("user:infra", "Infra", "infrastructure", executable,
			[]string{"-test.run=^TestIDEAPIRunHelperProcess$"},
			map[string]string{"LITHE_TEST_IDE_API_RUN_MODE": "quick"}, false),
	)

	h, p, conn := openIDEAPIRunProject(t, root)
	cleanupIDEAPIRunProcess(t, h, p)

	listed := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_list", nil))
	configs := listed["configurations"].([]map[string]any)
	// Core omits category when it is "project" so existing documents stay unchanged, and
	// preserves "infrastructure" when set.
	if len(configs) != 2 ||
		configs[0]["configurationID"] != "user:infra" || configs[0]["category"] != "infrastructure" || configs[0]["ready"] != true ||
		configs[1]["configurationID"] != "user:paged" || configs[1]["category"] != "" || configs[1]["ready"] != true {
		t.Fatalf("lithe_run_list = %#v", listed)
	}

	started := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_start", map[string]any{"configurationID": "user:paged"}))
	firstID, _ := started["operationID"].(string)
	if !strings.HasPrefix(firstID, "ide-run-") || (started["state"] != "running" && started["state"] != "completed") {
		t.Fatalf("lithe_run_start = %#v", started)
	}
	awaitStateWithin(t, h, 10*time.Second, "first run completion", func() bool {
		return p.ideAPI.current != nil && p.ideAPI.current.ID == firstID && p.ideAPI.current.State == "completed" && !p.build.active()
	})

	ops := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operations_list", nil))["operations"].([]map[string]any)
	if len(ops) != 1 || ops[0]["operationID"] != firstID || ops[0]["configurationID"] != "user:paged" || ops[0]["state"] != "completed" {
		t.Fatalf("operations = %#v", ops)
	}
	if code, ok := ideAPIIntValue(t, ops[0]["exitCode"]); !ok || code != 0 {
		t.Fatalf("exitCode = %#v, want 0", ops[0]["exitCode"])
	}

	var wantBody strings.Builder
	for i := 0; i < 2000; i++ {
		wantBody.WriteString(fmt.Sprintf("%04d run-line %s\n", i, strings.Repeat("é", 20)))
	}
	readPaged := func(opID, initialCursor string) (string, string, string, bool) {
		t.Helper()
		var joined strings.Builder
		cursor, page1Cursor, finalCursor := initialCursor, "", ""
		firstReset := false
		for pageNum := 1; ; pageNum++ {
			args := map[string]any{"operationID": opID}
			if cursor != "" {
				args["cursor"] = cursor
			}
			page := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operation_output", args))
			if code := ideAPIFailureCode(page); code != "" {
				t.Fatalf("lithe_operation_output(%s, page %d) failed: %#v", opID, pageNum, page)
			}
			text, _ := page["output"].(string)
			if len(text) == 0 || len(text) > 32<<10 || !utf8.ValidString(text) {
				t.Fatalf("page %d invalid chunk: len=%d validUTF8=%v", pageNum, len(text), utf8.ValidString(text))
			}
			reset, _ := page["reset"].(bool)
			if pageNum == 1 {
				firstReset = reset
			} else if reset {
				t.Fatalf("page %d unexpectedly reset cursor", pageNum)
			}
			joined.WriteString(text)
			cursor, _ = page["nextCursor"].(string)
			if pageNum == 1 {
				page1Cursor = cursor
			}
			if page["hasMore"] != true {
				if pageNum < 2 {
					t.Fatalf("expected >= 2 pages for %d bytes, got %d", joined.Len(), pageNum)
				}
				finalCursor = cursor
				break
			}
			if pageNum > 16 {
				t.Fatalf("output paging exceeded bound (%d pages)", pageNum)
			}
		}
		return joined.String(), page1Cursor, finalCursor, firstReset
	}

	run1Text, page1Cursor, endCursor, firstReset := readPaged(firstID, "")
	if firstReset {
		t.Fatalf("initial read should not report reset=true")
	}
	if run1Text != "run-1\n"+wantBody.String() {
		t.Fatalf("run-1 output mismatch: got %d bytes, prefix %q", len(run1Text), run1Text[:min(len(run1Text), 40)])
	}
	endPage := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operation_output", map[string]any{"operationID": firstID, "cursor": endCursor}))
	if endPage["output"] != "" || endPage["hasMore"] != false || endPage["nextCursor"] != endCursor || endPage["reset"] != false {
		t.Fatalf("read at end = %#v", endPage)
	}

	restarted := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_restart", map[string]any{"operationID": firstID}))
	secondID, _ := restarted["operationID"].(string)
	if secondID == "" || secondID == firstID || !strings.HasPrefix(secondID, "ide-run-") {
		t.Fatalf("lithe_run_restart = %#v (first=%s)", restarted, firstID)
	}
	awaitStateWithin(t, h, 10*time.Second, "second run completion", func() bool {
		return p.ideAPI.current != nil && p.ideAPI.current.ID == secondID && p.ideAPI.current.State == "completed" && !p.build.active()
	})

	for _, tool := range []string{"lithe_operation_output", "lithe_operation_stop", "lithe_run_restart"} {
		if code := ideAPIFailureCode(ideAPICall(t, h, conn, tool, map[string]any{"operationID": firstID})); code != "OPERATION_EXPIRED" {
			t.Fatalf("%s(%s) = %q, want OPERATION_EXPIRED", tool, firstID, code)
		}
	}

	run2Text, _, _, secondReset := readPaged(secondID, page1Cursor)
	if !secondReset {
		t.Fatalf("reading run-2 with run-1 cursor did not report reset=true")
	}
	if run2Text != "run-2\n"+wantBody.String() {
		t.Fatalf("run-2 output mismatch after cursor reset: got %d bytes, prefix %q", len(run2Text), run2Text[:min(len(run2Text), 40)])
	}

	// Reopening the same project expires all IDs from the previous session.
	h2, _, conn2 := openIDEAPIRunProject(t, root)
	for _, tool := range []string{"lithe_operation_output", "lithe_operation_stop", "lithe_run_restart"} {
		if code := ideAPIFailureCode(ideAPICall(t, h2, conn2, tool, map[string]any{"operationID": secondID})); code != "OPERATION_EXPIRED" {
			t.Fatalf("after reopen, %s(%s) = %q, want OPERATION_EXPIRED", tool, secondID, code)
		}
	}
	otherConn := &ideAPIConnection{workspaceKey: t.TempDir(), permissions: core.IDEPermissions{Execute: true}}
	if code := ideAPIFailureCode(ideAPICall(t, h2, otherConn, "lithe_run_list", nil)); code != "WORKSPACE_CLOSED" {
		t.Fatalf("mismatched workspace lithe_run_list = %q, want WORKSPACE_CLOSED", code)
	}
}

func TestIDEAPIRunStopWhileRunningRefusesRestartUntilStopped(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeIDEAPIRunConfigs(t, root, "local.yaml",
		ideAPIRunExecutableConfig("user:serve", "Serve", "infrastructure", executable,
			[]string{"-test.run=^TestIDEAPIRunHelperProcess$"},
			map[string]string{"LITHE_TEST_IDE_API_RUN_MODE": "serve"}, false),
	)

	h, p, conn := openIDEAPIRunProject(t, root)
	cleanupIDEAPIRunProcess(t, h, p)

	started := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_start", map[string]any{"configurationID": "user:serve"}))
	firstID, _ := started["operationID"].(string)
	if !strings.HasPrefix(firstID, "ide-run-") || started["state"] != "running" {
		t.Fatalf("lithe_run_start = %#v", started)
	}
	awaitStateWithin(t, h, 10*time.Second, "serve ready output", func() bool {
		return p.ideAPI.current != nil && strings.Contains(p.ideAPI.current.output.all(), "ready\n")
	})

	if code := ideAPIFailureCode(ideAPICall(t, h, conn, "lithe_run_start", map[string]any{"configurationID": "user:serve"})); code != "BUSY" {
		t.Fatalf("second start while running = %q, want BUSY", code)
	}
	if code := ideAPIFailureCode(ideAPICall(t, h, conn, "lithe_run_restart", map[string]any{"operationID": firstID})); code != "BUSY" {
		t.Fatalf("restart while running = %q, want BUSY", code)
	}
	if p.ideAPI.current == nil || p.ideAPI.current.ID != firstID {
		t.Fatalf("refused start/restart replaced active operation %+v", p.ideAPI.current)
	}
	ops := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operations_list", nil))["operations"].([]map[string]any)
	if len(ops) != 1 || ops[0]["operationID"] != firstID || ops[0]["state"] != "running" || ops[0]["exitCode"] != nil || ops[0]["configurationID"] != "user:serve" {
		t.Fatalf("operations while running = %#v", ops)
	}

	stopped := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operation_stop", map[string]any{"operationID": firstID}))
	if stopped["operationID"] != firstID || (stopped["state"] != "stopping" && stopped["state"] != "cancelled") {
		t.Fatalf("lithe_operation_stop = %#v", stopped)
	}
	awaitStateWithin(t, h, 10*time.Second, "serve cancellation", func() bool {
		return p.ideAPI.current != nil && p.ideAPI.current.ID == firstID && p.ideAPI.current.State == "cancelled" && !p.build.active()
	})

	output := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operation_output", map[string]any{"operationID": firstID}))
	if output["state"] != "cancelled" || output["exitCode"] != nil || !strings.Contains(fmt.Sprint(output["output"]), "ready\n") {
		t.Fatalf("cancelled output = %#v", output)
	}
	if again := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operation_stop", map[string]any{"operationID": firstID})); again["state"] != "cancelled" {
		t.Fatalf("idempotent stop = %#v", again)
	}

	restarted := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_restart", map[string]any{"operationID": firstID}))
	secondID, _ := restarted["operationID"].(string)
	if !strings.HasPrefix(secondID, "ide-run-") || secondID == firstID || restarted["state"] != "running" {
		t.Fatalf("lithe_run_restart = %#v", restarted)
	}
	awaitStateWithin(t, h, 10*time.Second, "restarted serve ready output", func() bool {
		return p.ideAPI.current != nil && p.ideAPI.current.ID == secondID && strings.Contains(p.ideAPI.current.output.all(), "ready\n")
	})
	if code := ideAPIFailureCode(ideAPICall(t, h, conn, "lithe_run_restart", map[string]any{"operationID": firstID})); code != "OPERATION_EXPIRED" {
		t.Fatalf("restarting expired ID = %q, want OPERATION_EXPIRED", code)
	}

	ideAPICall(t, h, conn, "lithe_operation_stop", map[string]any{"operationID": secondID})
	awaitStateWithin(t, h, 10*time.Second, "restarted serve cancellation", func() bool {
		return p.ideAPI.current != nil && p.ideAPI.current.ID == secondID && p.ideAPI.current.State == "cancelled" && !p.build.active()
	})
}

func TestIDEAPIRunFailuresRefusalsAndNonZeroExit(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	missingBinary := filepath.Join(root, "no-such-binary")
	writeIDEAPIRunConfigs(t, root, "local.yaml",
		ideAPIRunExecutableConfig("user:missing", "Missing", "project", missingBinary, nil, nil, false),
		ideAPIRunExecutableConfig("user:fail", "Fail", "project", executable,
			[]string{"-test.run=^TestIDEAPIRunHelperProcess$"},
			map[string]string{"LITHE_TEST_IDE_API_RUN_MODE": "exit-fail"}, false),
	)

	h, p, conn := openIDEAPIRunProject(t, root)
	cleanupIDEAPIRunProcess(t, h, p)

	// Invalid arguments at dispatch.
	for _, tc := range []struct {
		tool string
		raw  json.RawMessage
	}{
		{"lithe_run_start", json.RawMessage(`{}`)},
		{"lithe_run_start", json.RawMessage(`{bad`)},
		{"lithe_run_restart", json.RawMessage(`{}`)},
		{"lithe_run_restart", json.RawMessage(`{bad`)},
	} {
		if code := ideAPIFailureCode(h.app.ideAPIDispatch(context.Background(), conn, tc.tool, tc.raw)); code != "INVALID_ARGUMENTS" {
			t.Fatalf("%s(%s) = %q, want INVALID_ARGUMENTS", tc.tool, tc.raw, code)
		}
	}

	// Refused starts reserve nothing.
	buildRef := json.RawMessage(`{"pluginID":"dev.lithe.test.builder","buildSystemID":"builder","root":".","run":"serve","projectID":"app","targetID":"bin"}`)
	h.app.post(func(*App) {
		p.runConfigs.list = append(p.runConfigs.list,
			core.RunConfiguration{
				ID:           "user:unavailable",
				Name:         "Unavailable",
				Provider:     runProviderExecutable,
				Availability: &core.RunAvailability{Status: "unavailable", Code: "missingWorkingDirectory", Message: "missing"},
			},
			core.RunConfiguration{
				ID:         "build:unloaded",
				Name:       "Unloaded",
				Provider:   "build.provider",
				Extensions: map[string]json.RawMessage{"build": buildRef},
			},
			core.RunConfiguration{
				ID:       "user:unsupported",
				Name:     "Unsupported",
				Provider: "other.unknown",
			},
		)
	})
	for _, tc := range []struct {
		id   string
		want string
	}{
		{"user:nonexistent", "NOT_FOUND"},
		{"user:unavailable", "NOT_READY"},
		{"build:unloaded", "NOT_READY"},
		{"user:unsupported", "NOT_SUPPORTED"},
	} {
		if code := ideAPIFailureCode(ideAPICall(t, h, conn, "lithe_run_start", map[string]any{"configurationID": tc.id})); code != tc.want {
			t.Fatalf("start %s = %q, want %q", tc.id, code, tc.want)
		}
	}
	if p.ideAPI.current != nil {
		t.Fatalf("refused starts recorded %+v", p.ideAPI.current)
	}

	// Direct check of ideAPIRefusal mapping.
	if code := ideAPIFailureCode(ideAPIRefusal(refuseBuild(refusalBusy, "busy now"))); code != "BUSY" {
		t.Fatalf("ideAPIRefusal(*buildRefusal) = %q, want BUSY", code)
	}
	if code := ideAPIFailureCode(ideAPIRefusal(errors.New("plain failure"))); code != "OPERATION_FAILED" {
		t.Fatalf("ideAPIRefusal(error) = %q, want OPERATION_FAILED", code)
	}

	// Restart refusals for unknown and build operations.
	if code := ideAPIFailureCode(ideAPICall(t, h, conn, "lithe_run_restart", map[string]any{"operationID": "operation-unknown"})); code != "NOT_FOUND" {
		t.Fatalf("unknown restart = %q, want NOT_FOUND", code)
	}
	var buildOpID string
	h.app.post(func(*App) { buildOpID = p.recordIDEOperation("build", "Builder: build", "").ID })
	awaitStateWithin(t, h, 10*time.Second, "recorded build operation", func() bool { return buildOpID != "" })
	if code := ideAPIFailureCode(ideAPICall(t, h, conn, "lithe_run_restart", map[string]any{"operationID": buildOpID})); code != "NOT_AVAILABLE" {
		t.Fatalf("build restart = %q, want NOT_AVAILABLE", code)
	}

	// Launch failure before process start produces LAUNCH_FAILED and settles as failed without exitCode.
	launchFail := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_start", map[string]any{"configurationID": "user:missing"}))
	if code := ideAPIFailureCode(launchFail); code != "LAUNCH_FAILED" {
		t.Fatalf("missing executable start = %#v, want LAUNCH_FAILED", launchFail)
	}
	if p.ideAPI.current == nil || p.ideAPI.current.State != "failed" || p.ideAPI.current.ExitCode != nil || p.ideAPI.current.ConfigurationID != "user:missing" {
		t.Fatalf("settled launch failure = %+v", p.ideAPI.current)
	}

	// Non-zero exit settles as failed with its numeric exit code.
	nonZero := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_run_start", map[string]any{"configurationID": "user:fail"}))
	failOpID, _ := nonZero["operationID"].(string)
	if !strings.HasPrefix(failOpID, "ide-run-") {
		t.Fatalf("non-zero exit start = %#v", nonZero)
	}
	awaitStateWithin(t, h, 10*time.Second, "non-zero exit run completion", func() bool {
		return p.ideAPI.current != nil && p.ideAPI.current.ID == failOpID && p.ideAPI.current.State == "failed" && !p.build.active()
	})
	ops := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operations_list", nil))["operations"].([]map[string]any)
	if len(ops) != 1 || ops[0]["operationID"] != failOpID || ops[0]["state"] != "failed" {
		t.Fatalf("operations after exit-fail = %#v", ops)
	}
	if code, ok := ideAPIIntValue(t, ops[0]["exitCode"]); !ok || code != 7 {
		t.Fatalf("exitCode = %#v, want 7", ops[0]["exitCode"])
	}
	output := ideAPIObject(t, ideAPICall(t, h, conn, "lithe_operation_output", map[string]any{"operationID": failOpID}))
	if output["state"] != "failed" || !strings.Contains(fmt.Sprint(output["output"]), "failing-run\n") {
		t.Fatalf("output after exit-fail = %#v", output)
	}
	if code, ok := ideAPIIntValue(t, output["exitCode"]); !ok || code != 7 {
		t.Fatalf("output exitCode = %#v, want 7", output["exitCode"])
	}

	// Blocked CreateRunLaunchPlan returns TIMEOUT when the caller context cancels during launch wait.
	blockingKernel := &planBlockingRunKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		planning:   make(chan struct{}, 2),
	}
	bh := newHarness(t, blockingKernel)
	broot := t.TempDir()
	writeIDEAPIRunConfigs(t, broot, "local.yaml",
		ideAPIRunExecutableConfig("user:slow", "Slow", "project", executable, nil, nil, false),
	)
	temporary := t.TempDir()
	for _, variable := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(variable, temporary)
	}
	bh.open(broot)
	bp := bh.app.project
	cleanupIDEAPIRunProcess(t, bh, bp)
	awaitStateWithin(t, bh, 10*time.Second, "blocking project build detection", func() bool { return !bp.build.loading })
	bh.settle()
	bsince := bp.runConfigs.generation
	bh.app.post(func(a *App) { a.refreshRunConfigurations(bp) })
	awaitRunConfigsAfter(t, bh, bp, bsince)
	bh.settle()
	bconn := &ideAPIConnection{workspaceKey: bp.root, permissions: core.IDEPermissions{Execute: true}}

	callCtx, cancelCall := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelCall()
	answerCh := make(chan any, 1)
	go func() {
		raw, _ := json.Marshal(map[string]any{"configurationID": "user:slow"})
		answerCh <- bh.app.ideAPIDispatch(callCtx, bconn, "lithe_run_start", raw)
	}()
	awaitValueWithin(t, bh, 10*time.Second, blockingKernel.planning, "CreateRunLaunchPlan")
	cancelCall()
	slowResult := awaitValueWithin(t, bh, 10*time.Second, answerCh, "cancelled launch wait answer")
	if code := ideAPIFailureCode(slowResult); code != "TIMEOUT" {
		t.Fatalf("cancelled launch wait = %#v, want TIMEOUT", slowResult)
	}

	opsPreparing := ideAPIObject(t, ideAPICall(t, bh, bconn, "lithe_operations_list", nil))["operations"].([]map[string]any)
	if len(opsPreparing) != 1 || opsPreparing[0]["state"] != "preparing" || opsPreparing[0]["configurationID"] != "user:slow" {
		t.Fatalf("operations while preparing = %#v", opsPreparing)
	}
	slowID, _ := opsPreparing[0]["operationID"].(string)
	stopped := ideAPIObject(t, ideAPICall(t, bh, bconn, "lithe_operation_stop", map[string]any{"operationID": slowID}))
	if stopped["state"] != "stopping" && stopped["state"] != "cancelled" {
		t.Fatalf("stop preparing run = %#v", stopped)
	}
	awaitStateWithin(t, bh, 10*time.Second, "cancelled preparing run", func() bool {
		return bp.ideAPI.current != nil && bp.ideAPI.current.ID == slowID && bp.ideAPI.current.State == "cancelled" && !bp.build.active()
	})
}

func TestIDEAPIRunFlowThroughStdioHelper(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeIDEAPIRunConfigs(t, root, "local.yaml",
		ideAPIRunExecutableConfig("user:quick", "Quick", "project", executable,
			[]string{"-test.run=^TestIDEAPIRunHelperProcess$"},
			map[string]string{"LITHE_TEST_IDE_API_RUN_MODE": "quick"}, false),
	)

	h, p, _ := openIDEAPIRunProject(t, root)
	cleanupIDEAPIRunProcess(t, h, p)

	helper, err := h.app.ideAPIHelperPath()
	if err != nil {
		t.Fatalf("locate staged helper (run with desktop-go.sh): %v", err)
	}
	configuration, err := h.app.ideAPIEnable(p, core.IDEPermissions{Execute: true}, helper)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.app.ideAPIDisable(p) })

	var config struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(configuration, &config); err != nil {
		t.Fatal(err)
	}
	server := config.Servers["lithe"]
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, server.Command, server.Args...)
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		cancel()
		_ = cmd.Wait()
	}()

	in, out := json.NewEncoder(stdin), json.NewDecoder(stdout)
	id := 0
	request := func(method string, params any) json.RawMessage {
		t.Helper()
		id++
		if err := in.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			ID     int
			Result json.RawMessage
			Error  json.RawMessage
		}
		decoded := make(chan error, 1)
		go func() { decoded <- out.Decode(&reply) }()
		if err := awaitValueWithin(t, h, 10*time.Second, decoded, method+" reply"); err != nil {
			t.Fatalf("%s reply: %v (session: %v)", method, err, ctx.Err())
		}
		if reply.ID != id || len(reply.Result) == 0 {
			t.Fatalf("%s: expected reply %d, got %d, error %s", method, id, reply.ID, reply.Error)
		}
		return reply.Result
	}
	callTool := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		raw := request("tools/call", map[string]any{"name": tool, "arguments": args})
		var response struct {
			IsError           bool           `json:"isError"`
			StructuredContent map[string]any `json:"structuredContent"`
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatalf("decode %s response %s: %v", tool, raw, err)
		}
		if response.IsError {
			t.Fatalf("%s returned MCP error: %s", tool, raw)
		}
		return response.StructuredContent
	}

	request("initialize", map[string]any{
		"protocolVersion": "2025-11-25",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "workbench-run-test", "version": "1"},
	})
	if err := in.Encode(map[string]string{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		t.Fatal(err)
	}

	list := callTool("lithe_run_list", map[string]any{})
	rawConfigs, ok := list["configurations"].([]any)
	if !ok || len(rawConfigs) != 1 {
		t.Fatalf("mcp lithe_run_list = %#v", list)
	}
	firstCfg := rawConfigs[0].(map[string]any)
	if firstCfg["configurationID"] != "user:quick" || firstCfg["ready"] != true {
		t.Fatalf("mcp first configuration = %#v", firstCfg)
	}

	started := callTool("lithe_run_start", map[string]any{"configurationID": "user:quick"})
	opID, _ := started["operationID"].(string)
	if !strings.HasPrefix(opID, "ide-run-") {
		t.Fatalf("mcp lithe_run_start = %#v", started)
	}
	awaitStateWithin(t, h, 10*time.Second, "quick run completion", func() bool {
		return p.ideAPI.current != nil && p.ideAPI.current.ID == opID && p.ideAPI.current.State == "completed" && !p.build.active()
	})

	ops := callTool("lithe_operations_list", map[string]any{})
	rawOps, ok := ops["operations"].([]any)
	if !ok || len(rawOps) != 1 {
		t.Fatalf("mcp lithe_operations_list = %#v", ops)
	}
	opEntry := rawOps[0].(map[string]any)
	if opEntry["operationID"] != opID || opEntry["state"] != "completed" || opEntry["configurationID"] != "user:quick" {
		t.Fatalf("mcp operation entry = %#v", opEntry)
	}
	if code, ok := ideAPIIntValue(t, opEntry["exitCode"]); !ok || code != 0 {
		t.Fatalf("mcp exitCode = %#v, want 0", opEntry["exitCode"])
	}

	outPage := callTool("lithe_operation_output", map[string]any{"operationID": opID})
	if outPage["state"] != "completed" || outPage["hasMore"] != false || outPage["reset"] != false || !strings.Contains(fmt.Sprint(outPage["output"]), "quick-run-ok\n") {
		t.Fatalf("mcp lithe_operation_output = %#v", outPage)
	}
}
