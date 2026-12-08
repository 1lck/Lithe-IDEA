package core

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitCommitFilesDecodesSharedFixtures(t *testing.T) {
	for _, name := range []string{"commit-files-literal-path-v1", "commit-files-response-v1"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(contractfixture.CoreFixture("git/" + name + ".json"))
			if err != nil {
				t.Fatal(err)
			}
			var fixture struct {
				Cases []struct {
					Name     string
					Expected json.RawMessage
				}
			}
			if err := json.Unmarshal(data, &fixture); err != nil {
				t.Fatal(err)
			}
			if len(fixture.Cases) == 0 {
				t.Fatal("missing commit-file fixture cases")
			}
			for _, tc := range fixture.Cases {
				t.Run(tc.Name, func(t *testing.T) {
					var decoded gitFilesResponse
					if err := json.Unmarshal(tc.Expected, &decoded); err != nil {
						t.Fatal(err)
					}
					encoded, err := json.Marshal(decoded)
					if err != nil {
						t.Fatal(err)
					}

					var got, want any
					if err := json.Unmarshal(encoded, &got); err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal(tc.Expected, &want); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("commit-file response %s, want %s", encoded, tc.Expected)
					}
				})
			}
		})
	}
}
