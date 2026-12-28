# Implementation Plan: `agent-relay` V2

Source spec: [SPEC-v2-pi-http.md](../SPEC-v2-pi-http.md) (delta on [SPEC.md](../SPEC.md))

## Overview
Add general-purpose, repo-optional context exchange (`handoff`, `question`, `note`), active session presence (`register_session`), an embedded SQLite + Streamable HTTP MCP server (`serve-http`), per-user hashed Bearer token CLI (`user add|list|rotate|revoke`), and a minimal token-gated read-only Web Inbox—all in one Rust binary that runs cleanly on a Raspberry Pi.

## Architecture Decisions
- Strict 1:1 person-to-person isolation (`from == actor || to == actor`) on every HTTP/SQLite read, accept, and reply.
- Zero outbound webhooks (`reqwest` not needed).
- `std::sync::Mutex<Connection>` in `SqliteStore` with synchronous helpers so no lock guard is ever held across `.await`.
- Axum auth middleware injects `AuthenticatedUser(RelayId)` into request extensions; `rmcp` forwards `http::request::Parts` into tool `RequestContext`.
- Web Inbox uses separate static files (`index.html`, `style.css`, `app.js`), strict CSP, and `textContent`-only DOM construction.

## Task List
See [todo.md](./todo.md) for the ordered checklist.
