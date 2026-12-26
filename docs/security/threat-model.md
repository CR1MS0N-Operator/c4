# C4 threat model

[Security policy](../../SECURITY.md) · [Operator security guide](operator-guide.md) · [Deterministic scanning](secscan.md)

This threat model covers the C4 CLI, its configuration and state files, its Mythic GraphQL client, its Docker Compose and local process lifecycle control, and its GitHub Actions supply chain. It is a maintenance document: update it when a trust boundary, network exposure, credential flow, or lifecycle control changes.

## User-confirmed scope decisions

- C4 is intended for external, multi-user adoption, not only for the original operator's private host. Findings must therefore be rated for downstream adopters, not dismissed as "single-operator only." (User-confirmed.)
- There are no accepted security risks at this time. A finding must be fixed, re-rated with evidence, or suppressed as a false positive with a reason; it is not accepted by omission. (User-confirmed.)

## System overview

C4 is a local control-plane CLI, not a network service. It does not listen for remote clients and has no c4-specific login or session model. The operating-system account running `c4` is the operator boundary.

| Component | Code | Security role |
| --- | --- | --- |
| CLI command surface | `cmd/` | Parses operator input, confirms destructive actions, and renders provider-controlled data. |
| Configuration and state | `pkg/config`, `~/.c4/` | Stores the Hasura admin secret, provider YAML, pid/token files, and logs with private file permissions. |
| Mythic API client | `pkg/graphql`, `pkg/mythic` | Sends the Hasura admin secret to the configured GraphQL endpoint and protects it in transit. |
| Compose lifecycle control | `pkg/docker`, `pkg/mythic`, `pkg/adaptix` | Runs the Docker Compose CLI against operator-configured checkouts and tears down only verified project resources. |
| Local process supervision | `pkg/execprovider`, `pkg/sliver` | Starts configured commands detached and terminates only process groups proven to belong to the c4 deployment. |
| CI supply chain | `.github/workflows/` | Builds, tests, scans, and gates changes using pinned third-party actions and reusable workflows. |

## Assets

| Asset | Why it matters |
| --- | --- |
| Mythic Hasura admin secret | Grants administrative control over Mythic data and operations. |
| Mythic callback, listener, payload, and operation metadata | Can reveal target infrastructure, operator activity, and adversary-emulation operations. |
| C2 infrastructure availability | Incorrect lifecycle actions can interrupt an operation or destroy evidence and operator data. |
| Host files under Mythic, Adaptix, Sliver, and exec-provider data locations | Destructive path handling can delete unrelated operator or adopter data. |
| Docker daemon access | Docker control is equivalent to broad host control on many installations. |
| Local process identity | Signalling the wrong process group can kill unrelated workloads. |
| Operator terminal and clipboard | Provider-controlled strings can otherwise inject terminal control sequences. |
| GitHub token, workflow integrity, and repository contents | A mutable or over-privileged workflow can become a supply-chain path into every adopter. |

## Attacker profiles

- **Network-path attacker:** can observe or modify traffic to a non-loopback Mythic endpoint when transport verification fails.
- **Malicious or compromised C2 service:** controls data returned by Mythic or another managed framework and may attempt terminal injection or misleading operator output.
- **Local unprivileged attacker:** cannot read the operator's files but may attempt to pre-create paths, reuse process group ids, or exploit world-readable/writable state.
- **Malicious external contributor or compromised dependency/action:** attempts to move code or secrets through pull requests, mutable actions, dependency updates, or workflow injection.
- **Operator error or unsafe configuration:** not an adversary, but a major source of risk in a tool whose purpose is lifecycle control and teardown.

A person already controlling the operator's OS account, Docker daemon, or C2 framework checkout is inside the trust boundary and is not a meaningful c4 attacker profile.

## Attack surface and trust boundaries

| Entry point | Who can reach it | Authentication or authority | Boundary concern |
| --- | --- | --- | --- |
| CLI arguments, flags, and confirmations | The local operator account | OS account control | Input must not become unquoted shell, GraphQL, or path syntax. |
| `c4.toml` | The operator account; mode `0600` when written by c4 | Local file permissions | Holds the Hasura secret and selects endpoints, paths, and lifecycle targets. |
| Exec-provider YAML | The operator account; normally under mode `0700` provider directories | Trusted local configuration | Commands are code-equivalent input and intentionally run through a shell. |
| Mythic GraphQL endpoint | Network path selected in configuration | `x-hasura-admin-secret` plus TLS verification when enabled | Secret confidentiality, redirect behavior, GraphQL injection, and cleartext transport. |
| Docker socket or Docker host endpoint | Selected in configuration | Docker daemon's own access control | Compose project selection, volume deletion, image/build behavior, and host-mounted data. |
| Mythic, Adaptix, and Sliver project checkouts | Local filesystem users with write access | Operator-controlled installation | C4 validates security-critical parts but does not own framework internals. |
| Provider-reported output | Mythic and framework-controlled data | None; untrusted display input | Terminal escape/control-character injection. |
| GitHub pull requests and workflow runs | Contributors, maintainers, and action/dependency maintainers | GitHub permissions and branch protection | Mutable action references, excessive token permissions, and script injection. |

## Security invariants

These are the rules future changes must preserve. They are written against the implementation that exists today; a gap is stated rather than hidden.

### Authentication, authorization, and tenancy

- C4 must not expose an unauthenticated local or remote control API. Today there is no c4 daemon; the OS account is the authorization boundary. If a daemon, web UI, or remote API is added, it needs explicit authentication, authorization, and tenant isolation before release.
- The Hasura admin secret is an operator secret, not a general-purpose API token for untrusted jobs. It must stay out of command output, logs, shell history, the repository, and unrelated process environments.
- `c4 config view` must not print secret values, and `c4 config set` must keep secret values out of command-line arguments.

### Secret transport and cryptographic verification (CWE-319, CWE-295)

- Mythic requests verify TLS by default with at least TLS 1.2. `ca_file` and `cert_fingerprint` are the supported ways to trust Mythic's self-signed certificate; `insecure_skip_verify` is an explicit operator escape hatch, never a silent default.
- At most one TLS trust override may be configured. Certificate pinning uses the leaf certificate's SHA-256 fingerprint and constant-time comparison.
- The GraphQL client must not forward the Hasura secret across origins: cross-origin redirects are refused.
- There must be no silent fallback from HTTPS to HTTP or from a verified endpoint to an unverified endpoint. `server_port_fallback` preserves the configured scheme and TLS policy.
- Cleartext or unverified connections must produce an operator-visible warning; remote production use should use verified TLS as described in the [operator guide](operator-guide.md).

### GraphQL and query injection (CWE-89)

- Untrusted names, descriptions, and other strings must be sent to Hasura as GraphQL variables, not interpolated into query or mutation text.
- Numeric identifiers may be formatted only after parsing or otherwise constraining them to integers, as in the listener start/stop paths.
- The safe pattern is the variable-based lookup and insertion in `pkg/mythic/provider.go`; the unsafe anti-pattern is formatting a listener name or operator-controlled string into a GraphQL document.

### Command injection and unsafe execution (CWE-78)

- Docker, Docker Compose, detection tools, and other fixed executables are invoked with argument vectors, not shell strings.
- Exec-provider `start`, `stop`, and health commands are intentionally shell commands because that is the provider contract. Their YAML files are trusted local configuration and must remain operator-controlled; they must never be populated from remote or contributor-controlled data without review.
- Native providers must not copy the exec-provider shell pattern when an argument vector is possible. When Sliver builds its daemon command, configuration values must remain shell-quoted as in `pkg/sliver/provider.go`. Provider YAML generated by detection must validate the instance name and use real YAML/shell encoding rather than raw interpolation.
- Command output and errors must not leak secrets merely because a command failed.

### Local process identity and teardown (CWE-367)

- Process teardown must use the deploy-time process group plus the random `C4_DEPLOY_TOKEN` verified through the live process environment. A pid or process group id alone is never proof of ownership because ids can be recycled.
- Concurrent deploy/destroy operations for one exec provider must serialize through the lifecycle lock where the platform supports interprocess locking; c4 must not overwrite the only teardown record or claim teardown succeeded when signalling fails.
- A group whose token cannot be verified is left running and reported; c4 must fail closed rather than kill an unrelated job.
- Non-Linux platforms that cannot inspect `/proc` must fail closed for token verification and rely on explicit provider stop commands.

### Filesystem permissions, paths, and traversal (CWE-22, CWE-59, CWE-732)

- Files containing secrets or process identity state are written mode `0600`; c4-created configuration directories are mode `0700`. Log and pid files follow the same private default. Existing default configuration, provider-YAML, Sliver, and log paths are tightened to private permissions or rejected before use; a shared symlinked directory is not chmodded as if it were c4-owned.
- Recursive deletion paths must be instance-specific absolute paths, resolved through the filesystem where needed. Broad operating-system, container-runtime, credential, configuration, personal-data, home, root, and shared temporary directories are refused.
- Native lifecycle instance names used in CLI `--name` handling and Sliver roots are constrained to a portable alphanumeric/`.`,`_`,`-` form that starts with a letter or digit; traversal spellings, control characters, Windows device names, and trailing-dot collisions are rejected. Exec-provider state names have a separate hierarchical relative-path rule that rejects absolute paths, empty segments, dot segments, control characters, and overlong names; detection-generated scaffold names use the stricter portable form. Named Sliver roots must remain disjoint from the default root after symlink-aware resolution.
- Mythic data deletion must check overlapping Docker mounts before prompting and again immediately before deletion. Sliver root deletion must check whether a live process still advertises that root.
- Symlinks in configuration paths are handled deliberately: writes follow to a regular target or refuse non-regular files rather than silently replacing a link with a secret-bearing file.

### Destructive lifecycle actions

- Docker teardown must first establish that the named Compose project actually owns containers or volumes. `docker compose` exiting zero is not evidence that anything existed.
- Host data deletion is a separate confirmation even when `--force` skips the container teardown prompt. Bare EOF and any answer other than `y`/`yes` keep the data.
- External Docker volumes are preserved. A Compose project label is namespace evidence, not sufficient proof that c4 owns a leftover volume or host directory. Externality must come from the effective Compose model; unreadable, partial, or unsupported model data fails closed rather than authorizing deletion.
- Adaptix teardown may remove only resources in the selected build/runtime profiles and must report unproven leftovers instead of guessing.

### Terminal and output injection (CWE-150)

- Listener, callback, payload, status, and other provider-controlled fields must pass through terminal sanitization and length bounds before display. Final errors are sanitized and bounded as well.
- Sanitization removes control characters rather than attempting to parse or selectively allow terminal escape sequences.
- JSON output must remain machine-readable and must not be mixed with warnings or provider-controlled terminal control data.

### Network exposure (CWE-668)

- Defaults must prefer loopback listeners, as the generated Sliver configuration does. Remote exposure is an explicit operator decision requiring framework authentication, TLS where the framework supports it, and network restrictions outside c4.
- C4 must validate insecure framework defaults when it can. Adaptix deploy/start refuses the exact upstream sample credentials and missing teamserver credentials because upstream commonly uses host networking.
- C4 cannot make Mythic, Adaptix, Sliver, Havoc, or a custom framework safe after starting it. Their exposed ports and protocol security remain operator responsibilities and are outside c4's enforcement boundary.

### Supply chain and CI (CWE-494)

- Third-party GitHub Actions and reusable workflows must be pinned to full commit SHAs. Mutable branches and tags are findings, even when the referenced repository is estate-owned.
- Workflow tokens must declare the least permissions needed, normally `contents: read`. `pull_request_target` must not run contributor-controlled code with a privileged token.
- Security scanning is deterministic and enforced in CI through `secscan`; see [secscan.md](secscan.md). A scan bypass, rule disablement, or baseline entry requires the same review as a code change.
- Go dependencies are tracked in `go.mod`/`go.sum`, covered by Dependabot and govulncheck. Tool installation in CI must be version-pinned rather than `@latest`.

### Deserialization and data parsing

- TOML, YAML, JSON, and Docker/GraphQL responses are parsed into data structures with standard data parsers. GraphQL responses are size-bounded, and server-controlled error text is sanitized and bounded before entering operator-facing errors. C4 must not add dynamic evaluation of provider-controlled data.
- Parsing failures must fail closed when they protect a security invariant; examples are effective Compose model resolution and malformed process identity files.

## Current boundaries and hardening gaps

These are explicit boundaries or improvement areas, not accepted risks:

- The Hasura secret can be supplied via `C4_MYTHIC_HASURA_SECRET_FILE` (preferred: owner-only regular file, e.g. tmpfs or secret-manager mount), `C4_MYTHIC_HASURA_SECRET` (environment override), or `c4.toml` (`0600`). File permissions and host hardening remain critical, and invalid secret files fail closed.
- Exec-provider commands are code-equivalent trusted configuration and are not sandboxed. This is a trust boundary adopters must understand, not input c4 can safely validate.
- `insecure_skip_verify` exists for exceptional local testing because Mythic commonly uses self-signed certificates. It must remain explicit, visible, and mutually exclusive with stronger trust mechanisms.
- AdaptixC2 upstream uses host networking and fixed container names. C4 validates credentials and lifecycle ownership but does not isolate the teamserver network.
- C4 does not manage framework operator accounts, implant generation, or framework-internal authorization. Those controls belong to Mythic, Adaptix, Sliver, Havoc, or the custom framework.
- Docker daemon security, host firewalling, framework patch levels, and authorization to operate against target infrastructure are outside c4's control.

## Out of scope

- Security of Mythic, AdaptixC2, Sliver, Havoc, Docker, or a custom C2 framework after c4 starts it.
- Implants, payloads, operators, listeners, and target systems controlled by those frameworks, except for the metadata c4 displays.
- Whether an operator is legally or organizationally authorized to run adversary-emulation infrastructure.
- An attacker who already controls the operator account, the Docker daemon, or the checked-out framework installation.
