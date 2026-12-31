package chaos

import "testing"

// TestRequiredPhases rejects scenarios that cannot verify both outage and recovery.
func TestRequiredPhases(t *testing.T) {
	t.Parallel()
	faults := []Fault{{}}
	checks := []func(*testing.T){func(*testing.T) {}}
	for name, b := range map[string]Builder{
		"unnamed":           {Faults: faults, During: checks, After: checks},
		"no triggers":       {Name: "test", During: checks, After: checks},
		"no outage check":   {Name: "test", Faults: faults, After: checks},
		"no recovery check": {Name: "test", Faults: faults, During: checks},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if recover() == nil {
					t.Fatal("accepted incomplete scenario")
				}
			}()
			b.Build()
		})
	}
}

// TestScenarioOrder verifies frozen triggers and reverse cleanup before recovery.
func TestScenarioOrder(t *testing.T) {
	t.Parallel()
	var sequence string
	record := func(label string) func() { return func() { sequence += label } }
	check := func(label string) func(*testing.T) { return func(*testing.T) { record(label)() } }
	b := Builder{Name: "ordering", Faults: []Fault{{record("a"), record("A")}, {record("b"), record("B")}}, During: []func(*testing.T){check("!")}, After: []func(*testing.T){check("?")}}
	run := b.Build()
	b.Faults[0] = Fault{}
	b.During[0] = nil
	b.After[0] = nil
	run(t)
	if sequence != "ab!BA?" {
		t.Fatal(sequence)
	}
}
