# Linux status collection (E03a / NARU-044)

Since NARU-057, the Linux collector waits for reader-guard descriptor readiness between service/reap attempts, with a 1 ms idle timeout. Earlier versions slept unconditionally for 1 ms, potentially delaying every permission handshake. Pending events, monitor failures, timeout and unexpected readers still reject the sample. Historical measurements below retain that older polling cost. The paired warm comparison below separates ordinary status from guarded collection on one workload; it does not establish a cross-machine speedup. The unguarded collector keeps its bounded exit polling.

## Paired warm collector comparison (NARU-058)

In an isolated Linux environment with the reader-guard prerequisites, run:

```sh
python3 -B scripts/measure-status.py /path/to/naru --compare-reader-guard --samples 30 --checks 3
```

This mode prepares exactly one 10,000-file/100MiB fixture, binary and set of three passing receipts. Both collectors share its manifest. Each pair reverses execution order to distribute warm-order effects. One warmup per collector is excluded. Every result must report the same required passing checks and survive metadata/content validation. Any failed or changed sample aborts the comparison without emitting a partial success report. The mode requires Linux and warm-cache, cannot combine with `--reader-guard`, and never resets a cache.

The `paired-warm-collectors-v1` JSON records separate p50/p95 and child peak RSS, all measured rows, pair/order, manifest and binary hashes. Guarded rows additionally record permission-event count and wall nanoseconds spent in service calls and readiness waits inside the timed interval. Those counters are parts of the collector interval, not additive measurements of product CPU use. The remaining interval includes launch, child work, scheduling and reaping. Guard setup and post-sample content validation remain outside timing. `status-performance.yml` runs this comparison manually on a SHA-bound disposable Ubuntu runner and retains only synthetic results and environment metadata for 30 days.

The job also runs `BenchmarkLargeWorkspaceStages` for 30 iterations per stage. A separate fixture has the same 10,000 files and total bytes. It measures listing and per-entry content/metadata hashing separately. These are in-process means for one input set, not paired CLI samples or an additive decomposition of the three-check wall time. The benchmark records allocations and throughput without imposing a machine-dependent timing assertion on correctness CI.

### Measured warm comparison and stages

[Run 46565991408, attempt 2](https://github.com/Chaebin-Park/naru/actions/runs/46565991408/attempts/2) measured source `c15a6d6f01b87b97d2a7da4ca6680961b1f324fa` on a disposable Linux amd64 runner with an Intel Xeon Platinum 8573C, Go 1.27.4 and Python 3.12.3. The kernel was `7.0.0-1018-aws`; the filesystem was reported as `ext2/ext3` by `stat -f`. Both collectors used the same 10,000 files, 104,857,600 bytes, three checks and 30 measured samples, excluding one warmup each.

| Collector | Median wall seconds | Nearest-rank p95 wall seconds | Maximum waited-child RSS bytes |
| --- | ---: | ---: | ---: |
| Ordinary | 0.756522808 | 0.791554630 | 35,147,776 |
| Reader guarded | 3.356249956 | 3.409046967 | 35,147,776 |

Each guarded sample observed 90,019 permission events. Median service time was 1.009867946 seconds and median readiness-wait time was 2.070404666 seconds. These counters describe collector wall intervals, not additional product CPU time. Ordinary warm p95 met the proposed two-second target on this synthetic workload. This does not guarantee latency on other filesystems, hosts or real projects.

The separate 30-iteration stage benchmarks measured listing at 11,457,086 ns/op (2,814,333 B/op; 30,230 allocations/op) and content/metadata hashing at 199,643,114 ns/op (335,760,791 B/op; 110,007 allocations/op; 525.23 MB/s). Allocated bytes are cumulative allocations, not peak RSS. Stage means are not an additive decomposition of three-check CLI latency.

The binary SHA-256 was `d625205ce3cf89e19fbd92869d53ed02e766c066da86a1688c7059f9725bcf2b`; the shared manifest was `fb32d793820b44f8977385134277d2484f9acc724bc610e5d7fae2c681f020b8`. All 60 rows had matching manifest identity, explicit verified passing status and 10,000 inputs per check. The downloaded synthetic artifact archive had SHA-256 `446e1f7603c31ddb2e67b1e5853a1eebf4e17c879a508579d439961663e34d04`. Artifact retention is 30 days.

Attempt 1 was rejected for an unexpected reader and produced no accepted partial result. Attempt 2 reran the entire comparison on a fresh runner with unchanged reader admission. The older ARM64 guarded warm/cold results below remain historical observations; differing machines and protocols prevent a percentage-speedup claim. No cold-cache measurement was performed in this new comparison.

The synthetic `scripts/measure-status.py` workload supports Linux and macOS. Linux uses `scripts/linux_status_measure.py`; macOS retains `/usr/bin/time -l`. Warm-cache still excludes one warmup; first-run includes exactly one first status after receipt preparation. Preparation reads inputs, so first-run is not cold. All public CLI cold-cache requests still exit 2 before preparation. Controller-only isolated-guest integration is described below; the public CLI does not provide a reset backend.

```sh
go build -o /tmp/naru-measure ./cmd/naru
python3 scripts/measure-status.py /tmp/naru-measure --samples 2 --checks 2 --files 4 --bytes 4096
python3 scripts/measure-status.py /tmp/naru-measure --cache-mode first-run --checks 2 --files 4 --bytes 4096
```

Linux wall time uses monotonic nanoseconds from immediately before child launch through observed `wait4` completion. A 1 ms polling interval allows a 120-second timeout without installing a process-wide signal handler. Launch overhead, scheduling and completion-detection delay are included. Output is collected in temporary files and decoded after timing, avoiding pipe deadlock. This collector adds overhead and does not measure isolated evaluator CPU time.

The controller exclusively reaps its selected child and converts Linux `ru_maxrss` KiB to bytes. This is the kernel's peak accounting for that waited child, which can include inherited/waited-descendant accounting; it is not the sum or simultaneous maximum RSS of a process tree. A lost reaping owner aborts without signaling a potentially reused PID. On timeout/interruption, the controller kills its created process group and reaps the direct child. It is not a sandbox for hostile binaries, detached descendants or uninterruptible kernel waits.

A nonzero/signaled exit, timeout, oversized output, unavailable collector or invalid RSS rejects the run. Status JSON must explicitly report boolean `satisfied: true`, an `unverified` object with `present: false`, and exactly the expected unique check names in `pass` state. JSON/validation errors abort instead of yielding a successful sample. The helper emits its final summary only after all requested samples pass; it does not silently discard failures or retry them.

The result records `collector`, `wall_scope`, `rss_scope`, platform, binary SHA-256, cache label, workload size, warmups and raw sample rows. `go` is the installed measurement-host toolchain version, or null when unavailable; it does not attest the binary's build toolchain. Binary hashing and fixture preparation precede measurement. The prepared workload manifest described below binds samples to observed files. Reader control is optional and described below.

Do not compare these Linux values directly with historical macOS time-wrapper measurements or treat a small smoke as P11's thirty-sample workload. No Linux performance threshold is claimed here. The initial E03a collector was verified on the CI runner. The later isolated-guest reset/status smoke is recorded under E03b-3 below; the earlier standalone reset control is in [NARU-043](linux-cache-probe.md).

## Verification

`TestStatusMeasurementHelper` runs portable label, validation, conversion and reaping-ownership rejection cases. On Linux it also exercises real child success, exit failure, signal death, timeout, oversized output and launch failure. That real-child case is explicitly skipped on other systems. `TestLinuxStatusMeasurementSmoke` builds the current binary and measures warm-cache and first-run with four files, 4096 bytes and two required checks. Linux CI proves its wait4 path; macOS exercises the retained time-l path; Windows skips the smoke because neither RSS collector applies.

The Linux [wait4 manual](https://man7.org/linux/man-pages/man2/wait4.2.html) specifies selected-child resource accounting; [getrusage](https://man7.org/linux/man-pages/man2/getrusage.2.html) documents Linux peak-RSS units and process-tree limitations. Python's [wait4 API](https://docs.python.org/3.9/library/os.html#os.wait4) exposes the returned resource usage. These semantics do not make measurements from different operating systems directly comparable.


## Prepared workload provenance (E03b-1 / NARU-045)

The warm/first-run helper hashes the selected binary before `check`, then captures its SHA-256 again with the prepared synthetic project. A mismatch rejects preparation. The project manifest inventories **every regular file**, including `src` inputs, `.naru/config.yaml`, prepared receipts and other generated evidence; empty files are included. Each entry has a project-relative path, byte size and SHA-256. `provenance.manifest` also records the binary size/digest and schema 1. Its `manifest_sha256` hashes UTF-8 JSON with sorted keys, compact separators and Python's default ASCII escaping. Each accepted `samples_data` row carries that same digest; the existing top-level binary SHA-256 remains.

The POSIX helper requires an owned private project root, owned subdirectories/files without group/other write permission, and regular singly linked files. It rejects leaf symlinks, directory symlinks, FIFOs and other non-regular files. Use an actual binary file rather than a binary symlink; canonicalizing trusted ancestors such as macOS `/tmp` does not resolve the selected leaf. Installed binaries may have a different owner but must also be regular, singly linked and without group/other writers. An unusual permission layout or unsupported descriptor API fails rather than silently removing provenance checks.

After preparation, a pre-sample check compares directory membership and file identity (device/inode, owner/mode, link count, size, mtime and ctime). It enumerates pinned directories and stats paths, but does **not** open/read file content. Reads may update atime, which is deliberately excluded. File content hashes are recomputed after each status, outside its reported wall time; any mismatch rejects the entire run before a JSON summary is printed. This includes a successful status whose input, binary, configuration or receipt changes. Post-sample hashing also warms cache pages, which is compatible with these warm/first-run labels; it cannot be inserted before a future cold sample without another verified reset.

Only directory descriptors remain open between checks, and they are not inherited. Files are hashed one at a time so the 10,000-file workload does not require 10,000 descriptors. Directory/root replacement, file addition/removal/replacement, changed metadata or content, and read/stat failures reject the run. Descriptor cleanup also runs when preparation fails.

The manifest can make output substantially larger than the previous timing summary. Save full JSON if the inventory is needed for later verification; its paths are relative and it contains hashes rather than receipt/log contents. Generated execution IDs/evidence vary across preparations, so a manifest digest is not a cross-run reproducibility claim, a signature, or a build-toolchain attestation. The declared binary SHA-256 identifies bytes observed around preparation and collection, not authenticated build provenance.

This is an observational binding for a controlled synthetic fixture. It does not prevent a hostile same-user/root actor from modifying and restoring files between observations; metadata and content observations are not filesystem snapshots or proof that status saw a single immutable version. The optional E03b-2 guard below checks readers during collection; the E03b-3 controller API below adds ordered guest reset/probe/start evidence. Public CLI `cold-cache` remains rejected before any preparation. Provenance alone enables neither VM reset nor a performance threshold.

`TestStatusProvenanceHelper` runs manifest/digest, metadata-only validation, input/config/receipt/binary mutation, same-content replacement, path/root replacement, unsafe-file, cleanup and bounded-descriptor tests. A fake executable also demonstrates that valid passing status JSON cannot rescue changed inputs/receipts or a binary changed during preparation. POSIX tests run on macOS/Linux and skip on Windows. `TestLinuxStatusMeasurementSmoke` checks actual warm/first-run status output and recomputes the sample's manifest digest. A macOS pass is not native Linux runtime evidence.


## Optional Linux reader guard (E03b-2 / NARU-046)

`--reader-guard` requires Linux, root, permission-capable fanotify and complete
procfs visibility in an already approved isolated environment. Use it only for
this helper's freshly created private synthetic fixture and a trusted binary.
Do not elevate an untrusted executable. Nothing installs privileges or resets
caches. Without the flag, the existing warm/first-run path is unchanged.

```sh
# In the approved isolated Linux environment, with an approved root session:
python3 scripts/measure-status.py /path/to/trusted/naru --reader-guard --files 4 --bytes 4096 --samples 1
```

After preparation and before each timed launch, `ReaderGuard` marks every pinned
fixture directory for direct-child OPEN/ACCESS/OPEN_EXEC permission events, plus
the selected binary itself. Directory marks avoid a mark/descriptor per input.
The guard then examines visible processes' `/proc/<pid>/fd` and `maps` for the
prepared files and binary by device/inode. An existing descriptor or mapping,
restricted procfs, malformed map or inspection error blocks collection. Only
processes/descriptors observed to have disappeared may be skipped. The controller
retains directory descriptors only; subprocesses use `close_fds` and no exported
fixture descriptors. The default fanotify PID mode reports TGID, allowing the
selected Go process's threads without authorizing its child processes.

A fixed `/bin/sh` handoff waits on a pipe before executing the binary with the
same TGID. This lets the collector learn its PID before an executable permission
event can block `Popen`. The synchronous collector owns monitoring and reaping;
there is no separate monitor thread/process whose death could go unnoticed.
Only the selected TGID is allowed during collection. Unexpected readers receive
DENY and invalidate the run. Overflow, malformed/unsupported events, monitor EOF,
read/write/close failures, a short response, an undrained event storm, no observed
permission event, child failure, timeout or terminal queued events invalidate the
run. Event and group descriptors close on error; the collector kills its created
process group and reaps its direct child on monitoring failure or timeout.
No partial successful JSON summary is printed.

Successful output and each sample row record `reader_guard: fanotify-tgid-v1`;
unguarded output records `none`. Wall time and waited-child peak RSS include the
shell handoff and monitoring overhead, so they must not be compared as the same
protocol as historical unguarded measurements. Setup/procfs inspection and
post-sample provenance hashing remain outside reported timing. Marks are removed
before controller hashing to avoid authorizing the controller as a second reader.

This is a controlled measurement protocol, not a security sandbox or an immutable
snapshot. Procfs enumeration is not atomic; hidden namespaces, hostile privileged
processes, transient reads/mappings and file replacement races are outside its
proof. Already opened descriptors/mappings are checked because fanotify alone
cannot revoke mmap access. Other processes must not be allowed to create racing
unobserved access in the isolated environment. Closing a fanotify group can allow
pending permission requests: a rejected sample stays rejected even if such an
open later succeeds. New/replaced files and changed directory membership are
also rejected by post-sample provenance. This guard alone does not guarantee absence of readers before/after the guarded
interval, cache residency or reset/probe/start ordering. Public CLI cold-cache
requests remain rejected; the controller protocol below owns ordered collection.

`TestLinuxReaderGuardHelper` runs portable protocol/failure tests (native wait4
cleanup only on Linux). Privileged kernel acceptance is a separate required Linux
CI step, `python3 -B scripts/test_linux_reader_guard.py --native`, using a test-built
binary via `NARU_READER_TEST_BINARY`. Native mode fails rather than skipping when
Linux/root/support is unavailable. It tests real threaded access, existing fd and
mmap rejection, actual external-reader DENY, timeout/failure recovery and actual
warm/first-run status. Portable mocked events alone do not prove fanotify support.
The [fanotify overview](https://man7.org/linux/man-pages/man7/fanotify.7.html),
[initialization](https://man7.org/linux/man-pages/man2/fanotify_init.2.html) and
[mark API](https://man7.org/linux/man-pages/man2/fanotify_mark.2.html) document
permission replies, TGID reporting, CAP_SYS_ADMIN, mmap limitations and pending
request behavior on group close.


## Controller-only input-cold collection (E03b-3 / NARU-047)

The public CLI still rejects `--cache-mode cold-cache` before preparation. There
is no reset command, JSON attestation, UUID flag or environment-variable unlock.
`scripts/linux_cold_status.py` instead exposes an internal protocol used by an
already host-verified disposable-VM controller. A `GuestSession` requires a live
trusted reset callback, expected boot UUID and controller context. Boot identity,
Linux and root are checked before and during collection; they do **not** prove
host isolation. The module never writes `drop_caches` and cannot decide whether
an arbitrary host is approved. The caller must verify the VM identity/running
state, original stopped, ordinary guest disk, no NIC/share/clipboard redirection
and transferred source/binary hashes before delivering the private reset code.
Do not use Docker Desktop's shared VM, the personal host or a production guest.

The controller calls `measure(args, session)` with cold mode and reader guarding;
an absent/wrong session, disabled guard or reset session on a non-cold mode is
rejected. This Python API is trusted orchestration, not a security boundary
against someone modifying the interpreter or calling arbitrary privileged code.
Cold mode uses zero warmups and repeats the complete reset protocol for **every**
requested sample. Guarded warm mode uses the same wait4 collector and shell
handoff, with exactly one excluded warmup and no reset.

Each cold sample follows this sequence:

1. Open the complete private flat `src` input fixture before reset. Inputs must
   be nonempty. A narrow reader-guard exception permits only the controller's
   exact, non-inherited, read-only prepared input probe descriptors. It does not
   exempt other processes, other descriptors or any existing mappings.
2. Arm the permission guard and observe every prepared input page resident.
   This warm positive control must also be rejected as nonresident.
3. `fsync` the probe descriptors, `sync`, recheck boot/monitor health, then invoke
   the controller's reset callback and require successful return, including its
   write/flush/close completion. A returned claimed-evidence object is rejected.
4. Check prepared metadata without reading content. Require two consecutive
   read-only probes covering every input/page, both with zero resident pages.
5. Unmap/close probe resources, reject queued external reader events, then start
   guarded status collection. At the collector's actual pre-launch timestamp,
   require a nonnegative second-probe-finish → collector-start gap of at most
   **100,000,000 ns (100 ms)**. Negative/excess gaps reject before `Popen`; this
   constant is not a user option. All sync/reset/probe/collection timestamps must
   also be ordered. The bound concerns collector launch, not first input read.
6. Reap successful status, drain the guard, close marks, recheck boot, and require
   every input page resident again after the actual status read. Then validate
   the expected passing check names/boolean `satisfied` and rehash provenance
   outside timing. Only a wholly successful invocation returns summary JSON.

`cache_transition` records scope, boot/controller context, manifest digest,
prepared/first/second/post-status probe snapshots, sync/reset boundaries,
collector boundaries, fixed bound and observed gap. `collection_complete` means
that collection/probes finished, not that later status/provenance validation
passed. The session retains attempted traces on failure; controllers must keep
rejected attempts and exceptions, not silently retry them into success. Every
returned row includes raw parsed status, exit code 0, manifest digest and reader
protocol; Linux rows also include monotonic collector timestamps and observed
permission-event count. Reset/probe work is excluded from reported status time.
Session context can contain private VM identifiers: keep raw results private and
publish only anonymized observations. Boot UUIDs and context are recorded claims
from the trusted controller, not signed attestations.

This protocol establishes **observed guest input-file-page nonresidency before
launch**, not a globally cold application, filesystem metadata, executable,
hypervisor, host or storage cache. Residency is a snapshot; later readahead,
unobserved privileged races and the existing provenance/reader limitations
remain. The 100 ms bound is an acceptance rule, not a performance SLA. Probe
FDs are pinned until the last probe, so the approved guest process needs enough
file descriptors for the workload; exhausting that limit rejects preparation.
Nothing installs tools or changes system limits automatically. Thirty-sample
P11 performance collection is a separate task.

`TestLinuxColdStatusHelper` runs ordering, fixed-gap, callback/boot, bad-residency,
coverage, monitor/provenance and cleanup failure decisions without a real reset.
`TestStatusMeasurementHelper` tests controller-only acceptance, sample/warmup
counts, raw status binding and rejection. Native Linux CI additionally invokes
`test_linux_cold_status.py --native` to exercise actual probe descriptors with the
guard, closing before child reads and rejecting writable/extra descriptors; it
**never resets OS caches**. Actual reset/status acceptance belongs to the
separately controlled isolated guest, not mocked tests or ordinary CI. See
[the probe controls and kernel sources](linux-cache-probe.md) for residency/reset
semantics and snapshot limits.


### Isolated-guest integration smoke (2026-11-10)

The approved disposable ARM64 guest executed source
`763286ec941d2323abb50f4e946ad3db38d8905b` with binary SHA-256
`9aba6ef44629b3b6575142bd7c07d630f81eecafbc52524999eb2f4c24ea95bd`.
The host checked the clone/running state, stopped original, absent NIC and
folder sharing before console delivery. Previously disabled clipboard/USB
redirection remained disabled. No cache reset ran on the host or CI. The
controller checked all 17 transferred file hashes, root/Linux/aarch64, the
observed boot identity and the XFS fixture filesystem before collection.
The guest used Rocky Linux 9.8, kernel `5.14.0-687.12.1.el9_8.aarch64` and
Python 3.9.25; no Go installation was needed. Its native cold-protocol suite
ran eight tests without skips.

The synthetic smoke used four files totaling 1,048,576 bytes, 256 input pages
and two required checks. Both modes used the guarded wait4 collector. Warm
mode excluded one warmup; cold mode used zero warmups and a fresh private
guest reset callback for each sample. No rejected collection was retried.

| Mode | Sample | Status wall seconds | Waited-child peak RSS bytes | Probe-to-start ns | Resident pages: prepared / first / second / post-status |
| --- | --- | --- | --- | --- | --- |
| warm-cache | 1 | 0.106576170 | 11,522,048 | n/a | n/a |
| warm-cache | 2 | 0.105585623 | 11,526,144 | n/a | n/a |
| cold-cache | 1 | 0.131526329 | 11,587,584 | 99,834 | 256 / 0 / 0 / 256 |
| cold-cache | 2 | 0.118943228 | 11,669,504 | 91,334 | 256 / 0 / 0 / 256 |

All four returned rows had exit code 0, `satisfied: true`, 95 observed
permission events and their prepared manifest digest. Both cold gaps were
nonnegative and below the fixed 100,000,000 ns bound. The controller returned
both complete results only after status/provenance validation. Full JSON
results remain in the isolated guest; private host evidence contains console
screenshots of the summaries and result hashes, not exported raw JSON.

This is integration acceptance, not P11's thirty-sample performance result or
an operating-system comparison. It does not establish cold host/storage
caches, an atomic filesystem snapshot or independent physical backing-chain
isolation. The existing observer, provenance and reader limitations apply.

### Controlled synthetic performance (NARU-048)

The isolated ARM64 Rocky Linux 9.8 guest used the same source, binary, kernel,
Python and XFS environment as the integration smoke. Both modes used the
Linux wait4 collector with the fanotify reader guard and the same synthetic
input inventory: 10,000 files totaling 104,857,600 bytes and three required
checks. The guest controller used a process-local soft descriptor limit of
16,384. Warm collection excluded one warmup. Cold collection used zero warmups
and reset guest caches before each sample.

| Mode | Valid samples | Median wall seconds | Nearest-rank p95 wall seconds | Maximum waited-child RSS bytes |
| --- | ---: | ---: | ---: | ---: |
| warm-cache | 30 | 96.703279194 | 97.904902535 | 23,601,152 |
| cold-cache | 30 | 97.198288531 | 98.027843615 | 37,892,096 |

An independent verifier recomputed the statistics from the raw rows and checked
their prepared manifest binding, the matching input inventories and all three
passing checks in each sample. Every cold row had zero resident input pages in
both pre-launch probes and full residency after status. The largest gap from
the second probe to collector start was 5,476,401 ns, within 100,000,000 ns.
Both raw JSON files and their hashes were retained as private guest evidence.
Neither collection rejected a sample.

Warm p95 exceeded the two-second target in this guarded setup. The measured
wall time includes reader-guard polling and event handling. These runs alone
cannot attribute that time to the guard or to status itself. Cold observations
apply to guest input pages. Real-project measurement remains a separate task.

### Public project performance (NARU-050)

The project was a clean, plain-directory archive of this repository at
`8358981238c9db25b76c5f0b13129373273956ab`. Its default code mode used the
existing `fmt`, `vet`, `test`, and `analysis` checks. Those checks ran on
macOS ARM64 with Go 1.27.4. The Linux guest measured `status` against the same
four passing records and independently rehashed the current inputs for each
sample. The union of the four checks covered 210 files totaling 743,527 bytes.
The project source, configuration, records and empty lock files were pinned in
one manifest for both modes. An untimed preparation run created the locks
before the manifest was fixed.

The isolated Linux ARM64 XFS guest used a Go 1.27.4 Linux ARM64 binary
(SHA-256 `e324469e23ca109393b1826dc182d54d9babd33c62e43379c46f363ff3743c91`)
with the same fanotify guard and wait4 collector as the synthetic measurement.
Cold probes covered the union of configured input paths across the project
tree. Warm mode excluded one guarded warmup. Cold mode reset guest caches
per sample with no guarded warmup. Two setup attempts were retained and
excluded after archive permissions and first-run lock creation caused
provenance checks to reject them.

| Mode | Valid samples | Median wall seconds | Nearest-rank p95 wall seconds | Maximum waited-child RSS bytes |
| --- | ---: | ---: | ---: | ---: |
| warm-cache | 30 | 2.096413318 | 2.119485635 | 13,774,848 |
| cold-cache | 30 | 2.083210985 | 2.112144184 | 13,639,680 |

Both pre-launch probes found zero resident input pages for every cold sample,
and every input page was resident after status. The largest second-probe to
collector-start gap was 249,168 ns. The raw rows, manifest and rejected setup
attempts were retained privately. A separate verifier recomputed the table
from those rows.

The synthetic guarded warm p95 missed its two-second target. The public
project run measures a smaller, different input set with actual check
records. Its warm and cold figures describe this run without defining a
real-project or cold latency target. The timed interval includes the reader
guard. Separating guard overhead from status work requires an additional
matched comparison. The cold evidence covers guest input pages only.
