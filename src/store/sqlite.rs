use std::path::Path;
use std::sync::{Arc, Mutex};

use rusqlite::{Connection, OptionalExtension, params};
use sha2::{Digest, Sha256};
use subtle::ConstantTimeEq;

use crate::model::{
    Contact, Direction, DoctorReport, HandoffEnvelope, HandoffEvent, HandoffStatus, ListFilter,
    MAX_DIFF_BYTES, PacketKind, PacketWithStatus, RelayError, RelayId, SessionPresence, UserRecord,
    WorkspaceAlignment, WorkspaceRef, normalize_handle, now_rfc3339, now_unix_secs,
};
use crate::store::{GetResult, ListResult, RelayStore};

const SESSION_TTL_SECS: u64 = 2 * 60 * 60;

#[derive(Clone)]
pub struct SqliteStore {
    conn: Arc<Mutex<Connection>>,
}

impl SqliteStore {
    pub fn open(path: &Path) -> Result<Self, RelayError> {
        if let Some(parent) = path.parent()
            && !parent.as_os_str().is_empty()
        {
            std::fs::create_dir_all(parent)?;
        }
        let conn = Connection::open(path).map_err(|e| RelayError::Storage(e.to_string()))?;
        conn.execute_batch(
            "PRAGMA journal_mode = WAL;
             PRAGMA foreign_keys = ON;
             PRAGMA busy_timeout = 5000;

             CREATE TABLE IF NOT EXISTS users (
                 handle TEXT PRIMARY KEY,
                 name TEXT NOT NULL,
                 email TEXT,
                 aliases_json TEXT NOT NULL DEFAULT '[]',
                 token_hash BLOB NOT NULL,
                 revoked INTEGER NOT NULL DEFAULT 0,
                 created_at TEXT NOT NULL
             );

             CREATE TABLE IF NOT EXISTS packets (
                 id TEXT PRIMARY KEY,
                 thread_id TEXT NOT NULL,
                 kind TEXT NOT NULL,
                 in_reply_to TEXT,
                 from_user TEXT NOT NULL REFERENCES users(handle),
                 to_user TEXT NOT NULL REFERENCES users(handle),
                 status TEXT NOT NULL,
                 created_at TEXT NOT NULL,
                 envelope_json TEXT NOT NULL
             );
             CREATE INDEX IF NOT EXISTS idx_packets_thread ON packets(thread_id, id);
             CREATE INDEX IF NOT EXISTS idx_packets_to ON packets(to_user, id);
             CREATE INDEX IF NOT EXISTS idx_packets_from ON packets(from_user, id);

             CREATE TABLE IF NOT EXISTS events (
                 id TEXT PRIMARY KEY,
                 packet_id TEXT NOT NULL REFERENCES packets(id),
                 actor TEXT NOT NULL REFERENCES users(handle),
                 status TEXT NOT NULL,
                 created_at TEXT NOT NULL,
                 event_json TEXT NOT NULL
             );
             CREATE INDEX IF NOT EXISTS idx_events_packet ON events(packet_id, id);

             CREATE TABLE IF NOT EXISTS sessions (
                 handle TEXT NOT NULL REFERENCES users(handle),
                 session_key TEXT NOT NULL,
                 agent_name TEXT NOT NULL,
                 topic TEXT NOT NULL,
                 repo TEXT,
                 branch TEXT,
                 updated_at TEXT NOT NULL,
                 expires_at_epoch INTEGER NOT NULL,
                 PRIMARY KEY (handle, session_key)
             );",
        )
        .map_err(|e| RelayError::Storage(e.to_string()))?;

        Ok(Self {
            conn: Arc::new(Mutex::new(conn)),
        })
    }

    fn lock(&self) -> Result<std::sync::MutexGuard<'_, Connection>, RelayError> {
        self.conn
            .lock()
            .map_err(|_| RelayError::Storage("sqlite mutex poisoned".to_string()))
    }

    pub fn add_user(
        &self,
        raw_handle: &str,
        name: &str,
        email: Option<String>,
        aliases: Vec<String>,
    ) -> Result<(UserRecord, String), RelayError> {
        let handle = normalize_handle(raw_handle)?;
        let name = name.trim();
        if name.is_empty() {
            return Err(RelayError::InvalidInput(
                "user name cannot be empty".to_string(),
            ));
        }
        let token = generate_token()?;
        let token_hash = hash_token(&token);
        let created_at = now_rfc3339();
        let email = email
            .map(|e| e.trim().to_ascii_lowercase())
            .filter(|e| !e.is_empty());
        let aliases: Vec<String> = aliases
            .into_iter()
            .map(|a| a.trim().to_string())
            .filter(|a| !a.is_empty())
            .collect();
        let aliases_json = serde_json::to_string(&aliases)?;

        let conn = self.lock()?;
        conn.execute(
            "INSERT INTO users (handle, name, email, aliases_json, token_hash, revoked, created_at)
             VALUES (?1, ?2, ?3, ?4, ?5, 0, ?6)",
            params![
                handle.as_str(),
                name,
                email.as_deref(),
                aliases_json,
                token_hash.as_slice(),
                created_at
            ],
        )
        .map_err(|e| {
            if e.to_string().contains("UNIQUE constraint") {
                RelayError::InvalidInput(format!("user '@{handle}' already exists"))
            } else {
                RelayError::Storage(e.to_string())
            }
        })?;

        Ok((
            UserRecord {
                handle,
                name: name.to_string(),
                email,
                aliases,
                revoked: false,
                created_at,
            },
            token,
        ))
    }

    pub fn list_users(&self) -> Result<Vec<UserRecord>, RelayError> {
        let conn = self.lock()?;
        let mut stmt = conn
            .prepare(
                "SELECT handle, name, email, aliases_json, revoked, created_at
                 FROM users ORDER BY handle ASC",
            )
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let rows = stmt
            .query_map([], map_user_row)
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let mut out = Vec::new();
        for row in rows {
            out.push(row.map_err(|e| RelayError::Storage(e.to_string()))?);
        }
        Ok(out)
    }

    pub fn get_user(&self, handle: &RelayId) -> Result<UserRecord, RelayError> {
        let conn = self.lock()?;
        conn.query_row(
            "SELECT handle, name, email, aliases_json, revoked, created_at
             FROM users WHERE handle = ?1",
            params![handle.as_str()],
            map_user_row,
        )
        .optional()
        .map_err(|e| RelayError::Storage(e.to_string()))?
        .ok_or_else(|| RelayError::NotFound(format!("user '@{handle}'")))
    }

    pub fn rotate_user_token(&self, raw_handle: &str) -> Result<String, RelayError> {
        let handle = normalize_handle(raw_handle)?;
        let token = generate_token()?;
        let token_hash = hash_token(&token);
        let conn = self.lock()?;
        let updated = conn
            .execute(
                "UPDATE users SET token_hash = ?1, revoked = 0 WHERE handle = ?2",
                params![token_hash.as_slice(), handle.as_str()],
            )
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        if updated == 0 {
            return Err(RelayError::NotFound(format!("user '@{handle}'")));
        }
        Ok(token)
    }

    pub fn revoke_user(&self, raw_handle: &str) -> Result<(), RelayError> {
        let handle = normalize_handle(raw_handle)?;
        let conn = self.lock()?;
        let updated = conn
            .execute(
                "UPDATE users SET revoked = 1 WHERE handle = ?1",
                params![handle.as_str()],
            )
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        if updated == 0 {
            return Err(RelayError::NotFound(format!("user '@{handle}'")));
        }
        Ok(())
    }

    /// Authenticate a Bearer token using SHA-256 + constant-time comparison across all active users.
    pub fn authenticate_token(&self, token: &str) -> Result<Option<RelayId>, RelayError> {
        if token.is_empty() {
            return Ok(None);
        }
        let candidate = hash_token(token);
        let conn = self.lock()?;
        let mut stmt = conn
            .prepare("SELECT handle, token_hash FROM users WHERE revoked = 0")
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let rows = stmt
            .query_map([], |row| {
                let handle: String = row.get(0)?;
                let hash: Vec<u8> = row.get(1)?;
                Ok((handle, hash))
            })
            .map_err(|e| RelayError::Storage(e.to_string()))?;

        let mut matched: Option<RelayId> = None;
        for row in rows {
            let (handle_str, stored_hash) = row.map_err(|e| RelayError::Storage(e.to_string()))?;
            if stored_hash.len() == 32 && bool::from(candidate.as_slice().ct_eq(&stored_hash)) {
                matched = RelayId::parse(&handle_str).ok();
            }
        }
        Ok(matched)
    }

    pub fn list_active_sessions_for(
        &self,
        handle: &RelayId,
    ) -> Result<Vec<SessionPresence>, RelayError> {
        let now = now_unix_secs() as i64;
        let conn = self.lock()?;
        let mut stmt = conn
            .prepare(
                "SELECT handle, session_key, agent_name, topic, repo, branch, updated_at
                 FROM sessions
                 WHERE handle = ?1 AND expires_at_epoch > ?2
                 ORDER BY updated_at DESC",
            )
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let rows = stmt
            .query_map(params![handle.as_str(), now], map_session_row)
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let mut out = Vec::new();
        for row in rows {
            out.push(row.map_err(|e| RelayError::Storage(e.to_string()))?);
        }
        Ok(out)
    }

    pub fn set_session_expiry_for_test(
        &self,
        handle: &RelayId,
        expires_at_epoch: u64,
    ) -> Result<(), RelayError> {
        let conn = self.lock()?;
        conn.execute(
            "UPDATE sessions SET expires_at_epoch = ?1 WHERE handle = ?2",
            params![expires_at_epoch as i64, handle.as_str()],
        )
        .map_err(|e| RelayError::Storage(e.to_string()))?;
        Ok(())
    }

    fn load_events_for(
        conn: &Connection,
        packet_id: &str,
    ) -> Result<Vec<HandoffEvent>, RelayError> {
        let mut stmt = conn
            .prepare("SELECT event_json FROM events WHERE packet_id = ?1 ORDER BY id ASC")
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let rows = stmt
            .query_map(params![packet_id], |row| row.get::<_, String>(0))
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let mut events = Vec::new();
        for row in rows {
            let raw = row.map_err(|e| RelayError::Storage(e.to_string()))?;
            if let Ok(evt) = serde_json::from_str::<HandoffEvent>(&raw) {
                events.push(evt);
            }
        }
        Ok(events)
    }
}

impl RelayStore for SqliteStore {
    async fn current_user(&self) -> Result<RelayId, RelayError> {
        // HTTP mode must always derive caller identity from the verified Bearer token.
        Err(RelayError::Unauthorized)
    }

    async fn find_contacts(&self, query: &str) -> Result<Vec<Contact>, RelayError> {
        let now = now_unix_secs() as i64;
        let conn = self.lock()?;
        let _ = conn.execute(
            "DELETE FROM sessions WHERE expires_at_epoch <= ?1",
            params![now],
        );

        let mut u_stmt = conn
            .prepare(
                "SELECT handle, name, email, aliases_json, revoked, created_at
                 FROM users WHERE revoked = 0 ORDER BY handle ASC",
            )
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let users: Vec<UserRecord> = u_stmt
            .query_map([], map_user_row)
            .map_err(|e| RelayError::Storage(e.to_string()))?
            .collect::<Result<Vec<_>, _>>()
            .map_err(|e| RelayError::Storage(e.to_string()))?;

        let mut s_stmt = conn
            .prepare(
                "SELECT handle, session_key, agent_name, topic, repo, branch, updated_at
                 FROM sessions WHERE expires_at_epoch > ?1 ORDER BY updated_at DESC",
            )
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let sessions: Vec<SessionPresence> = s_stmt
            .query_map(params![now], map_session_row)
            .map_err(|e| RelayError::Storage(e.to_string()))?
            .collect::<Result<Vec<_>, _>>()
            .map_err(|e| RelayError::Storage(e.to_string()))?;

        let q = query.trim().trim_start_matches('@').to_ascii_lowercase();
        let mut exact = Vec::new();
        let mut partial = Vec::new();

        for u in users {
            let active_sessions: Vec<SessionPresence> = sessions
                .iter()
                .filter(|s| s.handle == u.handle)
                .cloned()
                .collect();
            let c = Contact {
                handle: u.handle,
                name: u.name,
                email: u.email,
                aliases: u.aliases,
                source: "server".to_string(),
                active_sessions,
            };
            if q.is_empty() {
                exact.push(c);
                continue;
            }
            let handle_match = c.handle.as_str() == q;
            let alias_exact = c.aliases.iter().any(|a| a.eq_ignore_ascii_case(&q));
            if handle_match || alias_exact {
                exact.push(c);
                continue;
            }
            let in_handle = c.handle.as_str().contains(&q);
            let in_name = c.name.to_ascii_lowercase().contains(&q);
            let in_email = c
                .email
                .as_deref()
                .is_some_and(|e| e.to_ascii_lowercase().contains(&q));
            let in_alias = c
                .aliases
                .iter()
                .any(|a| a.to_ascii_lowercase().contains(&q));
            if in_handle || in_name || in_email || in_alias {
                partial.push(c);
            }
        }
        exact.extend(partial);
        Ok(exact)
    }

    async fn capture_workspace(
        &self,
        _include_diff: bool,
    ) -> Result<Option<WorkspaceRef>, RelayError> {
        Ok(None)
    }

    async fn check_alignment(
        &self,
        _target: &WorkspaceRef,
    ) -> Result<Option<WorkspaceAlignment>, RelayError> {
        Ok(None)
    }

    async fn put_packet(&self, actor: &RelayId, env: &HandoffEnvelope) -> Result<(), RelayError> {
        if &env.from != actor {
            return Err(RelayError::Forbidden(
                "cannot send packet as another user".to_string(),
            ));
        }
        if let Some(ws) = &env.workspace
            && let Some(ref diff) = ws.diff
            && diff.len() > MAX_DIFF_BYTES
        {
            return Err(RelayError::DiffTooLarge(diff.len()));
        }
        let envelope_json = serde_json::to_string(env)?;
        let conn = self.lock()?;

        let recipient_active: Option<i64> = conn
            .query_row(
                "SELECT revoked FROM users WHERE handle = ?1",
                params![env.to.as_str()],
                |row| row.get(0),
            )
            .optional()
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        if recipient_active != Some(0) {
            return Err(RelayError::NotFound(format!("recipient '@{}'", env.to)));
        }

        // Strict 1:1 authorization on replies / appending to an existing thread.
        if env.in_reply_to.is_some() {
            let participant: Option<i64> = conn
                .query_row(
                    "SELECT 1 FROM packets
                     WHERE thread_id = ?1 AND (from_user = ?2 OR to_user = ?2)
                     LIMIT 1",
                    params![env.thread_id.as_str(), actor.as_str()],
                    |row| row.get(0),
                )
                .optional()
                .map_err(|e| RelayError::Storage(e.to_string()))?;
            if participant.is_none() {
                return Err(RelayError::NotFound(format!("thread '{}'", env.thread_id)));
            }
        }

        conn.execute(
            "INSERT INTO packets (id, thread_id, kind, in_reply_to, from_user, to_user, status, created_at, envelope_json)
             VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)",
            params![
                env.id.as_str(),
                env.thread_id.as_str(),
                env.kind.as_str(),
                env.in_reply_to.as_ref().map(RelayId::as_str),
                env.from.as_str(),
                env.to.as_str(),
                HandoffStatus::Open.as_str(),
                env.created_at,
                envelope_json
            ],
        )
        .map_err(|e| RelayError::Storage(e.to_string()))?;
        Ok(())
    }

    async fn put_event(&self, actor: &RelayId, evt: &HandoffEvent) -> Result<(), RelayError> {
        if &evt.actor != actor {
            return Err(RelayError::Forbidden(
                "cannot record event as another user".to_string(),
            ));
        }
        let event_json = serde_json::to_string(evt)?;
        let mut conn = self.lock()?;
        let tx = conn
            .transaction()
            .map_err(|e| RelayError::Storage(e.to_string()))?;

        let allowed: Option<i64> = tx
            .query_row(
                "SELECT 1 FROM packets
                 WHERE id = ?1 AND (from_user = ?2 OR to_user = ?2)",
                params![evt.packet_id.as_str(), actor.as_str()],
                |row| row.get(0),
            )
            .optional()
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        if allowed.is_none() {
            return Err(RelayError::NotFound(format!("packet '{}'", evt.packet_id)));
        }

        tx.execute(
            "INSERT INTO events (id, packet_id, actor, status, created_at, event_json)
             VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
            params![
                evt.id.as_str(),
                evt.packet_id.as_str(),
                evt.actor.as_str(),
                evt.status.as_str(),
                evt.created_at,
                event_json
            ],
        )
        .map_err(|e| RelayError::Storage(e.to_string()))?;

        tx.execute(
            "UPDATE packets SET status = ?1 WHERE id = ?2",
            params![evt.status.as_str(), evt.packet_id.as_str()],
        )
        .map_err(|e| RelayError::Storage(e.to_string()))?;

        tx.commit()
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        Ok(())
    }

    async fn list_packets(
        &self,
        actor: &RelayId,
        filter: ListFilter,
    ) -> Result<ListResult, RelayError> {
        let limit = if filter.limit == 0 {
            20
        } else {
            filter.limit.min(100)
        };
        let conn = self.lock()?;

        let mut sql = String::from("SELECT id, status, kind, envelope_json FROM packets WHERE ");
        let mut bind: Vec<rusqlite::types::Value> = Vec::new();
        match filter.direction {
            Direction::Inbox => {
                sql.push_str("to_user = ?");
                bind.push(actor.as_str().to_string().into());
            }
            Direction::Sent => {
                sql.push_str("from_user = ?");
                bind.push(actor.as_str().to_string().into());
            }
            Direction::All => {
                sql.push_str("(from_user = ? OR to_user = ?)");
                bind.push(actor.as_str().to_string().into());
                bind.push(actor.as_str().to_string().into());
            }
        }
        if let Some(status) = filter.status {
            sql.push_str(" AND status = ?");
            bind.push(status.as_str().to_string().into());
        }
        if let Some(kind) = filter.kind {
            sql.push_str(" AND kind = ?");
            bind.push(kind.as_str().to_string().into());
        }
        if let Some(ref tid) = filter.thread_id {
            sql.push_str(" AND thread_id = ?");
            bind.push(tid.as_str().to_string().into());
        }
        sql.push_str(" ORDER BY id DESC");

        let mut stmt = conn
            .prepare(&sql)
            .map_err(|e| RelayError::Storage(e.to_string()))?;
        let rows = stmt
            .query_map(rusqlite::params_from_iter(bind.iter()), |row| {
                Ok((
                    row.get::<_, String>(0)?,
                    row.get::<_, String>(1)?,
                    row.get::<_, String>(2)?,
                    row.get::<_, String>(3)?,
                ))
            })
            .map_err(|e| RelayError::Storage(e.to_string()))?;

        let mut packets = Vec::new();
        for row in rows {
            if packets.len() >= limit {
                break;
            }
            let (id, status_str, _kind_str, env_json) =
                row.map_err(|e| RelayError::Storage(e.to_string()))?;
            let env: HandoffEnvelope = serde_json::from_str(&env_json)?;
            if let Some(ref tag) = filter.tag
                && !env.tags.contains(tag)
            {
                continue;
            }
            let status = parse_status_str(&status_str);
            let events = Self::load_events_for(&conn, &id)?;
            packets.push(PacketWithStatus {
                envelope: env,
                status,
                events,
            });
        }

        Ok(ListResult {
            packets,
            sync_warning: None,
        })
    }

    async fn get_packet(&self, actor: &RelayId, id: &RelayId) -> Result<GetResult, RelayError> {
        let conn = self.lock()?;
        let row: Option<(String, String)> = conn
            .query_row(
                "SELECT status, envelope_json FROM packets
                 WHERE id = ?1 AND (from_user = ?2 OR to_user = ?2)",
                params![id.as_str(), actor.as_str()],
                |row| Ok((row.get(0)?, row.get(1)?)),
            )
            .optional()
            .map_err(|e| RelayError::Storage(e.to_string()))?;

        let Some((status_str, env_json)) = row else {
            return Err(RelayError::NotFound(format!("packet '{id}'")));
        };
        let env: HandoffEnvelope = serde_json::from_str(&env_json)?;
        let status = parse_status_str(&status_str);
        let events = Self::load_events_for(&conn, id.as_str())?;
        Ok(GetResult {
            packet: PacketWithStatus {
                envelope: env,
                status,
                events,
            },
            sync_warning: None,
        })
    }

    async fn register_session(
        &self,
        actor: &RelayId,
        session: &SessionPresence,
    ) -> Result<(), RelayError> {
        if &session.handle != actor {
            return Err(RelayError::Forbidden(
                "cannot register session for another user".to_string(),
            ));
        }
        let now = now_unix_secs() as i64;
        let expires = now + SESSION_TTL_SECS as i64;
        let conn = self.lock()?;
        let _ = conn.execute(
            "DELETE FROM sessions WHERE expires_at_epoch <= ?1",
            params![now],
        );
        conn.execute(
            "INSERT INTO sessions (handle, session_key, agent_name, topic, repo, branch, updated_at, expires_at_epoch)
             VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
             ON CONFLICT(handle, session_key) DO UPDATE SET
                 agent_name = excluded.agent_name,
                 topic = excluded.topic,
                 repo = excluded.repo,
                 branch = excluded.branch,
                 updated_at = excluded.updated_at,
                 expires_at_epoch = excluded.expires_at_epoch",
            params![
                session.handle.as_str(),
                session.session_key.as_str(),
                session.agent_name,
                session.topic,
                session.repo.as_deref(),
                session.branch.as_deref(),
                session.updated_at,
                expires
            ],
        )
        .map_err(|e| RelayError::Storage(e.to_string()))?;
        Ok(())
    }

    async fn doctor(&self) -> Result<DoctorReport, RelayError> {
        Ok(DoctorReport {
            healthy: true,
            git_version: "n/a (sqlite)".to_string(),
            repo_root: "n/a".to_string(),
            remote: "sqlite".to_string(),
            remote_url: "local".to_string(),
            remote_reachable: true,
            user: "http-auth".to_string(),
            local_relay_refs: 0,
            remote_relay_refs: 0,
            notes: vec!["sqlite mode active".to_string()],
        })
    }
}

fn generate_token() -> Result<String, RelayError> {
    let mut bytes = [0u8; 32];
    getrandom::fill(&mut bytes)
        .map_err(|e| RelayError::Storage(format!("failed to generate random token: {e}")))?;
    let mut out = String::with_capacity(3 + 64);
    out.push_str("ar_");
    for b in bytes {
        out.push_str(&format!("{b:02x}"));
    }
    Ok(out)
}

fn hash_token(token: &str) -> [u8; 32] {
    Sha256::digest(token.as_bytes()).into()
}

fn parse_status_str(raw: &str) -> HandoffStatus {
    match raw {
        "accepted" => HandoffStatus::Accepted,
        "closed" => HandoffStatus::Closed,
        _ => HandoffStatus::Open,
    }
}

#[allow(dead_code)]
fn _kind_from_str(raw: &str) -> PacketKind {
    match raw {
        "question" => PacketKind::Question,
        "note" => PacketKind::Note,
        _ => PacketKind::Handoff,
    }
}

fn map_user_row(row: &rusqlite::Row<'_>) -> rusqlite::Result<UserRecord> {
    let handle_str: String = row.get(0)?;
    let name: String = row.get(1)?;
    let email: Option<String> = row.get(2)?;
    let aliases_json: String = row.get(3)?;
    let revoked_int: i64 = row.get(4)?;
    let created_at: String = row.get(5)?;
    let handle = RelayId::parse(&handle_str).map_err(|e| {
        rusqlite::Error::FromSqlConversionFailure(0, rusqlite::types::Type::Text, Box::new(e))
    })?;
    let aliases: Vec<String> = serde_json::from_str(&aliases_json).unwrap_or_default();
    Ok(UserRecord {
        handle,
        name,
        email,
        aliases,
        revoked: revoked_int != 0,
        created_at,
    })
}

fn map_session_row(row: &rusqlite::Row<'_>) -> rusqlite::Result<SessionPresence> {
    let handle_str: String = row.get(0)?;
    let key_str: String = row.get(1)?;
    let handle = RelayId::parse(&handle_str).map_err(|e| {
        rusqlite::Error::FromSqlConversionFailure(0, rusqlite::types::Type::Text, Box::new(e))
    })?;
    let session_key = RelayId::parse(&key_str).map_err(|e| {
        rusqlite::Error::FromSqlConversionFailure(1, rusqlite::types::Type::Text, Box::new(e))
    })?;
    Ok(SessionPresence {
        handle,
        session_key,
        agent_name: row.get(2)?,
        topic: row.get(3)?,
        repo: row.get(4)?,
        branch: row.get(5)?,
        updated_at: row.get(6)?,
    })
}
