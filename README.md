<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img src="assets/banner-light.svg" alt="C4 — The control plane." width="1200">
</picture>

# C4 / C2 Control Center

**One interface for C2 infrastructure in adversary-emulation environments.**

C4 is a Go CLI for operating C2 infrastructure: native Mythic lifecycle and GraphQL API operations, native AdaptixC2 Compose lifecycle operations, native Sliver daemon lifecycle operations, plus operator-configured generic exec-provider wrappers for other frameworks such as Havoc or custom tooling. It brings configuration, instance status, and operator commands together without replacing the frameworks underneath.

`Go` `Docker Compose` `GraphQL`

[Get started](#get-started) · [Quickstart](docs/QUICKSTART.md) · [Documentation wiki](docs/README.md) · [Architecture](ARCHITECTURE.md) · [Roadmap](ROADMAP.md)

## What it does

### 01 / Manage the infrastructure

Deploy, start, stop, and destroy existing Mythic and AdaptixC2 Compose installations or configured Sliver daemons. Check Mythic, Adaptix, Sliver, and configured exec-provider status from the same CLI. Generic exec providers run locally configured commands for other tools.

### 02 / Work through one interface

Inspect Mythic listeners, callbacks, and payloads through its GraphQL API. Discover installed C2 frameworks with `c4 detect` instead of maintaining a separate inventory by hand.

### 03 / Keep it scriptable

TOML configuration, YAML exec-provider definitions, verbose logging, and JSON **logs** fit existing operator workflows. The global `--json` flag formats logs rather than command results; `c4 detect --json` is the command-specific exception that prints detection results as JSON.

**Current scope:** Mythic API operations, Mythic, AdaptixC2, and Sliver lifecycle support, and generic exec providers are implemented; there is no dedicated Havoc provider. Adaptix support is lifecycle-only for now. Mythic and Adaptix use Docker Compose; Sliver runs as a tracked local `sliver-server daemon` process. `c4 destroy` tears down the selected instance, with host-data deletion always separately confirmed. See the [command reference](docs/USAGE.md#command-reference) for provider-specific limits.

## Demo

[![C4 terminal demo](docs/demo/c4-demo.gif)](docs/demo/README.md)

The recording uses a synthetic loopback service and a generic exec provider. It demonstrates initialization, configuration, deployment, status, detection, and teardown without touching real C2 infrastructure. The manual demo runs in a subshell from a fresh private workspace so its `HOME` and `PATH` cannot affect real operator configuration. The [tape](docs/demo/c4-demo.tape) and [preparation script](docs/demo/prepare-demo.sh) are committed so the recording can be regenerated; see the [demo documentation](docs/demo/README.md).

## C2 support today

| Framework | Current support |
| --- | --- |
| **Mythic** | Native integration: Compose deploy/start/stop/destroy operations plus status checks, listener management, and callback/payload listing through the Hasura GraphQL API. |
| **AdaptixC2** | Native lifecycle integration: build, deploy, start, stop, status, and destroy through the upstream Docker Compose checkout, with generated-profile credential validation. No Adaptix API integration yet. |
| **Sliver** | Native lifecycle integration: deploy/start/stop/destroy the configured `sliver-server daemon` and check listener/process status. No Sliver API integration yet. |
| **Havoc** | Detected by `c4 detect`; can be wrapped in an exec provider with operator-supplied start/stop/health commands. No dedicated native provider or Havoc API integration. |
| **Other/custom C2** | Generic exec-provider YAML can run configured start/stop/health commands. Listener, callback, and payload operations remain Mythic-only. |

## Get started

Install with the Go toolchain required by [go.mod](go.mod):

```bash
go install github.com/CR1MS0N-Operator/c4@latest
c4 --help
c4 init
```

If needed, add the install location to `PATH` for the current shell:

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

`c4 init` creates `~/.c4/c4.toml` and scans for installed frameworks; it does not install Mythic, clone AdaptixC2, or configure their credentials. Docker Engine with Compose v2 is required for Mythic and Adaptix lifecycle commands. Before connecting, set the Mythic path, endpoint, admin secret, and [TLS trust](docs/USAGE.md#mythic-tls) in the generated configuration; for Adaptix, set its source checkout path and replace its sample profile credentials.

Once configured, inspect your instance:

```bash
c4 status mythic
```

[Continue to the quickstart →](docs/QUICKSTART.md)

## Explore the project

| Start here | What you will find |
| --- | --- |
| [Documentation wiki](docs/README.md) | Operator, contributor, demo, and project-reference index |
| [Quickstart](docs/QUICKSTART.md) | Safe local proof plus first real deployment paths |
| [Usage guide](docs/USAGE.md) | Requirements, configuration, commands, provider limits, and Mythic TLS |
| [Configuration reference](docs/CONFIGURATION.md) | Complete TOML and exec-provider YAML schema |
| [Architecture](ARCHITECTURE.md) | Package layout, provider boundaries, diagrams, and invariants |
| [ADRs](docs/adr/README.md) | Grounded architecture decision records |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | Operational failure modes and fixes |
| [Roadmap](ROADMAP.md) | Scoped gaps and future directions |
| [Contributing](CONTRIBUTING.md) | Local development, checks, and commit conventions |
| [Changelog](CHANGELOG.md) | Release history |
| [Security](SECURITY.md) | Vulnerability reporting, threat model, secure operation, and deterministic scanning |
| [Worktrees](WORKTREES.md) | Isolated development and dispatch workflow |

## Part of the toolset

C4 is the control-plane project in [Darrius Grate's security and systems work](https://github.com/CR1MS0N-Operator). The neighboring projects cover the validation environment, workstation, identity auditing, and public research—not additional C4 features.

- **[V3IL](https://github.com/CR1MS0N-Operator/V3IL)** — The adversarial-validation infrastructure and lab topology.
- **[NightForge](https://github.com/CR1MS0N-Operator/nightforge)** — The operator workstation and validation harness.
- **[Lant3rn](https://github.com/CR1MS0N-Operator/Lant3rn)** — Active Directory permission auditing.
- **[Research](https://azraelsecurity.vercel.app/research)** — Raw research and technical analysis.
- **[Azrael Security](https://azraelsecurity.vercel.app)** — The public portfolio and technical writeups.

---

<sub>Inspectable tooling. Repeatable workflows. Below the abstraction.</sub>

MIT — see [LICENSE](LICENSE).
