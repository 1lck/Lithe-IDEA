package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

type approvalsByID map[string]plugintrust.Record

func (a approvalsByID) Approval(id, _ string) (plugintrust.Record, bool, error) {
	record, ok := a[id]
	return record, ok, nil
}

// The Installed tab marks a package by the list its approval names, which stays right after the
// plugin leaves the marketplace.
func TestInstalledFactsMarkPackagesFromTheUnreviewedList(t *testing.T) {
	service, err := pluginservice.Open(core.NewClient(), recommendationTestStore(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"dev.lithe.test.unreviewed": true, "dev.lithe.test.reviewed": false, "dev.lithe.test.disk": false}
	approvals := approvalsByID{
		"dev.lithe.test.unreviewed": {Source: plugintrust.Marketplace, MarketplaceIndexURL: marketplace.CommunityUnreviewedURL},
		"dev.lithe.test.reviewed":   {Source: plugintrust.Marketplace, MarketplaceIndexURL: marketplace.CommunityCanonicalIndexURL},
		"dev.lithe.test.disk":       {Source: plugintrust.Disk},
	}
	var entries []pluginmanager.Entry
	for id := range want {
		entries = append(entries, pluginmanager.Entry{Installed: pluginpkg.Installed{ID: id, Version: "1.0.0", Path: t.TempDir()}})
	}
	// The packages hold no manifest, which is reported and leaves their facts listed.
	facts, _ := installedPluginFacts(t.Context(), service, entries, approvals)
	if len(facts) != len(want) {
		t.Fatalf("facts = %+v", facts)
	}
	for _, fact := range facts {
		if fact.Unreviewed != want[fact.ID] {
			t.Errorf("%s: unreviewed = %v", fact.ID, fact.Unreviewed)
		}
	}
}
