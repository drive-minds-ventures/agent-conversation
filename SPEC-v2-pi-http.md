# Spec Delta: General Context & Raspberry Pi HTTP/SQLite Server — V2

Status: implemented

## Objective
Remove the Git-only limitation so teammates can exchange **general questions, notes, design context, and optional code handoffs** from any coding agent—even outside a Git repository—hosted privately on a Raspberry Pi over Streamable HTTP MCP with a minimal token-gated read-only Web Inbox.

## Settled Scope
- **1:1 person-to-person only** (strict participant-only authorization: `from == actor || to == actor`).
- **No webhooks / outbound HTTP clients.**
- **Read-only token-gated Web Inbox** served directly from `serve-http` with strict CSP (`default-src 'self'; frame-ancestors 'none'`) and safe DOM rendering (`textContent` only).
- **V1 compatibility preserved:** `agent-relay serve` (Git-ref `stdio`) and `agent-relay doctor` continue working alongside `serve-http` and `user add|list|rotate|revoke`.

## Schema & Tool Additions
- `PacketKind`: `handoff` (default for V1 compatibility), `question`, `note`.
- `HandoffEnvelope`: optional `workspace: Option<WorkspaceRef>`, optional `next_action: Option<String>`, `kind: PacketKind`, `tags: Vec<RelayId>`.
- `SessionPresence`: 2-hour TTL active session presence surfaced in `find_contacts`.
- 7 MCP tools: `find_contacts`, `list_handoffs`, `send_handoff`, `ask_question`, `accept_handoff`, `reply_handoff`, `register_session`.

## Storage & Auth (`SqliteStore` + `serve-http`)
- Embedded SQLite (`rusqlite` `bundled`, WAL mode, parameterized queries only) with `users`, `packets`, `events`, and `sessions`.
- Per-user 32-byte random Bearer tokens (`ar_<hex>`), stored strictly as SHA-256 hashes and verified with constant-time comparison (`subtle::ConstantTimeEq`).
- Caller identity derived exclusively from the verified Bearer token (`AuthenticatedUser`), never from tool arguments.
- `Origin` header validation (allows missing `Origin` for CLI/IDE MCP clients, same-origin, or `--allowed-origin`; rejects others with `403`).
- Request body limit `256 KiB`; diff cap `50 KiB`.
- Security headers on all responses: `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Content-Security-Policy: default-src 'self'; frame-ancestors 'none'`.
