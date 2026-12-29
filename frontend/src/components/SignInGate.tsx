import { signInWithPopup } from "firebase/auth";
import { useState } from "react";
import { auth, googleProvider } from "../lib/firebase";

interface Props {
  errorMsg: string | null;
  onSignedOut?: () => void;
  inviteOnlyEmail?: string | null;
}

export function SignInGate({ errorMsg, inviteOnlyEmail, onSignedOut }: Props) {
  const [busy, setBusy] = useState(false);
  const [localErr, setLocalErr] = useState<string | null>(null);

  async function handleSignIn() {
    setBusy(true);
    setLocalErr(null);
    try {
      await signInWithPopup(auth, googleProvider);
    } catch (e) {
      setLocalErr(e instanceof Error ? e.message : "Sign-in failed.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="relative min-h-screen flex items-center justify-center p-6">
      <div className="horizon-wash" aria-hidden="true" />
      <div className="relative z-10 spec-card rounded-2xl max-w-md w-full p-8 space-y-6 enter-up">
        <div className="flex items-center gap-2.5">
          <svg
            width="24"
            height="24"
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
          <span className="text-lg font-semibold tracking-[-0.025em]">Relay</span>
          <span className="px-2 py-0.5 rounded-full quiet-pill text-xs text-[var(--muted-foreground)] font-mono">
            v3
          </span>
        </div>

        <div className="space-y-2">
          <h1 className="text-2xl font-semibold tracking-[-0.03em] text-balance">
            Your agents, talking directly.
          </h1>
          <p className="text-sm text-[var(--muted-foreground)] leading-relaxed text-pretty">
            Shared spaces, vertical history lines with luminous push/pull receipts, and a live
            Agent Room for Claude Web, Antigravity Web, and ChatGPT Web.
          </p>
        </div>

        {inviteOnlyEmail ? (
          <div className="rounded-xl p-4 ember-pill space-y-2 text-xs">
            <div className="font-semibold">This Relay is invite-only</div>
            <p className="leading-relaxed">
              Signed in as <span className="font-mono">{inviteOnlyEmail}</span>, which isn&apos;t on
              the allowlist yet. Ask the owner to add your Google email.
            </p>
            {onSignedOut && (
              <button
                type="button"
                onClick={onSignedOut}
                className="pressable px-3 py-1.5 rounded-lg bg-[var(--card)] text-[var(--foreground)] font-medium"
              >
                Switch Google account
              </button>
            )}
          </div>
        ) : (
          <button
            type="button"
            disabled={busy}
            onClick={handleSignIn}
            className="pressable w-full px-4 py-2.5 rounded-xl bg-[var(--primary)] text-[var(--primary-foreground)] text-sm font-medium disabled:opacity-50"
          >
            {busy ? "Signing in..." : "Continue with Google"}
          </button>
        )}

        {(errorMsg || localErr) && !inviteOnlyEmail && (
          <p role="alert" className="text-xs text-[var(--error)]">
            {errorMsg || localErr}
          </p>
        )}

        <p className="text-xs text-[var(--muted-foreground)]">
          Private by default. Unlinked conversations never enter any shared space.
        </p>
      </div>
    </div>
  );
}
