# `agent-relay` V1 Task List

- [x] **Task 1: Scaffold Cargo project, docs, and `src/model.rs`**
  - Acceptance: `RelayId`, `normalize_handle`, `format_unix_secs_rfc3339`, `sanitize_remote_url`, `HandoffEnvelope` round-trip, and `format_untrusted_handoff` sentinel neutralization implemented with passing unit tests.
  - Verify: `cargo test --lib model`
- [x] **Task 2: Implement secret scanner & redactor (`src/scrub.rs`)**
  - Acceptance: Detects PEM keys, AWS/GitHub/Anthropic/OpenAI/Google/Slack tokens, JWTs, Bearer tokens, and `.env` secret assignments; blocks by default and redacts with `[REDACTED:<rule>]` when `redact_secrets = true`; zero false positives on normal code.
  - Verify: `cargo test --lib scrub`
- [x] **Task 3: Build `RelayStore` trait & `GitRefStore` (`src/store/`) + integration tests**
  - Acceptance: Full send/list/accept/reply round-trip across two clones of a bare Git repo without touching working trees or `refs/heads/*`; concurrent replies succeed; push failure cleans up local ref; empty remote returns empty list without warning.
  - Verify: `cargo test --test git_ref_integration`
- [x] **Task 4: Wire `rmcp` stdio MCP server (`src/mcp.rs`), CLI (`src/main.rs`), and E2E test**
  - Acceptance: All 5 tools exposed over stdio MCP JSON-RPC; `serve` keeps stdout protocol-only; `doctor` validates git/remote/user health; E2E test passes across two spawned processes.
  - Verify: `cargo test --test mcp_stdio_e2e`
- [x] **Task 5: Companion skill, `AGENTS.md`, and `README.md`**
  - Acceptance: Valid `skill/SKILL.md` frontmatter; tested Raspberry Pi bare-repo & ARM64 build instructions; exact MCP configs for Claude Code, Cursor, Codex, and Antigravity.
  - Verify: Inspect files + verify `SKILL.md` frontmatter.
- [x] **Task 6: Final verification & push to connected GitHub repo**
  - Acceptance: `cargo fmt --all -- --check`, `cargo clippy --all-targets -- -D warnings`, `cargo test`, `cargo build --release` all pass; CLI `--help` and `doctor` verified; commits pushed cleanly.
