# Installation and release preparation

For v0.8.0, see the [upgrade notes](release-notes-v0.8.0.md) and [offline kit procedure](offline-release.md). Release archives use Go 1.27.5. When building from source, use a Go compiler with current security fixes.

The historical [v0.3.0 release](https://github.com/Chaebin-Park/naru/releases/tag/v0.3.0) provides five platform archives and `SHA256SUMS` built from source `54c654b3166491d2fd95b61ea6964d58bf9aa7f5`. You can install it with `go install github.com/Chaebin-Park/naru/cmd/naru@v0.3.0` or download and verify the archive for your platform. [Release run 45143456328](https://github.com/Chaebin-Park/naru/actions/runs/45143456328) built and verified GitHub/Sigstore provenance for all six assets on 2026-11-23. Follow the [release artifact trust policy](release-trust.md) to bind each artifact to the expected workflow, tag and source. Attestation does not provide OS code signing or notarization.

The procedures below prepare unpublished candidates and release archives for subsequent builds without creating tags or publishing a release. Publication is a separate approved step. The historical v0.2.0 verification record remains at the end of this guide.

## Candidate preparation

Build on Linux or macOS (`amd64` or `arm64`) with Git, Go 1.23+, Python 3 and a POSIX shell. Set `NARU_RELEASE_GO` to an absolute executable path to pick a specific Go compiler, or let the scripts resolve `go` from `PATH` at startup. Any compiler selection failure stops the build.

From a clean committed checkout, run these commands to build and verify a candidate.

```sh
sh scripts/prepare-candidate.sh /tmp/naru-candidate-UNIQUE
cd /tmp/naru-candidate-UNIQUE
shasum -a 256 -c SHA256SUMS
./naru-darwin-arm64 version  # choose the binary for your actual host
```

For an approved release, pass the explicit version as the second argument, such as `sh scripts/prepare-candidate.sh /tmp/naru-v020-UNIQUE v0.2.0`. Only `vMAJOR.MINOR.PATCH` is accepted, and `VERSION` records that value. Omitting it uses the default `candidate-<revision>` label.

### Isolation and output rules

- The output directory must be new, absolute and outside the repository. The script refuses a dirty checkout or an existing destination. If preparation fails, keep the output directory for diagnosis and choose a new path on retry.
- Source isolation reads the resolved commit's exact tree and blob objects into a temporary directory, bypasses archive attributes and Git replacement objects, and rejects symlinks, submodules and non-regular entries.
- Build isolation disables ambient Go overlays, workspaces, saved settings and automatic toolchain selection, then compiles CGO-disabled binaries for macOS (`arm64`, `amd64`), Linux (`amd64`, `arm64`) and Windows (`amd64`).
- The output contains five raw executables, five matching `<binary>.components.json` files, five metadata files (`LICENSE`, `REVISION`, `VERSION`, `TOOLCHAIN`, `BUILD_SETTINGS`) and a `SHA256SUMS` manifest with 15 entries. These are raw executable candidates without OS installer signing.
- A SHA-256 sum detects changed bytes without authenticating the publisher, and `SHA256SUMS` does not hash itself. Verify the trusted source revision separately, and never sign, tag, push or publish without maintainer approval.

## Build unpublished release archives

From a clean committed checkout with Go and Python 3 on `PATH`, run the packager with your intended version in place of `v0.0.0`.

```sh
python3 scripts/package-release.py /tmp/naru-release-UNIQUE v0.0.0
cd /tmp/naru-release-UNIQUE
shasum -a 256 -c SHA256SUMS
```

The destination must be new, absolute and outside the checkout, with an existing parent directory. If packaging fails after creating the directory, retain it for diagnosis and retry with a new path.

- The packager reuses the candidate build's source isolation and verifies that its exact inventory, revision, version and checksums agree before creating the output directory.
- Output consists of four Unix tarballs, one Windows ZIP and `SHA256SUMS`. Each archive contains seven files (its platform executable, `LICENSE`, `REVISION`, `VERSION`, `TOOLCHAIN`, `BUILD_SETTINGS` and [`GO-COMPONENTS.json`](release-trust.md#go-component-inventory)).
- The packager builds its inventory inspector from the committed `cmd/releaseinventory/main.go` blob and regenerates each inventory from a private snapshot without launching target binaries. Any mismatch stops packaging before creating output.
- All seven members are read back from each archive before writing the five archive hashes.
- The archives share the recorded source commit, while bitwise reproducibility across independent builds remains unverified.

## Isolated installation smoke

Copy the host candidate into a temporary `bin/naru`, prepend that directory to a command-scoped `PATH`, and create a separate synthetic Go module with a passing test. Run through this lifecycle in that module.

1. `naru version` reports the candidate revision.
2. `naru init` exits `0`, and a second `naru init` refuses to overwrite with exit `64`.
3. `naru status` exits `1` with missing evidence.
4. `naru check` exits `0`, `naru status --json` reports satisfied, and `naru gate pre-push` exits `0`.
5. Edit a declared input and confirm `naru status` and `naru gate pre-push` exit `1` until a passing recheck.
6. Break the test and confirm `naru check` exits `1` while `naru status` refuses to reuse earlier passing evidence.
7. Restore the test, run `naru check`, and confirm `naru status` returns `0`.

This check uses a temporary installation only and changes no shell profile, global binary directory or real repository hook. Actual `git push` integration is covered by a separate opt-in test.

## Platform and shell contract

Reviewed on 2026-12-01. See the user-facing matrices in the [English](../README.md#downloads-and-support) and [Korean](../README.ko.md#다운로드와-지원-범위) guides. Filesystem coverage is limited to recorded local fixtures. XFS is recorded for the isolated Linux ARM64 experiment, while other filesystem types and network filesystems have not been separately qualified.

| Target | Current evidence | Support boundary |
| --- | --- | --- |
| macOS arm64 | Native full checks and temporary candidate smoke | Requires POSIX `sh` and project-specific tools |
| Linux amd64 | [Native Linux CI](linux-verification.md) on the supported Go matrix and Web CI | CI evidence covers the recorded jobs and toolchains |
| Linux arm64 | Cross-build plus isolated native status measurements on a naru checkout | Measurement covers the recorded status workload only |
| macOS amd64 | Candidate cross-build only | Runtime not verified |
| Windows amd64 | Native Go 1.23.12 vet, CLI paths, cancellation/timeout recovery, same-check ownership and actual local pre-push ([runs and matrices](windows-verification.md)) | Requires POSIX shell. Descendants can survive cancellation or timeout and require inspected manual recovery. Keyboard Ctrl-C is unverified. |

See [reliability measurements and lifecycle limits](reliability-performance.md) and [remote CI evidence](ci-smoke.md). Cross-build success never implies runtime support. Tools and SDKs for Android, Web and Spring Boot packs are separate prerequisites that naru does not install.

### Windows path acceptance

The native Windows path workflow runs on `windows-2025` with Go 1.23.12 and Git for Windows POSIX `sh`. It records the actual OS, Go, Git and shell versions, runs native `go vet`, and runs `TestCLIPathLifecycle` without skipping Windows. Each fixture copies the binary into paths containing spaces or Korean text, executes `version` and `init`, and verifies missing, pass, stale, fail and recovery across fresh CLI processes. It asserts two declared input files and confirms that edits outside declared inputs leave a pass valid.

Run `go test -count=1 -v ./internal/cli -run '^TestCLIPathLifecycle$'` with `sh`, Git and Go on `PATH`. A passing run provides bounded path and lifecycle evidence without establishing full pack support or automatic process-tree cleanup. Separate [cancellation and local push fixtures](windows-verification.md#native-cancellation-and-recovery-evidence) record native recovery and hook evidence. The [first actual Windows run and result matrix](windows-verification.md) passed on 2026-11-09 against a source-built executable copied into fixture paths, which differs from a published archive installer or global `PATH` install.

## Upgrade and migration

Back up your configuration and any reviewed baseline before upgrading. Review [execution records](execution-records.md), [common reports](common-report.md), [relay](relay.md) and [baseline approval](baselines.md). Never hand-edit evidence to make a check pass.

- Rerun checks after changing the binary or check definitions. Legacy execution records can stay readable without providing current evidence, and interrupted owners require the documented manual recovery procedure.
- Post-v0.3.0 definitions include normalized effective timeouts, so earlier check, relay and surface evidence no longer matches even when the default timeout is unchanged. Refresh evidence through normal workflows because receipt rewrites are not a valid migration. Config validation rejects timeouts below 1ms.
- Baseline snapshots without approval metadata do not establish an approved unchanged contract. Re-extract, inspect the diff and run interactive `baseline approve` where appropriate.
- Existing modes keep their check requirements. Add `mode_surfaces` or `mode_policy` only when intended because missing, stale or busy evidence blocks those modes.
- Check-only status JSON stays on schema 2, while extended reports use schema 3. Consumers must inspect the schema version and handle additional requirement rows. `--markdown` and `--json` are mutually exclusive.
- Relay success remains `human-relayed` evidence with validity limits. CI runs independently, so never copy local receipts into CI as a substitute.
- Check both English and Korean README instructions and the target version's changelog before distribution. Upgrading the binary never silently replaces existing generated hooks.

## Publication review checklist

Before requesting approval to publish, complete every item below.

- Record the source revision, toolchain, artifact hashes, runtime verification results and any unverified platforms.
- Inspect the candidate file list and public diff for credentials, private paths and company or project identifiers.
- Confirm that candidates contain only binaries, `LICENSE`, revision/toolchain/build-settings metadata and checksums, with no receipts, logs, private planning, diagram sources or workspace files.
- Review binary build metadata alongside source paths. `-trimpath` reduces local-path disclosure without acting as a general secret scanner.

MVP acceptance and independent review are tracked separately in NARU-022. Candidate preparation grants no permission to publish and does not certify that all acceptance conditions have passed.

## Observed candidate verification (2026-11-06)

At source `089cbd36dcb10c1e335f0e22ed64cd5698c03a40` with Go 1.27.3 (`candidate-089cbd36dcb1`), all five target builds completed and every manifest entry verified. The native macOS arm64 temporary installation passed all 13 CLI invocations in the smoke sequence above, including missing, stale and failed blocking plus recovery. Existing output directories and destinations inside the source checkout were rejected without modifying or creating files. This record covers a local source candidate without publishing a module or release.

`go version -m` reported the expected revision, `vcs.modified=false`, CGO disabled and `-trimpath=true`. Scanning all five binary byte streams for known local account and vault path prefixes found no matches, and candidate contents matched the documented file list. Because that bounded scan cannot prove arbitrary future source is free of secrets, review the public diff before every release.

Verified manifest from that candidate run.

```text
21cbeae17f6e942ad57b057897c1d33ed847976e8610db6300d7257bebe0576e  LICENSE
58a4f6f6ddf4e2e8cbd8448075a8a5c12b1f9b50c426834a8191bce9bd84b059  REVISION
70f94d37a097ca424ec1a1c0d5a81288ec60b4ceeae67edc3a75aeb6ce378600  TOOLCHAIN
7bdc10c2cf718a9635e980249b6371bd4dffd726d942ddefd6d484be81044010  naru-darwin-amd64
c18e111e101a2f3f077a2a67ac16c3326d7f0f4cddbf647c0915fc220b42c2de  naru-darwin-arm64
f87c1e3863e10e8f34b8c6169e95eb01bacaad840eb988c3f3f1b4e90e810aae  naru-linux-amd64
2f0afe18173af3c543d2ec4bff7ae374dd0bf428b9cfe0ca9e7038d9d23ee5a0  naru-linux-arm64
a160c72c9983d08a9daba1005d7383643406e1142949f2545d425f5871eee29e  naru-windows-amd64.exe
```

Later documentation or task-metadata commits do not retroactively alter this candidate's source revision. Prepare and verify a new candidate whenever source changes.

## Independent review correction

NARU-022 independent code and architecture reviews found that the original preparation script built from the live checkout, allowing ignored Go files or an ambient overlay to enter a revision-labeled candidate. Reproducing the ignored-source regression before the fix confirmed that the built candidate printed an injected marker.

Exact tree/blob export and explicit Go environment isolation now block that input substitution. The regression suite in `python3 scripts/test_prepare_candidate.py` covers ignored-source exclusion, ambient override isolation, a valid replacement overlay, attribute-driven source omission, Git replacement objects and a live edit after snapshot capture. All tests passed after the fix, and attribute-driven omission was also reproduced before its follow-up correction.

The historical candidate above was never proven contaminated, yet the corrected preparation workflow supersedes it for publication readiness. New candidates include `BUILD_SETTINGS`, and their isolated build disables VCS auto-detection while binding `VERSION` and `REVISION` to the exported commit.

## Published v0.2.0 verification

On 2026-11-06, source `87b6f10747cbd3804bcd89ae8f83c6b8b5474783` was published as v0.2.0 after full `code-v1` verification. Five platform archives and `SHA256SUMS` were uploaded, and all six remote asset digests matched local files. Re-downloading the public macOS arm64 archive verified its checksum, its executable printed `naru v0.2.0`, and the native temporary-install lifecycle passed all 13 invocations. All eight preparation regressions (including explicit and invalid release-version cases) passed, along with source CI and the subsequent task-completion commit CI. See the NARU-035 ledger for the implementation and completion boundary. This record does not expand the platform support table above.
