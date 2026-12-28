# Implementation Plan: `agent-relay` V1

Source spec: [SPEC.md](../SPEC.md)

## Overview
Build a minimal, static Rust MCP server (`agent-relay`) implementing Git-ref handoff storage, secret scanning/redaction, untrusted-context response framing, `doctor` diagnostics, a companion `SKILL.md`, and complete Raspberry Pi + coding-agent setup documentation.

## Architecture Decisions
- `RelayStore` trait + `StoreBackend` enum seam keeps V1 (`GitRefStore`) cleanly decoupled from V2 (`PiHttpStore`).
- Official `rmcp 3.17` without `chrono` keeps dependencies minimal and patched.
- Orphan 1-file commits under `refs/agent-relay/{packets,events}/*` eliminate merge conflicts and leave working trees and `refs/heads/*` untouched.
- `git ls-remote` before `git fetch` distinguishes fresh empty remotes from genuine offline/auth failures without brittle stderr parsing.

## Task List
See [todo.md](./todo.md) for the ordered checklist, acceptance criteria, and verification checkpoints.

## Risks and Mitigations
| Risk | Impact | Mitigation |
| --- | --- | --- |
| Secret accidentally pushed to shared Git remote | High | Scan every text field; reject by default; never log matched values |
| Prompt injection via received handoff | High | Wrap `accept_handoff` output in neutralized `UNTRUSTED_HANDOFF_CONTEXT` delimiters; never auto-run commands or apply diffs |
| Silent local-only ref on push failure | Med | Delete local ref if `git push` fails and return explicit git error |
| `rmcp::schemars` proc-macro path mismatch | Low | Use `#[schemars(crate = "rmcp::schemars")]` or add direct `schemars = "1"` if compiler requires it |
