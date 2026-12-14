# C4 terminal demo

[← Documentation wiki](../README.md) · [Quickstart](../QUICKSTART.md) · [Usage guide](../USAGE.md)

![C4 CLI demo](c4-demo.gif)

The recording demonstrates the generic exec-provider path with a synthetic service named `range-c2`. It deliberately avoids real C2 infrastructure: no Docker containers, Mythic/AdaptixC2/Sliver/Havoc installations, external listeners, credentials, targets, or live framework data are touched. The visible `c4 config view` output includes the built-in local `unix:///var/run/docker.sock` default; that is displayed configuration only, and the demo never uses Docker.

## What the demo proves

- `c4 init --skip-detect` creates private operator configuration.
- An exec-provider YAML can describe a local lifecycle.
- `c4 deploy` starts the service detached and records process state.
- `c4 status` verifies the configured HTTP health check.
- `c4 destroy --force` verifies and terminates the tracked process group.
- `c4 detect --json` inventories the retained provider configuration.
- `c4 status` then reports the stopped service.

## Demo topology

```mermaid
flowchart LR
    tape[c4-demo.tape] --> prep[prepare-demo.sh]
    prep --> c4bin["~/.cache/c4-demo.XXXXXXXX/bin/c4"]
    prep --> rangebin["~/.cache/c4-demo.XXXXXXXX/bin/range-c2"]
    prep --> yaml["~/.cache/c4-demo.XXXXXXXX/home/.c4/providers/range-c2.yaml"]
    c4bin --> yaml
    c4bin --> rangebin
    rangebin --> loopback["http://127.0.0.1:selected-port/health"]
```

The runnable recording sources are [`c4-demo.tape`](c4-demo.tape) and [`prepare-demo.sh`](prepare-demo.sh). The preparation script creates a fresh private workspace with `mktemp` under `~/.cache`, builds `c4` and the small Go service, chooses a free loopback port in `18080–18119`, and writes the provider YAML plus a demo `env.sh`. It prints the `env.sh` path on stdout so callers can capture it instead of hard-coding the random workspace. It never reuses or deletes a pre-existing workspace, and setup failures remove only the fresh directory created by that run. The service is implemented in [`rangec2/main.go`](rangec2/main.go) and binds only to `127.0.0.1`.

## Regenerate the GIF

Requirements:

- Linux (the recorded process-group lifecycle verifies identity through `/proc`);
- the Go toolchain required by [go.mod](../../go.mod);
- `bash` and GNU coreutils (`mktemp`, `seq`, and `stat`);
- [VHS v2](https://github.com/charmbracelet/vhs) on `PATH`; and
- optionally JetBrains Mono for the recorded font.

Install VHS v2:

```bash
go install charm.land/vhs/v2@v2.0.0
```

From the repository root, validate and render:

```bash
vhs validate docs/demo/c4-demo.tape
vhs docs/demo/c4-demo.tape
```

The tape writes `docs/demo/c4-demo.gif`. Commit the updated GIF and tape together whenever visible CLI behavior changes. The demo intentionally omits a YAML `stop` command so the recording exercises C4's token-verified process-group teardown rather than a service-specific stop wrapper.

## Run the same commands manually

Keep the parentheses: the subshell prevents the demo `HOME` and `PATH` from affecting real operator configuration.

```bash
(
  demo_env="$(bash docs/demo/prepare-demo.sh)"
  source "$demo_env"

  c4 init --skip-detect
  c4 config view
  cat ~/.c4/providers/range-c2.yaml
  c4 deploy range-c2
  c4 status range-c2
  c4 destroy range-c2 --force
  c4 detect --json
  c4 status range-c2
  rm -rf -- "${C4_DEMO_ROOT:?}"
)
```

If the block is interrupted before cleanup, `C4_DEMO_ROOT` is inside the subshell only. Remove the unneeded fresh `~/.cache/c4-demo.XXXXXXXX` directory manually after confirming it is the demo workspace created by that run.

## Demo maintenance rules

- Keep the fake service loopback-only and clearly named `range-c2`.
- Do not point the demo at real framework checkouts, Docker projects, credentials, listeners, or targets.
- Keep setup hidden in the tape; the visible recording should show operator-facing commands only.
- If a command's output changes, update the wait patterns and regenerate the GIF rather than leaving stale output in the README.
