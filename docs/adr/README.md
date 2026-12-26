# Architecture decision records

[← Documentation wiki](../README.md) · [Architecture](../../ARCHITECTURE.md)

ADRs record the decisions that constrain C4's implementation. They are written against the current repository and cite the code/tests that make the decision visible.

## Index

| ADR | Decision | Status |
| --- | --- | --- |
| [0001](0001-control-plane-not-installer.md) | C4 is a control plane, not an installer | Accepted |
| [0002](0002-explicit-provider-wiring.md) | Keep provider wiring explicit rather than adding a premature dynamic registry | Accepted |
| [0003](0003-compose-lifecycle-boundary.md) | Use Docker Compose as the container lifecycle boundary | Accepted |
| [0004](0004-token-verified-process-groups.md) | Verify process groups with per-deploy tokens before signalling them | Accepted |
| [0005](0005-exec-provider-yaml-boundary.md) | Use operator-owned YAML exec providers as the generic integration boundary | Accepted |
| [0006](0006-mythic-graphql-tls.md) | Treat Mythic GraphQL TLS as an explicit operator trust decision | Accepted |
| [0007](0007-separate-host-data-deletion.md) | Separate infrastructure teardown from host-data deletion | Accepted |
| [0008](0008-versioned-json-output-contract.md) | Versioned stdout JSON contract via `-o/--output` separate from `--json` logs | Accepted |
| [0009](0009-secret-file-and-env-override-precedence.md) | Secret file and environment override precedence for Mythic credentials | Accepted |

## How to use these records

- Read an ADR before changing the boundary it describes.
- Do not rewrite history to make an old ADR look correct. Add a new ADR that supersedes it when the decision changes.
- Keep ADRs scoped. Implementation details belong in architecture and usage documentation unless they explain why the decision exists.
- Link tests that demonstrate the decision. A decision without a test or enforcement point is only a preference.

## Template

```markdown
# ADR NNNN: Title

- Status: Proposed | Accepted | Superseded by [ADR NNNN](NNNN-title.md)
- Date: YYYY-MM-DD

## Context

## Decision

## Consequences

## Evidence
```
