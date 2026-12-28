use std::path::PathBuf;
use std::process::ExitCode;
use std::sync::Arc;

use agent_relay::mcp::RelayServer;
use agent_relay::model::{RelayError, normalize_handle};
use agent_relay::store::{GitRefStore, RelayStore, StoreBackend};
use rmcp::{ServiceExt, transport::stdio};

enum CommandMode {
    Serve,
    Doctor,
    Help,
    Version,
}

struct CliArgs {
    mode: CommandMode,
    repo: Option<PathBuf>,
    remote: Option<String>,
    user: Option<String>,
}

fn parse_args() -> Result<CliArgs, RelayError> {
    let mut args = std::env::args().skip(1);
    let mut mode = CommandMode::Serve;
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

    while let Some(arg) = args.next() {
        match arg.as_str() {
            "serve" => mode = CommandMode::Serve,
            "doctor" => mode = CommandMode::Doctor,
            "-h" | "--help" | "help" => {
                return Ok(CliArgs {
                    mode: CommandMode::Help,
                    repo: None,
                    remote: None,
                    user: None,
                });
            }
            "-V" | "--version" => {
                return Ok(CliArgs {
                    mode: CommandMode::Version,
                    repo: None,
                    remote: None,
                    user: None,
                });
            }
            "--repo" => {
                let val = args.next().ok_or_else(|| {
                    RelayError::InvalidInput("--repo requires a path".to_string())
                })?;
                repo = Some(PathBuf::from(val));
            }
            "--remote" => {
                let val = args.next().ok_or_else(|| {
                    RelayError::InvalidInput("--remote requires a name".to_string())
                })?;
                remote = Some(val);
            }
            "--user" => {
                let val = args.next().ok_or_else(|| {
                    RelayError::InvalidInput("--user requires a handle".to_string())
                })?;
                user = Some(val);
            }
            other => {
                return Err(RelayError::InvalidInput(format!(
                    "unknown argument '{other}' (run with --help)"
                )));
            }
        }
    }

    Ok(CliArgs {
        mode,
        repo,
        remote,
        user,
    })
}

fn print_help() {
    println!(
        "agent-relay {} — Git-native MCP server for coding-agent context handoffs\n\n\
         USAGE:\n\
         \tagent-relay [serve|doctor] [--repo <path>] [--remote <name>] [--user <handle>]\n\n\
         COMMANDS:\n\
         \tserve     Run the MCP stdio server (default)\n\
         \tdoctor    Verify git version, repo detection, remote reachability, and user handle\n\n\
         ENV VARS:\n\
         \tAGENT_RELAY_REPO     Fallback for --repo\n\
         \tAGENT_RELAY_REMOTE   Fallback for --remote (default: origin)\n\
         \tAGENT_RELAY_USER     Fallback for --user",
        env!("CARGO_PKG_VERSION")
    );
}

async fn run() -> Result<ExitCode, RelayError> {
    let cli = parse_args()?;
    match cli.mode {
        CommandMode::Help => {
            print_help();
            return Ok(ExitCode::SUCCESS);
        }
        CommandMode::Version => {
            println!("agent-relay {}", env!("CARGO_PKG_VERSION"));
            return Ok(ExitCode::SUCCESS);
        }
        CommandMode::Serve | CommandMode::Doctor => {}
    }

    let user_override = match cli.user.as_deref() {
        Some(raw) => Some(normalize_handle(raw)?),
        None => None,
    };
    let store = GitRefStore::discover(cli.repo.as_deref(), cli.remote, user_override).await?;
    let backend = Arc::new(StoreBackend::GitRef(store));

    match cli.mode {
        CommandMode::Doctor => {
            let report = backend.doctor().await?;
            let json = serde_json::to_string_pretty(&report)?;
            println!("{json}");
            if report.healthy {
                Ok(ExitCode::SUCCESS)
            } else {
                Ok(ExitCode::from(1))
            }
        }
        CommandMode::Serve => {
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
        CommandMode::Help | CommandMode::Version => Ok(ExitCode::SUCCESS),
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
