# Native Linux verification

At the v0.3.0 source `54c654b3166491d2fd95b61ea6964d58bf9aa7f5`, [run 45143265100](https://github.com/Chaebin-Park/naru/actions/runs/45143265100) passed both native Ubuntu 24.04 amd64 jobs on 2026-11-23. Each job ran the full application race suite, including the execution and recovery fixtures, with Go 1.23.12 or 1.27.4. This supersedes the earlier emulated-only and incomplete minimum-toolchain evidence. Full Linux ARM64 lifecycle coverage remains unverified.

`linux-verification.yml` runs on main pushes, pull requests, manual dispatch and
scoped `ci/naru-039-*` validation branches. Its Ubuntu 24.04 amd64 matrix tests
Go 1.23.12 and 1.27.4 independently (fail-fast disabled). Actions are SHA-pinned;
permissions are contents:read and checkout credentials are not persisted. The
current 85-minute outer failure bound includes retained verification (1800s),
symlink acceptance (1050s), tool predecessor preparation and acceptance (1950s),
and a 300s validation/artifact margin. It is not an expected runtime. Native
file-binding events, source identity and manifests are retained as CI artifacts.

Each job prepares pinned golangci-lint 2.15.0 and govulncheck 1.9.0 using Go
1.27.4, then selects and asserts its matrix toolchain with GOTOOLCHAIN=local.
`scripts/ci-go-verify.sh` runs fmt, vet, full race tests, Windows/Linux vet,
application build and executable metadata/version checks. A separate injected
failure test verifies that each of the six Go command failures is propagated
unchanged and stops subsequent commands; CI itself fails on a nonzero helper exit.

Finally Go 1.27.4 runs `naru check`, including development analysis that requires
the newer toolchain. That scan is not evidence of Go 1.23 analysis-tool support.
Actual local-remote push tests remain opt-in and excluded. Results cover only the
recorded source/environment. Separate [Windows fixtures](windows-verification.md) and [Linux ARM64 status measurements](linux-status-measurement.md) establish their own narrower runtime evidence.
Tools are installed only in the disposable runner, not on developer machines.

Historical preparation runs: native Go 1.27.3 [42563452238](https://github.com/Chaebin-Park/naru/actions/runs/42563452238)
and minimum Go 1.23.12 [42563978564](https://github.com/Chaebin-Park/naru/actions/runs/42563978564).

## Explicit tool artifact acceptance (NARU-073)

Both matrix jobs fetch full history and prepare the completed NARU-072 binary
once before the full application suite. `scripts/tool_files_manifest.py` verifies
the pinned source/tree, clean build, native target, embedded compiler and SHA-256.
The same identified binary is reused by the full suite, counted acceptance and
later Go 1.27.4 dogfood; a toolchain switch does not relabel its original compiler.

The [manifest](../scripts/tool-files-manifest.json) freezes mandatory cases and
separate filesystem capabilities. Preparation has a 900s total bound and a 600s
build ceiling; required Go tests have a 12m timeout inside 900s, and capabilities
have a 2m timeout inside 150s. Every mandatory case must run and pass without
skips. Capabilities may be unavailable only with their specified diagnostics.
Source or predecessor changes invalidate the result; failed reruns remove both
success summaries. Synthetic validator tests are not native acceptance evidence.
The workflow preserves the symlink acceptance, full race suite and reader checks.
See [the task](tasks/NARU-073.json) for completion state; older runs above do not
establish this feature's native verification.
