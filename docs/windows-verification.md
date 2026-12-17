# Native Windows verification

This document records bounded native Windows amd64 verification across path handling, cancellation recovery, Job List feasibility, the W1 launcher, W2 product integration and NARU-073 tool artifacts.

## Evidence summary

| Milestone | Date | Verified source and run | Environment | Key boundary |
| --- | --- | --- | --- | --- |
| Path lifecycle | 2026-11-09 | `8f2aa7ef91de65895bd62d7f82a67608aa6f57a3`, [run 42572092303](https://github.com/Chaebin-Park/naru/actions/runs/42572092303) | `windows-2025` (`10.0.26100.33674`), Go `1.23.12`, Git `2.56.0.windows.4`, Bash `5.3.15(2)-release` | Bounded path/CLI lifecycle only, not full Windows acceptance |
| Cancellation, ownership and local push | 2026-11-09 | `14992add8a5fed0612b104515ce1298c47b6db92`, [run 42574881533](https://github.com/Chaebin-Park/naru/actions/runs/42574881533) | Same `windows-2025` Go `1.23.12` environment | Confirmed surviving descendants and manual recovery (`owner_lost`), with no keyboard Ctrl-C |
| Job List feasibility (test-only) | 2026-12-01 | `02cb89efdd5d254c463beafef5892b83fa2ba513`, [run 46575340270](https://github.com/Chaebin-Park/naru/actions/runs/46575340270) | Windows `10.0.26100.33828` amd64, Go `1.23.12` | `_test.go` experiment only with no inherited stdio |
| Unwired W1 launcher | 2026-12-01 | `7555785e7ab1c0cbcb1660c3edce325d8163c2ce`, [run 46604716520](https://github.com/Chaebin-Park/naru/actions/runs/46604716520) | Windows amd64, Go `1.23.12` | 95 leaves / 395 executions / 444 pairs passed, unwired from product callers |
| W2 product integration | 2026-12-07 | `834fddf6e83e70f2b30c9f041552eb32936cb8c4`, [run 47738963111](https://github.com/Chaebin-Park/naru/actions/runs/47738963111) | Windows amd64, Go `1.23.12` | 102 leaves / 182 executions / 220 pairs plus W1 passed, generated console events only (no keyboard Ctrl-C) |
| Explicit tool artifacts (NARU-073) | Tracked in workflow | Requires exact-source native `paths` run | Windows amd64, Go `1.23.12` + NARU-072 predecessor | Older Windows runs do not certify NARU-073 |

## Recorded environment

Initial path and lifecycle runs recorded this `windows-2025` runner image.

| Component | Recorded version |
| --- | --- |
| OS | Windows `10.0.26100.33674`, native amd64 |
| Go | `go1.23.12 windows/amd64`, `GOTOOLCHAIN=local` |
| Git | `2.56.0.windows.4` |
| Shell | Bash `5.3.15(2)-release` (`x86_64-pc-cygwin`), POSIX `sh` at `/usr/bin/sh` |

The [workflow](../.github/workflows/windows-verification.yml) logs actual tool versions on every run because runner images and bundled Git/Bash can change. Checks continue to require a POSIX shell and run under `sh -c`.

## Path acceptance matrix

On 2026-11-09, [GitHub Actions run 42572092303](https://github.com/Chaebin-Park/naru/actions/runs/42572092303) passed native `go vet` and `TestCLIPathLifecycle` at source `8f2aa7ef91de65895bd62d7f82a67608aa6f57a3`. The fixture builds the CLI from source, copies the executable into a test-owned directory and runs fresh CLI processes where both executable and project paths include spaces or Korean text. Every status check validates JSON output.

| Case | `space path` | `한글 경로` |
| --- | --- | --- |
| `version`, `init` | Exit 0 | Exit 0 |
| Missing receipt | Exit 1, missing, unsatisfied | Exit 1, missing, unsatisfied |
| Fresh `check` and status | Exit 0, pass, satisfied | Exit 0, pass, satisfied |
| Unrelated file edit | Remains pass | Remains pass |
| Declared Korean input edit | Exit 1, stale, unsatisfied | Exit 1, stale, unsatisfied |
| Recheck after that edit | Exit 0, pass, satisfied | Exit 0, pass, satisfied |
| Failing check command | Check and status exit 1, fail, unsatisfied | Check and status exit 1, fail, unsatisfied |
| Restore and recheck | Exit 0, pass, satisfied | Exit 0, pass, satisfied |

Every passing run asserts exactly two declared input files, including a filename containing Korean characters and a space, while excluding executable, config, evidence and unrelated files. Zero cases skip on Windows.

## Native cancellation and recovery evidence

On 2026-11-09, [run 42574881533](https://github.com/Chaebin-Park/naru/actions/runs/42574881533) passed the cancellation, ownership and actual local push fixtures at source `14992add8a5fed0612b104515ce1298c47b6db92` on the same Windows, Go, Git and Bash versions listed above, with zero skipped acceptance cases.

| Case | Direct observation | Authority and recovery |
| --- | --- | --- |
| Runner context cancellation | Child and grandchild both remained alive | Cancelled result, `owner_lost`, unsatisfied, restart blocked |
| Configured timeout | Child and grandchild both remained alive | Timeout result, `owner_lost`, unsatisfied, restart blocked |
| Concurrent same-check start | Original run ID stayed running | Duplicate refused, owner not overwritten |
| Inspected fixture cleanup | Both process handles signaled exit | Cleanup alone still did not authorize restart |
| Preserve current record and rerun | New check passed | Fresh CLI status satisfied |

These observations record confirmed descendant-cleanup limits rather than automatic tree termination. The fixture releases its own processes cooperatively and waits on native handles opened before cancellation instead of killing a PID from stale metadata. See [process handle waiting](https://learn.microsoft.com/en-us/windows/win32/api/synchapi/nf-synchapi-waitforsingleobject) and the [manual recovery procedure](execution-records.md#interrupted-owners-and-manual-recovery). Because cancellation ran through the runner API, this does not verify keyboard Ctrl-C delivery through Windows consoles.

The installed pre-push hook allowed the passing ref and rejected missing, `NOT VERIFIED`, stale and narrowed-mode attempts. Each attempt pushed to a distinct ref in a temporary local bare repository and asserted ref existence. The extended fixture also records push exit codes, compares accepted refs with `HEAD`, and covers failed-check and recovered pushes.

## Remaining boundaries

These fixtures do not establish the full Windows test suite, every pack, a published archive installer, global `PATH` installs, keyboard Ctrl-C delivery, arbitrary process trees or automatic descendant cleanup. Coverage is limited to same-check local locking and the local push/ref cases listed above, with no network/distributed locking or hostile-process isolation claims.

Reproduce the path lifecycle locally with Go, Git and POSIX `sh` on `PATH`.

```sh
go vet ./...
go test -count=1 -v ./internal/cli -run '^TestCLIPathLifecycle$'
```

## Cancellation and push acceptance procedure

`TestWindowsCancellationRecovery` is a Windows-only integration test for runner context cancellation and timeout. It launches test-owned child and grandchild processes, acquires native handles before cancelling, and observes those handles afterward. Surviving descendants are recorded as a platform boundary. The test requires unsatisfied status, duplicate rejection and blocked restart, then releases the fixtures, moves the affected current record out of `.naru/state/checks/` and requires a fresh passing run without ever treating a free lock as proof of process exit.

The workflow also executes `TestPrePushLocalRemote` under `NARU_TEST_LOCAL_PUSH=1`, installing the real hook and verifying push results against refs in a temporary local bare repository with no network remote. Native results are recorded above.

## Test-only creation-time Job List feasibility

On 2026-12-01, [run 46575340270](https://github.com/Chaebin-Park/naru/actions/runs/46575340270) passed all 10 mandatory named cases with zero skips at source `02cb89efdd5d254c463beafef5892b83fa2ba513` on Windows `10.0.26100.33828` amd64 with Go 1.23.12, repeating the controller-abort and setup-failure cases 10 times. That experiment lived strictly in `_test.go` files while product check and extractor execution kept the conservative behavior above.

| Native case | Observed acceptance |
| --- | --- |
| ABI | Native structure sizes and offsets matched amd64 definitions |
| Creation and termination | Exact job membership before resume, ordinary child/grandchild membership, every retained handle signaled, job active count hit zero, and unrelated process survived |
| Controller death (suspended and active tree) | Acknowledged process handles signaled within 10 seconds after controller exit `99`, with no cooperative release or harness kill during observation |
| Pre-ack abort | Controller terminated its owned job explicitly, waited for retained handles and closed resources |
| Compatible nesting | Exact membership in controlled outer and inner jobs before and after resume |
| Incompatible nesting | Two populated disjoint jobs failed spanning creation with `ERROR_ACCESS_DENIED` while existing seeds survived without cross-membership |
| Breakaway | Ordinary `CREATE_BREAKAWAY_FROM_JOB` was denied |
| Setup failures | Expected native rejection never hid cleanup failure, and failed publication reads stayed pending only until the original deadline |
| Handle churn | 32 post-warmup rounds stayed within a four-handle allowance |

Earlier runs exposed two fixture assumptions. At `9da051e`, resumed console processes produced four job members and an empty UI-restricted inner job allowed creation. At `0dcd580`, those two extra members were identified as System32 `conhost.exe`, the populated-job conflict verified cleanly, and a transient Windows sharing violation surfaced when reading an abort signal. The final fixture keeps observation-only handles for every enumerated member, rejects unexpected extra images, waits on every retained handle after termination, and treats sharing/lock violations as pending within handshake deadlines while failing immediately on other errors or malformed messages. This does not create an atomic process snapshot or verify executable authenticity.

References are [Job List assignment](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-updateprocthreadattribute) and [nested-job subset rules](https://learn.microsoft.com/en-us/windows/win32/procthread/nested-jobs). Because the direct launcher omitted inherited standard I/O, production integration required separate review of output pipes, handle inheritance, normal completion versus forced cleanup, and recovery certainty. This experiment does not verify console Ctrl-C, hostile-code isolation, other architectures or automatic product cleanup.

## Unwired production-shaped launcher acceptance

NARU-067 added a separate unwired Windows amd64 launcher while preserving the feasibility and public-context tests above. Only shared ABI definitions, native entry points and exact membership/accounting primitives moved out of the feasibility fixture, keeping its protocols test-only. Unlike the feasibility harness, this launcher wires standard I/O and drops the unconditional no-window flag.

The [W1 contract](windows-launcher.md) and [independent manifest](../scripts/windows-launcher-w1-manifest.json) specify 9 families, 95 mandatory leaves, four 10-run repetition batches and 32 warmed churn rounds. The workflow archives raw native events and rejects missing, duplicate, inconsistent, skipped or failed cases and nonzero exits. Product Windows behavior stayed conservative at this snapshot.

Implementation `7555785e7ab1c0cbcb1660c3edce325d8163c2ce` passed [Windows run 46604716520](https://github.com/Chaebin-Park/naru/actions/runs/46604716520) on Go 1.23.12 (`windows/amd64`). Independent counting verified all five batches, covering 95 ordinary leaves, 395 total leaf executions, 444 top-level/leaf run-pass pairs and zero skips or failures. After 32 fixed warmup rounds, 32 measured rounds held handles at 114 and goroutines at 2. See the [verified W1 snapshot](windows-launcher.md#verified-w1-snapshot--2026-12-01) for source identity, failed-run history and review limits. This proves the unwired launcher only, without establishing product activation or keyboard Ctrl-C.

## Windows product acceptance (W2)

NARU-069 connects both check and extractor callers to the owned launcher with acceptance separate from W1. The [public manifest](../scripts/windows-product-w2-manifest.json) pins 8 families and 102 leaves (81 runner, 7 record-validation and 14 CLI cases). Repeating 8 runner leaves 10 times requires 182 total leaf executions and 220 top-level/leaf run-pass pairs with zero skips, alongside the full W1 ordinary and repetition batches on the same source.

The [product validator](../scripts/windows_product_manifest.py) executes four batches (ordinary runner, receipt, CLI and repeated runner cases), checking clean source commit and tree before and after every batch, native Windows amd64 Go 1.23.12, exact names and event counts, nonzero exits and malformed or truncated output. It removes stale success summaries before starting and retains raw events and failure records. Synthetic Python validator tests do not replace native acceptance. Execution budgets derive from the manifest, and the workflow timeout is an outer failure bound rather than an expected runtime.

Tests cover real check and extractor callers, retained process handles, operation-level failures, finite observation barriers and unchanged five-second natural-drain and cleanup budgets, counting descendants even after they close output. Fresh CLI processes cover retry, preserved history, mutual exclusion, abandoned controllers, Stop and pre-push. Predecessor validation builds from pinned ancestor `ce08ea08e0ca0225820ad89c5402821cc45a2762`, archiving its source/tree, binary SHA-256 and build metadata and verifying its digest across the run. Reason-rejection cases first establish readable ordinary and legacy evidence, then verify invalid-reason rejection without legacy fallback and clean current retry without moving authority (policy rejection cannot substitute for this check).

CLI identity witnesses treat missing files and native sharing/lock violations as pending within their original deadline while failing immediately on permission errors or malformed JSON. A dedicated native regression holds an exclusive file handle, asserts deadline expiry, releases the handle after observing the sharing error, and requires a clean read without relaxing process-identity, cleanup or manifest rules.

Generated console cancellation uses the Windows API inside an isolated test console on the runner, leaving the desktop untouched without proving physical keyboard Ctrl-C. Cross-vet, host tests and W1 runs cannot close W2 alone because [NARU-069](tasks/NARU-069.json) requires exact-source native runs, independent event counting, predecessor and new-binary evidence and the full task gate. Completion records and source-linked CI artifacts determine accepted implementations, and published v0.3.0 support stays unchanged.

Run W2 acceptance only with the approved native toolchain on a clean committed checkout.

```powershell
$env:GOTOOLCHAIN = 'local'
python -B -m unittest discover -s scripts -p test_windows_product_manifest.py
python -B scripts/windows_product_manifest.py run --output-dir "$env:TEMP/windows-product-w2"
```

## Verified W2 snapshot — 2026-12-07

Accepted implementation `834fddf6e83e70f2b30c9f041552eb32936cb8c4` (tree `05eb99524f678ba8625d7d3d7a6cf9a0cce86f0c`) passed both product and retained-launcher jobs in [Windows run 47738963111](https://github.com/Chaebin-Park/naru/actions/runs/47738963111) on native Windows amd64 Go 1.23.12. That exact source also passed [Linux verification](https://github.com/Chaebin-Park/naru/actions/runs/47738962984), [Web CI](https://github.com/Chaebin-Park/naru/actions/runs/47738963065) and the full local task gate. [NARU-069](tasks/NARU-069.json) records the accepted implementation separately from its completion metadata.

| Product batch | Leaf executions | Test run/pass pairs |
| --- | ---: | ---: |
| Runner | 81 | 86 |
| Record validation | 7 | 8 |
| Fresh CLI | 14 | 16 |
| Eight runner cases, ten repetitions each | 80 | 110 |
| Total | 182 | 220 |

Independent counting of retained raw events confirmed every pinned name and invocation with zero missing cases, skips or failures, and same-source W1 batches passed all 395 leaf executions and 444 run-pass pairs. Source and toolchain metadata, expanded obligations, predecessor build identity and raw events are archived in `windows-product-w2-834fddf...` and `windows-launcher-w1-834fddf...`, covering actual predecessor-binary rejection, fresh retry and generated console delivery.

Prior attempts documented one subtle fixture issue. At `7b5e4a5`, runner and record batches passed while three CLI identity reads hit native sharing violations. At `ad151cb`, the new exclusive-file preflight failed twice because the read unexpectedly succeeded, which remains unexplained. The accepted snapshot added raw read and handle diagnostics and ran both sharing regressions on one worker under PowerShell, where raw events confirmed the sharing error, deadline rejection, release/retry, permission failure and malformed-data checks without relaxing any assertion or cleanup budget. This certifies the recorded snapshot without claiming to explain every earlier failure.

All five-second cleanup contracts and boundaries above still hold. This run does not establish physical keyboard Ctrl-C, the full Windows test suite, broader platform support or a new release, and v0.3.0 keeps its published scope.

## Explicit tool artifact acceptance (NARU-073)

The native Go 1.23.12 `paths` job fetches full history and builds the completed NARU-072 predecessor binary once before any tool-artifact CLI tests, validating its source/tree, clean build, native target, embedded Go version and SHA-256 before reuse. The [tool manifest](../scripts/tool-files-manifest.json) counts mandatory run-pass pairs with zero skips while recording unsupported filesystem probes as `UNAVAILABLE` diagnostics rather than passing coverage.

Mandatory Windows cases cover real symlinks, junction ancestors, root and case aliases, exclusive sharing denial, Unicode and space paths, default mode, `winsymlink=0` and raw reparse attributes. Old and new binaries separately verify parser rejection, unsupported policy with valid legacy bait, recognized-policy mismatch and prior-mode compatibility. Windows terminal guards stay separate from baseline and policy API freshness because a missing terminal cannot verify approval reinspection.

The `paths` job retains W1 and symlink acceptance within a 318-minute outer failure bound (19050s rounded up, comprising W1 14850s, existing reserve 900s, symlink batches 1050s, tool predecessor preparation 900s with a 600s build ceiling, required tools 900s with a 12m Go batch limit, tool capabilities 150s with a 2m Go batch limit, and validation/artifacts 300s). The separate W2 product job keeps its 342-minute outer bound and predecessor pin. These are failure ceilings rather than runtime estimates. Exact-source native runs are required before closing NARU-073 because historical Windows runs above do not prove it.

## Windows recovery checks for v0.4.1

For both checks and extractors, the isolated console test requires a passing fresh CLI run after the controller verifies cancellation, descendant exit and survival of the unrelated process, matching the timeout checks. A separate fixture plants `owner_lost` after a completed run, verifies the manual-recovery message and byte-for-byte record preservation on a refused retry, then moves the record out of current state, retries and rechecks the preserved bytes. Follow the [manual procedure](execution-records.md#interrupted-owners-and-manual-recovery) only after confirming independently that no owner or descendant process remains. Generated console events still do not cover physical keyboard Ctrl-C.
