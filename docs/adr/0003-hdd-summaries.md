# Reconstruct exact summaries in HDD archives

## Context

The [binary rewind format](0001-opt-in-binary-archive.md) stores a summary alongside the fields used to render it. In the 30-million-frame UDP trial this duplicates about 2.46 GB of text. A shared rotational drive also has to serve history reads and competing writes.

## Decision

Extend version 1 with bit two (`0x04`) of the checksummed flags byte. Only the opt-in Linux HDD writer sets it. The writer compares the original summary with the exact bytes produced by the version 1 renderer. On a match it sets the bit and writes a zero-length summary field. The captured frame, timestamp and all remaining fields stay intact.

The renderer starts with the stored timestamp bytes. It appends a space, the protocol (or `OTHER`), a space, the source, ` > `, the destination, ` len=` and the signed decimal wire length. A missing address renders as `?` regardless of port. Other endpoints use Go's `netip.Addr` spelling, including a zone if present. A nonzero port follows a colon, without IPv6 brackets. Future display changes must preserve this decoding rule.

The timestamp, binary addresses including zones, and protocol may together occupy at most 128 bytes for this encoding. The bound limits work on unusually large fields. The writer keeps larger inputs, empty summaries and custom text in their original representation. Redaction runs first. Metadata-only records never set this bit.

Readers check the bit after validating the record checksum. A flagged record with a literal summary, a metadata-only flag or oversized inputs is corrupt even outside the requested time window. Readers report and skip it, then continue at the next known record boundary. Only matching packets need rendering.

## Consequences

The reader accepts literal and flagged records together on every platform. JSONL and ordinary binary writers retain their original formats. Older draft binary readers show an empty summary for a flagged record. Use an updated reader for full text, or omit `-archive-hdd` when writing for an older draft.

The comparison adds work at capture time. The storage saving depends on how many summaries match. Disk scheduling, service time and queue capacity still determine whether a particular drive can keep up.
