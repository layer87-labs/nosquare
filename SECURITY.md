# Security

## Report a problem

Please do not open a public issue. Use [private vulnerability reporting](https://github.com/layer87-labs/nosquare/security/advisories/new) on GitHub. Say what an attacker can do, and how to see it: a file, a command or a request is best. Do not send data of a real building.

You get an answer within a week. This is a small project without a bug bounty. We name you in the advisory if you like.

## Versions

Only the latest release gets fixes.

## What counts

| Part | Examples of a problem |
|---|---|
| Reading files | a building, PDF or geometry that makes the program write outside its directory, run something, or use unlimited time or memory |
| Viewer and exported pages | a building that runs script, or a page that sends data anywhere |
| Server | seeing or changing a building without the right to, learning who has an account, stopping the service for others |
| Releases | a download, image or chart that does not match its checksum, signature or provenance |

A wrong dimension is a bug, not a security problem: please open an issue.

## Known problems in what we use

The released image is scanned every day. When a library, Go or the base image has a known problem and there is a version without it, that version is tested, merged and released without waiting for anybody. A problem that stays is an [issue](https://github.com/layer87-labs/nosquare/labels/security).

## Check a download

Every release has `SHA256SUMS`, a signature of it and a signed provenance that says which commit and workflow built the files. No key is needed: the signature belongs to the release workflow of this repository.

```sh
sha256sum --check --ignore-missing SHA256SUMS      # macOS: shasum -a 256 --check --ignore-missing SHA256SUMS
gh attestation verify <archive> --repo layer87-labs/nosquare
cosign verify-blob SHA256SUMS --bundle SHA256SUMS.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/layer87-labs/nosquare/\.github/workflows/release\.yml@refs/(heads/main|tags/v[0-9.]+)$'
```

Releases up to 0.6.1 were signed for their tag, newer ones for `main`.

On Windows, compare the output of `Get-FileHash <archive>` with the line in `SHA256SUMS`. [Running the server](docs/operations.md#image) says how to check the image and the chart.

The programs are not signed by a developer registered with Apple or Microsoft, so both systems warn. When the checksum is right:

- **macOS:** `xattr -d com.apple.quarantine nosquare`, or allow the program in System Settings, Privacy & Security, after the first attempt.
- **Windows:** in the window of SmartScreen choose "More info", then "Run anyway".
