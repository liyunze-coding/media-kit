package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyMigrationAndExistingSQLiteDataPreservation(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Legacy schema with avg_reach and without sort_order + retired content
	legacyPath := filepath.Join(tempDir, "legacy.db")
	rawDB, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE content (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL);
		INSERT INTO content VALUES ('twitch_avg_reach', '100', 1);
		INSERT INTO content VALUES ('brand_name', 'CustomBrand', 1);
		CREATE TABLE platforms (
			name TEXT PRIMARY KEY,
			handle TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			followers INTEGER NOT NULL DEFAULT 0,
			avg_reach INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);
		INSERT INTO platforms VALUES ('youtube', '@yt', 'https://yt', 10, 5, 1);
	`)
	if err != nil {
		t.Fatalf("seed legacy db: %v", err)
	}
	_ = rawDB.Close()

	migrated, err := Open(legacyPath)
	if err != nil {
		t.Fatalf("Open on legacy db: %v", err)
	}
	defer migrated.Close()

	hasAvgReach, err := columnExists(migrated, "platforms", "avg_reach")
	if err != nil || hasAvgReach {
		t.Fatalf("expected avg_reach column dropped, hasAvgReach=%v err=%v", hasAvgReach, err)
	}
	hasSortOrder, err := columnExists(migrated, "platforms", "sort_order")
	if err != nil || !hasSortOrder {
		t.Fatalf("expected sort_order column added, hasSortOrder=%v err=%v", hasSortOrder, err)
	}

	content, err := GetContent(migrated)
	if err != nil {
		t.Fatalf("GetContent: %v", err)
	}
	if _, exists := content["twitch_avg_reach"]; exists {
		t.Fatalf("expected retired content key twitch_avg_reach removed")
	}
	if content["brand_name"] != "CustomBrand" {
		t.Fatalf("expected existing content preserved, got %q", content["brand_name"])
	}

	platforms, err := GetPlatforms(migrated)
	if err != nil {
		t.Fatalf("GetPlatforms: %v", err)
	}
	foundCustomYT := false
	for _, p := range platforms {
		if p.Name == "youtube" && p.Handle == "@yt" && p.Followers == 10 {
			foundCustomYT = true
		}
	}
	if !foundCustomYT {
		t.Fatalf("expected existing youtube platform preserved, got %#v", platforms)
	}

	// 2. Existing SQLite databases on disk (copied to temp so we never mutate local data)
	for _, candidate := range []string{
		filepath.Join("..", "..", "data", "media_kit.db"),
		filepath.Join("..", "..", "..", "data", "media_kit.db"),
	} {
		data, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		copyPath := filepath.Join(tempDir, strings.ReplaceAll(candidate, string(filepath.Separator), "_"))
		if err := os.WriteFile(copyPath, data, 0o644); err != nil {
			t.Fatalf("copy db %s: %v", candidate, err)
		}

		// Snapshot row counts before opening with Go backend
		beforeDB, err := sql.Open("sqlite", copyPath)
		if err != nil {
			t.Fatalf("open before db: %v", err)
		}
		beforeContent, err := GetContent(beforeDB)
		if err != nil {
			t.Fatalf("read before content: %v", err)
		}
		beforePlatforms, err := GetPlatforms(beforeDB)
		if err != nil {
			t.Fatalf("read before platforms: %v", err)
		}
		beforeCollabs, err := GetCollabs(beforeDB)
		if err != nil {
			t.Fatalf("read before collabs: %v", err)
		}
		beforeLocations, _ := GetTwitchLocations(beforeDB)
		beforeGenders, _ := GetAudienceGenders(beforeDB)
		beforeAgeGenders, _ := GetAudienceAgeGenders(beforeDB)
		beforeMonthlyViews, _ := GetMonthlyViews(beforeDB)
		_ = beforeDB.Close()

		existing, err := Open(copyPath)
		if err != nil {
			t.Fatalf("Open on %s: %v", candidate, err)
		}
		afterContent, err := GetContent(existing)
		if err != nil {
			t.Fatalf("GetContent on %s: %v", candidate, err)
		}
		afterPlatforms, err := GetPlatforms(existing)
		if err != nil {
			t.Fatalf("GetPlatforms on %s: %v", candidate, err)
		}
		afterCollabs, err := GetCollabs(existing)
		if err != nil {
			t.Fatalf("GetCollabs on %s: %v", candidate, err)
		}
		afterLocations, err := GetTwitchLocations(existing)
		if err != nil {
			t.Fatalf("GetTwitchLocations on %s: %v", candidate, err)
		}
		afterGenders, err := GetAudienceGenders(existing)
		if err != nil {
			t.Fatalf("GetAudienceGenders on %s: %v", candidate, err)
		}
		afterAgeGenders, err := GetAudienceAgeGenders(existing)
		if err != nil {
			t.Fatalf("GetAudienceAgeGenders on %s: %v", candidate, err)
		}
		afterMonthlyViews, err := GetMonthlyViews(existing)
		if err != nil {
			t.Fatalf("GetMonthlyViews on %s: %v", candidate, err)
		}
		_ = existing.Close()

		for k, v := range beforeContent {
			if k == "demographics_age" || k == "demographics_gender" || k == "demographics_location" || k == "twitch_avg_reach" {
				continue
			}
			if afterContent[k] != v {
				t.Fatalf("%s: content[%q] changed from %q to %q", candidate, k, v, afterContent[k])
			}
		}
		if len(afterPlatforms) < len(beforePlatforms) {
			t.Fatalf("%s: platforms lost: before=%d after=%d", candidate, len(beforePlatforms), len(afterPlatforms))
		}
		if len(afterCollabs) != len(beforeCollabs) {
			t.Fatalf("%s: collabs count changed: before=%d after=%d", candidate, len(beforeCollabs), len(afterCollabs))
		}
		if len(afterLocations) != len(beforeLocations) {
			t.Fatalf("%s: twitch_locations count changed: before=%d after=%d", candidate, len(beforeLocations), len(afterLocations))
		}
		if len(afterGenders) != len(beforeGenders) {
			t.Fatalf("%s: audience_genders count changed: before=%d after=%d", candidate, len(beforeGenders), len(afterGenders))
		}
		if len(afterAgeGenders) != len(beforeAgeGenders) {
			t.Fatalf("%s: audience_age_genders count changed: before=%d after=%d", candidate, len(beforeAgeGenders), len(afterAgeGenders))
		}
		if len(beforeMonthlyViews) > 0 && len(afterMonthlyViews) < len(beforeMonthlyViews) {
			t.Fatalf("%s: monthly_views lost: before=%d after=%d", candidate, len(beforeMonthlyViews), len(afterMonthlyViews))
		}
	}
}
