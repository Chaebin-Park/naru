# Native Windows path verification

On 2026-11-09, [GitHub Actions run 42572092303](https://github.com/Chaebin-Park/naru/actions/runs/42572092303)
passed native vet and `TestCLIPathLifecycle` at source
`8f2aa7ef91de65895bd62d7f82a67608aa6f57a3`. This is bounded runtime evidence,
not full Windows platform acceptance.

## Recorded environment

- Runner: `windows-2025`, Windows `10.0.26100.33674`, native amd64.
- Go: `go1.23.12 windows/amd64`, `GOTOOLCHAIN=local`.
- Git: `2.56.0.windows.4`.
- Bash: `5.3.15(2)-release`, `x86_64-pc-cygwin`; POSIX `sh` at `/usr/bin/sh`.

The [workflow](../.github/workflows/windows-verification.yml) records actual
versions on every run; the runner image and bundled Git/Bash can change.
Checks continue to require a POSIX shell and use `sh -c`.

## Acceptance matrix

The fixture builds the source CLI, copies the executable into a test-owned
directory and invokes it through real processes. Both executable and project
paths contain the indicated text. Status results must be valid JSON.

| Case | `space path` | `한글 경로` |
| --- | --- | --- |
| `version`, `init` | Exit 0 | Exit 0 |
| Missing receipt | Exit 1, missing, unsatisfied | Exit 1, missing, unsatisfied |
| Fresh `check` and status | Exit 0, pass, satisfied | Exit 0, pass, satisfied |
| Unrelated file edit | Remains pass | Remains pass |
| Declared Korean input edit | Exit 1, stale, unsatisfied | Exit 1, stale, unsatisfied |
| Recheck after that edit | Exit 0, pass, satisfied | Exit 0, pass, satisfied |
| Failing check command | Check/status exit 1, fail, unsatisfied | Check/status exit 1, fail, unsatisfied |
| Restore and recheck | Exit 0, pass, satisfied | Exit 0, pass, satisfied |

Every pass also asserts exactly two declared input files, including a filename
with Korean text and a space. Executable/config/evidence and unrelated files
are excluded from that fixture's inputs. No test case is skipped on Windows.

## Native cancellation and recovery evidence

On 2026-11-09, [run 42574881533](https://github.com/Chaebin-Park/naru/actions/runs/42574881533)
passed the cancellation, ownership and actual local push fixtures at source
`14992add8a5fed0612b104515ce1298c47b6db92`, on the same Windows/Go/Git/Bash
versions listed above. No selected acceptance case was skipped.

| Case | Direct observation | Authority and recovery |
| --- | --- | --- |
| Runner context cancellation | Child and grandchild both remained alive | Cancelled result, `owner_lost`, unsatisfied; restart blocked |
| Configured timeout | Child and grandchild both remained alive | Timeout result, `owner_lost`, unsatisfied; restart blocked |
| Concurrent same-check start | Original run ID remained running | Duplicate refused; owner not overwritten |
| Inspected fixture cleanup | Both process handles signaled exit | Cleanup alone still did not authorize restart |
| Preserve current record and rerun | New check passed | Fresh CLI status satisfied |

These are confirmed descendant-cleanup limits, not automatic tree termination.
The fixture cooperatively releases its own processes and verifies exit through
handles acquired before cancellation. It never kills a PID recovered from stale
metadata. See [process handle waiting](https://learn.microsoft.com/en-us/windows/win32/api/synchapi/nf-synchapi-waitforsingleobject)
and the [manual recovery procedure](execution-records.md#interrupted-owners-and-manual-recovery).
Context cancellation is exercised through the runner API; this is not a test of
keyboard Ctrl-C delivery through Windows consoles.

The actual installed hook accepted the passing ref and rejected missing,
NOT VERIFIED, stale and narrowed-mode attempts. Each attempt targeted a distinct
ref in a temporary local bare repository, and ref existence was asserted.
The extended fixture also records exact push exit codes, matches successful refs
to HEAD, and covers failed-check and recovered attempts.

## Remaining boundaries

This does not verify the full Windows test suite, every pack, a published archive
installer, global PATH installation, keyboard Ctrl-C delivery, every process-tree
shape or automatic descendant cleanup. Only same-check local locking and the
listed local push/ref cases are covered; no network/distributed locking or
hostile-process isolation is claimed.

Reproduce with Go, Git and POSIX `sh` on PATH:

```sh
go vet ./...
go test -count=1 -v ./internal/cli -run '^TestCLIPathLifecycle$'
```

## Cancellation and push acceptance procedure

`TestWindowsCancellationRecovery` is a Windows-only integration fixture for
runner context cancellation and timeout. It starts test-owned child/grandchild
processes, opens native process handles before cancellation, then observes those
same handles. Surviving descendants are logged as a platform limit. The test
requires unsatisfied status, rejected concurrent execution and blocked restart,
then releases/cleans the fixtures, preserves the affected current record outside
the current-state directory and requires a fresh passing execution. It never
treats an available lock as proof of process termination.

The workflow also runs `TestPrePushLocalRemote` with the explicit
`NARU_TEST_LOCAL_PUSH=1` opt-in. It installs the actual hook and compares real
push outcomes with ref existence in a temporary local bare repository; no
network remote is used. Their native execution evidence is recorded above.

## Test-only creation-time Job List feasibility

On 2026-12-01, [run 46575340270](https://github.com/Chaebin-Park/naru/actions/runs/46575340270)
passed the ten mandatory named cases, with no skips, at source `02cb89efdd5d254c463beafef5892b83fa2ba513`
on Windows `10.0.26100.33828`, amd64, Go 1.23.12. The same job repeated
the controller-abort and setup-failure cases ten times. This is a native
experiment in `_test.go` files. Product check and extractor execution still
use the conservative Windows behavior described above.

| Native case | Observed acceptance |
| --- | --- |
| ABI | Native structure sizes and offsets matched amd64 definitions |
| Creation and termination | Exact job membership before resume; ordinary child/grandchild membership; every retained member signaled and job active count reached zero; unrelated process survived |
| Controller death, suspended and active tree | Acknowledged process handles signaled within ten seconds after controller exit code 99, without cooperative release or harness termination during observation |
| Pre-ack abort | Controller explicitly terminated its owned job, waited for retained handles and closed resources |
| Compatible nesting | Exact membership in the controlled outer/inner jobs before and after resume |
| Incompatible nesting | Two populated disjoint jobs were established; spanning both failed with ERROR_ACCESS_DENIED while the existing seeds survived without cross-membership |
| Breakaway | Ordinary CREATE_BREAKAWAY_FROM_JOB was denied |
| Setup failures | Expected native rejection could not hide cleanup failure; failed publication reads stayed pending only until the original deadline |
| Handle churn | 32 rounds after warmup stayed within a four-handle allowance |

The first run at `9da051e` failed two fixture assumptions: resumed console
processes produced four job members, and an empty UI-restricted inner job did
not reject creation. The next run at `0dcd580` identified the two additional
members as System32 `conhost.exe`, verified the populated-job conflict, and
exposed a transient Windows sharing violation while reading an abort signal.
The final fixture retains observation-only handles for all enumerated members,
rejects unexplained extra images, and waits for every retained handle after
termination. This is not an atomic process snapshot or executable authenticity
check. Sharing and lock violations remain pending under bounded handshake
deadlines; other errors and malformed messages still fail.

[Job List assignment](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-updateprocthreadattribute)
and [nested-job subset rules](https://learn.microsoft.com/en-us/windows/win32/procthread/nested-jobs)
explain the native contracts being tested. The direct launcher deliberately
has no inherited standard I/O. Production integration needs separate review
of output pipes, handle inheritance, normal completion versus forced cleanup,
and recovery certainty. This evidence does not establish console Ctrl-C,
hostile-code isolation, other architectures or automatic product cleanup.

## Unwired production-shaped launcher acceptance

NARU-067 adds a separate, unwired Windows amd64 launcher and preserves the
feasibility and public-context tests above. Only the shared ABI, native entry
points and exact membership/accounting primitives move out of the feasibility
fixture; its protocols remain test-only. The new launcher includes standard I/O
and does not inherit the feasibility fixture's unconditional no-window flag.

The [W1 contract](windows-launcher.md) and
[independent manifest](../scripts/windows-launcher-w1-manifest.json) specify nine
families, 95 mandatory leaves, four ten-run repetition batches and warmed
32-round churn. The workflow retains raw native events and rejects missing,
duplicate, inconsistent, skipped or failed cases and nonzero exits. Existing
Windows product behavior remained conservative at this preparatory snapshot.
Implementation `7555785e7ab1c0cbcb1660c3edce325d8163c2ce` subsequently passed
[Windows run 46604716520](https://github.com/Chaebin-Park/naru/actions/runs/46604716520)
on Go 1.23.12 windows/amd64. Independent counting confirmed all five batches:
95 ordinary leaves, 395 total leaf executions, 444 top-level/leaf run-pass pairs
and zero skips/failures. After 32 fixed warmup rounds, 32 measured rounds kept
handles at 114 and goroutines at two. See the [verified W1 snapshot](windows-launcher.md#verified-w1-snapshot--2026-12-01)
for source identity, failed-run history and review limits. This is acceptance
of the unwired launcher, not product activation or keyboard Ctrl-C evidence.

## Windows product acceptance (W2)

NARU-069 connects both product callers to the owned launcher. Its acceptance is
separate from the historical W1 result above. The
[public manifest](../scripts/windows-product-w2-manifest.json) freezes eight
families and 102 leaves: 81 runner, seven record-validation and 14 CLI cases.
Eight runner leaves repeat ten times, requiring 182 total leaf executions and
220 top-level/leaf run-pass pairs. No required case may skip. The existing W1
ordinary and repetition batches remain required on the same source.

The [product validator](../scripts/windows_product_manifest.py) runs four batches:
ordinary runner, receipt and CLI packages, then repeated runner cases. It checks
clean source commit/tree before and after each batch, actual Windows amd64
Go 1.23.12, exact names and per-invocation event counts, nonzero exits and malformed
or incomplete output. It removes stale success before a run and retains raw
events and failure details. Synthetic Python validator tests do not constitute
native acceptance. Finite execution budgets are derived from the manifest;
the workflow timeout is an outer failure bound, not an expected runtime.

Tests exercise actual check/extractor callers, retained process handles,
operation-level failures, finite observation barriers and unchanged five-second
natural-drain/cleanup budgets. Descendants that close output still count. Fresh
CLI processes cover retry, preserved history, exclusion, abandoned controllers,
Stop and pre-push. The predecessor is built from pinned ancestor
`ce08ea08e0ca0225820ad89c5402821cc45a2762`; its source/tree, binary digest and build
metadata are retained, and the binary digest is checked throughout the run.
Reason-rejection tests first establish readable ordinary and legacy evidence,
then require invalid-reason rejection without fallback and successful current
retry without moving authority. Policy rejection cannot substitute for this test.

CLI identity witnesses treat missing files and native sharing/lock violations as
pending within their original deadline. Permission failures and malformed JSON
still fail immediately. A separate native regression holds an exclusive file
handle, verifies deadline expiry, then releases it after observing the sharing
error and requires a successful read. It does not relax process identity or
cleanup assertions or change the frozen product obligations.

Generated console cancellation runs through the Windows API in an isolated test
console on the remote runner. It does not interact with the user's desktop and
does not prove actual keyboard Ctrl-C. Cross-vet, host tests and W1 results alone
cannot close W2: [NARU-069](tasks/NARU-069.json) requires exact-source native
results, independent event counting, predecessor/new-binary evidence and the
full task gate. Completion records and source-linked CI artifacts determine
which implementation was accepted; published v0.3.0 support remains unchanged.

Run only with the approved native toolchain and a clean committed checkout:

```powershell
$env:GOTOOLCHAIN = 'local'
python -B -m unittest discover -s scripts -p test_windows_product_manifest.py
python -B scripts/windows_product_manifest.py run --output-dir "$env:TEMP/windows-product-w2"
```

## Verified W2 snapshot — 2026-12-07

Accepted implementation: `834fddf6e83e70f2b30c9f041552eb32936cb8c4`, tree
`05eb99524f678ba8625d7d3d7a6cf9a0cce86f0c`.
The [Windows run](https://github.com/Chaebin-Park/naru/actions/runs/47738963111)
passed both product and retained-launcher jobs on native Windows amd64
Go 1.23.12. The same source passed
[Linux verification](https://github.com/Chaebin-Park/naru/actions/runs/47738962984)
and [Web CI](https://github.com/Chaebin-Park/naru/actions/runs/47738963065).
The full local task gate also passed; [NARU-069](tasks/NARU-069.json) records
the accepted implementation separately from its completion metadata.

| Product batch | Leaf executions | Test run/pass pairs |
| --- | ---: | ---: |
| Runner | 81 | 86 |
| Record validation | 7 | 8 |
| Fresh CLI | 14 | 16 |
| Eight runner cases, ten repetitions each | 80 | 110 |
| Total | 182 | 220 |

Independent counting of the retained raw events confirmed every frozen name
and invocation, with zero missing cases, skips or failures. The same-source W1
batches also passed all 395 leaf executions and 444 run/pass pairs. The run
retains source/toolchain metadata, expanded obligations, predecessor build
identity and raw events in its `windows-product-w2-834fddf...` and
`windows-launcher-w1-834fddf...` artifacts. Actual predecessor-binary rejection,
fresh retry and generated console delivery are included in the product cases.

The first W2 attempt at `7b5e4a5` passed the runner and record batches but failed
three CLI identity reads with native sharing violations. The bounded fixture
retry repair at `ad151cb` then failed its new exclusive-file preflight twice:
the read unexpectedly succeeded. That earlier result remains unexplained.
The accepted snapshot adds raw read/file-handle diagnostics and runs both
sharing regressions on one worker under PowerShell. Its raw events show the
expected sharing error, deadline rejection and successful release/retry;
permission and malformed-data assertions also passed. No assertion, required
case or production cleanup budget was relaxed. This is observed acceptance
of the recorded snapshot, not a claim to have explained every earlier failure.

The five-second native cleanup contracts and remaining limits above still
apply. Actual keyboard Ctrl-C, the full Windows test suite, expanded platform
support and a new release are not established by this result. Published
v0.3.0 retains its existing support scope.

## Explicit tool artifact acceptance (NARU-073)

The native Go 1.23.12 `paths` job fetches full history and prepares the completed
NARU-072 binary once, before any tool-artifact CLI tests. Source/tree, clean build,
native target, embedded Go version and SHA-256 are verified before reuse. The
[tool manifest](../scripts/tool-files-manifest.json) counts required run/pass
pairs without skips; its separate capability batch retains actual unsupported
filesystem diagnostics as `UNAVAILABLE`, never as passing coverage.

Mandatory Windows cases include actual symlinks, junction ancestors, root and
case aliases, exclusive sharing denial, Unicode/space paths, default mode,
`winsymlink=0` and raw reparse attributes. Actual old/new binaries distinguish
parser rejection, unsupported policy with valid legacy bait, recognized-policy
mismatch and prior-mode compatibility. Windows terminal guards are recorded
separately from baseline/policy API freshness; a missing terminal cannot establish
approval reinspection.

The paths job retains W1 and symlink acceptance. Its 318-minute outer bound is
19050s rounded up: W1 14850s, existing reserve 900s, symlink batches 1050s,
tool predecessor preparation 900s, required tools 900s, tool capabilities 150s,
and validation/artifacts 300s. Tool preparation includes a 600s build ceiling;
Go batch limits are 12m and 2m. These are failure bounds, not runtime estimates.
The separate W2 product job retains its 342-minute bound and predecessor pin.
The task's exact-source native results are required before closure; historical
Windows results above do not prove NARU-073.

## Windows recovery checks for v0.4.1

For both checks and extractors, the isolated console test now requires a
successful fresh CLI invocation after the controller verifies cancellation,
descendant exit and survival of the unrelated process. The timeout cases
retain the same process and retry checks. A separate fixture plants
`owner_lost` after a completed run. It checks the manual recovery message and
byte-for-byte preservation on a refused retry, then moves the record outside
current state, retries and compares the saved bytes again. Only use the
[manual procedure](execution-records.md#interrupted-owners-and-manual-recovery)
after independently confirming that no owner or descendant remains.

The remote test generates a console event. Physical keyboard input remains
outside its coverage.
