# Using C4

[← Project overview](../README.md) · [Architecture](../ARCHITECTURE.md) · [Contributing](../CONTRIBUTING.md)

## Requirements

- The Go toolchain specified in [go.mod](../go.mod) to build or install C4.
- Docker Engine with Docker Compose v2 for Mythic and AdaptixC2 lifecycle commands.
- An existing [Mythic](https://github.com/its-a-feature/Mythic) installation with a Compose project for lifecycle commands, and its Hasura GraphQL endpoint and admin secret for API commands.
- An existing [AdaptixC2](https://github.com/Adaptix-Framework/AdaptixC2) source checkout for Adaptix lifecycle commands.

C4 does not install Mythic, clone AdaptixC2, or provision their credentials. Generic exec providers use their own configured local commands and prerequisites.

## C2 support today

| Framework | What C4 can do now | What it cannot do now |
| --- | --- | --- |
| **Mythic** | Deploy/start/stop/destroy the configured Compose project; check status, manage listeners, and list callbacks/payloads through the Hasura GraphQL API. | `payload generate` is a stub. |
| **AdaptixC2** | Build, deploy, start, stop, inspect, and destroy the upstream Docker Compose project. | No Adaptix teamserver API integration, listener management, callback listing, or payload operations. |
| **Sliver** | Detect installations, containers, and processes with `c4 detect`; run operator-supplied commands by configuring it as a generic exec provider. | No dedicated Sliver provider, no Sliver API integration, and no standalone `c4 start sliver` or `c4 stop sliver`. |
| **Havoc** | Detect installations, containers, and processes with `c4 detect`; run operator-supplied commands by configuring it as a generic exec provider. | No dedicated Havoc provider, no Havoc API integration, and no standalone `c4 start havoc` or `c4 stop havoc`. |
| **Other/custom C2** | Wrap local start/stop/health commands in generic exec-provider YAML. | Listener, callback, and payload operations remain Mythic-only. |

For frameworks without a native provider, "support" means detection plus the generic command wrapper. C4 does not know framework-specific APIs or safe default lifecycle commands for them.

## Install and configure

```bash
go install github.com/CR1MS0N-Operator/c4@latest
c4 init
```

`c4 init` creates `~/.c4/c4.toml` and `~/.c4/providers/`, then scans for installed frameworks. Use `c4 init --skip-detect` to skip the scan. Initialization will not overwrite an existing configuration. With `--config /path/to/c4.toml`, the provider directory is created beside that configuration file.

Edit the generated TOML before connecting to Mythic or deploying Adaptix. The config loader expands a leading `~` or `~/` in path-valued settings:

| Setting | Current behavior |
| --- | --- |
| `mythic.local_path` | Path to the existing Mythic Compose project directory, or directly to a Compose file. Directory lookup understands the standard `compose.yaml`, `compose.yml`, `docker-compose.yml`, and `docker-compose.yaml` names, plus a standard override file when present. |
| `mythic.host` and `mythic.api_port` | Mythic GraphQL endpoint. |
| `mythic.server_port` and `mythic.server_port_fallback` | Optional fallback endpoint port; see [Mythic TLS](#mythic-tls). |
| `mythic.hasura_secret` | The installation's Hasura admin secret; keep it out of git. |
| `mythic.data_dir` | Host data directory offered for deletion during `c4 destroy mythic`; the purge is separately confirmed. |
| `mythic.ssl` | Use TLS for the GraphQL connection. |
| `mythic.cert_fingerprint` or `mythic.ca_file` | Trust the server certificate when it is not in the system store. |
| `adaptix.local_path` | Directory containing the AdaptixC2 source checkout and its Compose file. Replace the sample credentials in its `AdaptixServer/profile.yaml` before deploying. |
| `docker.socket` | Docker host endpoint used for Compose commands. The generated `unix:///var/run/docker.sock` is valid. URL schemes are used as-is; a bare path containing `/` is treated as a Unix socket, a bare hostname as TCP, and `""` inherits the Docker environment. |

`mythic.version` and `defaults.data_dir` are configuration/display metadata rather than lifecycle inputs. `docker.compose_dir` is loaded and displayed by `c4 config view` but is not used by the current lifecycle implementation. In particular, C4 does not render `resources/compose/mythic.tmpl.yml` during `deploy`. C4 does not provision Adaptix credentials; deploy and start refuse the exact upstream sample passwords in the effective mounted profile.

An alternative configuration path can be selected with `c4 --config /path/to/c4.toml <command>`.

### Setting the Hasura secret

`c4.toml` holds the Hasura admin secret, so C4 writes it with mode `0600` and creates `~/.c4` with mode `0700`. `c4 config set` refuses a value on the command line for any key containing `secret` (it would show in the process list and shell history) and never prints it back:

```bash
c4 config set mythic.hasura_secret                            # Linux: prompts, no echo
printf '%s' "$SECRET" | c4 config set mythic.hasura_secret -  # any platform: reads stdin
```

The no-echo prompt is Linux-only; on other platforms pipe the value on stdin with the `-` form. Non-secret keys may be set directly, for example `c4 config set mythic.host 192.0.2.5`.

C4 currently reads the secret only from `c4.toml`. Although some error text mentions `C4_MYTHIC_HASURA_SECRET`, no environment-variable override is wired into the current config loader.

Inspect status after configuring the connection:

```bash
c4 status mythic
```

`c4 status` without a target checks Mythic, Adaptix, and configured exec providers. Exec-provider YAML files live in `~/.c4/providers/`.

## Exec providers

A generic exec provider is a YAML file in `~/.c4/providers/`. Only files ending in `.yaml` are loaded. Minimal example:

```yaml
type: exec
name: example
start: "./start-example.sh"
stop: "./stop-example.sh"
health:
  cmd: "pgrep -f example-server >/dev/null"
timeout: 30
```

Keys:

| Key | Behavior |
| --- | --- |
| `type` | Must be `exec`. |
| `name` | Required; this is the name passed to `c4 deploy`, `c4 destroy`, and `c4 status`. |
| `start` | Shell command run by `c4 deploy <name>`. C4 starts it detached (in its own process group where supported) and appends stdout/stderr to the provider log. |
| `stop` | Optional graceful-stop shell command run by `c4 destroy <name>` before tracked process-group cleanup. |
| `health.http` | Optional URL to GET; HTTP 200 is healthy. Preferred over `health.cmd` when both are set. |
| `health.cmd` | Optional shell command; exit status 0 is healthy. |
| `timeout` | Seconds allowed for the stop command; the same value is the SIGTERM grace period before SIGKILL, capped at 5 seconds. Defaults to 30. |
| `log_path` | Optional log file for start-command output. Defaults to `<name>.log` beside the provider YAML; a leading `~` is expanded. |

Exec providers do not support listener, callback, or payload operations. The standalone `c4 start` and `c4 stop` commands do not operate on exec providers. If an exec provider's stored name collides with a native provider (for example an existing wrapper named `adaptix`), use `--exec` with `deploy`, `destroy`, or `status` to select the wrapper without renaming it or losing its process-tracking files.

### Exec-provider process tracking

On Linux, `deploy` records the started process group and a random per-deploy identity token in `<name>.pid` beside the provider YAML. A second `deploy` is refused while that verified group is still running. `destroy` runs the configured `stop` command, verifies the recorded group still carries the token, and only then signals the group, so a recycled process group id is not killed.

Token verification reads `/proc`, so tracked process teardown is Linux-only. On other platforms, configure a working `stop` command. If a start command cannot be tracked and no `stop` command exists, `deploy` fails and kills the just-started process rather than leaving it unmanageable. Commands that scrub their environment (for example `exec env -i ...`) have the same tracking limitation.

Destroying an exec provider does not remove the framework or its data; it runs the configured stop command and any verifiable process-group cleanup.

### Sliver, Havoc, and custom C2s

Sliver and Havoc have no dedicated provider implementation. To put either one under C4's generic command wrapper, create an exec-provider YAML named after it and supply the real commands for your installation. For example, adapt this `~/.c4/providers/sliver.yaml`:

```yaml
type: exec
name: sliver
start: "/path/to/start-sliver-server.sh"
stop: "/path/to/stop-sliver-server.sh"
health:
  cmd: "pgrep -f sliver-server >/dev/null"
timeout: 30
```

With that file in place, `c4 deploy sliver` runs `start`, `c4 destroy sliver` runs the configured teardown after confirmation, and `c4 status` includes the exec-provider health result. Havoc and custom C2 tools use the same mechanism with their own names and commands.

Because `sliver` and `havoc` are also hard-coded placeholder rows in the current status implementation, `c4 status sliver` or `c4 status havoc` can show both the real exec-provider row and a separate `Not configured` row. Treat the `Not configured` row as the absence of a native provider, not as a failure of the exec-provider health check.

## Command reference

Use `c4 <command> --help` for subcommands and flags.

| Command | Current behavior |
| --- | --- |
| `c4 init [--skip-detect]` | Generate the default configuration and provider directory, then optionally detect installed frameworks. |
| `c4 deploy <c2> [--name <instance>]` | For `mythic`, run `docker compose -p <instance> -f <compose file> up -d`; the instance defaults to `mythic`. For `adaptix`, build and extract the server/extenders, validate the generated files, rebuild the runtime image, and start it; the instance defaults to `adaptix`. For an exec provider, run its configured `start` command detached. `--name` has no effect for exec providers. |
| `c4 start <mythic\|adaptix> [--name <instance>]` | Run `docker compose -p <instance> up -d` for the configured Compose files without rebuilding Adaptix. |
| `c4 stop <mythic\|adaptix> [--name <instance>]` | Run `docker compose -p <instance> stop` after verifying the project exists. Containers, volumes, and data are kept. |
| `c4 destroy <c2> [--force] [--name <instance>]` | For `mythic`, tear down the Compose project and volumes, then offer a separately confirmed data-directory purge. For `adaptix`, tear down both Compose profiles and their managed volumes while keeping the source checkout and `server-dist` files; retired volumes whose ownership cannot be proven are reported rather than deleted. For an exec provider, run its configured teardown after confirmation. |
| `c4 status [c2] [--name <instance>]` | Show Mythic, Adaptix, and exec-provider status, or filter by exact name. `--name` selects the Compose project for lifecycle providers. When requested directly, `sliver` and `havoc` include hard-coded native-provider `Not configured` rows even when an exec provider of the same name is configured. |
| `c4 listener list [c2]` | List Mythic C2 profiles. Only `mythic` is supported. |
| `c4 listener start <name> [--c2 mythic]` | Start a Mythic C2 profile by name, creating it when absent. |
| `c4 listener stop <id> [--c2 mythic]` | Stop a Mythic C2 profile by numeric ID. |
| `c4 callback list [c2]` | List active Mythic callbacks. Only `mythic` is supported. |
| `c4 payload list [c2]` | List Mythic payloads. Only `mythic` is supported. |
| `c4 payload generate` | Present in the CLI but returns `not yet implemented`. |
| `c4 config init` | Create the configuration file and adjacent provider directory without running detection. |
| `c4 config set <key> [value\|-]` | Set one key while preserving the rest of the file. Omit the value or use `-` to read it from stdin; secret keys must use one of those forms. |
| `c4 config view` | Print a non-secret subset of the loaded configuration. |
| `c4 detect [--apply] [--json]` | Detect installed C2 frameworks from install paths, Docker container names, processes, and existing exec-provider YAML files. |
| `c4 completion <shell>` | Generate Cobra shell completion for `bash`, `zsh`, `fish`, or `powershell`. |

### Mythic lifecycle details

- `deploy`, `start`, `stop`, `status`, and `destroy` all accept `--name` for Mythic and resolve the same Compose project name. Without `--name`, the project is `mythic`.
- `mythic.local_path` may be a project directory or a direct Compose file path. Directory mode includes the matching Compose override file when present.
- `stop mythic` uses `docker compose stop`: containers are stopped but kept, along with networks, volumes, and data.
- `destroy mythic` first verifies that the named project has containers or Compose-labeled volumes, then uses `docker compose down -v`. It also removes retired non-external volumes left by older Compose declarations and reports any volumes that remain.
- The Mythic data purge is a separate prompt even when `--force` is used. C4 checks that no running or stopped container still mounts the data directory before offering or performing deletion; declining or EOF keeps the data.

### Adaptix lifecycle details

- `deploy adaptix` runs the upstream `build-server-ext` profile to compile the server and extenders, verifies the extracted files in `AdaptixServer/server-dist` and the effective runtime profile, then rebuilds and starts the `runtime` profile. Rebuilding is explicit because `docker compose up` by itself can reuse a stale runtime image after `server-dist` changes.
- `start adaptix` starts the existing runtime without rebuilding it, after applying the same effective-profile credential checks as deployment. `stop adaptix` uses `docker compose stop`, keeping containers, networks, volumes, checkout data, and generated files.
- `destroy adaptix` brings down both runtime and build profiles with `down -v`, verifies no project containers remain, and leaves the source checkout plus generated `server-dist` files in place. It never deletes a volume merely because the volume carries the project label: external volumes from either profile are preserved, and other leftovers are reported for manual review because labels prove namespace rather than checkout ownership.
- Deploy and start validate the effective teamserver profile mounted at `/app/profile.yaml` (including a Compose override) and refuse missing credentials, invalid ports, and the exact upstream sample passwords. Edit `AdaptixServer/profile.yaml` in the checkout before deploying.
- Upstream AdaptixC2 uses fixed container names and host networking. Only one Adaptix runtime can run on a Docker host at a time even when c4 project names differ; `--name` selects an instance name, it does not make concurrent Adaptix runtimes possible.

### Detection and `--apply`

`c4 detect` scans `~/Tools/c2/`, running Docker container names, process names, and existing `~/.c4/providers/*.yaml` files. It recognizes `sliver` and `havoc` install directories, container names beginning with `sliver_` or `havoc_`, and `sliver-server`, `havoc-server`, or `havocs-server` process names, as well as custom install directories containing `docker-compose.yml` or `start.sh`. Detection is discovery only: it does not imply lifecycle or API support.

`c4 detect --apply` writes scaffold YAML files for detected frameworks that are not already represented as Mythic or exec-provider configuration (in practice, detected Sliver/Havoc installations). It does not modify `c4.toml`; the current CLI help text overstates this behavior. Generated commands are placeholders; edit them before use.

`c4 detect --json` prints detection results as JSON on stdout. This is a command-specific output flag, separate from the root logging flag described below.

### Logging and global flags

| Global flag | Effect |
| --- | --- |
| `--config <path>` | Select a TOML configuration file |
| `--verbose`, `-v` | Enable debug logging |
| `--json` | Emit logs as JSON on stderr; except for `c4 detect --json`, command results keep their normal output format |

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

C4 does not retry on `server_port` when `api_port` fails unless `server_port_fallback = true` is set. The fallback uses the same scheme and TLS settings as `api_port`.

With `ssl = false` and a non-loopback host, C4 warns that the admin secret is sent in clear text. Use TLS unless the endpoint is loopback-only or otherwise protected.
