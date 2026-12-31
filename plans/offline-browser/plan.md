# Read-only capture browser

Open regular uncompressed PCAP and PCAPNG files with -read. Bypass device selection, privileges, SSH and archive setup. Index packet metadata and offsets in memory. Read raw bytes on demand and never write an automatic second copy.

- [x] Reproduce missing CLI path with an isolated fixture.
- [x] Index PCAP and mixed-interface PCAPNG and reject invalid or changed files.
- [x] Browse the full capture, filter, inspect frames, navigate packet timestamps and export all matches explicitly.
- [x] Verify read-only operation, large inputs, malformed and empty files, source interruption, sustained load, mutation and standard gates.

Preserve file order and original lengths. Use bounded rendered pages and streamed export. Memory scales with frame metadata. No timed replay or implicit disk cache.

## Verification

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | PCAPNG block bounds, packet offsets, independent timestamp and size changes | Passed |
| Integration | Compare classic PCAP through libpcap BPF against PCAPNG export on Linux | Passed |
| Positive | Full-file filters, forward and backward seeks, selection, mixed sections and link types | Passed |
| Negative | Invalid flags, gzip, damaged headers and trailers, empty matches | Passed |
| Stress | 2,001 frames across pages and 16 MiB record boundaries | Passed |
| Chaos | Truncated source, closed descriptor and failure during streaming export | Passed |
| Load | 10,000 frames with 1 KiB payloads indexed and read in reverse under ten seconds | Passed |
| Mutation | Changed Go code from b81859c | Passed (122 of 122) |

Seek uses a forward/backward choice because no other direction is valid. Pages allocate exactly the number of matching records being displayed. The direct export tests raised package coverage from 79.2% to 93.1%.

## Compiled terminal workflow

- [x] Launch the executable in a Linux PTY with read-only PCAP and PCAPNG fixtures.
- [x] Type a filter, inspect detail and dashboard, exercise empty matches and quit. Compare input bytes and check for unintended files.
- [x] Add the workflow to Linux CI and run make check locally.

Integration and positive coverage use real terminal frames. Negative coverage includes empty selections. Existing browser unit, stress, chaos and load suites cover indexing and file failures. No production mutation applies to this integration test.

On Linux the compiled CLI rendered five of ten TCP frames and two of four UDP frames in each PCAPNG byte order. Navigation, packet detail, dashboard, zero matches, keyboard exit and unchanged input bytes passed. The temporary directories contained only the original captures. The harness passed five repetitions under the race detector, tagged lint and make check. Hosted execution is pending.

## Untimed navigation

- [x] Reproduce incorrect dates and time jumps in mixed PCAPNG selections.
- [x] Mark missing times in table and detail. Seek between timed matches, using the nearest timestamp in the requested direction when starting without a time.
- [x] Verify filtered and all-untimed boundaries, repeated seeks, race checks, mutation and standard gates.

Unit and integration use the actual seek routine with a real PCAPNG file. Positive cases include the exact ten-second boundary. Negative cases include leading and trailing untimed frames and no valid time. Stress and load exercise repeated cross-page scans. Existing interruption coverage verifies stale source reads fail.

Before the fix, the table showed midnight, detail showed year 1 and backward navigation stopped on missing timestamps. The race-enabled mixed file and filtered selection tests passed, including 100 round trips across 4,095 untimed matches under ten seconds. A reverse-direction mutation required a new interior boundary case. The seven targeted overlays all failed as expected. Gremlins generated no mutants for this diff. The compiled terminal workflow and make check passed at 96.3% aggregate coverage. The default Linux loopback run reached 102,464 frames/s including shutdown with worst p95 under 17 ms.

## Classic PCAP snapshot length

- [x] Reproduce a lost snapshot length on a truncated frame and a header above the decoder limit.
- [x] Preserve the declared value in metadata and PCAPNG exports independently of read limits.
- [x] Verify unit boundaries, real file round trips, positive truncation, negative size violations, maximum snapshot length stress, source interruption, repeated reads and assignment mutations.

Before the change each declared length reopened as zero. The reader now retains the original header while capping decoder input at 16 MiB. Some legacy writers exceed a nonzero advertised snapshot length. Those files now fail validation to prevent exporting an inconsistent interface. Zero remains unspecified. Exact, truncated, maximum and out-of-bounds cases passed. Independent libpcap confirmed exported lengths. A truncated 10,000-record source left no partial export, then reopened and verified all frames within the ten-second budget after restoration. Race checks, make check (96.3%), the clamping overlay and five Gremlins mutants passed.

## PCAPNG capture limits

- [x] Reproduce oversized enhanced and legacy records and excess simple packet data.
- [x] Validate the capture length against the selected interface before publishing a record. Permit zero (no limit) and only alignment padding on simple packets.
- [x] Verify unit boundaries, both byte orders, interface and section scoping, export round trips, invalid inputs, stress, source disruption, load, mutation and make check.

Before validation, six malformed second sections in both byte orders were accepted. Both enhanced and legacy packet blocks now use the decoded interface limit. Simple packets allow at most three padding bytes. A declared limit of zero remains unrestricted by the interface, with the existing decoder size cap intact.

Valid mixed sections exported and reopened. A 10,000-section fixture was read before and after restoring a damaged final packet. Each complete pass met the ten-second budget. During damage the reader rejected the entire index. The race-enabled capture and UI tests, compiled terminal workflow, all nine Gremlins mutations and make check passed (96.4% aggregate).

### Transient writes during interactive browsing

- [x] Inject a temporary sibling file that disappears before the final directory check.
- [x] Monitor the private fixture directory from before launch until exit for writes, metadata changes and entry changes.
- [x] Verify all three compiled PTY cases, the injected fault, offline stress and recovery tests, mutation and make check.

Integration and positive coverage use the compiled browser. The negative mutation creates and removes a sibling. Existing unit, stress, chaos and load cases cover the reader. This adds Linux test instrumentation only.

A Go overlay created and removed a sibling copy before the keyboard workflow. The original test passed all three cases with the fault. With inotify active all three rejected the fault and passed without it. The watch covers the private fixture directory and its direct children only. Race-enabled offline tests, 10,000-frame load, classic and multi-interface recovery, integration lint and make check passed (96.4% aggregate). Gremlins selected no production mutants for this test-only change.

### In-place frame edits with restored modification time

- [x] Reproduce same-size frame replacement in classic PCAP and PCAPNG.
- [x] Compare requested frame bytes with the indexed digest before returning them.
- [x] Verify direct reads, partial export cleanup, recovery, existing load and stress bounds, mutation and make check.

Use generated two-frame captures and the chaos builder. Preserve the first frame, corrupt the second, restore the timestamp and require the failed selection to leave no output. Restore bytes and verify both frames. Exercise existing reader unit and load tests alongside compiled integration.

Before the fix both formats returned 64 edited bytes with stale metadata and completed the export. The index now stores a 32-byte SHA-256 digest per captured frame. Each raw read verifies the returned buffer. Short reads return no partial bytes. This covers requested payloads only. Header-only changes with restored timestamps still require reopening the file.

The race-enabled offline target now runs capture and UI cases. Short reads, both format faults, partial output cleanup, same-session recovery, 10,000-frame load, section stress and the compiled PTY cases passed. Gremlins killed both selected mutants. Make check passed with 96.4% aggregate coverage.

### Packet option boundaries

- [x] Test enhanced and legacy packets with options extending into the trailing block length.
- [x] Reject damaged option boundaries before publishing the index. Keep valid padded options and cross-section byte orders readable.
- [x] Verify format boundaries, partial index rejection, export, source recovery, stress, load, mutation and make check.

Use both byte orders and a valid preceding section. Unit coverage checks option length and alignment. Integration exercises open and export. Existing offline stress and chaos checks cover damaged final sections and restored inputs.

Four malformed legacy cases in both byte orders produced an index before validation. The reader now bounds each packet option against the space after the aligned payload and before the trailing length. The tests cover both packet types, padded and exact-fit values, overlong options and nonempty terminators. All valid selections reopened with the original frame bytes. Race-enabled offline tests, the compiled PTY, 10,000-frame load, 10,000-section stress and recovery, all 18 selected mutations and make check passed (96.5% aggregate).

### Section and interface option boundaries

- [x] Check whether a malformed metadata block at EOF publishes an incomplete index.
- [x] Verify the decoder rejects comments overlapping the final block trailer.
- [x] Exercise both byte orders, valid padded values, negative tail cases, unit boundaries, real exports, stress, load, recovery, mutation and make check.

Keep the existing section and interface fixtures. Compare identical files with only the declared comment length changed and use the existing chaos recovery harness for tail damage.

At e3f6642 the existing decoder rejected all four damaged tails. Valid padded comments passed before and after remediation, including selection export and reopen. No reader change was necessary. A temporary Go overlay that treated every packet read error as clean EOF failed all four cases. Gremlins selected no production mutants for the test-only change. The race suite including 10,000-frame load, 10,000-section recovery, compiled terminal tests and make check passed (96.5% aggregate).

### Classic timestamp fraction validation

- [x] Reproduce out-of-range timestamp fractions in each byte order and resolution, including a valid first record.
- [x] Validate raw subsecond fields before conversion and preserve the last valid tick.
- [x] Test truncated input, real files and read-only recovery, offline race, load and stress, terminal navigation, mutation and make check.

A timestamp fraction that reaches the next second can roll forward or overflow during conversion. Use the existing decoder and bounded buffered input. Keep the existing zero snapshot compatibility policy and PCAPNG behavior unchanged.

At 4895722 all four byte-order and resolution combinations accepted a second record whose subsecond field reached one full second. The reader now checks the original field before decoding. Valid last ticks, truncated headers, full-second and maximum integers, unchanged files and recovery after repair passed. See the [classic PCAP record layout](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcap-08.html#section-5) for timestamp units.

The Linux race suite covered real files, record limits, 10,000 frames in each format with timestamps and bytes verified in reverse, and injected damage followed by recovery. All three compiled terminal cases and strict docs passed. The initial lint run rejected a narrowing conversion. Comparing in int64 passed make check with 96.4% aggregate coverage. Gremlins killed all five selected mutations, skipped 808 and reported no uncovered mutants.

### Explicit whole-second interface resolution

- [x] Reproduce incorrect times with real little- and big-endian captures and both timestamp-bearing packet formats.
- [x] Preserve explicit decimal zero without changing the omitted microsecond default, other option values or any source bytes. Reject invalid resolution widths.
- [x] Verify isolated option handling, mixed sections, valid and malformed input, recovery, offline stress and load, terminal navigation, mutation and make check.

The [PCAPNG interface specification](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-05.html#section-4.2) defines decimal and binary negative exponents. Both zero exponents represent whole seconds. Only omission defaults to microseconds.

At 136cbef all four combinations of byte order and legacy or enhanced packet format returned one microsecond for an explicit one-second tick and accepted a two-byte resolution. The decoder buffer now uses the equivalent binary zero exponent for decimal zero. The original bytes, omitted defaults, packet options and other valid resolutions remain intact.

Unit scope, file integration, malformed width and repair, selection export and reopen, offline race tests including 10,000-frame load and multi-section stress, and all three compiled terminal cases passed. Gremlins killed all 14 selected mutants. make check passed with 96.5% aggregate coverage.

### Fractional interface clocks

- [x] Reproduce premature rounding in both timestamp-bearing block types and byte orders.
- [x] Scale the raw timestamp once, preserving whole seconds, signed offsets and timestamp-less packets.
- [x] Verify conversion boundaries (unit), mixed files and export (integration, positive), malformed metadata and repair (negative, chaos), large captures (stress, load), mutation and make check.

Keep ordinary decimal microsecond and nanosecond files on the existing decoder path.

At 01d17b2 a 1.5-second timestamp decoded as 1.499999744 seconds at 2^-10 resolution and 1.536870912 seconds at 2^-32. At 10^-20 maximum ticks decoded as 2.375235627 seconds instead of 0.184467440. For nonstandard clocks the browser now scales the full fraction using standard-library integer arithmetic. Ordinary microsecond and nanosecond files retain the decoder path. The pinned decoder still limits exponents to 63.

Signed offsets, missing timestamps, subnanosecond truncation, both byte orders and packet formats, source integrity, export and reopen, and recovery after malformed width or seconds overflow passed. Each combination indexed 10,000 fractional-clock sections within ten seconds under race instrumentation. The offline load suite and three terminal cases passed. Gremlins killed all four selected mutants. Five temporary overlays independently broke the high word, scale, offset, overflow guard and clock base. The isolated test rejected all five. make check passed with 97.0% capture and 96.5% aggregate coverage.

### Interface timestamp offsets

- [x] Reproduce short and long offsets and signed-second overflow on ordinary decimal clocks.
- [x] Check the eight-byte offset width before decoding and use checked arithmetic for nonzero offsets.
- [x] Verify isolated option scope, both byte orders and packet formats, valid negative offsets, damaged metadata and recovery, stress and load, mutation and make check.

Keep the common zero-offset path and read-only file contract unchanged.

At 4f4abcc both byte orders and both packet formats accepted seven- and nine-byte offsets and signed-second overflow at microsecond and nanosecond resolution. All four faults now reject the entire file. Signed offsets round-trip through selection export without changing source bytes. The packet option with the same code is untouched.

The offline race suite passed including remediation after each fault, 10,000-frame load and 20,000 alternating binary and offset clock sections per format and byte order. The three terminal cases passed, Gremlins killed all six selected mutants and make check passed with 96.5% aggregate coverage.

### Full PCAPNG exponent range

- [x] Reproduce the decoder limit above exponent 63 on valid little- and big-endian files.
- [x] Keep the source resolution per interface and use exact tick conversion even when the decoder cannot store the denominator in 64 bits.
- [x] Verify resolution boundaries and isolation (unit), read-only files and export (integration, positive), malformed clock width and repair (negative, chaos), repeated sections (stress, load), terminal, mutation and make check.

The resolution option stores a seven-bit exponent and a base bit. The browser exposes nanosecond precision and truncates smaller fractions only after scaling the complete tick count.

At 1c373b9 the eleventh packet failed with a decoder error for 2^-64 in all four combinations of byte order and packet format. Each interface now retains its clock separately. Only the private decoder buffer substitutes nanoseconds above the library limit. An explicit terminator followed by another option could override the clock, so reject trailing options and repeated terminators. An implicit end at the block boundary remains valid under the [PCAPNG option rules](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-05.html#section-3.5).

Boundary and terminator unit tests, alternating interface IDs, section resets, export and reopen, source integrity, fault and repair, 10,000-frame load and 30,000-section stress passed under the Linux race detector. Three terminal cases passed. Gremlins killed all 11 selected mutants. make check passed at 96.6% aggregate coverage and 97.1% capture coverage.

### Verify packet headers on deferred reads

- [x] Reproduce edited packet timestamps and lengths with unchanged frame bytes, size and mtime.
- [x] Bind the per-frame digest to its on-disk packet prefix and verify both in one read without retaining the original bytes.
- [x] Check unit boundaries, real PCAP and PCAPNG exports, valid and damaged records, large files, fault repair, load, mutation and make check.

- [x] Isolate the fixture writer's final close from the read-only terminal watch. A duplicated descriptor reproduced the same unexpected IN_CLOSE_WRITE event without launching the CLI. Keep all watched mutation events and exercise the negative control.

At 5699230 same-size timestamp and wire-length changes with the original mtime returned stale metadata and allowed export in both formats. Packet reads now verify the packet prefix together with the captured bytes in one read and expose only the frame. The digest excludes file-level headers, interface descriptions, padding and trailing options. Index-only metadata remains a snapshot.

Linux unit and integration tests passed for short reads, original capture browsing, correct exports and refusal of modified packets without leaving partial files. The chaos suite restored the originals and exported them successfully. Stress and load passed including 10,000 reverse-order reads per format within ten seconds. The initial terminal run observed a delayed writable close. Holding a duplicate fixture descriptor reproduced that exact event without a browser. Waiting for the fixture close before installing the original mutation watch passed eight parallel-case repetitions (24 cases). A temporary post-setup write failed all three cases. Gremlins killed all seven selected mutants. make check passed with 96.6% aggregate coverage.

### Shared capture headers

- [x] Reproduce undetected global, section and interface edits with matching size and mtime.
- [x] Verify the headers used by each packet before display or export.
- [x] Check unit and integration behavior, positive reads, negative edits, chaos recovery, stress, load and mutation coverage.

At 4b1bf5b edits to the PCAP link type, PCAPNG section and interface returned both packets and allowed export. Packet reads now verify the global header or the corresponding section and interface blocks using fingerprints taken before clock normalization. Index-only metadata remains a snapshot. Verification rereads the shared blocks per packet with at most 32 KiB of scratch per block. Large option blocks may increase export time.

Linux unit and terminal integration passed, including valid reads in both byte orders, closed descriptor errors, rejection of edited headers without partial exports and successful recovery after restoration. Offline stress and reverse-read load passed. The interface-loss mutation now targets the header field directly. All eight selected Gremlins mutations were killed. make check passed with 96.6% aggregate coverage.

### Section option boundaries

- [x] Exercise invalid section option endings after a valid packet in both byte orders and verify recovery without a partial index.
- [x] Apply the existing option checks to section metadata where needed. Check unit, integration, positive, negative, chaos, stress, offline load, mutation and the repository suite.

At 52575c1 both byte orders published a partial index when a final section contained bytes after the option terminator. Section options now pass through the existing aligned length and terminator checks before state changes. The unit and real-file suites passed valid comments, oversized comments, nonempty terminators, trailing bytes and successful export after each restoration for sections and interfaces. Race, stress, reverse-read load and three read-only Linux terminal cases passed. Gremlins killed all five selected mutants. make check passed at 96.6% aggregate coverage.

### Declared section length

- [x] Reproduce accepted PCAPNG length mismatches before EOF and another section. Cover both byte orders, exact, empty and unspecified lengths.
- [x] Validate byte counts excluding the section header. Check unit, integration, positive, negative, file recovery, stress, load, terminal, mutation and repository checks.

At 58ab578 all 20 invalid length cases returned an index. Following the [PCAPNG Section Header Block definition](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-05.html#section-4.1), the scanner now compares the declared span after the header with the byte count at the next header or EOF. The all-ones unspecified marker and empty sections remain valid.

Unit and real-file checks passed all 32 combinations of length, byte order and boundary. The 10,000-section recovery test rejected the truncated final section, restored the file and read every packet. Stress, offline load, export and read-only terminal checks passed. The initial lint run flagged a signed conversion. A tested guard now rejects inverted spans. All 11 selected mutations died. make check passed at 96.7% aggregate coverage.

### Portable round-trip properties

- [x] Generate valid classic captures independently in both byte orders and timestamp units. Verify exact frame bytes, original wire lengths and timestamps through reverse selection, export and PCAPNG reopen. Compare the source after closing.
- [x] Run fixed cases as ordinary tests across platform CI and exercise generated cases with the Linux fuzz suite. Check negative controls, offline stress, recovery, load, mutation and repository checks.

At 95b6011 CI exercised arbitrary Ethernet decode inputs but lacked a generated full file round trip. Eight portable seeds now cover both classic byte orders, microsecond and nanosecond clocks, the first and last representable ticks, single-byte and 65,535-byte frames, truncation and reversed selection at identical timestamps. Each case checks the original file after closing. Linux make fuzz completed 181,237 executions of the new target in ten seconds. Native Windows and macOS seed runs await CI.

Linux unit, real-file integration, positive, malformed input, stress, restoration, reverse-read load and terminal tests passed. A temporary selection-order mutation failed all eight seeds. Replacing wire length with capture length failed the four truncated seeds. make mutation passed metadata checks and selected no Gremlins targets for this test-only change. make check passed at 96.7% aggregate coverage.

### Ambiguous interface clocks

- [x] Reproduce conflicting resolution and offset options inside a single PCAPNG interface. Reject repeated clock fields before decoding and preserve repeated comments, packet options and independent interfaces.
- [x] Check unit, real-file integration, valid and malformed blocks, repeated sections under load, chaos restoration, UI and mutation checks.

At 0a104a1 direct option tests accepted both duplicated clock fields and the real-file test indexed a second resolution for both packet formats in both byte orders. Each interface now accepts at most one offset and one resolution, including when values repeat. The check resets for each block and ignores matching codes on packet blocks. Unit, real-file, positive, negative, 30,000-section stress and load, chaos restoration, Linux terminal and four changed-line mutation checks passed.

### Shared interface labels

- [x] Reproduce repeated allocation of sanitized interface labels per frame. Reuse one immutable label per interface description and reset it at each section boundary.
- [x] Check missing, printable and control-containing names, section reuse, exact-limit names, offline load, recovery, malformed inputs and mutations.

At e16c3aa both unnamed and control-containing labels retained a second backing string on frame 1. Labels now share one immutable string per interface. A temporary Linux benchmark opened and closed two sections of 512 frames each, the first with a 65,535-byte label starting with ESC and the second with a short name. Two five-iteration runs measured 39.60 MB allocated and 195–199 ms per index before, 1.92 MB and 2.43–2.63 ms after. This measures a worst-case label fixture and excludes file generation.

Linux label unit, real-file indexing, positive, negative, repeated sections, stress, chaos restoration, load and offline terminal tests passed. Mutation killed 2/2 selected changes. make check passed at 96.6% aggregate coverage.

### Header verification cost

- [x] Benchmark the classic and PCAPNG header checks on each packet read, including large options. Keep every content check independent of timestamps and prior reads.
- [x] Reduce transient allocation with bounded scratch storage. Verify exact chunk boundaries, corruption in later chunks, truncation, restoration, concurrent access, load, terminal and mutation gates.

Linux make benchmark-offline-headers compared f7517c9 with an 8 KiB per-call buffer and a fixed count of reads. Classic, two-header and large-option checks went from 232, 512 and 33,216 heap bytes to zero each. Times fell from 1,224 to 590 ns, 2,772 to 1,155 ns and 79,221 to 38,037 ns respectively. These checks isolate header verification, excluding packet bytes and file stat.

Removing a manual read increment in the first implementation timed out mutation. The final implementation derives each offset from a bounded chunk index and killed 8/8 mutations. Linux unit, parallel real-file, valid and corrupt header, truncation, restoration, offline stress, load and terminal tests passed. make check passed at 96.6% aggregate coverage.

### Verify the complete packet block on reread

- [x] Reproduce same-size edits to a packet trailer, padding and options with the original modification time. Require inspection and export to reject the edited frame and recover after restoration.
- [x] Keep exported payloads exact and bounded. Verify classic and PCAPNG reading, large options, race, load, mutation and repository checks.

At fee11af changes to padding, a 16 KiB comment and a trailer survived inspection and export when the file size and timestamp were restored. The index now includes every packet block byte in its fingerprint and stores the suffix length. One reread covers the whole block within the existing 16 MiB bound. The returned slice ends at the captured payload and has no extra capacity. Its backing allocation can retain the entire block while the frame is in use.

Linux race tests rejected each edit without publishing a partial file and exported correctly after restoration. The compiled terminal passed classic PCAP and both PCAPNG byte orders. Three million frames per format reached worst filter or navigation p95 of 88.18 ms for PCAP and 57.01 ms for PCAPNG. Fuzzing, six selected mutations, strict documentation and make check passed with 97.0% aggregate coverage.

### Bound packet option storage during full-block verification

- [x] Measure real packet reads with 64-byte frames and increasing comment sizes. Keep normal reads in one record I/O.
- [x] Stream excess options with fixed scratch space. Test short reads, same-time edits and restoration, compiled inspection, large files, mutation and repository checks.

On Linux at 3fa9242 the benchmark read a 64-byte packet with no comment, 16 KiB and 1 MiB of comments. Allocations per read fell from 304, 18,640 and 1,056,988 bytes respectively to 304, 320 and 320 bytes. The payload allocation includes the record prefix and up to seven following bytes. An 8 KiB verification buffer handles the rest without retaining those bytes. The final plain-frame sample took 4.74 µs compared with 3.68 µs before and 3.19 µs in the first modified trial. No plain-frame speedup is established.

The first mutation run left the one-read limit untested. Checking the inline byte count caught that fault and the final run killed 17 of 17 selected mutants. Race, first and last option chunk truncation, edit and restore, both PCAPNG byte orders in the terminal, fuzzing and make check passed. Worst filter and seek p95 across three million frames per format was 43.06 ms for PCAP and 40.37 ms for PCAPNG.

## Fully buffered packet verification

- [x] Compare production and instrumented allocation profiles. Normal header verification allocates zero heap bytes. The race and atomic coverage build allocates an 8 KiB buffer per call.
- [x] Hash the complete in-memory record directly when no unread suffix remains. Test exact digest matching, changed data, truncated options, concurrent reads, benchmarks, fuzz and mutation checks. Preserve raw slice bounds and independent header verification.

One verification buffer per packet is reused for the option tail, interface and section. With race and atomic coverage, plain PCAPNG reads fell from 24,880 to 8,496 B/op and 1 MiB option reads from 24,896 to 8,512 B/op. Normal builds kept 304 and 320 B/op respectively. No production throughput claim follows from the instrumented comparison.

Four-core race and atomic coverage passed with flow navigation at 4.06 s and whole-second variants at 3.90 to 5.35 s. Three-million-frame HDD detail p95 reached 9.43 ms for PCAPNG and 10.26 ms for PCAP. Terminal browsing, eight fuzz targets, all seven selected mutants under the 4 GiB limit and make check passed locally with 97.2% aggregate coverage.

## Compiled browser rejection paths

- [x] Run the compiled browser on each reference capture with its final byte removed. Require status 1, the affected record number on stderr, empty stdout and no transient or persistent filesystem changes.
- [x] Verify valid browsing, race checks, summary mode, large HDD detail reads and repository checks.

At 26b07d3 both byte orders of the pinned PCAPNG fixture reached terminal startup after removal of the final trailer byte. Six generated cases also exposed a partial index when the last packet block had only one byte present. The parser reads a complete block before handing bytes to pcapgo. Wrapping its unexpected EOF keeps the dependency from mistaking that failure for a clean block boundary while preserving errors.Is.

After the fix, every one of 178 partial lengths was rejected for simple, legacy and enhanced packets across both byte orders. Exact boundaries opened correctly. The compiled browser passed all six valid and damaged input cases with no directory mutations. Headless summary tests produced no partial report, then recovered after restoration. Offline race tests, fuzz and the selected mutation passed (1 killed, 1,191 skipped by the diff filter). HDD detail p95 after cache advice was 8.97 ms on PCAPNG and 36.61 ms on PCAP with three million frames each.

## PCAPNG interface statistics

- [x] Test both byte orders after a valid packet. Cover the fixed fields, padded options, timestamps, counters, malformed data and restoration.
- [x] Reject incomplete statistics before publishing the packet index. Preserve valid optional and unknown fields.
- [x] Verify unit, real-file, positive, negative, stress, chaos, load, race, mutation and repository checks.

At 65ff624 the reader accepted a 20-byte statistics block and published an index for malformed timestamps and counters in both byte orders. Boundary tests now require at least 24 bytes and check option framing, seven fixed-width values, unknown options and restoration. The 10,000-section recovery test includes statistics in the preceding 9,999 sections. Offline race checks, the compiled terminal, summaries and strict docs passed. All 14 selected mutations were killed under a 4 GiB limit, with 1,192 skipped by the diff filter.

The static Linux build passed the same six compiled browser cases. Under a two-CPU quota with race and atomic coverage, the four whole-second clock cases took 2.10–3.10 seconds each and flow navigation took 2.21 seconds. The full local make check passed at 97.3% aggregate coverage. Hosted CI on this revision is still outstanding.

## PCAPNG name resolution

- [x] Test trailing invalid records and options after valid packets, in both byte orders. Verify summary refusal and repair.
- [x] Check record lengths, address widths, terminated names, required end record and DNS options against the PCAPNG draft section 4.5. Ignore unknown records and avoid retaining unused names.
- [x] Verify real files, unchanged bytes, interleaved blocks, malformed input recovery, long runs, compiled summary, race, load and mutations.

At 7027a81 the original 28 malformed inputs published an index, and the compiled CLI printed 407 bytes for a missing end record in each byte order. Tests now reject 34 malformed cases and verify recovery, unchanged input and interleaved reads including 90,000 name blocks per byte order. The validator follows [PCAPNG section 4.5](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-05.html#section-4.5). Unknown records remain skippable within their declared boundaries.

Race checks, compiled summary and terminal tests, strict docs, all four three-million-frame offline response trials, Windows CLI and capture test cross-compilation and make check passed. Dense classic reverse seek reached 92.49 ms p95. Bounded mutation killed 23/23 selected mutants with 1,208 skipped. Aggregate coverage was 97.4%. Native Windows and macOS verification remains pending.

## Kernel-enforced read-only input

- [x] Run the compiled PTY suite with each fixture directory, working directory and HOME on a private read-only bind mount. Keep the original writable-directory tests to detect transient changes.
- [x] Require the actual mount to be read-only before launch and verify a writable mount fails the test.
- [x] Verify both PCAPNG byte orders and classic PCAP, including truncated final records, with Linux user namespaces enabled.

## Bound index growth on large captures

- [x] Reproduce high peak memory on a three-million-frame classic capture. At 8320cc2 the compiled summary used 3,617,688 and 3,310,400 KiB peak RSS. The latter failed a 2 GiB diagnostic budget. The compiled terminal and generator together hit the 4 GiB scope limit.
- [x] Keep completed blocks stable and test access on both sides of block boundaries.
- [x] Verify identical summaries, malformed input, interrupted reads, race, load, real terminal, mutation and repository checks.

The first growth test failed at record 32,769. The index now retains full blocks and a growing tail. Classic summary peak RSS fell from 3,310,400 to 1,425,752 KiB on the same 3,282,000,024-byte file, with identical output. The first segmented PCAPNG terminal run missed dashboard p95 at 100.72 ms. Reading packet fields in place avoided a full packet copy in the summary loop.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Count, timestamp, packet length and capture length across two rollovers | Passed |
| Integration | Compiled Linux browser on private read-only mounts for PCAP and PCAPNG | Passed |
| Positive | Exact summary, clock reset at rollover, packet bytes and file digest | Passed |
| Negative | Truncated final record after rollover rejected at the correct absolute position | Passed |
| Stress | Generator and browser share 4 GiB with swap disabled for three million records | Passed |
| Chaos | File replacement, interrupted reads and repair, including malformed tail recovery | Passed |
| Load | Four model trials, two disk trials and two terminal trials on the shared HDD | Passed |
| Mutation | Bounded changed-code run selected and killed 13 mutants, 1,235 skipped | Passed |

The new terminal gate completed 200 actions per format, with worst p95 of 83.87 ms. Windows cross-compilation passed. Native platform checks remain separate.

The first concurrent coverage run exceeded the 10-second clock gate. The growth unit test now appends decoded records directly, leaving full decoding to the file-based rollover test. Two concurrent race and atomic coverage runs plus make check passed with unchanged deadlines and 97.5% aggregate coverage.

## Avoid discarded decoding work

- [x] Reproduce concurrent clock workload overruns. All four byte-order and packet-block cases exceeded the unchanged 10-second gate at 44b5e13 in make check, from 11.05 to 11.67 seconds. Two instrumented capture-only runs passed. Profiling identified block reads and per-frame metadata decoding as contributors.
- [x] Keep live summaries and avoid formatting discarded offline summaries. Check short Ethernet captures against the decoder.
- [x] Verify the original workload alongside other packages, clock faults, mixed link types, large read-only captures, race, mutation and full checks.

The revised decoder passed two concurrent full race and atomic coverage runs. All eight clock cases completed in 5.33–8.15 seconds. The first compiled classic dashboard trial missed 100 ms at 100.025 ms p95. Accumulating consecutive frames of one protocol before updating its map entry reduced dashboard p95 to 66.54 ms for classic PCAP and 66.67 ms for PCAPNG on this workload.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Ethernet lengths 1, 13 and 14 plus a short raw IP frame against live decoding | Passed |
| Integration | Compiled read-only terminal for both formats on the rotational HDD | Passed |
| Positive | Six byte-identical summaries against 44b5e13 for 300,007 mixed TCP, UDP, ICMP and truncated frames | Passed |
| Negative | Empty selection, incomplete Ethernet headers and truncated final records | Passed |
| Stress | Three million indexed frames per format in separate 4 GiB scopes | Passed |
| Chaos | Malformed clock, offset overflow, damaged interfaces and recovery | Passed |
| Load | Six million private loopback frames per format with 12 GiB ceiling and competing syncs, zero drops | Passed |
| Mutation | Seven selected mutants killed with 1,247 skipped by the bounded changed-code run | Passed |

## Filter indexed packets in place

- [x] Compare read-only field access and copying all metadata for multi-field, partial and empty selections.
- [x] Keep the index immutable, share the live matching rules and verify order and bytes against libpcap.
- [x] Check CLI summaries, keyboard workflows, failure recovery, stress, race, mutation and terminal load.

At 34b7c3f a temporary benchmark scanned 524,288 indexed records with alternating TCP and UDP. Four observations per version in paired order measured mean scan times of 12.65 to 6.68 ms for an address and port query, 12.43 to 4.11 ms for TCP, and 11.68 to 2.75 ms for an absent port. Both variants allocated zero bytes in the loop. The read-only view exposes just the six filter values. The existing value-based API delegates to the same matching rules.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | All six fields, each mismatch, zero filter and empty packet | Passed |
| Integration | Compare exported frames with libpcap and 48 CLI summaries with tcpdump | Passed |
| Positive | Match all, half and the eleven frames adjacent to three block boundaries | Passed |
| Negative | Absent port, missing addresses and invalid expressions | Passed |
| Stress | Three million frames under a 4 GiB ceiling for both capture formats | Passed |
| Chaos | Concurrent matching and indexed file replacement and recovery | Passed |
| Load | Four model and four terminal trials. Multi-field filter p95 reached 63.48 ms in the model and 83.84 ms through the terminal | Passed |
| Mutation | Bounded changed-code run killed all 14 selected mutants with 1,241 skipped | Passed |

Terminal timings include key decoding, filtering, page construction and screen delivery. The isolated scan improvement did not translate to a consistent end-to-end speedup.

## Enhanced packet option widths

- [x] Reproduce truncated and oversized fixed fields in the second section for both byte orders.
- [x] Validate enhanced option widths without applying their semantics to unrelated blocks. Preserve extension options.
- [x] Verify rejection and recovery, CLI output, round trips, race, load, mutation and repository gates.

At 71d88f0 all 16 malformed second sections opened. A short flags field after four valid records produced 483 bytes of summary output and a successful exit in each byte order. Check fixed widths and the presence of the variable option type during indexing. Unknown extensions remain opaque.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Fixed widths, empty comments, unknown extensions and single-byte discriminators | Passed |
| Integration | Compiled CLI rejects malformed final metadata with exit 1, no stdout and unchanged input. Linux read-only terminal suite | Passed |
| Positive | Reopen both byte orders and export both records after repair | Passed |
| Negative | Eight malformed option cases per byte order, including lengths that fit the padded block | Passed |
| Stress | 125,424 offline round-trip fuzz executions, three million frames per workload in a 4 GiB no-swap scope | Passed |
| Chaos | Replace the second section with invalid metadata, reject the index, restore and reopen | Passed |
| Load | All four offline model workloads passed the original 100 ms p95 threshold | Passed |
| Mutation | All five selected changes killed in the bounded run, 1,277 skipped | Passed |

## Enhanced packet option multiplicity

- [x] Reproduce duplicate single-value fields in both byte orders.
- [x] Require unique flags, queue, drop count, packet ID and process/thread pair per enhanced packet. Preserve repeated comments, hashes, verdicts and extensions.
- [x] Verify restoration, independent blocks, summary, race, load, mutation and repository gates.

At a49e73e the reader opened all ten conflicting fixtures. Per-block state now records only the five single-value option codes from the Enhanced Packet Block option table. The CLI fixtures repeat identical flags and the browser fixtures use conflicting values.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Per-code validation and opaque variable-width options | Passed |
| Integration | Both byte orders through the compiled CLI, no partial report or source changes, private read-only terminal tests | Passed |
| Positive | Independent packet fields, repeated comments, verdicts, hashes and unknown extensions | Passed |
| Negative | Five duplicate option types in both byte orders | Passed |
| Stress | Separate duplicates with 4,096 valid options | Passed |
| Chaos | Damage the second block, reject the file, restore and export both frames | Passed |
| Load | All four three-million-frame workloads passed the 100 ms p95 gate under 4 GiB without swap | Passed |
| Mutation | Explicit state-loss fault caught. Five selected Gremlins changes killed, 1,277 skipped | Passed |

### Interface statistics option multiplicity

- [x] Reject duplicate standard timestamps and counters within a block per [PCAPNG statistics options](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-05.html#section-4.6).
- [x] Verify both byte orders, independent blocks, repeated extensions, fault recovery, load and mutation.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Validate all seven statistics fields through the indexer | Passed |
| Integration | Open real files in both byte orders and run read-only mount tests | Passed |
| Positive | Reuse fields across blocks and repeat comments and extensions | Passed |
| Negative | Reject identical and conflicting duplicates without publishing an index | Passed |
| Stress | Separate duplicates by 8,192 repeatable options | Passed |
| Chaos | Inject a malformed second statistics block and reopen after repair | Passed |
| Load | Four three-million-frame browser workloads under 4 GiB without swap, maximum p95 41.04 ms | Passed |
| Mutation | Explicit state loss and 9 of 9 selected Gremlins mutants killed, 1,292 skipped | Passed |

### Interface option validation

- [x] Check interface option widths and multiplicity per [PCAPNG table 3](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.2). Preserve existing clock handling, repeated addresses and opaque extensions.
- [x] Exercise both byte orders, malformed trailing interfaces, recovery, large option lists, read-only browsing, load and bounded mutations.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Per-code width and repetition rules in both byte orders | Passed |
| Integration | Real captures with trailing interfaces and the read-only mount suite | Passed |
| Positive | Repeated addresses, per-interface names, comments and unknown extensions | Passed |
| Negative | Short and wide fields, missing filter type and duplicate single-value options | Passed |
| Stress | Separate repeated options with 4,096 extensions | Passed |
| Chaos | Reject an invalid trailing interface without a partial index, restore and reopen | Passed |
| Load | Four three-million-frame workloads under 4 GiB without swap, maximum p95 47.02 ms | Passed |
| Mutation | Explicit state-loss fault caught, all 10 selected Gremlins changes killed and 1,301 skipped | Passed |

### PCAPNG option multiplicity in draft 06

- [x] Exercise multiple process/thread options, duplicate section and DNS metadata in both byte orders. Draft 06 [allows multiple candidate processes](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.3), superseding the draft 05 rule above.
- [x] Keep every process/thread field exactly eight bytes. Enforce per-block uniqueness for [section metadata](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.1) and [DNS metadata](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.5).
- [x] Check the parser, read-only terminal, export, summary, race, load and mutation gates.

The original reader at 4846925 rejected the second valid process/thread pair and exposed an index for every duplicated section and DNS field tested. The new checks require the expected record number and reject a partial index. The compiled CLI also passed 14 independent fixtures per byte order. Valid process metadata left the JSON output unchanged. Invalid captures returned an error without a partial report. All input bytes remained unchanged.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Option validation for both byte orders | Passed |
| Integration | Real captures through indexing, export, CLI and read-only PTY | Passed |
| Positive | Repeated process/thread pairs, comments and extensions, independent blocks | Passed |
| Negative | Duplicate single-value metadata and malformed process/thread pairs | Passed |
| Stress | Thousands of intervening options | Passed |
| Chaos | Reject damaged trailing block, restore and reopen without an incomplete index | Passed |
| Load | Three million frames per offline workload, p95 below 100 ms | All eight passed on rotational ext4 with 4 GiB and no swap. Slowest p95 was 46.25 ms on the initial array implementation and 63.30 ms on the final bit mask with custom extension checks |
| Mutation | Bounded Gremlins and explicit removal of repeat checks | Passed, 13 of 13 selected killed, 1,397 skipped. Interleaving the three single-value codes caught the assignment that forgot earlier fields. Explicit state-loss mutation caught |

### PCAPNG custom extension boundaries

- [x] Test missing Private Enterprise Numbers in [custom options](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-06.html#section-3.5.1) and [custom blocks](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-06.html#section-4.8). Padding and the trailing block length cannot supply those bytes.
- [x] Keep vendor data opaque, allow repeated extensions, and retain offsets through skipped blocks.
- [x] Verify both byte orders at the option boundary, real file indexing, read-only terminal, CLI summary and packet export. Inject truncation after a valid packet and restore it. Exercise large repeated options, eight three-million-frame loads and bounded mutation.

Before the change the compiled CLI printed a summary for a bare 12-byte custom block. All four custom option codes accepted fields shorter than the enterprise number. Test both copy modes, binary and text options, and an unrelated unknown code.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Declared option widths zero through five | Passed |
| Integration | File indexing and selection export in both byte orders, 134 independent CLI fixtures | Passed |
| Positive | Repeated vendor fields, minimum four-byte ID, unknown extensions | Passed |
| Negative | Short ID hidden by padding or the block trailer | Passed, no partial CLI output and original bytes unchanged |
| Stress | 1,024 repetitions of each vendor option in one packet | Passed |
| Chaos | Replace the malformed block between packets and verify both on re-export | Passed |
| Load | Eight three-million-frame workloads under 4 GiB without swap | All 64 p95 measurements passed. Slowest was 63.30 ms selecting a flow across a long timestamp gap |
| Mutation | Bounded Gremlins against 8857cb0 with all parser changes | Passed, 16 selected killed and 1,397 skipped |

The final read-only PTY run measured a worst interaction p95 of 50.60 ms for PCAP and 66.88 ms for PCAPNG. Startup took 6.58 and 7.88 seconds respectively. Strict docs and make check passed at 97.7% aggregate coverage. The ten fuzz targets passed, including 96,882 PCAP and 135,323 PCAPNG executions. Three four-core runs of the previous Linux timing failures with race and atomic coverage passed, reaching 3.70 s for the slowest clock case and 1.42 s for 100 flow selections.

### Classic PCAP reserved link flags

The [PCAP file header](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcap-09#section-4) recommends rejecting the ten Reserved3 bits and the separate R bit. The decoder converts the 32-bit network field directly to a 16-bit link type. Inspect the original word before that conversion loses the flags. Preserve the existing compatibility policy for zero snapshot lengths. Ignore the historical timezone and accuracy fields. Leave FCS bytes and the link type intact.

- [x] Reproduce acceptance of all 88 malformed inputs in a compiled CLI with 40 valid controls. Test both packet counts, both byte orders and both timestamp resolutions.
- [x] Reproduce in the permanent real-file suite, then check the full word before publishing an index.
- [x] Verify all high words in memory and repair the malformed files through the shared chaos harness.
- [x] Recheck summaries, exports, terminal navigation, load, mutation and the combined repository gates.

| Coverage | Scenario | Result |
| --- | --- | --- |
| Unit | Enumerate allowed FCS flags independently of the implementation | Passed, all 65,536 high words |
| Integration | File index, CLI, PCAPNG export and reopen | Passed under race detection. All 62 named CLI results passed for native and staged static Linux builds |
| Positive | FCS length and presence flag, old timezone and accuracy fields | Passed, 40 independent valid files with unchanged contents and metadata |
| Negative | Each reserved bit alone, both byte orders and resolutions, zero or two packets | All 88 files published an index before the fix. All were rejected afterwards with no summary and unchanged input |
| Stress | Bounded parser fuzzing | All ten targets passed, including 118,614 PCAP and 175,628 PCAPNG executions |
| Chaos | Replace damaged captures and reopen after repair | Passed, including export of both repaired packets |
| Load | Three-million-frame read-only terminal runs under 4 GiB without swap | Passed at worst p95 of 66.78 ms for PCAP and 66.71 ms for PCAPNG. Startup took 6.43 and 7.29 seconds respectively |
| Mutation | Invert the check, drop each reserved field, reject FCS flags, change byte order or read the wrong field | One of one selected by bounded Gremlins killed, 1,413 skipped. All five temporary overlays were detected |

The eight three-million-frame workloads passed all 64 p95 checks with a 4 GiB memory ceiling and swap disabled. Flow selection on classic PCAP was slowest at 41.18 ms. After Linux cache eviction advice on the rotational workspace, packet detail p95 was 13.79 ms for PCAP and 9.26 ms for PCAPNG. Cache advice cannot establish that every read reached the drive.

Windows amd64 vet, application and eight test binaries passed cross-compilation checks, including the performance profile. For macOS Intel and Arm, the storage, export and filter test programs compiled and passed vet. Native execution of the staged CLI on Windows and macOS remains a separate platform check.

Strict docs, shell checks and `make check` passed. Aggregate coverage was 97.7%. All eight packages passed ten consecutive uncached runs with 32 workers.

## Windows identity before the first read

At `733d36f` the [Windows test job](https://github.com/jtrull101/tcpview/actions/runs/52341622274/job/161886153292) indexed both records from each same-size replacement. The descriptor advanced to byte 2,104 in PCAP and 2,236 in PCAPNG. Linux, static Linux and the guide passed. The macOS job was cancelled before reporting a step.

- [x] Trace the discrepancy in Go 1.27.5. Windows path metadata can defer the file ID lookup until comparison. A rooted stat obtains it from the opened handle.
- [x] Keep the initial metadata lookup inside the same parent directory boundary used to open data. Reject a changed identity before reading a byte.
- [x] Verify replacement, restoration and read-only browsing on Linux. Cross-compile the CLI and both test configurations for Windows.
- [ ] Confirm the native Windows and macOS jobs, including replacement and restoration for both formats.

| Category | Check |
| --- | --- |
| Unit | Check identity, size and time independently of the decoder |
| Integration | Inspect real files through the directory root and compare with the opened handle |
| Positive | Both formats index and export again after the original file returns |
| Negative | Reject a different file with matching bytes, size and time. Reject an inaccessible parent or escaped target |
| Stress | Repeated parallel identity and replacement checks plus large captures |
| Chaos | Rename, substitute and restore a file between inspection and open |
| Load | Keep the read-only three-million-frame browser and 100 ms response gate |
| Mutation | Remove initial identity validation or allow an unconfined lookup. Run the bounded mutation gate |

Retain the native file checks, zero offset and empty index assertions. No format or public API changes.

The unconfined lookup followed a link outside the capture directory in the regression test. Rooted inspection rejects that link and still reads and exports a sibling target. Twenty focused race runs, the three injected faults, `make check` (98.0% aggregate), the guide build and the compiled summary checks passed. Both terminal runs covered valid and truncated PCAP and both PCAPNG byte orders, including on a read-only mount. The Windows CLI, vet and all eight test packages built with the default and performance test configurations. Native execution remains open.

The bounded mutation run passed the injected-fault suites. Gremlins stopped during baseline coverage when `TestExportLoad` took 15.46 seconds for 100,000 frames against a 10-second budget. No mutation score was produced. Diagnose the export delay on the busy HDD and repeat the gate without changing the budget.

## Preserve the caller's file path

[The Windows job on a1a9633](https://github.com/jtrull101/tcpview/actions/runs/52356189647/job/161936154372) passed the capture package including the identity test. The export workload took 10.67 seconds against a 10-second budget. GitHub cancelled macOS before starting a runner.

- [x] Reproduce wrong input selection. `case/` indexed `case/case`, a missing parent before `..` disappeared, and a symlink traversal returned the wrong packet length. The exporter also created a same-named child.
- [x] Split the input and output names once at the last separator. Preserve the parent exactly for OS resolution. Keep rooted metadata and read-only access.
- [x] Exercise relative names, missing components, link traversal, substitution and restoration.
- [ ] Check read-only operation and the timing and mutation gates.

| Coverage | Scenario |
| --- | --- |
| Unit | Separate file name from parent, including a relative file and a trailing separator |
| Integration | Index matching PCAP and PCAPNG fixtures on disk and reopen exported bytes |
| Positive | Read a real file through a parent symlink and an explicit parent step |
| Negative | Reject directories and unresolved parents without creating an output or selecting another capture |
| Stress | Run path and substitution tests concurrently and repeatedly |
| Chaos | Replace and restore a capture between inspection and open |
| Load | Browse each three-million-frame fixture and export 100 consecutive views |
| Mutation | Detect unconfined metadata access, an altered parent and a recovered file name for a directory |

Twenty race-enabled runs passed across path selection, restoration, publication and access-time checks. All five injected faults were caught. `make check` passed at 97.9% aggregate coverage. The guide, compiled summary, offline, read-only terminal and export targets passed. The Linux job on `a1a9633` timed out on the background close counter mutation at `internal/store/retirement.go:29`. That run killed 1,224 other mutations. Full mutation and native jobs remain open.

## Header verification under concurrent recovery

The second 32-worker run on `a1a9633` missed the ten-second interface recovery deadline. Its profile attributed about 250 MiB of cumulative allocations to `Packet`. A classic 24-byte header allocated the full 8 KiB verification buffer.

- [x] Reproduce the allocation for classic, interface and multi-block verification reads.
- [x] Size one private buffer for the largest indexed frame tail or governing header, capped at 8 KiB even for multi-megabyte options.
- [x] Measure allocation and latency and test replacement and recovery.
- [ ] Repeat the concurrent and mutation gates.

| Coverage | Scenario |
| --- | --- |
| Unit | Verify zero-length, classic, boundary and multi-block reads and reuse on smaller inputs |
| Integration | Read real PCAP and both byte orders of PCAPNG with frame and header verification |
| Positive | Verify unchanged packets through repeated reads and export |
| Negative | Reject truncation, closed files and stale in-place edits including the end of a chunk |
| Stress | Reopen 10,000 sections and read every packet after restoring the damaged tail |
| Chaos | Change bytes without changing the length, restore and read again |
| Load | Compare header and packet benchmarks and the three-million-frame response tests |
| Mutation | Underallocate for a larger interface or frame tail, overallocate on small reads and drop the upper bound |

The first trial allocated at least 64 bytes and grew from a 56-byte interface header to a 68-byte section header. Sizing the buffer once from indexed lengths cut a plain PCAPNG packet read from 8,496 to 384 bytes with the same three allocations. Race-enabled samples measured 19.66 and 9.62 µs per read respectively. Classic headers took 24 bytes and the one MiB option case stayed at 8,512 bytes per packet.

All eight three-million-frame loads passed with a worst p95 of 43.27 ms across 64 measurements. The Linux read-only terminal, compiled summary, damaged section recovery, substitution and three injected buffer faults passed. The source is still verified at each read. No header or packet bytes are cached across requests.

## Validate the implicit length of untimed PCAPNG packets

The [PCAPNG draft, section 4.4](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.4) derives the captured length of a Simple Packet Block from the original length and the first interface's snapshot limit. A zero limit allows the full packet. The dependency caps a short body at the block boundary. Check this before publishing any index, preserving valid captures shorter than their wire length and avoiding reads past the trailer.

- [x] Check both byte orders and the compiled summary executable on a short block whose header and trailer agree.
- [x] Cross-check the decoded length against both known bounds, including the unlimited case. Preserve enhanced and legacy blocks with explicit lengths.
- [ ] Reopen valid combinations and verify exports, partial-input recovery, sustained navigation and mutation checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Exact wire length or first interface limit, including a zero limit |
| Integration | Real PCAPNG in both byte orders, streamed export and compiled summary |
| Positive | Full packet, one to three padding bytes, snapshot truncation and original interface identity |
| Negative | Aligned short body in a later section, no partial index or JSON |
| Stress | Reject the last malformed block after thousands of valid sections |
| Chaos | Restore the valid final section and reopen the source |
| Load | Verify the large timed and untimed histories, original deadlines and memory limits |
| Mutation | Drop each length check and reject false positives on other block types |

On `14431a0` all eight short packets produced an index. Five valid cases per byte order exported and reopened, including one to three padding bytes. The compiled summary returned success for both damaged files. The last of 10,000 sections exposed a partial result on the damaged input.

Check the decoded length before adding the packet. Only a Simple Packet Block uses the twelve-byte prefix. The general checks already enforce both upper bounds, so the body must reach the wire length or the nonzero snapshot limit. Classic, legacy and enhanced records retain their explicit captured lengths.

The corrected reader passed the unit and round-trip cases. The compiled summary exited with status 1, no output and the fifth record identified in both byte orders. A separate test on private read-only Linux mounts verified the compiled browser rejected both short packets before opening the terminal. Each source remained unchanged and no additional files appeared. Ten focused race runs with 32 workers passed, including the 10,000-section damage and recovery scenarios. All five selected mutations since `14431a0` were killed in the 4 GiB no-swap scope. The strict guide, summaries, terminal, pipeline, shutdown, export and uncached `make check` passed. Aggregate coverage was 97.9%.

The preceding `14431a0` build passed both cold detail trials on the Linux HDD at 27.80 and 29.51 ms p95. The six three-million-frame read-only terminal trials passed all 60 navigation budgets, worst p95 66.72 ms. Both exports matched all three million packets each, with 15.89 and 15.96 ms initial feedback. Navigation during export stayed below 17.24 ms p95. Verify the three-million-frame workloads again on the updated reader.

## Check flags and hashes in legacy Packet Blocks

The older [PCAPNG Packet Block](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#appendix-A) defines the same four-byte flag and typed hash fields as an Enhanced Packet Block. Flags are single-valued and hashes can repeat. Other enhanced option codes do not have these meanings in older packet blocks.

- [x] Exercise the local reader, export and compiled summary command on both byte orders with malformed options after valid packets.
- [x] Validate the two shared fields, leaving other option codes scoped to their actual block types.
- [x] Run the full suite, focused mutation and recovery checks.
- [ ] Verify the updated reader on the large read-only workloads, then check the complete branch and native platforms.

| Coverage | Scenario |
| --- | --- |
| Unit | Check both field widths, count duplicates and preserve opaque extension values |
| Integration | Reject an invalid last packet in the compiled summary, preserving the source and emitting no report |
| Positive | Accept valid variants, repeated hashes and independent flag values in successive packets. Verify export |
| Negative | Short or oversized flags, repeated flags and empty hash data in both byte orders |
| Stress | Separate repeated flags with thousands of valid options |
| Chaos | Corrupt a final legacy block and restore a complete capture, then reopen and export |
| Load | Run the three-million-frame trials under the existing memory and latency limits |
| Mutation | Remove the legacy scope, treat extensions as enhanced options or lose the duplicate flag |

On `b63cb00` the reader exposed all eight malformed final packets. The compiled summary succeeded and printed 483 bytes for each duplicate flag case. A missing named test result also passed the summary script. Require the two new results explicitly.

The new reader rejects these packets before publishing the index or report. Recovery checks in each byte order reopened and exported both valid packets with 4,096 hashes per packet. Ten focused race runs with 32 workers passed. The duplicate tracking fault and all nine generated mutations since `b63cb00` were caught in the 4 GiB no-swap scope. The uncached `make check` reported 98.0% aggregate coverage. The guide, read-only mounts, compiled terminal, summary, export, pipeline and shutdown tests passed.

## Unspecified snapshot length in classic PCAP

Honor the existing compatibility policy when a classic PCAP header declares zero. Test records beyond the decoder's default buffer size. Keep the 16 MiB per-frame ceiling and preserve the actual declared limit in metadata and exports.

- [x] Exercise large and small frames together in all four classic byte order and clock combinations.
- [x] Use the same bounded record length for decoder setup and initial index capacity. Leave positive capture limits enforced.
- [x] Verify recovery, round-trip exports above 256 KiB, decoder boundaries, local checks and mutations.
- [ ] Verify the maximum frame export and the large-file workloads on the integrated reader.

| Coverage | Scenario |
| --- | --- |
| Unit | Check the effective limit at zero, a small declaration, the ceiling and the largest unsigned declaration |
| Integration | Index mixed-size records, inspect original data, export and reopen |
| Positive | Preserve the original zero value with a packet above 256 KiB in either byte order and both clocks |
| Negative | Reject over-limit or incomplete records before publishing a partial index |
| Stress | Use the byte following the 16 MiB ceiling and the largest header value |
| Chaos | Truncate the final large frame and restore it, then reopen and compare the export |
| Load | Recheck the three-million-record workloads and compiled terminal budgets |
| Mutation | Restore the decoder fallback or remove its byte limit and verify that the checks detect the change |

At `fb5dca7` all four variants rejected a valid 262,145-byte second frame as exceeding a zero snapshot length. A missing final byte produced the same error. A decoder with a zero limit accepts only its default buffer size. When the original header declares zero, pass each captured size to the decoder, capped at 16 MiB. This keeps eager allocation small for short packets. Preserve the original value in the index and exported interface.

Ten focused race runs at 32 workers passed. Truncation now fails at the second frame and a restored capture reopens and exports byte for byte. A header without payload claiming either 16 MiB plus one or the maximum 32-bit length was rejected at the decoder ceiling. Both explicit faults and the generated conditional mutation since `fb5dca7` were killed under the 4 GiB no-swap cap.

A compiled CLI experiment on private Linux read-only mounts exercised all four variants at 262,145 bytes and 16 MiB, truncation and excess lengths, plus duplicate legacy flags in each PCAPNG byte order. All 18 checks passed, with matching source bytes and no directory writes. The strict guide, summary, terminal, read-only, export, shutdown, pipeline and uncached `make check` passed at 98.0% aggregate coverage. A separate export at the exact 16 MiB ceiling exposed a PCAPNG framing issue. The maximum export still needs a separate check.

## Reopen maximum classic frames exported as PCAPNG

A selection containing one maximum-size frame produces an [Enhanced Packet Block](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.3) of 16,777,248 bytes. Its 28-byte prefix and four-byte trailer push a valid frame beyond the reader's general block limit. The new allowance must cover only fixed framing. Keep the packet maximum at 16 MiB. Preserve the 16 MiB block bound for metadata, options and other block types.

- [x] Reproduce the failed round trip in a bounded regression test using real files.
- [x] Check the fixed prefix before allocating an oversized block. Require an exact padded payload with no options.
- [x] Verify the advertised limits, restoration after malformed input, ten focused race runs and changed-line mutations.
- [ ] Verify the large workloads, full comparison and native jobs on the integrated reader.

| Coverage | Scenario |
| --- | --- |
| Unit | Validate the header and padded data size in both byte orders |
| Integration | Write a selection, reopen it and check the entire maximum packet |
| Positive | Accept exactly the packet bytes and zero to three bytes of padding |
| Negative | Reject unsupported block types, surplus options, short headers and impossible captured lengths |
| Stress | Exercise the exact maximum, the next aligned word and large unsigned lengths |
| Chaos | Corrupt the final length field, then restore the export and verify the payload |
| Load | Retain the 4 GiB memory budget and navigation deadlines in large capture tests |
| Mutation | Remove the block type, size, payload or alignment check |

At `6ee61b7` the compiled reader could summarize a 16 MiB frame. Its PCAPNG export failed to reopen at record one. The regression test reproduces this with two classic records, exports only the large one and checks the whole payload after restoring the correct captured length. Declaring the final word as an option instead of data must keep the ordinary block limit in force.

Before allocating a larger block the reader now checks its type, captured length and total length from a fixed prefix. The only allowance is for the framing of an Enhanced Packet Block whose entire variable region is consumed by the padded frame. All 28 prefix checks in both byte orders passed, including an incomplete prefix, unknown large lengths, padding of all four sizes and an invalid block with options. Negative cases also check that the reader allocated no block storage.

Ten focused 32-worker race runs passed with a 4 GiB no-swap limit. Both explicit framing faults and all 21 selected mutations since `6ee61b7` were caught. The uncached `make check` reported 98.0% aggregate coverage. The strict guide, read-only mounts, terminal, summary, export, pipeline and shutdown checks passed.

### Read-only HDD workloads at `3a34904`

The model tests on the Linux ext4 rotational drive ran under 4 GiB with no swap. All eight three-million-frame workloads passed. The slowest of 64 interaction p95 values was 33.73 ms. Six additional three-million-frame terminal workloads on read-only mounts passed all 60 p95 checks. Filtering across the classic clock reset was slowest at 83.06 ms.

Both terminal exports matched all three million packets after quit. PCAP and PCAPNG export feedback took 15.85 ms and 15.98 ms. Navigation p95 stayed below 17.25 ms and both quit acknowledgements took less than 17.01 ms.

The separate cold-detail gate failed. With fixture cache eviction requested after indexing, PCAPNG detail p95 was 13.95 ms and the maximum was 64.16 ms. Classic PCAP p95 was 378.32 ms with a 421.50 ms maximum. The original budget remains 100 ms. The Linux disk was busy 94.9% of the time during the classic workload, including fixture generation and verification.

A separate diagnostic build timed file identity, the payload read, digest, headers and rendering. It also sampled process read bytes before and after each Enter. At 38 of 40 positions the process read exactly the one or two pages containing the frame. At the first packet of each file it read 16 KiB. The slowest 4 KiB read took 56.91 ms. For all 40 samples, at most 0.16 ms of the total was outside the payload read. Disabling sequential read-ahead would not reduce the necessary reads for those 38 positions. Keep the normal file access policy and all freshness checks.

| Format | Payload read p95 | Header checks p95 | Render p95 | Complete detail p95 |
| --- | ---: | ---: | ---: | ---: |
| PCAP | 56.91 ms | 6 µs | 74 µs | 56.99 ms |
| PCAPNG | 30.00 ms | 9 µs | 90 µs | 30.12 ms |

These timings cannot establish the cause of the earlier 378.32 ms result. The instrumented measurements do not count toward acceptance.

## Validate opaque Decryption Secrets Blocks

The reader has no reason to interpret these blocks. [PCAPNG section 4.7](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.7) gives their fixed fields, unpadded byte count, alignment and optional fields. Use only synthetic, non-sensitive opaque marker bytes in tests.

- [x] Reproduce invalid metadata in the reader and the compiled summary.
- [x] Check the framing and options before discarding the entire block. Preserve section lengths, offsets and record counts.
- [x] Verify both byte orders, source integrity, recovery, concurrency, read-only mounts and mutation.
- [ ] Check the complete browser workload with the latest reader and verify the native jobs.

| Coverage | Scenario |
| --- | --- |
| Unit | Distinguish the two fixed words and alignment padding from options |
| Integration | Exercise the compiled summary and reopen a packet export |
| Positive | Empty and word-aligned data, every padding width, repeated comments and multiple blocks |
| Negative | Short fixed fields, oversized declarations, malformed options and a truncated final block |
| Stress | Repeated blocks in one section with no packet or count changes |
| Chaos | Replace a malformed block with a valid block, then verify both packets after reopening |
| Load | Retain all three-million-frame checks, memory limits and latency thresholds |
| Mutation | Remove framing, option checks or the discard step |

On `3a34904` the index accepted 16 invalid blocks, including a missing count, a length entering the block trailer, an unsigned maximum and malformed options. In both byte orders the compiled summary reported success and printed 407 bytes for a file with a short final block. A missing named CLI case passed the script. The decoder also received 720,896 bytes of unused metadata in the original stress case.

The reader now checks the fixed fields and unsigned length before rounding the data to a word boundary. It validates the remaining options and skips the block before handing bytes to the decoder. It still counts every block toward section lengths and packet offsets. The first lint run flagged narrowing the buffer size. Compare both lengths as signed 64-bit values instead.

The final stress fixture covered 24,576 blocks per byte order. The decoder received only the original 104 bytes of section header, interfaces and packet. Sixteen invalid blocks and two truncated trailers failed in the reader. Recovery reopened and exported both valid packets each time. The compiled summary rejected both malformed files at record five, left the inputs unchanged and emitted no report. The script now requires both CLI results.

Ten 32-worker race runs covered the reader and a further ten covered the new cases after the integer comparison changed. Both targeted faults and all seven generated mutations since `3a34904` were caught under 4 GiB without swap. The uncached `make check` reported 98.0% aggregate coverage. Strict docs, read-only mounts, terminal, summary, shutdown, pipeline and export checks passed. Large workload and native runs are separate.

## Keep the keyboard responsive during a detail read

At `78dad60` the key handler waits for the file read and all integrity checks. [An earlier trace](../rewind-memory/plan.md#cold-file-regression-check) measured a single 247 ms read for one 4 KiB page. The UI should remain usable during a slow read. The existing packet completion budget must also pass.

- [x] Reproduce the synchronous key path and verify that a slow selection can be canceled.
- [x] Schedule the original verified read through Bubble Tea. Keep at most one active read and one latest selection. Ignore late results including errors after navigation or shutdown.
- [x] Test normal completion, cancellation, an outstanding export, an altered source, terminal exit and rapid changes of selection.
- [x] Check the compiled CLI on read-only mounts, race, mutation and the full suite.
- [x] Measure from Enter through the full verified packet and rendered detail, including cold reads on three-million-frame files.
- [ ] Pass cold verified detail and the complete terminal latency workload on the Linux HDD.

| Coverage | Scenario |
| --- | --- |
| Unit | Exercise result identity, state transitions and the idle, queued, active and closed cases |
| Integration | Open real PCAP and PCAPNG captures and compare detail with libpcap and exported packets |
| Positive | Display the requested packet only after reading and verifying it. Keep the original cursor and filters |
| Negative | Reject stale success, stale error, duplicate reply, changed source and empty selection |
| Stress | Replace the queued selection thousands of times with the first read outstanding |
| Chaos | Hold the command, cancel, change selection and recover. Deliver an old result after shutdown |
| Load | Preserve the 100 ms completion budget across terminal, model and cold-detail workloads. Measure key handling separately while delivery is held |
| Mutation | Remove identity, cancellation, deferred dispatch and stale-result checks |

On `78dad60` the first dispatch test opened the packet before returning. The revised model schedules the same verified read as a command. Navigation, filtering, overlays or export withdraw the current selection. Esc, Enter and q also cancel before detail opens. Ctrl+C still exits. The OS can continue an outstanding read. No second read starts until the first reply releases its slot. A queued request retains only the file and packet index. Replies must match the active request by identity, including repeat visits to the same row. Shutdown clears both requests.

The test for a missing terminal trial also failed on `78dad60`. The HDD target now checks for that named result alongside both full cold-read trials. Their original timer starts before Enter and ends after both screens, the read and integrity checks. The held-reply test measures keyboard response separately and quits before releasing the first reply.

Ten focused 32-worker race runs covered detail, reference captures, dashboard, navigation and flow. Ten additional race runs covered the offline export suite. All 40,950 selection changes retained at most one queued request behind the active read. The slowest model p95 was 0.72247 ms. On a Linux pseudo-terminal, the slowest p95 over ten trials was 17.415 ms for movement, 17.397 ms for replacing the request and 17.420 ms for cancellation. A delayed reply after quit never opened a packet. Each terminal trial timed 20 keys of each kind.

All four targeted faults and ten generated mutations since `78dad60` were caught under 4 GiB without swap. Both default and integration plus performance lint passed. Uncached `make check` passed at 98.0% aggregate coverage. Strict docs, command-line summary, read-only mounts, terminal, export, shutdown and pipeline checks passed. The storage and native workloads remain open.

### Full offline trials at `87db2f1`

On the shared Linux ext4 HDD, the separate held-reply terminal trial passed. Twenty actions per category took 17.24 ms p95 for movement, 17.28 ms for replacing the request and 17.28 ms for cancellation. The original completion timer below still includes the entire verified read. The fixture requested eviction of its own pages after indexing.

| Three million frames | Classic PCAP | PCAPNG |
| --- | ---: | ---: |
| Cold packet detail p95 | **147.63 ms** | 21.53 ms |
| Cold packet detail maximum | 398.89 ms | 21.61 ms |
| Regular terminal, worst p95 | 67.59 ms | 66.76 ms |
| Alternating TCP and UDP terminal, worst p95 | **433.51 ms** | 66.69 ms |
| Reset clock or untimed gap terminal, worst p95 | 66.71 ms | 66.72 ms |
| Export key | 15.84 ms | 15.93 ms |
| Navigation during export, worst p95 | 17.22 ms | 17.22 ms |
| Quit key during export | 16.96 ms | 16.98 ms |
| Packets verified after exit | 3,000,000 | 3,000,000 |

The read-only terminal trials exercised 20 actions for each of ten operations in six cases. The alternating classic filter exceeded 100 ms. The harness canceled the child during cleanup after that failure. Both export cases completed independently. The full workload failed on the two bold measurements.

All eight `make performance-offline` cases passed separately under 4 GiB without swap, using the same Linux HDD. All 64 model timings through View had p95 below 100 ms. The largest was 35.62 ms for flow selection in the partial clock-reset case. This does not establish complete terminal or cold-read latency.

## Filtering repeated packet views under memory pressure

At `87db2f1` a mixed classic capture missed the terminal budget on a query that returns every row after a miss. The read-only alternating TCP and UDP trial took 433.514 ms p95 for that step. Its PCAPNG counterpart took 66.689 ms. Each selection must still reflect every matching record, including the last partial block. Do not keep a previous result on an empty selection, change a deadline or move work outside the key timer.

- [x] Trace memory pressure, page faults and CPU use around the same filter operation.
- [x] Compare the full scan with a bounded table of the existing immutable packet views. Cover complete matches, no matches, partial matches and more than 256 distinct views.
- [x] Keep an optimization only if it benefits more than one workload. Compare row order and selection ownership with a serial scan before using the timings.
- [x] Run concurrent races, mutation, compiled terminal trials and all eight large model workloads.

| Coverage | Scenario |
| --- | --- |
| Unit | Verify each indexed match against the original packet and count predicate calls |
| Integration | Reopen mixed captures on read-only mounts and inspect complete terminal output |
| Positive | Select every record, one protocol and a sparse endpoint across worker boundaries |
| Negative | No matches or distinct fields near a block boundary must never select a neighbor |
| Stress | Compare the view limit, overflow, an unsealed tail and arbitrary partition boundaries |
| Chaos | Hold an export across selection changes and verify recovery after a changed source |
| Load | Run alternating TCP and UDP queries on three million frames under 4 GiB without swap |
| Mutation | Inject an incorrect match, missing row, stale class or wrong range |

A diagnostic on the same source measured CPU and page faults for the compiled CLI and pressure counters for its 4 GiB scope before and after each of the 40 filter actions. The timed interval still began immediately before the key and ended at the complete terminal frame. The original delay did not recur. P95 was 66.50 ms for PCAP and 66.40 ms for PCAPNG. There were no major page faults or measured I/O stalls during these keys. Direct reclaim and about 24 MB of additional anonymous memory coincided with 31 of 40 selections. Median memory pressure during a key was 0.676 ms. These observations identify allocation and repeated matching work but do not explain the original 433.51 ms p95.

### Filter prototypes

Each prototype reopened a real PCAPNG with 262,147 UDP frames and a varying source port. The harness compared selected row indices against a serial full-packet scan before timing. Each method used four workers, 4 GiB memory and no swap. Four timings per result came from two samples in each of two reversed runs. The complete-match test supplied the original row list. The restore test started without that list, as in a filter change after no matches.

| Distinct views | Operation | Original median, ms | Byte table, ms | Uniform block, ms |
| ---: | --- | ---: | ---: | ---: |
| 2 | Complete match | 1.524 | 0.469 | 0.292 |
| 2 | Restore | 3.550 | 1.357 | 0.990 |
| 2 | One source port | 1.594 | 0.966 | 1.591 |
| 2 | Absent | 0.467 | 0.121 | 0.004 |
| 256 | Complete match | 1.542 | 0.440 | 0.267 |
| 256 | Restore | 2.949 | 1.258 | 0.954 |
| 256 | One source port | 1.115 | 0.537 | 1.179 |
| 256 | Absent | 0.499 | 0.136 | 0.025 |
| 257 | Complete match | 1.476 | 1.716 | 1.588 |
| 257 | Restore | 3.647 | 3.364 | 3.473 |
| 4,096 | Complete match | 2.021 | 2.426 | 2.189 |
| 4,096 | Restore | 3.832 | 4.320 | 3.924 |

The byte table used one index per row into at most 256 distinct views. The uniform block shortcut used a single decision only when the predicate agreed on every view. Both reverted to testing individual rows after an overflow. The first implementation of each had a cost on some diverse inputs. Restoring the whole selection took about 2.1 MB in all three versions.

A second comparison used the same ordered checks with the byte table cached per worker. Each worker keeps the decisions for its most recently tested compact block. A new predicate or worker starts with no result. Only complete blocks with at most 256 distinct identities can use the byte representation. Overflow, a short tail, frame timestamps and raw reads retain their original semantics.

| Views | Whole, ms | Restore, ms | One port, ms | Absent, ms |
| ---: | ---: | ---: | ---: | ---: |
| 2 | 1.570 → 0.431 | 3.402 → 1.108 | 1.566 → 1.018 | 0.430 → 0.396 |
| 256 | 1.692 → 0.697 | 3.120 → 1.372 | 1.086 → 0.656 | 0.448 → 0.242 |
| 257 | 1.564 → 1.715 | 2.984 → 3.056 | 1.204 → 1.328 | 0.530 → 0.542 |
| 4,096 | 2.817 → 1.962 | 3.634 → 4.038 | 1.367 → 1.303 | 0.771 → 0.724 |

Choose the worker-local lookup for testing. It improved complete and partial matches on the two repeated inputs. The full-result shortcut did little for partial matches. On more diverse inputs the fallback cost varied, including slower restores at 4,096 views. Keep the full result list private to a new selection, with no storage on a miss.

### Filter checks against 87db2f1

The original table held 32,768 views for each of the 1, 2 and 256 identity cases. A first matcher still called the predicate 32,768 times on two views. Both failed the new tests before implementing block-local reuse.

Median time in microseconds per 32,768 rows across three samples of `make benchmark-offline-views` on the Linux host. Both methods allocated zero bytes per timed operation. These measure lookup only.

| Distinct views | Direct | Worker-local |
| ---: | ---: | ---: |
| 2 | 429.798 | 123.605 |
| 256 | 413.128 | 126.690 |
| 257 | 393.031 | 440.314 |
| 4,096 | 402.798 | 468.988 |

Repeated views saved about 286 to 306 µs per block. After overflow the fallback added about 47 to 66 µs. Each independent worker owns its lookup table. A block with 257 identities pays the expansion cost once during indexing. No field used by a predicate is taken from an unrelated packet.

| Category | Result |
| --- | --- |
| Unit | Passed. Compared every selected row against direct metadata and checked the upper bound on predicate calls. |
| Integration | Passed. Reopened real captures and exports through the reference workflow. |
| Positive | Passed. Complete blocks, a partial tail and cross-block selections retained order. |
| Negative | Passed. Misses, an empty range and reused byte IDs in adjacent blocks returned only the requested matches. |
| Stress | Passed. Exercised the 256th and 257th views and compared worker partitions. All 14 focused tests passed ten race runs with 32 workers. |
| Chaos | Passed. Changing the source during a paused export failed safely. After restoration all 32,770 packets reopened. |
| Load | Passed the focused lookup benchmark and local selection comparisons. Two three-million-frame checks failed as detailed below. |
| Mutation | Passed. Killed all 12 generated mutations and five targeted faults with 4 GiB and no swap. |

Linux `make check` passed at 98.0% aggregate. The documentation, read-only files, summaries, exports, shutdown, pipeline and terminal checks passed.

### Full terminal workloads on e8f7313

On the shared Linux HDD under 4 GiB with no swap, the browser passed 59 of 60 key-to-frame percentiles. Each compiled terminal trial opened three million packets on a read-only mount. The filter previously missed its target on mixed PCAP. The new slow case appeared with a clock reset. The workload remains incomplete.

| Trial | Full restore p95, ms |
| --- | ---: |
| PCAP | 33.450 |
| PCAPNG | 33.450 |
| Alternating PCAP | 33.479 |
| Alternating PCAPNG | 33.435 |
| Clock reset PCAP | **250.110** |
| Untimed gap PCAPNG | 34.354 |

Both exports survived quit and reopened with all three million timestamps, lengths and frame bodies verified independently. The slower key feedback was 12.40 ms for export and 16.99 ms for quit, rounded up. Navigation during export stayed below 17.21 ms p95. In the held-detail terminal, movement, pending requests and cancel stayed below 17.29 ms p95.

On separate files after cache advice, cold PCAP detail passed at 81.417 ms p95 with a 108.184 ms maximum. Cold PCAPNG detail failed at 106.271 ms p95 with a 123.165 ms maximum. The Linux disk was 99.9% busy during that PCAPNG test. This interval includes file generation and indexing.

On separate three-million-frame files, all eight model trials passed, covering 64 p95 values through the rendered view. The slowest was flow selection on dense PCAP at 38.473 ms. The model results do not include terminal delivery.

## Reuse file order after changing filters

Three million 64-bit row numbers occupy 24,000,000 bytes. After a miss, clearing a filter or selecting the whole file rebuilt those numbers at `e8f7313`. The full-result predicate is still evaluated on every filter change. Do not retain a sparse result after clearing it, keep a nonempty selection after a miss or modify an order list held by an export.

- [x] Reproduce rebuilding the row list after a miss, dense filter and sparse filter.
- [x] Compare common and diverse views with the same UI model and verify every selected row.
- [x] Measure the clock-reset terminal workload and scope memory pressure with both implementations.
- [x] Choose the representation and verify ownership, recovery, load and mutation.

| Category | Scenario |
| --- | --- |
| Unit | Compare complete, empty and partial match sequences with the serial scan. |
| Integration | Open real captures and compare rendered output with the expected first row, count and filter. |
| Positive | A cleared query and a complete nonempty predicate both restore file order. |
| Negative | Empty output retains no selected rows. A new predicate cannot use a previous match decision. |
| Stress | Select dense and sparse results across four uneven worker ranges. Check model size and the 4 GiB limit. |
| Chaos | Interrupt export after changing the selection and restore the source. |
| Load | Exercise three-million-packet filters and navigation, including nonmonotonic clocks. |
| Mutation | Replace shared immutable order with the prior selection and inject incorrect match boundaries. |

A temporary comparison used 262,147 UDP frames, two source-port counts and four measurements in reversed order. Each operation applied an absent filter, the requested filter and both table updates. Before timing, each output was checked against a serial scan. Median times are in milliseconds.

| Ports | Restore action | Original | Shared file order |
| ---: | --- | ---: | ---: |
| 2 | Clear | 1.808 | 1.494 |
| 2 | All rows | 2.668 | 2.006 |
| 2 | One port | 2.338 | 2.182 |
| 257 | Clear | 2.439 | 1.906 |
| 257 | All rows | 5.219 | 3.747 |
| 257 | One port | 3.272 | 3.486 |

Restoring the full list allocated about 0.19 MB per operation compared with 2.30 MB before. A partial result still allocated about 2.30 MB and the sparse 257-port case ran about 7% slower. Keeping file order for the life of the browser costs one integer per indexed record when a partial or empty filter is active. A full result can borrow that list directly.

Matched diagnostic runs alternated the original, shared, shared and original versions on three-million-frame classic PCAPs with a clock reset. Each applied the full predicate 20 times in a read-only terminal after a miss. The 4 GiB scope included the generator, test process and browser. The per-key memory change below is the median difference in anonymous bytes in that scope, not the live heap size or peak memory.

| Version in run order | Median, ms | P95, ms | Median memory change, MB |
| --- | ---: | ---: | ---: |
| Original | 33.10 | 33.257 | +23.10 |
| Shared | 17.02 | 33.243 | 0 |
| Shared | 16.05 | 17.089 | 0 |
| Original | 33.13 | 34.203 | +24.03 |

The earlier 250.110 ms p95 was not reproduced in either original run. There were no major page faults during these keys. The reduction in rebuild work is measurable, but the tests do not attribute the earlier stall to one cause.

A second measurement used three million UDP records and 257 source ports. Each heap sample was taken after collection in a separate 4 GiB no-swap run with the live model kept reachable.

| View | Original live heap, MB | Shared file order, MB |
| --- | ---: | ---: |
| Empty | 844.69 | 868.70 |
| 11,674 matches | 868.79 | 892.79 |
| Clear | 868.79 | 868.79 |
| Restore | 868.79 | 868.79 |

Keep the file's immutable order, which costs 24 MB here while a filter hides any rows. The empty result has zero length and capacity. The browser still owns a single full ordering and no prior predicate output. Sparse results currently reserve a whole-file buffer and warrant separate measurement.

Unit, integration, positive, negative, stress and chaos checks passed. Twenty UI, export and flow tests passed ten race runs with 32 workers. The load comparison passed for the reset-clock case only. Broader terminal checks remain open. Mutation checks caught all three injected faults. Gremlins generated no mutations for the two assignments. `make check` passed at 98.0% aggregate coverage, along with both lint configurations, the guide, read-only browsing, summary, export, shutdown, pipeline and compiled terminal checks.

## Bound sparse filter storage

A 257-port diagnostic at three million rows returned 11,674 matches backed by a three-million-element array. Preserve the immutable file order, pending exports, one pass over the input and exact row order.

- [x] Reproduce oversized storage at the first result, the last sparse result and across worker boundaries.
- [x] Compare temporary worker storage with the existing full allocation. Measure evenly spaced and clustered hits, sparse and dense queries and memory after collection.
- [x] Check concurrent ownership, spill to dense storage, recovery, timing and mutation.

| Category | Scenario |
| --- | --- |
| Unit | Exact sparse capacity at one match and at the sparse threshold. |
| Integration | Filter a real mixed capture and reopen the pending selection after applying another filter. |
| Positive | Empty, sparse, dense and complete with a previous immutable list. |
| Negative | A gap or miss cannot return a stale index or overwrite a concurrent export. |
| Stress | Cross the sparse limit in one worker, then exercise uneven partitions over 200,003 rows. |
| Chaos | Change the source during export and verify restoration of all selected bytes. |
| Load | Exercise 257 source ports at three million rows and compare all common and sparse query costs. |
| Mutation | Vary the threshold and ownership transitions and require detection of every changed mutation. |

At `99414b8`, the new regression reserved all 200,003 offsets after a single late match. It also failed at the sparse boundary for a prefix, a cluster after an initial gap and distributed hits. A second regression showed that a worker allocated its entire range at the first gap. A third observed a three-frame export backed by 257 offsets.

For a sparse selection, each worker now borrows an unchanged prefix and reserves scratch space only if there is a gap. On this 64-bit machine each worker can hold one result for every 64 input rows. This costs one bit per input row per worker. A worker that needs more space switches to its disjoint part of the full buffer. After joining workers, sparse results own exactly the selected rows. Dense queries can require up to four extra bits per input row of temporary storage. Full results can still reuse a complete previous order.

A temporary three-million-row benchmark passed identical ordered offsets to each version. The table reports median time and allocated bytes per operation from four samples, including a second run in reverse order. It isolates collection and joining from the filter predicate and rendering.

| Matches | Prior ms / MB | One bit per worker-local row | One bit per file row per worker |
| --- | ---: | ---: | ---: |
| One at end | 3.096 / 24.00 | 0.017 / 0.10 | 0.048 / 0.38 |
| 46,875 in one range | 3.228 / 24.00 | 3.533 / 24.48 | 0.341 / 0.75 |
| Every 257th | 3.052 / 24.00 | 0.097 / 0.49 | 0.184 / 1.61 |
| Every 64th | 3.351 / 24.00 | 3.553 / 24.77 | 0.405 / 1.89 |
| Half | 7.333 / 24.00 | 6.803 / 24.40 | 7.042 / 25.51 |
| Complete | 2.981 / 0.001 | 2.889 / 0.001 | 3.167 / 0.001 |

Choose the file-wide threshold. The worker-local threshold forced a full allocation for both a cluster and a single extra match due to partition rounding. The chosen threshold bounds the temporary cost even when one worker receives all sparse matches.

The 262,147-frame PCAPNG comparison included two filter changes and page rendering. Median time to go from a miss to one port among 257 fell from 3.807 to 2.715 ms and allocation fell from 2.30 to 0.33 MB. The same action with two ports rose from 2.700 to 2.829 ms and 2.30 to 2.43 MB. A separate three-million-frame PCAPNG on temporary memory storage returned 11,674 matches. Live heap after collection fell from 892,785,144 to 868,886,912 bytes. Both builds ran in separate 4 GiB no-swap scopes. These observations do not establish disk response times.

Unit, integration, positive, negative, stress and chaos passed across ten runs of 23 tests with 32 workers and the race detector. A failed export of a sparse selection published nothing. After restoring the input, the export preserved every selected frame, timestamp and interface while the active filter changed. The load comparison passed the ordered-result and three-million-frame memory checks above. The larger HDD terminal workload remains separate. Both lint configurations, `make check` at 98.0% aggregate coverage, guide, read-only terminal, summary, export, shutdown and pipeline checks passed. All eight generated mutations and eight targeted source changes failed as expected in the bounded mutation checks.

## Read compatible PCAPNG sections with version 1.2

[The PCAPNG draft, section 4.1](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.1) recognizes files whose writers used 1.2 for the 1.0 layout. It specifies 1.0 for new output. The pinned pcapgo v1.8.1 reader compares both parts of the version with 1.0.

- [x] Reproduce rejection in both byte orders and in a later section.
- [x] Recognize only the compatible pair. Preserve original header bytes for change detection, offsets, lengths, byte order and all packet checks.
- [x] Verify read-only browsing, truncation errors, mutation coverage and 1.0 output.
- [x] Measure full-size 1.2 inputs on the Linux HDD, including terminal export after quit.

| Category | Scenario |
| --- | --- |
| Unit | Check decoder-facing version bytes for both orders and neighboring unsupported versions. |
| Integration | Browse and filter compiled CLI fixtures on read-only mounts, then independently reopen exported data. |
| Positive | Combine modern and compatible headers across multiple sections. |
| Negative | Reject unknown major and minor versions and malformed trailing blocks without publishing part of the selection. |
| Stress | Alternate clock and byte order across thousands of sections. |
| Chaos | Change the compatible minor version in place while preserving size and modification time. Restore and verify the original packet. |
| Load | Exercise repeated mixed sections, the existing three-million-frame browser budgets and a complete export. |
| Mutation | Check that changing version handling or hashing the adapted header fails the regression tests. |

At `305419d`, the reader and executable summary rejected a valid 1.2 header at record one. With an earlier 1.0 section, the reader rejected the same layout at record two. This reproduced in both byte orders and all ten PCAPNG round-trip seeds. The terminal could neither start a valid 1.2 file nor identify the damaged final packet in a truncated file. The old trial scripts also accepted missing 1.2 results.

Only the bytes being sent to pcapgo change. The private decoder block already contains the full bounded header when the original digest is taken. Adapt the minor version immediately afterwards if the pair is exactly 1.2, independently for each section.

| Category | Result |
| --- | --- |
| Unit | Passed all twelve combinations of byte order and version. |
| Integration | Passed all ten read-only terminal cases and 70 named native Linux CLI summary results. Both commands rejected missing result lines. |
| Positive | Passed the filter in both byte orders with two UDP matches each. |
| Negative | Passed rejection of 1.1, 1.3 and 2.2 after a valid section. Neither truncation case published a partial selection. |
| Stress | Passed 8,192 sections alternating version, byte order and timestamp. pcapgo independently read the 1.0 output in order, comparing every packet number, time and wire length. The original file remained byte-identical. |
| Chaos | Passed a same-size 1.2 to 1.0 replacement with the original modification time. Detail and export rejected the change. Restoring the original header recovered the export. |
| Load | Passed the 8,192-section round trip in ten race runs. Larger terminal trials remain open. |
| Mutation | Caught all three generated changes and both explicit faults in the version adapter, including hashing the modified header. |

The focused capture tests, PCAPNG fuzz seeds and executable result checks passed ten uncached race runs at 32 workers. Both lint profiles, `make check` at 98.0% aggregate coverage, the guide and the export, shutdown, pipeline and terminal regressions passed on Linux.

On `aface18`, two additional three-million-frame Linux terminal trials passed under 4 GiB with swap disabled on rotational ext4. A temporary fixture writer checked the ordinary 1.0 version, changed only the minor field of the synthetic file, synced it and checked the resulting 1.2 header before hashing and mounting it read-only. The executable and timing checks were unchanged. The source digest and directory checks passed.

| Workload | Startup | Result |
| --- | ---: | --- |
| Alternating TCP and UDP | 7.54 s | All ten p95 values passed. The slowest was filter at 17.404 ms. |
| Export during navigation | 16.19 s | Export feedback took 15.953 ms, navigation p95 reached 17.158 ms and quit feedback took 16.986 ms. The independent 1.0 reader checked all three million timestamps, wire lengths and bodies after the process exited. |

Startup includes indexing. It is separate from the response measurements. The export trial took 191.62 seconds including file generation, source verification and replay.

## Test the combined reader and archive changes

Keep both sets of Linux fixes together for regression checks. The archive path protections and immutable snapshot groups also affect offline fixtures and published selections. The archive branch remains available for its separate publication checks.

- [x] Compare the merged files with the two previously tested changesets and run the repository gates.
- [ ] Verify the complete model and terminal matrix, including cold packet detail after cache advice.
- [ ] Verify the real rotational archive and 100 synced exports under their original budgets.
- [ ] Exercise the static release binary, fuzz targets, ten uncached 32-worker suites and all mutations since the remote main branch.

Carry forward the unit, integration, positive, negative, stress, chaos, load and mutation checks above and the [archive checks](../capture-paths/plan.md). Record each throughput or latency miss separately. The larger browser trials cannot qualify live capture.

The local merge of `aface18` and `beb6574` matched both diffs against `14431a0`. All 45 tracker entries reconciled, including the shared transition of the terminal work to blocked. On Linux both lint profiles, `make check` with 98.0% aggregate coverage, the guide and read-only, summary, export, shutdown, pipeline and compiled terminal tests passed.

### Rotational disk results at `4fa4903`

On the Linux project disk, both three-million-frame cold detail trials missed the 100 ms budget. PCAP p95 was 148.242 ms with a 198.306 ms maximum. PCAPNG p95 was 398.897 ms with a 518.254 ms maximum. With a deliberately held detail request in the running terminal, movement, queueing another request and cancelling passed at 17.231, 17.299 and 17.295 ms p95 respectively. These measure the response to input while data is unavailable.

All 60 response checks in six compiled terminal trials passed under the same 4 GiB limit with swap disabled. Each used its own read-only three-million-frame capture. Filtering took the longest in every case.

| Source | Worst p95, ms |
| --- | ---: |
| PCAP | 17.269 |
| PCAPNG | 33.312 |
| Mixed PCAP | 17.320 |
| Mixed PCAPNG | 17.360 |
| PCAP clock reset | 33.400 |
| PCAPNG gap | 33.396 |

Both export trials also passed. Each independently verified all three million packets after exit.

| Source | Export feedback, ms | Down p95, ms | Up p95, ms | Quit feedback, ms |
| --- | ---: | ---: | ---: | ---: |
| PCAP | 5.927 | 17.140 | 17.182 | 16.996 |
| PCAPNG | 17.112 | 17.175 | 17.156 | 16.960 |

The [rotational capture measurements](../hdd-check/plan.md#linux-disk-measurements-at-4fa4903) record separate failures under live traffic.

## Terminate PCAPNG interface names at the first zero byte

[PCAPNG section 3.5](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-3.5) defines the first zero byte as the end of a string option. The pinned reader supplies the whole option value. Verify the display, exact interface filtering and output bytes using synthetic suffixes and pinned reference files only.

- [x] Reproduce trailing text visible to a reader, an interface filter and an export. Check direct exports with a NUL in the caller's label.
- [x] Stop the label at the terminator before making it safe to display. Preserve all original bytes in the header digest. Do not retain a long hidden suffix in the shared string.
- [x] Refuse ambiguous direct exports with a clear error and verify cleanup and recovery.
- [x] Check the compiled browser on a private read-only mount, exercise summary filtering and run the local gates.

| Category | Scenario |
| --- | --- |
| Unit | Leading, embedded and final zero bytes, missing labels, controls and Unicode. |
| Integration | Read little- and big-endian PCAPNG, inspect packet detail and independently inspect a published capture. |
| Positive | Match the visible interface label and preserve interface identity, timestamps and payloads on export. |
| Negative | Hidden bytes must not influence the match or reach display or export. Reject NULs supplied directly to the encoder. |
| Stress | Use a maximum-width name and keep a single short label across frames. |
| Chaos | Change only a hidden byte while preserving size and time, then restore it. Fail closed and recover after invalid export input. |
| Load | Exercise repeated indexed frames, terminal browsing and the 100 synced exports. |
| Mutation | Remove termination, storage detachment or direct export rejection. |

At `4fa4903`, replacing the space in the reference interface name with a zero byte yielded `silly?ethernet interface` in both the displayed packet and the exported file. Filtering by `silly` matched zero of the two expected datagrams. Both the interactive and headless commands reproduced it. The old writer also published a caller's label containing a zero byte on each of the three interface creation paths.

The reader now detaches the visible prefix before applying its display rules, leaving the digest of the original interface block intact. An empty prefix follows the existing unnamed-interface rule. The writer refuses a direct label that cannot be represented faithfully.

| Category | Result |
| --- | --- |
| Unit | Passed leading, middle, repeated and final terminators, empty labels, control characters and Unicode. |
| Integration | Passed all 14 compiled read-only terminal cases and 72 required summary results. Tests also caught omission of the new results from the command gates. |
| Positive | Both byte orders selected the two expected datagrams. pcapgo verified the exported interface, link type, timestamp, length and body in order. |
| Negative | No suffix in the raw output. The writer returned an invalid argument error without including the hidden text or leaving a staged file. |
| Stress | Passed 65,535-byte options across 512 packets followed by a fresh section. Labels share storage without retaining a hidden suffix. |
| Chaos | Changing a suffix byte at the original size and modification time blocked publication. Restoration succeeded. The writer recovered on the first, additional and reserved untimed interfaces. |
| Load | Passed ten focused race repetitions at 32 workers. The rotational export and capture measurements remain separate. |
| Mutation | The first draft with string predicates generated no sites. Explicit byte-position comparisons killed both boundary changes and both condition inversions. Three source faults also failed as expected. |

The comparison to `4fa4903` ran under 4 GiB with swap disabled. All 1,626 skipped sites were outside the diff. Both lint profiles, `make check` at 98.0% aggregate coverage, the guide, export, pipeline, shutdown and terminal regressions passed on Linux.

## Separate captured length from original packet length

A [Simple Packet Block](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.4) uses interface zero's snapshot length to bound the stored prefix. Its unsigned original length can be much larger. In an [Enhanced Packet Block](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.3) both fields are unsigned 32-bit values. Check the exporter as well as the reader so an export cannot silently change the reported wire length.

- [x] Reproduce a small valid untimed prefix with a large original length. Check a timed export with an overflowing original length or an inconsistent snapshot limit.
- [x] Keep the block and captured byte limits, including bad second sections and missing or unlimited interface declarations. Permit framing above 16 MiB only when an untimed payload fits the existing 16 MiB limit and accounts for the entire aligned block body. Preserve exact lengths during summary, inspection, export and reopen.
- [x] Check the block size including alignment before handing a timed packet to pcapgo. Refuse unrepresentable lengths before publication.
- [x] Run both byte orders, recovery, high-volume replay and the local checks. Track full-branch verification in the combined checks above.

| Category | Scenario |
| --- | --- |
| Unit | Zero and finite snapshot limits, padding, largest legal sizes and one byte over. |
| Integration | Read original and exported files in both byte orders. Compare with an independent decoder. |
| Positive | Preserve a large wire length on a small timed or untimed frame. |
| Negative | Reject a short body, a length above the field limit or a captured body above the interface limit. |
| Stress | Use unsigned limits without allocating from the declared wire length. Reopen a full 16 MiB untimed payload and reject excess blocks before allocation. |
| Chaos | Change just the original length after indexing. Fail closed and recover after repair. Ensure rejected writes leave no partial output. |
| Load | Stream many truncated packets through the real export and reader paths. Run the standard synced export workload. |
| Mutation | Exercise first interface selection, zero and exact length boundaries, padding and output validation. |

At `55c1a36` the reader rejected a valid one-byte prefix of a packet with original length 4,294,967,295 in both byte orders. It also rejected its own 16 MiB untimed export. The timed writer published all three invalid test inputs, including one whose wrapped length looked like a complete four-byte packet. A size-only test then exposed padding that would overflow the block size even though each individual field fit.

The reader applies the current section's first interface limit before checking a Simple Packet Block. Only aligned captures that fit the original byte budget may use the extra framing. The writer checks the original length, aligned block size and interface limit before emitting an Enhanced Packet Block.

| Category | Local result |
| --- | --- |
| Unit | Passed first, missing and unlimited interfaces, shorter originals and all padding widths at the size boundary. |
| Integration | Both byte orders passed browse, export and reopen. pcapgo independently read the repaired timed output. |
| Positive | Preserved a maximum unsigned original length on short timed and untimed packets. |
| Negative | Invalid timed lengths returned errors with no output or temporary files. Malformed large blocks failed before growing the input buffer. |
| Stress | Reopened a 16 MiB untimed frame byte for byte. Checked the last aligned 32-bit block length without allocating a multi-gigabyte fixture. |
| Chaos | Changing just the last original length with identical file size and time blocked detail and export. Restoring the source recovered all frames. |
| Load | Passed ten focused 32-worker race runs, a 4,096-frame indexed round trip and 100 synced 1,000-frame exports on the ordinary test filesystem. Rotational storage qualification remains separate. |
| Mutation | All 24 generated changes and three explicit faults failed as expected under the 4 GiB limit with no swap. The 1,617 skipped sites were outside this diff. |

Both lint profiles passed. The uncached Linux `make check` reported 98.1% aggregate coverage. The guide, read-only mount, compiled terminal and summary checks, export, shutdown and pipeline tests passed. The [separate HDD measurements](../hdd-check/plan.md#linux-capture-results-at-55c1a36) concern the preceding revision.

## Verify PCAPNG interface provenance and reader limits

The optional [interface OS](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.2) describes the host that owned the interface. Only the section header can safely identify the export host. A packet carries no evidence of its capture host's OS. The pinned reader also bounds interface metadata per section. A small change in the name or generation of an extra option can put a late interface beyond this limit.

- [x] Inspect the raw interface and section fields from direct, untimed and indexed exports. Reopen an input that uses the reader's full interface budget after export.
- [x] Ensure an export never attributes the current system to an unknown capture host. Keep names, offsets, clocks, original lengths and payloads.
- [x] Exercise excess metadata and a clean following section, including the reader's own memory use after its decoder stops accepting interfaces.
- [x] Verify the public commands, concurrent tests, mutation gate and guide.

| Category | Scenario |
| --- | --- |
| Unit | Verify interface fields for known, missing and repeated names. |
| Integration | Export real PCAPNG, inspect the result through pcapgo and reopen in the browser. |
| Positive | Keep a valid selection readable all the way to the last interface. |
| Negative | Do not invent a capture host, publish an unreadable export or select a dropped descriptor. |
| Stress | Exercise many interface descriptions and the decoder’s exact metadata limit. |
| Chaos | Exercise invalid metadata, check for partial output and restore a valid export. |
| Load | Verify the standard 100 synced exports and sustained multi-interface replay. |
| Mutation | Restore default capture OS attribution or lose a boundary check. |

The first fixture reproduced an export failure on `53bde64`. All 256 interfaces were present in the input, each with a 65,280-byte name. Adding the exporting OS to each interface made the last packet unreadable in the output. The direct encoder attributed both interfaces and sections to the local OS. Omitting `if_os` allowed the full file to reopen and preserved the section field.

Check a second way to exceed that limit. A caller can supply a table that is already too large for the reader. Reject the output before publication and allow an exact fit, repeated references and a fresh section. On input, bound the browser's parallel table of header positions even when the decoder discards descriptions. Continue validating every descriptor and preserve interface zero across a long suffix of unused descriptions.

With the OS attribution fixed, the next two reproductions still failed. The writer published a table one byte over the decoder's limit, and the index retained all 69,632 references when only 65,536 interfaces were accepted. Retention now stops once the next block reveals a decoder refusal. The decoder still receives and checks the remaining blocks. The writer charges the pinned reader's fixed entry cost and actual name bytes on each new interface in the section.

A first implementation fingerprinted the description after adapting the decoder input. Both byte orders then failed whole-second packet reads, and a dedicated digest test caught two altered clock encodings. The final order fingerprints the original bytes before adapting the clock.

| Category | Local result |
| --- | --- |
| Unit | Missing and maximum-width names, original clock digests and decoder-only adaptations passed. |
| Integration | All 256 interfaces at the exact reader budget reopened. The section identifies the export system and the interface omits the unknown OS. |
| Positive | An additional reference to the last interface used no more space. A new section accepted a fresh interface at index zero. |
| Negative | An over-budget writer failed before publication. Packets on dropped interfaces and malformed unreferenced descriptors were rejected. |
| Stress | Both byte orders retained at most one candidate beyond 65,536 accepted interface descriptions after 4,096 excess entries. |
| Chaos | Repaired oversized selections and malformed tail blocks recovered with correct packet order, lengths and timestamps. |
| Load | Ten focused 32-worker race runs passed with the synced 100-export workload on the ordinary test filesystem. The [USB checks](../hdd-check/plan.md#lossless-input-with-a-slow-final-sync-at-beb6574) cover `beb6574` separately. |
| Mutation | All four explicit faults and all 10 Gremlins mutations in the change were caught under 4 GiB with no swap. An independent diff check found no skipped mutation on a changed line. |

`make check` passed with 98.1% aggregate coverage. The guide, read-only mounts, CLI summary, export, shutdown, pipeline and compiled terminal checks passed. The full branch comparison and rotational throughput checks remain separate.

## Preserve clock order and reduce timestamp work

The second 32-worker suite after the live allocation change took 10.015 seconds to check 30,000 big-endian sections with Enhanced Packet Blocks. The ten-second deadline and all four combinations of packet format and byte order stay in place. A five-run CPU profile attributes 240 of 2,110 ms of CPU samples to `packetTime`. Three representative clocks use 248 allocated bytes across six allocations per iteration.

[PCAPNG interface offsets](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-06.html#section-4.2) are signed seconds. The tick count is unsigned. An otherwise valid sum can still be too late for [Go time](https://pkg.go.dev/time#Unix) comparisons. Check the last ordered second and the next one before optimizing.

- [x] Reproduce the ordering failure and require rejection before publishing a partial index.
- [x] Compare every resolution with an independent arbitrary-precision result, including negative offsets and discarded fractions of a nanosecond.
- [x] Preserve the original clock bytes for later reads. Measure the fixed-width conversion and recheck the original deadline in isolation.
- [ ] Run targeted and full race checks, mutation, read-only mounts, compiled terminal, documentation and repository checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Compare binary and decimal timestamps at every resolution, offset sign and carry boundary. |
| Integration | Index, display and export timed and untimed frames in both byte orders. |
| Positive | Retain all representable seconds and truncate fractional nanoseconds once. |
| Negative | Reject sums that overflow signed seconds or break chronological comparisons. |
| Stress | Exercise the largest tick and offset words and extreme exponents without large intermediate values. |
| Chaos | Insert a clock that exceeds the ordered range, restore it and check exports and later sections. |
| Load | Verify all four 30,000-section workloads within ten seconds and compare allocations. |
| Mutation | Exercise multiplication, division, shifts, truncation, signs and overflow. |

On `4849527` the reference check failed on both bases. The first wrapped positive second sorted before 1970. All four byte order and packet type pairs accepted the malformed clock. The fixed-width candidate passed 8,960 reference comparisons, the last ordered second and rejection of both wrapped boundary cases. The 30,000-section checks passed in isolation. Concurrent acceptance, the complete branch mutation run and HDD qualification remain open at the Windows checkpoint.

### Negative timestamps after the Windows checkpoint

- [x] Set the sign bit directly for negative seconds and keep 100% mutation coverage and efficacy.
- [x] Compare results against arbitrary precision and measure allocation costs again.
- [x] Run the bounded gate relative to `c817c64`. Both inversion and removal of the sign-bit assignment were caught, with 100% efficacy and coverage. The 1,668 other sites were outside this diff.
- [ ] Verify all mutations on the corrected branch and confirm native CI.

The Linux job on `c817c64` killed 1,358 of 1,359 mutants. Adding and subtracting the minimum signed word differ by exactly one full 64-bit wrap. Setting the sign bit expresses the intended conversion and removes that ambiguity. The reference and overflow race tests passed. Three runs of `BenchmarkOfflineClock` took 105.5–113.8 ns per iteration with zero heap allocations, down from six allocations and 248 bytes.

The corrected assignment also passed Linux `make check` with fresh race and coverage runs. Aggregate statement coverage was 98.1%.

## Malformed PCAPNG interface names

An invalid byte can grow into a three-byte replacement character during display sanitization. With a full-length option that can make a selection impossible to export. The [PCAPNG string rules](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-06.html#section-3.6.3) allow discarding malformed input and require valid UTF-8 output.

- [x] Reproduce expansion at the 65,535-byte limit and direct publication of malformed names.
- [x] Check the visible prefix only. Use the ordinary unnamed interface label when it is invalid and keep the entire header in the integrity check.
- [x] Reject invalid direct export names without echoing them, clean up and retry with a valid multibyte name.
- [x] Run read-only tests, load, race and mutation checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Check malformed prefixes, incomplete glyphs, NUL boundaries and valid U+FFFD. |
| Integration | Read two sections, export selected frames, reopen them and compare the input bytes. |
| Positive | Allow valid names at the byte limit and ignore invalid bytes following a zero byte. |
| Negative | Reject an invalid writer name on the first, additional and untimed interface paths. |
| Stress | Share a single label across 512 frames per section even when every input byte is malformed. |
| Chaos | Replace the invalid writer name after a failed publication and verify clean recovery. |
| Load | Run the existing 8,192-section, 10,000-frame read and 100-export workloads. |
| Mutation | Bypass either UTF-8 check and require a failing assertion. |

On `9d7db22`, ten cases failed. Both maximum-width malformed options grew too large for export and the direct writer accepted invalid bytes. The fix passed unit, two-section round trips, valid and invalid boundaries, sharing across 512 frames and all three publication recovery cases. The source remained byte-for-byte identical. The normal test filesystem passed 8,192 sections in 0.60 s, both 10,000-frame reads within 0.53 s apiece and 100 synced exports in 0.37 s.

Ten focused race runs with 32 workers, all seven Linux read-only terminal fixtures, the summary CLI, guide and `make check` passed with 97.9% aggregate coverage. Gremlins generated no site on these new function calls. Both explicit mutations bypassing the UTF-8 guards failed at the expected assertions in the 4 GiB no-swap run. No generated site on a changed line was skipped. Full branch and physical disk checks remain separate.

## Keep the selected packet visible when navigating offline

The 32-worker race run exceeded the ten-second navigation budget. A profile of the 4,096-frame untimed workload attributed 880 ms of 1 s sampled CPU time to table viewport updates. The page switch rendered rows at the old cursor and again at the new one. Setting the cursor did not scroll the selection into view.

- [x] Check the actual table contents, file selection and opened packet across filters, time seeks and page boundaries. Include shrinking to one visible row.
- [x] Apply the page and cursor together, clearing stale scroll state. Keep a stationary table unchanged.
- [x] Check table ownership across model copies, hints during delayed reads and correct selection after resize.
- [x] Run the existing load test, compiled terminal cases, mutation testing and concurrent checks with the same budgets.

| Coverage | Scenario |
| --- | --- |
| Unit | Check the cursor, selected time, viewport height and previous model. |
| Integration | Render a PCAPNG file, open the original packet and run both formats in a real terminal. |
| Positive | Navigate, seek, filter, resize and reopen the selected row. |
| Negative | Stay at the boundary, preserve empty selections and avoid stale rows. |
| Stress | Move over thousands of rows while detail completion is blocked. |
| Chaos | Keep navigation and cancellation available during a stalled file read. |
| Load | Keep the ten-second untimed workload and the 100 ms interaction budget. |
| Mutation | Lose scrolling, ignore resize, break shared model ownership or remove stationary reuse. |

On `189b4f8`, nine of twelve offline cases failed before the change. A page jump or time seek could leave the selected packet below the displayed rows. The first generated mutation run also exposed an untested height boundary outside the offline branch. Six of eight compact live and rewind cases failed on the original layout.

All three views now reserve space for a header and at least one packet. Live and offline tables position the cursor after replacing the page. A resize of a new empty table preserves its initial selection. The existing model-copy test caught an early attempt that moved that cursor to −1.

All twenty new cases passed. Ten focused race runs with 32 workers checked visible rows, Enter, empty results, old model copies, blocked detail reads, cancellation and recovery. The 4,096-frame untimed workload took 0.63 to 1.02 seconds. During 4,095 selections with a read blocked, the largest p95 was 0.740 ms. Compiled terminal tests, read-only mounts, Windows cross-builds and the guide passed.

The 32-worker `make check` remained incomplete. The first checks missed the live index limit at 10.045 and 10.456 seconds. The final run missed PCAPNG section recovery at 11.313 seconds, live indexing at 12.306 seconds, JSONL retention at 10.637 seconds and rewind p95 at 107.66 ms. Keep all four limits.

The first explicit compact-height mutation matched two constants. Targeting the resize expression made the edit specific. All seven focused mutations and all nine generated mutations passed under the 4 GiB no-swap limit. No changed line was skipped. The combined mutation run still needs verification.

- [ ] Pass the combined timing and mutation gates, HDD interactions and native CI.

## Bound copies while indexing the first block

The full race suite missed the ten-second PCAPNG recovery limit. Heap profiles also showed repeated growth of the first record slice. Indexes estimate their initial capacity from untrusted file sizes and snapshot lengths. A large declared limit on many small frames can leave the estimate far below one block.

- [x] Reproduce excess capacity and copying on empty, partial and almost-full initial reservations.
- [x] Compare the same input before and after the change. Keep the initial reservation rules and the fixed block size.
- [x] Verify file checks, timestamps, summaries, filter views, ordering and exact byte recovery on both sides of the boundary.
- [x] Verify concurrent workloads, read-only terminal operations and mutation coverage.

| Coverage | Scenario |
| --- | --- |
| Unit | Bound storage and cumulative record copies for each initial reservation. |
| Integration | Read uncompressed PCAP and PCAPNG from real files and open the original frames. |
| Positive | Preserve the first, middle, last and following rows at rollover. |
| Negative | Reject a truncated last frame and report the correct index. |
| Stress | Check multiple full blocks and both exact and irregular reservations. |
| Chaos | Restore a damaged tail across a clock reset, open the file again and verify bytes. |
| Load | Compare allocations and recovery at the same record count. Keep the existing concurrent deadlines. |
| Mutation | Detect lost copied rows, oversized reserves and broken rollover. |

At `378e4fd`, three reservation checks failed. A block of 32,768 rows could retain 41,170 slots. Starting empty, it had already copied 67,443 rows by row 15,692. Doubling the first estimate can leave more unused slots in a partial block, but it caps each allocation at 32,768 and bounds cumulative growth copies below two blocks. Subsequent blocks still start at full capacity.

Medians of three runs of `make benchmark-offline-index` on 32,769 one-byte frames per file with a 65,535-byte snapshot limit follow. Times include indexing and closing. Allocation totals measure all bytes allocated per operation, including temporary arrays.

| File | Before bytes | After bytes | Before ms | After ms |
| --- | ---: | ---: | ---: | ---: |
| PCAP | 58,828,300 | 26,853,881 | 48.60 | 19.43 |
| PCAPNG | 48,665,310 | 27,685,524 | 41.86 | 21.43 |

| Coverage | Result |
| --- | --- |
| Unit, stress | Passed all six initial sizes and crossed two blocks. |
| Integration, positive | Passed real files, marker bytes, summaries, views, read-only terminal and summary. |
| Negative, chaos | Passed truncated-tail rejection, repaired clock reset and interface recovery. Round-trip and PCAPNG fuzzing passed 2,999 and 1,681 cases. |
| Load | Passed ten focused 32-worker race runs and the benchmark. The full ten-run series is pending. |
| Mutation | Passed four focused edits, the explicit suite and all three generated mutations in the diff. No changed mutation was skipped. |

The docs build and `make check` passed at 98.1% aggregate coverage. The Windows capture tests cross-compiled.

- [ ] Pass ten complete race runs, the full branch mutation comparison, HDD trials and native CI.

## Repeated small sections under competing load

Run 10 of the full 32-worker race series at `908078d` failed the 30,000-section clock test for legacy packet blocks. Big-endian took 10.775 seconds and little-endian took 10.513 seconds. The enhanced pair passed. The same run took 10.308 seconds for 65,536 indexed writes and reads. Each budget is ten seconds. All nine preceding runs passed, including all four timestamp cases. Keep the record counts, independent timestamp checks, file assertions and all deadlines.

- [x] Measure where the four independent 30,000-section scans spend time and allocate.
- [x] Compare targeted changes with the same captures and exercise an invalid interface or clock followed by recovery.
- [x] Check multi-section isolation, both byte orders, names, timestamps, checksums and read-only terminal output.
- [x] Repeat the focused races and run repository and mutation checks.
- [ ] Pass the full ten-run series and the branch-wide mutation, HDD and native platform checks.

| Coverage | Scenario |
| --- | --- |
| Unit | Preserve indexed metadata after the decoder moves on to another section. |
| Integration | Read real files with 30,000 small sections in both byte orders. |
| Positive | Compare legacy and enhanced timestamps and recover original payloads. |
| Negative | Reject malformed clocks, missing interfaces and changed packet bytes. |
| Stress | Exercise many sections and many distinct interfaces in parallel. |
| Chaos | Inject malformed timestamp options then repair and reopen the original file. |
| Load | Compare the complete scan and the original ten-second clock workload under contention. |
| Mutation | Detect incorrect timestamps or headers, lost data and an incorrect interface. |

Across the ten race suites, memory peaked at 6.0 to 8.1 GiB without swapping. In run 10 the test scope used the equivalent of 5.75 CPU threads and other work used about 6.73. Some tasks waited for CPU for 37.5% of elapsed time. Disk pressure in the test scope was 0.1%. All ten rewind p95 results passed. The first scope command requested the now deprecated CPUAccounting option. The host ignored it and still provided CPU usage in cpu.stat. Future measurements read that counter directly.

Five runs of the original timestamp test passed in isolation. The sampled profile attributed 640 ms to formatting an unnamed secondary interface, 40 MiB to preparing the block before a full read and 171.51 MiB to copying an almost-full first block. Measure these effects separately.

At `908078d` the new tests found duplicate generated labels in sections 1, 5 and 8. Estimates of 24,576 and 32,767 records could also force one more large copy. Only the most recent generated secondary name is shared across sections. Interface descriptors, user names, fingerprints and clock data retain their original scope.

The PCAPNG reader now grows its scratch space only as needed. It requires a successful full read before any block can reach the decoder. It reserves a full 32,768-row first block from a three-quarter estimate. At most 8,192 additional slots may be unused for files with larger-than-expected frames or metadata. The maximum reservation and all classic PCAP estimates are unchanged.

Each temporary build ran the four 30,000-section tests three times. The benchmarks measured two 32,000-section files each time on Linux amd64. Medians under the race detector follow.

| Variant | Clock test seconds | Benchmark ms | MB allocated per file |
| --- | ---: | ---: | ---: |
| Baseline | 1.005 | 722.52 | 25.74 |
| Share fallback labels | 0.800 | 535.60 | 23.68 |
| Reserve near a full block | 0.900 | 652.02 | 18.66 |
| Reuse block storage | 0.990 | 674.41 | 24.20 |
| All three | 0.710 | 490.81 | 15.07 |
| Also pass interface and capture fields by pointer | 0.700 | 498.51 | 15.07 |

Kept the first three improvements. The pointer variant slightly slowed the larger benchmark and saved no allocations. In the ordinary build, median legacy scan time fell from 48.34 to 40.12 ms and enhanced scan time fell from 51.24 to 42.16 ms. Both now allocate 15.07 MB across 96,033 allocations per scan, down from 22.66 MB across about 128,037.

| Coverage | Result |
| --- | --- |
| Unit, positive | Passed mixed user labels, invalid UTF-8, empty strings, independent offsets and all five reservation boundaries. |
| Integration, negative | Passed both packet formats, both byte orders, every truncated final block, read-only terminal and summary. Windows tests cross-compiled. |
| Stress, chaos | Passed ten full interface tables and ten repair and reopen tests, up to 2.73 s for recovery. |
| Load | Passed all forty focused clock tests under the race detector at 1.04 to 1.45 s. |
| Mutation | Passed three focused edits and the explicit suite. All seven generated faults in this change were caught. No changed line was skipped. |

Bounded PCAPNG fuzzing passed 2,904 cases. The docs build and `make check` passed at 98.1% aggregate coverage.

## Confirm wire lengths across release architectures

- [x] Compare the five targets in `.github/workflows/release.yml` with the packet model and the PCAPNG length tests.
- [x] Cross-build the Linux ARM64 program and execute the matching offline, export, storage, terminal and command fixtures under emulation.
- [x] Check an additional Linux x86 build against maximum wire lengths. Record failures without weakening the boundary cases.
- [x] Document the supported range and verify the guide.

The working tree for `91ef214` used Go 1.27.5 and a target libpcap build. The ARM64 test programs passed 430 checks under emulation. Of these, 30 were command checks, 303 capture, 62 store, eight export and 27 UI. The staged ARM64 and x86 programs each passed all 86 command cases plus the native-home and XDG configuration tests. These checks do not qualify live capture on native ARM hardware.

The 32-bit Linux executable built. The export tests failed to compile at `int(largest)` in `TestExportEnhancedRecovery`. Both byte orders in `TestOfflineSimpleLengths` rejected a valid one-byte capture with an original length of 4,294,967,295. Neither the model's signed `int` nor gopacket's `CaptureInfo.Length` can represent this value on 32-bit hosts. The five release targets use 64-bit integers. Preserve the checks and make the release boundary explicit.

On native Linux amd64 the 32-worker race run passed `TestOfflineSimpleLengths` and `TestExportEnhancedRecovery`, including both PCAPNG byte orders and recovery after an oversized length. `make docs` passed. Native ARM64, Windows and macOS remain separate checks.

## Reuse large validated packet blocks

A full race profile at `f55e2fb` attributed 128.6 MiB of allocations to `pcapgo.readFull` for one 16 MiB simple packet. At `f2c5dec` eight complete 32-worker race runs passed with live index times between 7.808 and 9.570 s. Run nine failed at 10.335 s. Its scope peaked at 7.12 GiB with zero swap. All 3,263 other checks passed. Rewind p95 measured 28.69 ms.

The indexer already held the complete block. The pinned decoder grows a second buffer above 262,144 bytes.

- [x] Reproduce the extra storage at the decoder boundary. Record ordinary and large-packet allocation counts before and after.
- [x] Keep the original frame, length, offsets, padding, trailer and digest. Preserve decoder checks for interfaces, clocks and options and the normal path for smaller frames.
- [x] Verify exact bytes in both byte orders, the largest legal frame, corruption recovery, fuzz cases and bounded mutations.
- [ ] Check memory and latency in the full workload, compiled read-only terminal and native builds.

| Coverage | Scenario |
| --- | --- |
| Unit | Measure bytes sent to the decoder, the lifetime of borrowed frame data and framing around the allocation boundary. |
| Integration | Index real mixed files, reread raw packets after later blocks, then export and reopen a maximum selection. |
| Positive | Simple, enhanced and legacy blocks, little and big endian, including nonzero padding and packet options. |
| Negative | Reject unknown interfaces, bad lengths, short bodies, invalid options and damaged block trailers. |
| Stress | Keep the existing 16 MiB ceiling. Include repeated large frames, an ordinary successor and a section transition. |
| Chaos | Inject invalid framing and metadata. Verify errors then open the restored file and reread both packets. |
| Load | Compare allocations and throughput below and above the decoder cutoff, then recheck the live index under contention. |
| Mutation | Change framing, lifetime, cutoff and borrowed lengths. Require explicit faults and all new Gremlins mutants to fail. |

The old path allocated a second 524,288-byte payload buffer in eight cases. For a 262,145-byte packet, all three block types sent the whole packet through the decoder. The adapter now supplies a short packet header and matching trailer only for large, exactly framed packets without options. It preserves the wire length. After decoder acceptance it borrows the capacity-limited payload from the original block. The original prefix, payload, padding and trailer still feed the digest. That block determines the offset of the next packet. Classic PCAP is unchanged.

Three-run medians at 32 workers include an open, index and close. Allocations cover the whole operation.

| Frame | Old bytes/open | New bytes/open | Old elapsed | New elapsed |
| --- | ---: | ---: | ---: | ---: |
| 1 KiB enhanced | 17,382 | 17,430 | 28.55 µs | 28.67 µs |
| 256 KiB enhanced | 1,103,199 | 1,103,241 | 462.21 µs | 467.23 µs |
| 256 KiB plus one legacy | 1,627,871 | 840,924 | 725.04 µs | 369.72 µs |
| 16 MiB simple | 92,563,127 | 25,713,810 | 41.47 ms | 19.63 ms |
| 16 MiB enhanced | 92,563,161 | 25,713,898 | 35.69 ms | 18.89 ms |

The extra header and slice cost about 48 bytes per file on the small-frame path. The maximum simple export race profile attributed 89.02 MiB to the entire test, down from 217.13 MiB. The classic-to-enhanced test still attributed 127.97 MiB to the classic PCAP decoder. Both tests verified the exported bytes.

| Coverage | Linux amd64 result |
| --- | --- |
| Unit | Passed. Independent checks compared both decoder-facing lengths, all header fields, capacity and the next block's offset. |
| Integration | Passed. Both 16 MiB exports reopened, and all 14 existing PTY trials passed on ordinary storage and again on private read-only mounts. |
| Positive | Passed. Seven layouts across both byte orders retained packet bytes and timing. The new decoder comparison passed 222,960 large-packet cases. Round-trip fuzzing passed 3,169 PCAPNG and 5,367 classic cases. |
| Negative | Passed. Rejected invalid interfaces, length limits, short data, damaged trailers and invalid option lists. |
| Stress | Passed. Ten 32-worker race runs covered the 16 MiB limit, both sides of the decoder cutoff and the discarded-interface limit. |
| Chaos | Passed. All six damaged input cases recovered on a clean reopen and verified both sections and every source byte. |
| Load | Passed the index benchmarks above. Another complete concurrent series and native platform runs remain open. |
| Mutation | Passed the five new decoder edits, missing-fuzzer check and all 18 eligible generated mutants against `f2c5dec`. No changed line was skipped. |

The guide and `make check` passed with 98.1% aggregate coverage. Removing the test-file exemption in a temporary check found a variable path in the new recovery test. The fixture now reads and writes through a private directory handle. Ten extra recovery races, `make check` and the 18 generated mutations passed again. Neither new test file produced a finding in the stricter scan. It still reported 244 findings elsewhere.

## Bound classic PCAP payload storage while indexing

At `6afa68a` the large PCAPNG path already reuses a validated block. The pinned classic reader still grows a separate buffer by doubling it for every payload over 256 KiB, even if the PCAP header has a usable snapshot length. Check whether the ordinary and maximum workloads justify a bounded fast path. Keep the same public format, timestamps, error priority, offsets and reread checks.

- [x] Reproduce excess storage and absence of reuse with the original decoder and measure complete opens.
- [x] Use one scanner-owned buffer only for checked large classic packets. Keep the decoder's checks for ordinary and inconsistent sizes and preserve short reads.
- [x] Compare the new path with the pinned decoder across both clocks and both byte orders. Check an ordinary packet after two large frames and export the selection.
- [x] Require the compiled browser to filter and inspect a 16 MiB classic frame and reject its truncated copy on ordinary and read-only mounts.
- [x] Verify load and memory, fault recovery, changed-line mutation, race tests and read-only browsing.

| Coverage | Scenario |
| --- | --- |
| Unit | Check the 256 KiB threshold, scratch reuse, exact extent, wire lengths and timestamps. |
| Integration | Reopen real files, check selection exports and exercise the compiled read-only browser. |
| Positive | Both byte orders, microseconds and nanoseconds, zero snap length, exact limits and a smaller following record. |
| Negative | Truncation, invalid wire or snapshot lengths, missing header, timestamp overflow and unsupported declarations. |
| Stress | Read the maximum 16 MiB and compare repeated large frames to the independent decoder. |
| Chaos | Interrupt reads, repair the fixture and read the exact packet again. |
| Load | Compare complete opens for ordinary, boundary and maximum captures. Check the concurrent index deadline separately. |
| Mutation | Change a guard, a byte offset, capture time or length, and check the 100% requirement under 4 GiB without swap. |

### Measurements and regression coverage

At `fcc126e` the four combinations of microseconds, nanoseconds and byte order exposed 524,288 bytes of capacity for 262,147 captured bytes. The baseline test used a private pass-through to the original decoder. With appended data available beyond the initial file size, the decoder also returned the complete payload before the final file identity check. The browser checked the file again before publishing an index.

The scanner retains one buffer for classic packets over 256 KiB that fit the clamped decoder limit, wire length and original file boundary. It extracts the time from the peeked bytes before consuming the header and applies the decoder's time resolution. Unsupported lengths and ordinary records still use the pinned decoder. A missing or partial large body fails before allocation. Indexed reads still check the original header, bytes and file identity.

The first implementation made each copied header escape to the heap. Three opens of the 32,769-record benchmark each took 32,811 allocations instead of 42. Reading the fields from the buffered input before discarding it restored 42 in all three comparisons. Each pair below gives the medians of three complete opens on the same Linux host. Elapsed time varied under concurrent work.

| Classic PCAP second record | Original bytes/open | Revised bytes/open | Original µs | Revised µs |
| --- | ---: | ---: | ---: | ---: |
| 1 KiB | 8,400 | 8,400 | 22.75 | 24.46 |
| 256 KiB | 269,520 | 269,520 | 316.02 | 326.14 |
| 256 KiB plus one byte | 1,056,027 | 539,856 | 437.89 | 377.99 |
| 16 MiB | 67,116,319 | 17,046,736 | 23,319.09 | 17,230.59 |

Omitting the classic fuzzer or large-frame terminal case failed the recipe checks even with a successful child process. Both terminal runs selected the second matching TCP frame after crossing an unrelated short frame. They opened its 16 MiB detail, opened the dashboard and rejected a truncated copy at record 3 without writes.

| Coverage | Result |
| --- | --- |
| Unit | Passed the decoder boundary, storage reuse, byte order, timestamp, wire length, following record and error priority checks. |
| Integration | Passed all 20 terminal cases (18 PTY sessions and two executable checks) on normal and private read-only mounts. The staged static executable also passed all 20 and its summary tests. |
| Positive | Passed 268,752 differential fuzz cases against pcapgo and 1,243 ordinary PCAP round trips. |
| Negative | Passed exact rejection of a missing or partial body, inconsistent snap and wire sizes and invalid fractions. |
| Stress | Passed maximum-frame export, repeated frames and ten 32-worker race runs on the reader and large read-only terminal cases. |
| Chaos | Passed interrupted header and body reads, repaired data and two public truncation diagnostics. |
| Load | Passed the full-block allocation comparison. A maximum open used 74.6% fewer allocated bytes. The two smaller median times increased in this sample. |
| Mutation | Passed both explicit mutation stages, including five targeted faults, and killed all 17 generated mutations on changed lines under 4 GiB without swap. The diff audit found no skipped changed lines. |

The guide and `make check` passed with 98.1% aggregate coverage. The dependency scan found 11 module advisories with no affected imported package or called symbol. Linux ARM64 emulation passed 561 focused checks across six packages, plus 86 summary checks, both configuration cases and the 20 read-only terminal cases against the staged executable. Native CI and ten full concurrent runs on a committed revision remain separate gates.

### Return to the preceding offline page

On top of `be5dee9`, the 32-worker race check with the terminal input tests missed three independent deadlines. Indexed reads and writes took 13.435 seconds. Rewind p95 was 118.76 ms. The untimed navigation test ran for 11.52 seconds and exceeded its ten-second navigation budget. It alternates between the first and last pages of 4,095 matches. Investigate repeated decoding and formatting when moving across a page boundary in a stable selection.

- [x] Reproduce rebuilding the same page on a return to the same row. Preserve every movement and the complete original workload.
- [x] Retain at most one preceding page of metadata and prepared rows. Invalidate it on any new selection, flow or viewport change. Do not retain detail payloads or mutable query state.
- [x] Check navigation, detail and export behavior with normal and partial pages, filters, flows, resize and read errors. Compare live allocations and elapsed time on identical inputs.
- [x] Run the repository, mutation and read-only PTY checks. Keep full concurrent and native checks separate.

| Coverage | Scenario |
| --- | --- |
| Unit | A round trip preserves prepared rows and matching packet metadata. |
| Integration | Open a real PCAPNG, navigate, inspect bytes and export the active selection. |
| Positive | Return to the same cursor, a different cursor and a final partial page. |
| Negative | Do not reuse a stale selection, dimensions or a page evicted by a third page. |
| Stress | Cross both boundaries repeatedly and retain immutable prior models. |
| Chaos | Interrupt a read after returning to a page. Keep the error and restore normal access on a fresh source. |
| Load | Compare ordinary and race builds on all 100 navigation cycles. Run the existing large-file PTY checks. |
| Mutation | Drop the saved page, local cursor movement, metadata, selection invalidation or resize invalidation. |

Before the change, returning across a page boundary rebuilt both the cells and packet metadata in all three reuse cases. The browser now retains one preceding page of at most 256 indexed rows. An exact return reuses the table. A different cursor on that page draws the requested row from the same cells. A third page, new filter, flow change or window size change invalidates the previous selection. Opening detail always rereads and verifies the original bytes.

Six alternating pairs measured a move to a final partial page and back, including both views. Medians are for identical inputs. The bytes count allocations, not retained process memory.

| Build | Before | After | Bytes before / after | Allocations before / after |
| --- | ---: | ---: | ---: | ---: |
| Ordinary | 752 µs | 86 µs | 235,208 / 48,800 | 4,155 / 239 |
| Race | 4.42 ms | 0.51 ms | 244,442 / 49,817 | 4,161 / 247 |

| Coverage | Result |
| --- | --- |
| Unit, positive | Passed returns to the same and different cursors, preserving earlier table values. |
| Integration | Passed both 20-case executable trials on ordinary files and private read-only mounts. |
| Negative | Passed selection, resize, third-page eviction and closed-file checks. |
| Stress, chaos | Ten focused race runs passed. The original 100 navigation cycles took 0.23 to 0.52 seconds including setup in those runs. Detail failed on a closed file and recovered after reopening. |
| Load | On 3 million records, 20 cold reads per format took 57.04 ms p95 on PCAP and 52.20 ms on PCAPNG. While a reply was pending, movement, queuing and cancellation stayed within 17.33 ms p95. One full flow selection trial failed. |
| Mutation | Six new explicit changes and both prior navigation changes were detected under 4 GiB with no swap. |

All eight three-million-frame read-only PTY trials passed. The slowest of the 64 interaction p95 values was 66.62 ms. Startup ranged from 9.07 to 34.66 seconds and is measured separately. Each export trial independently verified all 3 million packets. Their four navigation p95 values ranged from 17.15 to 18.65 ms.

### Reuse packet classifications for fresh flow selections

The untimed-gap workload failed flow selection at 100.048578 ms p95 on the first page-reuse build. The other seven three-million-frame trials passed. The selection test moves to a different position before each measurement so a last-position cache cannot hide the scan. File-order selection, original wire lengths and per-interface direction totals must remain exact.

- [x] Count endpoint comparisons across a worker and block boundary. Verify that every selected frame is still counted and exported.
- [x] Reuse immutable view classes for direction and wire length within each worker, preserving separate results for full, dense and unfinished blocks.
- [x] Check normal and reversed flows, partial captures, changing filters, new sections, export, recovery and the complete large-file workload.

| Coverage | Scenario |
| --- | --- |
| Unit | Match the port and original length for repeated, distinct and unsealed views. |
| Integration | Select real TCP and UDP flows on PCAP and PCAPNG, export and independently reopen. |
| Positive | Claim the selected direction first and keep file order, origin position and totals. |
| Negative | Do not merge interfaces with equal names or carry a result across a block or filter change. |
| Stress | Cross the 256-class limit, 32,768-record blocks and worker boundaries. |
| Chaos | Preserve partial input and missing capture errors and verify recovery. |
| Load | Measure fresh scans at different parent positions. Repeat the eight large-file trials and all interaction budgets. |
| Mutation | Damage direction and bytes, reuse a stale class or bypass shared classification. |

The instrumented 65,538-frame test made 65,538 direction comparisons before the change and 14 after it. The bound is 26. Each worker now classifies an identical packet view once per compact block. It still counts each occurrence and appends every matching offset. Dense blocks and the open tail use the packet directly. Results never cross workers, filters or blocks.

Four alternating pairs selected new parent positions on 393,216 packets. Each sample opened and left a flow and checked its two directional totals.

| Median per scan | Before | After |
| --- | ---: | ---: |
| Ordinary | 6.187 ms | 3.683 ms |
| Race | 274.79 ms | 60.53 ms |
| Ordinary allocated bytes | 3,804,015 | 3,804,331 |
| Race allocated bytes | 3,818,592 | 3,815,284 |

| Coverage | Result |
| --- | --- |
| Unit and positive | Passed. The typed results matched the original port and length on compact, dense and unsealed records. Direction, order, totals and selected position were exact. |
| Integration | Passed. Real classic and PCAPNG fixtures covered selection, filtering and exported frames. |
| Negative and stress | Passed. Interface identity, class reuse across blocks, the class limit and parallel flow counts passed ten race runs at 32 workers. |
| Chaos | Passed. A changed source blocked detail while metadata still worked. Restoring the file reopened detail with the same flow. |
| Load | Passed. All eight three-million-frame trials on the workspace HDD passed all 64 p95 checks. Flow selection ranged from 8.23 to 15.68 ms, including 9.06 ms for the untimed gap. The slowest interaction was 19.37 ms. |
| Mutation | All nine focused faults were detected, including five new flow mutations. The typed checks initially reached two prior predicate faults first. Moving them after the original assertions restored both expected diagnostics. |

The final guide, compiled terminal and read-only mount checks passed. Both explicit mutation stages passed under 4 GiB without swap. All 12 generated mutations against `827e7a6` were killed. The diff audit found no changed site skipped. The 32-worker `make check` passed every UI test but failed [live indexing](../indexed-load/plan.md) at 11.470 seconds against ten. The separate coverage target passed its own race prerequisite and all package floors with 98.1% overall. The earlier timing failure remains open alongside the full branch and native checks.

## Reduce work per PCAPNG block during concurrent indexing

An uncached 32-worker race run on `5d6a015` with HDD test diagnostics exceeded ten seconds on each of the four 30,000-section clock workloads. The elapsed times ranged from 10.069 to 10.687 seconds. The original deadline, full input, exact order of every timestamp, replay checks and concurrent workloads remain required.

- [x] Compare the original scanner with a slice instead of a reader for delivery, delayed consumption of one block or a full chunk, one digest over the complete packet block and a combination of those changes.
- [x] Compare immediate delivery, bounded reuse of identical header checksums and compact header allocation. Preserve the bytes used by detail and export, including options before adaptation.
- [x] Check mixed byte orders, section lengths, large simple packets, clock adaptations, truncated fields, stale files and restoration.
- [x] Verify retained changes with independent fixtures, 32-worker races, bounded mutation, fuzzing and the full repository gate.

| Coverage | Scenario |
| --- | --- |
| Unit | Empty, partial, exact and wide block delivery and a read after the last byte. |
| Integration | Reopen real PCAPNG files through the browser and compare detail and export against the unchanged source. |
| Positive | Enhanced, simple and legacy packet blocks in both byte orders and multiple sections. |
| Negative | Reject inconsistent lengths, invalid options, missing interfaces and changed backing data. |
| Stress | Fill the interface budget, switch sections and alternate very small and maximum-size packets. |
| Chaos | Inject short and failed reads and restore with a complete source. |
| Load | Time each 30,000-section workload, both 32,000-section scans and the 32,769-packet index boundary. |
| Mutation | Detect dropped bytes, stale headers, wrong digests and lost errors in any retained change. |

### First comparison at `b7170be`

A first attempt to consume a borrowed input block later failed `TestLargeSimpleFraming` for both byte orders. The large-packet check looked at the preceding descriptor. Moving both fixed header lookups to the same cursor resolved the failure. Each corrected build passed the ordinary validation tests and six ordinary and six race trials of all four timestamp cases and the benchmarks.

| Measurement | Original | Slice | One block | Chunk | Whole digest | Combined |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Ordinary clocks CPU ms | 335.50 | 303.00 | 320.00 | 315.50 | 331.50 | 327.00 |
| Legacy ms | 41.94 | 38.70 | 42.66 | 40.11 | 48.54 | 41.92 |
| Enhanced ms | 40.32 | 41.47 | 47.38 | 40.79 | 46.81 | 38.32 |
| Block rollover ms | 22.74 | 25.34 | 24.81 | 25.16 | 23.40 | 22.29 |
| Race clocks CPU ms | 2947.50 | 2947.00 | 2798.00 | 2864.50 | 2978.50 | 2820.50 |
| Legacy race ms | 559.26 | 529.99 | 495.87 | 507.81 | 549.50 | 470.61 |
| Enhanced race ms | 563.34 | 542.23 | 495.58 | 523.40 | 572.55 | 506.68 |
| Block rollover race ms | 242.17 | 218.83 | 225.40 | 250.17 | 235.71 | 229.06 |

The numbers are medians. Clock CPU includes the four concurrent cases together. Borrowing one block improved instrumented scans but slowed all three ordinary benchmarks. The combined change also carried extra buffer ownership rules and failed to consistently improve ordinary indexing. Keep testing a smaller change without borrowing input across calls.

### Scanner-owned header bytes and partial delivery

A second set of private builds on `b7170be` compared an immediate copy for whole blocks, the same copy with early return on empty options, and a direct buffered read with a fallback for short blocks. Three further builds reused a digest only on an exact match of a small header, grouped eight header allocations at a time, or combined exact header matches with the slice delivery path. All six ordinary and six race samples per build passed. The ordinary validation suites also passed.

| Measurement | Original | Immediate | No options | Direct read | Digest | Group | Digest and slice |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Ordinary clocks CPU ms | 312.50 | 318.50 | 307.50 | 298.50 | 304.00 | 314.00 | 282.00 |
| Legacy ms | 40.16 | 37.21 | 36.58 | 38.52 | 33.91 | 36.75 | 31.73 |
| Enhanced ms | 38.98 | 37.11 | 36.28 | 35.33 | 34.59 | 37.98 | 33.11 |
| Block rollover ms | 22.17 | 21.12 | 22.58 | 21.64 | 23.18 | 23.25 | 20.74 |
| Race clocks CPU ms | 2958.00 | 2999.00 | 2990.00 | 3178.00 | 2988.00 | 2779.50 | 2784.50 |
| Legacy race ms | 492.51 | 586.07 | 531.03 | 565.85 | 469.80 | 513.38 | 441.33 |
| Enhanced race ms | 533.67 | 543.41 | 560.17 | 551.90 | 489.36 | 526.63 | 477.45 |
| Block rollover race ms | 234.53 | 247.01 | 223.81 | 236.76 | 237.06 | 228.27 | 225.93 |

The combined build reduced the median elapsed times of all three benchmarks in both modes. It also reduced the total CPU used by the timestamp cases. Grouping allocations would let a retained interface keep unrelated header references alive. Keep header lifetimes independent.

The original reader with a passive slot observed no retained bytes at 12, 63 and 64 bytes. The proposed implementation keeps a fixed 64-byte array for the section and for each of four rotating interface slots. The selection is only a hint to reduce repeated comparisons at the same interface position. It must compare every original header byte and always publish the current section and offset. Larger headers always use the complete wire checksum. No cache remains in the resulting offline index. The decoder gets a copy of the next portion of a validated block. A zero-length read cannot discard any bytes.

### Final fingerprint and delivery checks

The block delivery fault that bypassed all input returned zero bytes with no error. The extracted block tail also returned that result after exhaustion with both empty and nonempty destinations. This could leave an unbounded reader spinning during a fault. The tail now preserves the previous EOF contract. An empty request against a live block consumes nothing. The single-read fault was rechecked in the bounded scope before running longer tests.

The final comparison used the original capture binary built from `b7170be` and a build on `d31df6a` with this change. Each mode ran six alternating pairs, with the original input sizes, parallelism, checks and ten-second deadlines. The selected build uses fixed arrays in place of growing the private header copies.

| Measurement | Original | Selected |
| --- | ---: | ---: |
| Ordinary elapsed per clock case ms | 70.00 | 70.00 |
| Ordinary clocks CPU ms | 299.50 | 296.00 |
| Legacy ms | 35.96 | 30.11 |
| Enhanced ms | 36.34 | 30.25 |
| Block rollover ms | 21.92 | 21.49 |
| Ordinary benchmark CPU ms | 301.50 | 270.50 |
| Race elapsed per clock case ms | 765.00 | 780.00 |
| Race clocks CPU ms | 2952.00 | 2887.00 |
| Legacy race ms | 542.59 | 473.69 |
| Enhanced race ms | 549.54 | 488.00 |
| Block rollover race ms | 232.67 | 230.21 |
| Race benchmark CPU ms | 3033.00 | 2751.50 |

All three indexing benchmarks used less median elapsed time in both modes. Race-instrumented legacy indexing fell from 542.59 to 473.69 ms and enhanced indexing from 549.54 to 488.00 ms. Total CPU time for the four clock cases improved slightly, but the elapsed median for those cases was unchanged in the ordinary build and 15 ms slower in the race build. Only a complete concurrent suite can establish whether the deadline holds under load.

| Coverage | Result |
| --- | --- |
| Unit | Passed ownership, exact matches, empty, 12, 63, 64, 65 and 8,192-byte headers, empty reads and exhaustion. |
| Integration, positive | Passed full capture package under race detection. Mixed versions and both byte orders reopened every packet across five sections with nine interfaces each. A selected export reopened with the expected frames. |
| Negative | Passed same-size edits, changed offsets, clock and version errors, invalid lengths, rejected interfaces and stale file checks. |
| Stress | Passed ten focused 32-worker race runs, including a full interface table, rejected descriptions beyond the table and maximum simple packet boundaries. |
| Chaos | Passed all five delivery widths with a short following header and complete restoration. |
| Load | Passed ten sets of four 30,000-section clock cases and all six comparison pairs in each mode. Whole-repository verification remains separate. |
| Mutation | Six focused faults triggered their intended assertions under the 4 GiB guard. The comparison with the full remote base remains open. |

Each fuzz target ran for a minute under the 4 GiB limit without swap. PCAPNG passed 2,566 executions, the round trip passed 5,438 and large packets passed 234,331.

The strict guide build and uncached `make check` passed with 32 workers and 98.1% aggregate coverage. The live index and all four clock cases stayed inside their deadlines in this run. Against `5d6a015` the bounded gate caught all 419 explicit source faults in 501.624 s. The sync deadline, installer, release and workspace checks passed. Gremlins killed all 20 changed mutations. All 1,877 skipped sites were outside the diff. The ten consecutive repository race runs, remote-base comparison and native CI remain open.

All ten [32-worker race suites](../indexed-load/plan.md#ten-complete-race-runs-at-fca911a) passed at `fca911a`.

### Reserve PCAPNG records after the first complete packet

The 32-worker diagnostic on `9200b22` attributed 186 MiB directly to PCAPNG scanning in the capture tests, separate from the decoder's own interface table. The current initial estimate includes every section and interface description and the entire first packet. A large capture can contain no frames or only one. Keep the first allocation bounded by the existing block limit. Count the known frame once and estimate only the unread suffix.

- [x] Reproduce reservation for a metadata-only file, a single large frame and a large first frame followed by a small section.
- [x] Account for a file that grew since inspection without allowing a negative allocation. Keep the final identity and size checks.
- [x] Compare ordinary and race allocations and timing for sparse, dense and mixed files. Verify the first frame, final frame, offsets, exact body and read-only reopening.
- [x] Run the concurrent, fuzz and integration checks and six focused mutations.
- [x] Finish the bounded gate against `fca911a`.
- [ ] Verify the full remote base and native CI.

| Coverage | Scenario |
| --- | --- |
| Unit | Estimate one confirmed record, a short or empty tail, the exact expansion threshold and the first-block cap. |
| Integration | Open real read-only captures in both byte orders, across sections and after leading metadata. |
| Positive | Check offsets and frame data for simple, legacy and enhanced packets. |
| Negative | Keep all original corruption and size checks, including a truncated block after a complete packet. |
| Stress | Reopen captures up to 16 MiB per frame and cross the index block boundary. |
| Chaos | Replace or truncate the input and restore a clean file before reopening. |
| Load | Compare repeated section scans and both sides of the large packet boundary. |
| Mutation | Detect counting consumed metadata, a missing current packet or an uncapped reservation. |

At `fca911a` the header-only case reserved 68 entries for zero packets. With 128 leading section headers and their interface descriptions, one 262,145-byte packet reserved 2,116 entries. Two packets reserved 2,117. Both byte orders reproduced all three results. When a packet grew after inspection the decoder rejected the changed file but still reserved eight entries for one frame.

Wait for the first complete packet before allocating the first record block. Reserve one known entry and estimate only the bytes after that block. Treat a negative remainder as zero while preserving the final file identity, size and timestamp checks. All the above cases now reserve exactly the record count. A changed file still returns the original error.

Six paired comparisons per mode alternated the original reader and the delayed allocation in a 4 GiB scope without swap. Each benchmark performed three opens per trial. The table reports medians. Memory is allocated per ordinary open. The last two columns measure elapsed time under the race detector.

| File | Before, KiB | After, KiB | Before, ms | After, ms | Race before, ms | Race after, ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 KiB enhanced | 17.5 | 15.6 | 0.045 | 0.049 | 0.145 | 0.120 |
| 256 KiB enhanced | 1077.2 | 533.4 | 0.336 | 0.282 | 3.649 | 2.191 |
| 256 KiB plus one, legacy | 821.2 | 277.4 | 0.295 | 0.324 | 1.735 | 1.722 |
| 16 MiB simple | 25114.2 | 16408.8 | 17.822 | 16.126 | 109.550 | 86.465 |
| 16 MiB enhanced | 25112.6 | 16409.6 | 17.713 | 17.712 | 103.785 | 86.071 |
| 32,000 big-endian sections | 14716.5 | 14716.5 | 35.934 | 30.755 | 467.973 | 462.500 |
| 32,000 little-endian sections | 14716.5 | 14716.5 | 38.594 | 32.272 | 475.057 | 473.978 |

Each 16 MiB case saved about 8.5 MiB. The 1 KiB and just-over-cutoff cases used less memory with slightly higher elapsed times in ordinary builds. Both dense inputs retained the same memory usage to the nearest 0.1 KiB.

| Coverage | Result |
| --- | --- |
| Unit | Passed on both sides of the 128-byte estimate and block expansion threshold, at maximum file length and past the inspected size. |
| Integration | Passed real PCAPNG reads, the read-only terminal suite, offline selection and executable summary checks on Linux. |
| Positive | Passed byte-for-byte comparisons of simple, legacy and enhanced frames and section offsets in both byte orders. |
| Negative | Passed missing or partial data, invalid tail, changed header and changed payload cases. |
| Stress | Passed ten focused 32-worker race runs including full and overflowing interface tables, maximum simple-frame length checks and 32,770-frame rollover. |
| Chaos | Passed growth between inspection and decoding, restored content and recovery after damaged blocks. |
| Load | Passed all 24 benchmark groups and their associated real-file checks. |
| Mutation | All six targeted faults were caught under the 4 GiB limit. The original checks missed a change to the first payload byte and a reset after the first full index block. The new cases compare the complete frames and check both sides of a mixed timed and untimed section boundary. |

The one-minute fuzz targets passed 1,077 PCAPNG inputs, 3,554 round trips and 253,727 large packet cases. The dedicated rollover test read both the last complete block and the trailing legacy and simple packets in both byte orders.

The guide and uncached 32-worker `make check` passed with 98.1% aggregate statement coverage. The fuzz targets exercised 1,077 PCAPNG cases, 3,554 round trips and 253,727 large packets. The full source driver reached its 600-second deadline with 146 queued probes and two running. The [quality audit](../quality-audit/plan.md) tracks cleanup and verification. Full mutation coverage remains incomplete.

After the driver cleanup fix, the Linux comparison from `fca911a` passed. All four generated mutations in the new allocation logic were killed. Every skipped line was outside the diff. The 444 hand-written Linux probes also passed, including the six sparse and rollover faults.

### Concurrent clock regression check

- [x] Reproduce slow dense filtering and flow selection with all four three-million-frame formats running together under the Linux race detector.
- [ ] Measure how much work can be shared across matching views while preserving filtered order, timestamps, byte counts and pending exports. Recheck this stress case and the standard separate 4 GiB workloads.

The fixture test run first exceeded the 100 ms p95 budget in all four formats. The same failure occurred on unmodified `60f88b5` with 32 workers. The worst combined-filter p95 was 153.52 ms and flow selection reached 181.92 ms. The CPU profile attributed 33.76 seconds to offset scans, including 15.69 seconds adding individual matches. This additional concurrent check used a 28 GiB no-swap limit. It does not establish performance in the individual 4 GiB tests.
