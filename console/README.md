# c4-console

Desktop GUI prototype for [C4](../README.md) built on Rust and a pinned pre-release revision of [Rune](https://github.com/anomalyco/rune).

## Boundary

- **Read-only consumer:** invokes `c4 <subcommand> -o json` (`status`, `detect`, `listener list`, `callback list`, `payload list`) as a subprocess.
- **No secret bypass:** never reads `c4.toml`, `*_FILE` credentials, Docker sockets, or C2 endpoints directly.
- **Contract-checked:** validates `schema_version: "v1"` and `command` on every stdout envelope, strips control characters defensively, and records sanitized stderr/warnings in the Logs tab.
- **Binary resolution:** `C4_BIN`, then sibling `c4`, then `c4` on `PATH`. Set `C4_CONSOLE_DEMO=1` to run with the synthetic fixture without querying a live CLI.

## Verify

```sh
rune check --pins-only
cargo test
cargo clippy --all-targets
cargo run -- --snap overview-dark.png --scene overview --theme dark --size 1120x720
cargo run -- --snap overview-light.png --scene overview --theme light --size 1120x720
cargo run -- --snap listeners-dark.png --scene listeners --theme dark --size 1120x720
cargo run -- --snap callbacks-dark.png --scene callbacks --theme dark --size 1120x720
cargo run -- --snap payloads-dark.png --scene payloads --theme dark --size 1120x720
cargo run -- --snap logs-dark.png --scene logs --theme dark --size 1120x720
```

## Rune pin

Pinned to Rune `dev` revision `525025527ba1b763aca171e4e9e63688216c32eb` (`https://github.com/anomalyco/rune`). Update `rune` and every `[patch.crates-io]` entry together when bumping, then run `rune check --pins-only`. Because Rune is pre-release, expect API adjustments on revision bumps.
