# c4 — Agent Rules

C4 is a Go CLI control center for C2 infrastructure. It manages Mythic and AdaptixC2 Docker Compose lifecycles, supervises configured Sliver daemons, queries Mythic through Hasura GraphQL, detects installed frameworks, and wraps other tools in exec-provider YAML.

Relevant boundaries:

- Go 1.26+, Cobra, Docker Compose, Hasura GraphQL, and TOML configuration.
- Mythic lifecycle commands use the existing Compose project at `mythic.local_path`; `resources/compose/` templates are assets, not rendered by the CLI.
- Adaptix support is lifecycle-only. Sliver support is daemon lifecycle-only. Havoc and custom tools use generic exec providers; there is no dedicated Havoc provider.
- Exec-provider YAML is trusted local configuration because its commands execute in a shell.
- Mythic listener, callback, and payload operations use `x-hasura-admin-secret`; treat configuration as secret material.
- Do not destroy live C2 instances unless the operator explicitly asked for that operation.
- Run `go build ./...`, `go vet ./...`, and `go test ./...` before reporting code changes complete.
