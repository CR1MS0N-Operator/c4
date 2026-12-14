# Quickstart

[← Documentation wiki](README.md) · [Usage guide](USAGE.md) · [Configuration reference](CONFIGURATION.md)

This quickstart has two paths:

1. a **safe local proof** that uses a synthetic loopback service and no real C2 installation; then
2. the shortest path to operating a real Mythic, AdaptixC2, or Sliver installation.

C4 does not install those frameworks. It operates installations and binaries you have already provisioned.

## 1. Install and initialize C4

Use the Go toolchain required by [go.mod](../go.mod):

```bash
go install github.com/CR1MS0N-Operator/c4@latest
export PATH="$(go env GOPATH)/bin:$PATH"  # if c4 is not already on PATH
c4 --help
c4 init --skip-detect
```

`c4 init` writes `~/.c4/c4.toml` with mode `0600`, creates `~/.c4/providers/` with mode `0700`, and never overwrites an existing configuration. Omit `--skip-detect` when you want the first-run host scan.

Inspect the effective configuration:

```bash
c4 config view
```

## 2. Prove the CLI without a C2 framework

The recorded demo uses an exec provider wrapped around a synthetic Go service bound to loopback. It demonstrates configuration, detection, deploy, status, and destroy without touching Mythic, AdaptixC2, Sliver, Havoc, Docker, or any external system.

![C4 CLI demo](demo/c4-demo.gif)

Run the same demo locally on Linux from a repository checkout:

```bash
git clone https://github.com/CR1MS0N-Operator/c4.git
cd c4

# Keep the parentheses: the subshell prevents the demo HOME/PATH
# from affecting your real configuration.
(
  demo_env="$(bash docs/demo/prepare-demo.sh)"
  source "$demo_env"

  c4 init --skip-detect
  cat ~/.c4/providers/range-c2.yaml
  c4 deploy range-c2
  c4 status range-c2
  c4 destroy range-c2 --force
  c4 detect --json
  c4 status range-c2
  rm -rf -- "${C4_DEMO_ROOT:?}"
)
```

The provider is named `range-c2` so it cannot be mistaken for a real framework. Its service listens only on `127.0.0.1` on a port selected when the demo environment is prepared. The preparation script creates a fresh private workspace with `mktemp` under the operator's cache directory; it never reuses or deletes a pre-existing workspace. See [demo documentation](demo/README.md) for regeneration and cleanup instructions.

## 3. Connect a real framework

Choose the framework you already operate. Full prerequisites and lifecycle semantics are in the [usage guide](USAGE.md). Before exposing any listener, Docker endpoint, or Mythic API beyond loopback, read the [operator security guide](security/operator-guide.md).

### Mythic

Required: an existing Mythic Compose project, Docker Compose v2, the Hasura GraphQL endpoint, and the Hasura admin secret.

```bash
c4 config set mythic.local_path ~/Tools/c2/mythic
c4 config set mythic.host 192.0.2.5
printf '%s' "$HASURA_SECRET" | c4 config set mythic.hasura_secret -
```

Configure exactly one TLS trust override when Mythic uses its self-signed certificate:

```bash
c4 config set mythic.cert_fingerprint <sha256-fingerprint>
# or: c4 config set mythic.ca_file /path/to/ca.pem
# or, only when you accept interception risk: insecure_skip_verify = true in c4.toml
```

Then:

```bash
c4 deploy mythic
c4 status mythic
c4 listener list mythic
```

### AdaptixC2

Required: an AdaptixC2 source checkout with its upstream Compose file, Docker Compose v2, and unique credentials in the effective teamserver profile.

```bash
c4 config set adaptix.local_path ~/Tools/c2/adaptix
# Edit AdaptixServer/profile.yaml in that checkout first.
c4 deploy adaptix
c4 status adaptix
```

`deploy adaptix` builds the server/extenders, validates the generated files and effective mounted profile, rebuilds the runtime image, and starts the runtime. Upstream host networking means only one Adaptix runtime can run on a Docker host at a time.

### Sliver

Required: a `sliver-server` binary on `PATH` or an absolute path in `sliver.binary_path`.

```bash
c4 deploy sliver
c4 status sliver
```

The default listener is loopback-only `127.0.0.1:31337`, and the default instance root is `~/.c4/data/sliver`. Use `c4 --help` and the [Sliver lifecycle details](USAGE.md#sliver-lifecycle-details) before exposing a listener or running named instances.

### Another C2 or custom tool

Create an exec-provider YAML in `~/.c4/providers/` with your own start/stop/health commands:

```yaml
type: exec
name: example
start: "/path/to/start-example"
stop: "/path/to/stop-example"
health:
  cmd: "pgrep -f example-server >/dev/null"
timeout: 30
```

Then:

```bash
c4 deploy example
c4 status example
c4 destroy example --force
```

Exec providers are command wrappers. They do not provide listener, callback, payload, or framework API operations.

## 4. Learn the operating model

- [Command reference](USAGE.md#command-reference) — every command and current limitation.
- [Configuration reference](CONFIGURATION.md) — complete `c4.toml` and exec-provider schema.
- [Architecture](../ARCHITECTURE.md) — why lifecycle, API, and host-data boundaries are separate.
- [Troubleshooting](TROUBLESHOOTING.md) — what common errors mean and how to fix them.
