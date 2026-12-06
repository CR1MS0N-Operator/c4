<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img src="assets/banner-light.svg" alt="C4 — The control plane." width="1200">
</picture>

# C4 / C2 Control Center

**One interface for C2 infrastructure in adversary-emulation environments.**

C4 is a Go CLI for operating C2 infrastructure: native Mythic and Sliver lifecycle operations, Mythic GraphQL API operations, plus operator-configured generic exec-provider wrappers for other frameworks such as Havoc or custom tooling. It brings configuration, instance status, and operator commands together without replacing the frameworks underneath.

`Go` `Docker Compose` `GraphQL`

[Get started](#get-started) · [Usage guide](docs/USAGE.md) · [Architecture](ARCHITECTURE.md) · [Contributing](CONTRIBUTING.md)

## What it does

### 01 / Manage the infrastructure

Deploy, start, stop, and destroy an existing Mythic Compose installation or configured Sliver daemon. Check Mythic, Sliver, and configured exec-provider status from the same CLI. Generic exec providers run locally configured commands for other tools.

### 02 / Work through one interface

Inspect Mythic listeners, callbacks, and payloads through its GraphQL API. Discover installed C2 frameworks with `c4 detect` instead of maintaining a separate inventory by hand.

### 03 / Keep it scriptable

TOML configuration, YAML exec-provider definitions, verbose logging, and JSON **logs** fit existing operator workflows. The global `--json` flag formats logs rather than command results; `c4 detect --json` is the command-specific exception that prints detection results as JSON.

**Current scope:** Mythic, Sliver, and generic exec providers are implemented; there is no dedicated Havoc provider. Mythic uses Docker Compose; Sliver runs as a tracked local `sliver-server daemon` process. `c4 destroy` tears down the selected instance, with host-data deletion always separately confirmed. See the [command reference](docs/USAGE.md#command-reference) for provider-specific limits.

## C2 support today

| Framework | Current support |
| --- | --- |
| **Mythic** | Native integration: Compose deploy/start/stop/destroy operations plus status checks, listener management, and callback/payload listing through the Hasura GraphQL API. |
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

`c4 init` creates `~/.c4/c4.toml` and scans for installed frameworks; it does not install Mythic or configure its credentials. Docker Engine with Compose v2 is required for Mythic lifecycle commands. Before connecting, set the Mythic path, endpoint, admin secret, and [TLS trust](docs/USAGE.md#mythic-tls) in the generated configuration.

Once configured, inspect your instance:

```bash
c4 status mythic
```

[Continue to setup and usage →](docs/USAGE.md)

## Explore the project

| Start here | What you will find |
| --- | --- |
| [Usage guide](docs/USAGE.md) | Requirements, configuration, commands, and Mythic TLS |
| [Architecture](ARCHITECTURE.md) | Package layout, provider abstraction, and data flow |
| [Contributing](CONTRIBUTING.md) | Local development, checks, and commit conventions |
| [Changelog](CHANGELOG.md) | Release history |
| [Security](SECURITY.md) | Private vulnerability reporting |
| [Worktrees](WORKTREES.md) | Isolated development and dispatch workflow |

## Part of the toolset

C4 is the control-plane project in [Darrius Grate's security and systems work](https://github.com/CR1MS0N-Operator). The neighboring projects cover the environment, identity auditing, and research—not additional C4 features.

- **[NightForge](https://github.com/CR1MS0N-Operator/nightforge)** — The operator workstation and validation harness.
- **[Lant3rn](https://github.com/CR1MS0N-Operator/Lant3rn)** — Active Directory permission auditing.
- **[Research](https://github.com/CR1MS0N-Operator/security-research)** — Raw research and technical analysis.
- **[Azrael Security](https://azraelsecurity.vercel.app)** — The public portfolio and technical writeups.

---

<sub>Inspectable tooling. Repeatable workflows. Below the abstraction.</sub>

MIT — see [LICENSE](LICENSE).
