# Native Linux verification

At the v0.3.0 source `54c654b3166491d2fd95b61ea6964d58bf9aa7f5`, [run 45143265100](https://github.com/Chaebin-Park/naru/actions/runs/45143265100) passed both native Ubuntu 24.04 amd64 jobs on 2026-11-23. Each job ran the full application race suite, including the execution and recovery fixtures, with Go 1.23.12 or 1.27.4. This supersedes the earlier emulated-only and incomplete minimum-toolchain evidence. Full Linux ARM64 lifecycle coverage remains unverified.

`linux-verification.yml` runs on main pushes, pull requests, manual dispatch and
scoped `ci/naru-039-*` validation branches. Its Ubuntu 24.04 amd64 matrix tests
Go 1.23.12 and 1.27.4 independently (fail-fast disabled). Actions are SHA-pinned;
permissions are contents:read, checkout credentials are not persisted, timeout is
30 minutes and no logs or receipts are uploaded as artifacts.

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
