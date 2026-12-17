# Android pack verification

NARU-016 verifies the synthetic Java app and library in `examples/android` through `packs/android`. This is bounded example evidence and does not establish general Android application or runtime compatibility.

## Summary

| Aspect | Detail |
| --- | --- |
| Conclusion | Clean export completed 52 tasks in 7 seconds (9,478-byte debug APK), all 37 disposable CLI smoke commands/approvals passed, and a NARU-017 follow-up fixed ancestor-symlink validation across 13 adapter fixtures and a fresh `contracts` run. |
| Tested environment | Go 1.27.3 on macOS, JDK 17.0.19, Gradle 8.11.1, AGP 8.9.2, Android SDK Platform 35 and Build Tools 35.0.0. |
| Limitations | Debug variant and pinned tool versions only. Linux/Windows runtimes, Go 1.23, emulators/devices, release signing, composite builds, arbitrary layouts, other AGP versions and opt-in Git push tests were not run. |

## Environment and provenance

Implementation and smoke runs used existing local tools per process (Go 1.27.3 on macOS, JDK 17.0.19, Gradle 8.11.1, AGP 8.9.2, SDK Platform 35 and Build Tools 35.0.0) without system installs, SDK license acceptance, emulator/device execution or global config edits. Automatic SDK installation stayed disabled, while Gradle could fetch pinned plugin dependencies.

Testing ran against a temporary copy of the worktree based on `af85985` rather than a released binary or clean revision. Local logs preserve source hashes, commands, tool metadata and artifact hashes, while the task ledger binds the final implementation commit and isolated repository verification. Runtime sources must match the tested copy before task closure.

The final exporter command ran `clean :app:assembleDebug :app:exportNaruDebug` with a fresh output directory and request ID, completing 52 tasks in 7 seconds and writing a 9,478-byte debug APK, provider-backed merged manifest and matching SHA-256 export envelope. Both the app root and local library reported `module_origin: resolution` at version `1.0.0`. Earlier runs caught AGP script-classloader and Gradle task-access issues that were fixed before the final run.

## Actual CLI smoke

The disposable smoke ran 37 recorded commands and approvals against the existing relay-era NARU binary because NARU-016 made no Go production changes. After restoration, every copied runtime source matched the final worktree aside from later pack README activation notes.

| Scenario | Observed result |
| --- | --- |
| Real clean assembly and export | APK and both fresh intermediate files present, exit `0` |
| Initial manifest and dependency candidates | Extract `0`, missing-baseline diff `1`, explicit terminal approval `0` |
| Repeat fresh builds | Both diffs unchanged, exit `0` |
| Library `INTERNET` permission changed to `ACCESS_NETWORK_STATE` | Expected removal and addition, diff `1`, restored diff `0` |
| `MainActivity` `exported` changed from `true` to `false` | Modified component, diff `1`, restored diff `0` |
| Library version changed from `1.0.0` to `1.0.1` | Resolved project value changed, diff `1`, restored diff `0` |
| Failed build with prior valid exports on disk | Extract `1`, failed candidate with no snapshot, diff `1` |
| Empty SDK with executables available | Extract `1`, failed candidate, no SDK download |
| `sdkmanager` absent from `PATH` | Check `1` with result `not-run` and `missing_tool` reason |
| Final restoration | Both diffs unchanged and `android.contracts` check `0` |

Approved baseline bytes stayed identical across all mutations, failures and restoration. The harness verified those bytes directly and saved source hashes, raw exports, build logs and the pass summary locally without committing private paths or raw logs. This provides real Android and CLI evidence separate from fake-tool fixtures.

## Automated checks

Go acceptance tests load the pack, validate normalized fixtures and run the Python adversarial suite. They separate a missing executable (`not-run` on the build check) from present tools whose build or SDK validation fails, and confirm that failed extraction invalidates the candidate while preserving approved baseline bytes. Ordinary tests never download Android dependencies.

The Python suite covers permission, exported-flag and dependency changes, deterministic ordering, strict JSON/XML and graph validation, unsafe paths, bounded copies, fresh request matching, failed/stale outputs, locks and process cleanup (with cancellation fixtures waiting on an explicit child-start barrier). No Go production behavior or dependencies were added. Repository static analysis scans Go lint, security and vulnerability rules, while Python syntax and adapter fixtures act as separate checks rather than Python or Gradle vulnerability scanning.

## Limits

Only the debug variant and pinned toolchain above were exercised. Linux and Windows runtimes, minimum Go 1.23, emulator or device execution, release signing, composite builds, arbitrary project layouts, other AGP versions and opt-in Git push tests remain untested, and cross-platform `go vet` does not replace runtime verification.

Baseline approvals ran only in a disposable synthetic project, and passing `android.contracts` does not enforce approved surface equality. Manifest projection omits labels, intent filters, enabled flags and arbitrary metadata, while dependency projection omits selectors, repositories, constraints and variant attributes. See the [pack contract](../packs/android/README.md).

## Copy-path follow-up during NARU-017

Review of the Web adapter uncovered an ancestor-symlink gap in Android's sample copy, where inspecting only from `examples/android` downward missed a symlink at `examples`. A regression reproduced the failure before the fix. Copying now rejects symlinks from the project root through the sample root before writing any file. All 13 Android adapter fixtures passed and the real `contracts` pipeline succeeded with the pinned toolchain. The earlier 37-step mutation run remains evidence for normal sample behavior, while this follow-up adds the path boundary and fresh build check without retroactively attributing the fix to earlier source hashes.
