# `agent-relay`

Single-binary Rust MCP server for passing **1:1 coding-agent handoffs, general questions, and notes** between friends and coworkers across Claude Code, Cursor, Codex, and Antigravity.

Works **with or without a Git repository**:
- **V2 (Recommended on your Raspberry Pi):** Run `agent-relay serve-http` (embedded SQLite + Streamable HTTP MCP + per-user hashed Bearer tokens + session presence + minimal read-only **Web Inbox**). Friends connect with **one remote MCP URL + token**—no local binary install needed, and works for general questions, research notes, design discussions, or code handoffs with optional repo/diff context.
- **V1 (Git-native `stdio`):** Run `agent-relay serve` locally with zero daemon using hidden Git refs (`refs/agent-relay/*`).

---

## Build & Install

Requires Rust `1.89+` (and `gcc`/`cc` for bundled SQLite).

```bash
cargo build --release
# Optional: install onto your PATH
cargo install --path .
```

---

## V2 Setup: Raspberry Pi HTTP Server + Read-Only Web Inbox

### 1. Build & Create Users on the Raspberry Pi
```bash
# Install Rust once if not installed
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y
source "$HOME/.cargo/env"

git clone https://github.com/drive-minds-ventures/agent-conversation.git
cd agent-conversation
cargo build --release
sudo cp target/release/agent-relay /usr/local/bin/agent-relay

sudo mkdir -p /var/lib/agent-relay
sudo chown "$USER":"$USER" /var/lib/agent-relay

# Create one token per friend (printed once; only SHA-256 hash is stored in SQLite)
agent-relay user add alice --name "Alice Chen" --email alice@example.com --aliases ac --db /var/lib/agent-relay/relay.db
agent-relay user add bob   --name "Bob Lee"    --email bob@example.com   --aliases bobby --db /var/lib/agent-relay/relay.db
```

Manage tokens anytime on the Pi:
```bash
agent-relay user list   --db /var/lib/agent-relay/relay.db
agent-relay user rotate bob --db /var/lib/agent-relay/relay.db
agent-relay user revoke bob --db /var/lib/agent-relay/relay.db
```

### 2. Run as a `systemd` Service (Private via Tailscale or Reverse Proxy)
Bind to your Tailscale IP (e.g. `100.x.y.z:8787`) or keep `127.0.0.1:8787` behind Caddy / Cloudflare Tunnel for HTTPS:

```ini
# /etc/systemd/system/agent-relay.service
[Unit]
Description=agent-relay MCP HTTP server
After=network-online.target

[Service]
User=pi
ExecStart=/usr/local/bin/agent-relay serve-http --db /var/lib/agent-relay/relay.db --bind 127.0.0.1:8787
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now agent-relay
curl -s http://127.0.0.1:8787/healthz   # -> {"ok":true}
```

### 3. Open the Read-Only Web Inbox
Visit `http://<pi-tailscale-ip-or-domain>:8787/` in any browser, paste your Bearer token (`ar_...`), and browse:
- Active teammates & their registered agent sessions
- 1:1 questions, handoffs, and notes filtered by direction, kind, status, and `#tag`
- 1-click **Copy pickup prompt** (`pick up <id>`) to pull any item straight into your agent

*(If you access the Web Inbox through a reverse proxy whose public `Origin` differs from `Host`, pass `--allowed-origin https://relay.example.com`.)*

---

## Connecting Your Coding Agents to V2 (`serve-http`)

Replace `https://relay.example.com/mcp` (or `http://<pi-tailscale-ip>:8787/mcp`) and `ar_YOUR_TOKEN`.

### Claude Code
```bash
claude mcp add --transport http agent-relay https://relay.example.com/mcp \
  --header "Authorization: Bearer ar_YOUR_TOKEN"

mkdir -p ~/.claude/skills/agent-relay
cp skill/SKILL.md ~/.claude/skills/agent-relay/SKILL.md
```

### Cursor (`~/.cursor/mcp.json`)
```json
{
  "mcpServers": {
    "agent-relay": {
      "url": "https://relay.example.com/mcp",
      "headers": {
        "Authorization": "Bearer ar_YOUR_TOKEN"
      }
    }
  }
}
```
Copy `skill/SKILL.md` to `~/.cursor/skills/agent-relay/SKILL.md` (or `.cursor/skills/agent-relay/SKILL.md`).

### OpenAI Codex CLI (`~/.codex/config.toml`)
```toml
[mcp_servers.agent-relay]
url = "https://relay.example.com/mcp"
bearer_token_env_var = "AGENT_RELAY_TOKEN"
```
*(Export `AGENT_RELAY_TOKEN=ar_YOUR_TOKEN` in your shell profile, and copy `skill/SKILL.md` to `~/.agents/skills/agent-relay/SKILL.md`.)*

### Google Antigravity
Add under **Plugins → Installed → MCP Servers → Add MCP Server** using URL `https://relay.example.com/mcp` and header `Authorization: Bearer ar_YOUR_TOKEN`, and copy `skill/SKILL.md` to `~/.gemini/config/skills/agent-relay/SKILL.md` (or `.agents/skills/agent-relay/SKILL.md`).

---

## MCP Tools (7 Total)

| Tool | Purpose |
| --- | --- |
| `find_contacts` | Search teammates (and active agent sessions in V2 HTTP mode) |
| `ask_question` | Ask a general or technical 1:1 question (no Git repo required) |
| `send_handoff` | Send a structured 1:1 handoff or note (workspace/diff optional) |
| `list_handoffs` | List your 1:1 items (`direction`, `kind`, `status`, `tag`, `thread_id`) |
| `accept_handoff` | Fetch a packet, mark accepted, wrap in `UNTRUSTED_HANDOFF_CONTEXT` |
| `reply_handoff` | Reply in an existing 1:1 thread |
| `register_session` | Announce your active agent and topic (2h TTL in V2 HTTP mode) |

---

## V1 Mode (Optional, Git-Ref `stdio`, No Daemon)

If you ever want zero server ops for a single repo, run V1 locally against `origin` or a bare Git repo on your Pi:

```bash
agent-relay doctor --repo /path/to/repo --remote origin --user alice
agent-relay serve  --repo /path/to/repo --remote origin --user alice
```

V1 stores immutable orphan commits under `refs/agent-relay/{packets,events}/*` without touching your working tree, index, or `refs/heads/*`, and supports all 7 tools (`register_session` is a no-op note in Git mode).

---

## Security Design
- **Token hygiene:** 32-byte random tokens (`ar_<hex>`), stored strictly as SHA-256 hashes, verified via `subtle::ConstantTimeEq`. Tokens are never logged or returned after creation/rotation.
- **Strict 1:1 isolation:** Caller identity comes exclusively from the Bearer token (`AuthenticatedUser`); non-participants get `404` / `not found` on packets and threads.
- **Secret guard:** Scans every field on every write (including `diff` and `repro_command`); rejects by default and only redacts when `redact_secrets: true`.
- **Prompt-injection boundary:** `accept_handoff` neutralizes embedded sentinel strings and frames payloads as untrusted data. Never auto-runs commands or applies diffs.
- **Web hardening:** `default-src 'self'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Origin` validation, `256 KiB` body limit, and `textContent`-only DOM rendering.
