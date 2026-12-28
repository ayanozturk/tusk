# Unset-cast coverage slice: paired performance check

Baseline: `fdfeb4619bb58573e1985bbadc93acbaa6900098`. Candidate: the rule-ledger
draft with the switch-subtree unset-cast prefilter. Go 1.27.5, Linux AMD64,
shared AMD EPYC host, default GC, identical corpus and worker counts.

## Correctness

The exact PHPStan 2.4.1 positive fixture reports 9 casts (including 4 in
switch contexts); baseline Tusk reports 5, candidate 9 at identical lines.
The clean control is silent. All levels 0–10 have positive and clean proof.
A separately recorded after-return false-positive means the class remains
partial, not complete. Composer (532 files, zero parse errors) and Symfony
(10,026 analysed files, one unchanged parse-error fixture) retain complete
production issue sets on both builds.

## Timing

Six interleaved 250 ms microbenchmark pairs at GOMAXPROCS=2, medians:

| Workload | Baseline ns/op | Candidate ns/op | Baseline B/op | Candidate B/op | Allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| 100 clean switch statements | 859 | 4,497 | 32 | 32 | 1 |
| Existing full shared-CST diagnostic benchmark | 406,014 | 455,520 | 143,941 | 143,932 | 763 |

The baseline incorrectly skips all switch subtrees. This microbenchmark
quantifies the cost of the new coverage, not a throughput improvement.
The first correct version used a slower source prefilter. Six paired
comparisons between the two correct implementations reduced the clean-switch
median from 19,695 to 4,287 ns/op, with the same 32 B/op and one allocation;
every refined run was faster. The final implementation uses a byte-search
prefilter, not an extra parse or token-copy allocation.

Full benchmark CV was 19.4% baseline and 29.9% candidate; no stable end-to-end
speed conclusion is warranted.

Five interleaved process-cold Composer runs, GOMAXPROCS=3, three analysis
workers, pinned source revision `c311f1fc455dc3f871a36186787c76c92b76dad6`.
Each run matched the exact baseline issue set. Peak RSS is per-process KiB
from OS wait accounting.

| Pair | Baseline seconds | Candidate seconds | Baseline RSS | Candidate RSS |
| ---: | ---: | ---: | ---: | ---: |
| 1 | 1.436791 | 1.584946 | 75,872 | 75,636 |
| 2 | 1.707897 | 1.423861 | 73,696 | 76,976 |
| 3 | 1.397330 | 1.559969 | 74,072 | 77,404 |
| 4 | 1.451443 | 1.509757 | 76,964 | 81,724 |
| 5 | 1.628623 | 1.582028 | 74,796 | 75,584 |
| Median | 1.451443 | 1.559969 | 74,796 | 76,976 |

The candidate's wall-time median is about 7.5% higher, peak RSS median about
2.9% higher. Wall-time CV is 8.9% baseline / 4.4% candidate, and timing direction
is mixed (two candidate runs faster, three slower). Do not call this a
performance gain or established regression magnitude. Retain draft status
pending performance review and stable-run confirmation; the observed
prefilter improvement only compares two implementations of the same new work.

Reproduce microbenchmarks with
`go test ./analyse -run '^$' -bench 'Benchmark(PHPStanCleanSwitchTraversal|EnsureSharedFileDiagnosticsFromCST)$' -benchmem`
on both worktrees, copying the benchmark-only clean-switch test into the
baseline worktree and alternating process order. For the production check,
run `cmd/analysis-corpus-snapshot` on the exact pinned Composer corpus and
compare each full issue snapshot before interpreting timings.
