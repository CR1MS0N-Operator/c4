# C4 roadmap

[Project overview](README.md) · [Architecture](ARCHITECTURE.md) · [Documentation wiki](docs/README.md)

This roadmap is scoped to gaps visible in the current repository. It is not a commitment to framework feature parity, and it does not turn C4 into an installer or a replacement for framework-native operator interfaces.

## Ordering principles

1. Correct misleading or incomplete operator-facing behavior first.
2. Strengthen safety and repeatability before expanding framework integrations.
3. Add native API operations only after a framework-specific design exists.
4. Keep unsupported capabilities explicit; do not paper over them with generic abstractions.

## Near term: correctness and operator trust

| Item | Evidence today | Desired outcome |
| --- | --- | --- |
| Wire or correct the Hasura secret environment override | Listener/callback/payload errors mention `C4_MYTHIC_HASURA_SECRET`, but [configuration loading](pkg/config/config.go) reads only TOML. | Either support a documented environment override or remove the stale error text and document one canonical source. |
| Resolve the `payload generate` stub | [`cmd/payload.go`](cmd/payload.go) exposes the command and immediately returns `not yet implemented`. | Implement a narrow Mythic generation flow with validation, or remove/hide the command until it works. |
| Align custom-config provider loading | `config.Init` creates `providers/` beside a custom `--config`, while [status/provider loading](cmd/status.go) scans only `$HOME/.c4/providers`. | One documented, tested provider-directory rule that works with custom config paths. |
| Correct `detect --apply` help text | [`cmd/detect.go`](cmd/detect.go) says it generates `c4.toml` entries, but implementation writes only scaffold exec-provider YAML. | Help, output, docs, and implementation describe the same behavior. |
| Decide the fate of the Mythic compose template | [`resources/compose/mythic.tmpl.yml`](resources/compose/mythic.tmpl.yml) is not rendered by any CLI command and its comments do not match the current `[mythic]` configuration shape. | Either build a clearly separated provisioning/rendering workflow or remove/update the asset so operators do not mistake it for deploy behavior. |
| Add machine-readable operational status | Root `--json` affects logs, while only `detect --json` emits structured command data; see [usage](docs/USAGE.md). | A stable JSON output contract for `status`, and eventually lifecycle results, without breaking table output. |
| Investigate exec-provider stop/verify races | A YAML `stop` command that terminates the service can race the subsequent token verification in [`pkg/execprovider/provider.go`](pkg/execprovider/provider.go), producing an unverifiable-group error while the process is already exiting. | Re-verify or tolerate a group that disappears during teardown, with regression tests for graceful-stop timing. |
| Reconcile exec-provider detection runtime state | [`pkg/detect/detect.go`](pkg/detect/detect.go) hard-codes `running` to `false` for existing exec-provider YAML even when the tracked process is live. | Either keep detection explicitly inventory-only in schema/docs or verify tracked process state so `running` is truthful. |

## Near term: verification and maintainability

| Item | Evidence today | Desired outcome |
| --- | --- | --- |
| Build an end-to-end lifecycle harness | Unit tests are strong, but there is no committed executable harness that exercises init, exec deploy/status/destroy, and cleanup together. The demo fixture is a safe starting point. | CI-friendly black-box tests that run C4 as a binary against loopback-only fake services. |
| Add Compose integration fixtures | Compose ownership logic is unit-tested heavily, but real Docker behavior can drift across versions. | Opt-in integration tests using minimal local Compose fixtures, never real C2 deployments. |
| Track documentation drift automatically | Several stale statements were discoverable only by manual comparison against source. | Lightweight checks for command tables, config keys, and embedded help text where practical; ADR updates remain human review. |
| Clarify release/versioning | Version is a constant in [`pkg/c4lib`](pkg/c4lib), with no obvious release automation in the repository. | Tagged releases with repeatable build artifacts and changelog discipline. |

## Provider capability expansion

These items are directional rather than committed. Each needs framework-specific research and a design review before implementation.

| Direction | Current boundary | First useful increment |
| --- | --- | --- |
| AdaptixC2 API integration | Lifecycle-only provider; listener/callback/payload methods explicitly unsupported in [`pkg/adaptix/provider.go`](pkg/adaptix/provider.go). | Read-only inventory/status through the teamserver API after its authentication and stability are understood. |
| Sliver API integration | Daemon lifecycle only; no operator-account, listener, callback, implant, or payload management in [`pkg/sliver/provider.go`](pkg/sliver/provider.go). | Read-only connection/version/session inventory using explicitly configured operator credentials. |
| Native Havoc provider | Detection plus exec wrapper only; no `pkg/havoc` implementation. | Validate a narrow lifecycle/API contract against a lab Havoc installation before adding command wiring. |
| Explicit capability model | The broad `pkg/provider` interface coexists with explicit command routing; see [ADR 0002](docs/adr/0002-explicit-provider-wiring.md). | Metadata that lets CLI help/status distinguish lifecycle-only, API-read, API-write, and unsupported capabilities before considering any dynamic registry. |
| Multi-instance model | Mythic and Sliver have meaningful instance naming; upstream Adaptix host networking prevents concurrent runtimes on one Docker host. | Documented per-provider instance matrix and validation that rejects impossible concurrency early. |

## Platform and operational hardening

| Item | Evidence today | Desired outcome |
| --- | --- | --- |
| Non-Linux process identity | Token verification and root-use checks inspect Linux `/proc`; unsupported platforms fail closed. | Platform-specific identity proof or a documented reduced-capability mode, without weakening Linux behavior. |
| Broader secret-handling options | The Mythic secret is stored in a private TOML file; there is no keyring integration. | Threat-model first, then consider OS keyring or external secret references without logging or command-line exposure. |
| Safer exec-provider linting | YAML is trusted local shell configuration; mistakes are found at runtime. | `c4 provider validate`-style diagnostics for schema, executable resolution, health reachability, unsafe placeholders, and state-file conflicts. |
| Structured lifecycle audit trail | Operational evidence is spread across stderr logs, Docker state, process state, and provider logs. | Optional local audit events for deploy/stop/destroy/purge decisions, with secrets redacted. |

## Explicit non-goals

- Installing or provisioning C2 frameworks as a side effect of `deploy`.
- Treating a detected installation as lifecycle support.
- Making all providers artificially identical when framework capabilities differ.
- Running concurrent AdaptixC2 runtimes on one Docker host while upstream uses fixed names and host networking.
- Weakening token, mount, volume, or root ownership checks to make destructive operations more convenient.
- Committing live credentials, operator material, target data, or framework secrets to this repository.

## How roadmap items graduate

A directional item becomes planned work only when it has:

1. a concrete operator problem;
2. a framework-specific design or a clearly bounded correction;
3. tests that model the unsafe boundary;
4. documentation updates in usage, architecture, and relevant ADRs;
5. a changelog entry describing actual behavior.
