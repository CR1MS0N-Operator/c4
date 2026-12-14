# C4 architecture

[Project overview](README.md) · [Documentation wiki](docs/README.md) · [Usage guide](docs/USAGE.md) · [Threat model](docs/security/threat-model.md) · [ADRs](docs/adr/README.md)

C4 is a local operator control plane for already-provisioned command-and-control infrastructure. It is not a framework installer, framework UI replacement, secret manager, or fleet orchestrator. Its architecture is shaped by three boundaries:

1. **Lifecycle control** is local and provider-specific.
2. **Framework API access** is separate from lifecycle state; today only Mythic has API operations.
3. **Host-data deletion** is a distinct destructive decision after infrastructure teardown.

## Stack

- **Language:** Go (see [go.mod](go.mod) for the required toolchain)
- **CLI:** Cobra
- **Infrastructure:** Docker Compose through the `docker compose` CLI
- **Mythic API:** Hasura GraphQL over HTTP/TLS
- **Configuration:** TOML for C4, YAML for generic exec providers
- **Logging:** zerolog to stderr

## System context

```mermaid
flowchart LR
    operator[Operator] --> cli[c4 CLI]

    subgraph host[Operator host]
        cli --> configfile["~/.c4/c4.toml"]
        cli --> providersdir["~/.c4/providers/*.yaml"]
        cli --> statefiles["pid/lock/log state files"]
        cli --> dockercli["docker compose CLI"]
        cli --> procfs["Linux /proc<br/>process identity checks"]
    end

    dockercli --> mythiccompose["Existing Mythic Compose project"]
    dockercli --> adaptixcompose["AdaptixC2 Compose checkout"]
    cli --> sliverdaemon["sliver-server daemon<br/>SLIVER_ROOT_DIR"]
    cli --> customprocesses["Havoc/custom processes<br/>operator-supplied commands"]
    cli --> hasura["Mythic Hasura GraphQL API"]
```

The operator supplies the installations, credentials, and framework-specific operational intent. C4 coordinates lifecycle actions and exposes a consistent CLI, but it does not turn every framework into the same kind of managed service.

## Repository structure

```text
main.go               CLI entry point

cmd/                  CLI commands (Cobra)
├── root.go           Root command, global flags, config loading, logging
├── init.go           Configuration initialization and first-run detection
├── deploy.go         Native or exec-provider deployment routing
├── start.go          Native start operations
├── stop.go           Native stop operations
├── destroy.go        Native or exec-provider teardown and purge confirmation
├── status.go         Concurrent native/exec status collection
├── listener.go       Mythic listener (C2 profile) operations
├── callback.go       Mythic callback listing
├── payload.go        Mythic payload listing and generation stub
├── config.go         Configuration init/set/view subcommands
├── detect.go         Host framework detection and provider scaffolding
├── sanitize.go       Terminal-output sanitization
└── term_*.go         Platform-specific terminal handling

pkg/                  Core libraries
├── provider/         Provider interface, shared types, and path/name/shell helpers
├── mythic/           Mythic API provider and Compose lifecycle
├── adaptix/          AdaptixC2 lifecycle provider
├── sliver/           Sliver daemon lifecycle provider
├── execprovider/     Generic shell-command provider and process supervisor
├── docker/           Docker Compose CLI wrapper and inventory logic
├── graphql/          Hasura GraphQL client and TLS handling
├── config/           Configuration loading, saving, and permissions
├── detect/           Framework detection logic
└── c4lib/            Shared constants, including the CLI version

resources/compose/    Compose template assets
docs/                 Operator wiki, ADRs, troubleshooting, and demo sources
```

`resources/compose/mythic.tmpl.yml` is present as a template asset, but no current CLI command renders it. Mythic lifecycle commands use the existing Compose project configured by `mythic.local_path`.

## Command routing today

`pkg/provider` defines a shared contract, but C4 does **not** have a dynamic provider registry. Cobra commands explicitly wire the implementations they support.

| Command family | Mythic | AdaptixC2 | Sliver | Exec provider |
| --- | --- | --- | --- | --- |
| `deploy` | Existing Compose project `up -d` | Build/extract/validate, rebuild runtime, start | Start configured daemon | Run YAML `start` detached |
| `start` / `stop` | Compose lifecycle | Compose lifecycle | Daemon process lifecycle | Not supported |
| `destroy` | Compose/volume teardown + separate host purge decision | Compose teardown; checkout/generated files stay | Daemon teardown + separate root purge decision | Configured stop + verified process cleanup |
| `status` | Compose inventory + GraphQL endpoint health | Compose inventory/runtime checks | Managed process + direct-listener probe | Start validation + configured health check |
| `listener` / `callback` / `payload` | Hasura GraphQL, with payload generation still stubbed | Explicitly unsupported | Explicitly unsupported | Explicitly unsupported |

Havoc has detection support and can be wrapped as an exec provider, but there is no `pkg/havoc` implementation. A new native provider therefore needs both a `pkg/provider` implementation and explicit command wiring; adding code that only satisfies the interface does not make it available to the CLI.

## Runtime flow

```mermaid
flowchart TD
    operator[Operator] --> cli["cmd/<br/>Cobra CLI"]

    cli --> config["pkg/config<br/>c4.toml"]
    cli --> detect["pkg/detect<br/>host discovery"]
    detect --> hostscan["Install paths, Docker containers,<br/>processes, provider YAML"]

    cli -->|Mythic lifecycle| mythlc["pkg/mythic lifecycle"]
    mythlc --> docker["pkg/docker<br/>docker compose CLI"]
    docker --> compose["Existing Mythic Compose project<br/>mythic.local_path"]

    cli -->|Adaptix lifecycle| adaptix["pkg/adaptix"]
    adaptix --> docker
    docker --> adaptixcompose["AdaptixC2 Compose checkout<br/>adaptix.local_path"]

    cli -->|Exec deploy/destroy/status| execp["pkg/execprovider"]
    execp --> shell["Configured shell commands<br/>Havoc/custom YAML"]
    execp --> statefiles["pid/lock/log files<br/>provider directory"]

    cli -->|Sliver lifecycle/status| sliver["pkg/sliver"]
    sliver --> daemon["sliver-server daemon<br/>SLIVER_ROOT_DIR instance root"]
    sliver --> execp

    cli -->|Mythic status/listener/callback/payload| mythic["pkg/mythic API provider"]
    mythic --> gql["pkg/graphql"]
    gql --> hasura["Mythic Hasura GraphQL API"]

    provider["pkg/provider<br/>Provider interface + shared types"]
    mythic -. implements .-> provider
    adaptix -. implements .-> provider
    sliver -. implements .-> provider
    execp -. implements .-> provider
```

## Lifecycle design

### Compose-backed providers

Mythic and AdaptixC2 both use Compose, but they do not have identical semantics.

- **Mythic** operates an existing project. It does not render templates, clone Mythic, or infer project ownership from endpoint health.
- **AdaptixC2** follows the upstream build/runtime split. Deploy performs build and validation work that plain start intentionally does not repeat.
- Compose project inventory uses Docker labels and reports rather than guesses when ownership is ambiguous.
- `stop` preserves containers, volumes, networks, checkouts, and data.
- `destroy` removes lifecycle objects; host data is a separate decision.

### Process-backed providers

Sliver and exec providers share the process-supervision mechanism in `pkg/execprovider`. Deploy and destroy serialize through an advisory lifecycle lock before mutating process state:

```mermaid
sequenceDiagram
    participant CLI as c4 deploy
    participant SH as start shell/process group
    participant Proc as Linux /proc
    participant State as provider pid file

    CLI->>SH: start detached with random C4_DEPLOY_TOKEN
    CLI->>Proc: inspect process group after settle window
    alt token verified
        CLI->>State: write "<pgid> <token>"
        CLI-->>CLI: deploy succeeds
    else token missing and no stop command
        CLI->>SH: kill the just-started group
        CLI-->>CLI: fail rather than leave unmanaged process
    else token missing but stop configured
        CLI-->>CLI: deploy succeeds through configured stop path
    end
```

Teardown uses the inverse rule: run the configured stop command when present, then verify the recorded group still carries the deploy token before signalling it. Verification failure is not a permission to kill; it is a reason to leave the group alone and report it.

This is why process verification is Linux-specific today: identity is established by inspecting `/proc` environment data. On other platforms the implementation fails closed when it cannot establish identity.

## Mythic API boundary

Mythic lifecycle state and Mythic API health answer different questions:

```mermaid
flowchart TD
    status[c4 status mythic] --> composeprobe[Compose project inventory]
    status --> apiprobe[GraphQL endpoint health]
    composeprobe --> lifecyclestate[containers / volumes / degraded / stopped]
    apiprobe --> endpointstate[authenticated operator query]
    lifecyclestate --> row[Status row]
    endpointstate --> row
```

- The Compose probe describes the selected local project.
- The API probe describes only the configured endpoint.
- An explicitly named project with no local Compose objects is `Not deployed` even if the configured endpoint is healthy.
- Listener, callback, and payload-list commands use the API provider; `payload generate` is present but returns `not yet implemented`.

`pkg/graphql` sends `x-hasura-admin-secret`, verifies TLS by default, permits exactly one trust override (`ca_file`, `cert_fingerprint`, or `insecure_skip_verify`), requires at least TLS 1.2, and refuses cross-origin redirects. Responses are size-bounded, and server-controlled error text is truncated and stripped of terminal control characters before being returned to the CLI.

## Data-destruction boundary

```mermaid
sequenceDiagram
    participant Op as Operator
    participant CLI as c4 destroy
    participant Docker as Docker/Compose
    participant FS as Host filesystem

    Op->>CLI: destroy mythic [--force]
    CLI->>Docker: inventory selected project
    alt no project objects
        CLI-->>Op: fail — nothing destroyed
    else project objects exist
        CLI->>Docker: compose down -v after confirmation rules
        CLI->>Docker: inspect running and stopped mounts
        alt data mount still in use or proof unavailable
            CLI-->>Op: keep/report host data
        else host data not in use
            CLI-->>Op: separate purge prompt
            Op->>CLI: explicit yes/no
            CLI->>FS: delete only after yes and recheck
        end
    end
```

Sliver applies the same separation with a process root rather than Docker mounts: daemon teardown and root deletion are separate decisions, and deletion is skipped when a live process still advertises the root. AdaptixC2 intentionally leaves its source checkout and generated `server-dist` files in place.

## Configuration and state model

```mermaid
flowchart TD
    toml["c4.toml<br/>operator intent + Mythic secret"] --> loaded[Loaded config]
    yaml["providers/*.yaml<br/>operator-supplied commands"] --> execs[Exec provider definitions]
    loaded --> native[Native provider construction]
    execs --> wrappers[Exec provider instances]

    native --> composestate["Docker labels/containers/volumes"]
    native --> processstate["Sliver pid/lock/log/root state"]
    wrappers --> execstate["Exec pid/lock/log state beside YAML"]
```

Configuration is trusted local operator input. It is not a plugin sandbox: exec-provider commands execute through a shell by design. The security boundary is therefore file ownership, explicit operator control, private config/state permissions, validated provider and instance names, and fail-closed lifecycle cleanup rather than command sandboxing.

## Security model

The maintained asset, attacker, boundary, and invariant analysis lives in the [threat model](docs/security/threat-model.md); this architecture document deliberately does not duplicate it. The enforcement points visible in the design above are private configuration and state permissions, verified Mythic TLS and redirect handling, GraphQL variables for untrusted strings, token-verified process identity, evidence-based teardown, constrained filesystem deletion, and sanitized operator output. Contributor scanning policy and triage rules live in [docs/security/secscan.md](docs/security/secscan.md).

## Status and output model

- `c4 status` runs independent provider checks concurrently while preserving configured row order.
- Status rows combine lifecycle and health messages; they are operational summaries, not proof of framework correctness.
- Tables printed from provider-reported data pass through `sanitizeField` so control characters cannot rewrite the operator terminal.
- Root `--json` controls log encoding on stderr. It is not a general machine-readable command-output mode; `detect --json` is the current command-specific JSON output.

## Extension points

### Add an exec provider

No application code is required. Add YAML under `~/.c4/providers/` with real start/stop/health commands. This is appropriate when lifecycle can be expressed as local commands and no framework API integration is needed.

### Add a native provider

Required work is larger:

1. Implement the `pkg/provider` contract in a new package or explicitly document unsupported methods.
2. Add configuration and validation.
3. Wire deploy/status/destroy routing and, where appropriate, start/stop.
4. Define lifecycle ownership, data-purge boundaries, and unsupported API operations.
5. Add tests for failure-closed behavior, not only happy paths.
6. Update usage, architecture, ADRs, security documentation when a trust boundary changes, changelog, and roadmap state.

### Improve provider parity

The interface already names listener/callback/payload operations, but implementations return explicit unsupported errors outside Mythic. Parity requires framework-specific API design and should not be inferred from the interface alone.

## Architectural invariants

1. **No provisioning implication:** lifecycle commands never claim to install a framework.
2. **Lifecycle is not API health:** local project/process state and remote endpoint health remain distinct signals.
3. **Stop is non-destructive:** stop preserves restorable infrastructure and data.
4. **Native destroy requires evidence:** Compose teardown first establishes that the selected project exists, and process-backed teardown refuses unverifiable process groups.
5. **Host-data deletion is separate:** forced infrastructure teardown does not force filesystem deletion.
6. **Ambiguous ownership is not ownership:** labels, paths, or numeric process IDs alone are insufficient proof for deletion or signalling.
7. **Unsupported means unsupported:** provider methods fail explicitly rather than silently emulating framework operations.
8. **Secrets minimize exposure:** config files are private, secrets avoid command-line arguments, and TLS redirects do not forward credentials across origins.
9. **Detection is not capability:** discovery results do not imply lifecycle or API support.

## Decision records

The detailed rationale lives in ADRs:

- [ADR 0001: C4 is a control plane, not an installer](docs/adr/0001-control-plane-not-installer.md)
- [ADR 0002: Keep provider wiring explicit](docs/adr/0002-explicit-provider-wiring.md)
- [ADR 0003: Use Compose as the container lifecycle boundary](docs/adr/0003-compose-lifecycle-boundary.md)
- [ADR 0004: Verify process groups with per-deploy tokens](docs/adr/0004-token-verified-process-groups.md)
- [ADR 0005: Use YAML exec providers as the generic integration boundary](docs/adr/0005-exec-provider-yaml-boundary.md)
- [ADR 0006: Treat Mythic GraphQL TLS as an operator trust decision](docs/adr/0006-mythic-graphql-tls.md)
- [ADR 0007: Separate infrastructure teardown from host-data deletion](docs/adr/0007-separate-host-data-deletion.md)

## Test architecture

The test suite is strongest where lifecycle mistakes are expensive:

- config write permissions, private-directory enforcement, symlink behavior, and special-file refusal;
- GraphQL TLS trust, fingerprinting, redirects, response limits, sanitization, and error classification;
- Compose project inventory, mount overlap, external volumes, interpolation fallback, and retired-volume ownership;
- exec-provider schema/name validation, shell parsing, lifecycle locking, deploy rollback, environment scrubbing, stale/unverifiable groups, special log targets, and teardown proof;
- Sliver root resolution, instance overlap, broad-root refusal, process-state classification, and root-use checks;
- portable instance names, filesystem path resolution, purge-root rejection, and shell quoting helpers;
- terminal output sanitization.

When changing lifecycle behavior, tests should model the unsafe boundary directly rather than only asserting command construction.
