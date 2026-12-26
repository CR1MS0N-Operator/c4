---
status: accepted
---

# 0008: Versioned stdout JSON contract via `-o/--output` separate from `--json` logs

C4's root `--json` flag formats stderr logs while `c4 detect --json` printed command results to stdout, leaving agents (`cr1ms0n-t3th3r`) and future GUIs (Rune C4 Console) without a consistent machine-readable interface. We introduce a persistent `-o/--output text|json` flag across all operational and lifecycle commands that writes a versioned `v1` JSON envelope (`schema_version`, `command`, `timestamp`, `data`, `warnings`) to stdout, keeping `--json` strictly for stderr logs and retaining `c4 detect --json` only as a compatibility alias.

## Considered Options

- **Repurpose root `--json` for stdout:** Breaks existing scripts/CI expecting `--json` to format zerolog stderr output.
- **Per-command raw JSON arrays without an envelope:** Prevents non-breaking schema evolution and forces consumers to guess command/warning metadata.

## Consequences

- Every operational command must keep stdout pure JSON when `-o json` is active (all warnings and interactive errors go to stderr, empty collections serialize as `[]` rather than `null`, and provider strings are control-char sanitized).
- Unblocks downstream agent tool adapters and the Rune C4 Console without screen-scraping human tables.
