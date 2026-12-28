# Read-Only Status API Spike: AdaptixC2 and Sliver

Status: Spike (design and feasibility assessment; no live provider API calls implemented yet).

## Goal and Constraints

Evaluate read-only status, listener, callback, and payload inventory surfaces for C4's two lifecycle-only native providers ([`pkg/adaptix/provider.go`](../pkg/adaptix/provider.go) and [`pkg/sliver/provider.go`](../pkg/sliver/provider.go)) while preserving three repository invariants:

1. **Go standard library only** for new Go code in C4 (`AGENTS.md`).
2. **Fail-closed secret handling** matching [ADR 0009](adr/0009-secret-file-and-env-override-precedence.md): `0600` file checks, `*_FILE` > env > `c4.toml` precedence, and zero secrets serialized into `-o json` or logs.
3. **Explicit TLS trust** matching [ADR 0006](adr/0006-mythic-graphql-tls.md): no silent `InsecureSkipVerify`.

## Current Environment Observation

Verified read-only on the local workstation before implementation:

- No AdaptixC2 checkout was present at `~/Projects/AdaptixC2`, and no Adaptix containers were running.
- `sliver-server` was not on `PATH`, and no Sliver daemon was running.
- `c4 detect -o json` showed a false positive for `sliver` when a shell command containing the string `sliver-server` appeared in `ps aux` (`pkg/detect/detect.go:checkProcesses`). That pre-existing behavior is out of scope for this spike and should be fixed separately by inspecting `/proc/<pid>/comm` or executable basename instead of substring-matching full command lines.

Because neither server was available locally, all upstream API details below are sourced from public documentation and must be verified against live pinned server versions before enabling API reads in `c4`.

## AdaptixC2 (Read-Only REST API Assessment)

### Current C4 Surface
`pkg/adaptix/provider.go` manages AdaptixC2 through Docker Compose profiles (`build-server-ext` and `runtime`) and reads `Teamserver.{interface,port}` from the mounted `/app/profile.yaml`. `Listeners`, `Callbacks`, and `Payloads` currently return `not supported for Adaptix yet`.

### Upstream API Surface (Docs-Verified)
- **Transport:** HTTPS + JSON REST API served by the Go `gin-gonic` teamserver under `https://{host}:{port}{endpoint}` (typical default port `4321`; custom base path configured in `profile.yaml`).
- **Authentication:**
  - `POST {endpoint}/login` with `{username, password, version}` returns `{access_token, refresh_token, version}`.
  - `POST {endpoint}/refresh` with `Authorization: Bearer <refresh_token>` rotates the access token.
  - `POST {endpoint}/otp/generate` issues short-lived single-use OTP tokens for WebSocket upgrades (`?otp=...`) and file transfers.
  - Protected REST endpoints use `Authorization: Bearer <access_token>`.
- **Read-only inventory status:** Exact listener/agent list route paths and response JSON schemas vary by AdaptixC2 version and were **not** verified against a live server checkout during this spike. Verify route paths directly against the pinned AdaptixC2 checkout's router definitions before implementing HTTP calls.

### Implementation Fit for C4
- **Stdlib compatibility:** High. HTTPS + JSON fits `net/http`, `crypto/tls`, and `encoding/json` with zero new Go dependencies.
- **Proposed config and secret boundary (when implemented):**
  - Read endpoint/CA path from `[adaptix]` in `c4.toml` (or derive host/port from mounted `profile.yaml` when unset).
  - Read credentials only via `C4_ADAPTIX_PASSWORD_FILE` / `C4_ADAPTIX_TOKEN_FILE` (`0600` checked) > env vars > `c4.toml`, never storing JWTs in `c4.toml` or emitting them in `-o json`.
  - Reuse a TLS `ca_cert` setting matching Mythic's explicit trust model; fail closed on self-signed certificates without an operator-configured CA or explicit opt-in.
- **Capabilities upgrade path:** Once verified against a pinned live checkout, `statusToOutput` can advertise `"listeners"` and `"callbacks"` alongside `"lifecycle"` and `"status"` when credentials are configured, while falling back cleanly to Docker Compose status when absent.

## Sliver (Read-Only gRPC API Assessment)

### Current C4 Surface
`pkg/sliver/provider.go` supervises a local `sliver-server daemon` under an isolated `SLIVER_ROOT_DIR`, validates instance names and process-group tokens, and TCP-probes the multiplayer listener when direct listener mode is enabled. `Listeners`, `Callbacks`, and `Payloads` currently return `not supported for Sliver`.

### Upstream API Surface (Docs-Verified)
- **Transport:** gRPC over mutual TLS (mTLS), default multiplayer port `31337`.
- **Authentication:** Operator config file (JSON `.cfg`) containing server host/port, `ca_certificate`, `certificate`, and `private_key` (PEM).
- **Read-only RPCs (`sliver/protobuf/rpcpb/services.proto`):**
  - `GetSessions(commonpb.Empty) -> clientpb.Sessions` (interactive synchronous sessions: ID, transport, remote address, host, user, OS/arch).
  - `GetBeacons(commonpb.Empty) -> clientpb.Beacons` (asynchronous check-in beacons: ID, last check-in, interval, jitter).
  - `GetJobs(commonpb.Empty) -> clientpb.Jobs` (active server jobs/listeners, since Sliver tracks running listeners as jobs rather than exposing a uniform standalone `GetListeners` call across all versions).

### Implementation Fit for C4
- **Stdlib compatibility:** Low for native gRPC. Go's standard library does not include a gRPC client or protobuf wire encoder/decoder; pulling in `google.golang.org/grpc` and `google.golang.org/protobuf` would violate `AGENTS.md`'s standard-library-only rule unless approved in a dedicated ADR.
- **Two viable paths to evaluate in a follow-up ADR:**
  1. **Zero-dep path (preferred under current policy):** Keep Sliver lifecycle-only in Go, or invoke an operator-configured `sliver-client` binary / local JSON-emitting adapter using explicit `0600` operator config path validation.
  2. **Native gRPC path (requires policy exception ADR):** Introduce a narrow gRPC/protobuf read-only client scoped strictly to `GetJobs`, `GetSessions`, and `GetBeacons` with `0600` validation on the `.cfg` file and no implant-tasking RPCs linked.
- **Capabilities upgrade path:** Keep Sliver `capabilities` as `["lifecycle", "status"]` in `c4 status -o json` until one of those paths is accepted and verified against a real `sliver-server` instance.

## Recommendation

1. Keep both providers **fail-closed and truthful** today: do not advertise `listeners`, `callbacks`, or `payloads` capabilities for Adaptix or Sliver in `c4 status -o json` until backed by live-verified read-only calls.
2. When a pinned AdaptixC2 checkout is available, verify its exact Gin route table and implement read-only Adaptix inventory using pure Go stdlib (`net/http` + `encoding/json`).
3. Keep Sliver lifecycle-only until an ADR chooses between a zero-dependency `sliver-client` boundary and a scoped gRPC dependency exception.
