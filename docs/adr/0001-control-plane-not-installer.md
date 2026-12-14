# ADR 0001: C4 is a control plane, not an installer

- Status: Accepted
- Date: 2026-12-13 (documented retroactively from current implementation)

## Context

C4 operates security tooling whose installations have different distribution models, credentials, state directories, and lifecycle semantics. Mythic and AdaptixC2 are already represented by operator-managed Compose projects. Sliver already has a `sliver-server` binary and application root. Havoc and custom tools may have no stable lifecycle contract C4 can safely infer.

An installer would need to clone repositories, render templates, choose credentials, patch upstream files, and own framework state before C4 can prove what is safe to change. That is a much larger and riskier scope than lifecycle control.

## Decision

C4 operates existing, operator-provisioned infrastructure. It does not:

- clone or install Mythic, AdaptixC2, Sliver, Havoc, or custom C2 frameworks;
- provision framework credentials or operator accounts;
- render `resources/compose/mythic.tmpl.yml` during `deploy`;
- infer framework-specific start/stop commands for custom tools;
- treat detection as proof that lifecycle or API operations are supported.

Native lifecycle commands act on configured paths and binaries. Generic tools use explicit exec-provider YAML written by the operator.

## Consequences

Positive:

- C4's blast radius is limited to configured lifecycle objects and explicitly confirmed data paths.
- Documentation can distinguish "supported lifecycle" from "detected installation" clearly.
- Framework upgrades remain under operator control.

Costs:

- First-run setup is not one-command installation.
- The operator must understand the framework's own prerequisites and credentials.
- Detection can find an installation C4 still cannot manage natively.

## Evidence

- `mythic.local_path` and `adaptix.local_path` point to existing checkouts; see [`pkg/config/config.go`](../../pkg/config/config.go).
- `sliver.binary_path` names an already available executable; see [`pkg/sliver/provider.go`](../../pkg/sliver/provider.go).
- `resources/compose/mythic.tmpl.yml` is an asset, not part of the current deploy path.
- Exec providers require operator-supplied `start`, `stop`, and `health` commands; see [`pkg/execprovider/provider.go`](../../pkg/execprovider/provider.go).
- Adaptix credential validation is delegated to the effective upstream profile rather than provisioning new credentials; see [`pkg/adaptix/provider.go`](../../pkg/adaptix/provider.go).
