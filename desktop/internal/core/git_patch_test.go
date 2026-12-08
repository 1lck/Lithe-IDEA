package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitPatchContractRoundTrip(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/patch-exchange-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		ExportRequest                GitPatchExportRequest   `json:"exportRequest"`
		UnstagedWithUntrackedRequest GitPatchExportRequest   `json:"unstagedWithUntrackedRequest"`
		ExportResponse               GitPatchExportResponse  `json:"exportResponse"`
		PreviewRequest               GitPatchPreviewRequest  `json:"previewRequest"`
		PreviewResponse              GitPatchPreviewResponse `json:"previewResponse"`
		MetadataRequest              GitPatchExportRequest   `json:"metadataRequest"`
		MetadataResponse             GitPatchExportResponse  `json:"metadataResponse"`
		ReversePreviewRequest        GitPatchPreviewRequest  `json:"reversePreviewRequest"`
		ReverseApplyRequest          GitPatchApplyRequest    `json:"reverseApplyRequest"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	delete(want, "version")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("typed patch exchange changed the fixture: got %s, want %s", encoded, data)
	}
	if fixture.PreviewResponse.ExpectedState == nil || *fixture.PreviewResponse.ExpectedState != "opaque-state-from-preview" {
		t.Fatalf("preview token = %v", fixture.PreviewResponse.ExpectedState)
	}
	var binary GitPatchPreviewResponse
	if err := decodeResponse(context.Background(), "git.patchPreview", []byte(`{"ok":true,"data":{"applicable":false,"diagnostic":"conflict","files":[{"path":"new.bin","originalPath":"old.bin","additions":null,"deletions":null}],"expectedState":null,"byteLength":123}}`), &binary); err != nil {
		t.Fatal(err)
	}
	if binary.Applicable || binary.ExpectedState != nil || len(binary.Files) != 1 || binary.Files[0].Additions != nil || binary.Files[0].Deletions != nil || binary.Files[0].OriginalPath == nil || *binary.Files[0].OriginalPath != "old.bin" {
		t.Fatalf("binary rename/conflict lost nullable fields: %+v", binary)
	}
}

func TestGitPatchResponseErrors(t *testing.T) {
	for _, command := range []string{"git.patchExport", "git.patchPreview", "git.patchApply"} {
		t.Run(command, func(t *testing.T) {
			var result GitPatchPreviewResponse
			err := decodeResponse(context.Background(), command, []byte(`{"ok":false,"error":{"code":"invalid_request","message":"unsafe path","details":"invalid patch"}}`), &result)
			failure := requireCode(t, err, CodeInvalidRequest)
			if failure.Command != command || failure.Message != "unsafe path" || failure.Details != "invalid patch" {
				t.Fatalf("lost structured error: %+v", failure)
			}
		})
	}
	for _, sample := range []struct {
		name string
		wire string
		code ErrorCode
	}{
		{"exit failure", `{"exitCode":1,"output":"details","stderr":"error: conflict\nsecond line"}`, CodeProcessFailed},
		{"operation error", `{"exitCode":0,"operationError":{"code":"invalid_request","message":"stale state","details":"changed"}}`, CodeInvalidRequest},
	} {
		t.Run(sample.name, func(t *testing.T) {
			var result GitPatchApplyResponse
			if err := json.Unmarshal([]byte(sample.wire), &result); err != nil {
				t.Fatal(err)
			}
			failure := requireCode(t, result.failure(), sample.code)
			if failure.Command != "git.patchApply" || failure.Message == "" || failure.Details == "" {
				t.Fatalf("lost apply process error: %+v", failure)
			}
		})
	}
}

// This integration test exercises the actual pinned Core and Git, including index identity,
// strict preview tokens, forward application and reverse application to both destinations.
func TestGitPatchExchangeIntegration(t *testing.T) {
	root := committedRepository(t)
	ctx, client := testContext(t), NewClient()
	path := filepath.Join(root, "base.txt")
	writeFile(t, path, "base\n追加\n")
	writeFile(t, filepath.Join(root, "new.txt"), "untracked\n")
	indexBefore, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	exported, err := client.GitPatchExport(ctx, GitPatchExportRequest{Root: root, Source: GitPatchWorkingTree})
	if err != nil || len(exported.Files) != 2 || exported.ByteLength != uint64(len(exported.Patch)) || !strings.Contains(exported.Patch, "追加") {
		t.Fatalf("export = %+v, %v", exported, err)
	}
	indexAfter, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	if err != nil || string(indexBefore) != string(indexAfter) {
		t.Fatalf("export changed the real index: %v", err)
	}
	staged, err := client.GitPatchExport(ctx, GitPatchExportRequest{Root: root, Source: GitPatchStaged})
	if err != nil || staged.Patch != "" || len(staged.Files) != 0 {
		t.Fatalf("empty staged export = %+v, %v", staged, err)
	}
	metadata, err := client.GitPatchExport(ctx, GitPatchExportRequest{Root: root, Source: GitPatchWorkingTree, MetadataOnly: true})
	if err != nil || metadata.Patch != "" || metadata.ByteLength != 0 || !reflect.DeepEqual(metadata.Files, exported.Files) {
		t.Fatalf("metadata = %+v, %v", metadata, err)
	}
	runGit(t, root, "checkout", "--", "base.txt")
	if err := os.Remove(filepath.Join(root, "new.txt")); err != nil {
		t.Fatal(err)
	}
	previewRequest := GitPatchPreviewRequest{Root: root, Patch: exported.Patch, Target: GitPatchIndexAndWorktree}
	preview, err := client.GitPatchPreview(ctx, previewRequest)
	if err != nil || !preview.Applicable || preview.ExpectedState == nil {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	applyRequest := GitPatchApplyRequest{Root: root, Patch: exported.Patch, Target: previewRequest.Target, ExpectedState: *preview.ExpectedState}
	// A changed worktree must invalidate the reviewed state without mutating the index.
	writeFile(t, path, "base\nother editor\n")
	if _, err := client.GitPatchApply(ctx, applyRequest); err == nil {
		t.Fatal("applied a patch using a stale repository token")
	}
	runGit(t, root, "checkout", "--", "base.txt")
	preview, err = client.GitPatchPreview(ctx, previewRequest)
	if err != nil || preview.ExpectedState == nil {
		t.Fatalf("recheck = %+v, %v", preview, err)
	}
	applyRequest.ExpectedState = *preview.ExpectedState
	result, err := client.GitPatchApply(ctx, applyRequest)
	if err != nil || result.ExitCode != 0 || !strings.Contains(runGit(t, root, "diff", "--cached"), "追加") {
		t.Fatalf("apply = %+v, %v", result, err)
	}
	previewRequest.Reverse = true
	preview, err = client.GitPatchPreview(ctx, previewRequest)
	if err != nil || !preview.Applicable || preview.ExpectedState == nil {
		t.Fatalf("reverse preview = %+v, %v", preview, err)
	}
	applyRequest.Reverse, applyRequest.ExpectedState = true, *preview.ExpectedState
	if _, err := client.GitPatchApply(ctx, applyRequest); err != nil {
		t.Fatal(err)
	}
	if status := runGit(t, root, "status", "--porcelain"); status != "" {
		t.Fatalf("reverse left changes: %s", status)
	}
	_, err = client.GitPatchPreview(ctx, GitPatchPreviewRequest{Root: root, Patch: "invalid patch", Target: GitPatchWorktree})
	if err == nil {
		t.Fatal("invalid patch was accepted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := client.GitPatchExport(cancelled, GitPatchExportRequest{Root: root, Source: GitPatchWorkingTree}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled export = %v", err)
	}
}
