# C4 Architecture

C4 is a CLI control center with native Mythic and AdaptixC2 integrations plus a generic exec-provider path for other C2 frameworks. Mythic lifecycle commands drive an existing Docker Compose project, while Mythic API commands use its Hasura GraphQL endpoint. Adaptix lifecycle commands drive the upstream AdaptixC2 Compose checkout and currently have no framework API integration. Sliver and Havoc are detection targets and can be wrapped as exec providers, but neither has a dedicated native provider or framework API integration.

[Project overview](README.md) · [Usage guide](docs/USAGE.md) · [Contributing](CONTRIBUTING.md)

## Stack

- **Language:** Go (see [go.mod](go.mod) for the required toolchain)
- **CLI:** Cobra
- **Infrastructure:** Docker Compose through the `docker compose` CLI
- **Backend:** Mythic's Hasura GraphQL API
- **Configuration:** TOML for C4, YAML for generic exec providers (the non-Mythic integration path)

## Structure

```
main.go         CLI entry point

cmd/            CLI commands (Cobra)
├── root.go     Root command, global flags, config loading, logging
├── init.go     Configuration initialization and first-run detection
├── deploy.go   Mythic/Adaptix Compose deployment or exec-provider start command
├── start.go    Start the configured Mythic or Adaptix Compose project
├── stop.go     Stop Mythic or Adaptix containers, keeping containers, volumes, and data
├── destroy.go  Mythic/Adaptix Compose teardown or exec-provider teardown
├── status.go   Mythic, Adaptix, and exec-provider health/status table
├── listener.go Mythic listener (C2 profile) operations
├── callback.go Mythic callback listing
├── payload.go  Mythic payload listing and generation stub
├── config.go   Configuration init/set/view subcommands
├── detect.go   Host framework detection and provider scaffolding
├── sanitize.go Terminal-output sanitization
└── term_*.go   Platform-specific terminal handling

pkg/                  Core libraries
├── provider/         Provider interface and shared types
├── mythic/           Mythic provider implementation
├── adaptix/          AdaptixC2 lifecycle provider
├── execprovider/     Generic shell-command provider for non-Mythic wrappers
├── docker/           Docker Compose CLI wrapper
├── graphql/          Hasura GraphQL client and TLS handling
├── config/           Configuration loading, saving, and permissions
├── detect/           Framework detection logic
└── c4lib/            Shared constants, including the CLI version

resources/compose/    Compose template assets
```

`resources/compose/mythic.tmpl.yml` is present as a template asset, but no current CLI command renders it. Mythic lifecycle commands use the existing Compose project configured by `mythic.local_path`.

## Runtime flow

```mermaid
flowchart TD
    operator[Operator] --> cli["cmd/<br/>Cobra CLI"]

    cli --> config["pkg/config<br/>c4.toml"]
    cli --> detect["pkg/detect<br/>host discovery"]
    detect --> hostscan["Mythic/Sliver/Havoc/custom install paths,<br/>Docker containers, processes, provider YAML"]

    cli -->|Mythic deploy/start/stop/destroy| docker["pkg/docker<br/>docker compose CLI"]
    docker --> compose["Existing Mythic Compose project<br/>mythic.local_path"]

    cli -->|Adaptix deploy/start/stop/destroy| adaptix["pkg/adaptix"]
    adaptix --> docker
    docker --> adaptixcompose["AdaptixC2 Compose checkout<br/>adaptix.local_path"]

    cli -->|Exec deploy/destroy/status| execp["pkg/execprovider"]
    execp --> shell["Configured shell commands<br/>Sliver/Havoc/custom YAML"]
    execp --> statefiles["pid/log files<br/>provider directory"]

    cli -->|Mythic status/listener/callback/payload| mythic["pkg/mythic"]
    mythic --> gql["pkg/graphql"]
    gql --> hasura["Mythic Hasura GraphQL API"]

    provider["pkg/provider<br/>Provider interface + shared types"]
    mythic -. implements .-> provider
    adaptix -. implements .-> provider
    execp -. implements .-> provider
```

## Provider abstraction

`pkg/provider` defines the shared `Provider` contract and data types. `pkg/mythic`, `pkg/adaptix`, and `pkg/execprovider` implement that contract, but the CLI does not use a dynamic provider registry today:

- Mythic lifecycle commands call `pkg/docker` directly.
- Adaptix lifecycle commands instantiate `pkg/adaptix`, which drives upstream `build-server-ext` and `runtime` Compose profiles through `pkg/docker`.
- Exec-provider lifecycle operations load YAML files from `~/.c4/providers/`. Deploy starts commands detached, in a process group where supported; destroy runs the configured stop command and, on Linux, kills only the token-verified recorded process group.
- Mythic status, listener, callback, and payload commands instantiate the Mythic provider explicitly.

Sliver and Havoc are recognized by host detection, but there are no `pkg/sliver` or `pkg/havoc` implementations. Their only current management path is the generic exec-provider YAML boundary, using operator-supplied start/stop/health commands; custom C2 tools use the same path. Listener, callback, and payload operations remain Mythic-only.

A new native provider therefore needs both a `pkg/provider` implementation and explicit Cobra command wiring. The standalone `start` and `stop` commands currently support Mythic and Adaptix.

## Trust and output boundaries

- Mythic API requests carry `x-hasura-admin-secret`; `pkg/graphql` verifies TLS by default, supports one operator-selected trust override (`ca_file`, `cert_fingerprint`, or `insecure_skip_verify`), and refuses cross-origin redirects.
- C4 writes its configuration with mode `0600` and creates configuration directories with mode `0700`.
- Tables printed from provider-reported data pass through `sanitizeField` so terminal control characters cannot be injected into the operator's display.
- Exec providers execute operator-configured shell commands. Their YAML files are trusted local configuration, not untrusted remote input. On Linux, recorded process groups are signalled only after a per-deploy token is verified through `/proc`.
- Mythic data deletion is separately confirmed even when Docker teardown is forced, and is blocked while any running or stopped container still mounts the configured data directory.
- Adaptix deployment validates extracted runtime files and the effective teamserver profile mounted into the runtime, and refuses the exact upstream sample passwords on deploy and start because the runtime normally binds through host networking. Volume teardown never treats a Compose project label as sole proof of ownership.
