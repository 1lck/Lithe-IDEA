package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

type executionSettingsKernel struct {
	*testKernel
	isRepository bool
	file         string
	writes       []core.GitExecutionConfigureRequest
}

func (k *executionSettingsKernel) GitRepositorySetup(ctx context.Context, _ string, scope core.GitIdentityScope, signing bool) (core.GitSetupState, error) {
	if err := ctx.Err(); err != nil {
		return core.GitSetupState{}, err
	}
	if signing {
		return core.GitSetupState{}, errors.New("execution settings must not probe signing keys")
	}
	return core.GitSetupState{IsRepository: k.isRepository, Scope: scope, TargetFile: &k.file}, nil
}
func (k *executionSettingsKernel) GitExecutionInspect(ctx context.Context, _ string, scope core.GitIdentityScope) (core.GitExecutionState, error) {
	return core.GitExecutionState{Scope: scope}, ctx.Err()
}
func (k *executionSettingsKernel) GitExecutionConfigure(ctx context.Context, req core.GitExecutionConfigureRequest) (core.GitExecutionState, error) {
	k.writes = append(k.writes, req)
	return core.GitExecutionState{Scope: req.Scope}, ctx.Err()
}

func TestAppGitExecutionGuardsInspectedProjectAndConfigTarget(t *testing.T) {
	kernel := &executionSettingsKernel{testKernel: &testKernel{}, isRepository: true, file: "/repo/.git/config"}
	a := &App{kernel: kernel}
	root := filepath.Join(t.TempDir(), "project")
	a.gitProject.Store(&gitSettingsProject{root: root})
	src := appGitExecution{app: a}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	snapshot, err := src.Inspect(ctx, core.GitIdentityLocal)
	if err != nil || len(kernel.writes) != 0 {
		t.Fatalf("inspection = %+v, %v", snapshot, err)
	}
	value := "true"
	req := core.GitExecutionConfigureRequest{Root: "ignored caller root", Scope: core.GitIdentityLocal, Key: "fetch.prune", Value: &value, ExpectedValues: []string{"false", "true"}}
	a.gitProject.Store(&gitSettingsProject{root: root + "-other"})
	_, err = src.Configure(ctx, snapshot.Target, req)
	if !errors.Is(err, settingswindow.ErrGitExecutionTargetChanged) || len(kernel.writes) != 0 {
		t.Fatalf("project switch allowed stale write: %v", err)
	}
	a.gitProject.Store(&gitSettingsProject{root: root})
	kernel.file = "/repo/.git/new-config"
	_, err = src.Configure(ctx, snapshot.Target, req)
	if !errors.Is(err, settingswindow.ErrGitExecutionTargetChanged) || len(kernel.writes) != 0 {
		t.Fatalf("config source switch allowed stale write: %v", err)
	}
	kernel.file = snapshot.Target.File
	_, err = src.Configure(ctx, snapshot.Target, req)
	if err != nil || len(kernel.writes) != 1 {
		t.Fatalf("save = %v, writes %v", err, kernel.writes)
	}
	if got := kernel.writes[0]; got.Root != root || !slices.Equal(got.ExpectedValues, req.ExpectedValues) {
		t.Fatalf("source adapter changed request guard: %+v", got)
	}
}

func TestAppGitExecutionFallsBackToGlobalOutsideRepository(t *testing.T) {
	kernel := &executionSettingsKernel{testKernel: &testKernel{}, file: "/user/.gitconfig"}
	a := &App{kernel: kernel}
	a.gitProject.Store(&gitSettingsProject{root: t.TempDir()})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	snapshot, err := (appGitExecution{app: a}).Inspect(ctx, core.GitIdentityLocal)
	if err != nil || snapshot.Policy.Scope != core.GitIdentityGlobal || snapshot.Target.IsRepository || snapshot.Target.File != kernel.file || len(kernel.writes) != 0 {
		t.Fatalf("outside repository = %+v, %v", snapshot, err)
	}
}
