---
status: accepted
---

# 0009: Secret file and environment override precedence for Mythic credentials

The C4 threat model identified that storing `mythic.hasura_secret` solely in `c4.toml` prevented external secret managers and ephemeral credential injection. C4 resolves the Mythic Hasura secret with strict precedence: `C4_MYTHIC_HASURA_SECRET_FILE` (preferred: regular file with private `0600` or `0400` permissions, never exposed in `/proc/<pid>/environ`) > `C4_MYTHIC_HASURA_SECRET` (environment variable) > `[mythic].hasura_secret` in `c4.toml` (`0600`).

## Consequences

- Enables integration with secret managers (e.g. Infisical Agent Vault, tmpfs mounts) without writing long-lived secrets into `c4.toml`.
- A missing, oversized, empty, non-regular, or group/world-readable `C4_MYTHIC_HASURA_SECRET_FILE` fails closed rather than silently falling back to `c4.toml`.
