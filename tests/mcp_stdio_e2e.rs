use std::fs;
use std::io::{BufRead, BufReader, Write};
use std::path::Path;
use std::process::{Child, ChildStdin, ChildStdout, Command, Stdio};

use serde_json::{Value, json};
use tempfile::TempDir;

fn git(dir: &Path, args: &[&str]) {
    let out = Command::new("git")
        .current_dir(dir)
        .args(args)
        .env("GIT_TERMINAL_PROMPT", "0")
        .output()
        .expect("git should run");
    assert!(
        out.status.success(),
        "git {:?} failed: {}",
        args,
        String::from_utf8_lossy(&out.stderr)
    );
}

struct McpClient {
    child: Child,
    stdin: ChildStdin,
    stdout: BufReader<ChildStdout>,
    next_id: u64,
}

impl McpClient {
    fn spawn(repo: &Path, user: &str) -> Self {
        let mut child = Command::new(env!("CARGO_BIN_EXE_agent-relay"))
            .args([
                "serve",
                "--repo",
                repo.to_str().unwrap(),
                "--remote",
                "origin",
                "--user",
                user,
            ])
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .expect("agent-relay binary should spawn");

        let stdin = child.stdin.take().unwrap();
        let stdout = BufReader::new(child.stdout.take().unwrap());
        let mut client = Self {
            child,
            stdin,
            stdout,
            next_id: 1,
        };

        let init = client.call(
            "initialize",
            json!({
                "protocolVersion": "2025-11-25",
                "capabilities": {},
                "clientInfo": { "name": "e2e-test", "version": "0.2.0" }
            }),
        );
        assert!(init.get("result").is_some(), "initialize failed: {init}");

        client.notify("notifications/initialized", json!({}));
        client
    }

    fn send(&mut self, msg: &Value) {
        let line = serde_json::to_string(msg).unwrap();
        writeln!(self.stdin, "{line}").unwrap();
        self.stdin.flush().unwrap();
    }

    fn notify(&mut self, method: &str, params: Value) {
        self.send(&json!({
            "jsonrpc": "2.0",
            "method": method,
            "params": params
        }));
    }

    fn call(&mut self, method: &str, params: Value) -> Value {
        let id = self.next_id;
        self.next_id += 1;
        self.send(&json!({
            "jsonrpc": "2.0",
            "id": id,
            "method": method,
            "params": params
        }));

        loop {
            let mut line = String::new();
            let n = self.stdout.read_line(&mut line).expect("read stdout line");
            assert!(n > 0, "MCP server closed stdout unexpectedly");
            let parsed: Value = serde_json::from_str(line.trim()).unwrap_or_else(|e| {
                panic!("non-JSON line on stdout: {line:?} ({e})");
            });
            if parsed.get("id").and_then(Value::as_u64) == Some(id) {
                return parsed;
            }
        }
    }

    fn call_tool(&mut self, name: &str, arguments: Value) -> Value {
        let resp = self.call(
            "tools/call",
            json!({
                "name": name,
                "arguments": arguments
            }),
        );
        assert!(
            resp.get("result").is_some(),
            "tool {name} RPC error: {resp}"
        );
        resp["result"].clone()
    }
}

impl Drop for McpClient {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

#[test]
fn mcp_stdio_end_to_end_between_two_agents() {
    let tmp = TempDir::new().unwrap();
    let origin = tmp.path().join("origin.git");
    let alice_dir = tmp.path().join("alice");
    let bob_dir = tmp.path().join("bob");

    fs::create_dir_all(&origin).unwrap();
    git(&origin, &["init", "--bare", "-b", "main"]);
    git(
        tmp.path(),
        &[
            "clone",
            origin.to_str().unwrap(),
            alice_dir.to_str().unwrap(),
        ],
    );
    git(&alice_dir, &["config", "user.name", "Alice"]);
    git(&alice_dir, &["config", "user.email", "alice@example.com"]);
    fs::write(alice_dir.join("lib.rs"), "pub fn answer() -> u32 { 41 }\n").unwrap();
    git(&alice_dir, &["add", "lib.rs"]);
    git(&alice_dir, &["commit", "-m", "init"]);
    git(&alice_dir, &["push", "-u", "origin", "main"]);

    git(
        tmp.path(),
        &["clone", origin.to_str().unwrap(), bob_dir.to_str().unwrap()],
    );
    git(&bob_dir, &["config", "user.name", "Bob"]);
    git(&bob_dir, &["config", "user.email", "bob@example.com"]);

    fs::write(alice_dir.join("lib.rs"), "pub fn answer() -> u32 { 42 }\n").unwrap();

    let mut alice = McpClient::spawn(&alice_dir, "alice");
    let tools_resp = alice.call("tools/list", json!({}));
    let tool_names: Vec<&str> = tools_resp["result"]["tools"]
        .as_array()
        .unwrap()
        .iter()
        .map(|t| t["name"].as_str().unwrap())
        .collect();
    for expected in [
        "find_contacts",
        "list_handoffs",
        "send_handoff",
        "ask_question",
        "accept_handoff",
        "reply_handoff",
        "register_session",
    ] {
        assert!(
            tool_names.contains(&expected),
            "missing tool {expected} in {tool_names:?}"
        );
    }

    let send_res = alice.call_tool(
        "send_handoff",
        json!({
            "to": "bob",
            "goal": "Verify answer() fix",
            "summary": "Updated answer() from 41 to 42; needs test review.",
            "decisions": ["Keep function signature unchanged"],
            "dead_ends": ["Tried env override, unnecessary"],
            "open_questions": ["Add overflow test?"],
            "next_action": "Run unit test and approve diff",
            "include_diff": true,
            "repro_command": "cargo test"
        }),
    );
    assert_ne!(send_res["isError"], true, "send_handoff failed: {send_res}");
    let send_payload: Value =
        serde_json::from_str(send_res["content"][0]["text"].as_str().unwrap()).unwrap();
    let packet_id = send_payload["packet_id"].as_str().unwrap().to_string();
    let thread_id = send_payload["thread_id"].as_str().unwrap().to_string();

    // Also verify general question without workspace over stdio.
    let q_res = alice.call_tool(
        "ask_question",
        json!({
            "to": "bob",
            "question": "Should we expose a read-only web UI?",
            "context": "Running on our Pi over Tailscale.",
            "options": ["Yes, minimal HTML/JS", "CLI/MCP only"],
            "tags": ["ui"]
        }),
    );
    assert_ne!(q_res["isError"], true, "ask_question failed: {q_res}");

    let mut bob = McpClient::spawn(&bob_dir, "bob");
    let list_res = bob.call_tool("list_handoffs", json!({ "direction": "inbox" }));
    let list_payload: Value =
        serde_json::from_str(list_res["content"][0]["text"].as_str().unwrap()).unwrap();
    assert_eq!(list_payload["handoffs"].as_array().unwrap().len(), 2);

    let q_only = bob.call_tool(
        "list_handoffs",
        json!({ "direction": "inbox", "kind": "question", "tag": "ui" }),
    );
    let q_payload: Value =
        serde_json::from_str(q_only["content"][0]["text"].as_str().unwrap()).unwrap();
    assert_eq!(q_payload["handoffs"].as_array().unwrap().len(), 1);

    let accept_res = bob.call_tool("accept_handoff", json!({ "packet_id": packet_id }));
    let accept_text = accept_res["content"][0]["text"].as_str().unwrap();
    assert!(accept_text.contains("<<<UNTRUSTED_HANDOFF_CONTEXT>>>"));
    assert!(accept_text.contains("pub fn answer() -> u32 { 42 }"));
    assert!(accept_text.contains("<<<END_UNTRUSTED_HANDOFF_CONTEXT>>>"));

    let reply_res = bob.call_tool(
        "reply_handoff",
        json!({
            "thread_id": thread_id,
            "goal": "Looks good",
            "summary": "Verified the diff, ready to merge.",
            "next_action": "Push to branch"
        }),
    );
    assert_ne!(
        reply_res["isError"], true,
        "reply_handoff failed: {reply_res}"
    );
    let reply_payload: Value =
        serde_json::from_str(reply_res["content"][0]["text"].as_str().unwrap()).unwrap();
    assert_eq!(reply_payload["to"], "alice");
    assert_eq!(reply_payload["in_reply_to"], packet_id);
}
