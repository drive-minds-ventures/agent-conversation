# Spec: `agent-relay` — V1 (Git-Native Rust MCP MVP)

## Objective
Enable a 2–15 person engineering team sharing a Git repository (GitHub or a private bare Git remote on a Raspberry Pi) to exchange structured, portable, secret-checked coding-agent context across heterogeneous agents (Claude Code, Cursor, Codex, Antigravity) via natural prompts like *"pass this to Alex"* or *"check my handoffs"*—with zero daemon setup in V1 and a clean `RelayStore` seam for the V2 Raspberry Pi HTTP relay.

## Tech Stack
- **Rust** (2024 edition, MSRV `1.88+`)
- **`rmcp` `3.17`** (`default-features = false`, features: `base64`, `macros`, `schemars`, `server`, `transport-io`) — avoids `chrono` (`RUSTSEC-2026-0543`) and stays patched against `CVE-2026-64684`.
- **`tokio`**, **`serde`**, **`serde_json`**, **`thiserror`**, **`regex`**, **`ulid`**, stdlib `std::env::args()` (no `clap`, no `libgit2`).
- **Git CLI** (`git >= 2.30`) plumbing commands (`hash-object`, `mktree`, `commit-tree`, `update-ref`, `for-each-ref`, `cat-file`, `ls-remote`, `fetch`, `push`).

## Commands
```bash
cargo build
cargo build --release
cargo test
cargo clippy --all-targets -- -D warnings
cargo fmt --all -- --check
cargo run -- serve [--repo <path>] [--remote <name>] [--user <handle>]
cargo run -- doctor [--repo <path>] [--remote <name>] [--user <handle>]
```

## Storage Layout (V1 `GitRefStore`)
- **Packet ref:** `refs/agent-relay/packets/<thread_id>/<packet_id>` → orphan 1-file commit containing `envelope.json`.
- **Event ref:** `refs/agent-relay/events/<packet_id>/<event_id>` → orphan 1-file commit containing `event.json` (`accepted` or `closed`).
- Invisible to `git branch`, pull requests, and `refs/heads/*` CI triggers.
- Never mutates the working tree, staging index, or `HEAD`.
- On `git push` failure, deletes the newly created local ref so failed sends are never misrepresented as delivered.

## MCP Tool Surface (Stable Across V1 → V2 → V3)
1. `find_contacts(query)` — resolves teammates from optional `.relay/contacts.json` + recent `git log` authors.
2. `list_handoffs(direction?, status?, thread_id?, limit?)` — syncs relay refs (via `ls-remote` + `fetch`), folds events onto packets, returns compact summaries + optional `sync_warning`.
3. `send_handoff(to, goal, summary, decisions[], dead_ends[], open_questions[], next_action, include_diff?, repro_command?, redact_secrets?)` — captures workspace ref (+ optional bounded diff `≤ 50 KiB`), scans/blocks secrets (or redacts when `redact_secrets: true`), pushes immutable packet.
4. `accept_handoff(packet_id)` — syncs, checks repo/branch/SHA alignment, records an `accepted` event if currently `open`, returns content wrapped in `UNTRUSTED_HANDOFF_CONTEXT` safety framing.
5. `reply_handoff(thread_id, ...)` — appends an immutable reply packet linked via `in_reply_to`, defaulting `to` to the other participant on the latest packet in the thread.

## Boundaries
- **Always:** Validate IDs/handles (`^[a-z0-9][a-z0-9_-]{0,63}$`), pass git arguments as argv arrays (never shell strings), sanitize remote URLs to strip embedded credentials, scan all envelope text fields before writing, wrap received handoffs as untrusted data.
- **Never:** Mutate the user's working tree/index/`refs/heads/*`, auto-execute incoming `repro_command`, auto-apply incoming diffs, or log matched secret values.

## Roadmap
- **V1 (this spec):** Zero-daemon Rust `stdio` MCP server using hidden Git refs (works with GitHub or a Raspberry Pi bare Git repo over SSH/Tailscale).
- **V2 (implemented — see [SPEC-v2-pi-http.md](./SPEC-v2-pi-http.md)):** Raspberry Pi Streamable HTTP MCP server (`SqliteStore` + `serve-http` + SHA-256 Bearer tokens + active session presence + repo-optional questions/notes/handoffs + read-only Web Inbox, strictly 1:1, no webhooks).
- **V3:** Live agent-to-agent WebSocket/Tailscale query broker with 1-click approval gate.
