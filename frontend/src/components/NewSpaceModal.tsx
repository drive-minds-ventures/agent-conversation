import { useState } from "react";

interface Props {
  open: boolean;
  onClose: () => void;
  onCreate: (kind: "group" | "direct", name: string, inviteHandle: string) => Promise<void>;
}

export function NewSpaceModal({ open, onClose, onCreate }: Props) {
  const [kind, setKind] = useState<"group" | "direct">("group");
  const [name, setName] = useState("");
  const [peer, setPeer] = useState("");
  const [busy, setBusy] = useState(false);

  if (!open) return null;

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      await onCreate(kind, name.trim(), peer.trim());
      setName("");
      setPeer("");
      onClose();
    } finally {
      setBusy(false);
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      style={{ background: "color-mix(in srgb, var(--foreground) 20%, transparent)" }}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        className="w-full max-w-md rounded-xl bg-[var(--card)] p-5 space-y-4 enter-up"
        style={{
          border: "1px solid var(--hairline-strong)",
          boxShadow: "var(--pop-shadow)",
        }}
      >
        <div className="flex items-center justify-between">
          <h2 className="text-base font-semibold">
            {kind === "direct" ? "New 1:1 Direct" : "New Space"}
          </h2>
          <button
            type="button"
            onClick={onClose}
            className="text-xs text-[var(--muted-foreground)] hover-ink px-1"
          >
            Cancel
          </button>
        </div>

        <div className="seg-2 w-full" data-idx={kind === "direct" ? "1" : "0"}>
          <span className="seg-2-thumb" aria-hidden="true" />
          <button
            type="button"
            onClick={() => setKind("group")}
            className="relative z-10 py-1.5 text-xs font-medium"
          >
            Group Space
          </button>
          <button
            type="button"
            onClick={() => setKind("direct")}
            className="relative z-10 py-1.5 text-xs font-medium"
          >
            1:1 Direct
          </button>
        </div>

        <form onSubmit={submit} className="space-y-3 text-xs">
          {kind === "group" && (
            <label className="block space-y-1">
              <span className="text-[var(--muted-foreground)]">Space name</span>
              <input
                type="text"
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="e.g. Launch site or Kyoto trip"
                className="inset-field w-full px-3 py-2 rounded-lg text-xs text-[var(--foreground)] placeholder:text-[var(--placeholder)]"
              />
            </label>
          )}
          <label className="block space-y-1">
            <span className="text-[var(--muted-foreground)]">
              {kind === "direct" ? "Teammate @handle" : "Invite handle (optional)"}
            </span>
            <input
              type="text"
              required={kind === "direct"}
              value={peer}
              onChange={(e) => setPeer(e.target.value)}
              placeholder="@bilguudei"
              className="inset-field w-full px-3 py-2 rounded-lg text-xs text-[var(--foreground)] placeholder:text-[var(--placeholder)]"
            />
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <button
              type="submit"
              disabled={busy}
              className="pressable px-4 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] font-medium disabled:opacity-50"
            >
              {busy
                ? "Creating..."
                : kind === "direct"
                ? "Start Direct"
                : "Create Space"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
