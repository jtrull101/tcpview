package capture

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gopacket/gopacket/pcapgo"

	"github.com/jtrull101/tcpview/internal/export"
	"github.com/jtrull101/tcpview/internal/testsupport"
	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

// versionSection writes a version pair independently of the decoder.
func versionSection(order binary.AppendByteOrder, major, minor uint16) []byte {
	const versionOffset = 12
	data := limitSection(order, enhancedBlock, 4, false)
	versions := order.AppendUint16(nil, major)
	copy(data[versionOffset:], order.AppendUint16(versions, minor))
	return data
}

// TestOfflineVersionAdapter checks the bytes passed to pcapgo and the original header fingerprint.
func TestOfflineVersionAdapter(t *testing.T) {
	t.Parallel()
	const headerSize = 28
	for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
		for _, tc := range []struct{ major, minor, decoded uint16 }{
			{1, 0, 0}, {1, 2, 0}, {1, 1, 1}, {1, 3, 3}, {0, 2, 2}, {2, 2, 2},
		} {
			t.Run(fmt.Sprintf("%s/%d.%d", order, tc.major, tc.minor), func(t *testing.T) {
				t.Parallel()
				raw := versionSection(order, tc.major, tc.minor)
				want := versionSection(order, tc.major, tc.decoded)
				fingerprint := sha256.Sum256(raw[:headerSize])
				blocks := ngBlocks{input: bufio.NewReader(bytes.NewReader(raw))}
				got, err := io.ReadAll(&blocks)
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("wrong section bytes for decoder: %v", err)
				}
				if blocks.section == nil || blocks.section.digest != fingerprint {
					t.Fatal("lost original section fingerprint")
				}
			})
		}
	}
}

// TestOfflineVersionRecovery refuses a later incompatible section until the version is repaired.
func TestOfflineVersionRecovery(t *testing.T) {
	t.Parallel()
	prefix := versionSection(binary.LittleEndian, 1, 0)
	for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
		for _, tc := range []struct{ major, minor uint16 }{{1, 1}, {1, 3}, {2, 2}} {
			name := fmt.Sprintf("%s/%d.%d", order, tc.major, tc.minor)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				// Keep the prefix private for each injected fault and recovery.
				corrupt := append(bytes.Clone(prefix), versionSection(order, tc.major, tc.minor)...)
				repaired := append(bytes.Clone(prefix), versionSection(order, 1, 2)...)
				checkMetadataRecovery(t, name, "index record 2: "+pcapgo.ErrNgVersionMismatch.Error(), corrupt, repaired)
			})
		}
	}
}

// TestOfflineVersionIntegrity catches a same-size replacement even when both versions decode identically.
func TestOfflineVersionIntegrity(t *testing.T) {
	t.Parallel()
	for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
		t.Run(order.String(), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "version.pcapng")
			output := filepath.Join(dir, "selection.pcapng")
			stamp := time.Unix(1700000000, 0)
			write := func(minor uint16) func() {
				return func() {
					if err := os.WriteFile(path, versionSection(order, 1, minor), 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Chtimes(path, stamp, stamp); err != nil {
						t.Fatal(err)
					}
				}
			}
			restore := write(2)
			restore()
			file, err := OpenOffline(path)
			if err != nil {
				t.Fatal(err)
			}
			defer testsupport.Cleanup(t, file.Close)
			run := chaos.Builder{
				Name:   "section version changed without changing length or time",
				Faults: []chaos.Fault{{Inject: write(0), Remediate: restore}},
				During: []func(*testing.T){func(t *testing.T) {
					if err := file.verify(); err != nil {
						t.Fatal(err)
					}
					if p, err := file.Packet(0); !errors.Is(err, errCaptureChanged) || p.Raw != nil {
						t.Errorf("changed version returned %d bytes: %v", len(p.Raw), err)
					}
					if _, err := export.WriteSelection(output, file, []int{0}); !errors.Is(err, errCaptureChanged) {
						t.Errorf("wrong export error: %v", err)
					}
					if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("unexpected export: %v", err)
					}
				}},
				After: []func(*testing.T){func(t *testing.T) { checkOfflineExport(t, file, []int{0}) }},
			}.Build()
			run(t)
		})
	}
}

// TestOfflineVersionLoad alternates section versions and byte order, then reopens the full export in pcapgo.
func TestOfflineVersionLoad(t *testing.T) {
	t.Parallel()
	const pairs = 4096
	older := versionSection(binary.BigEndian, 1, 2)
	modern := versionSection(binary.LittleEndian, 1, 0)
	// Number packet bodies independently of section byte order to expose any dropped or reordered frame.
	const captured, trailer = 4, 4
	const timestampLow = 16
	const packetSize = 36
	const ticks = 2
	binary.BigEndian.PutUint32(older[len(older)-packetSize+timestampLow:], ticks)
	data := bytes.Repeat(append(older, modern...), pairs)
	for i := range 2 * pairs {
		start := (i+1)*len(older) - trailer - captured
		binary.BigEndian.PutUint32(data[start:], uint32(i))
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "mixed.pcapng")
	output := filepath.Join(dir, "selection.pcapng")
	if err := os.WriteFile(path, data, 0400); err != nil {
		t.Fatal(err)
	}
	file, err := OpenOffline(path)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, file.Close)
	if file.Len() != pairs*2 {
		t.Fatalf("indexed %d frames", file.Len())
	}
	all := make([]int, file.Len())
	for i := range all {
		all[i] = i
		if file.Metadata(i).SectionOffset != int64(i*len(older)) {
			t.Fatalf("wrong section for frame %d", i)
		}
	}
	if result, err := export.WriteSelection(output, file, all); err != nil || result.Packets != file.Len() {
		t.Fatal(result, err)
	}
	out, err := os.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer testsupport.Cleanup(t, out.Close)
	reader, err := pcapgo.NewNgReader(out, pcapgo.NgReaderOptions{WantMixedLinkType: true})
	if err != nil {
		t.Fatal(err)
	}
	const wireLength = 100
	for i := range all {
		wantTime := time.Unix(0, int64(ticks-i%2)*int64(time.Microsecond))
		raw, ci, err := reader.ZeroCopyReadPacketData()
		if err != nil || len(raw) != captured || binary.BigEndian.Uint32(raw) != uint32(i) || ci.Length != wireLength || !ci.Timestamp.Equal(wantTime) {
			t.Fatalf("exported frame %d: %x %+v %v", i, raw, ci, err)
		}
	}
	if _, _, err := reader.ZeroCopyReadPacketData(); err != io.EOF {
		t.Fatalf("trailing frame: %v", err)
	}
	if original, err := os.ReadFile(path); err != nil || !bytes.Equal(original, data) {
		t.Fatal("input changed", err)
	}
}
