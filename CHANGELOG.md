# Changelog

All notable changes to C4. Format follows [Keep a Changelog](https://keepachangelog.com/); versioning is semantic. Commit hashes reference `main`.

## [Unreleased]

## [0.2.0] — 2026-12-26

### Added
- Versioned stdout JSON output contract (`-o/--output text|json`, `schema_version: "v1"`, `pkg/output`, `docs/JSON-CONTRACT.md`, ADR-0008) across `status`, `detect`, `listener`, `callback`, `payload`, `deploy`, `start`, `stop`, and `destroy`
- Secret override precedence (`C4_MYTHIC_HASURA_SECRET_FILE` > `C4_MYTHIC_HASURA_SECRET` > `c4.toml` `0600`, ADR-0009) with fail-closed permission and size validation
- Domain glossary (`CONTEXT.md`) and black-box E2E binary lifecycle test suite (`tests/e2e/e2e_test.go`)
- Build-time version injection (`-ldflags` + `debug.ReadBuildInfo` fallback) and SHA-pinned `.github/workflows/release.yml`
- Native AdaptixC2 Compose lifecycle provider (`pkg/adaptix`) and Sliver daemon lifecycle provider (`pkg/sliver`)
- Operator documentation wiki (`docs/README.md`, `docs/QUICKSTART.md`, `docs/CONFIGURATION.md`, `docs/TROUBLESHOOTING.md`, `ROADMAP.md`, `docs/adr/0001..0009`, and terminal demo)
- Native AdaptixC2 lifecycle integration: upstream build/runtime Compose orchestration, effective-profile validation, status, and guarded teardown
- Native Sliver daemon lifecycle integration: configured `sliver-server daemon` startup, tracked process state, named instance isolation, status, and guarded root teardown
- Documentation wiki in `docs/` with quickstart, complete usage guide, configuration reference, troubleshooting, architecture decision records, and a reproducible terminal demo
- Scoped ROADMAP.md grounded in current repository gaps
- CONTRIBUTING.md, CHANGELOG.md, and root SECURITY.md for cross-repo consistency
- ARCHITECTURE.md — package layout, provider boundary, runtime flow diagram, and trust boundaries; linked from README
- WORKTREES.md — dispatch isolation runbook for treehouse worktrees (branch-before-commit, commit-in-worktree, reachability check)
- `treehouse.toml` — explicit worktree pool config (`max_trees`, `base_branch = "main"`) with a per-operator default root
- Weekly Dependabot coverage for Go modules and GitHub Actions, plus gofmt, race-test, and govulncheck CI gates
- Security threat model, operator security guide, deterministic secscan policy, workflow, and repository configuration
- Mythic teardown: `c4 destroy mythic` removes the Compose project and non-external volumes, including retired project-labeled volumes, then offers a guarded data-directory purge
- Exec-provider lifecycle state: detached process groups, per-provider logs, and Linux token-verified process-group teardown

### Changed
- Mythic `deploy`, `start`, `stop`, and `destroy` now share `--name` handling for the Compose project
- `c4 stop mythic` now uses `docker compose stop`, keeping containers, volumes, and data; `destroy` is the full teardown path
- Exec-provider `deploy` now detaches the start command instead of running it in the foreground, and `destroy` combines the configured stop command with verified process-group cleanup
- Config loading expands leading `~` path values, and the generated Docker socket default is the valid `unix:///var/run/docker.sock`
- README and operator documentation reorganized around the current Mythic, AdaptixC2, Sliver, detection, and exec-provider scope
- Documentation synchronized with current CLI behavior: corrected build commands, configuration-key behavior, non-Mythic C2 support, exec-provider schema, lifecycle semantics, branch-protection check names, the architecture diagram, and the duplicate security policy copy
- `golang.org/x` dependencies were bumped, and the `actions/checkout` and `actions/setup-go` workflow references are pinned to commit SHAs

### Removed
- The unused `pkg/template` rendering helper; `resources/compose/mythic.tmpl.yml` remains a template asset outside the current CLI deploy path

### Security
- Existing `~/.c4`, `c4.toml`, provider-YAML directories, Sliver roots, and exec-provider logs are tightened to private permissions before use; when no home directory can be resolved, default paths now fail closed instead of landing in the process working directory
- Concurrent exec-provider deploy/destroy operations serialize through a lifecycle lock; process-group signaling failures are reported rather than silently treated as successful teardown, and permission-denied probes fail closed
- Mythic and Sliver data purges refuse broad operating-system, container-runtime, credential, configuration, and personal-data roots; Docker mount audit decodes `docker inspect` JSON and detects ancestor/descendant overlaps in either direction, while live Sliver roots resolve relative process working directories and fail closed when empty or unresolvable
- Retired Compose volume cleanup now fails closed when externality cannot be fully resolved, including unreadable files, `include` directives, malformed interpolation, missing required variables, or unsupported `.env` syntax
- Instance identifiers reject path traversal spellings, control characters, Windows device names, and trailing-dot collisions before use in state files, shell commands, or Sliver roots
- `c4 detect --apply` validates generated provider names and renders YAML and shell quoting with real encoders instead of interpolating unescaped detection results
- Provider-controlled terminal output and final errors are bounded and stripped of terminal control characters; GraphQL responses are size-bounded and server-controlled error text is sanitized
- The Go toolchain is raised to 1.26.12 for stdlib vulnerability fixes, `govulncheck` is pinned, workflow token permissions are read-only, and the shared commitlint workflow is pinned by commit SHA
- Mythic connections now verify the server's TLS certificate instead of accepting any certificate. Mythic ships a self-signed certificate, so set `cert_fingerprint` or `ca_file` under `[mythic]` (or `insecure_skip_verify = true` to opt out) — see [Mythic TLS](docs/USAGE.md#mythic-tls)
- Removed the silent plain-HTTP retry on `server_port`. The retry is now opt-in (`server_port_fallback = true`), uses the same scheme and TLS settings as `api_port`, and prints a warning
- The GraphQL client no longer follows redirects to another origin, so `x-hasura-admin-secret` is never forwarded
- `c4 listener start` sends the listener name to Hasura as a GraphQL variable instead of formatting it into the query and mutation text, so a crafted name can no longer inject admin mutations
- Listener, callback, payload, and status tables strip terminal control characters from provider-reported strings before printing them
- `c4.toml` is always written with mode `0600` (`c4 config set` and the former `config.Save` used `0644`), an existing file is tightened on rewrite, and C4 creates `~/.c4` and `~/.c4/providers` with mode `0700`
- Config writes use a temporary file and rename where possible, follow symlinks to their target, refuse non-regular files, and use a guarded in-place fallback when the target requires it
- `c4 config set` no longer takes a value on the command line for keys containing `secret`: omit the value to be prompted without echo on Linux, or pass `-` to read it from stdin. The value is not printed back, and terminal echo is restored if the prompt is interrupted
- Exec-provider process groups are signalled only after a random per-deploy token is verified through `/proc`, preventing a recycled process group id from being killed
- Mythic data deletion is separately confirmed even with `--force` and is blocked when any running or stopped container still mounts the configured data directory
- The Mythic Compose template requires explicit `MYTHIC_ADMIN_PASSWORD`, `MYTHIC_POSTGRES_PASSWORD`, and `MYTHIC_RABBITMQ_PASSWORD` values; its PostgreSQL and RabbitMQ image references are pinned by digest
- Deterministic secscan scanning is enforced in CI with a fail-on-low policy and no accepted-risk baseline; local scan reports are documented as private operator artifacts

### Fixed
- Exec-provider connection validation no longer rejects valid quoted, redirected, or environment-assigned shell commands; malformed shell syntax is rejected before use
- `c4 config set` keeps the other keys in `c4.toml` instead of rewriting the file with only the key being set
- One malformed exec-provider YAML no longer hides every other valid provider from `c4 status`; deploy/destroy still fail closed when the requested provider cannot be identified
- `c4 detect` now returns an empty result set instead of nil — `c4 detect --json` emits `[]` rather than `null` when nothing is found
- Docker endpoint normalization handles Unix socket paths and TCP hostnames, Compose file discovery includes the standard file names and override files, and `stop`/`destroy` fail when the requested Compose project does not exist
- Corrected stale documentation that described template-rendered Compose deployment, missing Mythic teardown, foreground-only exec providers, nonexistent build/package paths, unavailable CI checks, missing AdaptixC2/Sliver support, and the archived research repository as a current ecosystem link

## 2026-08-11 → 2026-08-22 — Documentation

- README overhaul with architecture and ecosystem links
- MIT LICENSE and security policy added (`c88032e`)
- `.gitignore` updated for build artifacts and `graphify-out/`
- Final pre-wipe documentation sync (S216)

## [0.1.0] — 2026-07-26

Initial 0.1.0 version line. C2 Control Center for the CR1MS0N platform — manage a Mythic instance and generic exec providers from one CLI.

### Added
- Listener management — List, Start, Stop via Mythic API (`9584666`)
- Callback and payload listing via Mythic API (`87eeb6e`)
- Exec provider for custom C2s + `c4 detect` host auto-detection (`9af4aea`, `3517734`)
- Docker Compose CLI orchestration against the existing Mythic Compose project; `resources/compose/mythic.tmpl.yml` was added as a template asset but not wired into the deploy path
- TOML configuration with safe defaults at `~/.c4/c4.toml` (`c4 init`)
- JSON log output and verbose/debug logging for automation and CI
- README with install and usage (`e0179e1`)

### Changed
- Migrated module path to `github.com/CR1MS0N-Operator/c4` (`e6d5b8d`)
- Bumped version from dev to v0.1.0 (`6f932f3`)

### Fixed
- Removed tracked `c4` binary, added to `.gitignore` (`e431f20`)

---

*Individual commits are atomic by design — use `git log --format='%h %ad %s' --date=short` for the full breakdown.*
