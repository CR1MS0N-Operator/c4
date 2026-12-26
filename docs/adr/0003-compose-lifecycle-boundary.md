# ADR 0003: Use Compose as the container lifecycle boundary

- Status: Accepted
- Date: 2026-12-13 (documented retroactively from current implementation)

## Context

Mythic and AdaptixC2 already define their container lifecycle through Docker Compose files. Their projects contain multiple services, build/runtime profiles, bind mounts, named volumes, and upstream-specific networking assumptions.

Reimplementing that lifecycle through the Docker API would duplicate Compose's model and create drift between C4 and upstream framework deployments. Direct container operations would also make it harder to reason about project ownership, overrides, and named volumes.

## Decision

Use the `docker compose` CLI as the container lifecycle boundary, driven through `pkg/docker`.

- Lifecycle input is an existing Compose file or project directory, not a generated template.
- Compose project names are explicit and default to the provider name.
- Compose file discovery follows standard base/override behavior.
- Adaptix uses its upstream `build-server-ext` and `runtime` profiles rather than flattening them into one operation.
- Inventory uses Compose project labels and Docker inspection; ambiguous volumes are reported rather than assumed safe to remove.

## Consequences

Positive:

- C4 tracks upstream deployment semantics instead of maintaining a parallel container model.
- Operators can inspect the same project with ordinary Docker Compose commands.
- Build, runtime, stop, and teardown semantics remain understandable.

Costs:

- Docker Engine and Compose v2 are required for Mythic and Adaptix lifecycle commands.
- Docker CLI output and availability become part of operational error handling.
- C4 must still resolve ownership questions Compose itself cannot answer, such as retired or external volumes.

## Evidence

- `pkg/docker/compose.go` shells out to `docker compose` and centralizes socket normalization, file discovery, profiles, inventory, and mount checks.
- Mythic lifecycle calls the Compose manager from [`pkg/mythic/lifecycle.go`](../../pkg/mythic/lifecycle.go).
- Adaptix build/runtime profiles are orchestrated in [`pkg/adaptix/provider.go`](../../pkg/adaptix/provider.go).
- Compose file discovery, override inclusion, external-volume parsing, mount-source resolution, and retired-volume behavior are covered in [`pkg/docker/compose_test.go`](../../pkg/docker/compose_test.go).
