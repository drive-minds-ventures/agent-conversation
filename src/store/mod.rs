pub mod git_ref;

use std::future::Future;

use crate::model::{
    Contact, DoctorReport, HandoffEnvelope, HandoffEvent, ListFilter, PacketWithStatus, RelayError,
    RelayId, WorkspaceAlignment, WorkspaceRef,
};
pub use git_ref::GitRefStore;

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
    ) -> impl Future<Output = Result<WorkspaceRef, RelayError>> + Send;
    fn check_alignment(
        &self,
        target: &WorkspaceRef,
    ) -> impl Future<Output = Result<WorkspaceAlignment, RelayError>> + Send;
    fn put_packet(
        &self,
        env: &HandoffEnvelope,
    ) -> impl Future<Output = Result<(), RelayError>> + Send;
    fn put_event(
        &self,
        evt: &HandoffEvent,
    ) -> impl Future<Output = Result<(), RelayError>> + Send;
    fn list_packets(
        &self,
        filter: ListFilter,
    ) -> impl Future<Output = Result<ListResult, RelayError>> + Send;
    fn get_packet(
        &self,
        id: &RelayId,
    ) -> impl Future<Output = Result<GetResult, RelayError>> + Send;
    fn doctor(&self) -> impl Future<Output = Result<DoctorReport, RelayError>> + Send;
}

/// Concrete backend enum keeping `RelayServer` non-generic while preserving a clean V2 seam (`PiHttp`).
#[derive(Clone)]
pub enum StoreBackend {
    GitRef(GitRefStore),
}

impl RelayStore for StoreBackend {
    async fn current_user(&self) -> Result<RelayId, RelayError> {
        match self {
            Self::GitRef(s) => s.current_user().await,
        }
    }

    async fn find_contacts(&self, query: &str) -> Result<Vec<Contact>, RelayError> {
        match self {
            Self::GitRef(s) => s.find_contacts(query).await,
        }
    }

    async fn capture_workspace(&self, include_diff: bool) -> Result<WorkspaceRef, RelayError> {
        match self {
            Self::GitRef(s) => s.capture_workspace(include_diff).await,
        }
    }

    async fn check_alignment(
        &self,
        target: &WorkspaceRef,
    ) -> Result<WorkspaceAlignment, RelayError> {
        match self {
            Self::GitRef(s) => s.check_alignment(target).await,
        }
    }

    async fn put_packet(&self, env: &HandoffEnvelope) -> Result<(), RelayError> {
        match self {
            Self::GitRef(s) => s.put_packet(env).await,
        }
    }

    async fn put_event(&self, evt: &HandoffEvent) -> Result<(), RelayError> {
        match self {
            Self::GitRef(s) => s.put_event(evt).await,
        }
    }

    async fn list_packets(&self, filter: ListFilter) -> Result<ListResult, RelayError> {
        match self {
            Self::GitRef(s) => s.list_packets(filter).await,
        }
    }

    async fn get_packet(&self, id: &RelayId) -> Result<GetResult, RelayError> {
        match self {
            Self::GitRef(s) => s.get_packet(id).await,
        }
    }

    async fn doctor(&self) -> Result<DoctorReport, RelayError> {
        match self {
            Self::GitRef(s) => s.doctor().await,
        }
    }
}
