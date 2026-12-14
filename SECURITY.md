# Security Policy

## Reporting a vulnerability

Report vulnerabilities in C4 privately through **Security > Report a vulnerability** on the [c4 repository](https://github.com/CR1MS0N-Operator/c4/security). Do not open a public issue for an undisclosed vulnerability.

Please include:

- What is affected and the security impact
- Steps to reproduce or a proof of concept
- The affected commit or `c4 --version` output
- Whether the issue requires a particular configuration, provider, or platform
- Any suggested fix, if you have one

Examples of in-scope reports include credential or secret exposure, unsafe TLS behavior, command/query/path injection, unsafe process or filesystem teardown, terminal escape injection, CI supply-chain weaknesses, and lifecycle behavior that affects infrastructure or data outside the selected instance.

## Security documentation

- [Threat model](docs/security/threat-model.md) — assets, trust boundaries, attacker profiles, and security invariants
- [Operator security guide](docs/security/operator-guide.md) — secure configuration and operation for adopters
- [Deterministic scanning](docs/security/secscan.md) — local and CI `secscan` policy, triage, and suppression rules

C4 is intended for external, multi-user adoption. Security findings are assessed for downstream users, not waived as single-operator-only. There are currently no accepted security risks.

## Supported versions

Only the latest state of the `main` branch is supported. There are no supported historical release lines or backport branches at this time.

## Responsible use

C4 is intended for use against infrastructure you own or are authorized to test. Unauthorized deployment of C2 infrastructure may violate applicable laws and policies; operators are responsible for ensuring authorization before use.

## Hardening expectations for contributions

- Preserve private permissions for configuration, state, logs, and process identity files.
- Keep Mythic TLS verification enabled by default and never add a silent cleartext or unverified fallback.
- Pass untrusted GraphQL values as variables; never format them into query text.
- Use argument vectors for fixed executables. Treat exec-provider shell commands as trusted local configuration, not untrusted input.
- Terminate only process groups whose deploy token has been verified.
- Keep destructive filesystem operations separately confirmed, path-constrained, and checked for overlapping users.
- Pin GitHub Actions and reusable workflows to full commit SHAs and keep token permissions minimal.
- Run the checks in [CONTRIBUTING.md](CONTRIBUTING.md) and the deterministic scan in [docs/security/secscan.md](docs/security/secscan.md) before opening a pull request.
