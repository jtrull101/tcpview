# Full HDD acceptance command

Run the existing six-million-frame check and both thirty-million-frame checks from one Linux checkout. Require verified rotational storage. Keep private loopback, independent replay, memory and latency limits and the full 400 competing syncs. Each workload has exclusive use of the benchmark directory during its trial.

- [x] Reproduce the missing combined command and prove that an inherited comparison flag can prevent a mandatory rotational check.
- [x] Run the workloads in order even with parallel Make jobs. Stop on the first missing pass or failed command.
- [x] Verify the real HDD workload and document results and prerequisites.
- [x] Run diagnostics, strict docs, repository checks and mutations for the changed Makefile.
- [ ] Pass the repository-wide mutation gate against the remote default branch.

The three child commands remain available for diagnosis and SSD comparisons. Never combine passing pieces of separate failed attempts into one result. No open design questions.

| Category | Scenario |
| --- | --- |
| Unit | Check the generated commands, workload names, order and rotational flag |
| Integration | Run recursive Make with the existing evidence checker and the real Linux host |
| Positive | Require every workload to pass exactly once |
| Negative | Reject a missing named result and keep comparison settings out of acceptance |
| Stress | Exercise parallel invocations with isolated traces and a high Make job count |
| Chaos | Fail each trial in turn, check that later ones never start and verify recovery |
| Load | Reopen every frame of the three rotational trials with the original rate and UI gates |
| Mutation | Drop a trial, change the medium or ignore a failing result |

The original targets accepted an externally supplied `HDD_MEDIA_FLAG` in place of each validated value, even when `REQUIRE_ROTATIONAL` was invalid. The combined target was absent. The new tests failed in both cases. The individual targets still accept explicit comparisons, while the new target passes `REQUIRE_ROTATIONAL=true` to each child. Only the validated setting can supply the internal argument.

Ten race-enabled repetitions passed with eight Make jobs. Injecting a failure after each pass line stopped the sequence at the failing workload. A subsequent clean sequence ran all three once in order. The existing named-result checks rejected each missing pass. Five explicit Makefile mutations failed the intended assertions.

One [full HDD run](../../docs/performance.md#full-archive-on-a-linux-hdd) at `40e3003` with the combined command passed on Linux. The WDC WD6003FZBX was rotational for all three trials. Peak pending counts were 56,746, 47,131 and 63,441. Replay matched all 66 million frames. All 1,754 live disk reads passed. The competing writer completed 369 syncs by the end of input verification and all 400 by 293.89 seconds. The slowest rate was 101,851 frames/s through final sync. Both terminal directions stayed below 49 ms at p95.

All eight categories passed for the command. Bounded mutation against `40e3003` ran the explicit fault tests. Gremlins found no changed production Go code. Strict documentation and `make check` passed at 97.7% aggregate coverage. Ten consecutive uncached suites passed all eight packages with 32 workers.

The wider mutation run against `cc189b0` killed 1,123 of 1,124 selected mutants before this Makefile change. The surviving array length mutation in PCAPNG option validation needs a decision. Keep the 100% gate.
