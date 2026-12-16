# Release artifact trust policy

Attested releases use GitHub Artifact Attestations with the public
Sigstore instance. The GitHub-hosted release workflow in
`Chaebin-Park/naru` obtains a short-lived credential through GitHub Actions
OIDC. GitHub stores the bundle and the public transparency log records the
signing event. A managed key would require custody, rotation, revocation and
distribution of a trusted verification key. The keyless model avoids those
operational requirements and depends on GitHub's workflow identity and
Sigstore's trust infrastructure. GitHub lists artifact attestations for public
repositories on its current plans and does not charge for standard hosted
runner compute on public repositories.
[GitHub artifact attestations](https://docs.github.com/en/actions/concepts/security/artifact-attestations)
[Sigstore identity-based signing](https://docs.sigstore.dev/cosign/signing/overview/)
[GitHub Actions billing](https://docs.github.com/en/actions/concepts/billing-and-usage)

## Production identity and permissions

- Require canonical repository `Chaebin-Park/naru` and immutable repository ID
  `1443888618` in every verified signing certificate. The ID was established
  independently through GitHub's repository API, not from an artifact or bundle.
  Both signing jobs also require this ID alongside their name and ref conditions.
- Trust `Chaebin-Park/naru/.github/workflows/release.yml` and the exact
  certificate identity
  `https://github.com/Chaebin-Park/naru/.github/workflows/release.yml@refs/tags/<version>`.
  The OIDC issuer is `https://token.actions.githubusercontent.com`.
- The maintainer identifies an approved version tag and its full peeled source
  commit. Checkout and packaging must use that exact commit. The workflow must
  be reviewed at that commit. Its signer digest and the source digest must both
  match the approved commit.
- Build on a GitHub-hosted runner, pin actions by full commit SHA, and grant the
  attestation job only `contents: read`, `id-token: write`, and
  `attestations: write`. Publication is a separate authorized operation.
- Forks and pull request events receive no signing or publication permissions.
  The isolated validation workflow uses its own signer identity and a test
  ref. Its attestations fail production identity and ref checks.
  [GitHub workflow permissions for attestations](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations)

## Artifacts and verification

Attest the five final platform archive byte streams and the final
`SHA256SUMS` file with SLSA Provenance v1. Each archive must have a matching
bundle subject digest. Verify the checksum manifest before using it to check
the five archive hashes. Verify each archive's attestation before extraction,
then check its embedded version and source metadata. Establish the version
and expected full 40-character lowercase commit SHA from the approved release
record independently of the downloaded archive and bundle. Review the workflow
at that commit. Confirm the expected repository identity through a separate
trusted channel; the canonical API lookup is:

```sh
gh api repos/Chaebin-Park/naru --jq .id
```

The expected ID is `1443888618`. A different API result requires investigation;
do not change the expected ID to match a downloaded bundle. GitHub documents
that `--repo` alone compares historical names when using a local bundle and
cannot detect reuse of those names.
[GitHub's offline repository identity guidance](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/verify-attestations-offline#confirming-the-repository-in-an-offline-environment)

Use Python 3, a trusted GitHub CLI supporting the required verification flags,
and `scripts/verify-release.py` from a separately reviewed local checkout.
Review and trust this helper before running it: a script supplied alongside
untrusted downloaded artifacts cannot establish their trust. Set
`trusted_checkout` to that checkout and `version` and `source_commit` to the
independently approved release inputs. Run the helper for `SHA256SUMS` first,
then for each archive before checking hashes, extracting or running it:

```sh
python3 -B "$trusted_checkout/scripts/verify-release.py" "$artifact" \
  --source "$source_commit" --version "$version"

# To supply a local bundle instead of retrieving attestations from GitHub:
python3 -B "$trusted_checkout/scripts/verify-release.py" "$artifact" \
  --source "$source_commit" --version "$version" --bundle "$bundle"
```

The helper fixes the repository, exact production workflow certificate
identity, OIDC issuer, signer **and** source digests, exact `refs/tags/<version>`
ref, SLSA Provenance v1 predicate and denial of self-hosted runners. Production
versions must have the form `vX.Y.Z` with no leading zeroes. Artifact and bundle
paths must name existing regular files and are passed as absolute argument
values without a shell. Use `./-name` for a filename beginning with a dash, or
place the artifact after `--` at the end of the command.

Only a zero exit from `gh attestation verify --format json` permits inspection
of its unfiltered output. Every row must contain a string
`verificationResult.signature.certificate.sourceRepositoryIdentifier` equal
to `1443888618`. The helper never takes identity from `statement.predicate`,
whose contents are controlled by the originating workflow, or parses the
unverified bundle itself. It rejects duplicate keys anywhere, malformed UTF-8
or JSON, empty/non-array results, invalid intermediate objects, and missing,
non-string or mismatched IDs, including a mismatch in just one row. Parsing
is limited to 4 MiB, and verifier execution to 120 seconds; timeout, oversized
output and unavailable tools fail closed. Nonzero verifier status is preserved
and any partial output is discarded. Diagnostics omit raw verifier output and
local paths. There are no identity overrides or extra verifier arguments.
[GitHub CLI verification flags](https://cli.github.com/manual/gh_attestation_verify)

The online helper's `--bundle` option alone does not establish offline verification.
For disconnected hosts, use the [offline kit procedure](offline-release.md)
([한국어](offline-release.ko.md)). It requires a fresh authenticated Public Good
export on a trusted connected host and a separately approved fingerprint.
The reviewed [gh 2.96.0 export implementation](https://github.com/cli/cli/blob/b300f2ec7ec9dc9addc39b2ad88c54097ded7ca0/pkg/cmd/attestation/trustedroot/trustedroot.go)
orders Public Good before GitHub. Other versions require review before use.
The kit shares the production verifier and cannot select validation mode.
Later revocations are invisible until trusted materials are refreshed.
[Offline verification guidance](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/verify-attestations-offline)

| Evidence | Required decision |
| --- | --- |
| Approved workflow, tag, source commit, canonical certificate ID and matching artifact digest | Accept only if the helper exits zero and archive metadata agrees |
| Changed bytes or mismatched digest | Reject |
| Different workflow, repository, issuer or self-hosted runner | Reject |
| Different source commit or ref, even with valid signature | Reject |
| Missing evidence, wrong predicate or verifier failure | Reject |
| Missing, wrong or mixed certificate repository IDs; ambiguous verifier JSON | Reject |

This policy binds artifact bytes to the approved signing identity. It does not
prove runtime behavior, reproducible builds, absence of vulnerabilities, or
that a trusted workflow acted honestly. A compromised or malicious approved
workflow can still sign malicious bytes. Trust in the reviewed helper, local
Python/CLI, approved source, GitHub OIDC and Sigstore remains necessary.

## Expiration and recovery

Sigstore verifies the short-lived certificate against trusted signing-time
evidence. Do not accept an invalid timestamp or bypass the verifier when
trust material is unavailable. If the workflow, runner or release identity
is suspected of compromise, suspend signing and distribution, identify
affected versions and digests, and publish an advisory. Recover the trusted
workflow, review a new source commit and release under a new approved version.
Treat affected digests as rejected even if their historical signatures
still verify. Keep the original verification evidence for incident review.
[Sigstore timestamp verification](https://docs.sigstore.dev/cosign/verifying/timestamps/)

The v0.2.0 release is unsigned. The [isolated validation run](https://github.com/Chaebin-Park/naru/actions/runs/45142636900)
verified all six subjects and rejected each planned mismatch at source commit
`a02bb26f68770e62a323620726b3fb0f1e46e8a7`.

## Production run

Dispatch `release.yml` at the approved version tag with its full peeled
commit as `source_commit`. The job checks the workflow and checkout revision,
builds and attests the five archives and manifest, verifies each subject,
and provides the exact bytes as the `naru-release` Actions artifact.
The maintainer verifies the downloaded bytes and publishes them in a separate
GitHub release operation. The workflow has no publication permission.

## Isolated validation run

The manual `release-attestation-validation.yml` workflow accepts only the
dedicated `ci/release-attestation-validation` branch of the canonical public
repository. The supplied commit must match the workflow and checkout commit.
The run creates test archives marked `v0.0.0` and requests provenance for the
five archives and their checksum manifest. This creates public transparency
log entries. Dispatch only an approved run and record its URL and source SHA.

The shared helper's explicit `--validation` mode fixes the certificate identity
to `https://github.com/Chaebin-Park/naru/.github/workflows/release-attestation-validation.yml@refs/heads/ci/release-attestation-validation`
and the source ref to `refs/heads/ci/release-attestation-validation`. It requires
the same canonical repository ID and all other constraints. This mode is
mutually exclusive with production `--version`; do not use it to accept
production releases.

The validation requires successful helper verification of all six subjects.
Using the same verified bundle, the run then checks that changed bytes, a
different workflow identity and a
different source commit are each rejected. A separate empty bundle checks
absent evidence. Changed-byte and absent-evidence probes use the shared helper;
wrong-workflow and wrong-source probes call `gh` directly with the other
constraints retained, and any successful negative probe fails the job. The
workflow has no release publishing step.

## Existing release verification evidence

On 2026-12-01, the shared helper and GitHub CLI 2.96.0 verified these existing
v0.3.0 subjects with their downloaded bundles and independently established
source `54c654b3166491d2fd95b61ea6964d58bf9aa7f5`:

| Subject | SHA-256 | Result |
| --- | --- | --- |
| `SHA256SUMS` | `c618f90a9acc780635a389df303622215ab2ed541912655495ca70cab8e3d26b` | Accepted; certificate repository ID `1443888618` |
| `naru_0.3.0_darwin_arm64.tar.gz` | `08d1157629c3ad1ed30b99544fdd98ddbfad73308f7417a999dc4186773daea7` | Accepted; certificate repository ID `1443888618` |

Each subject was also cryptographically verified again with only the helper's
expected repository ID changed to `1443888619` in a test process's memory.
Both comparisons rejected the genuine certificate with exit 1 and no success
output. The shipped helper has no expected-ID override. These checks used
the installed CLI's normal trust material; they did not establish offline
operation, sign new artifacts, or run the updated signing workflows.

## Go component inventory

For v0.5.0 and later, first authenticate the archive and checksum manifest as described above and compare the archive digest. After extraction, compare the SHA-256 of `naru` or `naru.exe` with `binary.sha256` in `GO-COMPONENTS.json`. The archive attestation covers this member. There is no separate inventory signature. Earlier releases including v0.3.0 and v0.4.1 remain unchanged and their provenance does not require an inventory.

Schema 1 records the target, compiler, selected build settings and contributing Go modules from the binary. A dependency's `h1:` sum covers module content. A versioned replacement carries its effective sum under `replace`. The main module remains `(devel)`. The packager supplies the requested version and revision separately. They cannot establish the injected CLI version or source identity on their own.

The same executable bytes and explicit inputs produce identical inventory bytes. Archive reproducibility and foreign-platform runtime support require separate evidence. The Go decoder can omit unknown records or overwrite repeated raw fields. The inventory describes decoded fields only. It does not cover a full SBOM, licenses or vulnerability clearance. Filtering build settings does not scan a binary for secrets.
