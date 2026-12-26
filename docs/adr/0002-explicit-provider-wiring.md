# ADR 0002: Keep provider wiring explicit

- Status: Accepted
- Date: 2026-12-13 (documented retroactively from current implementation)

## Context

`pkg/provider` defines a broad interface: lifecycle, listeners, callbacks, payloads, and payload generation. Current provider capabilities are deliberately asymmetric:

- Mythic has Compose lifecycle plus GraphQL API operations.
- AdaptixC2 has Compose lifecycle only.
- Sliver has process lifecycle only.
- Havoc has detection but no native provider.
- Exec providers have command lifecycle only.

A dynamic registry would make capabilities look more interchangeable than they are. It would also invite commands to dispatch into methods that providers can only answer with unsupported errors unless an additional capability model is built first.

## Decision

Keep provider routing explicit in the Cobra command layer. `pkg/provider` is a shared contract and vocabulary, not a plugin discovery system.

- Native names (`mythic`, `adaptix`, `sliver`) route to explicit implementations.
- Exec providers are looked up by configured YAML name.
- `--exec` explicitly selects a wrapper when its name collides with a native provider.
- Unsupported framework operations return explicit errors rather than pretending to work.
- Adding a native provider requires deliberate command wiring and documentation, not merely satisfying the interface.

## Consequences

Positive:

- Command help and errors can describe real support instead of interface-shaped possibilities.
- Provider-specific lifecycle rules remain visible at the call site.
- Unsafe accidental dispatch to a newly discovered provider is avoided.

Costs:

- New native providers require CLI changes in several command files.
- Some routing logic is repeated.
- A future registry should add explicit capability metadata rather than infer capability from method presence.

## Evidence

- Deployment routing is explicit in [`cmd/deploy.go`](../../cmd/deploy.go).
- Native start/stop allow only `mythic`, `adaptix`, and `sliver`; see [`cmd/start.go`](../../cmd/start.go) and [`cmd/stop.go`](../../cmd/stop.go).
- Status separately constructs native checks and scans exec YAML; see [`cmd/status.go`](../../cmd/status.go).
- Listener, callback, and payload commands dispatch only to Mythic; see [`cmd/listener.go`](../../cmd/listener.go), [`cmd/callback.go`](../../cmd/callback.go), and [`cmd/payload.go`](../../cmd/payload.go).
- Providers expose unsupported operations as explicit errors; for example [`pkg/adaptix/provider.go`](../../pkg/adaptix/provider.go), [`pkg/sliver/provider.go`](../../pkg/sliver/provider.go), and [`pkg/execprovider/provider.go`](../../pkg/execprovider/provider.go).
