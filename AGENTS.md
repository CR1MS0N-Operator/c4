# c4 — Agent Rules

## Purpose
C4 is the **C2 Control Center** for the CR1MS0N continuous adversarial validation platform — a CLI to manage existing Mythic and AdaptixC2 Docker Compose deployments, supervise a configured Sliver daemon, query Mythic through its Hasura GraphQL backend, detect Havoc/custom C2 installations, and wrap non-native tools in generic exec providers. A dedicated Havoc provider is not implemented.

Pairs with [NightForge](https://github.com/CR1MS0N-Operator/nightforge) (workstation and host/agent auditing) and `cr1ms0n-t3th3r` (offsec execution harness). See [GLOSSARY.md](GLOSSARY.md) for canonical terminology.

## Language policy (operator rule, 2026-11-01, decision #289)

Only Rust, Go and C/C++ ship first-party software:

- **Big projects** — services, long-lived programs, substantial internal logic → **Rust**, as much as possible.
- **Tools and scripts** — first-party CLIs, gates, helpers → **Go**, standard library only.
- **C/C++** — only when a measurement shows a drastic difference; never a default, never a preference.

**Browser UI is the one scoped exception (decision #290).** TypeScript is permitted for code that runs
in a browser when an application genuinely needs a framework; services and APIs stay Rust/Go, and a
TypeScript/Node backend is a violation, not an application of the exception. Static/content sites are
content, not software.

**This repo is a tool (Go) — c4 is a first-party CLI that drives C2 lifecycles.** New code uses the standard library only; the existing Cobra/Viper/zerolog dependencies predate this rule.

Why these rules exist:
- **#289 (2026-11-01):** without explicit tiering, new binaries defaulted to Go by proximity to the neighboring Go tools repo and the Rust tier went unused.
- **#290 (2026-11-02):** propagating `#289` hit `azrael-security` (a Next.js/TypeScript static site) with a contradictory rule, so TypeScript was scoped strictly to browser UI.

Authority: decisions #289/#290 and `~/Documents/ai-lab-vault/AGENTS.md` § "Language policy". Open point: existing shell glue is thin operator glue, not software, and stays until touched.

## Stack
- **Language:** Go (version in [go.mod](go.mod))
- **CLI:** Cobra
- **Orchestration:** Docker Compose against the existing projects configured by `mythic.local_path` and `adaptix.local_path`
- **Backend:** Hasura GraphQL
- **Providers:** Mythic (native lifecycle + GraphQL API), AdaptixC2 (native lifecycle), Sliver (native daemon lifecycle), exec (generic wrapper for Havoc/custom tools)
- **Config:** TOML

## Routing & Issue Tracking
- Model/harness routing is resolved live at dispatch time from the private fleet routing matrix, never pinned in repo docs (2026-10-26, decision #271; see § Live state outranks the record below for the measured failure).
- Canonical issue tracking lives in the single vault Beads board with label `repo:c4` (no repo-local `.beads/`; `10131e4` gitignored local `.beads/` state so split boards cannot diverge from the single board).

## Commands
```bash
go build -o c4 .
go vet ./...
go test ./...
./c4 detect              # scan host for installed C2 frameworks
./c4 deploy <instance>          # Mythic/Adaptix compose deploy, Sliver daemon start, or an exec provider's detached start command
./c4 start mythic|adaptix|sliver # start the native Mythic, Adaptix, or Sliver instance
./c4 stop mythic|adaptix|sliver  # stop the native Mythic, Adaptix, or Sliver instance; data is kept
./c4 destroy <instance>          # native infrastructure or exec-provider teardown; host-data deletion stays separately confirmed
```

## Repository Layout
```
cmd/            CLI commands (Cobra)
pkg/
  provider/     provider abstraction and shared types
  mythic/       Mythic provider implementation
  adaptix/      AdaptixC2 lifecycle provider
  sliver/       Sliver daemon provider implementation
  execprovider/ generic shell-command provider and tracked process supervisor
  docker/       Docker Compose CLI wrapper
  graphql/      Hasura client and TLS handling
  config/       TOML configuration loading/saving
  detect/       framework detection
  output/       versioned stdout JSON output formatting
  c4lib/        shared constants and version resolution
docs/           operator wiki, ADRs, troubleshooting, and terminal demo
main.go
go.mod
```

## Conventions
- **Commits:** Conventional Commits, one logical change per commit (enforced by `.github/workflows/commitlint.yml`; `658341a` / PR #3 added the missing config after `Lint Commits` could not pass).
- **Go style:** `gofmt`, `go vet ./...` (enforced by `.github/workflows/ci.yml`; `282a545` and `0ffbe1b` fixed unformatted files). Keep lifecycle and config helpers free of global Viper/Cobra state (`d516335`: global Viper never read the existing `c4.toml`, so `config set` overwrote it with only the single key; `3dc15a5` decoupled `mythicProject` from Cobra so tests could exercise `destroyMythic` directly).
- **Providers:** New native C2 backends implement `pkg/provider/` and need explicit CLI wiring; generic command-backed tools can use exec-provider YAML without code changes ([ADR 0002](docs/adr/0002-explicit-provider-wiring.md), [ADR 0005](docs/adr/0005-exec-provider-yaml-boundary.md): `pkg/provider` mixes lifecycle with Mythic-only GraphQL methods, so dynamic discovery would dispatch into unsupported operations).
- **Compose:** Mythic and Adaptix lifecycle commands use the existing projects at `mythic.local_path` and `adaptix.local_path` ([ADR 0001](docs/adr/0001-control-plane-not-installer.md), [ADR 0003](docs/adr/0003-compose-lifecycle-boundary.md); `2b2e993` removed the unrendered `resources/compose/mythic.tmpl.yml` template because no CLI command used it).
- **Tests:** Run `go test -race ./...` before every commit (matches the required `Go build + vet` check in `.github/workflows/ci.yml`; `fb4e6ce` restored that job name after a rename blocked PR merges because the required check never reported).

## Guardrails
- **Do not push** without operator approval (operator authority boundary mirrored in `CONTRIBUTING.md`; no repo incident recorded).
- **Do not destroy** live C2 instances without explicit operator confirmation (`3dc15a5`: `docker compose` exits 0 for nonexistent projects, so exit status alone cannot prove ownership; `3bea1ec` / [ADR 0007](docs/adr/0007-separate-host-data-deletion.md): purge must recheck live mounts after confirmation to avoid deleting mounted host data; [ADR 0004](docs/adr/0004-token-verified-process-groups.md): recycled PGIDs could kill unrelated workloads without `C4_DEPLOY_TOKEN` verification).
- **Do not commit** secrets, API tokens, or live C2 config to repo (`docs/security/threat-model.md`: `x-hasura-admin-secret` grants admin control over Mythic; `d516335`: `c4.toml` was previously written `0644` and `config set` took secrets on argv and printed them back; gated by `.github/workflows/security-scan.yml` and `.gitleaks.toml` / `3c433ea`).

## Reference
- Glossary: [GLOSSARY.md](GLOSSARY.md)
- Architecture & ADRs: [ARCHITECTURE.md](ARCHITECTURE.md), [docs/adr/README.md](docs/adr/README.md)
- Threat model: [docs/security/threat-model.md](docs/security/threat-model.md)
- NightForge: [CR1MS0N-Operator/nightforge](https://github.com/CR1MS0N-Operator/nightforge)

## Live state outranks the record (fleet rule, 2026-10-26)

A measurement taken now outranks any document, skill or config that contradicts it — including this
file. Never pin live facts (model ids, prices, ports, paths, versions) in docs or skills: name the role
and resolve it live. Before a dispatch, run `cr1ms0n-fleet-check` (it fails loudly on a dead pin).
Why: on 2026-10-26 (decision #271), a dead `:free` pin fell back silently to a metered model reporting
`cost 0/0` (`pricingStatus: "unknown"`), spending 712M tokens / 4,574 requests (62.5% of the weekly
quota window) over eight days before it was caught.
Canonical rule and its origin: `~/Documents/ai-lab-vault/AGENTS.md` § "Live state outranks the record".
