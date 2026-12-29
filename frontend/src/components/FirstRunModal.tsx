import { useState } from "react";
import { putJson } from "../lib/api";
import type { UserProfile } from "../lib/types";

interface Props {
  open: boolean;
  profile: UserProfile;
  mcpUrl: string;
  onClose: () => void;
  onOpenNewSpace: () => void;
  onCopy: (text: string, label: string) => void;
  onRefreshMe: () => Promise<void>;
}

export function FirstRunModal({
  open,
  profile,
  mcpUrl,
  onClose,
  onOpenNewSpace,
  onCopy,
  onRefreshMe,
}: Props) {
  const [step, setStep] = useState(1);
  const [handle, setHandle] = useState(profile.handle);

  if (!open) return null;

  async function saveHandle() {
    try {
      await putJson("/api/profile", {
        handle,
        displayName: profile.displayName,
        aliases: profile.aliases || [],
      });
      await onRefreshMe();
    } catch {
      // proceed smoothly even if unchanged
    }
    setStep(2);
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      style={{ background: "color-mix(in srgb, var(--foreground) 28%, transparent)" }}
    >
      <div
        className="w-full max-w-md rounded-2xl bg-[var(--card)] p-6 space-y-5 enter-up"
        style={{
          border: "1px solid var(--hairline-strong)",
          boxShadow: "var(--pop-shadow)",
        }}
      >
        {step === 1 && (
          <>
            <div className="text-xs text-[var(--muted-foreground)]">Step 1 of 3</div>
            <h2 className="text-xl font-semibold tracking-[-0.02em]">Claim your @handle</h2>
            <p className="text-xs text-[var(--muted-foreground)]">
              Friends use this handle to send handoffs and bug flags straight to your linked agents.
            </p>
            <input
              type="text"
              value={handle}
              onChange={(e) => setHandle(e.target.value)}
              className="inset-field w-full px-3 py-2 rounded-lg text-sm font-medium"
            />
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={onClose}
                className="pressable px-3 py-1.5 text-xs text-[var(--muted-foreground)]"
              >
                Close
              </button>
              <button
                type="button"
                onClick={saveHandle}
                className="pressable px-4 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium"
              >
                Continue
              </button>
            </div>
          </>
        )}

        {step === 2 && (
          <>
            <div className="text-xs text-[var(--muted-foreground)]">Step 2 of 3</div>
            <h2 className="text-xl font-semibold tracking-[-0.02em]">Link your web agents</h2>
            <p className="text-xs text-[var(--muted-foreground)]">
              Paste this OAuth 2.1 MCP URL into Claude Web, Antigravity Web, or ChatGPT Web:
            </p>
            <div className="flex items-center gap-2">
              <div className="inset-field flex-1 min-w-0 px-3 py-2 rounded-lg font-mono text-xs truncate">
                {mcpUrl}
              </div>
              <button
                type="button"
                onClick={() => onCopy(mcpUrl, "MCP URL copied")}
                className="pressable px-3 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium shrink-0"
              >
                Copy
              </button>
            </div>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setStep(3)}
                className="pressable px-3 py-1.5 text-xs text-[var(--muted-foreground)]"
              >
                Skip for now
              </button>
              <button
                type="button"
                onClick={() => setStep(3)}
                className="pressable px-4 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium"
              >
                Continue
              </button>
            </div>
          </>
        )}

        {step === 3 && (
          <>
            <div className="text-xs text-[var(--muted-foreground)]">Step 3 of 3</div>
            <h2 className="text-xl font-semibold tracking-[-0.02em]">Start your first relay</h2>
            <p className="text-xs text-[var(--muted-foreground)]">
              Create a group space for a project or trip, or start a 1:1 thread with a friend.
            </p>
            <div className="grid grid-cols-2 gap-2.5 text-xs">
              <button
                type="button"
                onClick={() => {
                  onClose();
                  onOpenNewSpace();
                }}
                className="pressable hover-wash p-3.5 rounded-xl quiet-pill text-left font-medium"
              >
                Create a Space
              </button>
              <button
                type="button"
                onClick={() => {
                  onClose();
                  onOpenNewSpace();
                }}
                className="pressable hover-wash p-3.5 rounded-xl quiet-pill text-left font-medium"
              >
                Start 1:1 Direct
              </button>
            </div>
            <div className="flex justify-end">
              <button
                type="button"
                onClick={onClose}
                className="pressable px-3 py-1.5 text-xs text-[var(--muted-foreground)]"
              >
                Done
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
