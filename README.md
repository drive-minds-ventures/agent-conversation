# `agent-relay`

Git-native Rust MCP server for passing structured coding-agent context between teammates across Claude Code, Cursor, Codex, and Antigravity.

Say *"pass this auth bug to Alex"* in one agent, and Alex says *"check my handoffs"* in a different agent—receiving a structured, secret-checked **Handoff Envelope** (`goal`, `summary`, `decisions`, `dead_ends`, `open_questions`, `next_action`, repo/branch/SHA, optional bounded diff `≤ 50 KiB`, and `repro_command`) with zero raw chat dumps and zero working-tree pollution.

## Why Hidden Git Refs (`refs/agent-relay/*`)?
- Works on Monday with **zero daemons, accounts, or third-party cloud uploads**.
- Stores immutable orphan 1-file commits under `refs/agent-relay/packets/<thread_id>/<packet_id>` and `refs/agent-relay/events/<packet_id>/<event_id>`.
- Invisible to `git branch`, pull requests, and `refs/heads/*` CI triggers.
- Concurrent replies never conflict.
- Leaves your working tree, index, and `HEAD` untouched—even when bundling uncommitted diffs.
- Built on a `RelayStore` trait seam (`src/store/mod.rs`) so V2 can drop a Raspberry Pi Streamable HTTP + SQLite relay behind the exact same schema and MCP tool names.

---

## Build & Install

Requires Rust `1.88+` and `git >= 2.30`.

```bash
cargo build --release
# Optional: install onto your PATH
cargo install --path .
```

Verify the repo and remote connection:

```bash
agent-relay doctor --repo /path/to/your/project --remote origin
```

### Optional `.relay/contacts.json`

`find_contacts` automatically merges recent `git log` authors with an optional `<repo>/.relay/contacts.json` file for explicit handles and nicknames:

```json
[
  { "handle": "alex", "name": "Alex Chen", "email": "alex@example.com", "aliases": ["ac"] },
  { "handle": "sam", "name": "Sam Patel", "email": "sam@example.com", "aliases": ["sp"] }
]
```

---

## Setting Up the Raspberry Pi Server

You can use your Raspberry Pi in **two ways** right now:

### Option A (V1 — Recommended Today): Private Bare Git Relay over SSH / Tailscale
Keep your code and handoff packets completely off GitHub (or alongside a GitHub `origin` remote) using a dedicated `relay` remote on your Pi. Zero background service needed on the Pi—just OpenSSH (and optionally Tailscale so friends don't need port-forwarding).

**1. On the Raspberry Pi (one-time):**
```bash
sudo apt-get update && sudo apt-get install -y git
sudo mkdir -p /srv/agent-relay/my-app.git
sudo chown -R "$USER":"$USER" /srv/agent-relay
git init --bare -b main /srv/agent-relay/my-app.git
```

*(Add each friend's SSH public key to `~/.ssh/authorized_keys` on the Pi, or restrict them to `git-shell` if you want tighter access control. If you're using Tailscale, give them access to your Pi node via Tailscale Share/ACL.)*

**2. On each teammate's laptop (inside their repo checkout):**
```bash
git remote add relay ssh://<pi-user>@<pi-hostname-or-tailscale-ip>/srv/agent-relay/my-app.git
agent-relay doctor --repo . --remote relay --user <your-handle>
```

*(If your team already shares a GitHub repo and you're fine storing hidden `refs/agent-relay/*` there, you can skip the Pi completely and pass `--remote origin`.)*

### Option B: Build `agent-relay` Directly on the Raspberry Pi (ARM64)
Useful for testing on the Pi itself or preparing for the V2 HTTP relay daemon:

```bash
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y
source "$HOME/.cargo/env"
git clone https://github.com/drive-minds-ventures/agent-conversation.git
cd agent-conversation
cargo build --release
./target/release/agent-relay doctor --repo /path/to/repo --remote origin
```

### What V2 Adds on the Pi
V2 (`PiHttpStore`) will reuse `model.rs`, `scrub.rs`, `RelayStore`, and `mcp.rs` with `rmcp`'s `transport-streamable-http-server` feature, SQLite, per-friend bearer tokens, active session presence, Discord/Slack/ntfy webhook pings, and a minimal web inbox—so your friends switch from a local `stdio` binary to a single remote MCP URL.

---

## Connecting Your Coding Agents

Replace `/ABS/PATH/TO/agent-relay` with your installed binary path (e.g., `$(which agent-relay)`), `/ABS/PATH/TO/REPO` with your project checkout, and `origin` with `relay` if using the Raspberry Pi bare remote.

### 1. Claude Code
```bash
claude mcp add --transport stdio agent-relay \
  -e AGENT_RELAY_REMOTE=relay \
  -e AGENT_RELAY_USER=alice \
  -- /ABS/PATH/TO/agent-relay serve --repo /ABS/PATH/TO/REPO
```
Install the companion skill:
```bash
mkdir -p ~/.claude/skills/agent-relay
cp skill/SKILL.md ~/.claude/skills/agent-relay/SKILL.md
```

### 2. Cursor
Add to `.cursor/mcp.json` (project) or `~/.cursor/mcp.json` (global):
```json
{
  "mcpServers": {
    "agent-relay": {
      "command": "/ABS/PATH/TO/agent-relay",
      "args": ["serve", "--repo", "/ABS/PATH/TO/REPO", "--remote", "relay", "--user", "alice"]
    }
  }
}
```
Install the companion skill to `.cursor/skills/agent-relay/SKILL.md` (or `~/.cursor/skills/agent-relay/SKILL.md`).

### 3. OpenAI Codex CLI
Add to `~/.codex/config.toml`:
```toml
[mcp_servers.agent-relay]
command = "/ABS/PATH/TO/agent-relay"
args = ["serve", "--repo", "/ABS/PATH/TO/REPO", "--remote", "relay", "--user", "alice"]
```
Install the companion skill to `~/.agents/skills/agent-relay/SKILL.md`.

### 4. Google Antigravity
Add `agent-relay` under **Plugins → Installed → MCP Servers → Add MCP Server** (or your `mcp_config.json`):
```json
{
  "mcpServers": {
    "agent-relay": {
      "command": "/ABS/PATH/TO/agent-relay",
      "args": ["serve", "--repo", "/ABS/PATH/TO/REPO", "--remote", "relay", "--user", "alice"]
    }
  }
}
```
Install the companion skill to `.agents/skills/agent-relay/SKILL.md` (project) or `~/.gemini/config/skills/agent-relay/SKILL.md` (global).

---

## MCP Tools

| Tool | Purpose |
| --- | --- |
| `find_contacts` | Search teammates by handle, name, email, or alias |
| `list_handoffs` | Sync hidden relay refs and list compact summaries (`inbox`/`sent`/`all`) |
| `send_handoff` | Capture workspace ref (+ optional ≤ 50 KiB diff), secret-scan, and push immutable packet |
| `accept_handoff` | Fetch packet, check branch/SHA alignment, mark accepted, wrap in `UNTRUSTED_HANDOFF_CONTEXT` |
| `reply_handoff` | Append a structured reply packet to an existing thread |

## Security Notes
- **Secret guard:** Scans every field (`goal`, `summary`, `decisions`, `dead_ends`, `open_questions`, `next_action`, `workspace.diff`, `workspace.repro_command`) for PEM private keys, AWS/GitHub/Anthropic/OpenAI/Google/Slack tokens, JWTs, Bearer tokens, and `.env` assignments. Blocks send by default; only redacts when `redact_secrets: true` is passed.
- **Prompt-injection boundary:** `accept_handoff` neutralizes embedded sentinel strings and frames payloads as untrusted data. Never auto-runs `repro_command` or auto-applies `diff`.
- **Credential scrubbing:** Strips embedded `user:pass@` userinfo from remote URLs before storing them in envelopes.
- **Strict ref safety:** All IDs and handles must match `^[a-z0-9][a-z0-9_-]{0,63}$`.
