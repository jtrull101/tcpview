package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// TestRenovateUpdates guards the public preset and the narrow indirect Go update rule.
func TestRenovateUpdates(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("renovate.json")
	if err != nil {
		t.Fatal(err)
	}
	type rule struct {
		MatchManagers     []string `json:"matchManagers"`
		MatchDepTypes     []string `json:"matchDepTypes"`
		MatchPackageNames []string `json:"matchPackageNames"`
		Enabled           bool     `json:"enabled"`
	}
	var policy struct {
		Extends      []string `json:"extends"`
		PackageRules []rule   `json:"packageRules"`
	}
	if err := json.Unmarshal(data, &policy); err != nil {
		t.Fatal(err)
	}
	const preset = "github>jtrull101/renovate-config:renovate-policy"
	// Leaving the private preset alongside the public one still stops the hosted app.
	if !slices.Equal(policy.Extends, []string{preset}) {
		t.Errorf("expected only the public Renovate policy, got %v", policy.Extends)
	}
	if len(policy.PackageRules) != 1 {
		t.Fatalf("expected one local package rule, got %d", len(policy.PackageRules))
	}
	r := policy.PackageRules[0]
	if !r.Enabled || !slices.Equal(r.MatchManagers, []string{"gomod"}) ||
		!slices.Equal(r.MatchDepTypes, []string{"indirect"}) ||
		!slices.Equal(r.MatchPackageNames, []string{"golang.org/x/net"}) {
		t.Error("missing targeted indirect x/net update rule")
	}
}
