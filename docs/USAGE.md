# Using C4

[← Project overview](../README.md) · [Architecture](../ARCHITECTURE.md) · [Contributing](../CONTRIBUTING.md)

## Requirements

- The Go toolchain specified in [go.mod](../go.mod) to build or install C4.
- Docker Engine with Docker Compose v2 for Mythic and AdaptixC2 lifecycle commands.
- An existing [Mythic](https://github.com/its-a-feature/Mythic) installation with a Compose project for Mythic lifecycle commands, and its Hasura GraphQL endpoint and admin secret for Mythic API commands.
- An existing [AdaptixC2](https://github.com/Adaptix-Framework/AdaptixC2) source checkout for Adaptix lifecycle commands.

C4 does not install Mythic, clone AdaptixC2, or provision their credentials. Generic exec providers use their own configured local commands and prerequisites.

## Install and configure

```bash
go install github.com/CR1MS0N-Operator/c4@latest
c4 init
```

`c4 init` creates `~/.c4/c4.toml` and `~/.c4/providers/`, then scans for installed frameworks. Use `c4 init --skip-detect` to skip the scan. Initialization will not overwrite an existing configuration.

Edit the generated TOML file before connecting to Mythic:

| Setting under `[mythic]` | Configure it for your installation |
| --- | --- |
| `local_path` | Directory containing the existing Mythic Compose project |
| `host` and `api_port` | Mythic GraphQL endpoint |
| `hasura_secret` | The installation's Hasura admin secret; keep it out of git |
| `ssl` | Use TLS for the connection |
| `cert_fingerprint` or `ca_file` | Trust the server certificate when it is not in the system store |

For AdaptixC2, set `adaptix.local_path` to the directory containing the AdaptixC2 checkout and its `docker-compose.yml`. Replace the sample credentials in the checkout's `AdaptixServer/profile.yaml` before deploying; c4 does not provision them and refuses to start a newly built runtime while the exact upstream default passwords remain.

See [Mythic TLS](#mythic-tls) before sending the admin secret. An alternative configuration path can be selected with `c4 --config /path/to/c4.toml <command>`.

### Setting the Hasura secret

`c4.toml` holds the Hasura admin secret, so C4 writes it with mode `0600` and creates `~/.c4` with mode `0700`. `c4 config set` refuses a value on the command line for any key containing `secret` (it would show in the process list and shell history) and never prints it back:

```bash
c4 config set mythic.hasura_secret                            # Linux: prompts, no echo
printf '%s' "$SECRET" | c4 config set mythic.hasura_secret -  # any platform: reads stdin
```

The no-echo prompt is Linux-only; on other platforms pipe the value on stdin with the `-` form.

Inspect status after configuring the connection:

```bash
c4 status mythic
```

`c4 status` without a target checks Mythic, Adaptix, and configured exec providers. Exec-provider YAML files live in `~/.c4/providers/`; `c4 detect --help` describes discovery and its `--apply` option.

## Command reference

Use `c4 <command> --help` for subcommands and flags.

| Command | Current behavior |
| --- | --- |
| `c4 init` | Generate the default configuration and optionally detect installed frameworks |
| `c4 deploy <c2>` | Bring up an existing Mythic Compose project, build and start AdaptixC2 from its checkout, or run a configured exec provider's start command |
| `c4 start <mythic\|adaptix>` | Start the existing Compose project |
| `c4 stop <mythic\|adaptix>` | Stop the Compose project (containers kept) |
| `c4 destroy <c2>` | Tear down an instance: Mythic Compose project (`down -v`, optional data-dir purge), Adaptix Compose project (`down -v`), or an exec provider's stop/kill |
| `c4 status [c2]` | Show Mythic, Adaptix, and exec-provider status, or filter by name |
| `c4 listener` | Manage Mythic listeners (C2 profiles) |
| `c4 callback` | Manage Mythic callbacks |
| `c4 payload` | List Mythic payloads; generation is not yet implemented |
| `c4 config` | Configuration subcommands: `init`, `set`, and `view` |
| `c4 detect` | Detect installed C2 frameworks |

The standalone `start` and `stop` commands accept Mythic and Adaptix. Exec-provider deployment runs the provider's configured start command; teardown behavior depends on that provider. `deploy`, `start`, `stop`, `status` and `destroy` accept `--name` to select the Compose project name for lifecycle providers (default: the C2 name). There is no dedicated Sliver or Havoc provider, and detection does not imply full lifecycle or API support.

**Mythic teardown:** `c4 destroy mythic` runs `docker compose down -v` for the instance's project, then asks before deleting the Mythic data directory (`mythic.data_dir`). `c4 stop mythic` runs `docker compose stop` for the project: containers are stopped but kept, along with volumes and data; use `destroy` for full teardown.

**Adaptix lifecycle:** `c4 deploy adaptix` runs the upstream `build-server-ext` profile to compile the server and extenders, verifies the extracted files and generated profile in `AdaptixServer/server-dist`, then rebuilds and starts the `runtime` profile. `c4 destroy adaptix` brings down both profiles with `down -v` and verifies no project containers remain. The source checkout and generated `server-dist` files stay in place. Upstream AdaptixC2 uses fixed container names and host networking, so only one Adaptix runtime can run on a Docker host at a time even when c4 project names differ. Adaptix listener, callback, and payload APIs are not implemented yet.

**Exec-provider teardown (Linux only for tracked processes):** `deploy` records the started process group with a random per-deploy identity token, and `destroy` signals that group only after verifying a member still carries the token, so a recycled process id is never killed. Verification reads `/proc`, so it works on Linux only. On macOS and other platforms no process group is tracked: an exec provider there needs a `stop` command, and `deploy` without one kills the started process and fails rather than leaving it unmanageable. A start command that scrubs its environment (for example `exec env -i ...`) cannot be tracked: without a `stop` command, `deploy` kills it and fails rather than leaving an unmanageable process running.

### Logging

| Global flag | Effect |
| --- | --- |
| `--config <path>` | Select a TOML configuration file |
| `--verbose`, `-v` | Enable debug logging |
| `--json` | Emit logs as JSON on stderr; command results are not universally JSON |

## Mythic TLS

C4 sends the Hasura admin secret on every Mythic request, so with `ssl = true` it verifies the server certificate and refuses to connect when the check fails. Mythic ships a self-signed certificate; trust it with exactly one of these `[mythic]` settings in `~/.c4/c4.toml`:

| Setting | Effect |
| --- | --- |
| `cert_fingerprint = "<sha256>"` | Pin the server certificate by SHA-256 fingerprint. Works for certificates without a matching hostname/IP. |
| `ca_file = "/path/ca.pem"` | Verify against this PEM bundle instead of the system trust store. |
| `insecure_skip_verify = true` | Disable verification. Anyone on the network path can read the admin secret. |

Read the fingerprint from the certificate file on the Mythic host, not over the network:

```bash
openssl x509 -in <mythic-cert.pem> -noout -fingerprint -sha256
```

C4 no longer retries on `server_port` when `api_port` fails. Set `server_port_fallback = true` to re-enable the retry; it uses the same scheme and TLS settings as `api_port`.
