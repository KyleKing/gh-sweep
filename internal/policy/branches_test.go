package policy_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KyleKing/gh-sweep/internal/config"
	"github.com/KyleKing/gh-sweep/internal/github"
	"github.com/KyleKing/gh-sweep/internal/policy"
)

// branchFake serves a repo with one branch per orphan type plus a branch whose
// PR is still open, and records every DELETE so a test can assert what an
// apply actually removed.
func branchFake(deleted *[]string) roundTripFunc {
	return func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodDelete {
			*deleted = append(*deleted, req.URL.Path)

			return okBody(req, `{}`), nil
		}

		switch {
		case strings.HasSuffix(req.URL.Path, "/branches"):
			recent := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)

			return okBody(req, fmt.Sprintf(`[
				{"name":"merged","commit":{"sha":"a","commit":{"author":{"date":"2026-08-01T00:00:00Z"}}}},
				{"name":"closed","commit":{"sha":"b","commit":{"author":{"date":"2026-08-01T00:00:00Z"}}}},
				{"name":"nopr-old","commit":{"sha":"c","commit":{"author":{"date":"2026-01-01T00:00:00Z"}}}},
				{"name":"nopr-new","commit":{"sha":"d","commit":{"author":{"date":"%s"}}}},
				{"name":"nopr-work","commit":{"sha":"w","commit":{"author":{"date":"2026-01-01T00:00:00Z"}}}},
				{"name":"open","commit":{"sha":"e","commit":{"author":{"date":"2026-08-01T00:00:00Z"}}}}
			]`, recent)), nil
		case strings.HasSuffix(req.URL.Path, "/compare/main...w"):
			return okBody(req, `{"ahead_by":1,"commits":[],"files":[{"filename":"a.go"}]}`), nil
		case strings.Contains(req.URL.Path, "/compare/"):
			return okBody(req, `{"ahead_by":2,"files":[]}`), nil
		case strings.Contains(req.URL.Path, "/pulls"):
			return okBody(req, `[
				{"number":1,"title":"m","state":"closed","merged_at":"2026-08-02T00:00:00Z","head":{"ref":"merged"}},
				{"number":2,"title":"c","state":"closed","head":{"ref":"closed"}},
				{"number":3,"title":"o","state":"open","head":{"ref":"open"}}
			]`), nil
		case strings.Contains(req.URL.Path, "/repos/acme/widgets"):
			return okBody(req, `{"name":"widgets","full_name":"acme/widgets","default_branch":"main"}`), nil
		default:
			return okBody(req, `{}`), nil
		}
	}
}

func evaluateBranches(
	t *testing.T, grace *int,
) (*config.PolicyConfig, *github.Client, policy.RepoDrift, *[]string) {
	t.Helper()

	cfg := &config.PolicyConfig{
		Repositories: []string{"acme/widgets"},
		Branches: config.PolicyBranches{
			PruneMerged:   new(true),
			PruneClosed:   new(true),
			PruneNoPR:     new(true),
			NoPRGraceDays: grace,
		},
	}

	var deleted []string

	client, err := github.NewClientWithTransport(t.Context(), branchFake(&deleted))
	if err != nil {
		t.Fatalf("NewClientWithTransport() error = %v", err)
	}

	report := policy.Evaluate(client, cfg)
	if len(report.Repos) != 1 {
		t.Fatalf("Repos = %d, want 1", len(report.Repos))
	}

	drift := report.Repos[0]
	if drift.Err != nil {
		t.Fatalf("Evaluate() error = %v", drift.Err)
	}

	return cfg, client, drift, &deleted
}

func TestBranchPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		grace *int
		name  string
		want  string
	}{
		// "nopr-new" is inside the 21 day default; "open" has a live PR and "nopr-work" holds unmerged commits.
		{name: "unset grace falls back to the 21 day default", want: "merged,closed,nopr-old"},
		{name: "declared grace overrides the default", grace: new(36500), want: "merged,closed"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg, client, drift, deleted := evaluateBranches(t, tc.grace)

			names := make([]string, 0, len(drift.Prunable))
			for _, branch := range drift.Prunable {
				names = append(names, branch.Name)
			}

			if got := strings.Join(names, ","); got != tc.want {
				t.Errorf("prunable = %s, want %s", got, tc.want)
			}

			// Without --prune, an apply must touch no refs at all.
			if result := policy.Apply(client, cfg, drift, policy.ApplyOptions{}); result.Err != nil {
				t.Fatalf("Apply() without prune error = %v", result.Err)
			}

			if len(*deleted) != 0 {
				t.Fatalf("apply without PruneBranches deleted %v, want nothing", *deleted)
			}

			if result := policy.Apply(client, cfg, drift, policy.ApplyOptions{PruneBranches: true}); result.Err != nil {
				t.Fatalf("Apply() with prune error = %v", result.Err)
			}

			if len(*deleted) != len(names) {
				t.Errorf("deleted = %v, want the %d prunable refs", *deleted, len(names))
			}
		})
	}
}
