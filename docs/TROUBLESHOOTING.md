# Troubleshooting

[← Documentation wiki](README.md) · [Usage guide](USAGE.md) · [Configuration reference](CONFIGURATION.md)

Use this page to identify what C4 is protecting, missing, or unable to verify. Do not bypass a lifecycle safeguard until you understand which object it is protecting.

## First diagnostic pass

```bash
c4 status --verbose
c4 config view
ls -l ~/.c4/c4.toml ~/.c4/providers/
```

For a specific target:

```bash
c4 status <name> --verbose
c4 status <name> --exec   # only when intentionally selecting an exec wrapper
```

Useful state locations:

- Mythic/AdaptixC2: `docker compose ps`, `docker ps -a`, and `docker volume ls` in the configured checkout.
- Sliver: the configured instance log and root under `sliver.root_dir` or its named sibling.
- Exec providers: `~/.c4/providers/<name>.log`, `<name>.pid`, and `<name>.pid.lock` beside the YAML.

## Configuration problems

| Symptom or error | Meaning | Fix |
| --- | --- | --- |
| `config already exists` | `c4 init` refuses to overwrite existing operator state. | Keep the file and use `c4 config set`, edit it manually, or move it aside deliberately. |
| `failed to read config` / `failed to unmarshal config` | The selected TOML file is unreadable or invalid. | Run with the intended `--config`, validate TOML syntax, and check ownership/permissions. |
| `config file ... is not a regular file` | The config path resolves to a device, socket, directory, or other non-file. | Point `--config` at a real TOML file or replace the path deliberately. |
| `private directory ... is not a directory` / `secure private directory` / symlinked private-directory error | C4 refuses to trust config or provider state in a shared/replaceable location. Symlinked directories are not chmodded automatically. | Use a real private directory, or tighten the symlink target to owner-only `0700` if that sharing is intentional. |
| Secret rejected on the command line | Keys containing `secret` would expose the value in shell history/process lists. | Use `printf '%s' "$SECRET" \| c4 config set mythic.hasura_secret -` or the Linux hidden prompt. |
| `hasura_secret not configured` | Mythic API commands cannot authenticate. No environment-variable override is currently read. | Set `mythic.hasura_secret` in `c4.toml` with `c4 config set mythic.hasura_secret`. |
| Exec provider ignored with `--config` | Custom config initialization creates an adjacent `providers/` directory, but current provider loading scans only `$HOME/.c4/providers`. | Put active exec YAML in `$HOME/.c4/providers/` for now, or account for this when testing alternate homes. |
| `invalid start command syntax` | The shell rejected the configured command during `sh -n` parsing without executing it. | Test the quoting/redirection syntax in a shell and fix the YAML. |
| `start command ... not found in PATH` | `status` validates an unquoted simple first command word with `exec.LookPath`. Bare names use `PATH`; path-containing values must exist and be executable. Quoting, expansions, assignments, and shell syntax skip this simple executable check. | Use an executable name on `PATH` or a correct executable path as the first word, or correct the intended shell syntax. |
| `errors loading providers` | At least one provider YAML is malformed or has an invalid name; valid siblings may still load. | Fix the named file. Check `type: exec`, YAML indentation, and a relative control-character-free name with no empty or dot path segments. |

## Docker and Compose problems

| Symptom or error | Meaning | Fix |
| --- | --- | --- |
| `docker compose ... failed` | Docker or Compose returned an error; C4 includes Compose output in the wrapped error. | Run `docker version` and `docker compose version`, then inspect the Compose project named in the error. |
| Docker socket permission errors | The operator cannot reach the configured Docker endpoint. | Fix Docker group/membership or `docker.socket`; do not run C4 as root merely to bypass socket permissions. |
| `mythic.local_path not set in config` | Mythic lifecycle has no Compose project to operate on. | Set `mythic.local_path` to an existing project directory or Compose file. |
| `no Compose project '<name>' found` | Destroy/stop refused because the selected project has no tracked objects. | Check `--name`; run `docker ps -a --filter label=com.docker.compose.project=<name>` and inspect volumes manually. |
| Compose state unknown but endpoint healthy | Docker inspection failed while GraphQL health succeeded. These are independent probes. | Fix Docker access first; do not treat API health as proof of local project ownership. |
| `volumes still present after teardown` | Compose teardown or retired-volume cleanup did not remove every project volume. | Inspect the listed volumes with `docker volume inspect`; remove only volumes whose contents and ownership are known. |
| Mythic purge not offered or data kept | C4 could not prove the host directory safe to delete, a container still mounts it, EOF answered no, the location is too broad, or the directory was empty/missing. | This is the safe path. Configure an instance-specific data directory, stop dependent containers, or delete the directory manually only after verifying ownership. |

## AdaptixC2 problems

| Symptom or error | Meaning | Fix |
| --- | --- | --- |
| Missing credentials, invalid ports, or sample passwords rejected | C4 resolved the effective `/app/profile.yaml` mount and found unsafe upstream defaults. | Edit `AdaptixServer/profile.yaml` or the intended override before deploying. |
| Runtime starts but uses old server files | Ordinary Compose startup can reuse a stale image; deployment rebuilds it explicitly. | Use `c4 deploy adaptix` after changing `server-dist`; use `start` only for an already built runtime. |
| Container name or port collision | Upstream Adaptix uses fixed container names and host networking. | Run only one Adaptix runtime per Docker host. `--name` does not create network isolation. |
| Volume left after destroy | C4 preserved an external volume or could not prove a leftover volume safe to delete. | Inspect it manually. The source checkout and `server-dist` intentionally remain. |
| `service ... does not mount /app/profile.yaml` or similar | The effective Compose model does not expose the profile file C4 must validate. | Restore the upstream mount or provide an equivalent bind-mounted file; do not bypass credential validation. |

## Sliver and process-supervision problems

| Symptom or error | Meaning | Fix |
| --- | --- | --- |
| `sliver-server binary ... not found or not executable` | The configured executable cannot be launched. | Install/provision Sliver outside C4 and set `sliver.binary_path` to a name on `PATH` or an absolute path. |
| `sliver.root_dir ... is too broad to manage safely` | The root could contain unrelated user or system data. | Choose an instance-specific directory such as `~/.c4/data/sliver`. |
| `tailscale and enable_wg cannot both be enabled` | The listener modes are mutually exclusive. | Enable at most one. |
| `already running` / second deploy refused | The recorded process group is still verifiably live. | Use `c4 stop`/`destroy` for the instance, or inspect the recorded process before changing state files. |
| `another lifecycle operation is already running` | A concurrent deploy/destroy holds the provider lifecycle lock. | Let the other operation finish and retry. The lock file can remain after the process exits; do not delete it as a first response. |
| `unverifiable process group` | The group exists but no member carries the deploy token; its numeric ID may have been recycled. | Do not delete the pid file as a first response. Inspect the process group manually and stop the real workload through its own controls. |
| `process group identity verification requires Linux (/proc)` | Token-based verification is Linux-specific. | Use Linux for tracked teardown, or configure/operate a reliable stop path when porting the workflow. |
| `process group ... survived cleanup` / `still exists after termination and forced kill` | A signal did not remove every process in the verified group, often because of permissions or a mixed-ownership process tree. | Inspect the process group manually; do not assume teardown succeeded because the CLI sent SIGTERM/SIGKILL. |
| `is not running` on stop | No verified live process exists for that instance. | Check whether the correct `--name` was used and inspect the instance log/root. |
| WireGuard/Tailscale status lacks a TCP probe result | There is no direct TCP listener to probe in those modes. | Interpret process state as the managed status and use Sliver tooling for framework-level health. |
| Root purge skipped because a live process may use the root | A process may still depend on the data through `SLIVER_ROOT_DIR` or Sliver's passwd-home `.sliver` default, or C4 could not prove otherwise. | Stop that process through the correct instance before deleting data. |

## Exec-provider problems

| Symptom or error | Meaning | Fix |
| --- | --- | --- |
| `start command is empty` | The YAML cannot deploy anything. | Add a real `start` command. |
| `log destination is a non-regular file` | The configured/default log target is neither a regular file nor the system null device. | Point `log_path` at a regular file or the null device; do not use sockets, devices, or other special files as logs. |
| `start command exited with error` | The command exited within the early-start window; output is in the provider log. | Read `~/.c4/providers/<name>.log` or the configured `log_path`. |
| `start command exited immediately ... no stop command is configured` | The launcher daemonized away or left no trackable group, so teardown would be impossible. | Add a working `stop` command or make `start` remain in the foreground. |
| `scrubbed its environment` | The process replaced itself in a way that removed the deploy token. | Do not scrub the environment in the launcher, or provide a reliable `stop` command. |
| `nothing to destroy` | Neither a successful stop path nor recorded process cleanup exists. | Verify whether the service is actually running; clean it up with the framework's own controls before editing state files. |
| Health is always failing | The health command/URL does not represent the service, or the service did not start. | Test the exact shell command/URL yourself; remember only HTTP 200 is healthy. |
| Scaffold health always succeeds | `detect --apply` writes `health.cmd: "echo ok"` placeholders. | Replace start, stop, and health commands before using the provider. |
| Detection result skipped by `--apply` | The detected name cannot be represented as a safe provider identifier, or a YAML file already exists. | Create/edit a provider YAML manually with a safe relative name. |

## Mythic GraphQL and TLS problems

| Symptom or error | Meaning | Fix |
| --- | --- | --- |
| `TLS certificate ... is not trusted` | Verification correctly failed, commonly because Mythic uses a self-signed certificate. | Use exactly one of `cert_fingerprint`, `ca_file`, or `insecure_skip_verify`; prefer fingerprint or CA trust. |
| `tls: ca_file ... contains no PEM certificates` | The configured CA file is not a usable PEM bundle. | Export the correct CA or server certificate as PEM and update `ca_file`. |
| `connection refused — is Mythic running` | No service accepted the connection at the configured endpoint. | Check `host`, `api_port`, Docker state, and whether fallback to `server_port` is intended. |
| `host unreachable` / `connection timed out` | Routing or filtering prevents access. | Verify network reachability independently of C4. |
| `refusing redirect` | The endpoint redirected across origins; C4 will not forward the admin secret there. | Configure the canonical Mythic endpoint instead of following the redirect. |
| `unexpected status` or GraphQL errors | The endpoint answered but rejected or failed the query. | Verify the Hasura secret, endpoint path/port, and Mythic/Hasura logs. |
| API works on one port but not the other | `server_port_fallback` is false by default. | Set it explicitly only when the direct backend fallback is intended; TLS settings are reused. |

## Detection problems

| Symptom | Meaning | Fix |
| --- | --- | --- |
| `No C2 frameworks detected` on a host with an installation | Detection is heuristic and scans fixed locations/names. | Check `~/Tools/c2/`, Docker container prefixes, process names, and existing provider YAML. Configure manually when the installation uses another layout. |
| `detect --json` prints `[]` | Nothing was detected; empty means an empty array by design, not scan failure. | Use table output and the scan rules above to investigate. |
| `--apply` did not update `c4.toml` | Current behavior only writes scaffold exec-provider YAML; CLI help is stale. | Edit the generated YAML and configuration manually. Generated files are scaffold placeholders, not working framework integrations. |
| Existing provider skipped by `--apply` | Existing YAML and native Mythic/Sliver entries are intentionally not overwritten. | Edit the existing provider file. |

## Confirmation and non-interactive behavior

- Native `destroy` operations prompt unless `--force` is passed.
- `--force` skips infrastructure teardown confirmation only; host-data deletion for Mythic and Sliver still has its own explicit confirmation.
- EOF or an empty answer is treated as no for data deletion.
- Piping multiple answers requires care because a single buffered reader is shared across prompts; prefer interactive use for destructive operations.

If a safeguard refuses an operation, preserve the evidence first: command output, relevant logs, `docker volume inspect`, process IDs, and the configured paths. Then decide whether the object is safe to remove manually.
