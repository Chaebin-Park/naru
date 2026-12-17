# Reliability, performance and runtime evidence

Current platform support evidence was reviewed on 2026-12-01 in the [English](../README.md#downloads-and-support) and [Korean](../README.ko.md#다운로드와-지원-범위) guides, and native Linux now passes the full suite on both minimum and current Go toolchains. The dated measurements below preserve their original environments and limits. Later [Linux status measurements](linux-status-measurement.md) document separate Linux collectors and reader-guard overhead.

## Evidence summary

| Record | Environment | Workload | Headline result | Key limits |
| --- | --- | --- | --- | --- |
| Status workload (NARU-019, 2026-11-06) | Apple M4 Pro, macOS 27.2 arm64, Go 1.27.3 | 10,000 files, 100 MiB, 1 check, 20 warm samples | CLI p95 `0.317 s`, max RSS `15,286,272` B (`14.58 MiB`) | One-check warm cache only |
| Planned three-check workload (NARU-022) | Same Apple M4 Pro macOS arm64 host | 10,000 files, 100 MiB, 3 checks, 30 warm samples | CLI p95 `1.109 s`, median `1.072 s`, max RSS `15,515,648` B (`14.80 MiB`) | Warm cache only (met 2s warm target), not cold cache |
| Emulated Linux execution (2026-11-06) | Rocky Linux 9 `linux/amd64` container on arm64 Docker Desktop, Go 1.27.3 | 7 runner tests (21 passes), 4 CLI tests (10 passes), CLI smoke | All selected tests and smoke passed | Non-race emulated subset, `TestCLIExecutionLifecycle` unverified there |
| Cold-cache CLI refusal (NARU-042) | Public `scripts/measure-status.py` | `--cache-mode cold-cache` | Exits `2` before preparation | No host cache purge. The isolated-guest protocol lives in [Linux status collection](linux-status-measurement.md) |

Initial NARU-019 measurements on 2026-11-06 used product sources unchanged from the NARU-018 boundary `00c423b` (task base `783f3dd` added only the NARU-019 plan). That task added fixtures and measurement helpers without optimizing product code, so results reflect only the recorded configurations.

## Status workload

The fixture creates 10,000 files totaling `104,857,600` bytes (100 MiB) in a plain directory with one required `true` check and a warm filesystem cache. `TestLargeWorkspaceStatus` checks pass, stale after editing a file, and pass after exact restoration, explicitly documenting that current-state hashing cannot catch an intermediate A→B→A edit.

Measured on Apple M4 Pro, macOS 27.2 arm64, Go 1.27.3 (binary SHA-256 `85f4c670cd6016a0c24be4b1af98d2dde33ffb742a722f1d0a621bda65672e2b`).

| Measurement | Result |
| --- | --- |
| CLI samples | 20 measured, 1 excluded warmup |
| CLI p95 wall time (nearest rank) | 0.317 seconds |
| Maximum sampled process RSS | 15,286,272 bytes (14.58 MiB) |
| Go benchmark (5 iterations) | 306,465,158 ns/op, 342.15 MB/s |
| Go allocations per operation | 347,447,616 bytes, 172,855 allocations |

Cumulative allocations differ from simultaneous resident memory, and CLI wall time includes process startup and `/usr/bin/time` while the Go benchmark runs in process. This one-check run finished well under 2 seconds without establishing the three-check target, cold-cache performance, remote filesystems or large policy/surface workloads. The 256 MiB memory budget remains a planning target rather than a product guarantee.

Reproduce locally with an approved Go toolchain (historical results use macOS RSS semantics, while Linux uses the separate `wait4` collector).

```sh
go test ./internal/status -run '^TestLargeWorkspaceStatus$' -count=1
go test ./internal/status -run '^$' -bench '^BenchmarkLargeWorkspaceStatus$' -benchtime=5x -count=1
go build -o /tmp/naru-measure ./cmd/naru
python3 scripts/measure-status.py /tmp/naru-measure --samples 20 > /tmp/naru-status-measurement.json
```

The helper creates and deletes only its temporary synthetic project, checks every measured status response and outputs individual samples, host info, binary hash, nearest-rank p95 and maximum RSS.

## Linux execution

Bounded Linux runs on 2026-11-06 used a pre-existing Rocky Linux 9 `linux/amd64` container under Docker Desktop on the arm64 host (emulated userland) with no image pull or tool installation, `--network none`, `--read-only`, a writable `/tmp` tmpfs and a read-only mount holding only synthetic test binaries cross-built with Go 1.27.3 (`CGO_ENABLED=0 GOOS=linux GOARCH=amd64`, non-race).

- Runner suite passed 7 top-level tests (21 total passes including subtests, zero failures or skips) covering duplicate ownership, cancelled execution history, input changes and A→B→A, completion-storage failure, child-cleanup uncertainty and cross-process recovery.
- CLI suite passed 4 top-level tests (10 total passes including subtests, zero failures or skips) covering common reports, surface decisions, policy decisions and relay workflows.
- A separately built Linux CLI passed smoke checks where `check`, `status` and `gate pre-push` passed on clean inputs and `status` and `gate pre-push` exited `1` after mutation, without running an actual Git push.

An earlier exploratory selection included `TestCLIExecutionLifecycle`, which failed because the container lacked `go` for `go build`. That case remained **unverified on Linux** in this container run rather than skipped-as-pass, and earlier mixed-architecture experiments were excluded from the summary.

Reproduce the runner selection with an existing Rocky Linux 9 image.

```sh
mkdir -p /tmp/naru-linux-tests
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o /tmp/naru-linux-tests/runner.test ./internal/runner
docker run --rm --pull never --platform linux/amd64 --network none --read-only \
  --tmpfs /tmp:rw,exec,size=256m -v /tmp/naru-linux-tests:/tests:ro rockylinux:9 \
  /tests/runner.test -test.v -test.run '^(TestDuplicateExecutionCannotChangeOwner|TestCancelledExecutionArchivesPass|TestExecutionInputValidity|TestCompletionFailureLeavesRunningAuthority|TestCancellationRecoveryAcrossProcess|TestCheckCancellationRecovery|TestSurfaceCancellationRecovery)$'
```

| Cross-built binary | SHA-256 |
| --- | --- |
| Runner test binary | `6242683bcd693269a0d352ef8991e3f59e9370f95d8309e481d7333782b76018` |
| CLI test binary | `8e1e21b171c0f7500cb5d881080bb812ac25ea66e4a8344d4517bbb506fb6eec` |
| Linux CLI binary | `965cbf1e448afad84b1067ca59b4baaf047b0b0d651f425bc7d42479971023f7` |

## Historical support snapshot (2026-11-06, Windows updated 2026-11-09)

This snapshot preserves the evidence available on those dates. See the current README support matrices for later native Linux and minimum-Go runs.

| Environment | Evidence | Limit |
| --- | --- | --- |
| macOS arm64 / Go 1.27.3 | Native race suite, vet, self-check, workload measurement | Single machine and selected workload |
| Linux amd64 (emulated Rocky Linux 9) | Bounded runner/CLI tests and binary smoke above | Not full suite, non-race, build-dependent lifecycle test unverified |
| Windows amd64 / Go 1.23.12 | Native vet, [CLI paths, cancellation/timeout recovery, same-check locking and local pre-push](windows-verification.md) | Descendants survive cancellation/timeout and need manual recovery, POSIX shell required, keyboard Ctrl-C unverified |
| Go 1.23 minimum | Go 1.23.12 build and public Web failure/recovery smoke on GitHub Ubuntu ([CI evidence](ci-smoke.md)) | Full minimum-version test suite remained unverified at this date |

Existing runner and receipt suites cover injected storage failures without claiming physical power-loss durability. Per-resource locks do not create a global filesystem snapshot, and processes escaping their process group or concurrent same-user tampering stay outside the lifecycle boundary. Actual Git push, remote CI and independent MVP review remained separate tasks.

## Planned three-check measurement (NARU-022)

Because the acceptance audit noted the initial 20-sample one-check run was narrower than the planned three-check 30-sample workload, a supplemental run on the same macOS machine measured 10,000 files (100 MiB) with three required `true` checks hashing the same inputs on candidate source `089cbd36dcb10c1e335f0e22ed64cd5698c03a40` (binary SHA-256 `c18e111e101a2f3f077a2a67ac16c3326d7f0f4cddbf647c0915fc220b42c2de`, same evaluator code).

```sh
python3 scripts/measure-status.py /path/to/naru --samples 30 --checks 3
```

| Measurement | Result |
| --- | --- |
| Measured samples / excluded warmup | 30 / 1 |
| First status after preparing receipts | 1.035 seconds |
| Median wall time | 1.072 seconds |
| Nearest-rank p95 | 1.109 seconds |
| Maximum sampled RSS | 15,515,648 bytes (14.80 MiB) |

Every sample passed with all three checks satisfied, meeting the initial 2-second warm-cache target. Because receipt preparation already read the inputs, the first status run is not cold-cache, no cache purge occurred, and the earlier one-check data remains separate historical evidence.

## Cache labels and reset requirements (NARU-042)

`scripts/measure-status.py` defaults to `--cache-mode warm-cache`, preparing the fixture and passing receipts, running one excluded warmup status, and timing the requested positive sample count (default 20). `--cache-mode first-run` instead measures one status immediately after receipt preparation with zero excluded warmups (default sample count `1`, rejecting other counts). Even across fresh invocations, `first-run` is never OS cold-cache because creating files and running `naru check` already populated the page cache.

```sh
# Existing warm-cache procedure; default workload remains 10,000 files / 100 MiB.
python3 scripts/measure-status.py /path/to/naru --samples 30 --checks 3
# One first status after receipt preparation, explicitly not cold-cache.
python3 scripts/measure-status.py /path/to/naru --cache-mode first-run --checks 3
# Small functional smoke only; these results cannot establish the large-workload target.
python3 scripts/measure-status.py /path/to/naru --samples 2 --checks 3 --files 10 --bytes 10240
python3 -B scripts/test_measure_status.py
```

JSON output includes `cache_mode`, `cache_evidence` and `warmups` (`1` or `0`), deriving median, nearest-rank p95 (`ceil(0.95 * n) - 1` in zero-based sorted order) and max RSS from raw rows. `first_status_seconds` records the first status after preparation (excluded in `warm-cache`). File and byte overrides must be positive and are recorded so small smokes cannot pose as the standard 100 MiB run. macOS keeps `/usr/bin/time -l` RSS semantics while Linux uses the [wait4 collector](linux-status-measurement.md). Every timed status must pass all requested checks, and these scripts never time `naru check`.

### Cold-cache protocol and current refusal

`--cache-mode cold-cache` exits `2` before resolving the binary, building fixtures or launching a workload. No public cache-reset backend exists, and operator claims, evidence filenames, fresh subprocesses, renamed files or container restarts never unlock it. NARU-042 claims no cold-cache performance numbers.

Any cold-cache reset backend must satisfy five mandatory rules before emitting a `cold-cache` label.

1. Prepare the binary, inputs, config and passing receipts on disk inside a dedicated disposable VM with an explicit storage/cache boundary, stop the guest, hash and inventory the fixture outside the measured boot, and preserve its immutable identity.
2. Start each sample from a fresh guest boot with fresh guest RAM or an approved OS-specific cache reset inside that disposable guest only. Process or container restarts keep the host page cache, and guest resets affect guest RAM only without claiming physically cold hypervisor, host or storage caches.
3. Separate preparation from measurement completely. After reset, never run `check`, hash, walk, copy or index inputs or run a status warmup. Pre-install a minimal launcher whose first fixture-reading action is the timed `status`, collecting logs and validating results afterward without pre-reading measured files.
4. Record per-sample reset method/version, isolated machine/boot ID, fixture identity, reset completion, monotonic ordering (`reset → first input read → measurement`), command exits, raw timings, passing check results and independent cache instrumentation proving the declared cache boundary. Missing or contradictory cache evidence rejects the sample because a reset log alone never proves nonresidency.
5. Reset before every cold sample, stopping immediately on fixture changes or pre-reads and rejecting failed resets or measurements rather than relabeling them.

Because cache resets and reboots require privileges and can disrupt shared hosts, neither naru commands nor public measurement scripts perform host purges, privileged resets, VM restarts or tool installs. Whenever isolated environments or instrumentation are absent, cold-cache stays blocked instead of falling back to `first-run`. NARU-043 validated one synthetic guest-only residency control below, while E03b added controller-only collection in [Linux status collection](linux-status-measurement.md).

## Linux residency probe (NARU-043)

The [read-only Linux probe and isolated-guest control](linux-cache-probe.md) decouple page-residency snapshots from reset requests and performance claims, rejecting unsafe or mutated fixtures and partial probes without enabling public CLI cold-cache measurements.

## Linux collection prerequisite (E03a / NARU-044)

The [Linux wall-time and peak-RSS collector](linux-status-measurement.md) adds `warm-cache` and `first-run` Linux collection with explicit timing and memory boundaries while keeping public `cold-cache` refused.

### Prepared status workload binding (E03b-1)

Warm and first-run runs now record a [prepared workload manifest](linux-status-measurement.md#prepared-workload-provenance-e03b-1--naru-045) covering inputs, config, receipts, evidence and the binary, referenced by digest on every sample row. Pre-sample metadata checks avoid content reads, while post-sample rehashing aborts before emitting a summary if anything changed. That extra verification stays outside reported wall time and affects cache history around samples, so retain source revisions when comparing protocols. Provenance alone provides neither reader control, an atomic snapshot nor a public cold-cache backend, and historical results above keep their original protocol scope.
