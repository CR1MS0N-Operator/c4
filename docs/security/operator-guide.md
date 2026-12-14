# Operating C4 securely

[Security policy](../../SECURITY.md) · [Threat model](threat-model.md) · [Deterministic scanning](secscan.md)

C4 controls adversary-emulation infrastructure and powerful local resources. This guide is the minimum operating posture for external adopters. It does not make the underlying C2 frameworks safe; their own network exposure, authentication, patching, and authorization controls still apply.

## 1. Treat the operator host as part of the control plane

- Run C4 from a dedicated operator account on a hardened host. Anyone controlling that account can read `c4.toml`, use the Docker daemon, and control the configured C2 infrastructure.
- Docker access is commonly equivalent to root on the host. Do not expose the Docker socket to untrusted users, containers, or networks.
- Prefer the local Unix socket. If a remote Docker endpoint is unavoidable, use Docker's authenticated TLS configuration or SSH transport; do not use an unauthenticated cleartext TCP socket.
- Keep framework checkouts and data directories owned by the operator account and not writable by unrelated local users.
- Keep the host firewall restrictive. C4 can start services, but it does not firewall them.

## 2. Protect `c4.toml` and provider configuration

`c4.toml` contains the Mythic Hasura admin secret. C4 writes it with mode `0600`, creates configuration directories with mode `0700`, and tightens the default config file and provider directory before use. A symlinked private directory is not chmodded as if C4 owned it; if its target is shared or too open, replace it or tighten it deliberately. Preserve those permissions.

```bash
ls -l ~/.c4/c4.toml
stat -c '%a %U:%G %n' ~/.c4 ~/.c4/providers ~/.c4/c4.toml
```

- Never commit `c4.toml`, provider YAML with real commands or credentials, logs, pid files, or live framework configuration.
- Set secrets with stdin or the hidden prompt, never as command-line arguments:

```bash
c4 config set mythic.hasura_secret
printf '%s' "$SECRET" | c4 config set mythic.hasura_secret -
```

- Do not echo secret-bearing files in shell sessions, editor terminals shared with untrusted users, screen recordings, or CI logs.
- Rotate the Hasura secret if it appears in shell history, logs, a ticket, a screenshot, or an unintended clone.
- C4 currently has no environment-variable or external secret-manager override for the Hasura secret. Protect the file and the operator account accordingly.

## 3. Use verified TLS for Mythic

Use TLS for every non-loopback Mythic endpoint. Mythic commonly uses a self-signed certificate, so choose exactly one strong trust mechanism in `[mythic]`:

- `cert_fingerprint`: pin the server certificate's SHA-256 fingerprint after reading it from the certificate file on the Mythic host.
- `ca_file`: trust the PEM bundle that issued or is the server certificate.

Do not use `insecure_skip_verify = true` for shared, production, or internet-reachable infrastructure. It disables the check that prevents a network-path attacker from reading or modifying the admin-secret-bearing traffic. If it is ever used temporarily in an isolated lab, remove it and rotate the secret before reuse elsewhere.

Keep `ssl = false` only for loopback or an endpoint otherwise protected by a secure network tunnel. C4 warns when a non-loopback endpoint is cleartext; treat that warning as a misconfiguration, not informational noise.

## 4. Bound network exposure deliberately

- Keep Sliver's generated default `host = "127.0.0.1"` unless remote operators genuinely need access. For remote access, use Sliver's supported mTLS/WireGuard/Tailscale modes plus host/network firewall rules.
- AdaptixC2 commonly uses host networking and fixed container names. Replace upstream sample credentials before deployment; C4 refuses the exact sample passwords it knows, but that check is not a password-quality policy. Use unique, high-entropy credentials and restrict the interface with firewall rules.
- Mythic listeners and containers are framework-managed. Restrict exposed ports at the host or network layer and use the framework's own authentication and TLS guidance.
- Do not place a health-check URL containing credentials in exec-provider YAML.

## 5. Treat exec-provider YAML as executable code

Exec-provider commands intentionally run through a shell. They are trusted local configuration, not data to copy from an untrusted source.

- Keep `~/.c4/providers/` private and operator-writable only.
- Review every `start`, `stop`, and `health.cmd` line as if it were a shell script you were about to run.
- Prefer simple scripts with fixed paths over complex inline shell. Quote every variable expansion in those scripts.
- Do not interpolate target-, callback-, or framework-controlled values into provider commands.
- Use a working `stop` command, especially outside Linux where process-token verification is unavailable.

## 6. Use destructive commands deliberately

- Prefer running `status` before `stop` or `destroy`, and confirm the instance name with `--name` when more than one project exists.
- `--force` skips only the initial container/daemon teardown confirmation. Host data deletion still requires a separate `y` or `yes`; bare EOF keeps the data.
- Never answer the host-data deletion prompt until the displayed path is the instance-specific directory you intend to remove.
- Mythic deletion is blocked when Docker still reports an overlapping mount. Sliver deletion is blocked when a live process still advertises the instance root. Investigate the blocker instead of manually deleting around it.
- Do not bypass c4's broad-root, overlapping-root, or volume-ownership refusals by deleting the same paths manually unless you have independently verified ownership.

## 7. Keep the repository supply chain intact

- Do not change pinned workflow references to branches or tags. Update pins deliberately to reviewed commits.
- Keep workflow permissions at the minimum needed. Do not add `pull_request_target`, broad write permissions, or secrets to jobs that execute pull-request code.
- Run the deterministic scan before pushing when changing workflows, lifecycle code, secret handling, path handling, or command execution. See [secscan.md](secscan.md).
- Keep Go dependencies and `govulncheck` versions pinned and updated through reviewed dependency PRs.

## 8. If something is exposed

1. Stop the affected instance or disconnect the exposed endpoint.
2. Rotate the Hasura secret, framework operator passwords, and any credential that appeared in logs, history, tickets, screenshots, or a public commit.
3. Review Docker containers, volumes, framework operator accounts, listeners, and host processes for unauthorized changes.
4. Preserve relevant logs before tearing down infrastructure.
5. Report vulnerabilities in C4 privately through [SECURITY.md](../../SECURITY.md); do not open a public issue with exploit details.
