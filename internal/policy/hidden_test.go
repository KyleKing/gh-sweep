package policy_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/KyleKing/gh-sweep/internal/config"
	"github.com/KyleKing/gh-sweep/internal/github"
	"github.com/KyleKing/gh-sweep/internal/policy"
)

type fakeTransport func(*http.Request) *http.Response

func (f fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp := f(req)
	resp.Request = req

	return resp, nil
}

func TestEvaluate_ReportsErrorNotDriftWhenAdminSettingsHidden(t *testing.T) {
	t.Parallel()

	const body = `{"name":"widgets","default_branch":"main","has_wiki":false}`
	transport := fakeTransport(func(*http.Request) *http.Response {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}
	})

	client, err := github.NewClientWithTransport(context.Background(), transport)
	if err != nil {
		t.Fatalf("NewClientWithTransport() error = %v", err)
	}

	yes := true
	report := policy.Evaluate(client, &config.PolicyConfig{
		Repositories: []string{"acme/widgets"},
		Settings:     config.PolicySettings{AllowSquashMerge: &yes},
	})

	if !report.HasErrors() || report.HasDrift() {
		t.Fatalf("Evaluate() = %+v, want an error and no drift", report.Repos)
	}
	if !errors.Is(report.Repos[0].Err, policy.ErrAdminSettingsHidden) {
		t.Errorf("Err = %v, want ErrAdminSettingsHidden", report.Repos[0].Err)
	}

	out, err := json.Marshal(report)
	if err != nil || !strings.Contains(string(out), "Administration: read") {
		t.Errorf("json = %s (err %v), want the error message", out, err)
	}
}
