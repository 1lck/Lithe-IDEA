package core

import (
	"slices"
	"testing"
)

func TestPlanLanguageServerStateRetention(t *testing.T) {
	const day uint64 = 86_400
	client, ctx := NewClient(), testContext(t)

	t.Run("keeps active and newest within age and capacity limits", func(t *testing.T) {
		expired, err := client.PlanLanguageServerStateRetention(ctx, LanguageServerStateRetentionRequest{
			Retention:      LanguageServerStateRetention{MaxEntries: 2, MaxAgeDays: 30},
			NowUnixSeconds: 100 * day,
			Entries: []LanguageServerStateEntry{
				{Name: "open", LastModifiedUnixSeconds: day},
				{Name: "recent", LastModifiedUnixSeconds: 99 * day},
				{Name: "exact-age", LastModifiedUnixSeconds: 70 * day},
				{Name: "too-old", LastModifiedUnixSeconds: 70*day - 1},
				{Name: "../escape", LastModifiedUnixSeconds: 0},
				{Name: "nested/path", LastModifiedUnixSeconds: 0},
				{Name: ".", LastModifiedUnixSeconds: 0},
				{Name: "..", LastModifiedUnixSeconds: 0},
				{Name: "", LastModifiedUnixSeconds: 0},
			},
			ActiveNames: []string{"open"},
		})
		if err != nil {
			t.Fatalf("PlanLanguageServerStateRetention failed: %v", err)
		}
		want := []string{"exact-age", "too-old"}
		if !slices.Equal(expired, want) {
			t.Fatalf("expired = %v, want %v", expired, want)
		}
	})

	t.Run("exact age boundary is retained when capacity allows", func(t *testing.T) {
		expired, err := client.PlanLanguageServerStateRetention(ctx, LanguageServerStateRetentionRequest{
			Retention:      LanguageServerStateRetention{MaxEntries: 4, MaxAgeDays: 30},
			NowUnixSeconds: 100 * day,
			Entries: []LanguageServerStateEntry{
				{Name: "boundary", LastModifiedUnixSeconds: 70 * day},
				{Name: "one-second-over", LastModifiedUnixSeconds: 70*day - 1},
			},
			ActiveNames: nil,
		})
		if err != nil {
			t.Fatalf("PlanLanguageServerStateRetention failed: %v", err)
		}
		want := []string{"one-second-over"}
		if !slices.Equal(expired, want) {
			t.Fatalf("expired = %v, want %v", expired, want)
		}
	})

	t.Run("duplicate entries keep the newest observation", func(t *testing.T) {
		expired, err := client.PlanLanguageServerStateRetention(ctx, LanguageServerStateRetentionRequest{
			Retention:      LanguageServerStateRetention{MaxEntries: 1, MaxAgeDays: 30},
			NowUnixSeconds: 100 * day,
			Entries: []LanguageServerStateEntry{
				{Name: "reused", LastModifiedUnixSeconds: 10 * day},
				{Name: "reused", LastModifiedUnixSeconds: 99 * day},
				{Name: "older", LastModifiedUnixSeconds: 98 * day},
			},
		})
		if err != nil {
			t.Fatalf("PlanLanguageServerStateRetention failed: %v", err)
		}
		want := []string{"older"}
		if !slices.Equal(expired, want) {
			t.Fatalf("expired = %v, want %v", expired, want)
		}
	})

	t.Run("active entries consume slots without being returned as expired", func(t *testing.T) {
		expired, err := client.PlanLanguageServerStateRetention(ctx, LanguageServerStateRetentionRequest{
			Retention:      LanguageServerStateRetention{MaxEntries: 2, MaxAgeDays: 30},
			NowUnixSeconds: 100 * day,
			Entries: []LanguageServerStateEntry{
				{Name: "active-a", LastModifiedUnixSeconds: day},
				{Name: "active-b", LastModifiedUnixSeconds: 2 * day},
				{Name: "active-c", LastModifiedUnixSeconds: 3 * day},
				{Name: "inactive-fresh", LastModifiedUnixSeconds: 100 * day},
			},
			ActiveNames: []string{"active-a", "active-b", "active-c"},
		})
		if err != nil {
			t.Fatalf("PlanLanguageServerStateRetention failed: %v", err)
		}
		want := []string{"inactive-fresh"}
		if !slices.Equal(expired, want) {
			t.Fatalf("expired = %v, want %v", expired, want)
		}
	})

	t.Run("nil entries slice is encoded as empty list", func(t *testing.T) {
		expired, err := client.PlanLanguageServerStateRetention(ctx, LanguageServerStateRetentionRequest{
			Retention:      LanguageServerStateRetention{MaxEntries: 1, MaxAgeDays: 1},
			NowUnixSeconds: day,
		})
		if err != nil {
			t.Fatalf("PlanLanguageServerStateRetention(nil entries) failed: %v", err)
		}
		if len(expired) != 0 {
			t.Fatalf("expired = %v, want empty", expired)
		}
	})

	t.Run("invalid retention bounds are rejected", func(t *testing.T) {
		invalidCases := []LanguageServerStateRetention{
			{MaxEntries: 0, MaxAgeDays: 30},
			{MaxEntries: 65, MaxAgeDays: 30},
			{MaxEntries: 1, MaxAgeDays: 0},
			{MaxEntries: 1, MaxAgeDays: 366},
		}
		for _, retention := range invalidCases {
			if _, err := client.PlanLanguageServerStateRetention(ctx, LanguageServerStateRetentionRequest{
				Retention:      retention,
				NowUnixSeconds: 100 * day,
			}); err == nil {
				t.Fatalf("retention %+v succeeded, want invalid_request", retention)
			} else {
				requireCode(t, err, CodeInvalidRequest)
			}
		}
	})
}
