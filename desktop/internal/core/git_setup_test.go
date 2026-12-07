package core

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestGitSetupExecutableIdentitySigningAndUntrusted(t *testing.T) {
	requireGit(t)
	repo := newRepository(t)
	client := NewClient()
	ctx := testContext(t)

	info, err := client.GitExecutable(ctx, "")
	if err != nil {
		t.Fatalf("GitExecutable(\"\") error: %v", err)
	}
	if info.Executable == nil || strings.TrimSpace(*info.Executable) == "" {
		t.Fatalf("GitExecutable(\"\") returned empty executable: %+v", info)
	}
	if _, err := client.GitExecutable(ctx, "relative/git"); err == nil {
		t.Fatal("GitExecutable(relative/git) unexpectedly succeeded")
	}

	// Set a non-"true" Git boolean value directly to verify Core boolean normalization.
	runGit(t, repo, "config", "--local", "commit.gpgsign", "yes")
	state, err := client.GitRepositorySetup(ctx, repo, GitIdentityLocal, false)
	if err != nil {
		t.Fatalf("GitRepositorySetup() error: %v", err)
	}
	if !state.IsRepository || state.Scope != GitIdentityLocal {
		t.Fatalf("unexpected repo state: %+v", state)
	}
	if state.ConfiguredGpgSign == nil || *state.ConfiguredGpgSign != "true" {
		t.Fatalf("ConfiguredGpgSign = %v, want \"true\"", state.ConfiguredGpgSign)
	}
	if state.EffectiveGpgSign == nil || *state.EffectiveGpgSign != "true" {
		t.Fatalf("EffectiveGpgSign = %v, want \"true\"", state.EffectiveGpgSign)
	}
	if state.EffectiveGpgSignOrigin == nil || state.EffectiveGpgSignOrigin.Scope != "local" {
		t.Fatalf("EffectiveGpgSignOrigin = %+v, want local", state.EffectiveGpgSignOrigin)
	}
	if state.TargetFile == nil || !strings.HasSuffix(filepath.ToSlash(*state.TargetFile), "/.git/config") {
		t.Fatalf("TargetFile = %v, want /.git/config", state.TargetFile)
	}

	// Stale conflict check fails with CodeGitIdentityChanged.
	stale := "false"
	valFalse := "false"
	_, err = client.GitConfigureIdentity(ctx, GitConfigureIdentityRequest{
		Root:     repo,
		Scope:    GitIdentityLocal,
		Key:      GitIdentityGpgSign,
		Value:    &valFalse,
		Expected: &GitExpectedIdentityValue{Value: &stale},
	})
	if !IsGitIdentityChanged(err) {
		t.Fatalf("stale expected err = %v, want IsGitIdentityChanged", err)
	}

	// Guarded write with normalized baseline ("true") succeeds.
	wantTrue := "true"
	updated, err := client.GitConfigureIdentity(ctx, GitConfigureIdentityRequest{
		Root:     repo,
		Scope:    GitIdentityLocal,
		Key:      GitIdentityGpgSign,
		Value:    &valFalse,
		Expected: &GitExpectedIdentityValue{Value: &wantTrue},
	})
	if err != nil {
		t.Fatalf("GitConfigureIdentity(gpgSign) error: %v", err)
	}
	if updated.ConfiguredGpgSign == nil || *updated.ConfiguredGpgSign != "false" {
		t.Fatalf("ConfiguredGpgSign after save = %v, want \"false\"", updated.ConfiguredGpgSign)
	}

	// Signing format and SSH signing key round-trip, and private keys are rejected.
	sshFmt := "SSH"
	updated, err = client.GitConfigureIdentity(ctx, GitConfigureIdentityRequest{
		Root:     repo,
		Scope:    GitIdentityLocal,
		Key:      GitIdentityGpgFormat,
		Value:    &sshFmt,
		Expected: &GitExpectedIdentityValue{Value: nil},
	})
	if err != nil {
		t.Fatalf("GitConfigureIdentity(gpgFormat) error: %v", err)
	}
	if updated.ConfiguredGpgFormat == nil || *updated.ConfiguredGpgFormat != "ssh" {
		t.Fatalf("ConfiguredGpgFormat = %v, want \"ssh\"", updated.ConfiguredGpgFormat)
	}

	pubKey := "~/.ssh/id_ed25519.pub"
	updated, err = client.GitConfigureIdentity(ctx, GitConfigureIdentityRequest{
		Root:     repo,
		Scope:    GitIdentityLocal,
		Key:      GitIdentitySigningKey,
		Value:    &pubKey,
		Expected: &GitExpectedIdentityValue{Value: nil},
	})
	if err != nil {
		t.Fatalf("GitConfigureIdentity(signingKey) error: %v", err)
	}
	if updated.ConfiguredSigningKey == nil || *updated.ConfiguredSigningKey != pubKey {
		t.Fatalf("ConfiguredSigningKey = %v, want %q", updated.ConfiguredSigningKey, pubKey)
	}

	priv := "-----BEGIN OPENSSH PRIVATE KEY-----"
	_, err = client.GitConfigureIdentity(ctx, GitConfigureIdentityRequest{
		Root:  repo,
		Scope: GitIdentityLocal,
		Key:   GitIdentitySigningKey,
		Value: &priv,
	})
	requireCode(t, err, CodeInvalidRequest)

	// Untrusted workspace policy blocks GitSetup inspection cleanly.
	untrustedCtx := WithProjectCodeAllowed(ctx, func() bool { return false })
	_, err = client.GitRepositorySetup(untrustedCtx, repo, GitIdentityLocal, true)
	if !IsGitUntrustedWorkspace(err) {
		t.Fatalf("untrusted GitRepositorySetup err = %v, want IsGitUntrustedWorkspace", err)
	}
}
