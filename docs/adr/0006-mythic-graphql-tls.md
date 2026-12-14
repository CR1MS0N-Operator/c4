# ADR 0006: Treat Mythic GraphQL TLS as an operator trust decision

- Status: Accepted
- Date: 2026-12-13 (documented retroactively from current implementation)

## Context

Mythic API requests carry the Hasura admin secret. A default self-signed deployment certificate is unlikely to validate through the system trust store, but disabling verification broadly would expose the secret to interception. Blindly following redirects could also forward the admin secret to a different origin.

The client needs a safe default while still allowing real Mythic deployments that use private or self-signed PKI.

## Decision

Verify TLS by default and require the operator to choose exactly one explicit trust override when system trust is insufficient:

- `cert_fingerprint` pins the server leaf certificate by SHA-256;
- `ca_file` supplies a PEM trust bundle;
- `insecure_skip_verify` disables verification as an explicit risk acceptance.

TLS uses at least TLS 1.2. Cross-origin redirects are refused so `x-hasura-admin-secret` is not forwarded to another origin. Responses are size-bounded, and server-controlled error text is truncated and sanitized before display. The admin secret is read only from `c4.toml`; no environment-variable override is wired in.

## Consequences

Positive:

- A default install does not silently send the admin secret without certificate verification.
- Self-signed Mythic deployments remain usable without disabling all TLS checks.
- Redirect handling does not leak credentials across origins.

Costs:

- First connection to a self-signed deployment requires explicit fingerprint or CA configuration.
- `insecure_skip_verify` remains dangerous and must stay visibly documented as a risk acceptance.
- Mutually exclusive options require validation and clear errors.

## Evidence

- TLS option construction, fingerprint verification, redirect refusal, response bounds, sanitization, and error classification are in [`pkg/graphql/client.go`](../../pkg/graphql/client.go).
- TLS configuration fields are in [`pkg/config/config.go`](../../pkg/config/config.go).
- TLS verification, rejected option combinations, and redirect behavior are tested in `pkg/graphql/client_test.go`.
- Secret handling and private config permissions are tested in `pkg/config/config_test.go`.
