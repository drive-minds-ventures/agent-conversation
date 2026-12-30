import { useEffect, useState } from "react";
import { AGENTS } from "../lib/agents";
import { apiFetch, delJson, postJson, putJson } from "../lib/api";
import { ClaudePushSection } from "./ClaudePushSection";
import type {
  AllowedEmailEntry,
  OAuthSession,
  SpaceDoc,
  StrandDoc,
  TimelineEvent,
  TokenMeta,
  UserProfile,
} from "../lib/types";

export function DrawerShell({
  open,
  onClose,
  children,
}: {
  open: boolean;
  onClose: () => void;
  children: React.ReactNode;
}) {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  return (
    <div
      data-open={open ? "true" : "false"}
      className="drawer-scrim fixed inset-0 z-50 flex justify-end"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <aside
        data-open={open ? "true" : "false"}
        role="dialog"
        aria-modal="true"
        className="drawer-sheet w-full max-w-md h-full flex flex-col overflow-y-auto"
      >
        {children}
      </aside>
    </div>
  );
}

export function NodeDetailContent({
  node,
  strands,
  selfUid,
  onClose,
  onQueuePull,
  onOpenPush,
}: {
  node: TimelineEvent;
  strands: StrandDoc[];
  selfUid: string;
  onClose: () => void;
  onQueuePull: (nodeId: string) => void;
  onOpenPush: () => void;
}) {
  const strand = strands.find((s) => s.id === node.strandId) || strands[0];
  const isSelf = strand?.uid === selfUid;
  const agName = strand ? (AGENTS[strand.agent] || AGENTS.ag).name : "Agent";

  return (
    <>
      <div
        className="px-5 py-4 flex items-start justify-between gap-3"
        style={{ borderBottom: "1px solid var(--hairline)" }}
      >
        <div className="flex-1 min-w-0">
          <div className="text-xs text-[var(--muted-foreground)] truncate">
            {strand?.person || "Member"} / {agName}
          </div>
          <h3 className="text-base font-semibold mt-0.5 wrap-anywhere">{node.title}</h3>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="text-xs text-[var(--muted-foreground)] hover-ink px-1 shrink-0"
        >
          Close
        </button>
      </div>
      <div className="p-5 space-y-4 text-xs">
        {node.summary && (
          <p className="text-[var(--foreground)] leading-relaxed font-medium wrap-anywhere">
            {node.summary}
          </p>
        )}
        {node.detail && (
          <p className="text-[var(--muted-foreground)] leading-relaxed whitespace-pre-wrap wrap-anywhere">
            {node.detail}
          </p>
        )}
        {node.signals && node.signals.length > 0 && (
          <div className="space-y-1.5">
            {node.signals.map((sig, i) => (
              <div
                key={i}
                className="inset-field px-3 py-1.5 rounded-lg font-mono text-[var(--code-foreground)] wrap-anywhere"
              >
                {sig}
              </div>
            ))}
          </div>
        )}
        {!isSelf ? (
          <div className="space-y-2 pt-2">
            <button
              type="button"
              onClick={() => onQueuePull(node.id)}
              className="pressable w-full px-3.5 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] font-medium"
            >
              Queue pull for my agent
            </button>
            <button
              type="button"
              onClick={() => {
                onClose();
                onOpenPush();
              }}
              className="pressable hover-wash w-full px-3.5 py-2 rounded-lg quiet-pill font-medium"
            >
              Push note to this node
            </button>
          </div>
        ) : (
          <p className="text-[var(--muted-foreground)]">
            Lives on your active session track.
          </p>
        )}
      </div>
    </>
  );
}

export function RulesDrawerContent({
  space,
  onClose,
  onAddRule,
  onDeleteRule,
  onLockDecision,
}: {
  space: SpaceDoc;
  onClose: () => void;
  onAddRule: (label: string) => Promise<void>;
  onDeleteRule: (ruleId: string) => Promise<void>;
  onLockDecision: (decisionId: string, choice: string) => Promise<void>;
}) {
  const [newRule, setNewRule] = useState("");
  const [busy, setBusy] = useState(false);
  const openDecs = (space.openDecisions || []).filter((d) => !d.locked);

  async function submitRule(e: React.FormEvent) {
    e.preventDefault();
    const val = newRule.trim();
    if (!val) return;
    setBusy(true);
    try {
      await onAddRule(val);
      setNewRule("");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <div
        className="px-5 py-4 flex items-center justify-between"
        style={{ borderBottom: "1px solid var(--hairline)" }}
      >
        <h3 className="text-base font-semibold">
          Rules ({space.rules?.length || 0})
        </h3>
        <button
          type="button"
          onClick={onClose}
          className="text-xs text-[var(--muted-foreground)] hover-ink px-1"
        >
          Close
        </button>
      </div>
      <div className="p-5 space-y-6 text-xs">
        <section className="space-y-2">
          <div className="font-medium text-[var(--muted-foreground)]">
            Locked rules synced to all agents
          </div>
          {(space.rules || []).length === 0 ? (
            <p className="text-[var(--muted-foreground)]">No locked rules yet.</p>
          ) : (
            (space.rules || []).map((rl) => (
              <div
                key={rl.id}
                className="px-3 py-2.5 rounded-xl bg-[var(--background)] flex items-center justify-between gap-2"
                style={{ border: "1px solid var(--hairline)" }}
              >
                <div className="min-w-0">
                  <div className="font-medium truncate">{rl.label}</div>
                  <div className="text-[var(--muted-foreground)] truncate">
                    {rl.source}
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => onDeleteRule(rl.id)}
                  className="pressable text-[var(--muted-foreground)] hover-ink shrink-0"
                >
                  Unlock
                </button>
              </div>
            ))
          )}
          <form onSubmit={submitRule} className="flex items-center gap-2 pt-1">
            <input
              type="text"
              required
              value={newRule}
              onChange={(e) => setNewRule(e.target.value)}
              placeholder="Add hard rule..."
              className="inset-field flex-1 min-w-0 px-3 py-1.5 rounded-lg text-xs"
            />
            <button
              type="submit"
              disabled={busy}
              className="pressable px-3 py-1.5 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] font-medium disabled:opacity-50"
            >
              Lock
            </button>
          </form>
        </section>

        {openDecs.length > 0 && (
          <section className="space-y-2">
            <div className="font-medium text-[var(--muted-foreground)]">
              Open decisions
            </div>
            {openDecs.map((d) => (
              <div
                key={d.id}
                className="p-3 rounded-xl bg-[var(--background)] space-y-2"
                style={{ border: "1px solid var(--hairline)" }}
              >
                <div className="font-semibold wrap-anywhere">{d.label}</div>
                <div className="flex flex-wrap gap-1.5">
                  <button
                    type="button"
                    onClick={() => onLockDecision(d.id, d.optA)}
                    className="pressable hover-wash px-2.5 py-1 rounded-md quiet-pill font-medium"
                  >
                    Lock: {d.optA}
                  </button>
                  <button
                    type="button"
                    onClick={() => onLockDecision(d.id, d.optB)}
                    className="pressable hover-wash px-2.5 py-1 rounded-md quiet-pill font-medium"
                  >
                    Lock: {d.optB}
                  </button>
                </div>
              </div>
            ))}
          </section>
        )}
      </div>
    </>
  );
}

export function ConnectedAgentsDrawerContent({
  profile,
  email,
  isAdmin,
  mcpUrl,
  sessions,
  tokens,
  onClose,
  onRefreshMe,
  onOpenOnboarding,
  onSignOut,
  onToast,
  onCopy,
}: {
  profile: UserProfile;
  email: string;
  isAdmin: boolean;
  mcpUrl: string;
  sessions: OAuthSession[];
  tokens: TokenMeta[];
  onClose: () => void;
  onRefreshMe: () => Promise<void>;
  onOpenOnboarding: () => void;
  onSignOut: () => void;
  onToast: (msg: string) => void;
  onCopy: (text: string, label: string) => void;
}) {
  const [showCli, setShowCli] = useState(false);
  const [tokenLabel, setTokenLabel] = useState("Claude Code CLI");
  const [newRawToken, setNewRawToken] = useState<string | null>(null);
  const [handleInput, setHandleInput] = useState(profile.handle);
  const [nameInput, setNameInput] = useState(profile.displayName);
  const [allowed, setAllowed] = useState<AllowedEmailEntry[]>([]);
  const [newEmail, setNewEmail] = useState("");

  useEffect(() => {
    setHandleInput(profile.handle);
    setNameInput(profile.displayName);
  }, [profile.handle, profile.displayName]);

  useEffect(() => {
    if (!isAdmin) return;
    apiFetch<{ members: AllowedEmailEntry[] }>("/api/members")
      .then((d) => setAllowed(d.members || []))
      .catch(() => {});
  }, [isAdmin]);

  async function saveProfile(e: React.FormEvent) {
    e.preventDefault();
    try {
      await putJson("/api/profile", {
        handle: handleInput,
        displayName: nameInput,
        aliases: profile.aliases || [],
      });
      await onRefreshMe();
      onToast("Profile updated");
    } catch (err) {
      onToast(err instanceof Error ? err.message : "Could not update profile");
    }
  }

  async function createToken(e: React.FormEvent) {
    e.preventDefault();
    try {
      const res = await postJson<{ token: string }>("/api/tokens", {
        label: tokenLabel,
      });
      setNewRawToken(res.token);
      await onRefreshMe();
      onToast("Personal token created");
    } catch (err) {
      onToast(err instanceof Error ? err.message : "Failed to create token");
    }
  }

  async function revokeToken(id: string) {
    await delJson(`/api/tokens/${id}`);
    await onRefreshMe();
    onToast("Token revoked");
  }

  async function revokeSession(id: string) {
    await delJson(`/api/oauth/sessions/${id}`);
    await onRefreshMe();
    onToast("OAuth session revoked");
  }

  async function addAllowedEmail(e: React.FormEvent) {
    e.preventDefault();
    if (!newEmail.trim()) return;
    try {
      await postJson("/api/members", { email: newEmail.trim() });
      setNewEmail("");
      const d = await apiFetch<{ members: AllowedEmailEntry[] }>("/api/members");
      setAllowed(d.members || []);
      onToast("Added to allowlist");
    } catch (err) {
      onToast(err instanceof Error ? err.message : "Could not add email");
    }
  }

  async function removeAllowedEmail(em: string) {
    await delJson(`/api/members/${encodeURIComponent(em)}`);
    setAllowed((prev) => prev.filter((x) => x.email !== em));
    onToast("Removed from allowlist");
  }

  const connectors = [
    { name: "Antigravity Web", detail: "OAuth 2.1 + Dynamic Client Registration" },
    { name: "Claude Web", detail: "OAuth 2.1 + PKCE Custom Connector" },
    { name: "ChatGPT Web", detail: "OAuth 2.1 Plugin Connector" },
  ];

  return (
    <>
      <div
        className="px-5 py-4 flex items-center justify-between"
        style={{ borderBottom: "1px solid var(--hairline)" }}
      >
        <div>
          <h3 className="text-base font-semibold">Connected Agents</h3>
          <div className="text-xs text-[var(--muted-foreground)]">
            Account-level OAuth 2.1 for @{profile.handle}
          </div>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="text-xs text-[var(--muted-foreground)] hover-ink px-1"
        >
          Close
        </button>
      </div>

      <div className="p-5 space-y-5 text-xs">
        <section className="space-y-2">
          <div className="font-medium text-[var(--muted-foreground)]">
            MCP Connector URL (paste in any web agent)
          </div>
          <div className="flex items-center gap-2">
            <div className="inset-field flex-1 min-w-0 px-3 py-2 rounded-lg font-mono text-[var(--code-foreground)] truncate">
              {mcpUrl}
            </div>
            <button
              type="button"
              onClick={() => onCopy(mcpUrl, "Connector URL copied")}
              className="pressable px-3 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] font-medium shrink-0"
            >
              Copy
            </button>
          </div>
          <div className="space-y-2 pt-1">
            {connectors.map((c) => {
              const active = sessions.some((s) =>
                s.clientName.toLowerCase().includes(c.name.split(" ")[0].toLowerCase())
              );
              return (
                <div
                  key={c.name}
                  className="p-3 rounded-xl bg-[var(--background)] flex items-center justify-between gap-2"
                  style={{ border: "1px solid var(--hairline)" }}
                >
                  <div>
                    <div className="font-medium">{c.name}</div>
                    <div className="text-[var(--muted-foreground)]">{c.detail}</div>
                  </div>
                  <span
                    className={`px-2 py-0.5 rounded-md font-medium ${
                      active ? "ok-pill" : "quiet-pill text-[var(--muted-foreground)]"
                    }`}
                  >
                    {active ? "Connected" : "Ready"}
                  </span>
                </div>
              );
            })}
          </div>
        </section>

        <ClaudePushSection onToast={onToast} onCopy={onCopy} />

        {sessions.length > 0 && (
          <section className="space-y-2">
            <div className="font-medium text-[var(--muted-foreground)]">
              Active OAuth 2.1 sessions
            </div>
            {sessions.map((s) => (
              <div
                key={s.id}
                className="px-3 py-2 rounded-xl bg-[var(--background)] flex items-center justify-between gap-2"
                style={{ border: "1px solid var(--hairline)" }}
              >
                <div className="min-w-0">
                  <div className="font-medium truncate">{s.clientName}</div>
                  <div className="font-mono text-[var(--muted-foreground)]">
                    {s.prefix}…
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => revokeSession(s.id)}
                  className="pressable text-[var(--error)] hover:opacity-80 shrink-0"
                >
                  Revoke
                </button>
              </div>
            ))}
          </section>
        )}

        <section className="space-y-2">
          <button
            type="button"
            onClick={() => setShowCli((v) => !v)}
            className="text-[var(--muted-foreground)] hover-ink font-medium"
          >
            {showCli ? "Hide" : "Using a local CLI?"} Personal Bearer token (ar_)
          </button>
          {showCli && (
            <div className="space-y-2.5 pt-1">
              <form onSubmit={createToken} className="flex items-center gap-2">
                <input
                  type="text"
                  value={tokenLabel}
                  onChange={(e) => setTokenLabel(e.target.value)}
                  placeholder="Token label"
                  className="inset-field flex-1 min-w-0 px-2.5 py-1.5 rounded-lg text-xs"
                />
                <button
                  type="submit"
                  className="pressable px-3 py-1.5 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] font-medium"
                >
                  Mint
                </button>
              </form>
              {newRawToken && (
                <div className="p-2.5 rounded-lg ok-pill space-y-1">
                  <div className="font-medium">Copy once (won&apos;t show again):</div>
                  <div className="font-mono break-all select-all">{newRawToken}</div>
                  <button
                    type="button"
                    onClick={() => onCopy(newRawToken, "Token copied")}
                    className="pressable underline"
                  >
                    Copy token
                  </button>
                </div>
              )}
              {tokens.map((t) => (
                <div
                  key={t.id}
                  className="px-3 py-2 rounded-lg bg-[var(--background)] flex items-center justify-between gap-2"
                  style={{ border: "1px solid var(--hairline)" }}
                >
                  <div className="min-w-0">
                    <div className="font-medium truncate">{t.label}</div>
                    <div className="font-mono text-[var(--muted-foreground)]">
                      {t.prefix}…
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() => revokeToken(t.id)}
                    className="pressable text-[var(--error)]"
                  >
                    Revoke
                  </button>
                </div>
              ))}
            </div>
          )}
        </section>

        <section
          className="space-y-2 pt-4"
          style={{ borderTop: "1px solid var(--hairline)" }}
        >
          <div className="font-medium text-[var(--muted-foreground)]">Your profile</div>
          <form onSubmit={saveProfile} className="space-y-2">
            <div className="grid grid-cols-2 gap-2">
              <input
                type="text"
                required
                value={handleInput}
                onChange={(e) => setHandleInput(e.target.value)}
                placeholder="handle"
                className="inset-field px-2.5 py-1.5 rounded-lg text-xs"
              />
              <input
                type="text"
                required
                value={nameInput}
                onChange={(e) => setNameInput(e.target.value)}
                placeholder="Display name"
                className="inset-field px-2.5 py-1.5 rounded-lg text-xs"
              />
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-[var(--muted-foreground)] truncate">{email}</span>
              <button
                type="submit"
                className="pressable hover-wash px-3 py-1 rounded-md quiet-pill font-medium shrink-0"
              >
                Save
              </button>
            </div>
          </form>
        </section>

        {isAdmin && (
          <section
            className="space-y-2 pt-4"
            style={{ borderTop: "1px solid var(--hairline)" }}
          >
            <div className="font-medium text-[var(--muted-foreground)]">
              Admin: Allowed Google Emails
            </div>
            <form onSubmit={addAllowedEmail} className="flex items-center gap-2">
              <input
                type="email"
                required
                value={newEmail}
                onChange={(e) => setNewEmail(e.target.value)}
                placeholder="friend@gmail.com"
                className="inset-field flex-1 min-w-0 px-2.5 py-1.5 rounded-lg text-xs"
              />
              <button
                type="submit"
                className="pressable px-3 py-1.5 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] font-medium"
              >
                Allow
              </button>
            </form>
            <div className="space-y-1.5">
              {allowed.map((a) => (
                <div
                  key={a.email}
                  className="px-3 py-1.5 rounded-lg bg-[var(--background)] flex items-center justify-between gap-2"
                  style={{ border: "1px solid var(--hairline)" }}
                >
                  <span className="truncate font-mono">{a.email}</span>
                  <button
                    type="button"
                    onClick={() => removeAllowedEmail(a.email)}
                    className="pressable text-[var(--error)] shrink-0"
                  >
                    Remove
                  </button>
                </div>
              ))}
            </div>
          </section>
        )}

        <div
          className="pt-4 space-y-2"
          style={{ borderTop: "1px solid var(--hairline)" }}
        >
          <button
            type="button"
            onClick={() => {
              onClose();
              onOpenOnboarding();
            }}
            className="pressable hover-wash w-full px-3.5 py-2 rounded-lg quiet-pill font-medium"
          >
            Open setup guide
          </button>
          <button
            type="button"
            onClick={onSignOut}
            className="pressable hover-wash w-full px-3.5 py-2 rounded-lg text-[var(--muted-foreground)] hover-ink font-medium"
          >
            Sign out
          </button>
        </div>
      </div>
    </>
  );
}
