use std::collections::{BTreeMap, HashMap};
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::time::Duration;

use serde::Deserialize;
use tokio::io::AsyncWriteExt;
use tokio::process::Command;

use crate::model::{
    Contact, Direction, DoctorReport, HandoffEnvelope, HandoffEvent, HandoffStatus, ListFilter,
    MAX_DIFF_BYTES, PacketWithStatus, RelayError, RelayId, SessionPresence, WorkspaceAlignment,
    WorkspaceRef, normalize_handle, sanitize_remote_url, slugify_handle,
};
use crate::store::{GetResult, ListResult, RelayStore};

const PACKETS_PREFIX: &str = "refs/agent-relay/packets";
const EVENTS_PREFIX: &str = "refs/agent-relay/events";
const GIT_TIMEOUT: Duration = Duration::from_secs(30);

#[derive(Debug, Deserialize)]
struct ContactsFileEntry {
    handle: String,
    name: String,
    #[serde(default)]
    email: Option<String>,
    #[serde(default)]
    aliases: Vec<String>,
}

#[derive(Debug, Clone)]
pub struct GitRefStore {
    repo_root: PathBuf,
    remote: String,
    user_override: Option<RelayId>,
}

impl GitRefStore {
    pub async fn discover(
        repo_hint: Option<&Path>,
        remote: Option<String>,
        user_override: Option<RelayId>,
    ) -> Result<Self, RelayError> {
        let cwd = match repo_hint {
            Some(p) => p.to_path_buf(),
            None => std::env::current_dir()?,
        };
        let out = run_git_in(&cwd, &["rev-parse", "--show-toplevel"], None).await?;
        let repo_root = PathBuf::from(String::from_utf8_lossy(&out).trim());
        let remote = remote
            .filter(|r| !r.trim().is_empty())
            .unwrap_or_else(|| "origin".to_string());
        if !is_safe_remote_name(&remote) {
            return Err(RelayError::InvalidInput(format!(
                "invalid remote name '{remote}'"
            )));
        }
        Ok(Self {
            repo_root,
            remote,
            user_override,
        })
    }

    pub fn repo_root(&self) -> &Path {
        &self.repo_root
    }

    pub fn remote(&self) -> &str {
        &self.remote
    }

    async fn run_git(&self, args: &[&str], stdin: Option<&[u8]>) -> Result<Vec<u8>, RelayError> {
        run_git_in(&self.repo_root, args, stdin).await
    }

    async fn remote_url(&self) -> Result<String, RelayError> {
        match self
            .run_git(&["remote", "get-url", &self.remote], None)
            .await
        {
            Ok(out) => Ok(sanitize_remote_url(&String::from_utf8_lossy(&out))),
            Err(_) => Ok(self
                .repo_root
                .file_name()
                .map(|n| n.to_string_lossy().into_owned())
                .unwrap_or_else(|| "unknown-repo".to_string())),
        }
    }

    async fn head_branch(&self) -> String {
        if let Ok(out) = self
            .run_git(&["symbolic-ref", "--short", "HEAD"], None)
            .await
        {
            let s = String::from_utf8_lossy(&out).trim().to_string();
            if !s.is_empty() {
                return s;
            }
        }
        if let Ok(out) = self
            .run_git(&["rev-parse", "--abbrev-ref", "HEAD"], None)
            .await
        {
            let s = String::from_utf8_lossy(&out).trim().to_string();
            if !s.is_empty() {
                return s;
            }
        }
        "HEAD".to_string()
    }

    async fn head_sha(&self) -> Option<String> {
        self.run_git(&["rev-parse", "HEAD"], None)
            .await
            .ok()
            .map(|o| String::from_utf8_lossy(&o).trim().to_string())
            .filter(|s| !s.is_empty())
    }

    async fn write_and_push_json_ref(
        &self,
        ref_name: &str,
        filename: &str,
        commit_msg: &str,
        json_bytes: &[u8],
    ) -> Result<(), RelayError> {
        let blob_out = self
            .run_git(&["hash-object", "-w", "--stdin"], Some(json_bytes))
            .await?;
        let blob_sha = String::from_utf8_lossy(&blob_out).trim().to_string();

        let tree_entry = format!("100644 blob {blob_sha}\t{filename}\n");
        let tree_out = self
            .run_git(&["mktree"], Some(tree_entry.as_bytes()))
            .await?;
        let tree_sha = String::from_utf8_lossy(&tree_out).trim().to_string();

        let commit_out = self
            .run_git(
                &[
                    "-c",
                    "user.name=agent-relay",
                    "-c",
                    "user.email=agent-relay@local",
                    "commit-tree",
                    &tree_sha,
                    "-m",
                    commit_msg,
                ],
                None,
            )
            .await?;
        let commit_sha = String::from_utf8_lossy(&commit_out).trim().to_string();

        self.run_git(&["update-ref", ref_name, &commit_sha], None)
            .await?;

        let refspec = format!("{ref_name}:{ref_name}");
        if let Err(push_err) = self.run_git(&["push", &self.remote, &refspec], None).await {
            let _ = self.run_git(&["update-ref", "-d", ref_name], None).await;
            return Err(push_err);
        }

        Ok(())
    }

    /// Distinguish a reachable remote with zero relay refs from real network/auth failures via `ls-remote`.
    async fn sync_relay_refs(&self) -> Option<String> {
        let ls = match self
            .run_git(&["ls-remote", &self.remote, "refs/agent-relay/*"], None)
            .await
        {
            Ok(out) => out,
            Err(err) => {
                return Some(format!(
                    "offline or remote unreachable ({err}); showing locally cached refs"
                ));
            }
        };

        if String::from_utf8_lossy(&ls).trim().is_empty() {
            return None;
        }

        let refspec = "+refs/agent-relay/*:refs/agent-relay/*";
        if let Err(err) = self
            .run_git(&["fetch", "--no-tags", &self.remote, refspec], None)
            .await
        {
            return Some(format!(
                "failed to fetch relay refs ({err}); showing locally cached refs"
            ));
        }

        None
    }

    async fn read_refs(&self, prefix: &str) -> Result<Vec<(String, String)>, RelayError> {
        let out = self
            .run_git(
                &["for-each-ref", "--format=%(refname) %(objectname)", prefix],
                None,
            )
            .await?;
        let mut refs = Vec::new();
        for line in String::from_utf8_lossy(&out).lines() {
            if let Some((refname, sha)) = line.split_once(' ') {
                let refname = refname.trim();
                let sha = sha.trim();
                if !refname.is_empty() && !sha.is_empty() {
                    refs.push((refname.to_string(), sha.to_string()));
                }
            }
        }
        Ok(refs)
    }

    async fn load_all_packets_local(&self) -> Result<Vec<PacketWithStatus>, RelayError> {
        let packet_refs = self.read_refs(PACKETS_PREFIX).await?;
        let event_refs = self.read_refs(EVENTS_PREFIX).await?;

        let mut events_by_packet: HashMap<RelayId, Vec<HandoffEvent>> = HashMap::new();
        for (_refname, sha) in event_refs {
            let spec = format!("{sha}:event.json");
            let bytes = match self.run_git(&["cat-file", "-p", &spec], None).await {
                Ok(b) => b,
                Err(_) => continue,
            };
            if let Ok(evt) = serde_json::from_slice::<HandoffEvent>(&bytes) {
                events_by_packet
                    .entry(evt.packet_id.clone())
                    .or_default()
                    .push(evt);
            }
        }

        for events in events_by_packet.values_mut() {
            events.sort_by(|a, b| a.id.cmp(&b.id));
        }

        let mut packets = Vec::new();
        for (_refname, sha) in packet_refs {
            let spec = format!("{sha}:envelope.json");
            let bytes = match self.run_git(&["cat-file", "-p", &spec], None).await {
                Ok(b) => b,
                Err(_) => continue,
            };
            if let Ok(env) = serde_json::from_slice::<HandoffEnvelope>(&bytes) {
                let events = events_by_packet.remove(&env.id).unwrap_or_default();
                let status = events
                    .last()
                    .map(|e| e.status)
                    .unwrap_or(HandoffStatus::Open);
                packets.push(PacketWithStatus {
                    envelope: env,
                    status,
                    events,
                });
            }
        }

        packets.sort_by(|a, b| b.envelope.id.cmp(&a.envelope.id));
        Ok(packets)
    }

    async fn load_contacts_all(&self) -> Result<Vec<Contact>, RelayError> {
        let mut by_handle: BTreeMap<RelayId, Contact> = BTreeMap::new();

        let contacts_path = self.repo_root.join(".relay").join("contacts.json");
        if contacts_path.is_file() {
            let raw = std::fs::read_to_string(&contacts_path)?;
            let entries: Vec<ContactsFileEntry> = serde_json::from_str(&raw).map_err(|e| {
                RelayError::InvalidInput(format!("invalid .relay/contacts.json: {e}"))
            })?;
            for entry in entries {
                let handle = normalize_handle(&entry.handle)?;
                by_handle.insert(
                    handle.clone(),
                    Contact {
                        handle,
                        name: entry.name,
                        email: entry.email.map(|e| e.trim().to_ascii_lowercase()),
                        aliases: entry.aliases,
                        source: "contacts.json".to_string(),
                        active_sessions: Vec::new(),
                    },
                );
            }
        }

        if let Ok(out) = self
            .run_git(&["log", "--format=%an|%ae", "-n", "500"], None)
            .await
        {
            for line in String::from_utf8_lossy(&out).lines() {
                let Some((name, email)) = line.split_once('|') else {
                    continue;
                };
                let name = name.trim();
                let email = email.trim().to_ascii_lowercase();
                if name.is_empty() && email.is_empty() {
                    continue;
                }
                if by_handle.values().any(|c| {
                    c.email
                        .as_deref()
                        .is_some_and(|e| e.eq_ignore_ascii_case(&email))
                }) {
                    continue;
                }
                let raw_handle = email
                    .split('@')
                    .next()
                    .filter(|s| !s.is_empty())
                    .unwrap_or(name);
                if let Some(handle) = slugify_handle(raw_handle) {
                    by_handle.entry(handle.clone()).or_insert_with(|| Contact {
                        handle,
                        name: name.to_string(),
                        email: (!email.is_empty()).then_some(email),
                        aliases: Vec::new(),
                        source: "git-log".to_string(),
                        active_sessions: Vec::new(),
                    });
                }
            }
        }

        Ok(by_handle.into_values().collect())
    }
}

impl RelayStore for GitRefStore {
    async fn current_user(&self) -> Result<RelayId, RelayError> {
        if let Some(user) = &self.user_override {
            return Ok(user.clone());
        }
        if let Ok(env_user) = std::env::var("AGENT_RELAY_USER")
            && !env_user.trim().is_empty()
        {
            return normalize_handle(&env_user);
        }

        let git_email = self
            .run_git(&["config", "user.email"], None)
            .await
            .ok()
            .map(|o| String::from_utf8_lossy(&o).trim().to_ascii_lowercase())
            .filter(|s| !s.is_empty());

        if let Some(ref email) = git_email
            && let Ok(contacts) = self.load_contacts_all().await
            && let Some(matched) = contacts.into_iter().find(|c| {
                c.email
                    .as_deref()
                    .is_some_and(|e| e.eq_ignore_ascii_case(email))
            })
        {
            return Ok(matched.handle);
        }

        if let Some(email) = git_email
            && let Some(local) = email.split('@').next()
            && let Some(handle) = slugify_handle(local)
        {
            return Ok(handle);
        }

        if let Ok(name_out) = self.run_git(&["config", "user.name"], None).await {
            let name = String::from_utf8_lossy(&name_out);
            if let Some(handle) = slugify_handle(name.trim()) {
                return Ok(handle);
            }
        }

        RelayId::parse("unknown")
    }

    async fn find_contacts(&self, query: &str) -> Result<Vec<Contact>, RelayError> {
        let contacts = self.load_contacts_all().await?;
        let q = query.trim().trim_start_matches('@').to_ascii_lowercase();
        if q.is_empty() {
            return Ok(contacts);
        }

        let mut exact = Vec::new();
        let mut partial = Vec::new();
        for c in contacts {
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
        include_diff: bool,
    ) -> Result<Option<WorkspaceRef>, RelayError> {
        let repo = self.remote_url().await?;
        let branch = self.head_branch().await;
        let base_sha = self
            .head_sha()
            .await
            .unwrap_or_else(|| "UNBORN".to_string());

        let diff = if include_diff {
            let diff_bytes = if base_sha == "UNBORN" {
                self.run_git(&["diff", "--cached"], None).await?
            } else {
                self.run_git(&["diff", "HEAD"], None).await?
            };
            if diff_bytes.len() > MAX_DIFF_BYTES {
                return Err(RelayError::DiffTooLarge(diff_bytes.len()));
            }
            let s = String::from_utf8_lossy(&diff_bytes).into_owned();
            if s.trim().is_empty() { None } else { Some(s) }
        } else {
            None
        };

        Ok(Some(WorkspaceRef {
            repo,
            branch,
            base_sha,
            diff,
            repro_command: None,
        }))
    }

    async fn check_alignment(
        &self,
        target: &WorkspaceRef,
    ) -> Result<Option<WorkspaceAlignment>, RelayError> {
        let local_repo = self.remote_url().await?;
        let local_branch = self.head_branch().await;
        let local_sha = self
            .head_sha()
            .await
            .unwrap_or_else(|| "UNBORN".to_string());

        let repo_matches = local_repo == target.repo;
        let branch_matches = local_branch == target.branch;
        let sha_matches = local_sha == target.base_sha;

        let mut notes = Vec::new();
        if !repo_matches {
            notes.push(format!(
                "remote repo differs (local: {local_repo}, handoff: {})",
                target.repo
            ));
        }
        if !branch_matches {
            notes.push(format!(
                "branch differs (local: {local_branch}, handoff: {})",
                target.branch
            ));
        }
        if !sha_matches {
            notes.push(format!(
                "base commit differs (local: {local_sha}, handoff: {})",
                target.base_sha
            ));
        }
        if target.diff.is_some() {
            notes.push(
                "handoff includes an uncommitted diff patch; review before applying".to_string(),
            );
        }

        Ok(Some(WorkspaceAlignment {
            repo_matches,
            branch_matches,
            sha_matches,
            local_branch,
            local_sha,
            notes,
        }))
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
        let ref_name = format!("{PACKETS_PREFIX}/{}/{}", env.thread_id, env.id);
        let msg = format!("relay:{}/{}", env.thread_id, env.id);
        let bytes = serde_json::to_vec_pretty(env)?;
        self.write_and_push_json_ref(&ref_name, "envelope.json", &msg, &bytes)
            .await
    }

    async fn put_event(&self, actor: &RelayId, evt: &HandoffEvent) -> Result<(), RelayError> {
        if &evt.actor != actor {
            return Err(RelayError::Forbidden(
                "cannot record event as another user".to_string(),
            ));
        }
        let ref_name = format!("{EVENTS_PREFIX}/{}/{}", evt.packet_id, evt.id);
        let msg = format!("relay-event:{}/{:?}", evt.packet_id, evt.status);
        let bytes = serde_json::to_vec_pretty(evt)?;
        self.write_and_push_json_ref(&ref_name, "event.json", &msg, &bytes)
            .await
    }

    async fn list_packets(
        &self,
        actor: &RelayId,
        filter: ListFilter,
    ) -> Result<ListResult, RelayError> {
        let sync_warning = self.sync_relay_refs().await;
        let limit = if filter.limit == 0 {
            20
        } else {
            filter.limit.min(100)
        };

        let packets = self
            .load_all_packets_local()
            .await?
            .into_iter()
            .filter(|p| match filter.direction {
                Direction::Inbox => &p.envelope.to == actor,
                Direction::Sent => &p.envelope.from == actor,
                Direction::All => true,
            })
            .filter(|p| filter.kind.is_none_or(|k| p.envelope.kind == k))
            .filter(|p| filter.status.is_none_or(|s| p.status == s))
            .filter(|p| {
                filter
                    .tag
                    .as_ref()
                    .is_none_or(|tag| p.envelope.tags.contains(tag))
            })
            .filter(|p| {
                filter
                    .thread_id
                    .as_ref()
                    .is_none_or(|t| &p.envelope.thread_id == t)
            })
            .take(limit)
            .collect();

        Ok(ListResult {
            packets,
            sync_warning,
        })
    }

    async fn get_packet(&self, _actor: &RelayId, id: &RelayId) -> Result<GetResult, RelayError> {
        let sync_warning = self.sync_relay_refs().await;
        let packet = self
            .load_all_packets_local()
            .await?
            .into_iter()
            .find(|p| &p.envelope.id == id)
            .ok_or_else(|| RelayError::NotFound(format!("packet '{id}'")))?;
        Ok(GetResult {
            packet,
            sync_warning,
        })
    }

    async fn register_session(
        &self,
        _actor: &RelayId,
        _session: &SessionPresence,
    ) -> Result<(), RelayError> {
        Ok(())
    }

    async fn doctor(&self) -> Result<DoctorReport, RelayError> {
        let git_version = self
            .run_git(&["--version"], None)
            .await
            .map(|o| String::from_utf8_lossy(&o).trim().to_string())
            .unwrap_or_else(|_| "unknown".to_string());
        let remote_url = self.remote_url().await?;
        let user = self.current_user().await?.to_string();
        let local_relay_refs = self
            .read_refs("refs/agent-relay")
            .await
            .map(|v| v.len())
            .unwrap_or(0);

        let mut notes = Vec::new();
        let (remote_reachable, remote_relay_refs) = match self
            .run_git(&["ls-remote", &self.remote, "refs/agent-relay/*"], None)
            .await
        {
            Ok(out) => {
                let count = String::from_utf8_lossy(&out)
                    .lines()
                    .filter(|l| !l.trim().is_empty())
                    .count();
                (true, count)
            }
            Err(err) => {
                notes.push(format!("cannot reach remote '{}': {err}", self.remote));
                (false, 0)
            }
        };

        let has_remote = self
            .run_git(&["remote", "get-url", &self.remote], None)
            .await
            .is_ok();
        if !has_remote {
            notes.push(format!(
                "git remote '{}' is not configured; add it or pass --remote",
                self.remote
            ));
        }

        if user == "unknown" {
            notes.push(
                "could not resolve sender handle; set git user.email/user.name or AGENT_RELAY_USER"
                    .to_string(),
            );
        }

        Ok(DoctorReport {
            healthy: has_remote && remote_reachable && user != "unknown",
            git_version,
            repo_root: self.repo_root.display().to_string(),
            remote: self.remote.clone(),
            remote_url,
            remote_reachable,
            user,
            local_relay_refs,
            remote_relay_refs,
            notes,
        })
    }
}

fn is_safe_remote_name(remote: &str) -> bool {
    !remote.is_empty()
        && !remote.starts_with('-')
        && remote
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.'))
}

async fn run_git_in(
    cwd: &Path,
    args: &[&str],
    stdin: Option<&[u8]>,
) -> Result<Vec<u8>, RelayError> {
    let mut cmd = Command::new("git");
    cmd.current_dir(cwd)
        .args(args)
        .env("GIT_TERMINAL_PROMPT", "0")
        .env("GIT_PAGER", "cat")
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true);

    if stdin.is_some() {
        cmd.stdin(Stdio::piped());
    } else {
        cmd.stdin(Stdio::null());
    }

    let mut child = cmd.spawn()?;
    if let Some(bytes) = stdin
        && let Some(mut child_stdin) = child.stdin.take()
    {
        child_stdin.write_all(bytes).await?;
        drop(child_stdin);
    }

    let output = tokio::time::timeout(GIT_TIMEOUT, child.wait_with_output())
        .await
        .map_err(|_| RelayError::Git {
            cmd: format!("git {}", args.join(" ")),
            stderr: format!("timed out after {}s", GIT_TIMEOUT.as_secs()),
        })??;

    if !output.status.success() {
        return Err(RelayError::Git {
            cmd: format!("git {}", args.join(" ")),
            stderr: String::from_utf8_lossy(&output.stderr).trim().to_string(),
        });
    }

    Ok(output.stdout)
}
