# Declared execution dependencies

The development version accepts optional `bind` on each check or surface, including entries in a local pack. Configuration stays version 1. Omitting `bind` preserves unbound definitions, input hashes, records and launch behavior. Environment values and process platform do not enter unbound evidence. There is no pack-wide binding inheritance.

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

Use only values safe to disclose in configuration and fingerprints. This is a finite public allowlist, not secret handling. A present empty string is different from absence; `allow_absent: true` permits only absence. An unknown value or ambiguous name blocks observation without hashing, storing or printing that value. A rejected before-context never launches the configured command. Ordinary trusted-command output and supplied relay artifacts remain unsanitized.

## Declaration rules

| Field | Contract |
| --- | --- |
| `bind` | Explicit mapping with integer `version: 1`; at least one of `env`, `platform`, `symlinks` or `tools` must be declared. Null, `{}` and version-only declarations are invalid. |
| `env` | If present, 1–32 mappings, each with exactly `name`, `mode`, `values`, `allow_absent`. |
| `name` | ASCII `[A-Za-z_][A-Za-z0-9_]*`, at most 128 bytes. `NARU_` is reserved, ignoring case. Exact and ASCII case-folded duplicate declarations are rejected on every platform. |
| `mode` | String `public-value` only. |
| `values` | 1–32 distinct strings, each 0–256 UTF-8 bytes without control characters. No trimming or case folding. Quote empty strings and values such as `true` or `1`. An empty list cannot declare absence-only binding. |
| `allow_absent` | Required boolean; omission, null and string coercion are rejected. |
| Total size | At most 16 KiB of environment-name and allowed-value bytes per binding. |
| `platform` | If present, a nonempty sequence of distinct `os` and/or `arch` strings. |
| `symlinks` | If present, the exact string `in-root-files`; may be used alone or with other bindings. |
| `tools` | If present, 1–32 explicit mappings containing only `path`. Each path is a nonempty project-root-relative string of at most 1024 UTF-8 bytes and 128 components. No aliases, rewriting or `EqualFold` duplicate paths, including non-ASCII collisions. |

Unknown/duplicate keys, incorrect YAML tags, null members and aliases or merges supplying binding data are rejected, including aliases/merges at ancestor mappings and collections. Accepted unbound aliases remain supported. Pack manifests use the same strict parser. Original strict field checking and the single-document requirement remain in force.

Environment declarations, allowed values, selectors and tool paths are sorted on copies for pure definition fingerprints. Reordering them alone does not change a direct definition when all other fingerprint inputs remain unchanged. Pack files are independently hashed as raw content: reordering tool declarations in pack YAML changes the pack digest, check/surface definitions and salted observations. Policy definitions include declarations, never current environment values or tool contents.

## Observation and launch

After existing prerequisites pass, a bound check or extractor captures one environment and the NARU process's OS/architecture. Its before observation and command environment use that same capture, plus the launcher's reserved `NARU_*` entries. After execution and during current evaluation, NARU captures fresh context. A lasting allowed-value change makes evidence stale or changed; a rejected value makes observation fail.

The digest salt uses `naru-public-context-v1`, the pure definition, and tagged absence or the zero-based index into the sorted public allowlist. For `["prod", "", "dev"]`, the indices are empty `0`, dev `1`, prod `2`. It includes only selected process platform fields. It never hashes an arbitrary rejected observed value. File counts still count files, and binding cannot make an empty file selection valid.

Unix environment names match exactly. Windows uses Go 1.23's `strings.ToLower` key deduplication rules, with duplicate declared-key matches rejected before normalization. Its separate `SYSTEMROOT` presence rule uses `EqualFold`. Missing Windows `SYSTEMROOT` becomes explicit `SYSTEMROOT=` in the captured launch environment, preventing a later parent lookup. If declared, that effective empty value must be allowlisted even with `allow_absent: true`. Special drive entries are preserved. Non-ASCII captured keys colliding with a declared ASCII name under these rules are conservatively rejected as ambiguous; modeled folding alone does not prove native child lookup identity.

`platform` binds `runtime.GOOS`/`runtime.GOARCH`, not the `GOOS`/`GOARCH` environment variables or compiler target. `requires.os` remains a separate eligibility check. `doctor` and `inputs` remain prerequisite/selection diagnostics and do not observe bound context.

## Symlink file dependencies

```yaml
checks:
  check:
    run: ./scripts/check.sh
    inputs: [src/**]
    bind: {version: 1, symlinks: in-root-files}
```

Each selected file link must refer directly to one eligible regular file inside the project. The target may be outside `inputs`, but must occur in the normal Git/walk listing after configured and reserved exclusions. Git-ignored untracked targets are ineligible; tracked files retain ordinary Git listing semantics. Walk mode does not add Git ignore semantics. A target also selected independently is counted and read independently. File counts count selected entries only, so an indirect target adds no entry and binding cannot make an empty selection valid.

Only relative one-hop file links are accepted. Leading `.` and `..` components are allowed when they stay inside the root; empty or traversal components after an ordinary component are rejected. Absolute/drive/UNC paths, link chains, cycles, directory or special-file targets, redirecting ancestors and nested repository boundaries are rejected before content open. A root alias may resolve to a plain project directory; Windows junction/reparse roots that cannot be resolved to a plain root are rejected.

Every selected pathname and target pathname must match the actual directory-entry spelling exactly. Case, Unicode normalization and Windows short-name aliases are not silently equated. Space and Unicode names work when their actual spelling satisfies these rules. Components reject control/format characters, invalid UTF-8, Windows forbidden characters, colon/ADS syntax, trailing periods/spaces and DOS device names (including extension and superscript-digit forms). Case variants of `.git` at any depth and top-level `.naru` are reserved. Windows regular files, roots and ancestors must also have no raw reparse attribute; file mode alone is insufficient. These restrictions apply to ordinary selected files even when no link is selected.

| Bound observation limit | Maximum |
| --- | --- |
| Selected links | 256 |
| Selected/target path or link-text size | 4096 UTF-8 bytes and 128 components |
| Content read per file | 256 MiB |
| Total content read per observation | 512 MiB, including ordinary selected files and repeated target reads |

Both size preflight and actual streaming limits must succeed; a prefix cannot produce valid evidence. Before, after and current observations have separate budgets: up to 1 GiB for before/after together and another 512 MiB for current evaluation of a check. Directory inspection adds I/O. These bounds do not limit command I/O, guarantee syscall deadlines or overcome smaller OS path limits.

The input domain is `naru-symlink-files-v1`. It contains the existing definition/context salt and sorted selected path/fingerprint pairs, using decimal byte-length-prefixed fields. A regular fingerprint retains content SHA-256 and executable/non-executable metadata. A link fingerprint hashes `naru-symlink-file-v1`, native-normalized raw link text, the resolved root-relative target and its regular fingerprint. Absolute root paths and inode identity are absent. On Windows, executable permission bits are metadata, not proof of runnability. Surface semantic digests remain unchanged.

Unreadable filesystem observations use `binding_input_unreadable`; disallowed paths, targets or types use `binding_target_rejected`; exceeded bounds use `binding_limit_exceeded`. These errors expose no raw target text, target content or private absolute paths. The symlink policy accepts those reasons and the existing environment reasons. Older policies do not acquire them: an after-observation reason unsupported by the starting policy becomes `definition_unreadable`. Before denial keeps the durable `not-run` shape below. Selection-only `inputs` intentionally reports relative inventory names; ordinary command output is not redacted.

Checks occur at observation boundaries against a stable filesystem. They do not provide atomic resolve/open snapshots, hostile-process containment, race-free filesystem access or detection of A→B→A changes. Tool lookup, tool usage proof, directory links, arbitrary chains and remote dependency attestation are outside this option.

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

Each declared tool must be an eligible plain regular file in the project-root Git/walk inventory, even if it is outside the input globs. Paths are relative to the project root, independently of `workdir` and pack location. Full inventory exclusions apply: ignored-untracked and excluded tools are ineligible; tracked tools retain ordinary Git semantics. Walk mode does not invent Git ignore rules. Tool symlinks, special files, nested repositories, redirecting ancestors and native spelling aliases are rejected. Eligible hard links are allowed; exclusions constrain pathnames, not every other name for an inode. All selected paths also follow the strict portable-name, native-entry and ancestor rules above.

The declared file's complete bytes and executable metadata enter each observation. A tool need not have an executable bit or be used by the configured command. NARU does not resolve `PATH`/`PATHEXT`, run the artifact, query a version, discover dependencies or prove which executable the command used. `requires.tools` continues to test executable availability independently.

`tools` alone preserves selected symlinks as `symlink:` plus native-normalized link text. It does not inspect their target: dangling, external, excluded and directory targets retain link-text semantics. Add `symlinks: in-root-files` explicitly to bind eligible selected-link targets as well. A declared tool itself cannot be a symlink in either mode. Omitting `tools` preserves the previous default, public-context and symlink-only encoding contracts.

Selected files, bound targets and tool artifacts undergo one complete size/path preflight before any content file is opened. They share the 256 MiB per-file and 512 MiB per-observation limits. A path used as selected input, target and tool is read and charged three times; there is no cross-role deduplication or budget reset. The 256 selected-link and 4096-byte raw-link-text limits remain in force; tools-only does not validate target components. Tools do not increase the selected-file count and cannot satisfy an empty input selection.

The input domain is `naru-tool-files-v1`. Decimal byte-length-prefixed fields encode the existing definition/context salt, `selected`, selected count and sorted selected path/fingerprint pairs, then `tools`, tool count and sorted tool path/regular-fingerprint pairs. Regular and combined symlink fingerprints retain the formats described above. Absolute roots and inode identity are absent. Strict rejection uses the same three finite `binding_*` reasons, without private absolute paths or file contents in diagnostics. Boundary observations retain the same stable-filesystem and race limitations.

## Evidence, surfaces and relay

Local checks retain schema 2: `before-after-tool-files-v1` when `tools` is present (including combined mode), `before-after-symlink-files-v1` for symlink binding without tools, `before-after-public-context-v1` for env/platform-only bindings, and `before-after-v1` when unbound. The starting policy and definition are retained throughout execution, including binding addition/removal. A zero command exit cannot override changed or unreadable inputs. A policy mismatch blocks even a record with matching planted hashes. Unsupported state never falls back to legacy evidence.

Documents that use `bind` require unique decoded names within checks and within surfaces, including identifiers in merge sources or written using YAML aliases or binary tags. Merge sources with distinct names remain supported. A duplicate cannot silently replace a bound definition with an unbound one. Documents without `bind` retain their existing merge precedence.

Abandoned running records and terminal `owner_lost` records retain their manual-recovery requirement when a binding is added or removed. Status shows recovery guidance before policy/current-context diagnostics; changing the binding cannot authorize a restart.

Before-context denial publishes terminal `not-run` before log open/write/sync/close. It has zero duration, null exit/after, zero before, `unobserved` inputs and one allowed reason for its starting policy: `context_env_absent`, `context_env_value`, `context_env_ambiguous`, or the three file-binding reasons above when opted in. It has no `execution.unavailable`; prerequisite denial retains that existing field. Storage failure prevents launch. A later successful run is required to replace denial. Current-context rejection is `input-error`; saved denial is `not-run`. Both are unsatisfied.

Surface context failures publish failed state without a snapshot. Surface `input_digest` includes binding, while semantic `digest` and `surface-json-v1` remain unchanged. Baseline diff/approval and policy source validation/approval reobserve current context. A declaration change can invalidate a policy baseline; a current value change does not change its definition. There is no automatic baseline migration.

Bound checks cannot use relay, including platform-only, symlink-only or tools-only binding. `relay_context_unsupported` is rejected before context capture, packet export or authority replacement; pending/accepted status is incompatible. Submission checks admission both before and after artifact copying and preserves pending authority on rejection. Unbound relay continues to ignore local execution prerequisites. No remote context attestation is implied.

## Limits and validation

This is boundary observation of declared public inputs, not a continuous monitor or atomic filesystem snapshot. A→B→A changes between observations, shell-internal overrides, undeclared dependencies, actual executable identity or usage, tool versions, undeclared symlink dependencies and hostile local actors remain outside the guarantee. A configured command can read undeclared context or print private data; NARU does not redact its ordinary output. Stop overrides retain their documented NOT VERIFIED behavior; pre-push remains strict.

The `TestContextBinding*` families cover strict declarations, finite encoding, launch captures, transitions, denial storage, policy compatibility, authority consumers, relay and fresh CLI processes. `TestUnboundCompatibility` retains literal unbound evidence. The Windows workflow requires actual child lookups, both launchers and explicit-empty SYSTEMROOT on Go 1.23.12 and rejects skipped context scenarios. Adding that workflow does not itself establish a native run. Native platform evidence and separate predecessor-binary parser/policy rejection evidence must accompany release verification; cross-vet and current-binary tests are not substitutes.

The `TestSymlinkFileBinding*` and `TestSymlinkBinding*` families cover the opt-in contract. Native acceptance counts required cases from `scripts/symlink-files-manifest.json` and retains exact-source Go JSON events. Required cases must run and pass without skips. A separate capability batch attempts case and Unicode-normalization aliases, distinct case-sensitive names and Windows 8.3 names. It records `PASS` or `UNAVAILABLE` with the actual diagnostic; missing probes, unexpected skips and assertion failures reject acceptance. Unavailable probes are not passing coverage. An actual identified predecessor must reject the new declaration and, separately, new-policy state under an old-readable configuration with valid legacy bait. Native runs and predecessor evidence remain prerequisites for closing NARU-072; adding a workflow alone is not evidence.

The `TestToolArtifactBinding*` families cover explicit tools alone and combined symlink mode. `scripts/tool-files-manifest.json` freezes required native names and separate capability probes. The validator checks source commit/tree, approved native compiler, exact run/pass events without skips, and predecessor binary source, build metadata and SHA-256. The predecessor is completed NARU-072 (`a437cbfbdf2ef5ecab915400ddfc875e8f46babd`). Actual old/new binaries separately test parser rejection, unsupported new policy under old-readable configuration with valid legacy bait, recognized-policy mismatch, compatible prior modes and baseline/policy downgrade refusal. Unix synthetic terminals test approval reinspection after preview; Windows terminal refusal is not approval-freshness evidence. Each required native run and the full task gate must succeed before NARU-073 closes; this contract alone does not claim those results.
