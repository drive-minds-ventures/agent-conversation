use std::path::PathBuf;
use std::process::ExitCode;
use std::sync::Arc;

use agent_relay::http::{HttpConfig, serve_http};
use agent_relay::mcp::RelayServer;
use agent_relay::model::{RelayError, normalize_handle};
use agent_relay::store::{GitRefStore, RelayStore, SqliteStore, StoreBackend};
use rmcp::{ServiceExt, transport::stdio};

enum UserAction {
    Add {
        handle: String,
        name: Option<String>,
        email: Option<String>,
        aliases: Vec<String>,
    },
    List,
    Rotate {
        handle: String,
    },
    Revoke {
        handle: String,
    },
}

enum CommandMode {
    Serve,
    ServeHttp,
    Doctor,
    User(UserAction),
    Help,
    Version,
}

struct CliArgs {
    mode: CommandMode,
    repo: Option<PathBuf>,
    remote: Option<String>,
    user: Option<String>,
    db: PathBuf,
    bind: String,
    allowed_origins: Vec<String>,
}

fn require_val(args: &mut impl Iterator<Item = String>, flag: &str) -> Result<String, RelayError> {
    args.next()
        .ok_or_else(|| RelayError::InvalidInput(format!("{flag} requires a value")))
}

fn parse_args() -> Result<CliArgs, RelayError> {
    let mut args = std::env::args().skip(1);
    let mut mode: Option<CommandMode> = None;
    let mut repo = std::env::var("AGENT_RELAY_REPO")
        .ok()
        .filter(|s| !s.trim().is_empty())
        .map(PathBuf::from);
    let mut remote = std::env::var("AGENT_RELAY_REMOTE")
        .ok()
        .filter(|s| !s.trim().is_empty());
    let mut user = std::env::var("AGENT_RELAY_USER")
        .ok()
        .filter(|s| !s.trim().is_empty());
    let mut db = std::env::var("AGENT_RELAY_DB")
        .ok()
        .filter(|s| !s.trim().is_empty())
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("./agent-relay.db"));
    let mut bind = std::env::var("AGENT_RELAY_BIND")
        .ok()
        .filter(|s| !s.trim().is_empty())
        .unwrap_or_else(|| "127.0.0.1:8787".to_string());
    let mut allowed_origins: Vec<String> = std::env::var("AGENT_RELAY_ALLOWED_ORIGINS")
        .ok()
        .map(|s| {
            s.split(',')
                .map(|o| o.trim().to_string())
                .filter(|o| !o.is_empty())
                .collect()
        })
        .unwrap_or_default();

    let mut user_action: Option<UserAction> = None;

    while let Some(arg) = args.next() {
        match arg.as_str() {
            "-h" | "--help" | "help" => {
                mode = Some(CommandMode::Help);
                break;
            }
            "-V" | "--version" => {
                mode = Some(CommandMode::Version);
                break;
            }
            "serve" if mode.is_none() => mode = Some(CommandMode::Serve),
            "serve-http" if mode.is_none() => mode = Some(CommandMode::ServeHttp),
            "doctor" if mode.is_none() => mode = Some(CommandMode::Doctor),
            "user" if mode.is_none() => {
                let sub = require_val(&mut args, "user")?;
                user_action = Some(match sub.as_str() {
                    "add" => UserAction::Add {
                        handle: require_val(&mut args, "user add")?,
                        name: None,
                        email: None,
                        aliases: Vec::new(),
                    },
                    "list" => UserAction::List,
                    "rotate" => UserAction::Rotate {
                        handle: require_val(&mut args, "user rotate")?,
                    },
                    "revoke" => UserAction::Revoke {
                        handle: require_val(&mut args, "user revoke")?,
                    },
                    other => {
                        return Err(RelayError::InvalidInput(format!(
                            "unknown user subcommand '{other}' (expected add, list, rotate, revoke)"
                        )));
                    }
                });
                mode = Some(CommandMode::User(UserAction::List));
            }
            "--repo" => repo = Some(PathBuf::from(require_val(&mut args, "--repo")?)),
            "--remote" => remote = Some(require_val(&mut args, "--remote")?),
            "--user" => user = Some(require_val(&mut args, "--user")?),
            "--db" => db = PathBuf::from(require_val(&mut args, "--db")?),
            "--bind" => bind = require_val(&mut args, "--bind")?,
            "--allowed-origin" => allowed_origins.push(require_val(&mut args, "--allowed-origin")?),
            "--name" => {
                let val = require_val(&mut args, "--name")?;
                if let Some(UserAction::Add { name, .. }) = user_action.as_mut() {
                    *name = Some(val);
                } else {
                    return Err(RelayError::InvalidInput(
                        "--name is only valid with `user add`".to_string(),
                    ));
                }
            }
            "--email" => {
                let val = require_val(&mut args, "--email")?;
                if let Some(UserAction::Add { email, .. }) = user_action.as_mut() {
                    *email = Some(val);
                } else {
                    return Err(RelayError::InvalidInput(
                        "--email is only valid with `user add`".to_string(),
                    ));
                }
            }
            "--aliases" => {
                let val = require_val(&mut args, "--aliases")?;
                if let Some(UserAction::Add { aliases, .. }) = user_action.as_mut() {
                    *aliases = val
                        .split(',')
                        .map(|s| s.trim().to_string())
                        .filter(|s| !s.is_empty())
                        .collect();
                } else {
                    return Err(RelayError::InvalidInput(
                        "--aliases is only valid with `user add`".to_string(),
                    ));
                }
            }
            other => {
                return Err(RelayError::InvalidInput(format!(
                    "unknown argument '{other}' (run with --help)"
                )));
            }
        }
    }

    let final_mode = match (mode, user_action) {
        (Some(CommandMode::User(_)), Some(action)) => CommandMode::User(action),
        (Some(m), _) => m,
        (None, _) => CommandMode::Serve,
    };

    Ok(CliArgs {
        mode: final_mode,
        repo,
        remote,
        user,
        db,
        bind,
        allowed_origins,
    })
}

fn print_help() {
    println!(
        "agent-relay {} — 1:1 coding-agent context relay (Git-ref stdio & HTTP/SQLite)\n\n\
         USAGE:\n\
         \tagent-relay [serve|doctor] [--repo <path>] [--remote <name>] [--user <handle>]\n\
         \tagent-relay serve-http [--db <path>] [--bind <addr>] [--allowed-origin <origin>]...\n\
         \tagent-relay user add <handle> --name <Name> [--email <email>] [--aliases a,b] [--db <path>]\n\
         \tagent-relay user list [--db <path>]\n\
         \tagent-relay user rotate <handle> [--db <path>]\n\
         \tagent-relay user revoke <handle> [--db <path>]\n\n\
         ENV VARS:\n\
         \tAGENT_RELAY_REPO             Fallback for --repo\n\
         \tAGENT_RELAY_REMOTE           Fallback for --remote (default: origin)\n\
         \tAGENT_RELAY_USER             Fallback for --user\n\
         \tAGENT_RELAY_DB               Fallback for --db (default: ./agent-relay.db)\n\
         \tAGENT_RELAY_BIND             Fallback for --bind (default: 127.0.0.1:8787)\n\
         \tAGENT_RELAY_ALLOWED_ORIGINS  Comma-separated allowed Origin headers",
        env!("CARGO_PKG_VERSION")
    );
}

async fn run() -> Result<ExitCode, RelayError> {
    let cli = parse_args()?;
    match cli.mode {
        CommandMode::Help => {
            print_help();
            Ok(ExitCode::SUCCESS)
        }
        CommandMode::Version => {
            println!("agent-relay {}", env!("CARGO_PKG_VERSION"));
            Ok(ExitCode::SUCCESS)
        }
        CommandMode::ServeHttp => {
            let store = SqliteStore::open(&cli.db)?;
            serve_http(
                store,
                HttpConfig {
                    bind: cli.bind,
                    allowed_origins: cli.allowed_origins,
                },
            )
            .await?;
            Ok(ExitCode::SUCCESS)
        }
        CommandMode::User(action) => {
            let store = SqliteStore::open(&cli.db)?;
            match action {
                UserAction::Add {
                    handle,
                    name,
                    email,
                    aliases,
                } => {
                    let name = name.ok_or_else(|| {
                        RelayError::InvalidInput("`user add` requires --name <Name>".to_string())
                    })?;
                    let (user, token) = store.add_user(&handle, &name, email, aliases)?;
                    println!(
                        "{}",
                        serde_json::to_string_pretty(&serde_json::json!({
                            "user": user,
                            "token": token,
                            "note": "Save this token now — only its SHA-256 hash is stored."
                        }))?
                    );
                }
                UserAction::List => {
                    let users = store.list_users()?;
                    println!("{}", serde_json::to_string_pretty(&users)?);
                }
                UserAction::Rotate { handle } => {
                    let token = store.rotate_user_token(&handle)?;
                    println!(
                        "{}",
                        serde_json::to_string_pretty(&serde_json::json!({
                            "handle": normalize_handle(&handle)?,
                            "token": token,
                            "note": "Previous token is now invalid. Save this new token now."
                        }))?
                    );
                }
                UserAction::Revoke { handle } => {
                    store.revoke_user(&handle)?;
                    println!(
                        "{}",
                        serde_json::to_string_pretty(&serde_json::json!({
                            "handle": normalize_handle(&handle)?,
                            "revoked": true
                        }))?
                    );
                }
            }
            Ok(ExitCode::SUCCESS)
        }
        CommandMode::Doctor => {
            let user_override = match cli.user.as_deref() {
                Some(raw) => Some(normalize_handle(raw)?),
                None => None,
            };
            let store =
                GitRefStore::discover(cli.repo.as_deref(), cli.remote, user_override).await?;
            let backend = Arc::new(StoreBackend::GitRef(store));
            let report = backend.doctor().await?;
            println!("{}", serde_json::to_string_pretty(&report)?);
            if report.healthy {
                Ok(ExitCode::SUCCESS)
            } else {
                Ok(ExitCode::from(1))
            }
        }
        CommandMode::Serve => {
            let user_override = match cli.user.as_deref() {
                Some(raw) => Some(normalize_handle(raw)?),
                None => None,
            };
            let store =
                GitRefStore::discover(cli.repo.as_deref(), cli.remote, user_override).await?;
            let backend = Arc::new(StoreBackend::GitRef(store));
            // Never write logs to stdout; stdout carries MCP JSON-RPC exclusively.
            let service = RelayServer::new(backend)
                .serve(stdio())
                .await
                .map_err(|e| {
                    RelayError::InvalidInput(format!("MCP server failed to start: {e}"))
                })?;
            service
                .waiting()
                .await
                .map_err(|e| RelayError::InvalidInput(format!("MCP server runtime error: {e}")))?;
            Ok(ExitCode::SUCCESS)
        }
    }
}

#[tokio::main]
async fn main() -> ExitCode {
    match run().await {
        Ok(code) => code,
        Err(err) => {
            eprintln!("agent-relay error: {err}");
            ExitCode::from(1)
        }
    }
}
