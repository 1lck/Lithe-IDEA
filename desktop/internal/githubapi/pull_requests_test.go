package githubapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type githubRoundTrip func(*http.Request) (*http.Response, error)

func (f githubRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

// The real pinned Core must plan the merge request and normalize its response.
// Only HTTP is replaced, so the test never contacts GitHub or needs credentials.
func TestGitHubMergePullRequestUsesCorePlanAndNormalizedResult(t *testing.T) {
	for _, method := range []string{"merge", "squash", "rebase"} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			client := New(core.NewClient())
			var calls int
			client.http.Transport = githubRoundTrip(func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodPut || request.URL.String() != "https://api.github.com/repos/fixture/workspace/pulls/7/merge" {
					t.Fatalf("planned request = %s %s", request.Method, request.URL)
				}
				if got := request.Header.Get("Authorization"); got != "Bearer fixture-token" {
					t.Fatal("planned authenticated request did not attach the supplied token")
				}
				body, err := io.ReadAll(request.Body)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]string
				if err := json.Unmarshal(body, &fields); err != nil {
					t.Fatal(err)
				}
				if want := map[string]string{"merge_method": method}; !reflect.DeepEqual(fields, want) {
					t.Fatalf("planned body = %v, want %v", fields, want)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"merged":true,"sha":"0123456789abcdef0123456789abcdef01234567","message":"Pull Request successfully merged"}`))}, nil
			})
			raw, err := client.Do(ctx, core.GitHubRequest{Operation: "mergePullRequest", Repository: &core.GitHubRepo{Owner: "fixture", Name: "workspace"}, PullNumber: 7, MergeMethod: method}, "fixture-token")
			if err != nil {
				t.Fatal(err)
			}
			result, err := DecodeMergeResult(raw)
			if err != nil || !result.Merged || result.SHA == nil || calls != 1 {
				t.Fatalf("normalized result = %+v, error=%v, requests=%d", result, err, calls)
			}
		})
	}
}

func TestGitHubMergePullRequestPreservesRefusal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := New(core.NewClient())
	client.http.Transport = githubRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"merged":false,"sha":null,"message":"Head branch was modified"}`))}, nil
	})
	raw, err := client.Do(ctx, core.GitHubRequest{Operation: "mergePullRequest", Repository: &core.GitHubRepo{Owner: "fixture", Name: "workspace"}, PullNumber: 7, MergeMethod: "squash"}, "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	result, err := DecodeMergeResult(raw)
	if err != nil || result.Merged || result.Message != "Head branch was modified" || result.SHA != nil {
		t.Fatalf("refused merge = %+v, error=%v", result, err)
	}
}

func TestGitHubPullRequestFilesDecodeCoreFields(t *testing.T) {
	files, err := DecodePullRequestFiles(json.RawMessage(`[{"path":"first.go","status":"modified","additions":2,"deletions":1,"patch":"@@ -1 +1 @@\n-old\n+new"},{"path":"image.png","status":"added","additions":0,"deletions":0,"patch":null}]`))
	if err != nil || len(files) != 2 || files[0].Path != "first.go" || files[0].Additions != 2 || files[0].Patch == nil || files[1].Patch != nil {
		t.Fatalf("changed files = %+v, error=%v", files, err)
	}
}
