// Package chaos composes test-local faults and recovery assertions.
package chaos

import (
	"slices"
	"testing"
)

// Fault pairs a test-local outage with its cleanup.
type Fault struct {
	Inject, Remediate func()
}

// Builder collects fault triggers and assertions for both phases.
type Builder struct {
	Name          string
	Faults        []Fault
	During, After []func(*testing.T)
}

// Build freezes the scenario and requires an outage and recovery checks.
func (b Builder) Build() func(*testing.T) {
	if b.Name == "" || len(b.Faults) == 0 || len(b.During) == 0 || len(b.After) == 0 {
		panic("chaos scenario requires a name, triggers and both validation phases")
	}
	faults, during, after := slices.Clone(b.Faults), slices.Clone(b.During), slices.Clone(b.After)
	return func(t *testing.T) {
		t.Helper()
		t.Log(b.Name)
		func() {
			for _, f := range faults {
				defer f.Remediate()
				f.Inject()
			}
			for _, check := range during {
				check(t)
			}
		}()
		for _, check := range after {
			check(t)
		}
	}
}
