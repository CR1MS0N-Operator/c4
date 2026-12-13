# ADR 0005: Use YAML exec providers as the generic integration boundary

- Status: Accepted
- Date: 2026-12-13 (documented retroactively from current implementation)

## Context

Havoc and custom C2 tools do not have native C4 providers or a common framework API. Operators still need a consistent way to expose local lifecycle commands through `deploy`, `status`, and `destroy` without adding application code for every tool.

A plugin API would imply sandboxing, versioning, discovery, and capability negotiation that C4 does not currently provide. A generic shell-command wrapper is smaller, but only safe if its trust boundary and limits are explicit.

## Decision

Use operator-owned YAML files in `~/.c4/providers/` as the generic integration boundary.

Each file declares:

- `type: exec`;
- a provider `name`;
- local `start` and optional `stop` shell commands;
- an optional HTTP or shell health check;
- timeout and log-path settings.

Exec providers are trusted local configuration, not untrusted plugins. Names are constrained so provider state cannot escape the provider directory, shell syntax is validated without executing commands, and lifecycle operations use the shared token-verified process supervisor. They support command lifecycle and health only; framework-specific listener, callback, payload, and API operations remain unsupported unless a native provider implements them.

## Consequences

Positive:

- New command-backed tools require no C4 code changes.
- The schema is reviewable and lives beside operator-owned state files.
- The same process-supervision safeguards apply to arbitrary local commands.

Costs:

- YAML commands execute through a shell and must be treated as trusted code.
- Exec providers cannot offer framework API operations.
- Detection scaffolds are placeholders, not safe generated lifecycle definitions.
- Current provider loading is fixed to `$HOME/.c4/providers`, even when `--config` initializes a provider directory elsewhere.

## Evidence

- Schema parsing, provider-name validation, shell syntax validation, health checks, lifecycle locking, process tracking, and unsupported API methods are implemented in [`pkg/execprovider/provider.go`](../../pkg/execprovider/provider.go).
- Provider loading is hard-coded to `$HOME/.c4/providers` in [`cmd/status.go`](../../cmd/status.go).
- `detect --apply` generates placeholder YAML only, validates generated names, and avoids overwriting existing files; see [`cmd/detect.go`](../../cmd/detect.go).
- Lifecycle routing and native-name collision behavior are covered by `cmd/destroy_test.go` tests including `TestLifecycleCommandsExposeExecSelectionFlag` and `TestExecFlagSelectsCollidingWrapper`.
