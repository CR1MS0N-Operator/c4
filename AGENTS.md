# c4 — Agent Rules

C4 is a Go CLI control plane for Mythic, AdaptixC2, Sliver, and generic exec-provider C2 lifecycles.

- Native providers implement `pkg/provider`; there is no dynamic provider registry, so CLI commands must wire providers explicitly. Havoc and custom tools use exec-provider YAML rather than a native provider.
- Mythic lifecycle commands use the existing Compose project at `mythic.local_path`. Adaptix lifecycle commands use the upstream checkout at `adaptix.local_path` and its separate build/runtime Compose profiles. `resources/compose/` is not rendered by the CLI.
- Teardown must distinguish namespace from ownership: never delete host data, Docker volumes, or process groups merely because a label, path, pid, or process-group id matches. Reuse the ownership and identity checks already present in provider code.
- Mythic GraphQL values belonging to operators or frameworks must be sent as variables. The Hasura secret must stay out of command arguments, output, logs, unrelated process environments, and cross-origin redirects.
- Run `go test ./...` before handoff. Do not push, destroy live C2 instances, or commit secrets/live C2 configuration without explicit operator approval.
