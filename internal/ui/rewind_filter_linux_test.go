//go:build integration && performance

package ui

import (
	"fmt"
	"testing"
	"time"
)

// TestRewindFilterResponse times actual edits through the frame showing the complete new match count.
func TestRewindFilterResponse(t *testing.T) {
	t.Parallel()
	base := time.Unix(1700000000, 0)
	raw, err := tcpFrames(t, false)(0)
	if err != nil {
		t.Fatal(err)
	}
	source := newFakeSource()
	m := NewModelWithSource("eth0", source)
	const alternateEvery = 100
	const sparse = rewindExportCount / alternateEvery
	loadRewindHistory(t, &m, base, raw, rewindFixture{alternateEvery: alternateEvery})
	header := func(count int) string {
		return fmt.Sprintf("tcpview - rewound: eth0  (%d packets shown)", count)
	}
	controller, reader, done := startTerminalAt(t, m, offlineExportBudget, header(rewindExportCount))

	const trials = 20
	// Change the count on every edit so the renderer cannot reuse a previous header.
	steps := []struct {
		name, expression string
		count            int
		apply, open      [trials]time.Duration
	}{
		{name: "sparse", expression: "iface=eth1", count: sparse},
		{name: "all", expression: "proto=tcp", count: rewindExportCount},
		{name: "dense", expression: "iface=eth0", count: rewindExportCount - sparse},
		{name: "compound", expression: "src=10.0.0.0/24 dst=10.0.0.2 sport=1234 dport=443 proto=tcp", count: rewindExportCount},
		{name: "empty", expression: "dport=80", count: 0},
		{name: "clear", count: rewindExportCount},
	}
	for i := range trials {
		key := exportKeyTimer(t, controller, reader)
		for j := range steps {
			step := &steps[j]
			step.open[i] = key("/", "enter apply")
			step.apply[i] = key("\x15"+step.expression+"\r", header(step.count))
		}
	}
	if _, err := controller.WriteString("q"); err != nil {
		t.Fatal(err)
	}
	result := finishCaptureTerminal(controller, done)
	if n := m.archive.Acknowledged(); result.err != nil || !source.closed || n != uint64(rewindExportCount) {
		t.Fatalf("after filter edits: %d acknowledged, closed %t: %v", n, source.closed, result.err)
	}
	for _, step := range steps {
		open, apply := historyP95(step.open[:]), historyP95(step.apply[:])
		t.Logf("%s filter, %d matches, p95 open %v apply %v", step.name, step.count, open, apply)
		if open >= renderInterval || apply >= renderInterval {
			t.Errorf("%s filter exceeded %v", step.name, renderInterval)
		}
	}
}
