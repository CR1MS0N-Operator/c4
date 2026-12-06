<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img src="assets/banner-light.svg" alt="C4 — The control plane." width="1200">
</picture>

# C4 / C2 Control Center

**One interface for C2 infrastructure in adversary-emulation environments.**

C4 is a Go CLI for managing C2 infrastructure through Docker Compose and provider APIs such as Mythic GraphQL. It brings configuration, instance status, and operator commands together without replacing the frameworks underneath.

`Go` `Docker Compose` `GraphQL`

[Get started](#get-started) · [Usage guide](docs/USAGE.md) · [Architecture](ARCHITECTURE.md) · [Contributing](CONTRIBUTING.md)

## What it does

### 01 / Manage the infrastructure

Deploy, start, stop, and destroy existing Mythic and AdaptixC2 Compose installations. Check Mythic, Adaptix, and configured exec-provider status from the same CLI. Generic exec providers run locally configured commands for other tools.

### 02 / Work through one interface

Inspect Mythic listeners, callbacks, and payloads through its GraphQL API. Discover installed C2 frameworks with `c4 detect` instead of maintaining a separate inventory by hand.

### 03 / Keep it scriptable

TOML configuration, YAML exec-provider definitions, verbose logging, and JSON **logs** fit existing operator workflows. Command results retain their own output formats; `--json` is a logging flag, not a universal JSON response mode.

**Current scope:** Mythic and AdaptixC2 lifecycle support plus generic exec providers are implemented; there is no dedicated Sliver provider. Adaptix support is lifecycle-only for now. `c4 destroy mythic` brings the Compose project down with its volumes and offers to purge the Mythic data directory. See the [command reference](docs/USAGE.md#command-reference) for provider-specific limits.

## Get started

Install with the Go toolchain required by [go.mod](go.mod):

```bash
go install github.com/CR1MS0N-Operator/c4@latest
c4 --help
c4 init
```

`c4 init` creates `~/.c4/c4.toml` and scans for installed frameworks; it does not install Mythic, clone AdaptixC2, or configure their credentials. Docker Engine with Compose v2 is required for Mythic and Adaptix lifecycle commands. Before connecting, set the Mythic path, endpoint, admin secret, and [TLS trust](docs/USAGE.md#mythic-tls) in the generated configuration; for Adaptix, set its source checkout path and review its profile credentials.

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
