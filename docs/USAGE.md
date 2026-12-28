# Using C4

[← Documentation wiki](README.md) · [Quickstart](QUICKSTART.md) · [Configuration reference](CONFIGURATION.md) · [Architecture](../ARCHITECTURE.md) · [Security](../SECURITY.md)

C4 is an operator control plane for already-provisioned C2 infrastructure. It separates three concerns on purpose:

1. **Lifecycle** — start, stop, deploy, inspect, and tear down local infrastructure.
2. **Framework API operations** — currently Mythic listeners, callbacks, and payload listings through Hasura GraphQL.
3. **Host data deletion** — a separately confirmed step after lifecycle teardown, never implied by a normal stop.

## Requirements

- The Go toolchain specified in [go.mod](../go.mod) to build or install C4.
- Docker Engine with Docker Compose v2 for Mythic and AdaptixC2 lifecycle commands.
- An existing [Mythic](https://github.com/its-a-feature/Mythic) installation with a Compose project for lifecycle commands, plus its Hasura GraphQL endpoint and admin secret for API commands.
- An existing [AdaptixC2](https://github.com/Adaptix-Framework/AdaptixC2) source checkout for Adaptix lifecycle commands.
- A local `sliver-server` binary for Sliver lifecycle commands. C4 runs it in daemon mode but does not install Sliver or manage its operator client.

C4 does not install Mythic, clone AdaptixC2, install Sliver, or provision framework credentials. Generic exec providers execute operator-supplied local commands; their prerequisites are the operator's responsibility. Read the [operator security guide](security/operator-guide.md) before exposing any listener, Docker endpoint, or Mythic API beyond loopback.

## C2 support today

| Framework | What C4 can do now | What it cannot do now |
| --- | --- | --- |
| **Mythic** | Deploy/start/stop/destroy the configured Compose project; combine Compose and GraphQL health in status; manage listeners and list callbacks/payloads through Hasura. | `payload generate` is a stub. |
| **AdaptixC2** | Build, deploy, start, stop, inspect, and destroy the upstream Docker Compose project. | No Adaptix teamserver API integration, listener management, callback listing, or payload operations. |
| **Sliver** | Deploy/start/stop/destroy the configured `sliver-server daemon`; isolate named instances under sibling roots; check process/listener status. | No Sliver API integration, listener management, callback/payload operations, implant generation, or operator-account management. |
| **Havoc** | Detect installations, containers, and processes; run operator-supplied commands when configured as a generic exec provider. | No dedicated Havoc provider, no Havoc API integration, and no standalone `c4 start havoc` or `c4 stop havoc`. |
| **Other/custom C2** | Wrap local start/stop/health commands in generic exec-provider YAML. | Listener, callback, and payload operations remain Mythic-only. |

For frameworks without a native provider, "support" means detection plus the generic command wrapper. C4 does not infer framework-specific APIs or safe lifecycle commands.

## Install and initialize

```bash
go install github.com/CR1MS0N-Operator/c4@latest
export PATH="$(go env GOPATH)/bin:$PATH"  # if c4 is not already on PATH
c4 init
```

`c4 init` creates `~/.c4/c4.toml` and `~/.c4/providers/`, then scans for installed frameworks. Use `c4 init --skip-detect` to skip the scan. Initialization refuses to overwrite an existing configuration.

Configuration details, file permissions, every TOML key, and the complete exec-provider schema are in the [configuration reference](CONFIGURATION.md). Key facts to know before operating:

- `~/.c4/c4.toml` contains the Mythic Hasura admin secret and is written with mode `0600`; existing config/provider state is held to private file and directory permissions.
- Secret values must be supplied through a hidden prompt or stdin, never as positional command-line arguments.
- Mythic, AdaptixC2, and Sliver paths should point to existing installations, not directories C4 should create or provision.
- With `--config /path/to/c4.toml`, initialization creates a provider directory beside the resolved config file, but current lifecycle/status provider loading still scans only `$HOME/.c4/providers`.

Inspect the non-secret subset of the effective configuration:

```bash
c4 config view
```

## Exec providers

A generic exec provider is a YAML file in `~/.c4/providers/`:

```yaml
type: exec
name: example
start: "./start-example.sh"
stop: "./stop-example.sh"
health:
  cmd: "pgrep -f example-server >/dev/null"
timeout: 30
```

The full schema is in [Configuration reference → Exec-provider YAML schema](CONFIGURATION.md#exec-provider-yaml-schema). Operationally:

- `c4 deploy <name>` runs `start` detached in its own process group where supported and records enough state to clean it up.
- `c4 destroy <name>` runs `stop` when configured, then performs verified process-group cleanup.
- `c4 status <name>` parses the start command without executing it, validates an unquoted simple executable when present, and evaluates the configured HTTP or command health check.
- Deploy and destroy serialize through a per-provider lifecycle lock where POSIX advisory locks are available.
- `health.http` is preferred over `health.cmd` when both exist; only HTTP 200 is healthy.
- `timeout` is the stop-command timeout and the SIGTERM grace period before SIGKILL, with the grace period capped at 5 seconds.
- stdout/stderr from `start` append to `<name>.log` beside the YAML unless `log_path` overrides it.

Exec providers do not support listener, callback, payload, or framework API operations. The standalone `c4 start` and `c4 stop` commands do not operate on them.

### Exec-provider process tracking

On Linux, deploy records `<pgid> <token>` in `<name>.pid` beside the provider YAML. The random token replaces any inherited `C4_DEPLOY_TOKEN` in the start command's environment. Before signalling a process group, C4 inspects `/proc` and verifies that a live group member still carries that token. A process group whose numeric ID may have been recycled is left alone. `<name>.pid.lock` serializes concurrent lifecycle operations; `<name>.log` receives start output unless `log_path` overrides it.

This model has deliberate failure modes:

- a second deploy is refused while the verified group is live;
- a start command that scrubs its environment can be unverifiable;
- if no `stop` command exists and the new process cannot be verified, deploy kills that just-started process rather than leaving it unmanageable;
- when a configured `stop` command is the teardown path, deploy can succeed without recording a process group;
- malformed PID files are errors, not silent successes;
- a group that survives SIGTERM and SIGKILL is reported rather than treated as cleaned up.

Destroying an exec provider does not remove the YAML, framework installation, checkout, or framework data.

### Native-name collisions and Havoc

`mythic`, `adaptix`, and `sliver` resolve to native implementations by default. If an exec YAML intentionally uses one of those names, select the wrapper explicitly:

```bash
c4 deploy adaptix --exec
c4 status adaptix --exec
c4 destroy adaptix --exec
```

Havoc is not native. A typical operator-created `~/.c4/providers/havoc.yaml` looks like:

```yaml
type: exec
name: havoc
start: "/path/to/start-havoc.sh"
stop: "/path/to/stop-havoc.sh"
health:
  cmd: "pgrep -f havoc >/dev/null"
timeout: 30
```

Adapt the commands to the real installation; the scaffold generated by `detect --apply` is placeholder configuration, not a working integration. When `c4 status havoc` is requested directly and no `--exec` is used, the CLI still prints a hard-coded native-provider `Not configured` row after any exec-provider row.

## Command reference

Use `c4 <command> --help` for subcommands and flags.

| Command | Current behavior |
| --- | --- |
| `c4 init [--skip-detect]` | Generate the default configuration and provider directory, then optionally detect installed frameworks. |
| `c4 deploy <c2> [--name <instance>] [--exec]` | Deploy Mythic, AdaptixC2, Sliver, or a named exec provider. `--name` selects a native lifecycle instance; it has no effect for exec providers. |
| `c4 start <mythic\|adaptix\|sliver> [--name <instance>]` | Start an existing Compose deployment without rebuilding Adaptix, or start the configured Sliver daemon. Exec providers are unsupported here. |
| `c4 stop <mythic\|adaptix\|sliver> [--name <instance>]` | Stop the selected native instance. Compose containers, volumes, checkouts, process/framework data, and generated files are kept; tracked process records may be cleared after a clean stop. |
| `c4 destroy <c2> [--force] [--name <instance>] [--exec]` | Tear down the selected lifecycle target after confirmation. Native host-data deletion remains separately confirmed even when `--force` skips infrastructure confirmation. |
| `c4 status [c2] [--name <instance>] [--exec]` | Show configured native providers and exec providers concurrently, or filter by exact name. `--name` selects the native lifecycle instance. |
| `c4 listener list [c2]` | List Mythic C2 profiles. Only `mythic` is supported. |
| `c4 listener start <name> [--c2 mythic]` | Start a Mythic C2 profile by name, creating it when absent. |
| `c4 listener stop <id> [--c2 mythic]` | Stop a Mythic C2 profile by numeric ID. |
| `c4 callback list [c2]` | List active Mythic callbacks. Only `mythic` is supported. |
| `c4 payload list [c2]` | List Mythic payloads. Only `mythic` is supported. |
| `c4 payload generate` | Present in the CLI but returns `not yet implemented`. |
| `c4 config init` | Create the configuration file and adjacent provider directory without running detection. |
| `c4 config set <key> [value\|-]` | Set one key while preserving the rest of the file. Secret keys must omit the value or use `-`. |
| `c4 config view` | Print a non-secret subset of the loaded configuration. |
| `c4 detect [--apply] [--json]` | Detect installed C2 frameworks from install paths, Docker container names, processes, and existing exec-provider YAML files. |
| `c4 completion <shell>` | Generate Cobra shell completion for `bash`, `zsh`, `fish`, or `powershell`. |

Fields returned by frameworks are sanitized before being written to the terminal so control characters cannot rewrite the display.

## Mythic lifecycle details

- `deploy`, `start`, `stop`, `status`, and `destroy` accept `--name`; without it, the Compose project is `mythic`.
- `mythic.local_path` may be a project directory or direct Compose file path. Directory mode recognizes standard Compose base names and includes one standard override file when present.
- `deploy mythic` runs `docker compose up -d`; `start mythic` also runs `up -d` for the configured files. Neither renders a Compose template; both act on the configured files as-is.
- `status mythic` combines two independent probes: Docker Compose state for the selected local project and GraphQL endpoint health for the configured endpoint. Endpoint health alone does not prove an explicitly named local project exists.
- `stop mythic` uses `docker compose stop`: containers are stopped but kept, along with networks, volumes, and data.
- `destroy mythic` first verifies that the selected project has containers or Compose-labeled volumes, then uses `docker compose down -v`. It also removes provably retired non-external volumes left by older Compose declarations and reports volumes it cannot safely remove.
- The host data purge is a separate prompt even when `--force` is used. C4 checks running and stopped containers for overlapping mounts before offering deletion and rechecks after confirmation. Broad operating-system, credential, configuration, personal-data, and container-runtime locations are refused. Declining, EOF, missing data, an empty directory, or a mount still in use keeps the data.

## Adaptix lifecycle details

- `deploy adaptix` runs the upstream `build-server-ext` profile to compile the server and extenders, verifies extracted files in `AdaptixServer/server-dist`, validates the effective runtime profile, rebuilds the runtime image, and starts the `runtime` profile.
- Rebuilding is explicit because ordinary `docker compose up` can reuse a stale runtime image after `server-dist` changes.
- `start adaptix` starts the existing runtime without rebuilding it, after applying the same effective-profile checks as deployment.
- `stop adaptix` uses `docker compose stop`; containers, networks, volumes, checkout data, and generated files are kept.
- `destroy adaptix` brings down both runtime and build profiles with `down -v`, verifies no project containers remain, and leaves the source checkout plus `server-dist` files in place.
- External volumes are preserved. Other ambiguous leftover volumes are reported for manual review because a project label proves namespace membership, not safe ownership of the volume contents.
- Deploy and start resolve the profile actually mounted at `/app/profile.yaml` in the runtime service, including a Compose override. Missing credentials, invalid ports, and the exact upstream sample passwords are refused.
- Upstream AdaptixC2 uses fixed container names and host networking. Only one Adaptix runtime can run on a Docker host at a time even when c4 project names differ; `--name` selects a project name but does not make concurrent runtimes possible.

## Sliver lifecycle details

- `deploy` and `start` launch `sliver-server daemon` detached with `SLIVER_ROOT_DIR` and the configured listener flags, append output to the instance log, and record the process group plus a random identity token.
- `stop` terminates only the verified tracked group and keeps all Sliver data. A second deploy while the verified group is running is refused.
- `destroy` stops the daemon and then asks separately before deleting the instance root. The purge is skipped or fails closed when a live process may still use an overlapping root, whether through `SLIVER_ROOT_DIR` or Sliver's passwd-home `.sliver` default; broad root locations are refused even when confirmed.
- Without `--name`, state lives directly in `sliver.root_dir`. A custom `--name` uses the disjoint sibling root formed by resolving that path and appending `-<instance>`; for example, `sliver-redteam`. Names are portable identifiers: 1–63 characters, starting with a letter or digit, then letters, digits, `.`, `_`, or `-`; trailing dots and Windows device names are rejected.
- The default listener is loopback-only `127.0.0.1:31337`. `tailscale` and `enable_wg` are mutually exclusive alternate listener modes.
- On Linux, process identity and root-use checks inspect `/proc`; on other platforms process verification fails closed when identity cannot be established.
- `status` TCP-probes only the direct listener mode. WireGuard and Tailscale instances are reported from managed process state because no direct TCP probe is meaningful.
- C4 does not yet manage Sliver listeners, callbacks, payloads, generated implants, or operator accounts.

## Detection and `--apply`

`c4 detect` scans:

- install directories under `~/Tools/c2/`;
- running Docker container names beginning with `mythic_`, `sliver_`, or `havoc_`;
- process listings for Mythic, `sliver-server`, `havoc-server`, or `havocs-server` indicators;
- existing `~/.c4/providers/*.yaml` files.

It recognizes `mythic`, `sliver`, and `havoc` install directories directly. Other directories count as generic exec candidates only when they contain `docker-compose.yml` or `start.sh`. Missing scan locations and unavailable Docker/process commands produce empty results rather than scan errors. Detection is discovery only: it does not imply lifecycle or API support.

`c4 detect --apply` writes scaffold YAML files for detected frameworks that are not already native or configured exec providers — in practice, detected Havoc or custom installations. It does **not** modify `c4.toml`; the current CLI help text overstates this behavior. Detection results with invalid provider names are skipped, existing YAML is not overwritten, and generated commands are placeholders whose health check always succeeds until edited.

`c4 detect --json` prints a JSON array on stdout and emits `[]` when nothing is found. Entries discovered from existing exec-provider YAML currently hard-code `running` to `false`; use `c4 status` for live health. This is a command-specific output flag, separate from the root logging flag below.

## Logging and global flags

| Global flag | Effect |
| --- | --- |
| `--config <path>` | Select a TOML configuration file. |
| `--verbose`, `-v` | Enable debug logging. |
| `--json` | Emit logs as JSON on stderr. Except for `c4 detect --json`, command results keep their normal output format. |

Logs go to stderr; normal tables and detection JSON go to stdout.

## Mythic TLS

C4 sends the Hasura admin secret on every Mythic request. With `ssl = true`, it verifies the server certificate and refuses to connect when verification fails. Mythic commonly uses a self-signed certificate, so trust it with exactly one of these `[mythic]` settings:

| Setting | Effect |
| --- | --- |
| `cert_fingerprint = "<sha256>"` | Pin the server certificate by SHA-256 fingerprint. Works for certificates without a matching hostname/IP. |
| `ca_file = "/path/ca.pem"` | Verify against this PEM bundle instead of the system trust store. |
| `insecure_skip_verify = true` | Disable verification. Anyone on the network path can read the admin secret. |

Read the fingerprint from the certificate file on the Mythic host, not over the network:

```bash
openssl x509 -in <mythic-cert.pem> -noout -fingerprint -sha256
```

TLS uses at least TLS 1.2. Cross-origin redirects are refused so the admin secret is not forwarded to an unexpected host.

C4 does not retry on `server_port` when `api_port` fails unless `server_port_fallback = true` is set. The fallback uses the same scheme and TLS settings as `api_port`.

With `ssl = false` and a non-loopback host, C4 warns that the admin secret is sent in clear text. Use TLS unless the endpoint is loopback-only or otherwise protected.
