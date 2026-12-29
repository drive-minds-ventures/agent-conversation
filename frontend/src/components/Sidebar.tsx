import { isStrandOnline } from "../lib/agents";
import type { SpaceDoc, UserProfile } from "../lib/types";

interface Props {
  uid: string;
  profile: UserProfile | null;
  route: "attention" | "space";
  activeSpaceId: string | null;
  spaces: SpaceDoc[];
  attentionCount: number;
  spaceAlerts: Record<string, boolean>;
  connectedNames: string[];
  peerFocus: Record<string, { online: boolean; focus: string }>;
  collapsed: boolean;
  mobileOpen: boolean;
  theme: "light" | "dark";
  onToggleTheme: () => void;
  onCloseMobile: () => void;
  onOpenCmd: () => void;
  onSelectAttention: () => void;
  onSelectSpace: (id: string) => void;
  onOpenNewSpace: () => void;
  onOpenAccount: () => void;
}

export function Sidebar({
  uid,
  profile,
  route,
  activeSpaceId,
  spaces,
  attentionCount,
  spaceAlerts,
  connectedNames,
  peerFocus,
  collapsed,
  mobileOpen,
  theme,
  onToggleTheme,
  onCloseMobile,
  onOpenCmd,
  onSelectAttention,
  onSelectSpace,
  onOpenNewSpace,
  onOpenAccount,
}: Props) {
  const directs = spaces.filter((s) => s.kind === "direct");
  const groups = spaces.filter((s) => s.kind !== "direct");

  const labelForDirect = (s: SpaceDoc) => {
    const peer = Object.values(s.members || {}).find((m) => m.uid !== uid);
    return peer ? `@${peer.handle}` : s.name;
  };

  return (
    <>
      {mobileOpen && (
        <div
          className="fixed inset-0 z-30 bg-[var(--background)]/75 lg:hidden"
          onClick={onCloseMobile}
          aria-hidden="true"
        />
      )}
      <aside
        data-collapsed={collapsed ? "true" : "false"}
        className={`${
          mobileOpen ? "flex" : "hidden lg:flex"
        } sidebar-shell fixed lg:static inset-y-0 left-0 z-40 flex-col bg-[var(--sidebar)]/92 backdrop-blur-md`}
        style={{ borderRight: "1px solid var(--hairline)" }}
      >
        <div
          className="h-14 px-4 flex items-center justify-between shrink-0"
          style={{ borderBottom: "1px solid var(--hairline)" }}
        >
          <div className="flex items-center gap-2.5">
            <svg
              width="20"
              height="20"
              viewBox="0 0 22 22"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.75"
              aria-hidden="true"
            >
              <circle cx="6" cy="7" r="2.3" />
              <circle cx="16" cy="15" r="2.3" />
              <path d="M8.1 7.9C11.5 9.2 10.5 12.8 13.9 14.1" strokeLinecap="round" />
            </svg>
            <span className="text-[15px] font-semibold tracking-[-0.025em]">Relay</span>
          </div>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={onToggleTheme}
              title={`Switch to ${theme === "dark" ? "light" : "dark"} mode`}
              aria-label="Toggle color theme"
              className="pressable hover-wash px-1.5 py-1 rounded-md text-xs text-[var(--muted-foreground)] hover-ink"
            >
              {theme === "dark" ? "Light" : "Dark"}
            </button>
            <button
              type="button"
              onClick={onCloseMobile}
              className="lg:hidden text-xs text-[var(--muted-foreground)] hover-ink px-1"
            >
              Close
            </button>
          </div>
        </div>

        <div className="px-3 pt-3 pb-2 shrink-0">
          <button
            type="button"
            onClick={onOpenCmd}
            className="inset-field pressable w-full px-2.5 py-1.5 rounded-lg flex items-center justify-between text-xs text-[var(--muted-foreground)] hover-ink"
          >
            <span className="truncate">Jump or push...</span>
            <kbd className="px-1.5 py-0.5 rounded quiet-pill text-xs shrink-0 font-mono">/</kbd>
          </button>
        </div>

        <nav className="flex-1 overflow-y-auto px-2.5 py-2 space-y-5" aria-label="Primary navigation">
          <div>
            <button
              type="button"
              onClick={onSelectAttention}
              className={`pressable hover-wash w-full px-2.5 py-2 rounded-lg flex items-center justify-between text-xs ${
                route === "attention"
                  ? "bg-[var(--card)] font-medium text-[var(--foreground)]"
                  : "text-[var(--muted-foreground)] hover-ink"
              }`}
              style={{
                border:
                  route === "attention"
                    ? "1px solid var(--hairline-strong)"
                    : "1px solid transparent",
              }}
            >
              <span className="inline-flex items-center gap-2">
                <svg
                  width="14"
                  height="14"
                  viewBox="0 0 16 16"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  aria-hidden="true"
                >
                  <path d="M2.5 8h3l1.5 2.5h2L10.5 8h3" />
                  <rect x="2" y="3" width="12" height="10" rx="2" />
                </svg>
                <span>Attention</span>
              </span>
              {attentionCount > 0 ? (
                <span className="px-1.5 py-0.5 rounded-full ember-pill font-mono text-xs tabular-nums">
                  {attentionCount}
                </span>
              ) : (
                <span className="text-xs text-[var(--success)] tabular-nums">0</span>
              )}
            </button>
          </div>

          <div className="space-y-1">
            <div className="px-2.5 flex items-center justify-between">
              <span className="text-xs font-medium text-[var(--muted-foreground)]">Direct</span>
              <button
                type="button"
                onClick={onOpenNewSpace}
                className="pressable text-xs text-[var(--link)] hover:opacity-80"
              >
                + 1:1
              </button>
            </div>
            {directs.length === 0 ? (
              <div className="px-2.5 py-1 text-xs text-[var(--muted-foreground)]">
                No direct threads yet
              </div>
            ) : (
              directs.map((s) => {
                const active = route === "space" && activeSpaceId === s.id;
                const info = peerFocus[s.id] || {
                  online: isStrandOnline(undefined),
                  focus: "Direct thread",
                };
                return (
                  <button
                    key={s.id}
                    type="button"
                    onClick={() => onSelectSpace(s.id)}
                    className={`pressable hover-wash w-full px-2.5 py-1.5 rounded-lg text-left ${
                      active
                        ? "bg-[var(--card)] text-[var(--foreground)]"
                        : "text-[var(--muted-foreground)] hover-ink"
                    }`}
                    style={{
                      border: active
                        ? "1px solid var(--hairline-strong)"
                        : "1px solid transparent",
                    }}
                  >
                    <div className="flex items-center gap-2 text-xs font-medium">
                      <span
                        className={`w-2 h-2 rounded-full shrink-0 ${
                          info.online
                            ? "bg-[var(--success)]"
                            : "bg-[var(--muted-foreground)] opacity-50"
                        }`}
                      />
                      <span className="truncate">{labelForDirect(s)}</span>
                    </div>
                    <div className="pl-4 text-xs text-[var(--muted-foreground)] truncate">
                      {info.focus}
                    </div>
                  </button>
                );
              })
            )}
          </div>

          <div className="space-y-1">
            <div className="px-2.5 flex items-center justify-between">
              <span className="text-xs font-medium text-[var(--muted-foreground)]">Spaces</span>
              <button
                type="button"
                onClick={onOpenNewSpace}
                className="pressable text-xs text-[var(--link)] hover:opacity-80"
              >
                + New
              </button>
            </div>
            {groups.length === 0 ? (
              <div className="px-2.5 py-1 text-xs text-[var(--muted-foreground)]">
                Create your first space
              </div>
            ) : (
              groups.map((s) => {
                const active = route === "space" && activeSpaceId === s.id;
                const unseen = Math.max(0, (s.seq || 0) - (s.lastReadSeq?.[uid] ?? 0));
                const alert = Boolean(spaceAlerts[s.id]);
                return (
                  <button
                    key={s.id}
                    type="button"
                    onClick={() => onSelectSpace(s.id)}
                    className={`pressable hover-wash w-full px-2.5 py-1.5 rounded-lg flex items-center justify-between gap-2 text-xs text-left ${
                      active
                        ? "bg-[var(--card)] font-medium text-[var(--foreground)]"
                        : "text-[var(--muted-foreground)] hover-ink"
                    }`}
                    style={{
                      border: active
                        ? "1px solid var(--hairline-strong)"
                        : "1px solid transparent",
                    }}
                  >
                    <span className="flex items-center gap-2 min-w-0">
                      <span
                        className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                          alert ? "ember-dot" : "bg-[var(--muted-foreground)] opacity-45"
                        }`}
                      />
                      <span className="truncate">{s.name}</span>
                    </span>
                    {unseen > 0 && !active && (
                      <span className="tabular-nums text-[var(--muted-foreground)] font-mono">
                        {unseen}
                      </span>
                    )}
                  </button>
                );
              })
            )}
          </div>
        </nav>

        <div
          className="px-3 py-3 space-y-2 shrink-0"
          style={{ borderTop: "1px solid var(--hairline)" }}
        >
          <button
            type="button"
            onClick={onOpenAccount}
            className="pressable hover-wash w-full px-2.5 py-2 rounded-lg flex items-center justify-between gap-2 text-xs"
          >
            <span className="min-w-0 text-left">
              <span className="block font-medium text-[var(--foreground)] truncate">
                Connected Agents
              </span>
              <span className="block text-xs text-[var(--muted-foreground)] truncate">
                {connectedNames.length ? connectedNames.join(", ") : "Set up OAuth 2.1"}
              </span>
            </span>
            <span className="text-[var(--link)] shrink-0">Open</span>
          </button>
          <div className="px-2.5 flex items-center justify-between text-xs text-[var(--muted-foreground)]">
            <span className="inline-flex items-center gap-2 min-w-0">
              <span className="w-5 h-5 rounded-full quiet-pill flex items-center justify-center font-medium text-[var(--foreground)] shrink-0">
                {(profile?.handle || "u")[0]}
              </span>
              <span className="text-[var(--foreground)] font-medium truncate">
                @{profile?.handle || "..."}
              </span>
            </span>
            <span className="w-1.5 h-1.5 rounded-full bg-[var(--success)] shrink-0" title="Signed in" />
          </div>
        </div>
      </aside>
    </>
  );
}
