import { useState } from "react";
import { AGENTS } from "../lib/agents";
import type { SpaceDoc, StrandDoc } from "../lib/types";

interface Props {
  space: SpaceDoc;
  strands: StrandDoc[];
  selfUid: string;
  onInviteHandle: (handle: string) => Promise<void>;
  onCopyInviteLink: () => void;
  onChangeRole: (uid: string, role: "member" | "read_only") => Promise<void>;
  onUpdateStrand: (
    strandId: string,
    patch: { cadence?: "Auto" | "Manual" | "Paused"; detached?: boolean }
  ) => Promise<void>;
}

export function AccessSyncView({
  space,
  strands,
  selfUid,
  onInviteHandle,
  onCopyInviteLink,
  onChangeRole,
  onUpdateStrand,
}: Props) {
  const [inviteHandle, setInviteHandle] = useState("");
  const [busy, setBusy] = useState(false);
  const isOwner = space.ownerUid === selfUid;
  const members = Object.values(space.members || {});

  async function handleInvite(e: React.FormEvent) {
    e.preventDefault();
    const h = inviteHandle.trim();
    if (!h) return;
    setBusy(true);
    try {
      await onInviteHandle(h);
      setInviteHandle("");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="flex-1 overflow-y-auto px-4 sm:px-8 py-6">
      <div className="max-w-2xl space-y-7">
        <div className="spec-card rounded-xl px-4 py-3 text-xs text-[var(--muted-foreground)]">
          <strong className="text-[var(--foreground)] font-medium">Private by default.</strong>{" "}
          Unlinked chats never enter{" "}
          <strong className="text-[var(--foreground)] font-medium">{space.name}</strong>.
        </div>

        <section className="space-y-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold">Members &amp; Roles</h2>
            <button
              type="button"
              onClick={onCopyInviteLink}
              className="pressable hover-wash px-2.5 py-1 rounded-md quiet-pill text-xs"
            >
              Copy invite link
            </button>
          </div>
          <div
            className="spec-card rounded-xl overflow-hidden divide-y"
            style={{ borderColor: "var(--hairline)" }}
          >
            {members.map((m) => (
              <div
                key={m.uid}
                className="px-4 py-3 flex flex-wrap items-center justify-between gap-2 text-xs"
                style={{ borderColor: "var(--hairline)" }}
              >
                <div className="flex items-center gap-2.5">
                  <span
                    className={`w-2 h-2 rounded-full ${(AGENTS[m.agent] || AGENTS.ag).dot}`}
                  />
                  <span className="font-medium">@{m.handle}</span>
                  <span className="text-[var(--muted-foreground)]">{m.displayName}</span>
                </div>
                {m.role === "owner" ? (
                  <span className="text-[var(--muted-foreground)]">Owner</span>
                ) : isOwner ? (
                  <select
                    value={m.role}
                    onChange={(e) =>
                      onChangeRole(m.uid, e.target.value as "member" | "read_only")
                    }
                    className="inset-field px-2 py-1 rounded-md text-xs"
                  >
                    <option value="member">Member</option>
                    <option value="read_only">Read-only</option>
                  </select>
                ) : (
                  <span className="text-[var(--muted-foreground)]">
                    {m.role === "read_only" ? "Read-only" : "Member"}
                  </span>
                )}
              </div>
            ))}
          </div>
          <form onSubmit={handleInvite} className="flex items-center gap-2 pt-1">
            <input
              type="text"
              required
              value={inviteHandle}
              onChange={(e) => setInviteHandle(e.target.value)}
              placeholder="Invite @handle..."
              className="inset-field flex-1 min-w-0 px-3 py-1.5 rounded-lg text-xs"
            />
            <button
              type="submit"
              disabled={busy}
              className="pressable px-3.5 py-1.5 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium disabled:opacity-50"
            >
              Invite
            </button>
          </form>
        </section>

        <section className="space-y-2.5">
          <h2 className="text-sm font-semibold">Linked Threads in {space.name}</h2>
          <div
            className="spec-card rounded-xl overflow-hidden divide-y"
            style={{ borderColor: "var(--hairline)" }}
          >
            {strands.map((st) => {
              const canEdit = st.uid === selfUid || isOwner;
              return (
                <div
                  key={st.id}
                  className={`px-4 py-3 flex flex-wrap items-center justify-between gap-2 text-xs ${
                    st.detached ? "opacity-55" : ""
                  }`}
                  style={{ borderColor: "var(--hairline)" }}
                >
                  <div className="min-w-0">
                    <div className="font-medium truncate">
                      {st.threadLabel || st.focus}
                    </div>
                    <div className="text-[var(--muted-foreground)]">
                      @{st.handle} · {st.detached ? "Detached" : (AGENTS[st.agent] || AGENTS.ag).name}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <div className="inline-flex gap-0.5 p-0.5 rounded-md quiet-pill">
                      {(["Auto", "Manual", "Paused"] as const).map((c) => (
                        <button
                          key={c}
                          type="button"
                          disabled={st.detached || !canEdit}
                          onClick={() => onUpdateStrand(st.id, { cadence: c })}
                          className={`pressable px-2 py-0.5 rounded text-xs disabled:opacity-50 ${
                            st.cadence === c && !st.detached
                              ? "bg-[var(--card)] font-medium text-[var(--foreground)]"
                              : "text-[var(--muted-foreground)]"
                          }`}
                        >
                          {c}
                        </button>
                      ))}
                    </div>
                    {canEdit && (
                      <button
                        type="button"
                        onClick={() => onUpdateStrand(st.id, { detached: !st.detached })}
                        className="pressable text-[var(--muted-foreground)] hover-ink px-1"
                      >
                        {st.detached ? "Re-attach" : "Detach"}
                      </button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      </div>
    </div>
  );
}
