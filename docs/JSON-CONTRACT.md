# C4 Machine-Readable JSON Contract (`v1`)

C4 exposes a versioned stdout JSON contract via the persistent `-o, --output` flag (`text` default, `json` for structured output).

## Flag Separation

- **`-o json` / `--output json`** — writes operational command results as a versioned `v1` JSON envelope to **stdout**. Warnings, errors, and diagnostic logs stay on **stderr**.
- **`--json`** — formats the **stderr** diagnostic log stream as JSON (zerolog). It does not change stdout format, except on `c4 detect --json`, which remains as a deprecated compatibility alias.

## Envelope (`schema_version: "v1"`)

```json
{
  "schema_version": "v1",
  "command": "status",
  "timestamp": "2026-12-26T14:00:00Z",
  "data": [],
  "warnings": []
}
```

| Field | Type | Guarantee |
|---|---|---|
| `schema_version` | string | Always `"v1"` for this schema line. |
| `command` | string | Canonical command name (`status`, `detect`, `listener list`, `listener start`, `listener stop`, `callback list`, `payload list`, `deploy`, `start`, `stop`, `destroy`). |
| `timestamp` | RFC 3339 UTC | Generation time in UTC. |
| `data` | typed value | Command-specific payload. Collection commands always emit `[]` (never `null`) when empty. |
| `warnings` | `[]string` (optional) | Omitted when empty; sanitized non-fatal warnings. |

## Supported Commands

- `c4 status [c2] -o json` → `data`: `[]InstanceStatus` (`name`, `type`, `status`, `host`, `version`, `message`, `provider_kind`, `capabilities`)
- `c4 detect -o json` → `data`: `[]DetectionResult`
- `c4 listener list [c2] -o json` → `data`: `[]provider.Listener`
- `c4 listener start <name> -o json` → `data`: `provider.Listener`
- `c4 listener stop <id> -o json` → `data`: `LifecycleResult`
- `c4 callback list [c2] -o json` → `data`: `[]provider.Callback`
- `c4 payload list [c2] -o json` → `data`: `[]provider.Payload`
- `c4 deploy|start|stop|destroy <c2> -o json` → `data`: `LifecycleResult` (note: `destroy -o json` requires `--force` so stdout is never polluted by interactive prompts; host data deletion is never performed automatically in JSON mode).

## Security Guarantees

- Stdout contains strictly one valid JSON document when `-o json` is active; zero ANSI escapes or interactive prompts are written to stdout.
- Provider-controlled strings are stripped of control characters before serialization.
- Secrets (`hasura_secret`, `C4_DEPLOY_TOKEN`) are never serialized in JSON output.
