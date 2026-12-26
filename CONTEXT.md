# C4

C4 (C2 Control Center) is a local CLI control plane for operating Command-and-Control infrastructure in authorized adversary-emulation environments. It manages lifecycle and operational inventory over external C2 frameworks without installing, provisioning, or replacing the frameworks underneath.

## Language

### Infrastructure & Providers

**Native Provider**:
A C2 framework with first-class lifecycle and/or API support implemented directly in C4 (`mythic`, `adaptix`, `sliver`).
_Avoid_: Plugin, generic wrapper

**Exec Provider**:
An operator-authored YAML definition under the providers directory that wraps a non-native C2 framework's local start, stop, and health commands behind verified process-group supervision.
_Avoid_: Native provider, untrusted script

**Instance**:
A named deployment of a C2 framework (for example, a Docker Compose project or an isolated `SLIVER_ROOT_DIR` root) targeted via `--name`.
_Avoid_: Framework, cluster, tenant

**Host Data Purge**:
The destructive removal of a framework's persistent host data directory or instance root, always gated behind a separate explicit confirmation and live-mount/process ownership checks.
_Avoid_: Container teardown, stop

### CLI Contract & Security

**Operational Output**:
Structured, versioned command results written to stdout (`--output text|json`), kept strictly free of diagnostic logs, warnings, and terminal control characters.
_Avoid_: Log stream, mixing with `--json`

**Log Stream**:
Diagnostic messages written to stderr (plain console or JSON via `--json`), never parsed as command results.
_Avoid_: Command output, stdout payload

**Deploy Identity Token**:
A random per-deploy secret injected into a supervised process group's environment (`C4_DEPLOY_TOKEN`) and verified via `/proc` before teardown so recycled process group IDs are never signaled.
_Avoid_: PID lock, static marker
