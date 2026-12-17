# Linux input-page residency experiment

NARU-043 introduces `scripts/linux_cache_probe.py`, a read-only helper for observing Linux input-page residency. It does not change `naru` CLI commands or unlock `--cache-mode cold-cache` in `scripts/measure-status.py`.

## Summary

| Aspect | Detail |
| --- | --- |
| Conclusion | On 2026-11-10, the isolated-guest control verified `257/257` resident pages after preparation, `0/257` on two consecutive post-reset read-only probes, and `257/257` after content-verified re-read with zero cleanup errors. |
| Tested environment | Disposable Rocky Linux 9.8 aarch64 VM, kernel `5.14.0-687.12.1.el9_8.aarch64`, Python 3.9.25, XFS, one synthetic `1,048,577`-byte file (`257` pages). |
| Limitations | Point-in-time guest RAM page-cache control only. Establishes no status latency, no 30-sample benchmark, and no cold host, hypervisor or storage-controller caches. Public CLI `cold-cache` stays blocked. |

## Read-only probe design

`Fixture` pins a private, owner-only flat directory and nonempty, singly linked regular files before reset, using open file descriptors plus `device`, `inode`, `owner`, `mode`, `link-count`, `size`, `mtime` and `ctime` to bind repeated probes. File-set changes, replacements, symlinks, unexpected ownership, group/other-writable files and mid-probe mutations all fail. Preparation must compute content hashes before reset because this helper deliberately skips reading file bytes during snapshots. It provides neither an atomic filesystem snapshot nor defense against a hostile same-user process.

On Linux, `resident_pages` maps each file with `PROT_READ | MAP_SHARED` without `MAP_POPULATE` or byte reads, queries `mincore`, and unmaps immediately. Unsupported platforms, `mmap`/`mincore`/`munmap` errors, impossible page counts and invalid residency values raise errors. Snapshots record total pages, resident pages and monotonic start/end timestamps. `require_nonresident` rejects empty, partial or resident snapshots without turning zero residency into a performance claim.

Run the POSIX rejection suite on Linux or macOS.

```sh
python3 -B scripts/test_linux_cache_probe.py
go test ./internal/cli -run '^TestLinuxCacheProbeHelper$' -count=1
```

Windows skips these tests because they require POSIX descriptor and permission semantics. Mocked probe tests verify rejection logic (zero/partial residency, bad counts, missing probes, unsafe types/ownership, replacement/mutation and unsupported OS) rather than Linux kernel behavior. The helper contains no cache-reset CLI, privileged subprocess or `/proc/sys/vm/drop_caches` write.

## Separate isolated-guest control

Real reset trials require a separately controlled disposable Linux VM. Before issuing commands, the host controller confirms the clone identity and running state, absent NIC and absent folder sharing, while the operator confirms disabled clipboard and USB redirection. Neither guest root access nor a user-supplied UUID proves isolation. Never run cache resets on a personal host, Docker Desktop's shared Linux VM or a production guest.

The controller creates a synthetic file on the guest's ordinary disk filesystem, records its content hash, opens `Fixture` before reset, and executes five steps.

1. Observe all pages resident after preparation and confirm the warm snapshot fails `require_nonresident`.
2. Call `fsync` on fixture descriptors, run `sync`, and write `1` to drop clean page cache inside that verified guest only, aborting on any open/write/close error.
3. Run two consecutive read-only probes requiring zero resident pages on both, verifying the probe itself does not fault input pages back into RAM.
4. Re-read and verify the synthetic bytes, then require all pages resident again so an always-zero probe cannot pass.
5. Save kernel, boot ID, helper SHA-256, content hash, reset timing and raw snapshots privately, then delete the temporary fixture without committing guest IDs or private paths.

No retry silently turns a failed reset or partial residency into a pass. Zero residency after reset also rules out dirty input pages at that instant, though guest-wide dirty-page counters are not reported separately and no status timing or 30-sample benchmark is collected here.

`mincore` reports a point-in-time snapshot that other readers, readahead or later I/O can alter immediately, so two zero probes act as a negative control rather than proof against intervening or future readers. The [controller-only status protocol](linux-status-measurement.md#controller-only-input-cold-collection-e03b-3--naru-047) binds input identities, reader control and the fixed probe-to-start ceiling while keeping actual resets restricted to a host-verified isolated guest and leaving public CLI cold requests blocked. Guest RAM page residency says nothing about host, hypervisor or storage-controller caches.

## Observed guest control (2026-11-10)

On 2026-11-10, the isolated Rocky Linux 9.8 aarch64 guest (`5.14.0-687.12.1.el9_8.aarch64`, Python 3.9.25, XFS) ran the controller over one synthetic `1,048,577`-byte file (`257` pages). Controller length and SHA-256 were verified after console transfer and rechecked before reset (an earlier corrupted transfer failed decoding and was excluded).

| Observation | Resident / total pages |
| --- | --- |
| Prepared warm input | 257 / 257 |
| First probe after guest sync/reset | 0 / 257 |
| Second probe without reading input | 0 / 257 |
| Content-verified re-read | 257 / 257 |

Every assertion passed and the console exited cleanly. The tested helper had SHA-256 `a51ee10832ab609d60aa6e1c45b276a14188154bcdf1105f5a1ed474400bd5ef`. Raw guest JSON, boot ID and console screenshots remain private because these results were read from the console rather than exported as raw JSON or gathered by portable tests. The original VM stayed stopped, and the clone API plus clone-specific runtime disk path established the selected guest without directly inspecting the original disk hash or backing chain. This single synthetic control establishes no status benchmark or cold-performance claim, and E03 builds measurement ordering and reader controls on top of it before P11 warm/cold sampling.

## Sources

The Linux [mincore manual](https://man7.org/linux/man-pages/man2/mincore.2.html) documents residency bitmaps and snapshot limits, and the kernel's [drop_caches documentation](https://docs.kernel.org/admin-guide/sysctl/vm.html#drop-caches) separates page-cache eviction from inode/dentry reclamation, explains dirty data and `sync`, and warns of system-wide impacts. Those kernel semantics motivate the isolated-guest boundary without certifying this controller or any specific run.
