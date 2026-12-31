package remote

import (
	"slices"
	"testing"
)

// fault pairs a test-local outage with its cleanup.
type fault struct {
	inject, remediate func()
}

// scenarioBuilder collects fault triggers and assertions for both phases.
type scenarioBuilder struct {
	name          string
	faults        []fault
	during, after []func(*testing.T)
}

// build freezes the scenario and requires an outage and recovery checks.
func (b scenarioBuilder) build() func(*testing.T) {
	if b.name == "" || len(b.faults) == 0 || len(b.during) == 0 || len(b.after) == 0 {
		panic("chaos scenario requires a name, triggers and both validation phases")
	}
	faults, during, after := slices.Clone(b.faults), slices.Clone(b.during), slices.Clone(b.after)
	return func(t *testing.T) {
		t.Helper()
		t.Log(b.name)
		func() {
			for _, f := range faults {
				defer f.remediate()
				f.inject()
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
