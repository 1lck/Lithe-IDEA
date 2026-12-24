package core

import (
	"context"
	"encoding/json"
)

// DeclarativeExecutable names how a declarative executionProviders entry starts
// its command: either a bare Command resolved on PATH / plugin command store, or
// a host-owned Toolchain ID resolved through the toolchain layer. Exactly one
// field is set.
type DeclarativeExecutable struct {
	Command   string `json:"command,omitempty"`
	Toolchain string `json:"toolchain,omitempty"`
}

// DeclarativeRunPlanRequest asks Core to expand a plugin's executionProviders[].run
// template for one workspace-relative file.
type DeclarativeRunPlanRequest struct {
	RelativeFilePath string   `json:"relativeFilePath"`
	Arguments        []string `json:"arguments,omitempty"`
}

// DeclarativeRunPlan is the argv launch plan Core expanded from a declarative
// run template. WorkingDirectory is relative to the workspace root.
type DeclarativeRunPlan struct {
	Executable       DeclarativeExecutable `json:"executable"`
	Arguments        []string              `json:"arguments"`
	WorkingDirectory string                `json:"workingDirectory"`
}

// DeclarativeTestDiscoveryRequest supplies the visible workspace-relative files
// to Core's declarative test discovery rule.
type DeclarativeTestDiscoveryRequest struct {
	RelativeProjectFilePaths []string `json:"relativeProjectFilePaths"`
}

// DeclarativeDiscoveredTest is one workspace or file test item returned by
// plugins.declarative.discoverTests.
type DeclarativeDiscoveredTest struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	Kind             string `json:"kind"`
	RelativeFilePath string `json:"relativeFilePath,omitempty"`
}

// DeclarativeTestScope selects the workspace, one file, or one test case in
// plugins.declarative.testPlan.
type DeclarativeTestScope struct {
	Kind             string `json:"kind"`
	RelativeFilePath string `json:"relativeFilePath,omitempty"`
	Identifier       string `json:"identifier,omitempty"`
}

// DeclarativeTestPlanRequest asks Core to expand a plugin's executionProviders[].test
// template for Scope against the workspace's relative file paths.
type DeclarativeTestPlanRequest struct {
	Scope                    DeclarativeTestScope `json:"scope"`
	RelativeProjectFilePaths []string             `json:"relativeProjectFilePaths"`
}

// DeclarativeTestPlan is the argv test plan Core expanded from a declarative
// test template.
type DeclarativeTestPlan struct {
	Label            string                `json:"label"`
	FrameworkID      string                `json:"frameworkID"`
	Executable       DeclarativeExecutable `json:"executable"`
	Arguments        []string              `json:"arguments"`
	WorkingDirectory string                `json:"workingDirectory"`
}

// PlanDeclarativeRun expands a plugin's declarative run template for languageID.
// A contract rejection is returned as *MarketplaceRejection.
func (c *Client) PlanDeclarativeRun(ctx context.Context, manifest json.RawMessage, languageID string, request DeclarativeRunPlanRequest) (DeclarativeRunPlan, error) {
	const command = "plugins.declarative.runPlan"
	var result struct {
		Status string                `json:"status"`
		Error  *MarketplaceRejection `json:"error"`
		Plan   *DeclarativeRunPlan   `json:"plan"`
	}
	if err := c.Execute(ctx, command, struct {
		Manifest   json.RawMessage           `json:"manifest"`
		LanguageID string                    `json:"languageID"`
		Request    DeclarativeRunPlanRequest `json:"request"`
	}{manifest, languageID, request}, &result); err != nil {
		return DeclarativeRunPlan{}, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return DeclarativeRunPlan{}, result.Error
	}
	if result.Status != "ok" || result.Plan == nil {
		return DeclarativeRunPlan{}, newParseError(command, "declarative run plan returned an invalid outcome", "")
	}
	if err := validateDeclarativeExecutable(command, result.Plan.Executable); err != nil {
		return DeclarativeRunPlan{}, err
	}
	if result.Plan.WorkingDirectory == "" {
		return DeclarativeRunPlan{}, newParseError(command, "declarative run plan returned no working directory", "")
	}
	plan := *result.Plan
	plan.Arguments = nonNil(plan.Arguments)
	return plan, nil
}

// DiscoverDeclarativeTests lists the workspace and file test items Core derives
// from a plugin's declarative executionProviders[].test rules.
func (c *Client) DiscoverDeclarativeTests(ctx context.Context, manifest json.RawMessage, languageID string, request DeclarativeTestDiscoveryRequest) ([]DeclarativeDiscoveredTest, error) {
	const command = "plugins.declarative.discoverTests"
	request.RelativeProjectFilePaths = nonNil(request.RelativeProjectFilePaths)
	var result struct {
		Status string                      `json:"status"`
		Error  *MarketplaceRejection       `json:"error"`
		Items  []DeclarativeDiscoveredTest `json:"items"`
	}
	if err := c.Execute(ctx, command, struct {
		Manifest   json.RawMessage                 `json:"manifest"`
		LanguageID string                          `json:"languageID"`
		Request    DeclarativeTestDiscoveryRequest `json:"request"`
	}{manifest, languageID, request}, &result); err != nil {
		return nil, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return nil, result.Error
	}
	if result.Status != "ok" || result.Items == nil {
		return nil, newParseError(command, "declarative test discovery returned an invalid outcome", "")
	}
	return result.Items, nil
}

// PlanDeclarativeTest expands a plugin's declarative test template for Scope.
// A contract rejection is returned as *MarketplaceRejection.
func (c *Client) PlanDeclarativeTest(ctx context.Context, manifest json.RawMessage, languageID string, request DeclarativeTestPlanRequest) (DeclarativeTestPlan, error) {
	const command = "plugins.declarative.testPlan"
	request.RelativeProjectFilePaths = nonNil(request.RelativeProjectFilePaths)
	var result struct {
		Status string                `json:"status"`
		Error  *MarketplaceRejection `json:"error"`
		Plan   *DeclarativeTestPlan  `json:"plan"`
	}
	if err := c.Execute(ctx, command, struct {
		Manifest   json.RawMessage            `json:"manifest"`
		LanguageID string                     `json:"languageID"`
		Request    DeclarativeTestPlanRequest `json:"request"`
	}{manifest, languageID, request}, &result); err != nil {
		return DeclarativeTestPlan{}, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return DeclarativeTestPlan{}, result.Error
	}
	if result.Status != "ok" || result.Plan == nil {
		return DeclarativeTestPlan{}, newParseError(command, "declarative test plan returned an invalid outcome", "")
	}
	if err := validateDeclarativeExecutable(command, result.Plan.Executable); err != nil {
		return DeclarativeTestPlan{}, err
	}
	if result.Plan.WorkingDirectory == "" {
		return DeclarativeTestPlan{}, newParseError(command, "declarative test plan returned no working directory", "")
	}
	plan := *result.Plan
	plan.Arguments = nonNil(plan.Arguments)
	return plan, nil
}

func validateDeclarativeExecutable(command string, exe DeclarativeExecutable) error {
	hasCommand := exe.Command != ""
	hasToolchain := exe.Toolchain != ""
	if hasCommand == hasToolchain {
		return newParseError(command, "declarative plan executable must name exactly one command or toolchain", "")
	}
	return nil
}
