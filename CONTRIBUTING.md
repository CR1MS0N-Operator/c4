# Contributing to C4

Thanks for contributing. C4 is the **C2 Control Center** of the CR1MS0N continuous adversarial validation platform — a Go CLI that operates existing Mythic and AdaptixC2 Docker Compose projects, supervises configured Sliver daemons, queries Mythic through its Hasura GraphQL backend, detects Havoc/custom C2 installations, and wraps non-native tools in generic exec providers. A dedicated Havoc provider is not implemented. Before changing behavior, read [ARCHITECTURE.md](ARCHITECTURE.md), the relevant [ADR](docs/adr/README.md), and [docs/USAGE.md](docs/USAGE.md).

## Prerequisites

- The Go toolchain required by [go.mod](go.mod)
- Docker Engine 24+ with Docker Compose v2 for Mythic and AdaptixC2 lifecycle work
- A Mythic Hasura GraphQL endpoint for API-command testing (optional for build/vet)
- A local `sliver-server` binary for Sliver lifecycle testing (optional for build/vet)

No real C2 installation is required for the compile/test suite or for regenerating the synthetic terminal demo in [docs/demo](docs/demo/README.md).

## Development setup

```bash
# Clone
git clone https://github.com/CR1MS0N-Operator/c4.git
cd c4

# Build the CLI
go build -o c4 .

# Vet + test
go vet ./...
go test ./...
```

The module path is `github.com/CR1MS0N-Operator/c4`.

## Building and testing

```bash
# Compile all packages
go build ./...

# Build the CLI binary used by the smoke run
go build -o c4 .

# Vet
go vet ./...

# Test
go test ./...

# Smoke run (no Mythic required)
./c4 --help
./c4 detect
./c4 detect --json

# Mythic API checks (require a configured Mythic endpoint)
./c4 status mythic
./c4 listener list
```

Run `go vet ./... && go test ./...` before every commit. The current CI workflow checks gofmt, builds, vets, runs `go test -race ./...`, and runs govulncheck. Pull requests and pushes also run the deterministic `secscan` gate; see [docs/security/secscan.md](docs/security/secscan.md) for local invocation and triage rules.

## Code style

- `gofmt`/`gofumpt` clean, `go vet` clean — no lint suppressions without a comment.
- Errors are values: wrap with `fmt.Errorf("...: %w", err)`; never swallow errors silently.
- New native C2 backends implement `pkg/provider` and need explicit CLI wiring; generic command-backed tools can use exec-provider YAML without code changes.
- Mythic lifecycle commands use the existing Compose project configured by `mythic.local_path`. `resources/compose` is a template asset and is not rendered by the current deploy path.
- Adaptix lifecycle commands use the existing checkout configured by `adaptix.local_path`; its deploy/build, start, stop, and destroy semantics are not interchangeable with Mythic.
- Sliver lifecycle commands use the process-supervision rules in `pkg/sliver`/`pkg/execprovider`; do not weaken token or root validation to simplify tests.
- Config lives in `pkg/config`; defaults are written to `~/.c4/c4.toml` by `c4 init`.

## Commit conventions

Use [Conventional Commits](https://www.conventionalcommits.org/):

```
feat(provider): add Sliver provider
fix(template): correct Mythic port binding
docs: add listener command examples
chore: bump Go 1.26
```

- **Micro-commits:** one logical change per commit. No mixed-purpose commits.
- Subject ≤ 72 chars, imperative mood, no trailing period.
- Body explains *why* when the subject isn't enough.
- Do not push without explicit operator approval.

## Branches and PRs

1. Create a feature branch from `main` (`git checkout -b feat/<name>`).
2. Make micro-commits.
3. Verify: `go build ./... && go vet ./... && go test ./...`.
4. Review the diff before committing/PRing.
5. Update user-facing docs when behavior changes: [docs/USAGE.md](docs/USAGE.md), [docs/CONFIGURATION.md](docs/CONFIGURATION.md), [ARCHITECTURE.md](ARCHITECTURE.md), relevant ADRs, [ROADMAP.md](ROADMAP.md), the demo tape when visible CLI output changes, and the [security documentation](docs/security/threat-model.md) when a trust boundary or invariant changes.
6. Open a PR against `main` with a summary of what changed and verification evidence.

### Dispatched workers (treehouse worktrees)

If you were dispatched into a **treehouse worktree** rather than a normal
clone, the worktree arrives at **detached HEAD** — `git rev-parse
--abbrev-ref HEAD` prints `HEAD`, not a branch name. Create your branch before
the first edit or commit:

```bash
git switch -c <bead-id>          # e.g. git switch -c c4-0mn
git rev-parse --abbrev-ref HEAD  # must print <bead-id>
```

A commit made on a detached HEAD is referenced by no branch: it is not
reachable by name, it is prunable, and `treehouse destroy --include-unlanded`
discards it. Commit **inside the worktree**, never against the shared
checkout, and confirm reachability before reporting done:

```bash
git -C ~/Projects/c4 rev-parse <bead-id>   # must print your commit sha
```

Full runbook: [WORKTREES.md](WORKTREES.md).

## Guardrails

- **Do not destroy** live C2 instances without explicit operator confirmation.
- **Do not modify** `resources/compose/` templates without updating provider tests.
- **Do not commit** secrets, API tokens, or live C2 configuration.
- **Do not commit** default passwords — the Compose template requires explicit password environment variables and has no usable credential defaults.
- **Do not use mutable GitHub Action or reusable-workflow references** — pin workflow `uses:` references to full commit SHAs.
- **Documentation-only changes** stay documentation-only.

## Reporting issues

- Bugs: include the command run, environment, and the exact output.
- Security findings: do **not** file a public issue — follow [SECURITY.md](SECURITY.md).
