# Release artifact trust policy

Attested naru releases use GitHub Artifact Attestations with the public Sigstore instance. During a release, the GitHub-hosted workflow in `Chaebin-Park/naru` obtains a short-lived signing credential through GitHub Actions OIDC, GitHub stores the attestation bundle, and the public transparency log records the signing event.

Keyless signing avoids managing long-lived key custody, rotation, revocation and distribution. In exchange, verification trusts GitHub's workflow identity and Sigstore's infrastructure. GitHub lists artifact attestations for public repositories on its current plans and does not charge for standard hosted runner compute on public repositories.

References for the underlying trust model are [GitHub artifact attestations](https://docs.github.com/en/actions/concepts/security/artifact-attestations), [Sigstore identity-based signing](https://docs.sigstore.dev/cosign/signing/overview/) and [GitHub Actions billing](https://docs.github.com/en/actions/concepts/billing-and-usage).

## Production identity and permissions

- Every verified signing certificate must carry canonical repository `Chaebin-Park/naru` and immutable repository ID `1443888618`. That ID was established independently through GitHub's repository API rather than read from an artifact or bundle, and both signing jobs enforce it alongside their name and ref checks.
- Trust only `Chaebin-Park/naru/.github/workflows/release.yml` with certificate identity `https://github.com/Chaebin-Park/naru/.github/workflows/release.yml@refs/tags/<version>` and OIDC issuer `https://token.actions.githubusercontent.com`.
- The maintainer identifies an approved version tag and its full peeled source commit. Checkout and packaging must use that exact commit, the workflow must be reviewed at that commit, and both the signer digest and source digest must match it.
- Builds run on a GitHub-hosted runner with actions pinned by full commit SHA. The attestation job receives only `contents: read`, `id-token: write` and `attestations: write`. Release publication is a separate authorized operation.
- Forks and pull request events receive no signing or publication permissions. The isolated validation workflow uses its own signer identity and test ref, so its attestations fail production identity and ref checks. See [GitHub workflow permissions for attestations](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations).

## Artifacts and verification

Each attested release signs the five final platform archive byte streams and the final `SHA256SUMS` file with SLSA Provenance v1, and each archive has a matching bundle subject digest. Always verify in this order.

1. Establish the version and expected full 40-character lowercase commit SHA from the approved release record independently of the downloaded archive and bundle, and review the workflow at that commit.
2. Confirm the canonical repository ID through a separate trusted channel using the GitHub API.

```sh
gh api repos/Chaebin-Park/naru --jq .id
```

The expected ID is `1443888618`. Investigate any different API result instead of editing your expected ID to match a downloaded bundle. GitHub documents that `--repo` alone compares historical names for local bundles and cannot detect name reuse. See [GitHub's offline repository identity guidance](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/verify-attestations-offline#confirming-the-repository-in-an-offline-environment).

3. Verify `SHA256SUMS` first, then verify each platform archive before checking hashes, extracting or running it. Run `scripts/verify-release.py` from a separately reviewed local checkout (`trusted_checkout`) using Python 3 and a trusted GitHub CLI that supports the required verification flags. Review and trust the helper before running it because a script downloaded alongside untrusted artifacts cannot establish their trust.

```sh
python3 -B "$trusted_checkout/scripts/verify-release.py" "$artifact" \
  --source "$source_commit" --version "$version"

# To supply a local bundle instead of retrieving attestations from GitHub:
python3 -B "$trusted_checkout/scripts/verify-release.py" "$artifact" \
  --source "$source_commit" --version "$version" --bundle "$bundle"
```

4. After verifying each archive's attestation, check its checksum against `SHA256SUMS`, extract it and confirm its embedded version and source metadata.

### What `verify-release.py` enforces

The helper pins the canonical repository, exact production workflow certificate identity, OIDC issuer, both signer and source digests, exact `refs/tags/<version>` ref, SLSA Provenance v1 predicate and denial of self-hosted runners.

- Production versions must match `vX.Y.Z` with no leading zeroes.
- Artifact and bundle paths must name existing regular files and are passed as absolute arguments without a shell. For filenames starting with a dash, use `./-name` or place the artifact after `--` at the end of the command.
- Only a zero exit from `gh attestation verify --format json` allows inspecting its unfiltered output.
- Every returned row must have `verificationResult.signature.certificate.sourceRepositoryIdentifier` equal to string `1443888618`. The helper never reads identity from `statement.predicate` (which the originating workflow controls) and never parses an unverified bundle directly.
- The parser rejects duplicate keys anywhere, malformed UTF-8 or JSON, empty or non-array results, invalid intermediate objects, and missing, non-string or mismatched IDs even in a single row.
- Output parsing is capped at 4 MiB and verifier execution at 120 seconds. Timeouts, oversized output and unavailable tools fail closed.
- Nonzero verifier exit status is preserved, partial output is discarded, diagnostics omit raw verifier output and local paths, and no identity overrides or extra verifier arguments are accepted. See [GitHub CLI verification flags](https://cli.github.com/manual/gh_attestation_verify).

### Offline hosts

The online helper's `--bundle` flag alone does not establish offline verification. For disconnected hosts, follow the [offline kit procedure](offline-release.md) ([한국어](offline-release.ko.md)), which requires a fresh authenticated Public Good export on a trusted connected host and a separately approved fingerprint.

The reviewed [gh 2.96.0 export implementation](https://github.com/cli/cli/blob/b300f2ec7ec9dc9addc39b2ad88c54097ded7ca0/pkg/cmd/attestation/trustedroot/trustedroot.go) orders Public Good before GitHub, and other `gh` versions require review before use. The offline kit shares the production verifier and cannot select validation mode. Later revocations remain invisible until trusted materials are refreshed. See [Offline verification guidance](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/verify-attestations-offline).

### Verification decisions

| Evidence | Required decision |
| --- | --- |
| Approved workflow, tag, source commit, canonical certificate ID and matching artifact digest | Accept only if the helper exits zero and archive metadata agrees |
| Changed bytes or mismatched digest | Reject |
| Different workflow, repository, issuer or self-hosted runner | Reject |
| Different source commit or ref, even with a valid signature | Reject |
| Missing evidence, wrong predicate or verifier failure | Reject |
| Missing, wrong or mixed certificate repository IDs, or ambiguous verifier JSON | Reject |

### Trust boundary

This policy binds artifact bytes to the approved signing identity. It does not prove runtime behavior, reproducible builds, absence of vulnerabilities or that a trusted workflow acted honestly. A compromised or malicious approved workflow can still sign malicious bytes. Trust in the reviewed helper, local Python and CLI tools, approved source, GitHub OIDC and Sigstore remains necessary.

## Expiration and recovery

Sigstore validates the short-lived certificate against trusted signing-time evidence. Never accept an invalid timestamp or bypass the verifier when trust material is unavailable. See [Sigstore timestamp verification](https://docs.sigstore.dev/cosign/verifying/timestamps/).

If you suspect compromise of the workflow, runner or release identity, follow this response sequence.

1. Suspend signing and distribution.
2. Identify affected versions and digests and publish an advisory.
3. Recover the trusted workflow, review a new source commit and publish under a new approved version.
4. Reject affected digests even if their historical signatures still verify, and preserve the original verification evidence for incident review.

The v0.2.0 release is unsigned. The [isolated validation run](https://github.com/Chaebin-Park/naru/actions/runs/45142636900) verified all six subjects and rejected every planned mismatch at source commit `a02bb26f68770e62a323620726b3fb0f1e46e8a7`.

## Production run

Dispatch `release.yml` at the approved version tag with its full peeled commit in `source_commit`. The workflow checks the workflow and checkout revision, builds and attests the five archives and `SHA256SUMS`, verifies every subject and uploads the exact bytes as the `naru-release` Actions artifact. The maintainer then verifies the downloaded bytes and publishes them in a separate GitHub release step because the workflow holds no publication permission.

## Isolated validation run

The manual `release-attestation-validation.yml` workflow accepts only the dedicated `ci/release-attestation-validation` branch of the canonical public repository, and the supplied commit must match both the workflow and checkout commit. Each run builds test archives marked `v0.0.0` and requests provenance for the five archives and their checksum manifest. Because this writes entries to the public transparency log, dispatch only approved runs and record the run URL and source SHA.

The shared helper's `--validation` mode pins the certificate identity to `https://github.com/Chaebin-Park/naru/.github/workflows/release-attestation-validation.yml@refs/heads/ci/release-attestation-validation` and the source ref to `refs/heads/ci/release-attestation-validation`, keeping the canonical repository ID and all other constraints. This flag is mutually exclusive with `--version` and must never be used to accept production releases.

Validation succeeds only when the helper accepts all six subjects and every negative probe fails as expected. Using the same verified bundle, the run verifies rejection of changed bytes, a different workflow identity, a different source commit and an empty bundle for absent evidence. Changed-byte and absent-evidence probes run through the shared helper, while wrong-workflow and wrong-source probes invoke `gh` directly with all other constraints kept intact. Any negative probe that succeeds fails the job. The workflow has no release publishing step.

## Existing release verification evidence

On 2026-12-01, the shared helper and GitHub CLI 2.96.0 verified these existing v0.3.0 subjects with their downloaded bundles and independently established source `54c654b3166491d2fd95b61ea6964d58bf9aa7f5`.

| Subject | SHA-256 | Result |
| --- | --- | --- |
| `SHA256SUMS` | `c618f90a9acc780635a389df303622215ab2ed541912655495ca70cab8e3d26b` | Accepted with certificate repository ID `1443888618` |
| `naru_0.3.0_darwin_arm64.tar.gz` | `08d1157629c3ad1ed30b99544fdd98ddbfad73308f7417a999dc4186773daea7` | Accepted with certificate repository ID `1443888618` |

Each subject was also verified again with only the helper's expected repository ID changed to `1443888619` in a test process's memory. Both runs rejected the genuine certificate with exit `1` and no success output. The shipped helper exposes no expected-ID override. These checks used the installed CLI's normal trust material and did not establish offline operation, sign new artifacts or run the updated signing workflows.

## Go component inventory

For v0.5.0 and later, authenticate the archive and `SHA256SUMS` as described above and compare the archive digest first. After extraction, compare the SHA-256 of `naru` or `naru.exe` with `binary.sha256` inside `GO-COMPONENTS.json`. The archive attestation covers `GO-COMPONENTS.json`, and there is no separate inventory signature. Earlier releases including v0.3.0 and v0.4.1 remain unchanged and their provenance does not require an inventory.

Schema 1 records the target, compiler, selected build settings and contributing Go modules decoded from the binary. A dependency's `h1:` sum covers module content, a versioned replacement carries its effective sum under `replace`, and the main module stays `(devel)`. The packager supplies the requested version and revision separately, so those fields alone cannot establish the injected CLI version or source identity.

Identical executable bytes and explicit inputs produce identical inventory bytes. Archive reproducibility and foreign-platform runtime support require separate evidence. Because the Go decoder can omit unknown records or overwrite repeated raw fields, the inventory describes decoded fields only. It does not provide a full SBOM, license inventory or vulnerability clearance, and filtering build settings does not scan a binary for secrets.
