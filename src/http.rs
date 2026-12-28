use std::sync::Arc;

use axum::{
    Extension, Json, Router,
    body::Body,
    extract::{DefaultBodyLimit, Path, Query, State},
    http::{HeaderMap, HeaderValue, Request, StatusCode, header},
    middleware::{self, Next},
    response::{Html, IntoResponse, Response},
    routing::get,
};
use rmcp::transport::streamable_http_server::{
    StreamableHttpServerConfig, StreamableHttpService, session::local::LocalSessionManager,
};
use serde::Deserialize;
use serde_json::json;
use tokio_util::sync::CancellationToken;

use crate::mcp::RelayServer;
use crate::model::{
    AuthenticatedUser, Direction, HandoffStatus, ListFilter, PacketKind, PacketSummary, RelayError,
    RelayId, normalize_tag,
};
use crate::store::{RelayStore, SqliteStore, StoreBackend};

const INDEX_HTML: &str = include_str!("web/index.html");
const APP_JS: &str = include_str!("web/app.js");
const STYLE_CSS: &str = include_str!("web/style.css");
const MAX_HTTP_BODY_BYTES: usize = 256 * 1024;
const CSP_HEADER: &str = "default-src 'self'; frame-ancestors 'none'";

#[derive(Debug, Clone)]
pub struct HttpConfig {
    pub bind: String,
    pub allowed_origins: Vec<String>,
}

#[derive(Clone)]
struct HttpState {
    store: SqliteStore,
    allowed_origins: Arc<Vec<String>>,
}

#[derive(Debug, Deserialize)]
struct HandoffQuery {
    direction: Option<String>,
    kind: Option<String>,
    status: Option<String>,
    tag: Option<String>,
    thread_id: Option<String>,
    limit: Option<usize>,
}

async fn security_headers_middleware(req: Request<Body>, next: Next) -> Response {
    let mut resp = next.run(req).await;
    let h = resp.headers_mut();
    h.insert(
        header::X_CONTENT_TYPE_OPTIONS,
        HeaderValue::from_static("nosniff"),
    );
    h.insert(header::X_FRAME_OPTIONS, HeaderValue::from_static("DENY"));
    h.insert(
        header::REFERRER_POLICY,
        HeaderValue::from_static("no-referrer"),
    );
    h.insert(
        header::CONTENT_SECURITY_POLICY,
        HeaderValue::from_static(CSP_HEADER),
    );
    resp
}

async fn origin_middleware(
    State(state): State<HttpState>,
    headers: HeaderMap,
    req: Request<Body>,
    next: Next,
) -> Result<Response, Response> {
    let Some(origin_val) = headers.get(header::ORIGIN) else {
        return Ok(next.run(req).await);
    };
    let origin = origin_val
        .to_str()
        .unwrap_or("")
        .trim()
        .to_ascii_lowercase();
    let host = headers
        .get(header::HOST)
        .and_then(|v| v.to_str().ok())
        .map(|s| s.trim().to_ascii_lowercase());

    let same_origin = host
        .as_deref()
        .is_some_and(|h| origin == format!("http://{h}") || origin == format!("https://{h}"));
    let explicitly_allowed = state
        .allowed_origins
        .iter()
        .any(|a| origin == a.trim().to_ascii_lowercase());

    if same_origin || explicitly_allowed {
        Ok(next.run(req).await)
    } else {
        Err((
            StatusCode::FORBIDDEN,
            Json(json!({ "error": "forbidden origin" })),
        )
            .into_response())
    }
}

async fn bearer_auth_middleware(
    State(state): State<HttpState>,
    headers: HeaderMap,
    mut req: Request<Body>,
    next: Next,
) -> Result<Response, Response> {
    let token = headers
        .get(header::AUTHORIZATION)
        .and_then(|v| v.to_str().ok())
        .and_then(|s| s.strip_prefix("Bearer "))
        .map(str::trim)
        .filter(|s| !s.is_empty());

    let Some(token) = token else {
        return Err(unauthorized_response());
    };

    match state.store.authenticate_token(token) {
        Ok(Some(handle)) => {
            req.extensions_mut().insert(AuthenticatedUser(handle));
            Ok(next.run(req).await)
        }
        Ok(None) => Err(unauthorized_response()),
        Err(_) => Err((
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(json!({ "error": "internal error" })),
        )
            .into_response()),
    }
}

fn unauthorized_response() -> Response {
    (
        StatusCode::UNAUTHORIZED,
        Json(json!({ "error": "unauthorized" })),
    )
        .into_response()
}

async fn healthz() -> Json<serde_json::Value> {
    Json(json!({ "ok": true }))
}

async fn index_html() -> Html<&'static str> {
    Html(INDEX_HTML)
}

async fn app_js() -> impl IntoResponse {
    (
        [(
            header::CONTENT_TYPE,
            "application/javascript; charset=utf-8",
        )],
        APP_JS,
    )
}

async fn style_css() -> impl IntoResponse {
    (
        [(header::CONTENT_TYPE, "text/css; charset=utf-8")],
        STYLE_CSS,
    )
}

async fn api_me(
    State(state): State<HttpState>,
    Extension(user): Extension<AuthenticatedUser>,
) -> Result<Json<serde_json::Value>, Response> {
    let record = state.store.get_user(&user.0).map_err(|_| {
        (StatusCode::NOT_FOUND, Json(json!({ "error": "not found" }))).into_response()
    })?;
    let sessions = state
        .store
        .list_active_sessions_for(&user.0)
        .unwrap_or_default();
    Ok(Json(json!({
        "user": record,
        "active_sessions": sessions,
    })))
}

async fn api_contacts(State(state): State<HttpState>) -> Result<Json<serde_json::Value>, Response> {
    let contacts = state.store.find_contacts("").await.map_err(|_| {
        (
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(json!({ "error": "internal error" })),
        )
            .into_response()
    })?;
    Ok(Json(json!({ "contacts": contacts })))
}

async fn api_list_handoffs(
    State(state): State<HttpState>,
    Extension(user): Extension<AuthenticatedUser>,
    Query(q): Query<HandoffQuery>,
) -> Result<Json<serde_json::Value>, Response> {
    let direction = match q
        .direction
        .as_deref()
        .map(str::to_ascii_lowercase)
        .as_deref()
    {
        None | Some("") | Some("inbox") => Direction::Inbox,
        Some("sent") => Direction::Sent,
        Some("all") => Direction::All,
        Some(_) => {
            return Err((
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": "invalid direction" })),
            )
                .into_response());
        }
    };
    let kind = match q.kind.as_deref().map(str::to_ascii_lowercase).as_deref() {
        None | Some("") => None,
        Some("handoff") => Some(PacketKind::Handoff),
        Some("question") => Some(PacketKind::Question),
        Some("note") => Some(PacketKind::Note),
        Some(_) => {
            return Err((
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": "invalid kind" })),
            )
                .into_response());
        }
    };
    let status = match q.status.as_deref().map(str::to_ascii_lowercase).as_deref() {
        None | Some("") => None,
        Some("open") => Some(HandoffStatus::Open),
        Some("accepted") => Some(HandoffStatus::Accepted),
        Some("closed") => Some(HandoffStatus::Closed),
        Some(_) => {
            return Err((
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": "invalid status" })),
            )
                .into_response());
        }
    };
    let tag = match q.tag.as_deref().filter(|s| !s.trim().is_empty()) {
        Some(raw) => Some(normalize_tag(raw).map_err(|_| {
            (
                StatusCode::BAD_REQUEST,
                Json(json!({ "error": "invalid tag" })),
            )
                .into_response()
        })?),
        None => None,
    };
    let thread_id = match q.thread_id.as_deref().filter(|s| !s.trim().is_empty()) {
        Some(raw) => Some(
            RelayId::parse(raw.trim().to_ascii_lowercase()).map_err(|_| {
                (
                    StatusCode::BAD_REQUEST,
                    Json(json!({ "error": "invalid thread_id" })),
                )
                    .into_response()
            })?,
        ),
        None => None,
    };

    let res = state
        .store
        .list_packets(
            &user.0,
            ListFilter {
                direction,
                kind,
                status,
                tag,
                thread_id,
                limit: q.limit.unwrap_or(50).clamp(1, 100),
            },
        )
        .await
        .map_err(|_| {
            (
                StatusCode::INTERNAL_SERVER_ERROR,
                Json(json!({ "error": "internal error" })),
            )
                .into_response()
        })?;
    let summaries: Vec<PacketSummary> = res.packets.iter().map(PacketSummary::from).collect();
    Ok(Json(json!({ "handoffs": summaries })))
}

async fn api_get_handoff(
    State(state): State<HttpState>,
    Extension(user): Extension<AuthenticatedUser>,
    Path(raw_id): Path<String>,
) -> Result<Json<serde_json::Value>, Response> {
    let id = RelayId::parse(raw_id.trim().to_ascii_lowercase()).map_err(|_| {
        (
            StatusCode::BAD_REQUEST,
            Json(json!({ "error": "invalid packet id" })),
        )
            .into_response()
    })?;
    match state.store.get_packet(&user.0, &id).await {
        Ok(res) => Ok(Json(json!({ "packet": res.packet }))),
        Err(RelayError::NotFound(_)) => {
            Err((StatusCode::NOT_FOUND, Json(json!({ "error": "not found" }))).into_response())
        }
        Err(_) => Err((
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(json!({ "error": "internal error" })),
        )
            .into_response()),
    }
}

pub fn build_router(
    store: SqliteStore,
    allowed_origins: Vec<String>,
    ct: CancellationToken,
) -> Router {
    let state = HttpState {
        store: store.clone(),
        allowed_origins: Arc::new(allowed_origins),
    };
    let backend = Arc::new(StoreBackend::Sqlite(store));
    let mcp_service = StreamableHttpService::new(
        move || Ok(RelayServer::new(backend.clone())),
        LocalSessionManager::default().into(),
        StreamableHttpServerConfig::default().with_cancellation_token(ct.child_token()),
    );

    let protected = Router::new()
        .route_service("/mcp", mcp_service)
        .route("/api/me", get(api_me))
        .route("/api/contacts", get(api_contacts))
        .route("/api/handoffs", get(api_list_handoffs))
        .route("/api/handoffs/{id}", get(api_get_handoff))
        .layer(DefaultBodyLimit::max(MAX_HTTP_BODY_BYTES))
        .layer(middleware::from_fn_with_state(
            state.clone(),
            bearer_auth_middleware,
        ))
        .layer(middleware::from_fn_with_state(
            state.clone(),
            origin_middleware,
        ))
        .with_state(state);

    Router::new()
        .route("/healthz", get(healthz))
        .route("/", get(index_html))
        .route("/app.js", get(app_js))
        .route("/style.css", get(style_css))
        .merge(protected)
        .layer(middleware::from_fn(security_headers_middleware))
}

pub async fn serve_http(store: SqliteStore, config: HttpConfig) -> Result<(), RelayError> {
    let ct = CancellationToken::new();
    let router = build_router(store, config.allowed_origins, ct.clone());
    let listener = tokio::net::TcpListener::bind(&config.bind).await?;
    eprintln!(
        "agent-relay HTTP server listening on http://{} (MCP: /mcp, Web Inbox: /, Health: /healthz)",
        config.bind
    );
    axum::serve(listener, router)
        .with_graceful_shutdown(async move {
            let _ = tokio::signal::ctrl_c().await;
            ct.cancel();
        })
        .await?;
    Ok(())
}
