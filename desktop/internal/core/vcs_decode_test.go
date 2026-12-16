package core

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestVcsDecodeFileHistoryAndPaginationLimit(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	caps := map[string]int{VcsCapabilityFileHistory: 0}

	request := json.RawMessage(`{"path":"src/main.txt","limit":2}`)
	reply := json.RawMessage(`{
		"entries": [
			{
				"revision": {"id": "7", "display": "r7", "kind": "number"},
				"author": "bob",
				"date": "2026-11-01T10:00:00Z",
				"message": "Update output line",
				"changes": [{"path": "src/main.txt", "oldPath": null, "status": "modified", "flags": []}],
				"changesTruncated": false
			}
		],
		"nextCursor": "page-2"
	}`)
	decoded, err := client.VcsDecodeReply(ctx, VcsFileHistory, caps, request, reply)
	if err != nil {
		t.Fatalf("VcsDecodeReply(fileHistory) failed: %v", err)
	}
	var got VcsHistoryReply
	if err := json.Unmarshal(decoded, &got); err != nil {
		t.Fatalf("Unmarshal(VcsHistoryReply): %v", err)
	}
	if len(got.Entries) != 1 || got.Entries[0].Revision.ID != "7" || got.Entries[0].Revision.Display != "r7" {
		t.Fatalf("Entries = %+v, want single r7 entry", got.Entries)
	}
	if got.NextCursor == nil || *got.NextCursor != "page-2" {
		t.Fatalf("NextCursor = %v, want page-2", got.NextCursor)
	}

	oversizedReq := json.RawMessage(`{"path":"src/main.txt","limit":1}`)
	oversizedReply := json.RawMessage(`{
		"entries": [
			{"revision": {"id": "7"}, "author": "bob", "date": "2026-11-01T10:00:00Z", "message": "second", "changes": []},
			{"revision": {"id": "6"}, "author": "alice", "date": "2026-10-15T09:00:00Z", "message": "first", "changes": []}
		],
		"nextCursor": null
	}`)
	_, err = client.VcsDecodeReply(ctx, VcsFileHistory, caps, oversizedReq, oversizedReply)
	var rej *MarketplaceRejection
	if !errors.As(err, &rej) || rej.Code != "plugin.vcs.invalidOutput" {
		t.Fatalf("oversized fileHistory err = %v, want MarketplaceRejection plugin.vcs.invalidOutput", err)
	}
}

func TestVcsDecodeAnnotateNormalizesAndRejectsUnknownRevisions(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	caps := map[string]int{VcsCapabilityAnnotate: 0}

	request := json.RawMessage(`{"path":"src/main.txt"}`)
	reply := json.RawMessage(`{
		"revisions": [
			{"revision": {"id": "9", "display": "r9", "kind": "number"}, "author": "unused", "date": null, "message": "unused rev"},
			{"revision": {"id": "7", "display": "r7", "kind": "number"}, "author": "bob", "date": "2026-11-01T10:00:00Z", "message": "Update line"},
			{"revision": {"id": "6", "display": "r6", "kind": "number"}, "author": "alice", "date": "2026-10-15T09:00:00Z", "message": "Init"}
		],
		"lines": ["6", "7", null]
	}`)
	decoded, err := client.VcsDecodeReply(ctx, VcsAnnotate, caps, request, reply)
	if err != nil {
		t.Fatalf("VcsDecodeReply(annotate) failed: %v", err)
	}
	var got VcsAnnotateReply
	if err := json.Unmarshal(decoded, &got); err != nil {
		t.Fatalf("Unmarshal(VcsAnnotateReply): %v", err)
	}
	if len(got.Revisions) != 2 {
		t.Fatalf("len(Revisions) = %d, want unused revision pruned (2): %+v", len(got.Revisions), got.Revisions)
	}
	if got.Revisions[0].Revision.ID != "6" || got.Revisions[1].Revision.ID != "7" {
		t.Fatalf("Revisions = %+v, want sorted [6, 7]", got.Revisions)
	}
	if got.Revisions[1].Author == nil || *got.Revisions[1].Author != "bob" || got.Revisions[1].Message != "Update line" {
		t.Fatalf("Revision[1] = %+v, want author bob / message Update line", got.Revisions[1])
	}
	if len(got.Lines) != 3 || got.Lines[0] == nil || *got.Lines[0] != "6" || got.Lines[1] == nil || *got.Lines[1] != "7" || got.Lines[2] != nil {
		t.Fatalf("Lines = %+v, want [6 7 <nil>]", got.Lines)
	}
	if !slices.Equal([]string{got.Revisions[0].Revision.Label(), got.Revisions[1].Revision.Label()}, []string{"r6", "r7"}) {
		t.Fatalf("Labels = [%q %q], want [r6 r7]", got.Revisions[0].Revision.Label(), got.Revisions[1].Revision.Label())
	}

	badReply := json.RawMessage(`{
		"revisions": [{"revision": {"id": "6"}, "author": "alice", "date": null, "message": "Init"}],
		"lines": ["6", "missing"]
	}`)
	_, err = client.VcsDecodeReply(ctx, VcsAnnotate, caps, request, badReply)
	var rej *MarketplaceRejection
	if !errors.As(err, &rej) || rej.Code != "plugin.vcs.invalidOutput" {
		t.Fatalf("unknown annotate line revision err = %v, want MarketplaceRejection plugin.vcs.invalidOutput", err)
	}
}

func TestVcsDecodeFileOperationAcceptsObjectAndRejectsInvalidReply(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	caps := map[string]int{VcsCapabilityFileOperations: 0}

	for _, request := range []json.RawMessage{
		json.RawMessage(`{"kind":"add","paths":["src/new.txt"]}`),
		json.RawMessage(`{"kind":"delete","paths":["src/old.txt"]}`),
		json.RawMessage(`{"kind":"move","from":"src/a.txt","to":"src/b.txt"}`),
	} {
		decoded, err := client.VcsDecodeReply(ctx, VcsFileOperation, caps, request, json.RawMessage(`{"extra":true}`))
		if err != nil {
			t.Fatalf("VcsDecodeReply(fileOperation %s) failed: %v", request, err)
		}
		if len(decoded) == 0 {
			t.Fatalf("VcsDecodeReply(fileOperation %s) returned empty result", request)
		}
		_, err = client.VcsDecodeReply(ctx, VcsFileOperation, caps, request, json.RawMessage(`[]`))
		var rej *MarketplaceRejection
		if !errors.As(err, &rej) || rej.Code != "plugin.vcs.invalidOutput" {
			t.Fatalf("malformed fileOperation reply err = %v, want MarketplaceRejection plugin.vcs.invalidOutput", err)
		}
	}
}
