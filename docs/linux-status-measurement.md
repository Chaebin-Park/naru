# Linux status collection (E03a / NARU-044)

This record covers the Linux `status` performance collector, workload provenance binding, optional `fanotify` reader guard, controller-only input-cold protocol and all recorded Linux benchmark runs.

Since NARU-057, the Linux collector waits for reader-guard descriptor readiness between service and reap attempts with a 1 ms idle timeout instead of sleeping unconditionally for 1 ms (which previously delayed permission handshakes). Pending events, monitor errors, timeouts and unexpected readers still reject a sample. Historical runs below retain that earlier polling cost, while the unguarded collector keeps its bounded exit polling.

## Evidence summary

| Run | Environment | Workload | Key measured result | Primary limits |
| --- | --- | --- | --- | --- |
| Paired warm comparison (NARU-058, [run 46565991408 attempt 2](https://github.com/Chaebin-Park/naru/actions/runs/46565991408/attempts/2)) | Linux amd64, Xeon 8573C, Go 1.27.4, Python 3.12.3, kernel `7.0.0-1018-aws`, `ext2/ext3` | 10,000 files, 100 MiB, 3 checks, 30 samples | Ordinary p95 `0.791554630 s` (met 2s target), guarded p95 `3.409046967 s`, max RSS `35,147,776` B | Warm cache only on one synthetic workload, not a cross-machine speedup claim |
| Isolated-guest smoke (2026-11-10) | ARM64 Rocky Linux 9.8 guest, kernel `5.14.0-687.12.1.el9_8.aarch64`, Python 3.9.25, XFS | 4 files, 1 MiB (256 pages), 2 checks, 2 samples each | Warm `0.106 s`, cold `0.119–0.132 s`, gap `91,334–99,834 ns`, pages `256/0/0/256` | Integration smoke only, guest input RAM pages only |
| Controlled synthetic run (NARU-048) | Same ARM64 Rocky Linux 9.8 XFS guest | 10,000 files, 100 MiB, 3 checks, 30 samples each (guarded) | Warm p95 `97.904902535 s`, cold p95 `98.027843615 s`, max gap `5,476,401 ns` | Includes pre-NARU-057 guard polling overhead, guest input pages only |
| Public project run (NARU-050) | Same ARM64 Rocky Linux 9.8 XFS guest, Go 1.27.4 arm64 binary | 210 naru files (`743,527` B), 4 checks, 30 samples each (guarded) | Warm p95 `2.119485635 s`, cold p95 `2.112144184 s`, max gap `249,168 ns` | Includes guard overhead, smaller real repo, guest input pages only |

## Paired warm collector comparison (NARU-058)

In an isolated Linux environment meeting reader-guard prerequisites, run the paired comparison directly.

```sh
python3 -B scripts/measure-status.py /path/to/naru --compare-reader-guard --samples 30 --checks 3
```

This mode builds one 10,000-file / 100 MiB fixture, binary and three-check receipt set with a shared manifest. Each pair alternates collector order to spread warm-order effects, dropping one warmup per collector. Every sample must pass the required checks plus metadata and content validation, and any failed or mutated sample aborts without emitting a partial summary. This mode requires Linux warm-cache, cannot combine with `--reader-guard`, and never resets caches.

The `paired-warm-collectors-v1` JSON records separate median/p95 wall times, child peak RSS, all raw rows, pair/order metadata and manifest/binary hashes. Guarded rows also log permission-event count and wall nanoseconds spent in service calls and readiness waits inside the timed interval (describing sub-intervals of collector wall time rather than additive product CPU time). Guard setup and post-sample hashing stay outside timing. `.github/workflows/status-performance.yml` runs this comparison manually on a SHA-pinned disposable Ubuntu runner and keeps synthetic results and environment metadata for 30 days.

The same workflow runs `BenchmarkLargeWorkspaceStages` for 30 iterations per stage on a separate 10,000-file / 100 MiB fixture to measure listing and content/metadata hashing in process. Stage means capture allocations and throughput for one input set without acting as an additive breakdown of three-check CLI latency or imposing a machine-dependent gate on correctness CI.

### Measured warm comparison and stages

[Run 46565991408, attempt 2](https://github.com/Chaebin-Park/naru/actions/runs/46565991408/attempts/2) measured source `c15a6d6f01b87b97d2a7da4ca6680961b1f324fa` on a disposable Linux amd64 runner (Intel Xeon Platinum 8573C, Go 1.27.4, Python 3.12.3, kernel `7.0.0-1018-aws`, `ext2/ext3` reported by `stat -f`). Both collectors evaluated the same 10,000 files (`104,857,600` bytes), 3 checks and 30 samples after excluding 1 warmup each.

| Collector | Median wall seconds | Nearest-rank p95 wall seconds | Maximum waited-child RSS bytes |
| --- | ---: | ---: | ---: |
| Ordinary | 0.756522808 | 0.791554630 | 35,147,776 |
| Reader guarded | 3.356249956 | 3.409046967 | 35,147,776 |

Each guarded sample recorded 90,019 permission events, with median service time `1.009867946 s` and median readiness-wait time `2.070404666 s` (collector wall intervals, not extra product CPU time). Ordinary warm p95 met the proposed two-second target on this synthetic workload without guaranteeing latency on other hosts, filesystems or real repositories.

The 30-iteration stage benchmarks measured listing at `11,457,086 ns/op` (`2,814,333 B/op`, `30,230 allocs/op`) and content/metadata hashing at `199,643,114 ns/op` (`335,760,791 B/op`, `110,007 allocs/op`, `525.23 MB/s`). Allocated bytes are cumulative allocations rather than peak RSS, and stage means do not decompose three-check CLI latency additively.

| Artifact | SHA-256 |
| --- | --- |
| Measured binary | `d625205ce3cf89e19fbd92869d53ed02e766c066da86a1688c7059f9725bcf2b` |
| Shared workload manifest | `fb32d793820b44f8977385134277d2484f9acc724bc610e5d7fae2c681f020b8` |
| Downloaded synthetic artifact archive (30-day retention) | `446e1f7603c31ddb2e67b1e5853a1eebf4e17c879a508579d439961663e34d04` |

All 60 measured rows matched the shared manifest, verified passing status and 10,000 inputs per check. Attempt 1 was rejected due to an unexpected reader with no partial output, and Attempt 2 reran cleanly on a fresh runner with unchanged reader admission. Historical ARM64 guarded warm and cold runs below used different hardware and protocols, so no cross-machine percentage speedup is claimed, and this comparison ran no cold-cache samples.

## General Linux collector and CLI usage

`scripts/measure-status.py` supports Linux (via `scripts/linux_status_measure.py`) and macOS (via `/usr/bin/time -l`). Warm-cache excludes one warmup, while `first-run` measures exactly one status run right after receipt preparation (never cold-cache because preparation reads inputs). Public CLI `--cache-mode cold-cache` exits `2` before preparation because the public CLI provides no reset backend.

```sh
go build -o /tmp/naru-measure ./cmd/naru
python3 scripts/measure-status.py /tmp/naru-measure --samples 2 --checks 2 --files 4 --bytes 4096
python3 scripts/measure-status.py /tmp/naru-measure --cache-mode first-run --checks 2 --files 4 --bytes 4096
```

- Linux wall time measures monotonic nanoseconds from immediately before child launch through `wait4` completion using a 1 ms polling loop to support a 120-second timeout without a process-wide signal handler. Reported times therefore include launch, scheduling and completion-detection overhead. Output writes to temporary files and decodes after timing to prevent pipe deadlock.
- The controller reaps only its own child and converts Linux `ru_maxrss` KiB into bytes, capturing kernel peak RSS for the waited child (which can include inherited or waited descendants rather than simultaneous tree peak RSS). Lost reaping ownership aborts without signaling a possibly reused PID. Timeouts or interruptions kill the created process group and reap the direct child, though this is not a sandbox for hostile binaries, detached children or uninterruptible kernel waits.
- Nonzero or signaled exits, timeouts, oversized output, collector errors, invalid RSS or status JSON failing `satisfied: true`, `unverified.present: false` or exact passing check names abort the run with no partial summary or silent retries.
- Summary JSON records `collector`, `wall_scope`, `rss_scope`, platform, binary SHA-256, cache label, workload size, warmups, optional host `go` version (null if absent, not a binary build attestation) and raw sample rows.

Never compare Linux `wait4` metrics directly against historical macOS `/usr/bin/time -l` numbers or treat small smokes as P11's 30-sample workload. Initial E03a verification ran on CI, isolated-guest reset/status smoke is under E03b-3 below, and the standalone reset control lives in [NARU-043](linux-cache-probe.md).

## Verification

`TestStatusMeasurementHelper` runs portable label, validation, conversion and reaping-ownership rejection tests, adding real-child success, exit failure, signal death, timeout, oversized output and launch failure checks on Linux (skipped on non-Linux hosts). `TestLinuxStatusMeasurementSmoke` builds the current binary and measures warm-cache and `first-run` over 4 files (`4096` bytes) and 2 checks on Linux (`wait4`) and macOS (`time -l`), skipping on Windows where neither RSS collector applies.

Kernel references are [wait4](https://man7.org/linux/man-pages/man2/wait4.2.html), [getrusage](https://man7.org/linux/man-pages/man2/getrusage.2.html) and Python's [os.wait4](https://docs.python.org/3.9/library/os.html#os.wait4). Different operating systems remain non-comparable.

## Prepared workload provenance (E03b-1 / NARU-045)

The helper hashes the target binary before `naru check` and again with the prepared synthetic project, rejecting preparation on mismatch. The manifest inventories **every regular file** (including `src` inputs, `.naru/config.yaml`, prepared receipts, generated evidence and empty files) with relative path, byte size and SHA-256. `provenance.manifest` also stores binary size, digest and schema `1`. Its `manifest_sha256` hashes compact sorted-key UTF-8 JSON with Python's default ASCII escaping, and every accepted `samples_data` row records that digest alongside the top-level binary SHA-256.

- The POSIX helper requires an owned private project root, owned subdirectories and files with no group or other write permissions, and singly linked regular files, rejecting leaf/directory symlinks, FIFOs and special files. Pass a real binary file rather than a symlink because canonicalizing trusted ancestors such as macOS `/tmp` does not resolve the leaf. Installed binaries may have a different owner while still needing to be regular, singly linked and non-group/other-writable. Unsupported descriptor APIs or unusual permissions fail closed.
- Pre-sample checks enumerate pinned directory descriptors and compare `stat` metadata (device, inode, owner, mode, link count, size, mtime, ctime) without opening or reading file bytes (excluding `atime`). Post-sample hashing recomputes content digests outside reported wall time and aborts the entire run on any mismatch across inputs, config, receipts or binary. Because post-sample hashing warms cache pages, it works with warm and first-run modes and cannot precede a cold sample without a verified reset.
- Only non-inherited directory descriptors stay open between samples, and files hash sequentially so 10,000 inputs do not consume 10,000 descriptors. Directory or root replacement, added/removed/replaced files, metadata/content edits and stat/read errors all reject the run, with descriptor cleanup running even on preparation failure.
- Full manifests can make JSON output much larger. Paths are relative and store hashes rather than receipt or log contents. Because generated execution IDs vary across preparations, `manifest_sha256` is neither a cross-run reproducibility claim nor a signature or toolchain attestation, and binary SHA-256 identifies bytes around collection without authenticating build provenance.

This observational binding applies to controlled synthetic fixtures without stopping a hostile same-user or root process from mutating and restoring files between checks. Reader monitoring (E03b-2) and ordered guest cold collection (E03b-3) sit below, while public CLI `cold-cache` stays refused.

`TestStatusProvenanceHelper` exercises manifest/digest checks, metadata-only checks, input/config/receipt/binary mutations, same-content replacement, path/root replacement, unsafe files, cleanup and bounded descriptors on macOS and Linux (skipping Windows), including a fake binary proving passing JSON cannot hide changed files or binary bytes. `TestLinuxStatusMeasurementSmoke` verifies actual warm and first-run manifest digests, though macOS passes do not prove native Linux behavior.

## Optional Linux reader guard (E03b-2 / NARU-046)

`--reader-guard` requires Linux, root, permission-capable `fanotify` and full `procfs` visibility inside an already-approved isolated environment. Run it only on this helper's freshly created private synthetic fixture with a trusted binary, never elevating an untrusted executable. Without `--reader-guard`, warm and first-run flows are unchanged.

```sh
# In the approved isolated Linux environment, with an approved root session:
python3 scripts/measure-status.py /path/to/trusted/naru --reader-guard --files 4 --bytes 4096 --samples 1
```

After preparation and before each timed launch, `ReaderGuard` places direct-child `OPEN`, `ACCESS` and `OPEN_EXEC` permission marks on every pinned fixture directory plus the selected binary (avoiding one mark per input file). It scans `/proc/<pid>/fd` and `maps` by device/inode across visible processes and blocks collection on any existing descriptor or mapping, restricted `procfs`, malformed map or inspection error, skipping only processes or descriptors that vanish mid-scan. The controller holds directory descriptors only, and subprocesses run with `close_fds` and no leaked fixture descriptors. Default `fanotify` PID mode reports TGID, permitting the Go child's threads without authorizing subprocesses.

A fixed `/bin/sh` handoff waits on a pipe before `exec`'ing the binary under the same TGID so the collector records its PID before an executable permission event can stall `Popen`. The synchronous collector owns both monitoring and reaping so no separate monitor thread can die unnoticed. Only the selected TGID is allowed, while unexpected readers receive `DENY` and invalidate the run. Queue overflows, malformed or unsupported events, monitor EOF, I/O errors, short replies, undrained event storms, zero observed permission events, child errors, timeouts or lingering queued events all abort the run, close descriptors, kill the child process group, reap the direct child and emit no partial summary.

Guarded summaries and rows record `reader_guard: fanotify-tgid-v1` (unguarded runs record `none`). Wall time and child peak RSS include shell handoff and monitoring costs, so never compare guarded numbers directly against historical unguarded runs. Setup, `procfs` scanning and post-sample hashing stay outside timing, with marks cleared before controller hashing so the controller is never authorized as a second reader.

This guard is a controlled measurement tool rather than a security sandbox or atomic snapshot. Non-atomic `procfs` scans, hidden namespaces, hostile privileged processes, transient reads and file-replacement races stay outside its proof. Pre-existing descriptors and `mmap` regions are scanned because `fanotify` cannot revoke active mappings, and closing a `fanotify` group can unblock pending opens (though a rejected sample stays rejected, and post-sample provenance catches new or replaced files). Guarding alone does not guarantee absent readers outside the window, cache residency or reset/probe/start ordering.

`TestLinuxReaderGuardHelper` runs portable protocol and failure tests (native `wait4` cleanup on Linux only). Native Linux CI additionally runs `python3 -B scripts/test_linux_reader_guard.py --native` with `NARU_READER_TEST_BINARY`, failing rather than skipping if Linux/root/fanotify is missing and testing threaded access, existing `fd`/`mmap` rejection, real external-reader `DENY`, timeout/failure cleanup and real warm/first-run status. Kernel references are [fanotify(7)](https://man7.org/linux/man-pages/man7/fanotify.7.html), [fanotify_init(2)](https://man7.org/linux/man-pages/man2/fanotify_init.2.html) and [fanotify_mark(2)](https://man7.org/linux/man-pages/man2/fanotify_mark.2.html).

## Controller-only input-cold collection (E03b-3 / NARU-047)

Public CLI `--cache-mode cold-cache` still exits `2` before preparation with no reset command, attestation flag, UUID flag or env override. `scripts/linux_cold_status.py` provides an internal protocol solely for an independently host-verified disposable-VM controller. `GuestSession` requires a live trusted reset callback, expected boot UUID and controller context. Checking boot ID, Linux and root before and during collection does **not** prove host isolation, and the module never writes `drop_caches`. Before injecting reset code, the operator's controller must independently verify VM identity and running state, stopped original VM, ordinary guest disk, disabled NIC/sharing/clipboard redirection and transferred file hashes. Never run on Docker Desktop's shared VM, a personal host or a production guest.

`measure(args, session)` enforces cold mode paired with reader guarding, rejecting missing or mismatched sessions, disabled guards or reset sessions on non-cold modes. This Python API is trusted orchestration rather than a security boundary against modifying the interpreter. Cold mode uses zero warmups and executes the complete reset sequence before **every** sample, whereas guarded warm mode shares the `wait4` collector and shell handoff with one excluded warmup and no reset.

Each cold sample executes six strict steps.

1. Open the complete private flat `src` fixture (nonempty) before reset. A narrow reader-guard exception allows only the controller's exact, non-inherited, read-only probe descriptors, never other processes, descriptors or existing mappings.
2. Arm the permission guard and confirm every prepared input page is resident (verifying that warm residency fails the nonresident check).
3. `fsync` probe descriptors, call `sync`, recheck boot and monitor health, and invoke the controller's reset callback, requiring clean write/flush/close completion and rejecting any claimed-evidence return object.
4. Check prepared metadata without reading content and require two consecutive read-only probes across every input page to report zero resident pages.
5. Unmap and close probe descriptors, reject any queued external-reader events, and start guarded status collection. At the collector's pre-launch timestamp, require a nonnegative second-probe-finish to collector-start gap of at most **100,000,000 ns (100 ms)** (hardcoded, non-configurable) plus strictly ordered sync, reset, probe and collection timestamps. That ceiling covers collector launch rather than first input read.
6. Reap passing status, drain the guard, remove marks, recheck boot identity and confirm every input page is resident again after status ran. Finally validate expected passing checks, `satisfied: true` and provenance hashes outside timing, returning summary JSON only if everything succeeds.

`cache_transition` logs scope, boot/controller context, manifest digest, all four probe snapshots (prepared, first, second, post-status), sync/reset boundaries, collector boundaries, the fixed 100 ms bound and the observed gap. `collection_complete` marks finished collection and probes without implying later status or provenance validation passed. Failed traces stay attached to the session so controllers preserve rejections instead of silently retrying. Returned rows carry parsed status, exit `0`, manifest digest, reader protocol, monotonic collector timestamps and permission-event count, excluding reset and probe work from reported wall time. Keep raw session JSON private because context can hold VM identifiers, publishing only anonymized results. Boot UUIDs and context are controller-reported claims rather than signed attestations.

This protocol proves **observed guest input-file-page nonresidency immediately before launch**, without claiming cold application binaries, filesystem metadata, hypervisor, host or storage caches. Residency remains point-in-time, subject to readahead, privileged races and existing provenance/guard bounds. The 100 ms gap is an acceptance check rather than a performance SLA. Because probe FDs stay open until the final probe, the guest process needs sufficient descriptor limits or preparation fails closed.

`TestLinuxColdStatusHelper` tests ordering, fixed-gap checks, callback/boot checks, bad residency, coverage, monitor/provenance errors and cleanup without resetting caches. `TestStatusMeasurementHelper` tests controller-only admission, sample/warmup counts and raw status binding. Native Linux CI runs `test_linux_cold_status.py --native` to test live probe descriptors with the guard without ever resetting OS caches, leaving real reset acceptance strictly to the isolated guest. See [Linux cache probe](linux-cache-probe.md) for residency and kernel details.

### Isolated-guest integration smoke (2026-11-10)

The approved disposable ARM64 guest (Rocky Linux 9.8, kernel `5.14.0-687.12.1.el9_8.aarch64`, Python 3.9.25, XFS, no Go installed) ran source `763286ec941d2323abb50f4e946ad3db38d8905b` with binary SHA-256 `9aba6ef44629b3b6575142bd7c07d630f81eecafbc52524999eb2f4c24ea95bd`. Host checks confirmed clone state, stopped original, no NIC or folder sharing and disabled clipboard/USB redirection before console delivery, and the guest controller verified all 17 transferred file hashes, root/Linux/aarch64, boot ID and XFS. Its native cold-protocol suite passed 8 tests with zero skips.

The smoke used 4 files (`1,048,576` bytes, 256 input pages) and 2 checks under the guarded `wait4` collector, excluding 1 warmup in warm mode and running zero warmups with a fresh guest reset callback per cold sample with zero retries.

| Mode | Sample | Status wall seconds | Waited-child peak RSS bytes | Probe-to-start ns | Resident pages (prepared / first / second / post-status) |
| --- | --- | --- | --- | --- | --- |
| warm-cache | 1 | 0.106576170 | 11,522,048 | n/a | n/a |
| warm-cache | 2 | 0.105585623 | 11,526,144 | n/a | n/a |
| cold-cache | 1 | 0.131526329 | 11,587,584 | 99,834 | 256 / 0 / 0 / 256 |
| cold-cache | 2 | 0.118943228 | 11,669,504 | 91,334 | 256 / 0 / 0 / 256 |

All 4 rows returned exit `0`, `satisfied: true`, 95 permission events and the prepared manifest digest, with both cold gaps nonnegative and well inside `100,000,000 ns`. Full JSON stays in the isolated guest, with console summary screenshots and hashes saved privately on the host. This certifies integration rather than P11's 30-sample performance target, OS comparison, cold host/storage caches or an atomic snapshot.

### Controlled synthetic performance (NARU-048)

Using the identical ARM64 Rocky Linux 9.8 XFS guest, source, binary, kernel and Python environment as the smoke above, both warm and cold collections ran the guarded `wait4` collector over 10,000 files (`104,857,600` bytes) and 3 checks with a process-local soft descriptor limit of 16,384. Warm mode excluded 1 warmup, while cold mode used zero warmups and reset guest caches before each sample.

| Mode | Valid samples | Median wall seconds | Nearest-rank p95 wall seconds | Maximum waited-child RSS bytes |
| --- | ---: | ---: | ---: | ---: |
| warm-cache | 30 | 96.703279194 | 97.904902535 | 23,601,152 |
| cold-cache | 30 | 97.198288531 | 98.027843615 | 37,892,096 |

An independent verifier recomputed all statistics from raw rows and confirmed manifest binding, matching inventories and all 3 passing checks per sample, with zero rejected samples. Every cold row logged zero resident pages on both pre-launch probes and full residency afterward, with a maximum second-probe-to-start gap of `5,476,401 ns` (within `100,000,000 ns`). Raw JSON and hashes remain private guest evidence.

Guarded warm p95 exceeded the two-second target here because wall time included reader-guard polling and event handling, which those runs alone could not separate from status work. Cold results apply to guest input pages only.

### Public project performance (NARU-050)

This run used a clean plain-directory archive of naru at `8358981238c9db25b76c5f0b13129373273956ab` with default `code` mode (`fmt`, `vet`, `test`, `analysis`). Receipts were generated on macOS ARM64 with Go 1.27.4, and the Linux ARM64 XFS guest ran a Go 1.27.4 Linux ARM64 binary (SHA-256 `e324469e23ca109393b1826dc182d54d9babd33c62e43379c46f363ff3743c91`) to rehash the union of 210 input files (`743,527` bytes) across every sample under the same `fanotify` guard and `wait4` collector. Project source, config, records and pre-created empty lock files were pinned in one manifest across both modes. Two setup attempts rejected by provenance checks (archive permissions and initial lock creation) were retained and excluded.

| Mode | Valid samples | Median wall seconds | Nearest-rank p95 wall seconds | Maximum waited-child RSS bytes |
| --- | ---: | ---: | ---: | ---: |
| warm-cache | 30 | 2.096413318 | 2.119485635 | 13,774,848 |
| cold-cache | 30 | 2.083210985 | 2.112144184 | 13,639,680 |

Every cold sample observed zero resident pages on both pre-launch probes and full residency post-status, with a maximum gap of `249,168 ns`. Raw rows, manifests and rejected setup attempts stay private, and an independent verifier recomputed the table. These measurements characterize this smaller guarded real-project run without establishing a real-project or cold latency target, and still include reader-guard overhead and guest-input-only cold boundaries.
