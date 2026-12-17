# Native Linux verification

This record summarizes native Linux amd64 CI verification and explicit tool-artifact acceptance.

## Summary

| Aspect | Detail |
| --- | --- |
| Verified baseline | On 2026-11-23, [run 45143265100](https://github.com/Chaebin-Park/naru/actions/runs/45143265100) passed both native Ubuntu 24.04 amd64 jobs at v0.3.0 source `54c654b3166491d2fd95b61ea6964d58bf9aa7f5` using Go 1.23.12 and Go 1.27.4. |
| Current CI matrix | `.github/workflows/linux-verification.yml` tests Ubuntu 24.04 amd64 on Go 1.23.12 and Go 1.27.5 with `GOTOOLCHAIN=local` and `fail-fast: false`. |
| Limitations | Covers recorded Ubuntu 24.04 amd64 jobs and toolchains only. Full Linux ARM64 lifecycle coverage remains unverified, Go 1.27.5 `naru check` analysis does not prove Go 1.23 analysis-tool support, and local-remote push tests stay opt-in and excluded. |

The v0.3.0 run above ran the full application `-race` suite (including execution and recovery fixtures) on both Go 1.23.12 and Go 1.27.4, superseding earlier emulated-only and incomplete minimum-toolchain evidence. Earlier preparation runs are archived at Go 1.27.3 ([42563452238](https://github.com/Chaebin-Park/naru/actions/runs/42563452238)) and Go 1.23.12 ([42563978564](https://github.com/Chaebin-Park/naru/actions/runs/42563978564)).

## Workflow scope and timeout bounds

`linux-verification.yml` triggers on `main` pushes, pull requests, manual dispatch and scoped `ci/naru-039-*` branches. Actions are pinned by full commit SHA, permissions stay at `contents: read`, and checkout credentials are never persisted. Tools install only inside the disposable runner.

Each matrix job executes four stages.

1. Prepare pinned `golangci-lint` 2.15.0 and `govulncheck` 1.9.0 using Go 1.27.5, then switch to and assert the matrix toolchain with `GOTOOLCHAIN=local`.
2. Run `scripts/ci-go-verify.sh` covering `gofmt`, `go vet`, the full `-race` test suite, Windows and Linux cross-vet, binary build and executable metadata/version checks. A separate injected-failure test confirms each of the six Go command failures propagates unchanged and stops later commands, failing CI on any nonzero helper exit.
3. Run native file-binding acceptance suites and retain raw events, source identity and manifests as CI artifacts.
4. On Go 1.27.5, run `naru check` including development analysis (which requires the newer toolchain and does not prove Go 1.23 analysis-tool support).

| Job budget component | Ceiling |
| --- | --- |
| Outer workflow failure bound | 85 minutes (failure bound, not expected runtime) |
| Retained verification | 1800s |
| Symlink acceptance | 1050s |
| Tool predecessor preparation and acceptance | 1950s |
| Validation and artifact margin | 300s |

Results apply only to the recorded source and environment. Separate [Windows fixtures](windows-verification.md) and [Linux ARM64 status measurements](linux-status-measurement.md) document their own narrower runtime boundaries.

## Explicit tool artifact acceptance (NARU-073)

Both matrix jobs fetch full Git history and build the completed NARU-072 predecessor binary once before running the full application suite. `scripts/tool_files_manifest.py` verifies its pinned source commit and tree, clean build, native target, embedded compiler and SHA-256. The full suite, counted acceptance and Go 1.27.5 dogfood all reuse that verified binary without relabeling its original compiler when switching toolchains.

The [tool files manifest](../scripts/tool-files-manifest.json) freezes mandatory test cases and separate filesystem capability probes.

- Predecessor preparation has a 900s total bound with a 600s build ceiling.
- Mandatory Go tests run under a 12-minute timeout inside a 900s step bound, and every mandatory case must execute and pass with zero skips.
- Capability probes run under a 2-minute timeout inside a 150s step bound, and may report unavailable only with their specified diagnostics.
- Source or predecessor changes invalidate prior results, failed reruns delete both success summaries, and synthetic validator tests never substitute for native acceptance.

The workflow keeps symlink acceptance, the full `-race` suite and reader checks intact. See [NARU-073](tasks/NARU-073.json) for completion state because older Linux runs above do not certify this feature.
