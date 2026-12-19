# Opt-in binary rewind segments

## Context

Full JSONL archives missed the 100,000 frames/s target in two of three local trials. Enlarging the memory queue still missed the drain deadline in one trial. Omitting raw frames removes historical inspection and export.

## Decision

Keep JSONL as the default. Allow explicit binary writes for local or remote capture. Both readers use the same session selection, retention checks and snapshot boundaries. Redaction happens before encoding. The queue and memory limits stay unchanged.

Version 1 uses a 16-byte header. Fields are a little-endian 32-bit body length, a little-endian CRC32C of the body, and the seven ASCII bytes TCPVIEW followed by byte 1. The body limit is 16 MiB. The checksum detects corruption and offers no protection against tampering.

The first six fields use unsigned varint byte lengths. They contain an RFC 3339 timestamp with fractional seconds as needed, source and destination addresses in Go netip binary form, interface, protocol and summary. Three little-endian unsigned 16-bit values store the source port, destination port and link type. A Go signed varint holds the original packet length. Bit zero of the following byte marks a known link type and bit one marks metadata-only history. All remaining bytes are the captured frame.

## Consequences

The reader keeps verified packets and reports corruption. It stops at a damaged header or incomplete body. A failed checksum or invalid body at a known boundary permits reading the next record. The UI blocks incomplete rewind exports.

Older versions ignore binary files, including during retention. Keep older writers in separate directories. Switching back to JSONL affects future writes only.
