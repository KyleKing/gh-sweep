package github_test

import (
	"testing"

	"github.com/KyleKing/gh-sweep/internal/github"
)

func TestSplitRepo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input, owner, name string
		ok                 bool
	}{
		{"acme/widgets", "acme", "widgets", true},
		{"acme", "", "", false},
		{"", "", "", false},
		{"/widgets", "", "", false},
		{"acme/", "", "", false},
		{"acme/widgets/extra", "", "", false},
	}

	for _, tt := range tests {
		owner, name, ok := github.SplitRepo(tt.input)
		if owner != tt.owner || name != tt.name || ok != tt.ok {
			t.Errorf("SplitRepo(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tt.input, owner, name, ok, tt.owner, tt.name, tt.ok)
		}
	}
}
