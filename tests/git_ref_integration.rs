use std::fs;
use std::path::Path;
use std::process::Command;

use agent_relay::model::{
    Direction, HandoffEnvelope, HandoffEvent, HandoffStatus, ListFilter, PacketKind, RelayError,
    RelayId, SCHEMA_VERSION, new_id, now_rfc3339,
};
use agent_relay::scrub::scrub_envelope;
use agent_relay::store::{GitRefStore, RelayStore};
use tempfile::TempDir;

fn git(dir: &Path, args: &[&str]) -> String {
    let out = Command::new("git")
        .current_dir(dir)
        .args(args)
        .env("GIT_TERMINAL_PROMPT", "0")
        .output()
        .expect("git command should spawn");
    assert!(
        out.status.success(),
        "git {:?} failed in {:?}: {}",
        args,
        dir,
        String::from_utf8_lossy(&out.stderr)
    );
    String::from_utf8_lossy(&out.stdout).trim().to_string()
}

struct TwoDevFixture {
    _tmp: TempDir,
    _origin: std::path::PathBuf,
    alice_dir: std::path::PathBuf,
    bob_dir: std::path::PathBuf,
    alice: GitRefStore,
    bob: GitRefStore,
    alice_id: RelayId,
    bob_id: RelayId,
}

async fn setup_two_devs() -> TwoDevFixture {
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
    git(&alice_dir, &["config", "user.name", "Alice Dev"]);
    git(&alice_dir, &["config", "user.email", "alice@example.com"]);
    fs::write(
        alice_dir.join("app.rs"),
        "fn main() { println!(\"v1\"); }\n",
    )
    .unwrap();
    git(&alice_dir, &["add", "app.rs"]);
    git(&alice_dir, &["commit", "-m", "initial commit"]);
    git(&alice_dir, &["push", "-u", "origin", "main"]);

    git(
        tmp.path(),
        &["clone", origin.to_str().unwrap(), bob_dir.to_str().unwrap()],
    );
    git(&bob_dir, &["config", "user.name", "Bob Engineer"]);
    git(&bob_dir, &["config", "user.email", "bob@example.com"]);

    let alice_id = RelayId::parse("alice").unwrap();
    let bob_id = RelayId::parse("bob").unwrap();
    let alice = GitRefStore::discover(
        Some(&alice_dir),
        Some("origin".to_string()),
        Some(alice_id.clone()),
    )
    .await
    .unwrap();
    let bob = GitRefStore::discover(
        Some(&bob_dir),
        Some("origin".to_string()),
        Some(bob_id.clone()),
    )
    .await
    .unwrap();

    TwoDevFixture {
        _tmp: tmp,
        _origin: origin,
        alice_dir,
        bob_dir,
        alice,
        bob,
        alice_id,
        bob_id,
    }
}

fn make_packet(
    from: &str,
    to: &str,
    thread_id: RelayId,
    in_reply_to: Option<RelayId>,
    goal: &str,
    workspace: Option<agent_relay::model::WorkspaceRef>,
) -> HandoffEnvelope {
    HandoffEnvelope {
        schema_version: SCHEMA_VERSION,
        kind: PacketKind::Handoff,
        id: new_id(),
        thread_id,
        in_reply_to,
        from: RelayId::parse(from).unwrap(),
        to: RelayId::parse(to).unwrap(),
        created_at: now_rfc3339(),
        goal: goal.to_string(),
        summary: "Detailed context summary.".to_string(),
        tags: vec![],
        decisions: vec!["Use hidden refs".to_string()],
        dead_ends: vec!["Avoid branch PR noise".to_string()],
        open_questions: vec!["Confirm retry timeout".to_string()],
        next_action: Some("Pick up and verify".to_string()),
        workspace,
    }
}

#[tokio::test]
async fn empty_remote_lists_empty_without_sync_warning() {
    let f = setup_two_devs().await;
    let res = f
        .bob
        .list_packets(
            &f.bob_id,
            ListFilter {
                direction: Direction::Inbox,
                ..Default::default()
            },
        )
        .await
        .unwrap();
    assert!(res.packets.is_empty());
    assert!(res.sync_warning.is_none());
}

#[tokio::test]
async fn contacts_merge_git_log_and_contacts_json() {
    let f = setup_two_devs().await;
    let relay_dir = f.alice_dir.join(".relay");
    fs::create_dir_all(&relay_dir).unwrap();
    fs::write(
        relay_dir.join("contacts.json"),
        r#"[
            {"handle": "bobby", "name": "Bob Engineer", "email": "bob@example.com", "aliases": ["rob"]}
        ]"#,
    )
    .unwrap();

    let found_alias = f.alice.find_contacts("rob").await.unwrap();
    assert_eq!(found_alias.len(), 1);
    assert_eq!(found_alias[0].handle.as_str(), "bobby");
    assert_eq!(found_alias[0].source, "contacts.json");

    let found_author = f.alice.find_contacts("alice").await.unwrap();
    assert_eq!(found_author.len(), 1);
    assert_eq!(found_author[0].source, "git-log");
}

#[tokio::test]
async fn full_handoff_roundtrip_leaves_worktrees_and_branches_clean() {
    let f = setup_two_devs().await;

    let edited = "fn main() { println!(\"v2-wip\"); }\n";
    fs::write(f.alice_dir.join("app.rs"), edited).unwrap();
    let status_before = git(&f.alice_dir, &["status", "--porcelain"]);
    let head_before = git(&f.alice_dir, &["rev-parse", "HEAD"]);

    let ws = f.alice.capture_workspace(true).await.unwrap().unwrap();
    assert!(ws.diff.as_deref().unwrap().contains("v2-wip"));

    let thread_id = new_id();
    let pkt = make_packet(
        "alice",
        "bob",
        thread_id.clone(),
        None,
        "Finish v2 print",
        Some(ws),
    );
    f.alice.put_packet(&f.alice_id, &pkt).await.unwrap();

    assert_eq!(git(&f.alice_dir, &["status", "--porcelain"]), status_before);
    assert_eq!(git(&f.alice_dir, &["rev-parse", "HEAD"]), head_before);
    assert_eq!(
        fs::read_to_string(f.alice_dir.join("app.rs")).unwrap(),
        edited
    );
    assert!(!git(&f.alice_dir, &["branch", "-a"]).contains("agent-relay"));

    let inbox = f
        .bob
        .list_packets(
            &f.bob_id,
            ListFilter {
                direction: Direction::Inbox,
                status: Some(HandoffStatus::Open),
                ..Default::default()
            },
        )
        .await
        .unwrap();
    assert!(inbox.sync_warning.is_none());
    assert_eq!(inbox.packets.len(), 1);
    assert_eq!(inbox.packets[0].envelope.id, pkt.id);
    assert!(!git(&f.bob_dir, &["branch", "-a"]).contains("agent-relay"));

    let fetched = f.bob.get_packet(&f.bob_id, &pkt.id).await.unwrap();
    let alignment = f
        .bob
        .check_alignment(fetched.packet.envelope.workspace.as_ref().unwrap())
        .await
        .unwrap()
        .unwrap();
    assert!(alignment.repo_matches);
    assert!(alignment.branch_matches);
    assert!(alignment.sha_matches);

    let accept_evt = HandoffEvent {
        schema_version: SCHEMA_VERSION,
        id: new_id(),
        packet_id: pkt.id.clone(),
        actor: f.bob_id.clone(),
        status: HandoffStatus::Accepted,
        created_at: now_rfc3339(),
    };
    f.bob.put_event(&f.bob_id, &accept_evt).await.unwrap();

    let after_accept = f.alice.get_packet(&f.alice_id, &pkt.id).await.unwrap();
    assert_eq!(after_accept.packet.status, HandoffStatus::Accepted);

    let bob_ws = f.bob.capture_workspace(false).await.unwrap();
    let alice_ws = f.alice.capture_workspace(false).await.unwrap();
    let bob_reply = make_packet(
        "bob",
        "alice",
        thread_id.clone(),
        Some(pkt.id.clone()),
        "Reply from Bob",
        bob_ws,
    );
    let alice_reply = make_packet(
        "alice",
        "bob",
        thread_id.clone(),
        Some(pkt.id.clone()),
        "Concurrent follow-up from Alice",
        alice_ws,
    );
    f.bob.put_packet(&f.bob_id, &bob_reply).await.unwrap();
    f.alice.put_packet(&f.alice_id, &alice_reply).await.unwrap();

    let thread = f
        .bob
        .list_packets(
            &f.bob_id,
            ListFilter {
                direction: Direction::All,
                thread_id: Some(thread_id),
                limit: 10,
                ..Default::default()
            },
        )
        .await
        .unwrap();
    assert_eq!(thread.packets.len(), 3);
}

#[tokio::test]
async fn secret_scanner_blocks_uncommitted_diff_and_push_failure_cleans_local_ref() {
    let f = setup_two_devs().await;
    let fake_token = ["ghp_", "abcdefghijklmnopqrstuvwxyz123456"].concat();
    fs::write(
        f.alice_dir.join("app.rs"),
        format!("let tok = \"{fake_token}\";\n"),
    )
    .unwrap();

    let ws = f.alice.capture_workspace(true).await.unwrap();
    let mut pkt = make_packet("alice", "bob", new_id(), None, "Share bug", ws);
    assert!(matches!(
        scrub_envelope(&mut pkt, false),
        Err(RelayError::SecretDetected {
            field: "workspace.diff",
            rule: "github_token"
        })
    ));

    let findings = scrub_envelope(&mut pkt, true).unwrap();
    assert!(!findings.is_empty());
    assert!(
        !pkt.workspace
            .as_ref()
            .unwrap()
            .diff
            .as_deref()
            .unwrap()
            .contains(&fake_token)
    );

    git(
        &f.alice_dir,
        &["remote", "add", "broken", "/nonexistent/path/to/repo.git"],
    );
    let broken_store = GitRefStore::discover(
        Some(&f.alice_dir),
        Some("broken".to_string()),
        Some(f.alice_id.clone()),
    )
    .await
    .unwrap();
    assert!(broken_store.put_packet(&f.alice_id, &pkt).await.is_err());
    assert!(
        git(&f.alice_dir, &["for-each-ref", "refs/agent-relay/packets"]).is_empty(),
        "local ref should be deleted when push fails"
    );
}
