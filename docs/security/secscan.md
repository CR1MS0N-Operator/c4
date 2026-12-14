# Deterministic security scanning in c4

[Security policy](../../SECURITY.md) · [Threat model](threat-model.md) · [Operator security guide](operator-guide.md)

C4 uses the estate's `secscan` deterministic security scanner. The same Go binary can run locally, in any agent/model harness, and in CI; it evaluates a fixed rule set and produces byte-identical output for the same tree and scanner commit.

## Repository policy

C4's configuration is [`.security/secscan.json`](../../.security/secscan.json):

- `fail_on = "low"`: every unsuppressed finding fails the scan.
- `scan_docs = false` and `scan_tests = false`: prose and tests are not treated as shipped behavior. Secret rules still scan documentation and test files.
- No baseline is configured. The estate currently has no accepted security risks, so a finding must be fixed, re-rated with evidence, or suppressed inline as a false positive with a reason.

The CI workflow is [`.github/workflows/security-scan.yml`](../../.github/workflows/security-scan.yml). It calls the reusable workflow in `CR1MS0N-Operator/.github` at commit `4fe9190401cc6a0436edbf6c73691b31aa2a7bfb` and builds the scanner from the same commit. Do not change either reference to a branch or tag.

## Run it locally

Use a fresh source checkout and build the binary; do not execute a pre-existing binary of unknown provenance:

```bash
set -eu
SECSCAN_DIR=$(mktemp -d)
git clone https://github.com/CR1MS0N-Operator/.github "$SECSCAN_DIR/src"
git -C "$SECSCAN_DIR/src" checkout 4fe9190401cc6a0436edbf6c73691b31aa2a7bfb
(cd "$SECSCAN_DIR/src/secscan" && GOWORK=off go build -trimpath -o "$SECSCAN_DIR/secscan" ./cmd/secscan)
SECSCAN="$SECSCAN_DIR/secscan"
"$SECSCAN" version
```

From the c4 repository root:

```bash
"$SECSCAN" scan .
"$SECSCAN" scan -format json -out "$SECSCAN_DIR/c4-secscan.json" .
```

`mktemp -d` creates `$SECSCAN_DIR` private to the operator, so reports written there are not world-readable. Flags go before the directory. Exit status is `0` for pass, `1` for findings at or above the configured threshold, and `2` when the scan could not run. Exit `2` is a scan failure to fix, never a pass.

`secscan rules` lists the active rule set. See the upstream [security-scanning documentation](https://github.com/CR1MS0N-Operator/.github/blob/main/docs/security-scanning.md) for rule semantics and report formats.

## Triage standard

Rate every finding by its real behavior in c4 for an external adopter. Do not dismiss or downgrade a finding because the original operator runs c4 in a private lab.

For each finding, choose exactly one outcome:

1. **Real:** fix the code or configuration, then rerun the scan and confirm the fingerprint is gone.
2. **Real, different severity:** record why this repository's exposure raises or lowers the rule severity. Repository-wide re-rating belongs in `severity_overrides`; a one-off false positive does not.
3. **False positive:** suppress only the matched line or the line above it with a reason that cites the non-security behavior:

```go
// secscan:ignore SEC-CRYPTO-WEAK-HASH -- etag for cache validation, not integrity
```

A suppression without reason text is ignored by design. Suppression is for false positives, not risk acceptance.

## Accepted risks and baselines

There are no accepted risks today. Do not add `.security/secscan-baseline.json` or a `baseline` config entry unless the repository owner explicitly accepts that risk. Any future baseline entry needs the finding fingerprint, owner, reason, and expiry, and stale entries must be removed.

## Updating the scanner or workflow pin

Treat the scanner commit as a dependency update:

1. Review the `CR1MS0N-Operator/.github` changes, especially rule changes and the scanner version bump.
2. Update the reusable workflow `@<sha>` pin and the `secscan-ref` input together in `.github/workflows/security-scan.yml` unless there is a documented reason they must differ.
3. Review whether the same commit should update the pinned shared commitlint workflow.
4. Run `secscan` locally and fix or triage new findings in the same pull request.
5. Update this document when the pinned commit or scanner behavior changes.

## Relationship to other checks

`secscan` is additive, not a replacement for c4's normal gates. Pull requests still need gofmt, `go build`, `go vet`, race-enabled tests, govulncheck, and conventional-commit validation. A clean `secscan` does not prove the underlying C2 framework or deployed network posture is secure; use the [operator guide](operator-guide.md) and [threat model](threat-model.md) for those boundaries.
