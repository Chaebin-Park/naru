# Declared execution dependencies

NARU v0.4.0 supports an optional `bind` block on each check or surface, including entries in a local pack, while keeping configuration version 1. Omitting `bind` preserves unbound definitions, input hashes, records and launch behavior, leaving environment values and process platform out of unbound evidence. Pack manifests do not inherit bindings across entries.

```yaml
checks:
  build:
    run: ./scripts/build.sh
    inputs: [src/**, scripts/**]
    bind:
      version: 1
      env:
        - name: BUILD_MODE
          mode: public-value
          values: ["", "dev", "prod"]
          allow_absent: false
      platform: [os, arch]
```

Declare only values safe to disclose in configuration and fingerprints because `bind.env` is a finite public allowlist and never handles secrets. A present empty string differs from an absent variable, and `allow_absent: true` permits absence only. Unknown values or ambiguous variable names block observation without hashing, storing or printing the observed value, and a rejected before-run context prevents launching the command. Ordinary command output and relay artifacts remain unsanitized.

## Declaration rules

| Field | Contract |
| --- | --- |
| `bind` | Explicit mapping with integer `version: 1` and at least one of `env`, `platform`, `symlinks` or `tools`. `null`, `{}` and version-only declarations are invalid. |
| `env` | Optional sequence of 1–32 mappings, each containing exactly `name`, `mode`, `values` and `allow_absent`. |
| `name` | ASCII `[A-Za-z_][A-Za-z0-9_]*`, up to 128 bytes. `NARU_` is reserved (case-insensitive). Exact and ASCII case-folded duplicates are rejected on every platform. |
| `mode` | Must be `public-value`. |
| `values` | 1–32 distinct strings, each 0–256 UTF-8 bytes with no control characters, trimming or case folding. Quote empty strings and values like `true` or `1`. An empty list is invalid. |
| `allow_absent` | Required boolean. Omission, `null` and string coercion are rejected. |
| Total size | At most 16 KiB combined across environment names and allowed values per binding. |
| `platform` | Optional nonempty sequence of distinct `os` and/or `arch` strings. |
| `symlinks` | Optional exact string `in-root-files`, usable alone or alongside other bindings. |
| `tools` | Optional sequence of 1–32 explicit mappings containing only `path`. Each path must be a nonempty project-root-relative string of at most 1024 UTF-8 bytes and 128 components, with no aliases, rewriting or `EqualFold` duplicate paths (including non-ASCII collisions). |

Unknown or duplicate keys, wrong YAML tags, null members, and YAML aliases or merges supplying binding data (including on ancestor mappings or collections) are rejected. Accepted unbound aliases continue to work. Pack manifests use the same strict parser, and existing strict field checking and single-document rules stay in effect.

Environment declarations, allowed values, platform selectors and tool paths are sorted on copies before computing pure definition fingerprints, so reordering them in direct config keeps the same definition when all other inputs match. Because pack files are hashed as raw bytes, reordering declarations inside pack YAML changes the pack digest, check or surface definitions and salted observations. Pure policy definitions include binding declarations and exclude current environment values and tool file contents.

## Observation and launch

After prerequisite checks pass, a bound check or extractor captures one environment snapshot together with the NARU process's OS and architecture. Both the before-run observation and the launched command receive that exact capture plus reserved `NARU_*` entries. After execution and during current evaluation, NARU captures fresh context. A lasting allowed-value change marks evidence stale or changed, while a rejected value fails observation.

The digest salt encodes `naru-public-context-v1`, the pure definition, and either tagged absence or the zero-based index into the sorted public allowlist. For `["prod", "", "dev"]`, the indices are `0` for `""`, `1` for `dev` and `2` for `prod`. Only selected process platform fields enter the salt, and arbitrary rejected values are never hashed. File counts still measure selected files only, and context binding never makes an empty selection valid.

### Platform lookup nuances

- On Unix, environment variable names match literally.
- On Windows, NARU mirrors Go 1.23's `strings.ToLower` key deduplication and rejects duplicate declared-key matches before normalization. Windows `SYSTEMROOT` presence follows `EqualFold`, and a missing `SYSTEMROOT` becomes explicit `SYSTEMROOT=` in the captured launch environment to block later parent lookup. If you declare `SYSTEMROOT`, allowlist `""` even when `allow_absent: true`. Special drive entries are preserved, and non-ASCII keys colliding with a declared ASCII name under these rules fail conservatively as ambiguous because modeled folding alone does not prove native child lookup behavior.
- `platform` binds `runtime.GOOS` and `runtime.GOARCH` rather than `GOOS`/`GOARCH` environment variables or a compiler target. `requires.os` stays a separate eligibility check.
- `doctor` and `inputs` remain prerequisite and selection diagnostics and do not observe bound context.

## Symlink file dependencies

```yaml
checks:
  check:
    run: ./scripts/check.sh
    inputs: [src/**]
    bind: {version: 1, symlinks: in-root-files}
```

### Target eligibility and path rules

Each selected file symlink must point directly to one eligible regular file inside the project. Targets may sit outside `inputs` as long as they appear in the normal Git or walk listing after configured and reserved exclusions. Git-ignored untracked targets are ineligible, tracked files keep normal Git listing semantics, and walk mode adds no Git ignore behavior. A target that is also directly selected is counted and read independently. File counts track selected entries only, so indirect targets add no count and cannot satisfy an empty selection.

- Only relative one-hop file links are allowed. Leading `.` and `..` components are permitted if they stay within the project root, while empty or traversal components after an ordinary component are rejected.
- Absolute, drive and UNC paths, link chains, cycles, directory or special-file targets, redirecting ancestors and nested repository boundaries fail before opening content.
- A root alias may resolve to a plain project directory, while Windows junction or reparse roots that cannot resolve to a plain root are rejected.
- Every selected and target path must match actual directory-entry spelling exactly. Case, Unicode normalization and Windows short-name aliases are never silently equated. Names with spaces or Unicode work when their literal spelling passes these rules.
- Path components reject control and format characters, invalid UTF-8, Windows forbidden characters, colon/ADS syntax, trailing dots or spaces, and DOS device names (including extension and superscript-digit forms). Case variants of `.git` at any depth and top-level `.naru` are reserved.
- On Windows, regular files, roots and ancestors must carry no raw reparse attribute because file mode alone is insufficient. These restrictions apply to ordinary selected files whenever symlink binding is enabled, even if no symlink is selected.

### Observation budgets and encoding

| Bound observation limit | Maximum |
| --- | --- |
| Selected links | 256 |
| Selected or target path, or link-text size | 4096 UTF-8 bytes and 128 components |
| Content read per file | 256 MiB |
| Total content read per observation | 512 MiB, including ordinary selected files and repeated target reads |

Both size preflight and streaming read caps must pass, so partial prefixes never produce valid evidence. Before, after and current observations each have their own budget, allowing up to 1 GiB combined across before and after plus another 512 MiB during current status evaluation. Directory inspection adds I/O. These caps do not restrict command I/O, enforce syscall timeouts or override tighter OS path limits.

The input domain is `naru-symlink-files-v1`. Decimal byte-length-prefixed fields encode the existing definition/context salt followed by sorted selected path and fingerprint pairs. Regular fingerprints keep content SHA-256 and executable metadata. Symlink fingerprints hash `naru-symlink-file-v1`, native-normalized raw link text, the resolved root-relative target and that target's regular fingerprint. Absolute roots and inode identities are omitted. On Windows, executable permission bits reflect metadata without proving runnability. Surface semantic digests stay unchanged.

Unreadable filesystem observations report `binding_input_unreadable`, disallowed paths, targets or types report `binding_target_rejected`, and exceeded limits report `binding_limit_exceeded`. None of these errors leak raw target text, file contents or private absolute paths. The symlink policy allows these three reasons plus the existing environment reasons, while older policies reject them so an unsupported after-observation reason becomes `definition_unreadable`. Before-run denial writes the durable `not-run` record described below. `inputs` continues to report relative inventory names, and ordinary command output stays unredacted.

Observations inspect a stable filesystem at run boundaries only. They provide no atomic resolve/open snapshot, hostile-process isolation, race-free I/O or detection of A→B→A mutations. Tool lookup, proof of tool usage, directory symlinks, multi-hop chains and remote dependency attestation are outside this feature.

## Explicit tool artifact files

```yaml
checks:
  check:
    run: ./tools/checker
    inputs: [src/**]
    bind:
      version: 1
      tools:
        - path: tools/checker
```

Each declared tool must be an eligible plain regular file in the project-root Git or walk inventory, even when outside `inputs`. Tool paths are always relative to the project root regardless of `workdir` or pack location. Full inventory exclusions apply, so ignored-untracked and excluded tools are ineligible while tracked tools retain normal Git semantics and walk mode adds no Git ignore rules. Tool symlinks, special files, nested repositories, redirecting ancestors and native spelling aliases are rejected. Eligible hard links are permitted because exclusions constrain pathnames rather than every link to an inode. All selected paths also obey the strict portable-name, native-entry and ancestor rules above.

Each observation hashes the declared tool's full bytes and executable metadata. A tool need not carry an executable bit or actually be invoked by the command. NARU does not resolve `PATH` or `PATHEXT`, launch the artifact, probe versions, discover transitive dependencies or prove which executable the command ran. `requires.tools` checks executable availability independently.

### Interaction with symlinks, budgets and encoding

- Declaring `tools` without `symlinks` keeps selected symlinks encoded as `symlink:` plus native-normalized link text without inspecting targets, so dangling, external, excluded or directory targets keep link-text semantics. Add `symlinks: in-root-files` explicitly to bind eligible selected-link targets as well. A declared tool itself can never be a symlink in either mode. Omitting `tools` keeps earlier default, public-context and symlink-only encodings unchanged.
- Selected files, bound targets and tool artifacts go through one complete size and path preflight before any file opens, sharing the 256 MiB per-file and 512 MiB per-observation budgets. A file referenced as selected input, symlink target and tool is read and charged three times with no cross-role deduplication or budget reset. The 256 selected-link and 4096-byte raw link-text caps still apply, while tools-only mode skips target-component validation. Tools do not increase the selected-file count and cannot make an empty input selection valid.
- The input domain is `naru-tool-files-v1`. Decimal byte-length-prefixed fields encode the definition/context salt, `selected`, selected count and sorted selected path/fingerprint pairs, followed by `tools`, tool count and sorted tool path/regular-fingerprint pairs. Regular and combined symlink fingerprints keep their formats above, and absolute roots and inode identity stay absent. Rejections use the same three `binding_*` reasons without leaking private absolute paths or contents, and boundary observations carry the same stable-filesystem and race limits.

## Evidence, surfaces and relay

Local check records stay on schema 2 and select their input policy by active binding mode.

| Binding configuration | Schema 2 input policy |
| --- | --- |
| `tools` present (alone or with other bindings) | `before-after-tool-files-v1` |
| `symlinks` present without `tools` | `before-after-symlink-files-v1` |
| `env` or `platform` only | `before-after-public-context-v1` |
| Unbound | `before-after-v1` |

The starting policy and definition stay fixed across the entire run, even if bindings are added or removed mid-run. A zero command exit cannot override changed or unreadable inputs, a policy mismatch blocks even when planted hashes match, and unsupported state never falls back to legacy evidence.

Config documents using `bind` require unique decoded names across checks and across surfaces, including identifiers brought in through merge sources, YAML aliases or binary tags. Merge sources with distinct names still work, while duplicates cannot silently replace a bound definition with an unbound one. Documents without `bind` retain earlier merge precedence.

Abandoned `running` records and terminal `owner_lost` records keep their manual-recovery requirement even after bindings are added or removed. `status` displays recovery instructions ahead of policy or current-context diagnostics, so editing a binding never authorizes a restart.

Before-run context denial writes terminal `not-run` before opening, writing, syncing or closing any log file. That record stores zero duration, null exit and after fields, zero before count, `unobserved` inputs and one reason allowed by its starting policy (`context_env_absent`, `context_env_value`, `context_env_ambiguous`, or the three `binding_*` reasons when opted in). It omits `execution.unavailable`, which stays reserved for prerequisite denials. A storage failure prevents launch, and a later passing run is needed to clear denial. Current-context rejection reports `input-error` while saved denial reports `not-run`, and both remain unsatisfied.

Surface context failures publish `failed` state with no snapshot. Surface `input_digest` includes bindings, while semantic `digest` and `surface-json-v1` stay unchanged. Baseline diff and approval plus policy source validation and approval reobserve current context. A declaration change can invalidate a policy baseline, whereas a changed current value leaves its pure definition intact. No automatic baseline migration exists.

Bound checks cannot use relay, including platform-only, symlink-only or tools-only bindings. `relay_context_unsupported` rejects requests before context capture, packet export or authority replacement, and marks pending or accepted relay state incompatible. Submission checks admission both before and after copying artifacts and preserves pending authority on rejection. Unbound relay continues to ignore local prerequisites and provides no remote context attestation.

## Limits and validation

Context and file binding perform boundary observations of declared public inputs without providing continuous monitoring or atomic filesystem snapshots. A→B→A mutations between observations, shell-internal overrides, undeclared dependencies, actual executable identity or usage, tool versions, undeclared symlink dependencies and hostile local actors remain outside the guarantee. Commands can still read undeclared environment values or print private data, and NARU does not redact ordinary command output. Stop overrides keep their `NOT VERIFIED` behavior, and pre-push remains strict.

### Test and acceptance suites

#### Public context binding (`TestContextBinding*`, `TestUnboundCompatibility`)

These tests cover strict declarations, finite encoding, launch captures, transitions, denial storage, policy compatibility, authority consumers, relay, fresh CLI processes and literal unbound compatibility. The Windows workflow tests real child lookups, both launchers and explicit-empty `SYSTEMROOT` on Go 1.23.12 and rejects skipped context scenarios. Native platform evidence and separate predecessor-binary parser/policy rejection evidence are required for release verification because cross-vet and current-binary tests cannot substitute.

#### Symlink file dependencies (`TestSymlinkFileBinding*`, `TestSymlinkBinding*`)

Native acceptance counts required cases from `scripts/symlink-files-manifest.json` using exact-source Go JSON events, requiring all cases to run and pass with zero skips. A separate capability batch probes case and Unicode-normalization aliases, distinct case-sensitive names and Windows 8.3 names, recording `PASS` or `UNAVAILABLE` with diagnostics. Missing probes, unexpected skips and assertion failures reject acceptance, and unavailable probes do not count as passing coverage. An identified predecessor binary must reject the new declaration and new-policy state under an old-readable config with valid legacy bait. Native runs and predecessor evidence are required before closing NARU-072.

#### Explicit tool artifacts (`TestToolArtifactBinding*`)

These tests cover tools alone and combined symlink mode. `scripts/tool-files-manifest.json` fixes required native names and capability probes. The validator checks source commit and tree, approved native compiler, exact run and pass events without skips, and predecessor binary source, build metadata and SHA-256 against completed NARU-072 (`a437cbfbdf2ef5ecab915400ddfc875e8f46babd`). Actual old and new binaries test parser rejection, unsupported new policy under old-readable config with valid legacy bait, recognized-policy mismatch, compatible prior modes and baseline/policy downgrade refusal. Unix synthetic terminals test preview-to-approval reinspection, while Windows terminal refusal does not prove approval freshness. Required native runs and the full task gate must pass before closing NARU-073.
