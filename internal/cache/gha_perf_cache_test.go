package cache_test

import (
	"os"
	"testing"
	"time"

	"github.com/KyleKing/gh-sweep/internal/cache"
	"github.com/KyleKing/gh-sweep/internal/github"
)

func TestNewGHAPerfCacheManagerCreatesDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir() + "/nested"

	if _, err := cache.NewGHAPerfCacheManager(dir); err != nil {
		t.Fatalf("NewGHAPerfCacheManager() error = %v", err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Errorf("NewGHAPerfCacheManager() did not create %q as a directory: %v", dir, err)
	}
}

func TestLoadMissingCacheReturnsEmpty(t *testing.T) {
	t.Parallel()

	m, err := cache.NewGHAPerfCacheManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewGHAPerfCacheManager() error = %v", err)
	}

	loaded, err := m.Load("acme", "widgets")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.Repo != "acme/widgets" || len(loaded.Runs) != 0 {
		t.Errorf("cache = %+v, want empty acme/widgets", loaded)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	t.Parallel()

	m, err := cache.NewGHAPerfCacheManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewGHAPerfCacheManager() error = %v", err)
	}

	toSave := &cache.GHAPerfCache{Runs: []github.RunTiming{
		{RunID: 1, Workflow: "ci", DurationSeconds: 90, CreatedAt: time.Now()},
	}}

	if err := m.Save("acme", "widgets", toSave); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	loaded, err := m.Load("acme", "widgets")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if len(loaded.Runs) != 1 || loaded.Runs[0].RunID != 1 {
		t.Fatalf("loaded runs = %+v", loaded.Runs)
	}
	if loaded.Runs[0].Duration != 90*time.Second {
		t.Errorf("Duration = %v, want 90s (derived from DurationSeconds on load)", loaded.Runs[0].Duration)
	}
	if loaded.Repo != "acme/widgets" {
		t.Errorf("Repo = %q, want acme/widgets", loaded.Repo)
	}
}

func TestMergeRuns(t *testing.T) {
	t.Parallel()

	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

	existing := []github.RunTiming{{RunID: 1, CreatedAt: newer, Conclusion: "success"}}
	incoming := []github.RunTiming{
		{RunID: 1, CreatedAt: newer, Conclusion: "failure"}, // updates the existing run
		{RunID: 2, CreatedAt: older, Conclusion: "success"},
	}

	merged := cache.MergeRuns(existing, incoming)

	if len(merged) != 2 {
		t.Fatalf("merged = %+v, want 2 runs", merged)
	}
	if merged[0].RunID != 2 || merged[1].RunID != 1 {
		t.Errorf("merged not sorted oldest-first: %+v", merged)
	}
	if merged[1].Conclusion != "failure" {
		t.Errorf("existing run not overwritten by incoming: %+v", merged[1])
	}
}

func TestGetCachedRunIDsAndStats(t *testing.T) {
	t.Parallel()

	m, err := cache.NewGHAPerfCacheManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewGHAPerfCacheManager() error = %v", err)
	}

	if err := m.Save("acme", "widgets", &cache.GHAPerfCache{
		Runs: []github.RunTiming{{RunID: 5}, {RunID: 9}},
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	ids, err := m.GetCachedRunIDs("acme", "widgets")
	if err != nil {
		t.Fatalf("GetCachedRunIDs() error = %v", err)
	}
	if !ids[5] || !ids[9] || len(ids) != 2 {
		t.Errorf("ids = %v, want {5, 9}", ids)
	}

	count, updatedAt, err := m.Stats("acme", "widgets")
	if err != nil {
		t.Fatalf("Stats() error = %v", err)
	}
	if count != 2 || updatedAt.IsZero() {
		t.Errorf("Stats() = (%d, %v)", count, updatedAt)
	}
}

func TestClearAndClearAll(t *testing.T) {
	t.Parallel()

	m, err := cache.NewGHAPerfCacheManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewGHAPerfCacheManager() error = %v", err)
	}

	if err := m.Save("acme", "widgets", &cache.GHAPerfCache{}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err := m.Save("acme", "gadgets", &cache.GHAPerfCache{}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	if err := m.Clear("acme", "widgets"); err != nil {
		t.Fatalf("Clear() error = %v", err)
	}
	if err := m.Clear("acme", "widgets"); err != nil {
		t.Errorf("Clear() on an already-missing file should be a no-op, got: %v", err)
	}

	repos, err := m.ListCaches()
	if err != nil {
		t.Fatalf("ListCaches() error = %v", err)
	}
	if len(repos) != 1 || repos[0] != "acme_gadgets" {
		t.Errorf("ListCaches() = %v, want [acme_gadgets]", repos)
	}

	if err := m.ClearAll(); err != nil {
		t.Fatalf("ClearAll() error = %v", err)
	}

	repos, err = m.ListCaches()
	if err != nil {
		t.Fatalf("ListCaches() error = %v", err)
	}
	if len(repos) != 0 {
		t.Errorf("ListCaches() after ClearAll = %v, want empty", repos)
	}
}

func TestListCachesMissingDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir() + "/does-not-exist"

	m, err := cache.NewGHAPerfCacheManager(dir)
	if err != nil {
		t.Fatalf("NewGHAPerfCacheManager() error = %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("RemoveAll() error = %v", err)
	}

	repos, err := m.ListCaches()
	if err != nil {
		t.Fatalf("ListCaches() error = %v", err)
	}
	if repos != nil {
		t.Errorf("ListCaches() = %v, want nil", repos)
	}

	if err := m.ClearAll(); err != nil {
		t.Errorf("ClearAll() on a missing dir should be a no-op, got: %v", err)
	}
}
