# ADR 0004: Verify process groups with per-deploy tokens

- Status: Accepted
- Date: 2026-12-13 (documented retroactively from current implementation)

## Context

Detached process lifecycle needs a teardown record, but a numeric process group ID alone is not proof of ownership. A group can be gone, recycled by an unrelated job, or left without the environment C4 expects. Signalling a group based only on the recorded number could kill the wrong process.

Exec providers and Sliver both need the same guarantee: after a detached start command returns, C4 should be able to stop the workload it started without accidentally signalling an unrelated process group.

## Decision

Use a process group plus a random per-deploy identity token as the ownership record.

- Deploy starts the command detached in a new process group where supported.
- C4 injects a random `C4_DEPLOY_TOKEN` into the start environment, replacing any inherited value.
- After the process settles, C4 verifies through Linux `/proc` that a live group member still carries that token.
- Only a verified group is recorded as `<pgid> <token>` in a private pid file.
- A second deploy is refused while the verified group is live, and lifecycle operations serialize through a per-provider advisory lock where the platform supports it.
- Destroy verifies the group again before signalling it; an unverifiable group is left alone and reported.
- If a just-started process cannot be verified and no configured stop path exists, deploy kills that new group rather than leaving it unmanaged.

## Consequences

Positive:

- Process-group ID reuse does not become permission to kill an unrelated workload.
- Deploy can roll back immediately when the process cannot be managed safely.
- Exec providers and Sliver share the same supervisor instead of maintaining divergent process rules.

Costs:

- Token verification is Linux-specific because it reads `/proc`.
- Launchers that scrub environment variables can be unverifiable and may need a `stop` command.
- Process lifecycle is more complex than storing a PID.

## Evidence

- The supervisor and pid-file format are implemented in [`pkg/execprovider/provider.go`](../../pkg/execprovider/provider.go).
- Linux environment inspection lives in `pkg/execprovider/proc_linux.go`; unsupported platforms fail closed.
- Sliver reuses the tracked process-group mechanism in [`pkg/sliver/provider.go`](../../pkg/sliver/provider.go).
- Tests cover group teardown, refusal while running, lifecycle locking, daemonized launchers, unverified groups, pid-write rollback, environment scrubbing, special log targets, zombie/process-state handling, and stop-command fallback in `pkg/execprovider/provider_test.go` and `pkg/execprovider/proc_linux_test.go`.
