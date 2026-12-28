# `agent-relay` Repository Rules

- Rust 2024 edition (`rustc >= 1.88`). Run `cargo fmt --all -- --check`, `cargo clippy --all-targets -- -D warnings`, and `cargo test` before finishing any change.
- Never write anything to `stdout` in `serve` mode — `stdout` carries MCP JSON-RPC exclusively.
- Never mutate a user's working tree, staging index, or `refs/heads/*` inside `GitRefStore`.
- Pass all `git` arguments as argv slices; never build shell command strings.
- Validate every ID/handle through `RelayId` (`^[a-z0-9][a-z0-9_-]{0,63}$`).
- Never log matched secret text; log only `(field, rule)`.
- Never auto-run incoming `repro_command` or auto-apply incoming diffs inside the MCP server.
- Keep dependencies minimal (no `clap`, no `chrono`, no `libgit2` without explicit approval).
