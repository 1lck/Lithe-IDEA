package agents

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// Exercise the same two historical pages and live reply as the Rust projection.
func TestMixedSessionProjection(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("agents/session-projection-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Earlier, Later []RecordedMessage
		LiveEdits      []rowEdit
		Texts          []string
		Output         string
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	transcript, read := testRecord(t)
	read(fixture.Later, true)
	retained := transcript.Entries[0].Serial
	read(fixture.Earlier, true)
	before := transcript.Revision
	batch := ProjectionBatch{Base: before, Pages: []projectionPage{{Revision: before + 3, Edits: fixture.LiveEdits}}}
	if !transcript.Install(batch) || transcript.Install(batch) {
		t.Fatal("live suffix must apply once")
	}
	var texts []string
	for _, row := range transcript.Entries {
		texts = append(texts, row.Text)
	}
	if !slices.Equal(texts, fixture.Texts) || transcript.Entries[1].Output != fixture.Output || transcript.Entries[1].Serial != retained {
		t.Fatalf("merged rows = %+v", transcript.Entries)
	}
}
