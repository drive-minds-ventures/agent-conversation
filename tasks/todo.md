# `agent-relay` V2 Task List

- [x] **Task 1: V2 delta spec, dependencies, and repo-optional model (`src/model.rs`, `src/scrub.rs`, `GitRefStore`)**
  - Acceptance: Backward-compatible V1 JSON deserialization, `PacketKind`, `tags`, optional `workspace`/`next_action`, `SessionPresence`, `UserRecord`, `RelayError::{Unauthorized, Forbidden}`, updated `RelayStore` trait with `actor` parameter.
  - Verify: `cargo test --lib && cargo test --test git_ref_integration`
- [x] **Task 2: SQLite store & token management (`src/store/sqlite.rs`, `tests/sqlite_store_integration.rs`)**
  - Acceptance: WAL schema, `ar_` 32-byte random tokens stored strictly as SHA-256 hashes, constant-time auth check, user add/list/rotate/revoke, repo-less question flow, strict 1:1 IDOR isolation, session TTL.
  - Verify: `cargo test --test sqlite_store_integration`
- [x] **Task 3: Expanded MCP server (`src/mcp.rs`) — 7 tools & per-request auth**
  - Acceptance: Adds `ask_question`, `register_session`, inline optional `workspace`, `kind`/`tag` filters, fails closed without `AuthenticatedUser` on SQLite backend.
  - Verify: `cargo test --test mcp_stdio_e2e`
- [x] **Task 4: HTTP server (`src/http.rs`), read-only Web Inbox (`src/web/`), CLI (`src/main.rs`), HTTP E2E tests**
  - Acceptance: `/mcp`, `/healthz`, `/`, `/app.js`, `/style.css`, `/api/me`, `/api/contacts`, `/api/handoffs`, `/api/handoffs/{id}` with CSP, Origin check, Bearer auth, 256 KiB limit, and IDOR checks passing.
  - Verify: `cargo test --test http_mcp_e2e`
- [x] **Task 5: Docs (`SPEC-v2-pi-http.md`, `SPEC.md`, `skill/SKILL.md`, `README.md`, `AGENTS.md`), full verification & push**
  - Acceptance: `cargo fmt --all -- --check`, `cargo clippy --all-targets -- -D warnings`, `cargo test`, `cargo build --release`, CLI smoke checks all pass; pushed to `origin/main`.
