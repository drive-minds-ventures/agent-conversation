use std::sync::OnceLock;

use regex::Regex;

use crate::model::{HandoffEnvelope, RelayError};

struct SecretRule {
    name: &'static str,
    regex: Regex,
}

/// Finding metadata without ever storing or logging matched secret text.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SecretFinding {
    pub field: &'static str,
    pub rule: &'static str,
}

fn rules() -> &'static [SecretRule] {
    static RULES: OnceLock<Vec<SecretRule>> = OnceLock::new();
    RULES.get_or_init(|| {
        let specs = [
            (
                "private_key_pem",
                r"(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----",
            ),
            (
                "private_key_header",
                r"-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----",
            ),
            ("aws_access_key", r"\b(?:AKIA|ASIA)[0-9A-Z]{16}\b"),
            (
                "github_token",
                r"\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b|\bgithub_pat_[A-Za-z0-9_]{20,}\b",
            ),
            ("anthropic_api_key", r"\bsk-ant-[A-Za-z0-9_-]{20,}\b"),
            (
                "openai_api_key",
                r"\bsk-(?:proj-|svcacct-)?[A-Za-z0-9_-]{20,}\b",
            ),
            ("google_api_key", r"\bAIza[0-9A-Za-z_-]{35}\b"),
            ("slack_token", r"\bxox[baprs]-[0-9A-Za-z-]{10,}\b"),
            (
                "jwt_token",
                r"\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b",
            ),
            ("bearer_token", r"(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{20,}"),
            (
                "env_secret_assignment",
                r##"(?im)^\s*(?:[+-]\s*)?(?:export\s+)?[A-Z0-9_]*(?:SECRET|PASSWORD|PASSWD|API_KEY|ACCESS_KEY|AUTH_TOKEN|PRIVATE_KEY)[A-Z0-9_]*\s*=\s*['"]?[^\s'"#]{8,}['"]?"##,
            ),
        ];
        specs
            .into_iter()
            .map(|(name, pattern)| SecretRule {
                name,
                regex: Regex::new(pattern).expect("compiled secret regex must be valid"),
            })
            .collect()
    })
}

fn scan_text(field: &'static str, text: &str, out: &mut Vec<SecretFinding>) {
    for rule in rules() {
        if rule.regex.is_match(text) {
            out.push(SecretFinding {
                field,
                rule: rule.name,
            });
        }
    }
}

fn redact_text(field: &'static str, text: &mut String, out: &mut Vec<SecretFinding>) {
    for rule in rules() {
        if rule.regex.is_match(text) {
            let replacement = format!("[REDACTED:{}]", rule.name);
            *text = rule
                .regex
                .replace_all(text, replacement.as_str())
                .into_owned();
            out.push(SecretFinding {
                field,
                rule: rule.name,
            });
        }
    }
}

/// Scan every text field of an envelope for likely secrets without mutating it.
pub fn scan_envelope(env: &HandoffEnvelope) -> Vec<SecretFinding> {
    let mut findings = Vec::new();
    scan_text("goal", &env.goal, &mut findings);
    scan_text("summary", &env.summary, &mut findings);
    for item in &env.decisions {
        scan_text("decisions", item, &mut findings);
    }
    for item in &env.dead_ends {
        scan_text("dead_ends", item, &mut findings);
    }
    for item in &env.open_questions {
        scan_text("open_questions", item, &mut findings);
    }
    if let Some(next_action) = &env.next_action {
        scan_text("next_action", next_action, &mut findings);
    }
    if let Some(ws) = &env.workspace {
        if let Some(diff) = &ws.diff {
            scan_text("workspace.diff", diff, &mut findings);
        }
        if let Some(repro) = &ws.repro_command {
            scan_text("workspace.repro_command", repro, &mut findings);
        }
    }
    findings
}

/// Reject envelopes containing secrets by default, or redact all matches in place when `redact` is true.
pub fn scrub_envelope(
    env: &mut HandoffEnvelope,
    redact: bool,
) -> Result<Vec<SecretFinding>, RelayError> {
    if !redact {
        let findings = scan_envelope(env);
        if let Some(first) = findings.first() {
            return Err(RelayError::SecretDetected {
                field: first.field,
                rule: first.rule,
            });
        }
        return Ok(Vec::new());
    }

    let mut findings = Vec::new();
    redact_text("goal", &mut env.goal, &mut findings);
    redact_text("summary", &mut env.summary, &mut findings);
    for item in &mut env.decisions {
        redact_text("decisions", item, &mut findings);
    }
    for item in &mut env.dead_ends {
        redact_text("dead_ends", item, &mut findings);
    }
    for item in &mut env.open_questions {
        redact_text("open_questions", item, &mut findings);
    }
    if let Some(next_action) = &mut env.next_action {
        redact_text("next_action", next_action, &mut findings);
    }
    if let Some(ws) = &mut env.workspace {
        if let Some(diff) = &mut ws.diff {
            redact_text("workspace.diff", diff, &mut findings);
        }
        if let Some(repro) = &mut ws.repro_command {
            redact_text("workspace.repro_command", repro, &mut findings);
        }
    }
    Ok(findings)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::{PacketKind, RelayId, SCHEMA_VERSION, WorkspaceRef};

    fn blank_envelope() -> HandoffEnvelope {
        HandoffEnvelope {
            schema_version: SCHEMA_VERSION,
            kind: PacketKind::Handoff,
            id: RelayId::parse("01jabc1234567890abcdefghij").unwrap(),
            thread_id: RelayId::parse("01jabc0000000000thread0001").unwrap(),
            in_reply_to: None,
            from: RelayId::parse("alice").unwrap(),
            to: RelayId::parse("bob").unwrap(),
            created_at: "2026-12-28T15:00:00Z".to_string(),
            goal: "Refactor parser".to_string(),
            summary: "Extracted tokenizer helper and updated tests.".to_string(),
            tags: vec![],
            decisions: vec!["Reuse std::str::split_once instead of adding a crate".to_string()],
            dead_ends: vec!["Tried nom, overkill for 2-token header".to_string()],
            open_questions: vec!["Should empty lines be skipped?".to_string()],
            next_action: Some("Review diff and add empty-input test".to_string()),
            workspace: Some(WorkspaceRef {
                repo: "https://github.com/org/repo.git".to_string(),
                branch: "feat/parser".to_string(),
                base_sha: "0123456789abcdef".to_string(),
                diff: Some("diff --git a/src/lib.rs b/src/lib.rs\n+pub fn parse(s: &str) -> Option<(&str, &str)> { s.split_once(':') }\n".to_string()),
                repro_command: Some("cargo test parser".to_string()),
            }),
        }
    }

    #[test]
    fn clean_envelope_produces_no_findings() {
        let mut env = blank_envelope();
        let findings = scrub_envelope(&mut env, false).unwrap();
        assert!(findings.is_empty());
    }

    #[test]
    fn detects_and_redacts_common_secret_formats() {
        let cases: Vec<(&str, String)> = vec![
            (
                "private_key_pem",
                [
                    "-----BEGIN RSA ",
                    "PRIVATE KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA ",
                    "PRIVATE KEY-----",
                ]
                .concat(),
            ),
            ("aws_access_key", ["AKIA", "IOSFODNN7EXAMPLE"].concat()),
            (
                "github_token",
                ["ghp_", "abcdefghijklmnopqrstuvwxyz123456"].concat(),
            ),
            (
                "anthropic_api_key",
                ["sk-ant-", "api03-abcdefghijklmnop123456"].concat(),
            ),
            (
                "openai_api_key",
                ["sk-proj-", "abcdefghijklmnopqrstuvwxyz123456"].concat(),
            ),
            (
                "google_api_key",
                ["AIza", "SyDaGmWKa4JsXZ-HjGw7ISLn_3namBGewQe"].concat(),
            ),
            ("slack_token", ["xoxb-", "1234567890-abcdef123456"].concat()),
            (
                "jwt_token",
                [
                    "eyJhbGciOiJIUzI1NiJ9",
                    ".eyJzdWIiOiIxMjM0NTY3ODkwIn0",
                    ".dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
                ]
                .concat(),
            ),
            (
                "bearer_token",
                ["Bearer ", "abcdef1234567890abcdef1234567890"].concat(),
            ),
            (
                "env_secret_assignment",
                ["API_KEY=", "super_secret_value_12345"].concat(),
            ),
        ];

        for (expected_rule, secret) in cases {
            let mut env = blank_envelope();
            env.workspace.as_mut().unwrap().diff = Some(format!("+{secret}\n"));

            let err = scrub_envelope(&mut env, false).unwrap_err();
            match err {
                RelayError::SecretDetected { field, rule } => {
                    assert_eq!(field, "workspace.diff");
                    assert_eq!(rule, expected_rule);
                }
                other => panic!("expected SecretDetected for {expected_rule}, got {other:?}"),
            }

            let redacted = scrub_envelope(&mut env, true).unwrap();
            assert!(
                redacted.iter().any(|f| f.rule == expected_rule),
                "expected {expected_rule} in findings: {redacted:?}"
            );
            let diff = env.workspace.as_ref().unwrap().diff.as_deref().unwrap();
            assert!(
                !diff.contains(&secret),
                "secret leaked after redaction for {expected_rule}: {diff}"
            );
            assert!(diff.contains(&format!("[REDACTED:{expected_rule}]")));
        }
    }

    #[test]
    fn scans_all_fields_including_repro_command_and_lists() {
        let token = ["ghp_", "1234567890abcdefghij1234567890"].concat();
        let mut env = blank_envelope();
        env.dead_ends.push(format!("tried curl with {token}"));
        env.workspace.as_mut().unwrap().repro_command = Some(format!("TOKEN={token} cargo test"));

        let findings = scan_envelope(&env);
        assert!(findings.iter().any(|f| f.field == "dead_ends"));
        assert!(
            findings
                .iter()
                .any(|f| f.field == "workspace.repro_command")
        );
    }

    #[test]
    fn scans_repoless_question_without_workspace_or_next_action() {
        let token = ["sk-ant-", "api03-abcdefghijklmnop123456"].concat();
        let mut env = blank_envelope();
        env.kind = PacketKind::Question;
        env.workspace = None;
        env.next_action = None;
        env.summary = format!("Why does {token} fail?");
        assert!(matches!(
            scrub_envelope(&mut env, false),
            Err(RelayError::SecretDetected {
                field: "summary",
                rule: "anthropic_api_key"
            })
        ));
    }
}
