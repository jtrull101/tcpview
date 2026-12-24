#!/bin/sh
# Require each native executable case even if its parent test passes.
set -eu
expected='TestSummaryCLI
TestSummaryCLI/all
TestSummaryCLI/empty
TestSummaryCLI/outbound
TestSummaryCLI/partial
TestSummaryExecutable
TestSummaryExecutable/big_endian
TestSummaryExecutable/classic_outbound
TestSummaryExecutable/empty_selection
TestSummaryExecutable/explicit_archive_ignored
TestSummaryExecutable/explicit_archive_invalid_input
TestSummaryExecutable/invalid_filter
TestSummaryExecutable/little_endian
TestSummaryExecutable/malformed_capture
TestSummaryExecutable/next_generation
TestSummaryExecutable/truncated_big_endian
TestSummaryExecutable/truncated_little_endian
TestSummaryFailure
TestSummaryFilterSelection
TestSummaryFilterSelection/combined
TestSummaryFilterSelection/discarded_invalid_term
TestSummaryFilterSelection/discarded_port
TestSummaryFilterSelection/empty_first
TestSummaryFilterSelection/empty_last
TestSummaryFilterSelection/explicit_empty
TestSummaryFilterSelection/omitted
TestSummaryInvalid
TestSummaryInvalid/directory
TestSummaryInvalid/extra_path
TestSummaryInvalid/filter_alone
TestSummaryInvalid/interactive_filter
TestSummaryInvalid/invalid_filter
TestSummaryInvalid/missing_read
TestSummaryInvalid/remote
TestSummaryLoad
TestSummaryTrailingMetadata
TestSummaryTrailingMetadata/duplicate_big
TestSummaryTrailingMetadata/duplicate_little
TestSummaryTrailingMetadata/names_big
TestSummaryTrailingMetadata/names_little
TestSummaryTrailingMetadata/packet_big
TestSummaryTrailingMetadata/packet_little
TestSummaryTruncation
TestSummaryTruncation/be
TestSummaryTruncation/le'
case $# in
    0) ;;
    1) set -- -args "-summary-executable=${1:?missing staged binary}" ;;
    *) echo "Expected at most one staged binary" >&2; exit 2 ;;
esac
exec sh scripts/require-pass.sh "$expected" go test -v -count=1 -run '^TestSummary' . "$@"
