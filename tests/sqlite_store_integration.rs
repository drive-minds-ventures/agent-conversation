use agent_relay::model::{
    Direction, HandoffEnvelope, HandoffEvent, HandoffStatus, ListFilter, PacketKind, RelayError,
    RelayId, SCHEMA_VERSION, SessionPresence, new_id, now_rfc3339,
};
use agent_relay::store::{RelayStore, SqliteStore};
use tempfile::TempDir;

#[tokio::test]
async fn user_token_lifecycle_hashes_tokens_and_handles_rotate_revoke() {
    let tmp = TempDir::new().unwrap();
    let db_path = tmp.path().join("relay.db");
    let store = SqliteStore::open(&db_path).unwrap();

    let (alice, alice_tok) = store
        .add_user(
            "alice",
            "Alice Chen",
            Some("alice@example.com".into()),
            vec!["ac".into()],
        )
        .unwrap();
    assert!(alice_tok.starts_with("ar_"));
    assert_eq!(
        store.authenticate_token(&alice_tok).unwrap(),
        Some(alice.handle.clone())
    );
    assert_eq!(store.authenticate_token("ar_wrong").unwrap(), None);

    // Ensure plaintext token never appears inside SQLite database bytes.
    let raw_bytes = std::fs::read(&db_path).unwrap();
    assert!(
        !raw_bytes
            .windows(alice_tok.len())
            .any(|w| w == alice_tok.as_bytes()),
        "plaintext token must never be persisted in sqlite"
    );

    // Duplicate handle rejected.
    assert!(store.add_user("alice", "Duplicate", None, vec![]).is_err());

    // Rotate invalidates old token and activates new token.
    let new_tok = store.rotate_user_token("alice").unwrap();
    assert_ne!(new_tok, alice_tok);
    assert_eq!(store.authenticate_token(&alice_tok).unwrap(), None);
    assert_eq!(
        store.authenticate_token(&new_tok).unwrap(),
        Some(alice.handle.clone())
    );

    // Revoke blocks authentication.
    store.revoke_user("alice").unwrap();
    assert_eq!(store.authenticate_token(&new_tok).unwrap(), None);

    let users = store.list_users().unwrap();
    assert_eq!(users.len(), 1);
    assert!(users[0].revoked);
}

#[tokio::test]
async fn repoless_question_flow_strict_idor_and_session_expiry() {
    let tmp = TempDir::new().unwrap();
    let store = SqliteStore::open(&tmp.path().join("relay.db")).unwrap();

    let (alice, _) = store.add_user("alice", "Alice", None, vec![]).unwrap();
    let (bob, _) = store
        .add_user("bob", "Bob", None, vec!["bobby".into()])
        .unwrap();
    let (charlie, _) = store.add_user("charlie", "Charlie", None, vec![]).unwrap();

    // Register active session for Alice.
    let session = SessionPresence {
        handle: alice.handle.clone(),
        session_key: RelayId::parse("cursor-main").unwrap(),
        agent_name: "cursor".to_string(),
        topic: "oauth redesign".to_string(),
        repo: None,
        branch: None,
        updated_at: now_rfc3339(),
    };
    store
        .register_session(&alice.handle, &session)
        .await
        .unwrap();
    let found = store.find_contacts("alice").await.unwrap();
    assert_eq!(found.len(), 1);
    assert_eq!(found[0].active_sessions.len(), 1);
    assert_eq!(found[0].active_sessions[0].topic, "oauth redesign");

    // Alice sends a repo-less general question to Bob.
    let thread_id = new_id();
    let q = HandoffEnvelope {
        schema_version: SCHEMA_VERSION,
        kind: PacketKind::Question,
        id: new_id(),
        thread_id: thread_id.clone(),
        in_reply_to: None,
        from: alice.handle.clone(),
        to: bob.handle.clone(),
        created_at: now_rfc3339(),
        goal: "Should we use SQLite WAL or Postgres?".to_string(),
        summary: "Building for 5-10 friends on a Raspberry Pi first.".to_string(),
        tags: vec![RelayId::parse("architecture").unwrap()],
        decisions: vec![],
        dead_ends: vec![],
        open_questions: vec!["WAL backup strategy?".to_string()],
        next_action: None,
        workspace: None,
    };
    store.put_packet(&alice.handle, &q).await.unwrap();

    // Spoofed `from` rejected.
    let mut spoof = q.clone();
    spoof.id = new_id();
    assert!(matches!(
        store.put_packet(&charlie.handle, &spoof).await,
        Err(RelayError::Forbidden(_))
    ));

    // Bob filters by kind=question and tag=architecture.
    let bob_inbox = store
        .list_packets(
            &bob.handle,
            ListFilter {
                direction: Direction::Inbox,
                kind: Some(PacketKind::Question),
                tag: Some(RelayId::parse("architecture").unwrap()),
                ..Default::default()
            },
        )
        .await
        .unwrap();
    assert_eq!(bob_inbox.packets.len(), 1);
    assert_eq!(bob_inbox.packets[0].envelope.id, q.id);

    // Charlie (non-participant) cannot see, read, accept, or reply to Alice<->Bob's thread.
    let charlie_all = store
        .list_packets(
            &charlie.handle,
            ListFilter {
                direction: Direction::All,
                ..Default::default()
            },
        )
        .await
        .unwrap();
    assert!(charlie_all.packets.is_empty());
    assert!(matches!(
        store.get_packet(&charlie.handle, &q.id).await,
        Err(RelayError::NotFound(_))
    ));

    let bad_evt = HandoffEvent {
        schema_version: SCHEMA_VERSION,
        id: new_id(),
        packet_id: q.id.clone(),
        actor: charlie.handle.clone(),
        status: HandoffStatus::Accepted,
        created_at: now_rfc3339(),
    };
    assert!(matches!(
        store.put_event(&charlie.handle, &bad_evt).await,
        Err(RelayError::NotFound(_))
    ));

    let bad_reply = HandoffEnvelope {
        id: new_id(),
        in_reply_to: Some(q.id.clone()),
        from: charlie.handle.clone(),
        to: alice.handle.clone(),
        ..q.clone()
    };
    assert!(matches!(
        store.put_packet(&charlie.handle, &bad_reply).await,
        Err(RelayError::NotFound(_))
    ));

    // Bob accepts and replies cleanly.
    let accept_evt = HandoffEvent {
        schema_version: SCHEMA_VERSION,
        id: new_id(),
        packet_id: q.id.clone(),
        actor: bob.handle.clone(),
        status: HandoffStatus::Accepted,
        created_at: now_rfc3339(),
    };
    store.put_event(&bob.handle, &accept_evt).await.unwrap();
    let accepted = store.get_packet(&alice.handle, &q.id).await.unwrap();
    assert_eq!(accepted.packet.status, HandoffStatus::Accepted);

    let reply = HandoffEnvelope {
        id: new_id(),
        in_reply_to: Some(q.id.clone()),
        from: bob.handle.clone(),
        to: alice.handle.clone(),
        goal: "Start with SQLite WAL".to_string(),
        summary: "Zero ops on Pi; use sqlite3 .backup nightly.".to_string(),
        ..q
    };
    store.put_packet(&bob.handle, &reply).await.unwrap();

    // Expired session is pruned from find_contacts.
    store.set_session_expiry_for_test(&alice.handle, 1).unwrap();
    let after_expire = store.find_contacts("alice").await.unwrap();
    assert!(after_expire[0].active_sessions.is_empty());
}
