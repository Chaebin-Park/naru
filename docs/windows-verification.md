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
Windows product behavior remains conservative until a later atomic activation.
Implementation `7555785e7ab1c0cbcb1660c3edce325d8163c2ce` subsequently passed
[Windows run 46604716520](https://github.com/Chaebin-Park/naru/actions/runs/46604716520)
on Go 1.23.12 windows/amd64. Independent counting confirmed all five batches:
95 ordinary leaves, 395 total leaf executions, 444 top-level/leaf run-pass pairs
and zero skips/failures. After 32 fixed warmup rounds, 32 measured rounds kept
handles at 114 and goroutines at two. See the [verified W1 snapshot](windows-launcher.md#verified-w1-snapshot--2026-12-01)
for source identity, failed-run history and review limits. This is acceptance
of the unwired launcher, not product activation or keyboard Ctrl-C evidence.
