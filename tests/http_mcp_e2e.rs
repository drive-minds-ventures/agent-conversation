use std::collections::HashMap;
use std::net::SocketAddr;

use agent_relay::http::build_router;
use agent_relay::store::SqliteStore;
use serde_json::{Value, json};
use tempfile::TempDir;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio_util::sync::CancellationToken;

struct HttpResp {
    status: u16,
    headers: HashMap<String, String>,
    body: String,
}

async fn http_req(
    addr: SocketAddr,
    method: &str,
    path: &str,
    extra_headers: &[(&str, &str)],
    body: Option<&str>,
) -> HttpResp {
    let mut stream = TcpStream::connect(addr).await.unwrap();
    let payload = body.unwrap_or("");
    let mut req = format!("{method} {path} HTTP/1.1\r\nHost: {addr}\r\nConnection: close\r\n");
    for (k, v) in extra_headers {
        req.push_str(&format!("{k}: {v}\r\n"));
    }
    if body.is_some() {
        req.push_str(&format!(
            "Content-Type: application/json\r\nContent-Length: {}\r\n",
            payload.len()
        ));
    }
    req.push_str("\r\n");
    req.push_str(payload);
    stream.write_all(req.as_bytes()).await.unwrap();

    let mut raw = Vec::new();
    stream.read_to_end(&mut raw).await.unwrap();
    let text = String::from_utf8_lossy(&raw);
    let (head, raw_body) = text.split_once("\r\n\r\n").unwrap();
    let mut lines = head.lines();
    let status_line = lines.next().unwrap();
    let status: u16 = status_line
        .split_whitespace()
        .nth(1)
        .unwrap()
        .parse()
        .unwrap();

    let mut headers = HashMap::new();
    for line in lines {
        if let Some((k, v)) = line.split_once(':') {
            headers.insert(k.trim().to_ascii_lowercase(), v.trim().to_string());
        }
    }

    let body = if headers
        .get("transfer-encoding")
        .is_some_and(|v| v.contains("chunked"))
    {
        decode_chunked(raw_body)
    } else {
        raw_body.to_string()
    };

    HttpResp {
        status,
        headers,
        body,
    }
}

fn decode_chunked(input: &str) -> String {
    let mut rest = input;
    let mut out = String::new();
    while let Some((size_line, after)) = rest.split_once("\r\n") {
        let Ok(size) = usize::from_str_radix(size_line.trim(), 16) else {
            break;
        };
        if size == 0 {
            break;
        }
        if after.len() < size {
            out.push_str(after);
            break;
        }
        out.push_str(&after[..size]);
        rest = after[size..].strip_prefix("\r\n").unwrap_or(&after[size..]);
    }
    out
}

fn parse_mcp_body(resp: &HttpResp) -> Value {
    let trimmed = resp.body.trim();
    if trimmed.starts_with('{') {
        return serde_json::from_str(trimmed).unwrap();
    }
    for line in trimmed.lines() {
        if let Some(data) = line.strip_prefix("data:") {
            let data = data.trim();
            if data.starts_with('{') {
                return serde_json::from_str(data).unwrap();
            }
        }
    }
    panic!(
        "could not parse MCP response (status {}): {}",
        resp.status, resp.body
    );
}

struct HttpMcpClient {
    addr: SocketAddr,
    token: String,
    session_id: Option<String>,
    next_id: u64,
}

impl HttpMcpClient {
    async fn connect(addr: SocketAddr, token: &str) -> Self {
        let mut c = Self {
            addr,
            token: token.to_string(),
            session_id: None,
            next_id: 1,
        };
        let init_body = json!({
            "jsonrpc": "2.0",
            "id": c.next_id,
            "method": "initialize",
            "params": {
                "protocolVersion": "2025-11-25",
                "capabilities": {},
                "clientInfo": { "name": "http-e2e", "version": "0.2.0" }
            }
        })
        .to_string();
        c.next_id += 1;

        let auth = format!("Bearer {}", c.token);
        let resp = http_req(
            c.addr,
            "POST",
            "/mcp",
            &[
                ("Authorization", &auth),
                ("Accept", "application/json, text/event-stream"),
            ],
            Some(&init_body),
        )
        .await;
        assert_eq!(resp.status, 200, "initialize failed: {}", resp.body);
        c.session_id = resp.headers.get("mcp-session-id").cloned();

        let notify_body = json!({
            "jsonrpc": "2.0",
            "method": "notifications/initialized",
            "params": {}
        })
        .to_string();
        let mut headers = vec![
            ("Authorization", auth.as_str()),
            ("Accept", "application/json, text/event-stream"),
        ];
        let sid_owned = c.session_id.clone();
        if let Some(ref sid) = sid_owned {
            headers.push(("Mcp-Session-Id", sid.as_str()));
        }
        let n_resp = http_req(c.addr, "POST", "/mcp", &headers, Some(&notify_body)).await;
        assert!(
            matches!(n_resp.status, 200 | 202 | 204),
            "initialized notify failed ({}): {}",
            n_resp.status,
            n_resp.body
        );
        c
    }

    async fn call(&mut self, method: &str, params: Value) -> Value {
        let id = self.next_id;
        self.next_id += 1;
        let body = json!({
            "jsonrpc": "2.0",
            "id": id,
            "method": method,
            "params": params
        })
        .to_string();
        let auth = format!("Bearer {}", self.token);
        let mut headers = vec![
            ("Authorization", auth.as_str()),
            ("Accept", "application/json, text/event-stream"),
        ];
        let sid_owned = self.session_id.clone();
        if let Some(ref sid) = sid_owned {
            headers.push(("Mcp-Session-Id", sid.as_str()));
        }
        let resp = http_req(self.addr, "POST", "/mcp", &headers, Some(&body)).await;
        assert_eq!(
            resp.status, 200,
            "MCP {method} HTTP {}: {}",
            resp.status, resp.body
        );
        parse_mcp_body(&resp)
    }

    async fn call_tool(&mut self, name: &str, arguments: Value) -> Value {
        let parsed = self
            .call(
                "tools/call",
                json!({ "name": name, "arguments": arguments }),
            )
            .await;
        assert!(
            parsed.get("result").is_some(),
            "tool {name} RPC error: {parsed}"
        );
        parsed["result"].clone()
    }
}

#[tokio::test]
async fn http_mcp_auth_origin_idor_web_inbox_and_repoless_questions() {
    let tmp = TempDir::new().unwrap();
    let store = SqliteStore::open(&tmp.path().join("relay.db")).unwrap();
    let (_, alice_tok) = store.add_user("alice", "Alice", None, vec![]).unwrap();
    let (_, bob_tok) = store.add_user("bob", "Bob", None, vec![]).unwrap();
    let (_, charlie_tok) = store.add_user("charlie", "Charlie", None, vec![]).unwrap();

    let ct = CancellationToken::new();
    let router = build_router(store, vec![], ct.clone());
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let server_task = tokio::spawn(async move {
        let _ = axum::serve(listener, router).await;
    });

    // 1. Public assets + security headers.
    for path in ["/healthz", "/", "/app.js", "/style.css"] {
        let r = http_req(addr, "GET", path, &[], None).await;
        assert_eq!(r.status, 200, "GET {path} failed");
        assert_eq!(
            r.headers.get("content-security-policy").map(String::as_str),
            Some("default-src 'self'; frame-ancestors 'none'")
        );
        assert_eq!(
            r.headers.get("x-frame-options").map(String::as_str),
            Some("DENY")
        );
    }

    // 2. Missing/bad token -> 401.
    assert_eq!(
        http_req(addr, "GET", "/api/handoffs", &[], None)
            .await
            .status,
        401
    );
    assert_eq!(
        http_req(
            addr,
            "GET",
            "/api/handoffs",
            &[("Authorization", "Bearer ar_bad")],
            None
        )
        .await
        .status,
        401
    );
    assert_eq!(
        http_req(addr, "POST", "/mcp", &[], Some("{}")).await.status,
        401
    );

    // 3. Disallowed Origin -> 403.
    let alice_auth = format!("Bearer {alice_tok}");
    assert_eq!(
        http_req(
            addr,
            "GET",
            "/api/me",
            &[
                ("Authorization", &alice_auth),
                ("Origin", "https://evil.example"),
            ],
            None,
        )
        .await
        .status,
        403
    );

    // 4. Alice connects over Streamable HTTP MCP, registers session, asks a repo-less question.
    let mut alice = HttpMcpClient::connect(addr, &alice_tok).await;
    let tools = alice.call("tools/list", json!({})).await;
    let tool_names: Vec<&str> = tools["result"]["tools"]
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
            "missing {expected} in {tool_names:?}"
        );
    }

    let reg = alice
        .call_tool(
            "register_session",
            json!({
                "agent_name": "cursor",
                "topic": "auth architecture"
            }),
        )
        .await;
    assert_ne!(reg["isError"], true, "register_session failed: {reg}");

    let q_res = alice
        .call_tool(
            "ask_question",
            json!({
                "to": "bob",
                "question": "Should we rotate tokens monthly?",
                "context": "Thinking about our Pi server defaults.",
                "options": ["Monthly", "Manual on leak"],
                "tags": ["auth", "security"]
            }),
        )
        .await;
    assert_ne!(q_res["isError"], true, "ask_question failed: {q_res}");
    let q_payload: Value =
        serde_json::from_str(q_res["content"][0]["text"].as_str().unwrap()).unwrap();
    let packet_id = q_payload["packet_id"].as_str().unwrap().to_string();
    let thread_id = q_payload["thread_id"].as_str().unwrap().to_string();

    // 5. Bob sees Alice's active session, filters question by kind/tag, accepts & replies.
    let mut bob = HttpMcpClient::connect(addr, &bob_tok).await;
    let contacts = bob
        .call_tool("find_contacts", json!({ "query": "alice" }))
        .await;
    let c_payload: Value =
        serde_json::from_str(contacts["content"][0]["text"].as_str().unwrap()).unwrap();
    assert_eq!(
        c_payload["contacts"][0]["active_sessions"][0]["topic"],
        "auth architecture"
    );

    let inbox = bob
        .call_tool(
            "list_handoffs",
            json!({ "direction": "inbox", "kind": "question", "tag": "auth" }),
        )
        .await;
    let inbox_payload: Value =
        serde_json::from_str(inbox["content"][0]["text"].as_str().unwrap()).unwrap();
    assert_eq!(inbox_payload["handoffs"].as_array().unwrap().len(), 1);
    assert_eq!(inbox_payload["handoffs"][0]["id"], packet_id);

    let accepted = bob
        .call_tool("accept_handoff", json!({ "packet_id": packet_id }))
        .await;
    let accepted_text = accepted["content"][0]["text"].as_str().unwrap();
    assert!(accepted_text.contains("Kind: question"));
    assert!(accepted_text.contains("<<<UNTRUSTED_HANDOFF_CONTEXT>>>"));

    let reply = bob
        .call_tool(
            "reply_handoff",
            json!({
                "thread_id": thread_id,
                "goal": "Manual rotation for friends",
                "summary": "Monthly rotation creates friction for 5 friends; rotate on device loss."
            }),
        )
        .await;
    assert_ne!(reply["isError"], true, "reply failed: {reply}");

    // Read-only Web Inbox API works for Bob.
    let bob_auth = format!("Bearer {bob_tok}");
    let bob_api = http_req(
        addr,
        "GET",
        &format!("/api/handoffs/{packet_id}"),
        &[("Authorization", &bob_auth)],
        None,
    )
    .await;
    assert_eq!(bob_api.status, 200);
    assert!(bob_api.body.contains("Should we rotate tokens monthly?"));

    // 6. Charlie cannot see, accept, reply, or read via Web API (IDOR blocked).
    let mut charlie = HttpMcpClient::connect(addr, &charlie_tok).await;
    let c_list = charlie
        .call_tool("list_handoffs", json!({ "direction": "all" }))
        .await;
    let c_list_p: Value =
        serde_json::from_str(c_list["content"][0]["text"].as_str().unwrap()).unwrap();
    assert!(c_list_p["handoffs"].as_array().unwrap().is_empty());

    let c_accept = charlie
        .call_tool("accept_handoff", json!({ "packet_id": packet_id }))
        .await;
    assert_eq!(c_accept["isError"], true);

    let c_reply = charlie
        .call_tool(
            "reply_handoff",
            json!({
                "thread_id": thread_id,
                "goal": "sneak",
                "summary": "trying to inject"
            }),
        )
        .await;
    assert_eq!(c_reply["isError"], true);

    let charlie_auth = format!("Bearer {charlie_tok}");
    assert_eq!(
        http_req(
            addr,
            "GET",
            &format!("/api/handoffs/{packet_id}"),
            &[("Authorization", &charlie_auth)],
            None,
        )
        .await
        .status,
        404
    );

    // 7. Secret scanner blocks fake key over HTTP and redacts when confirmed.
    let fake_key = ["sk-ant-", "api03-abcdefghijklmnop123456"].concat();
    let blocked = alice
        .call_tool(
            "ask_question",
            json!({
                "to": "bob",
                "question": "Check this key error",
                "context": format!("got error with {fake_key}")
            }),
        )
        .await;
    assert_eq!(blocked["isError"], true);

    let redacted = alice
        .call_tool(
            "ask_question",
            json!({
                "to": "bob",
                "question": "Check this key error",
                "context": format!("got error with {fake_key}"),
                "redact_secrets": true
            }),
        )
        .await;
    assert_ne!(redacted["isError"], true);
    let r_payload: Value =
        serde_json::from_str(redacted["content"][0]["text"].as_str().unwrap()).unwrap();
    let r_id = r_payload["packet_id"].as_str().unwrap();
    let r_detail = bob
        .call_tool("accept_handoff", json!({ "packet_id": r_id }))
        .await;
    let r_text = r_detail["content"][0]["text"].as_str().unwrap();
    assert!(!r_text.contains(&fake_key));
    assert!(r_text.contains("[REDACTED:anthropic_api_key]"));

    ct.cancel();
    server_task.abort();
}
