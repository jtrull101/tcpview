package store

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport"
)

const (
	blockRecords  = 128
	payloadBytes  = 1024
	udpHeaders    = 14 + 20 + 8
	sequenceBytes = 8
)

// blockFrames varies payload entropy while preserving the same sequence and metadata.
func blockFrames(randomBody bool) []Packet {
	rng := rand.NewChaCha8([32]byte{1})
	packets := make([]Packet, blockRecords)
	const rate = 105000
	for i := range packets {
		p := archivePacket(time.Unix(1700000000, int64(time.Second)*int64(i)/rate).UTC(), "UDP 1024 bytes")
		p.Proto = ProtoUDP
		p.Raw = make([]byte, udpHeaders+payloadBytes)
		p.Length = len(p.Raw)
		p.HasLinkType = true
		p.LinkType = 1
		if randomBody {
			if n, err := rng.Read(p.Raw[udpHeaders:]); err != nil || n != payloadBytes {
				panic(fmt.Sprintf("test payload %d of %d bytes: %v", n, payloadBytes, err))
			}
		}
		binary.BigEndian.PutUint64(p.Raw[len(p.Raw)-sequenceBytes:], uint64(i))
		packets[i] = p
	}
	return packets
}

// TestArchiveEncoderBlockInputs guards against comparing different record lengths or identical bodies.
func TestArchiveEncoderBlockInputs(t *testing.T) {
	t.Parallel()
	plain, random := blockFrames(false), blockFrames(true)
	for i, p := range plain {
		raw := random[i].Raw
		if len(raw) != udpHeaders+payloadBytes || len(p.Raw) != len(raw) {
			t.Fatal("wrong frame length")
		}
		tail := len(raw) - sequenceBytes
		if bytes.Equal(raw[udpHeaders:tail], p.Raw[udpHeaders:tail]) || !bytes.Equal(raw[tail:], p.Raw[tail:]) || binary.BigEndian.Uint64(raw[tail:]) != uint64(i) {
			t.Fatalf("bad fixture at %d", i)
		}
	}
}

// BenchmarkArchiveBlocks measures encoding and optional independent compression, excluding all disk I/O.
func BenchmarkArchiveBlocks(b *testing.B) {
	benchmarkArchiveBatch(b, blockRecords)
}

// BenchmarkArchivePartialBlocks compares independent flushes without waiting for a full batch.
func BenchmarkArchivePartialBlocks(b *testing.B) {
	for _, count := range []int{1, blockRecords / 4, blockRecords / 2} {
		b.Run(strconv.Itoa(count), func(b *testing.B) { benchmarkArchiveBatch(b, count) })
	}
}

// benchmarkArchiveBatch holds the fixture and codec matrix constant across submission sizes.
func benchmarkArchiveBatch(b *testing.B, count int) {
	for _, format := range []struct {
		name   string
		binary bool
	}{{"JSONL", false}, {"binary", true}} {
		for _, fixture := range []struct {
			name   string
			random bool
		}{{"numbered", false}, {"random", true}} {
			for _, codec := range []struct {
				name  string
				level int
			}{{"plain", flate.NoCompression}, {"fast", flate.BestSpeed}, {"huffman", flate.HuffmanOnly}} {
				b.Run(format.name+"/"+fixture.name+"/"+codec.name, func(b *testing.B) {
					writer, err := NewArchive(ArchiveOptions{Dir: b.TempDir(), Binary: format.binary})
					if err != nil {
						b.Fatal(err)
					}
					defer testsupport.Cleanup(b, writer.Close)
					benchmarkBlock(b, writer, blockFrames(fixture.random)[:count], codec.level)
				})
			}
		}
	}
}

// benchmarkBlock reuses a compressor but resets its dictionary at every block boundary.
func benchmarkBlock(b *testing.B, writer *Archive, frames []Packet, level int) {
	var plain, encoded bytes.Buffer
	compressor, err := flate.NewWriter(&encoded, level)
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(frames) * payloadBytes))
	for b.Loop() {
		plain.Reset()
		for _, frame := range frames {
			data, err := writer.encode(&frame)
			if err != nil {
				b.Fatal(err)
			}
			plain.Write(data)
		}
		if level != flate.NoCompression {
			encoded.Reset()
			compressor.Reset(&encoded)
			if _, err := compressor.Write(plain.Bytes()); err != nil {
				b.Fatal(err)
			}
			if err := compressor.Close(); err != nil {
				b.Fatal(err)
			}
		}
	}
	size := plain.Len()
	if level != flate.NoCompression {
		size = encoded.Len()
		reader := flate.NewReader(&encoded)
		decoded, err := io.ReadAll(reader)
		if err != nil {
			b.Fatal(err)
		}
		if err := reader.Close(); err != nil {
			b.Fatal(err)
		}
		if !bytes.Equal(decoded, plain.Bytes()) {
			b.Fatal("compressed block changed archive bytes")
		}
	}
	b.ReportMetric(float64(size)/float64(len(frames)), "bytes/frame")
	b.ReportMetric(float64(b.N)*float64(len(frames))/b.Elapsed().Seconds(), "frames/s")
}
