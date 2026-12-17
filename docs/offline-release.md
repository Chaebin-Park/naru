# Verify a naru release offline

[한국어](offline-release.ko.md) · [Production trust policy](release-trust.md)

You prepare a verification kit on a connected host, carry it to a disconnected host and verify it there. Each side needs:

- A trusted macOS or Linux host with Python 3.9+.
- **GitHub CLI 2.96.0**. This version is required because the export format and authority order were reviewed for it.
- A trusted PATH.
- A separately reviewed checkout containing both `scripts/offline-release.py` and `scripts/verify-release.py`. Run every command from that checkout.

Never run tools supplied by the transfer medium.

## 1. Approve the release

Obtain the production tag and its full 40-character lowercase commit from the maintainer's authenticated approval record. Review the signing workflow at that commit. A tag or checksum copied only from the download is insufficient. Set `version` and `source_commit` from the approved record. Use new directories under a private, writable parent.

## 2. Prepare online

Use a connected host with GitHub access for the release and attestation downloads. Set `work` to an existing protected directory.

```sh
gh release download "$version" --repo Chaebin-Park/naru --dir "$work/assets"
python3 -I -B scripts/offline-release.py prepare \
  --version "$version" --source "$source_commit" \
  --assets "$work/assets" --kit "$work/kit"
```

The tool uses a fresh GitHub CLI configuration and cache for a default trusted-root export. It requires successful retrieval of both authorities. It retains the original first line for Sigstore Public Good and discards the GitHub authority. Trust comes from the trusted CLI distribution and its TUF refresh. The issuer names only check the expected format. If refresh fails, stop and investigate. Do not use a partial export or an old cache.

Preparation verifies six assets before writing a 13-file kit. Copy the five archives, `SHA256SUMS`, their six matching `.jsonl` bundles and `public-good.jsonl` together. A single signed statement can cover multiple files, so bundle bytes can coincide. Transfer regular files without links, additional files or newline conversion.

## 3. Protect the approval separately

Record the **printed Public Good SHA-256**, release tag, full commit, export time and intended recipient in an authenticated approval channel separate from the kit. Confirm them on the receiving side. A sibling digest, a fingerprint calculated from the received root, or a replacement root with the same labels cannot establish trust. Keep the checkout and tools independent of the kit.

## 4. Verify offline

Disconnect or isolate the receiving host using your own controls. The script supplies local evidence and fresh, credential-free CLI configuration. It does not disable networking. Set `received_kit` to the copied folder, `verified` to a new directory under a protected parent, and `root_sha256`, `version` and `source_commit` from the separate approval.

```sh
python3 -I -B scripts/offline-release.py verify \
  --version "$version" --source "$source_commit" \
  --kit "$received_kit" --root-sha256 "$root_sha256" --output "$verified"
```

Require exit 0 and the success message. Then use only files in the new output directory.

The verifier checks the pinned root, the manifest first and every archive using the production policy, including repository ID `1443888618`. It compares all five SHA-256 entries against the verified bytes. Nothing is extracted or executed. Each archive is limited to 128 MiB and each evidence file to 8 MiB.

## If verification fails

Discard partial output and use a fresh destination, also after an interruption. Reconfirm the approval, tools and transferred bytes. Never bypass a failure by changing the expected digest or source to match received data.

## Keep the kit current

Offline checks cannot discover later revocations or trust changes. Refresh on a connected trusted host before each transfer and after any advisory, trust change or suspected compromise. Obtain a new approval before reuse.

The six GitHub release assets are unchanged in number. The kit is prepared locally and is not an additional signed asset.
