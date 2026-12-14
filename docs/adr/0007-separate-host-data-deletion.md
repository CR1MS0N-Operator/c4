# ADR 0007: Separate infrastructure teardown from host-data deletion

- Status: Accepted
- Date: 2026-12-13 (documented retroactively from current implementation)

## Context

C2 data can outlive containers or processes: Mythic has a configured host data directory, AdaptixC2 has a source checkout and generated `server-dist` files, Sliver has an application root, and exec providers have operator-owned installations and YAML state.

A single `destroy` flag should not silently erase all of those things. Compose/project labels, directory names, and process IDs are not enough evidence to prove that arbitrary host data belongs only to the object being destroyed.

## Decision

Separate three operations:

1. **Stop** preserves restorable lifecycle state and data.
2. **Destroy** removes the selected lifecycle infrastructure after confirmation or `--force`.
3. **Host-data deletion** is a separate explicit decision after teardown, even when `--force` skips the infrastructure prompt.

Deletion fails closed when ownership cannot be proven:

- Mythic checks running and stopped container mounts before offering deletion and again after confirmation, and refuses broad operating-system, credential, configuration, personal-data, or container-runtime locations.
- Adaptix destroys Compose objects but leaves source checkout and `server-dist`; ambiguous volumes are reported rather than removed.
- Sliver refuses broad roots and fails closed while a live process may use an overlapping root through `SLIVER_ROOT_DIR` or Sliver's passwd-home `.sliver` default.
- Exec-provider destroy stops work but does not remove YAML, source checkouts, or framework data.

## Consequences

Positive:

- A recycled name, stale config, or overlapping mount cannot turn infrastructure teardown into accidental host-data deletion.
- Operators can tear down infrastructure while preserving forensic or reusable data.
- Destructive behavior remains explainable in scripts and incident review.

Costs:

- Complete removal can require two answers.
- Ambiguous leftovers may require manual inspection.
- Safe deletion can be skipped even when the operator expected it, because safety outranks convenience.

## Evidence

- Mythic teardown and purge checks are in [`cmd/destroy.go`](../../cmd/destroy.go) and [`pkg/mythic/lifecycle.go`](../../pkg/mythic/lifecycle.go).
- Adaptix teardown semantics are in [`pkg/adaptix/provider.go`](../../pkg/adaptix/provider.go).
- Sliver root validation and purge checks are in [`pkg/sliver/provider.go`](../../pkg/sliver/provider.go) and [`cmd/sliver.go`](../../cmd/sliver.go).
- Tests cover force behavior, revalidated inventory, declined/EOF purge answers, mounted data, broad-location refusal, post-confirmation rechecks, blank paths, symlink resolution, retired volumes, and external-volume preservation in `cmd/destroy_test.go`.
