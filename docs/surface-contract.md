# Surface extraction contract

NARU-007 defines the internal protocol and canonicalization used by local packs and baselines. `internal/surface` validates extractor output and constructs an in-memory snapshot without launching processes or approving changes. NARU-009 connects this layer to [candidate extraction and diff](baselines.md). Config stays on version 1 and execution records stay on schema 2, while this surface protocol uses its own schema 1.

A surface represents a named set of observable contract items such as routes or configuration keys. The extractor defines domain semantics, while the shared layer preserves those values and rejects ambiguous output.

## Request and process boundary

`RequestBytes` validates and encodes one UTF-8 JSON object written to extractor stdin.

```json
{"schema":1,"surface_id":"server/routes","extractor_version":"routes-v1","input_digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
```

The digest shown above is illustrative. All four fields are required. Both `surface_id` and `extractor_version` must match `[A-Za-z0-9][A-Za-z0-9._:/+\-]{0,127}` and act purely as identifiers rather than filesystem paths. `input_digest` is a 64-character lowercase SHA-256 hex string computed by the caller from observed inputs and definitions (including pack and extractor identity plus normalization policy). With optional [public context binding](context-binding.md), that opaque digest also incorporates declared finite selections and selected process platform, while semantic content hashing and `surface-json-v1` stay unchanged. Extractors cannot override `input_digest` in stdout, must bump `extractor_version` whenever filtering, interpretation or output semantics change, and do not have their binary identity authenticated by declared versions.

The execution adapter writes this exact request to stdin, captures stdout separately from diagnostic stderr, and passes **every** process, cancellation, capture or size error into `Build`. Only a clean run passes a `nil` error, so valid-looking stdout from a failed process is always rejected. The adapter must enforce the 1 MiB output cap during capture because the in-memory builder cannot cap an already allocated buffer. Timeouts, `workdir`, prerequisites, locks and before/after input checks all belong to the adapter layer rather than `internal/surface`.

### Windows amd64 launcher integration

The Windows amd64 surface adapter shares the same [owned launcher](windows-launcher.md#product-integration-w2) as checks. It closes finite request stdin to deliver EOF and joins separate stdout and stderr capture. Exactly 1 MiB of stdout succeeds, while one extra byte fails. Parent cancellation takes precedence over output-limit and configured-timeout errors, and cleanup uncertainty independently triggers recovery. Incomplete or uncertain process completion skips after-input observation and publishes no ready candidate. Confirmed cleanup with durable terminal state permits retry, whereas `owner_lost` and abandoned `running` state keep blocking. Failed finalization cannot claim durable cancellation and leaves approved baseline bytes untouched. Generated console events carry separate native acceptance and do not verify physical keyboard Ctrl-C delivery.

## Extractor output

Successful stdout must hold exactly one JSON object with no progress logs or extra text.

```json
{
  "schema": 1,
  "items": [
    {"id": "route/users", "value": {"method": "GET", "path": "/users", "responses": [200, 404]}},
    {"id": "config/limit", "value": {"default": 100, "required": false}}
  ]
}
```

The envelope allows only `schema` and `items`, and each item allows only `id` and `value`. Item IDs must match the identifier pattern above and be unique within the surface. Each `value` must be a JSON object whose nested keys and values carry domain data. An explicit `{"schema":1,"items":[]}` records a valid empty surface, whereas missing or blank stdout, null or missing `items`, process errors and malformed JSON never produce an empty surface. A valid empty surface is **not** permission to clear an approved baseline because diff and interactive approval govern that decision.

`Build` returns no partial snapshot on failure and rejects all of the following conditions.

- Unknown envelope or item fields, or unsupported schema versions (including non-integer forms such as `1.0`).
- Duplicate JSON keys at any depth (including escaped aliases) or duplicate item IDs.
- Invalid UTF-8, isolated Unicode surrogate escapes or trailing JSON values.
- Output exceeding 1 MiB or JSON nested deeper than 64 levels from the root at depth zero.

Nested `value` objects stay extensible so unrecognized domain keys are preserved instead of silently dropped.

## Canonical bytes and digest

Canonicalization follows `surface-json-v1` (not RFC 8785) using six exact rules.

1. Emit a compact JSON object with keys in order `schema`, `policy`, `surface_id`, `extractor_version`, `items` and no trailing newline.
2. Sort items by `id` in UTF-8 byte order and emit each item's keys in order `id`, `value`.
3. Sort all keys inside every `value` object in UTF-8 byte order while preserving every field, array element and array order. Empty objects, empty arrays, `null`, booleans, strings and numbers stay distinct.
4. Preserve JSON number spelling literally via `json.Number` with no floating-point conversion. Large integers stay exact, and `1`, `1.0`, `1e0`, `0` and `-0` stay distinct so extractors that treat them identically must emit one stable spelling.
5. Normalize JSON string escaping via Go's `encoding/json.Marshal` (compact UTF-8, standard JSON escapes, HTML-sensitive characters and U+2028/U+2029 escaped). Equivalent escape spellings collapse to the same string, while Unicode normalization, case folding, path rewriting and whitespace trimming **inside strings** are never applied.
6. Compute lowercase hex SHA-256 over the resulting bytes, covering schema, policy, surface ID and extractor version.

See [canonical routes](../internal/surface/testdata/routes.canonical.json) for an exact serialized example (excluding its trailing file newline). `TestCanonicalFixtures` pins that hash. Changing canonicalization requires a new policy identifier and explicit baseline compatibility handling instead of silent reuse.

`Snapshot` stores schema, surface and extractor identities, `input_digest`, policy, canonical bytes and content `digest`. Content `digest` omits `input_digest` so distinct source edits that preserve the observable contract keep the same content hash, while freshness and approval still compare exact input and candidate identities. Matching content digests alone never prove current extraction, execution success or approval. Snapshot fields are unauthenticated, and `DecodeSnapshot` validates persisted identity and recomputes canonical bytes and digest.

## Volatile fields and semantic preservation

NARU maintains no generic ignored-field list because fields named `timestamp`, `path`, `version` or `description` can be genuine contract data. Each extractor must document which non-contract data it omits (such as generator run timestamps), emit only safe public contract values, and version that policy. Fixtures should prove both stable output after omissions and a digest change on real semantic changes. Domain filtering and full AST extraction belong to packs, and production credentials or secrets must never appear in fixtures.

## Verification and limits

| Tests | Coverage |
| --- | --- |
| `TestCanonicalFixtures` | Reordered keys and items, whitespace and equivalent escapes yield fixed canonical bytes and digest across repeated runs |
| `TestSemanticChanges` | Method, item membership or identity, array order, exact numbers, types, extra fields and surface/extractor identities change the digest while input freshness stays separate |
| `TestInvalidExtraction` | Failed execution with valid stdout, missing output, explicit empty result, malformed or ambiguous JSON, Unicode, size and depth limits remain distinct |
| `TestFixturesAreCheckInputs` | Repository test receipts include `testdata` so fixture edits invalidate prior passes |
| `TestRequestContract`, `FuzzBuild` | Request validation, no partial output on failure and deterministic accepted output |

These tests replay synthetic output and do not prove that any real-world extractor is deterministic. Later tasks added repository-local packs (NARU-008), extraction execution, candidate storage and diff (NARU-009), interactive review and atomic approval (NARU-010) and a bounded Spring Boot example (NARU-011). This foundation introduces no external downloads, new dependencies, tool installation or changes to existing check/gate behavior.
