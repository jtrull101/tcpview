# Inspect a capture

Open one regular, uncompressed PCAP or PCAPNG file per invocation. Repeated `-read` flags and extra paths cause a usage error. Use separate invocations to inspect multiple files. tcpview indexes packet metadata and byte offsets in memory. It reads original frame bytes on demand. Leave the input unchanged until you quit.

```fish
tcpview -read trace.pcapng
```

Use a 64-bit build for offline captures. The release targets are Linux and macOS on amd64 and arm64, and Windows on amd64. The original wire length can reach 4,294,967,295 bytes even when the captured prefix is short. A 32-bit build cannot represent that full range and can reject valid packets.

File mode bypasses live interfaces, remote connections, configuration and automatic archives. tcpview accepts up to 16 MiB of captured data per frame, including alignment padding. PCAPNG blocks normally have the same limit. To reopen a maximum-size export, a Simple Packet Block can include 16 additional bytes of framing. An Enhanced Packet Block without options can include 32. If a classic PCAP timestamp fraction reaches a full second, tcpview reports the record number and stops before showing a partial capture. Memory use grows with the frame count.

tcpview opens the source read-only and checks the file identity, size and modification time before indexing and again at the end. If a check fails, reopen the capture after the writer has finished.

On Linux, tcpview requests [`O_NOATIME`](https://man7.org/linux/man-pages/man2/open.2.html) to preserve the last access time. If the caller lacks permission, for example when reading another user's file, tcpview falls back to an ordinary read-only open. In that case and on other platforms the filesystem may update the access time. If you need to preserve all file metadata, use a read-only mount.

For classic PCAP, tcpview checks the [link-type field](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcap-09#section-4) even when the file contains no packets. A set Reserved3 or R bit stops indexing. The frame check sequence (FCS) length and presence flag are allowed. Packet bytes include any captured FCS. The browser does not verify the FCS. For compatibility with older writers, tcpview ignores the historical timezone and accuracy fields and treats a zero snapshot length as unspecified. With that setting, the reader uses each packet’s captured length up to the 16 MiB limit and preserves zero in the exported interface.

If a PCAPNG file ends partway through a block, tcpview reports the record number and exits before opening the browser or printing a summary. If another tool is still writing the capture, wait for it to finish and reopen the file.

An untimed [Simple Packet Block](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.4) must contain the original packet up to the first interface's snapshot limit. A zero limit means the full packet. A finite limit allows a short prefix of a packet whose original length exceeds 16 MiB. The summary and export preserve that original length. tcpview rejects a shorter body than the declared lengths require, even if the block lengths agree. It excludes alignment padding when displaying or exporting the packet.

Each [Section Header Block](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.1) can describe its hardware, operating system and writing application once each. A later section can provide its own values.

The reader accepts PCAPNG 1.0 and older files marked 1.2 in either byte order, including a mix of both versions in one file. Other versions stop indexing. Detail and export checks compare the original section header with the file. Exports always use version 1.0.

tcpview checks the byte count, alignment and options in each [Decryption Secrets Block](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.7). It skips the contents without interpreting them. Exports omit these blocks. A malformed block stops browsing and summary output.

PCAPNG [custom blocks](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-06.html#section-4.8) and [custom options](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-06.html#section-3.5.1) can repeat. Each must contain a four-byte Private Enterprise Number. Padding does not count toward that length. tcpview skips the vendor data and omits it from packet exports.

For [Name Resolution Blocks](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.5), tcpview checks the record boundaries, required end record, address and name fields, and DNS server address lengths. Each block can list the DNS server name, IPv4 address and IPv6 address once each. Address-to-name records can repeat. A malformed block stops browsing and summary output even after valid packets. The browser continues to show numeric addresses and does not retain the name mappings.

For [Enhanced Packet Blocks](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.3), tcpview checks the four-byte flags and queue fields and the eight-byte drop count and packet ID. Each of these four fields may appear once per packet. A packet may list several candidate processes and threads. Each pair must occupy eight bytes. tcpview validates those pairs without including them in reports. Hash and verdict options may repeat and must include a type byte. The reader does not verify the hash value or interpret the verdict. A length error stops indexing before any summary appears.

An older [Packet Block](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#appendix-A) can contain one four-byte flags field and any number of hashes. Each hash needs a type byte. tcpview leaves options specific to Enhanced Packet Blocks uninterpreted in this older format.

When a PCAPNG file contains interface statistics, tcpview checks that each option fits inside its block and that the standard timestamps and counters occupy eight bytes each. Each standard timestamp or counter may appear once per statistics block. Later blocks can report updated values. Malformed statistics stop indexing even if earlier packets are readable.

tcpview checks [PCAPNG interface options](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.2) before displaying packets. An interface can list several IPv4 or IPv6 addresses. Its name, hardware address and speed fields can each appear only once. The reader checks fixed field sizes and requires a type byte for capture filters. Comments and unknown extensions can repeat. A malformed interface at the end of a capture stops indexing the entire file.

A [PCAPNG string option](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-3.5) ends at its first zero byte. For interface names, the browser, `iface=` filter, summary and export use only the text before that byte. If the visible name is empty or contains [invalid UTF-8](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-06.html#section-3.6.3), tcpview uses `interface-0` for the first interface, `interface-1` for the next and so on. The integrity check still covers the entire interface header. A change after the zero byte can therefore stop detail or export. An interface name supplied directly to the export writer must be valid UTF-8 with no zero bytes.

A PCAPNG section can contain many interfaces. The decoder keeps up to 16 MiB of interface descriptions per section, counting 256 bytes plus retained strings per interface. Once one does not fit, later interfaces in that section are unavailable too. tcpview still checks their structure. A packet that refers to an unavailable interface stops indexing. The next section has its own budget.

Each PCAPNG interface can declare one timestamp resolution and one timestamp offset. If either option appears twice on the same interface, tcpview rejects the capture, even when the values match. Different interfaces can use different clocks.

The browser converts packet clocks to whole seconds and nanoseconds. It drops any smaller fraction. The [PCAPNG offset](https://www.ietf.org/archive/id/draft-ietf-opsawg-pcapng-06.html#section-4.2) is signed and applies to the whole seconds. A timestamp that would overflow or reverse the time order in [Go](https://pkg.go.dev/time#Unix) stops indexing.

When you inspect or export a frame, tcpview checks its source headers and the complete packet record. For PCAPNG this includes padding, packet options and the trailing block length. The reader checks large packet options in 8 KiB chunks so keeping a frame open does not retain its entire option list. If the record changed after indexing, reopen the capture before continuing. A failed export leaves no partial output.

## Find a conversation

1. Press `/`, enter `proto=tcp`, then press Enter. The filter applies to the whole capture.
2. Select a packet with the arrow keys. Page Up and Page Down move 256 matches. Home and End jump to the first and last match.
3. Press `f` to follow the TCP or UDP endpoint pair on the same capture interface. PCAPNG interface names can repeat. Each interface description defines a separate group, including after export and reopen. Directional counts use the selected packet as the forward direction. Reused address and port pairs share one group.
4. Press `d` for the selection dashboard. Press any key to return, then Enter to inspect a frame.
5. Press `f` again to restore the earlier row. Applying a new filter also leaves the flow.

Filters remain active inside a flow. For example, `dport=443` can hide replies. Use a protocol-only filter to include both directions. Left and right seek ten seconds through matching frames in file order. They skip rows marked `untimed`. From an untimed row they move to the nearest timed match in the requested direction. If none exists, the cursor stays in place. Up and down still reach every row.

Press Enter to read the selected packet. While **Loading packet** is visible, press Esc, Enter or `q` to cancel, or Ctrl+C to quit. Moving away also cancels the selection. If the disk is still busy, tcpview waits for the current read to finish before opening your most recent selection. A canceled read cannot replace the current view or report an error for a different packet.

In packet detail, scroll with ↑/↓ or Page Up/Down. Home and End jump to the first and last lines. Hex offsets start at the beginning of the original frame. Press Esc, Enter or `q` to return.

### Export a selection

Press `e` to export **all matches at that moment** to a new PCAPNG in the current directory. Export reads the original frames and may include sensitive payloads. Choose a writable working directory before starting tcpview. The input directory can stay read-only.

You can keep browsing and change filters or flows during the write. These changes leave the active export unchanged. If you press `e` while an export is running, tcpview reports that it skipped the new request. Press `e` after completion to export the new selection. Check the table for the filename or an error. If the export fails while you inspect a packet, its error remains in the table until you start another export. A failed packet read can appear alongside it. Pressing `q` in the table or Ctrl+C during export waits for the write and cleanup before exiting. An export failure during exit gives a nonzero exit status.

tcpview flushes the PCAPNG stream and syncs the temporary file before publishing it under the final name. A failed sync stops publication and triggers cleanup. When the filesystem cannot perform an exclusive rename, tcpview tries an exclusive hard link only if the staging and directory handles closed cleanly. Existing files keep their names and contents. The application does not sync the directory entry after publication, so a sudden power loss can still affect the final name.

Untimed Simple Packet Blocks stay untimed. An explicit timestamp of `0001-01-01T00:00:00Z` remains a real timestamp in navigation, reports and exports. The exported capture preserves original wire lengths and the count of missing timestamps. Export stops before publication if a length exceeds its 32-bit field or the captured bytes exceed the interface’s nonzero snapshot limit. Interface names must fit the PCAPNG option limit of 65,535 bytes. Longer names stop export without publishing a file.

The exporter records the local OS in the section header. It omits the [interface OS](https://datatracker.ietf.org/doc/html/draft-ietf-opsawg-pcapng-06#section-4.2) because tcpview does not know which operating system owned an imported or remote interface. If the new interface table exceeds the reader’s limit, export stops before publication. Select fewer interfaces or a shorter time range.

PCAPNG export keeps packet times to nanosecond precision. It uses a separate clock for each source interface, so two packets on the same interface can stay together even when their timestamps straddle 1970. If the selected times on one interface span about 272 years or more, the export may need multiple interface descriptions. Following a flow after reopening the file then shows only the packets in the selected description.

## JSON reports

```fish
tcpview -read trace.pcapng -summary -filter 'proto=tcp dport=443'
```

A report combines all matching frames across the input file’s interfaces. Frames observed on two interfaces count twice. The report groups traffic by protocol and provides no process IDs or application names. Use a separate invocation for each capture file.

Standard output contains one JSON object. `total` and `protocols` report counts, original wire bytes, captured bytes and truncated frames. `first` and `last` give UTC time bounds when available. `missing_timestamps` counts untimed frames. An empty selection returns zero totals and an empty protocol object.

The dashboard and JSON `diagnostics` count observed TCP flags and decoded UDP DNS messages. SYN excludes SYN-ACK. DNS TC counts messages carrying the truncation flag independently of capture truncation. Missing replies can result from partial input or filtering. The counters cannot establish connection success or DNS timeouts.

| Exit | Meaning |
| --- | --- |
| 0 | Report written, including an empty selection |
| 1 | Input read, report output or diagnostic write failed |
| 2 | Invalid arguments or filter |

Errors go to standard error. Check the exit status before using the report. A failed write can leave partial JSON on standard output. Reports omit payloads, endpoint addresses, DNS names and input paths.
