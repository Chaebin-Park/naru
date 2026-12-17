# Installation and release preparation

For v0.7.0, see the [upgrade notes](release-notes-v0.7.0.md) and [offline kit procedure](offline-release.md). Release archives use Go 1.27.5. When building from source, use a compiler with current security fixes.

The historical [v0.3.0 release](https://github.com/Chaebin-Park/naru/releases/tag/v0.3.0) provides five platform archives and SHA256SUMS from source `54c654b3166491d2fd95b61ea6964d58bf9aa7f5`. Install it with `go install github.com/Chaebin-Park/naru/cmd/naru@v0.3.0`, or download and verify the archive for your platform. [Release run 45143456328](https://github.com/Chaebin-Park/naru/actions/runs/45143456328) built and verified GitHub/Sigstore provenance for all six assets on 2026-11-23. Follow the [release artifact trust policy](release-trust.md) to bind each artifact to the expected workflow, tag and source. This attestation does not provide OS code signing or notarization. Runtime limits are listed below.

The candidate preparation procedure below is for subsequent builds. It creates no tag or release; publication is a separate approved step.
The historical v0.2.0 verification record remains at the end of this document.

## Candidate preparation

Build on Linux or macOS (amd64 or arm64) with Git, Go 1.23+, Python 3 and a POSIX shell. Set `NARU_RELEASE_GO` to an absolute executable path to select the compiler. Otherwise the scripts resolve Go from PATH at startup. Selection failures stop the build. The candidate contains five binaries, five matching `<binary>.components.json` files, five metadata files and a manifest with 15 entries.

From a clean committed checkout:

```sh
sh scripts/prepare-candidate.sh /tmp/naru-candidate-UNIQUE
cd /tmp/naru-candidate-UNIQUE
shasum -a 256 -c SHA256SUMS
./naru-darwin-arm64 version  # choose the binary for your actual host
```

For an approved release, pass an explicit version as the second argument, for example `sh scripts/prepare-candidate.sh /tmp/naru-v020-UNIQUE v0.2.0`. Only `vMAJOR.MINOR.PATCH` is accepted; `VERSION` records the selected value. Without it the candidate revision label remains the default.

The output directory must be new and absolute. The script refuses a dirty checkout or existing destination. It reads the resolved commit’s exact tree/blob objects into a temporary source directory, bypasses archive attributes and Git replacement objects, rejects symlinks/submodules/non-regular entries, disables ambient Go overlays/workspaces/saved settings and automatic toolchain selection, then builds CGO-disabled macOS arm64/amd64, Linux amd64/arm64 and Windows amd64 executables with the explicit release version or, by default, a `candidate-<revision>` version, records the full source revision, build toolchain and effective source-isolation settings, includes LICENSE, and hashes every artifact/metadata file. These are raw executable candidates, not signed installers. Output stays outside the repository; retain failed preparation output for diagnosis and use a new directory on retry.

A SHA256 sum detects changed bytes; it does not authenticate the publisher. Check the trusted source revision separately. Do not sign, tag, push or publish a release without maintainer approval. The checksum file does not hash itself.

## Build unpublished release archives

From a clean committed checkout with Go and Python 3 on PATH, run:

```sh
python3 scripts/package-release.py /tmp/naru-release-UNIQUE v0.0.0
cd /tmp/naru-release-UNIQUE
shasum -a 256 -c SHA256SUMS
```

Use the intended version in place of the example. The command reuses the
candidate build's source isolation and checks that its exact inventory,
revision, version and checksums agree before creating the output directory.
The destination must be new, absolute and outside the checkout, with an
existing parent directory. The output contains four Unix tarballs, one Windows
ZIP and a checksum manifest. Each archive contains its platform executable and
`LICENSE`, `REVISION`, `VERSION`, `TOOLCHAIN` and `BUILD_SETTINGS`, plus [`GO-COMPONENTS.json`](release-trust.md#go-component-inventory).
The packager builds its inspector from the committed `cmd/releaseinventory/main.go` blob and regenerates the inventory from a private snapshot without launching target binaries. A mismatch stops packaging before output creation. The packager reads back all seven members from each archive before writing the five archive hashes.
If packaging fails after creating the directory, keep it for diagnosis and
retry with a new path. These archives share the recorded source commit.
Bitwise reproducibility across independent builds has not been verified.

## Isolated installation smoke

Copy the host candidate into a temporary `bin/naru`, add that directory to a command-scoped PATH, and create a separate synthetic Go module with a passing test. In that module, verify:

1. `naru version` reports the candidate revision.
2. `naru init` exits 0; a second init refuses overwrite (64).
3. `naru status` exits 1 with missing evidence.
4. `naru check` exits 0; `naru status --json` is satisfied and `naru gate pre-push` exits 0.
5. Change a declared input. Status and pre-push exit 1 until a successful recheck.
6. Make the test fail. Check exits 1 and status cannot reuse old passing evidence.
7. Restore the test and recheck; status returns 0.

This uses a temporary installation only. No shell profile, global binary directory or real repository hook is changed. Actual `git push` integration is a separate opt-in test.

## Platform and shell contract

Reviewed on 2026-12-01. The bilingual user-facing matrix is in the [English](../README.md#downloads-and-support) and [Korean](../README.ko.md#다운로드와-지원-범위) guides. Filesystem coverage is limited to recorded local fixtures. XFS is recorded for the isolated Linux ARM64 experiment. Other filesystem types and network filesystems have not been separately qualified.

| Target | Current evidence | Support boundary |
| --- | --- | --- |
| macOS arm64 | Native full checks and temporary candidate smoke | Requires POSIX `sh` and project-specific tools |
| Linux amd64 | [Native Linux CI](linux-verification.md) on the supported Go matrix and Web CI | CI evidence covers the recorded jobs and toolchains |
| Linux arm64 | Cross-build plus isolated native status measurements on a naru checkout | Measurement covers the recorded status workload only |
| macOS amd64 | Candidate cross-build only | Runtime not verified |
| Windows amd64 | Native Go 1.23.12 vet, CLI paths, cancellation/timeout recovery, same-check ownership and actual local pre-push; [runs and matrices](windows-verification.md) | Requires POSIX shell; descendants can survive cancellation/timeout and require inspected manual recovery; keyboard Ctrl-C unverified |

See [reliability measurements and lifecycle limits](reliability-performance.md) and [remote CI evidence](ci-smoke.md). Cross-build success never implies runtime support. Tools/SDKs for Android, Web and Spring Boot packs are separate prerequisites; NARU does not install them.

### Windows path acceptance

The native Windows path workflow uses `windows-2025`, Go 1.23.12 and the
runner's Git for Windows POSIX shell. It records the actual OS, Go, Git and
shell versions, runs native vet and executes `TestCLIPathLifecycle` without
skipping Windows. Each fixture copies the executable into a path with spaces
or Korean text, runs version/init and checks missing/pass/stale/fail/recovery
through new CLI processes. It asserts exactly two declared input files and
proves that changes outside those inputs do not invalidate a pass.

Run `go test -count=1 -v ./internal/cli -run '^TestCLIPathLifecycle$'` with
`sh`, Git and Go on PATH. A successful run is bounded path/lifecycle evidence;
it does not establish full pack support or automatic process-tree cleanup.
Separate [cancellation and local push fixtures](windows-verification.md#native-cancellation-and-recovery-evidence)
record the bounded native recovery and hook evidence.
The [first actual Windows run and result matrix](windows-verification.md) passed
on 2026-11-09. These results concern a source-built executable copied to the
fixture paths, not a published archive installer or global PATH installation.

## Upgrade and migration

Back up configuration and any reviewed baseline before upgrading. Read [execution records](execution-records.md), [common reports](common-report.md), [relay](relay.md) and [baseline approval](baselines.md). Do not hand-edit evidence to obtain a pass.

- Rerun checks after changing the binary or check definitions. Legacy execution records may remain readable without being sufficient current evidence; interrupted owners require the documented recovery procedure.
- The post-v0.3.0 definition format includes normalized effective timeouts. Pre-change check, relay and surface evidence no longer matches, including with an unchanged default timeout. Refresh it through the normal workflows; no receipt rewrite is a migration. Durations below 1ms are rejected during config validation.
- Baseline snapshots without approval metadata do not establish an approved unchanged contract. Rebuild, inspect the diff and use interactive `baseline approve` where appropriate.
- Existing modes keep their check requirements. Add `mode_surfaces` or `mode_policy` explicitly only when those requirements are intended; missing/stale/busy evidence blocks selected modes.
- Check-only status JSON remains schema 2. Extended reports use schema 3. Consumers must inspect the schema and handle additional requirement rows; `--markdown` and `--json` are mutually exclusive.
- Relay success remains human-relayed evidence with validity limits. CI executes independently; do not migrate local receipts into CI as a substitute.
- Compare English/Korean README instructions and review the target version’s changelog before distribution. Existing generated hook configuration is not silently replaced by a binary upgrade.

## Publication review checklist

Before asking to publish, record source revision, toolchain, artifact hashes, runtime results and missing platforms; inspect the candidate file list and public diff for credentials, private paths and company/project identifiers. Candidates contain binaries, LICENSE, revision/toolchain/build-settings metadata and checksums only: no receipts, logs, private planning, diagram sources or workspace files. Review binary build metadata as well as source paths (`-trimpath` reduces local-path disclosure but is not a general secret scanner).

MVP acceptance and independent review are tracked separately in NARU-022. Candidate preparation is not permission to publish or evidence that all acceptance conditions have passed.

## Observed candidate verification (2026-11-06)

Source `089cbd36dcb10c1e335f0e22ed64cd5698c03a40`, Go 1.27.3, `candidate-089cbd36dcb1`: all five target builds completed and every manifest entry verified. The native macOS arm64 temporary installation passed all 13 CLI invocations in the smoke sequence above, including missing/stale/failed blocking and successful restoration. Existing output and a destination inside the source checkout were rejected without replacement/creation. This is a local source candidate, not a published module or release.

`go version -m` reported the expected revision, `vcs.modified=false`, CGO disabled and `-trimpath=true`. All five binary byte streams were scanned for the known local account/vault path prefixes with no matches. Candidate contents were limited to the documented files. This bounded check is not a general proof that arbitrary future source cannot contain secrets; review the public diff before each release.

Verified manifest:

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

Subsequent documentation/task-metadata commits do not retroactively change this candidate's source revision. Prepare and verify a new candidate if its source changes.

## Independent review correction

NARU-022 independent code and architecture reviews identified that the original preparation script built the live checkout: ignored Go source or an ambient overlay could enter a revision-labeled candidate. The ignored-source regression was reproduced before the fix (the candidate printed the injected marker). Exact tree/blob export and explicit Go environment isolation now prevent that input substitution. The source-isolation tests in `python3 scripts/test_prepare_candidate.py` verify ignored-source exclusion, ambient override isolation, a valid replacement overlay, attribute-driven source omission, Git replacement objects and a live edit after snapshot capture. All passed after the fix; attribute-driven omission was also reproduced before the follow-up correction. The historical candidate above was not proven contaminated, but is superseded for publication readiness by the corrected preparation workflow. New candidates have `BUILD_SETTINGS`; their isolated build deliberately disables VCS auto-detection and binds the version/REVISION to the exported commit.

## Published v0.2.0 verification

On 2026-11-06, source `87b6f10747cbd3804bcd89ae8f83c6b8b5474783` was published as v0.2.0 after full code-v1 verification. Five platform archives and SHA256SUMS were uploaded; all six remote asset digests matched local files. The public macOS arm64 archive was downloaded again, its checksum verified, and its executable reported `naru v0.2.0`. The native temporary-install lifecycle passed all 13 invocations. All eight preparation regressions, including explicit and invalid release-version cases, passed. Source CI and the subsequent task-completion commit CI succeeded. See the NARU-035 ledger for the implementation and completion boundary. This does not extend the platform support table above.
