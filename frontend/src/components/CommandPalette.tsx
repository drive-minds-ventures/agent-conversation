import { useEffect, useRef, useState } from "react";
import { AGENTS } from "../lib/agents";
import type { SpaceDoc, StrandDoc } from "../lib/types";

interface Props {
  open: boolean;
  spaces: SpaceDoc[];
  activeSpace: SpaceDoc | null;
  strands: StrandDoc[];
  selfUid: string;
  onClose: () => void;
  onJumpAttention: () => void;
  onJumpSpace: (spaceId: string) => void;
  onPush: (targetHandle: string, kind: "bug" | "handoff" | "note", msg: string) => Promise<void>;
}

export function CommandPalette({
  open,
  spaces,
  activeSpace,
  strands,
  selfUid,
  onClose,
  onJumpAttention,
  onJumpSpace,
  onPush,
}: Props) {
  const peers = strands.filter((s) => s.uid !== selfUid);
  const [target, setTarget] = useState("");
  const [kind, setKind] = useState<"bug" | "handoff" | "note">("bug");
  const [msg, setMsg] = useState("");
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (open) {
      setTarget(peers[0]?.handle || "");
      setMsg("");
      inputRef.current?.focus();
    }
  }, [open]);

  if (!open) return null;

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!msg.trim()) return;
    await onPush(target, kind, msg.trim());
    onClose();
  }

  return (
    /* 0ms instant open/close per emil-design-eng keyboard-shortcut rule */
    <div
      className="fixed inset-0 z-50 flex items-start justify-center pt-[12vh] px-4"
      style={{ background: "color-mix(in srgb, var(--foreground) 18%, transparent)" }}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        className="w-full max-w-lg rounded-xl bg-[var(--card)] overflow-hidden"
        style={{
          border: "1px solid var(--hairline-strong)",
          boxShadow: "var(--pop-shadow)",
        }}
      >
        <div
          className="px-4 py-2.5 flex items-center justify-between text-xs"
          style={{ borderBottom: "1px solid var(--hairline)" }}
        >
          <span className="font-medium">
            Quick Push or Jump{activeSpace ? ` · ${activeSpace.name}` : ""}
          </span>
          <button
            type="button"
            onClick={onClose}
            className="text-[var(--muted-foreground)] hover-ink px-1"
          >
            Esc
          </button>
        </div>
        {activeSpace && (
          <form onSubmit={submit} className="p-4 space-y-3">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 text-xs">
              <label className="space-y-1">
                <span className="text-[var(--muted-foreground)]">Target</span>
                <select
                  value={target}
                  onChange={(e) => setTarget(e.target.value)}
                  className="inset-field w-full px-2.5 py-1.5 rounded-lg text-xs text-[var(--foreground)]"
                >
                  {(peers.length ? peers : strands).map((s) => (
                    <option key={s.id} value={s.handle}>
                      @{s.handle} ({(AGENTS[s.agent] || AGENTS.ag).name})
                    </option>
                  ))}
                </select>
              </label>
              <label className="space-y-1">
                <span className="text-[var(--muted-foreground)]">Type</span>
                <select
                  value={kind}
                  onChange={(e) => setKind(e.target.value as "bug" | "handoff" | "note")}
                  className="inset-field w-full px-2.5 py-1.5 rounded-lg text-xs text-[var(--foreground)]"
                >
                  <option value="bug">Bug report</option>
                  <option value="handoff">Handoff</option>
                  <option value="note">Note</option>
                </select>
              </label>
            </div>
            <div className="flex items-center gap-2">
              <input
                ref={inputRef}
                type="text"
                required
                value={msg}
                onChange={(e) => setMsg(e.target.value)}
                placeholder="What should their agent know?"
                className="inset-field flex-1 min-w-0 px-3 py-2 rounded-lg text-xs text-[var(--foreground)] placeholder:text-[var(--placeholder)]"
              />
              <button
                type="submit"
                className="pressable px-4 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium shrink-0"
              >
                Push
              </button>
            </div>
          </form>
        )}
        <div
          className="px-3 py-2 flex flex-wrap gap-1.5"
          style={{ borderTop: "1px solid var(--hairline)" }}
        >
          <button
            type="button"
            onClick={() => {
              onJumpAttention();
              onClose();
            }}
            className="hover-wash px-2 py-1 rounded text-xs text-[var(--muted-foreground)] hover-ink"
          >
            Attention
          </button>
          {spaces.map((s) => (
            <button
              key={s.id}
              type="button"
              onClick={() => {
                onJumpSpace(s.id);
                onClose();
              }}
              className="hover-wash px-2 py-1 rounded text-xs text-[var(--muted-foreground)] hover-ink"
            >
              {s.name}
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}
