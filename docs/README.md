# C4 documentation wiki

This directory is C4's in-repo wiki. It is organized around the way an operator, contributor, or reviewer approaches the project: first prove the CLI safely, then configure real infrastructure, then understand the design decisions and where the project is going.

## Start here

| Audience | Read first | Then |
| --- | --- | --- |
| New operator | [Quickstart](QUICKSTART.md) | [Usage guide](USAGE.md), [Configuration reference](CONFIGURATION.md) |
| Operator hardening or exposing a service | [Operator security guide](security/operator-guide.md) | [Threat model](security/threat-model.md), [Security policy](../SECURITY.md) |
| Operator debugging a deployment | [Troubleshooting](TROUBLESHOOTING.md) | Provider-specific sections in [Usage](USAGE.md) |
| Contributor or reviewer | [Architecture](../ARCHITECTURE.md) | [ADRs](adr/README.md), [Contributing](../CONTRIBUTING.md), [Deterministic scanning](security/secscan.md) |
| Maintainer planning work | [Roadmap](../ROADMAP.md) | [ADRs](adr/README.md), [Changelog](../CHANGELOG.md) |

## Core documentation

- [Quickstart](QUICKSTART.md) — install, initialize, and run the safe no-C2 demo path.
- [Usage guide](USAGE.md) — complete operator manual, command reference, provider lifecycle semantics, detection, logging, and Mythic TLS.
- [Configuration reference](CONFIGURATION.md) — every `c4.toml` section and exec-provider YAML key, including state files and permissions.
- [Architecture](../ARCHITECTURE.md) — package layout, runtime flow, provider boundary, lifecycle safety model, and Mermaid diagrams.
- [Glossary](../GLOSSARY.md) — canonical domain terminology for providers, instances, and CLI contracts.
- [JSON output contract](JSON-CONTRACT.md) — versioned `v1` stdout JSON envelope (`-o/--output json`).
- [AdaptixC2 and Sliver API spike](ADAPTIX-SLIVER-API-SPIKE.md) — feasibility assessment for read-only inventory APIs and stdlib/security constraints.
- [Troubleshooting](TROUBLESHOOTING.md) — symptom-to-cause-to-fix guide for configuration, Compose, process, and TLS failures.
- [Roadmap](../ROADMAP.md) — scoped, evidence-based directions derived from current repository gaps.

## Security documentation

- [Security policy](../SECURITY.md) — private vulnerability reporting, supported-version policy, authorized-use boundary, and contribution hardening expectations.
- [Threat model](security/threat-model.md) — assets, trust boundaries, attacker profiles, and security invariants future changes must preserve.
- [Operator security guide](security/operator-guide.md) — secure deployment and operation for adopters, especially before exposing any listener or endpoint.
- [Deterministic scanning](security/secscan.md) — local and CI `secscan` usage, triage standards, suppression rules, and scanner pin updates.

## Decisions

Architecture decision records live in [`docs/adr/`](adr/README.md). They document why C4 is a control plane rather than an installer, why Compose and process supervision have different boundaries, why exec providers exist, and why destructive operations fail closed.

Start with the [ADR index](adr/README.md). ADRs are historical records: update them only for clarity, and supersede them with a new ADR when a decision changes.

## Demo

- [Terminal demo](demo/README.md) — what the recording shows and how to regenerate it.
- [Recorded CLI demo](demo/c4-demo.gif) — a safe exec-provider lifecycle using a local demo service, embedded in the [project README](../README.md).
- [Demo tape](demo/c4-demo.tape) and [preparation script](demo/prepare-demo.sh) — the reproducible source of the recording.

## Project reference

- [Project README](../README.md) — front-door overview and support matrix.
- [Security policy](../SECURITY.md) — vulnerability reporting and the entry point for security documentation.
- [Contributing](../CONTRIBUTING.md) — development setup, checks, commit conventions, and guardrails.
- [Changelog](../CHANGELOG.md) — release history and unreleased changes.
- [Worktree runbook](../WORKTREES.md) — isolated dispatch workflow for treehouse workers.
- [Branch protection](../.github/BRANCH_PROTECTION.md) — recommended GitHub protection rules and required checks.

## Documentation contract

1. **Live behavior wins.** Documentation describes the current `main` implementation. When code and docs disagree, treat the docs as a bug and verify with the CLI or tests before editing.
2. **No aspirational commands.** Examples must either work today or be explicitly marked as planned in the roadmap.
3. **No secrets or live endpoints.** Use loopback, RFC 5737 documentation addresses, and obviously synthetic values.
4. **Provider limits stay explicit.** Do not imply AdaptixC2, Sliver, Havoc, or exec-provider API operations that are not implemented.
5. **Destructive semantics stay prominent.** Any documentation for `destroy` must distinguish infrastructure teardown from host-data deletion.
6. **Diagrams are maintained as text.** Architecture diagrams use Mermaid so diffs remain reviewable.
7. **The demo is reproducible.** Changes to visible CLI behavior must be reflected in [`docs/demo/c4-demo.tape`](demo/c4-demo.tape) and the regenerated GIF.
