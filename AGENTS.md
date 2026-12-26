# c4 — Agent Rules

## Purpose
C4 is the **C2 Control Center** for the CR1MS0N continuous adversarial validation platform — a CLI to manage existing Mythic and AdaptixC2 Docker Compose deployments, supervise a configured Sliver daemon, query Mythic through its Hasura GraphQL backend, detect Havoc/custom C2 installations, and wrap non-native tools in generic exec providers. A dedicated Havoc provider is not implemented.

Pairs with [[nightforge]] (measurement/mobilization) and [[veil]] (validation substrate).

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
- **Orchestration:** Docker Compose against the existing projects configured by `mythic.local_path` and `adaptix.local_path` (`resources/compose/` is not rendered by the CLI today)
- **Backend:** Hasura GraphQL
- **Providers:** Mythic (native lifecycle + GraphQL API), AdaptixC2 (native lifecycle), Sliver (native daemon lifecycle), exec (generic wrapper for Havoc/custom tools)
- **Config:** TOML

## Agent Architecture
- **Brain:** Hermes Desktop (planning, review)
- **Executor:** dsh web API (deepseek) — code generation, refactoring
- **Local:** Pi Agent (Qwen3.8-27B) — for privacy-sensitive code review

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
  c4lib/        shared constants
resources/
  compose/      Compose template assets (not rendered by current CLI commands)
docs/           operator wiki, ADRs, troubleshooting, and terminal demo
main.go
go.mod
```

## Conventions
- **Commits:** Conventional Commits, one logical change per commit
- **Go style:** `gofmt`, `go vet ./...`, no new globals without justification
- **Providers:** New native C2 backends implement `pkg/provider/` and need explicit CLI wiring; generic command-backed tools can use exec-provider YAML without code changes
- **Compose:** Mythic and Adaptix lifecycle commands use the existing projects at `mythic.local_path` and `adaptix.local_path`; `resources/compose/` templates are assets, not part of the current deploy path
- **Tests:** Run `go test ./...` before every commit

## Guardrails
- **Do not push** without operator approval
- **Do not destroy** live C2 instances without explicit operator confirmation
- **Do not modify** `resources/compose/` templates without updating provider tests
- **Do not commit** secrets, API tokens, or live C2 config to repo
- **Documentation-only tasks** stay documentation-only

## Subagent-Driven Development
For multi-step work (provider addition, lifecycle changes, compose refactor):
1. **Decompose:** Plan into independent steps (read provider spec, draft code, write tests, update docs)
2. **Spawn parallel leaves:** Dispatch independent steps as parallel dsh sessions (one per step)
3. **Synthesize:** Parent (Hermes) collects `session.history` from each, verifies, integrates
4. **Verify:** `go build ./... && go test ./...` must pass before commit

## Escalation Triggers
- Provider API change (Mythic/Sliver breaking changes)
- Hasura schema change
- Docker Compose version upgrade
- New C2 framework integration request
- Security finding in C2 deployment code

## Reference
- Platform context: [[ai-lab-vault|AGENTS.md]]
- NightForge: [[nightforge]]
- Veil: [[veil]]

## Live state outranks the record (fleet rule, 2026-10-26)

A measurement taken now outranks any document, skill or config that contradicts it — including this
file. Never pin live facts (model ids, prices, ports, paths, versions) in docs or skills: name the role
and resolve it live. Before a dispatch, run `cr1ms0n-fleet-check` (it fails loudly on a dead pin).
Canonical rule and its origin: `~/Documents/ai-lab-vault/AGENTS.md` § "Live state outranks the record".
