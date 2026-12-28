# `agent-relay` Repository Rules

- Rust 2024 edition (`rustc >= 1.89`). Run `cargo fmt --all -- --check`, `cargo clippy --all-targets -- -D warnings`, and `cargo test` before finishing any change.
- Never write logs to `stdout` in `serve` mode — `stdout` carries MCP JSON-RPC exclusively.
- Never mutate a user's working tree, staging index, or `refs/heads/*` inside `GitRefStore`.
- Pass all `git` arguments as argv slices; use parameterized SQL queries exclusively in `SqliteStore`.
- Validate every ID, handle, and tag through `RelayId` (`^[a-z0-9][a-z0-9_-]{0,63}$`).
- In HTTP mode (`serve-http`), derive caller identity strictly from the verified Bearer token (`AuthenticatedUser`), hash tokens with SHA-256, compare in constant time, enforce strict 1:1 participant checks (`from == actor || to == actor`), and never log tokens.
- Keep the Web Inbox strictly read-only with CSP `default-src 'self'; frame-ancestors 'none'` and `textContent`-only DOM construction (no `innerHTML`).
- Never auto-run incoming `repro_command` or auto-apply incoming diffs.
