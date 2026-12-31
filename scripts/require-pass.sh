#!/bin/sh
# Require the specified space-separated Go test names, including nested subtests.
set -eu
expected=$1
shift
result=0
output=$("$@") || result=$?
printf '%s\n' "$output"
# An unmatched -run pattern or a skipped subtest can still produce a zero exit.
printf '%s\n' "$output" | awk -v names="$expected" '
    BEGIN {
        count = split(names, tests, " ")
        if (!count) exit 2
    }
    $1 == "---" && $2 == "PASS:" && $4 ~ /^\(/ { passed[$3] = 1 }
    END {
        for (i = 1; i <= count; i++) {
            if (!(tests[i] in passed)) {
                print "Missing pass for " tests[i]
                failed = 1
            }
        }
        if (failed) exit 1
    }
' >&2 || exit 1
exit "$result"
