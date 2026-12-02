package github_test

import (
	"testing"

	"github.com/KyleKing/gh-sweep/internal/github"
)

func TestScanRepoSecretRefs(t *testing.T) {
	t.Parallel()

	client := newEndpointClient(t)

	refs, err := client.ScanRepoSecretRefs("acme", "widgets")
	if err != nil {
		t.Fatalf("ScanRepoSecretRefs() error = %v", err)
	}

	paths, ok := refs["DEPLOY_KEY"]
	if !ok || len(paths) != 1 || paths[0] != ".github/workflows/ci.yml" {
		t.Errorf("refs[DEPLOY_KEY] = %v, want [.github/workflows/ci.yml]", paths)
	}
}

func TestScanRepoSecretRefsListWorkflowsError(t *testing.T) {
	t.Parallel()

	client := newEndpointClient(t)

	if _, err := client.ScanRepoSecretRefs("acme", "missing"); err == nil {
		t.Error("ScanRepoSecretRefs() error = nil, want error for a repo with no workflows endpoint")
	}
}

// TestDetectUnusedSecrets tests unused secret detection.
func TestDetectUnusedSecrets(t *testing.T) {
	t.Parallel()

	secrets := []github.Secret{
		{Name: "ACTIVE_SECRET", Scope: "org"},
		{Name: "UNUSED_SECRET", Scope: "org"},
		{Name: "REPO_SECRET", Scope: "repo", Repository: "owner/repo"},
	}

	workflowRefs := map[string][]string{
		"ACTIVE_SECRET": {".github/workflows/ci.yml"},
		"REPO_SECRET":   {".github/workflows/deploy.yml"},
		// UNUSED_SECRET is not referenced
	}

	usages := github.DetectUnusedSecrets(secrets, workflowRefs)

	if len(usages) != 3 {
		t.Errorf("Expected 3 usage entries, got %d", len(usages))
	}

	// Find UNUSED_SECRET
	var unusedUsage *github.SecretUsage
	for i := range usages {
		if usages[i].Name == "UNUSED_SECRET" {
			unusedUsage = &usages[i]
			break
		}
	}

	if unusedUsage == nil {
		t.Fatal("Expected to find UNUSED_SECRET usage")
	}

	if !unusedUsage.Unused {
		t.Error("Expected UNUSED_SECRET to be marked as unused")
	}

	if len(unusedUsage.ReferencedIn) != 0 {
		t.Errorf("Expected 0 references for UNUSED_SECRET, got %d",
			len(unusedUsage.ReferencedIn))
	}

	// Find ACTIVE_SECRET
	var activeUsage *github.SecretUsage
	for i := range usages {
		if usages[i].Name == "ACTIVE_SECRET" {
			activeUsage = &usages[i]
			break
		}
	}

	if activeUsage == nil {
		t.Fatal("Expected to find ACTIVE_SECRET usage")
	}

	if activeUsage.Unused {
		t.Error("Expected ACTIVE_SECRET to be marked as used")
	}

	if len(activeUsage.ReferencedIn) != 1 {
		t.Errorf("Expected 1 reference for ACTIVE_SECRET, got %d",
			len(activeUsage.ReferencedIn))
	}
}

// TestScanWorkflowForSecrets tests workflow scanning.
func TestScanWorkflowForSecrets(t *testing.T) {
	t.Parallel()

	workflowYAML := `
name: CI
on: [push]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - name: Run tests
        env:
          API_KEY: ${{ secrets.API_KEY }}
          DB_PASSWORD: ${{ secrets.DB_PASSWORD }}
          CUSTOM_VAR: ${{ vars.CUSTOM_VAR }}
        run: npm test
`

	refs := github.ScanWorkflowForSecrets(workflowYAML)

	expectedSecrets := map[string]bool{
		"API_KEY":     true,
		"DB_PASSWORD": true,
	}

	if len(refs) != len(expectedSecrets) {
		t.Errorf("Expected %d secret references, got %d: %v",
			len(expectedSecrets), len(refs), refs)
	}

	for _, ref := range refs {
		if !expectedSecrets[ref] {
			t.Errorf("Unexpected secret reference: %s", ref)
		}
	}

	// Should not include vars.CUSTOM_VAR (it's a variable, not a secret)
	for _, ref := range refs {
		if ref == "CUSTOM_VAR" {
			t.Error("Should not include variables (vars.*) in secret references")
		}
	}
}

// TestScanWorkflowMultipleFormats tests various secret reference formats.
func TestScanWorkflowMultipleFormats(t *testing.T) {
	t.Parallel()

	workflowYAML := `
name: Multi-format
jobs:
  deploy:
    steps:
      - run: echo "${{ secrets.TOKEN }}"
      - run: echo "${{secrets.ANOTHER_SECRET}}"
      - run: echo "${{ secrets.SPACED_SECRET }}"
      - run: echo "${{  secrets.EXTRA_SPACES  }}"
`

	refs := github.ScanWorkflowForSecrets(workflowYAML)

	expected := []string{"TOKEN", "ANOTHER_SECRET", "SPACED_SECRET", "EXTRA_SPACES"}

	if len(refs) != len(expected) {
		t.Errorf("Expected %d secrets, got %d: %v", len(expected), len(refs), refs)
	}

	// Convert to map for easier checking
	refMap := make(map[string]bool)
	for _, ref := range refs {
		refMap[ref] = true
	}

	for _, exp := range expected {
		if !refMap[exp] {
			t.Errorf("Expected to find secret '%s'", exp)
		}
	}
}
