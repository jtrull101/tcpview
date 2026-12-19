# Offline selection dashboard

Summarize all matching indexed frames when the user presses d. Preserve the selection and active flow. Use metadata only and keep the output bounded by protocol count.

- [x] Verify protocol totals, captured and original sizes, missing timestamps and clock jumps.
- [x] Check filtered and flow scopes, empty selections, return navigation and file interruption.
- [x] Measure repeated large inputs, run mutation and standard checks.

Unit and positive cases check exact counts. Negative cases cover zero timestamps and empty selections. Integration uses real capture files. Stress and load exercise repeated multi-page summaries. Chaos modifies the file after indexing and checks recovery. Mutation covers all changed production code.

The independent UDP fixture yields 12,000 frames and 924,000 wire bytes, split between 8,000 frames on port 47808 and 4,000 on port 51000. The stress case includes 100 dashboard openings within ten seconds, preserving the cursor. A partial PCAP record verifies 64 captured bytes against a 1,500-byte original. The stale-file scenario checks the dashboard remains available from indexed metadata while detailed reads fail and recover. Gremlins killed 17 of 17 changed-code mutants against d7e9626.
