pub mod git_ref;
pub mod sqlite;

use std::future::Future;

use crate::model::{
    Contact, DoctorReport, HandoffEnvelope, HandoffEvent, ListFilter, PacketWithStatus, RelayError,
    RelayId, SessionPresence, WorkspaceAlignment, WorkspaceRef,
};
pub use git_ref::GitRefStore;
pub use sqlite::SqliteStore;

#[derive(Debug, Clone)]
pub struct ListResult {
    pub packets: Vec<PacketWithStatus>,
    pub sync_warning: Option<String>,
}

#[derive(Debug, Clone)]
pub struct GetResult {
    pub packet: PacketWithStatus,
    pub sync_warning: Option<String>,
}

pub trait RelayStore: Send + Sync {
    fn current_user(&self) -> impl Future<Output = Result<RelayId, RelayError>> + Send;
    fn find_contacts(
        &self,
        query: &str,
    ) -> impl Future<Output = Result<Vec<Contact>, RelayError>> + Send;
    fn capture_workspace(
        &self,
        include_diff: bool,
    ) -> impl Future<Output = Result<Option<WorkspaceRef>, RelayError>> + Send;
    fn check_alignment(
        &self,
        target: &WorkspaceRef,
    ) -> impl Future<Output = Result<Option<WorkspaceAlignment>, RelayError>> + Send;
    fn put_packet(
        &self,
        actor: &RelayId,
        env: &HandoffEnvelope,
    ) -> impl Future<Output = Result<(), RelayError>> + Send;
    fn put_event(
        &self,
        actor: &RelayId,
        evt: &HandoffEvent,
    ) -> impl Future<Output = Result<(), RelayError>> + Send;
    fn list_packets(
        &self,
        actor: &RelayId,
        filter: ListFilter,
    ) -> impl Future<Output = Result<ListResult, RelayError>> + Send;
    fn get_packet(
        &self,
        actor: &RelayId,
        id: &RelayId,
    ) -> impl Future<Output = Result<GetResult, RelayError>> + Send;
    fn register_session(
        &self,
        actor: &RelayId,
        session: &SessionPresence,
    ) -> impl Future<Output = Result<(), RelayError>> + Send;
    fn doctor(&self) -> impl Future<Output = Result<DoctorReport, RelayError>> + Send;
}

/// Concrete backend enum keeping `RelayServer` non-generic across V1 Git-ref and V2 SQLite/HTTP.
#[derive(Clone)]
pub enum StoreBackend {
    GitRef(GitRefStore),
    Sqlite(SqliteStore),
}

impl RelayStore for StoreBackend {
    async fn current_user(&self) -> Result<RelayId, RelayError> {
        match self {
            Self::GitRef(s) => s.current_user().await,
            Self::Sqlite(s) => s.current_user().await,
        }
    }

    async fn find_contacts(&self, query: &str) -> Result<Vec<Contact>, RelayError> {
        match self {
            Self::GitRef(s) => s.find_contacts(query).await,
            Self::Sqlite(s) => s.find_contacts(query).await,
        }
    }

    async fn capture_workspace(
        &self,
        include_diff: bool,
    ) -> Result<Option<WorkspaceRef>, RelayError> {
        match self {
            Self::GitRef(s) => s.capture_workspace(include_diff).await,
            Self::Sqlite(s) => s.capture_workspace(include_diff).await,
        }
    }

    async fn check_alignment(
        &self,
        target: &WorkspaceRef,
    ) -> Result<Option<WorkspaceAlignment>, RelayError> {
        match self {
            Self::GitRef(s) => s.check_alignment(target).await,
            Self::Sqlite(s) => s.check_alignment(target).await,
        }
    }

    async fn put_packet(&self, actor: &RelayId, env: &HandoffEnvelope) -> Result<(), RelayError> {
        match self {
            Self::GitRef(s) => s.put_packet(actor, env).await,
            Self::Sqlite(s) => s.put_packet(actor, env).await,
        }
    }

    async fn put_event(&self, actor: &RelayId, evt: &HandoffEvent) -> Result<(), RelayError> {
        match self {
            Self::GitRef(s) => s.put_event(actor, evt).await,
            Self::Sqlite(s) => s.put_event(actor, evt).await,
        }
    }

    async fn list_packets(
        &self,
        actor: &RelayId,
        filter: ListFilter,
    ) -> Result<ListResult, RelayError> {
        match self {
            Self::GitRef(s) => s.list_packets(actor, filter).await,
            Self::Sqlite(s) => s.list_packets(actor, filter).await,
        }
    }

    async fn get_packet(&self, actor: &RelayId, id: &RelayId) -> Result<GetResult, RelayError> {
        match self {
            Self::GitRef(s) => s.get_packet(actor, id).await,
            Self::Sqlite(s) => s.get_packet(actor, id).await,
        }
    }

    async fn register_session(
        &self,
        actor: &RelayId,
        session: &SessionPresence,
    ) -> Result<(), RelayError> {
        match self {
            Self::GitRef(s) => s.register_session(actor, session).await,
            Self::Sqlite(s) => s.register_session(actor, session).await,
        }
    }

    async fn doctor(&self) -> Result<DoctorReport, RelayError> {
        match self {
            Self::GitRef(s) => s.doctor().await,
            Self::Sqlite(s) => s.doctor().await,
        }
    }
}
