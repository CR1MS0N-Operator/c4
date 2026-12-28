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

Authority: decision #289 and `~/Documents/ai-lab-vault/AGENTS.md` § "Language policy". Open point: existing shell glue is thin operator glue, not software, and stays until touched.

## Stack
- **Language:** Go 1.26+
- **CLI:** Cobra
- **Orchestration:** Docker Compose against the existing projects configured by `mythic.local_path` and `adaptix.local_path`
- **Backend:** Hasura GraphQL
- **Providers:** Mythic (native lifecycle + GraphQL API), AdaptixC2 (native lifecycle), Sliver (native daemon lifecycle), exec (generic wrapper for Havoc/custom tools)
- **Config:** TOML

## Routing & Issue Tracking
- Model/harness routing is resolved live at dispatch time from the private fleet routing matrix (never pinned in repo docs).
- Canonical issue tracking lives in the single vault Beads board with label `repo:c4` (no repo-local `.beads/`).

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
- **Commits:** Conventional Commits, one logical change per commit
- **Go style:** `gofmt`, `go vet ./...`, no new globals without justification
- **Providers:** New native C2 backends implement `pkg/provider/` and need explicit CLI wiring; generic command-backed tools can use exec-provider YAML without code changes
- **Compose:** Mythic and Adaptix lifecycle commands use the existing projects at `mythic.local_path` and `adaptix.local_path`
- **Tests:** Run `go test -race ./...` before every commit

## Guardrails
- **Do not push** without operator approval
- **Do not destroy** live C2 instances without explicit operator confirmation
- **Do not commit** secrets, API tokens, or live C2 config to repo
- **Documentation-only tasks** stay documentation-only

## Reference
- Glossary: [GLOSSARY.md](GLOSSARY.md)
- Architecture & ADRs: [ARCHITECTURE.md](ARCHITECTURE.md), [docs/adr/README.md](docs/adr/README.md)
- Threat model: [docs/security/threat-model.md](docs/security/threat-model.md)
- NightForge: [CR1MS0N-Operator/nightforge](https://github.com/CR1MS0N-Operator/nightforge)

## Live state outranks the record (fleet rule, 2026-10-26)

A measurement taken now outranks any document, skill or config that contradicts it — including this
file. Never pin live facts (model ids, prices, ports, paths, versions) in docs or skills: name the role
and resolve it live. Before a dispatch, run `cr1ms0n-fleet-check` (it fails loudly on a dead pin).
Canonical rule and its origin: `~/Documents/ai-lab-vault/AGENTS.md` § "Live state outranks the record".
