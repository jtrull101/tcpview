package ui

import (
	"testing"

	"github.com/jtrull101/tcpview/internal/store"
	"github.com/jtrull101/tcpview/internal/testsupport"
)

// TestHDDPipeline keeps the old queue available to a draining source after a switch.
func TestHDDPipeline(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	session := store.NewArchiveSession()
	writer, err := store.NewArchive(store.ArchiveOptions{Dir: dir, Binary: true, HDD: true, Session: session})
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, writer.Close)
	m := Model{ring: store.NewRing(1, 0)}
	m.EnableArchive(writer, session.Reader(dir))
	m.EnableArchiveBuffering()
	m.startPipeline()
	old := m.pipeline
	m.pipeline = nil
	input := make(chan store.Packet, 2)
	frame := samplePacket(1)
	frame.Raw = make([]byte, 8<<20)
	input <- frame
	input <- samplePacket(2)
	close(input)
	old.Run(input)
	if stats := old.Progress(); stats.Failed != 0 || stats.Dropped != 0 || writer.Acknowledged() != 1 {
		t.Fatal(stats)
	}
}
