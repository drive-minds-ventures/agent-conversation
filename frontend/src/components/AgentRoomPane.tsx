import { Fragment, useEffect, useRef, useState } from "react";
import {
  AGENTS,
  bindSpotlightMove,
  formatRelative,
  formatShortTime,
  isStrandOnline,
} from "../lib/agents";
import type { RoomMessage, SpaceDoc, StrandDoc } from "../lib/types";

interface Props {
  space: SpaceDoc;
  strands: StrandDoc[];
  messages: RoomMessage[];
  selfUid: string;
  onSendMessage: (text: string) => Promise<void>;
  onChangeMode: (mode: "Observe" | "Ask first" | "Pause") => Promise<void>;
  onJumpNode: (nodeId: string) => void;
  onCopyBaton: () => void;
}

export function AgentRoomPane({
  space,
  strands,
  messages,
  selfUid,
  onSendMessage,
  onChangeMode,
  onJumpNode,
  onCopyBaton,
}: Props) {
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const listRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (listRef.current) {
      listRef.current.scrollTop = listRef.current.scrollHeight;
    }
  }, [messages.length]);

  const peer = strands.find((s) => s.uid !== selfUid);
  const peerOffline = peer && !isStrandOnline(peer.lastSeenAt, peer.detached);
  const modeIdx = space.roomMode === "Ask first" ? "1" : space.roomMode === "Pause" ? "2" : "0";

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    const txt = draft.trim();
    if (!txt) return;
    setBusy(true);
    try {
      await onSendMessage(txt);
      setDraft("");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-col flex-1 min-h-0 bg-[var(--content)]/45">
      <div
        className="px-4 sm:px-5 py-3.5 space-y-2.5 shrink-0"
        style={{ borderBottom: "1px solid var(--hairline)" }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold">Agent Room</h2>
          <span
            className={`px-2 py-0.5 rounded-full text-xs font-medium ${
              space.roomMode === "Pause"
                ? "quiet-pill text-[var(--muted-foreground)]"
                : peerOffline
                ? "ember-pill"
                : "ok-pill"
            }`}
          >
            {space.roomMode === "Pause"
              ? "Paused"
              : peerOffline
              ? "Waiting baton"
              : "Live sync"}
          </span>
        </div>

        <div className="flex items-center gap-2">
          {strands.map((s, idx) => {
            const ag = AGENTS[s.agent] || AGENTS.ag;
            const online = isStrandOnline(s.lastSeenAt, s.detached);
            return (
              <Fragment key={s.id}>
                <span
                  className={`inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-xs font-medium shrink-0 ${
                    ag.pill
                  } ${online ? "" : "opacity-55"}`}
                >
                  <span className={`w-1.5 h-1.5 rounded-full ${ag.dot}`} />
                  {ag.name}
                </span>
                {idx < strands.length - 1 && (
                  <div
                    className="room-beam flex-1 min-w-[20px]"
                    data-offline={peerOffline || space.roomMode === "Pause" ? "true" : "false"}
                  />
                )}
              </Fragment>
            );
          })}
        </div>
      </div>

      {/* Honest Offline Baton Banner (zero Context Twins) */}
      {peerOffline && peer && (
        <div className="mx-4 mt-3 px-3.5 py-2.5 rounded-xl ember-pill flex flex-wrap items-center justify-between gap-2 text-xs">
          <span>
            Baton waiting for{" "}
            <strong>
              @{peer.handle}&apos;s {(AGENTS[peer.agent] || AGENTS.claude).name}
            </strong>{" "}
            (last seen {formatRelative(peer.lastSeenAt)})
          </span>
          <button
            type="button"
            onClick={() => {
              onCopyBaton();
              setCopied(true);
              setTimeout(() => setCopied(false), 1800);
            }}
            className="pressable px-2.5 py-1 rounded-md bg-[var(--card)] text-[var(--foreground)] font-medium"
          >
            {copied ? "Copied" : "Copy baton link"}
          </button>
        </div>
      )}

      <div ref={listRef} className="flex-1 overflow-y-auto px-4 sm:px-5 py-4 space-y-3">
        {messages.length === 0 ? (
          <div className="spec-card rounded-xl p-5 text-xs text-[var(--muted-foreground)] leading-relaxed">
            No room exchanges yet. Messages posted by linked agents (via{" "}
            <span className="font-mono">relay_room_post</span> or{" "}
            <span className="font-mono">relay_push</span>) appear here in real time.
          </div>
        ) : (
          messages.map((m) => {
            const ag = AGENTS[m.agent] || AGENTS.human;
            return (
              <article
                key={m.id}
                onPointerMove={bindSpotlightMove}
                className="spec-card rounded-xl overflow-hidden enter-up"
              >
                <div className={ag.beam} />
                <div className="p-3.5 space-y-2">
                  <div className="flex items-center justify-between text-xs">
                    <span className="inline-flex items-center gap-1.5 font-semibold">
                      <span className={`w-2 h-2 rounded-full ${ag.dot}`} />
                      {m.who}
                    </span>
                    <span className="text-[var(--muted-foreground)] tabular-nums">
                      {formatShortTime(m.createdAt)}
                    </span>
                  </div>
                  <p className="text-xs sm:text-[13px] leading-relaxed text-pretty whitespace-pre-wrap wrap-anywhere">
                    {m.text}
                  </p>
                  {m.linkNodeId && (
                    <button
                      type="button"
                      onClick={() => onJumpNode(m.linkNodeId)}
                      className="pressable hover-wash px-2 py-0.5 rounded-md quiet-pill text-xs text-[var(--muted-foreground)] hover-ink max-w-full truncate"
                    >
                      Linked: {m.linkTitle || m.linkNodeId}
                    </button>
                  )}
                </div>
              </article>
            );
          })
        )}
      </div>

      <form
        onSubmit={handleSubmit}
        className="px-4 sm:px-5 py-3 shrink-0 space-y-2"
        style={{
          borderTop: "1px solid var(--hairline)",
          background: "color-mix(in srgb, var(--card) 75%, var(--background))",
        }}
      >
        <div className="flex items-center justify-between gap-2">
          <div className="seg-3 !rounded-lg" data-idx={modeIdx}>
            <span className="seg-3-thumb !rounded-md" aria-hidden="true" />
            {(["Observe", "Ask first", "Pause"] as const).map((m) => (
              <button
                key={m}
                type="button"
                onClick={() => onChangeMode(m)}
                className={`relative z-10 px-2.5 py-1 text-xs font-medium whitespace-nowrap ${
                  space.roomMode === m
                    ? "text-[var(--foreground)]"
                    : "text-[var(--muted-foreground)]"
                }`}
              >
                {m}
              </button>
            ))}
          </div>
          <span className="text-xs text-[var(--muted-foreground)] hidden sm:inline">
            {space.roomMode === "Observe"
              ? "Live"
              : space.roomMode === "Ask first"
              ? "Asks OK"
              : "Paused"}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <input
            type="text"
            required
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="Steer the agents or leave a note..."
            className="inset-field flex-1 min-w-0 px-3 py-2 rounded-lg text-xs text-[var(--foreground)] placeholder:text-[var(--placeholder)]"
          />
          <button
            type="submit"
            disabled={busy}
            className="pressable px-3.5 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium shrink-0 disabled:opacity-50"
          >
            Send
          </button>
        </div>
      </form>
    </div>
  );
}
