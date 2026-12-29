import { useEffect, useRef, useState } from "react";
import { AGENTS, isStrandOnline } from "../lib/agents";
import type { StrandDoc } from "../lib/types";

interface Props {
  strands: StrandDoc[];
  selfUid: string;
  onPush: (targetStrand: StrandDoc, msg: string) => Promise<void>;
  onAsk: (targetStrand: StrandDoc, question: string) => Promise<void>;
}

export function PresenceStrip({ strands, selfUid, onPush, onAsk }: Props) {
  const [openPop, setOpenPop] = useState<{ strandId: string; mode: "push" | "ask" } | null>(
    null
  );
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const rootRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    function onDocClick(e: MouseEvent) {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpenPop(null);
      }
    }
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") setOpenPop(null);
    }
    document.addEventListener("click", onDocClick);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("click", onDocClick);
      document.removeEventListener("keydown", onKey);
    };
  }, []);

  async function handleSubmit(e: React.FormEvent, strand: StrandDoc, mode: "push" | "ask") {
    e.preventDefault();
    const txt = draft.trim();
    if (!txt) return;
    setBusy(true);
    try {
      if (mode === "push") await onPush(strand, txt);
      else await onAsk(strand, txt);
      setDraft("");
      setOpenPop(null);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div ref={rootRef} className="flex flex-wrap items-center gap-2 min-w-0">
      {strands.map((s) => {
        const ag = AGENTS[s.agent] || AGENTS.ag;
        const isSelf = s.uid === selfUid;
        const online = isStrandOnline(s.lastSeenAt, s.detached);
        const popOpen = openPop?.strandId === s.id;
        const popMode = popOpen ? openPop.mode : "push";

        return (
          <div
            key={s.id}
            className="relative inline-flex items-center gap-2 px-2.5 py-1.5 rounded-full quiet-pill text-xs"
          >
            <span
              className={`w-2 h-2 rounded-full shrink-0 ${
                online ? `${ag.dot} live-dot` : "bg-[var(--muted-foreground)] opacity-50"
              }`}
            />
            <span className="font-medium truncate max-w-[110px]">{s.person}</span>
            <span className="text-[var(--muted-foreground)] hidden xl:inline">
              {ag.name}
            </span>
            {online ? (
              <span className="inline-flex items-center gap-[2px] px-0.5" aria-hidden="true">
                <span className={`wave-bar ${ag.dot}`} style={{ animationDelay: "0ms" }} />
                <span className={`wave-bar ${ag.dot}`} style={{ animationDelay: "220ms" }} />
              </span>
            ) : (
              <span className="text-[var(--muted-foreground)]">offline</span>
            )}
            {!isSelf && (
              <>
                <button
                  type="button"
                  onClick={() => {
                    setDraft("");
                    setOpenPop(
                      popOpen && popMode === "push"
                        ? null
                        : { strandId: s.id, mode: "push" }
                    );
                  }}
                  className="pressable px-1.5 py-0.5 rounded-md bg-[var(--card)] text-[var(--foreground)] font-medium"
                >
                  Push
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setDraft("");
                    setOpenPop(
                      popOpen && popMode === "ask"
                        ? null
                        : { strandId: s.id, mode: "ask" }
                    );
                  }}
                  className="pressable text-[var(--muted-foreground)] hover-ink px-1"
                >
                  Ask
                </button>
                <div
                  className="anchored-pop p-3 space-y-2.5"
                  data-open={popOpen ? "true" : "false"}
                >
                  <div className="flex items-center justify-between text-xs">
                    <span className="font-medium">
                      {popMode === "push" ? `Push to ${s.person}` : `Ask ${ag.name}`}
                    </span>
                    <button
                      type="button"
                      onClick={() => setOpenPop(null)}
                      className="text-[var(--muted-foreground)] hover-ink"
                    >
                      Esc
                    </button>
                  </div>
                  <form
                    onSubmit={(e) => handleSubmit(e, s, popMode)}
                    className="space-y-2"
                  >
                    <textarea
                      rows={2}
                      required
                      value={draft}
                      onChange={(e) => setDraft(e.target.value)}
                      placeholder={
                        popMode === "push"
                          ? "Flag a bug or handoff..."
                          : "Ask their live session..."
                      }
                      className="inset-field w-full px-2.5 py-1.5 rounded-lg text-xs text-[var(--foreground)] placeholder:text-[var(--placeholder)] resize-none"
                    />
                    <div className="flex justify-end gap-1.5">
                      <button
                        type="button"
                        onClick={() => setOpenPop(null)}
                        className="pressable px-2.5 py-1 rounded-md text-xs text-[var(--muted-foreground)]"
                      >
                        Cancel
                      </button>
                      <button
                        type="submit"
                        disabled={busy}
                        className="pressable px-3 py-1 rounded-md bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium disabled:opacity-50"
                      >
                        {popMode === "push" ? "Push" : "Ask"}
                      </button>
                    </div>
                  </form>
                </div>
              </>
            )}
          </div>
        );
      })}
    </div>
  );
}
