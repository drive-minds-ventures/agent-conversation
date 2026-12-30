import { signInWithPopup } from "firebase/auth";
import { useEffect, useState } from "react";
import { postJson } from "../lib/api";
import { auth, googleProvider } from "../lib/firebase";
import type { UserProfile } from "../lib/types";

interface Props {
  signedIn: boolean;
  profile: UserProfile | null;
}

export function OAuthConsentPage({ signedIn, profile }: Props) {
  const params = new URLSearchParams(window.location.search);
  const clientId = params.get("client_id") || "";
  const redirectUri = params.get("redirect_uri") || "";
  const codeChallenge = params.get("code_challenge") || "";
  const codeChallengeMethod = params.get("code_challenge_method") || "S256";
  const scope = params.get("scope") || "relay:read relay:write";
  const state = params.get("state") || "";

  const [clientName, setClientName] = useState("Web Agent Connector");
  const [allowedRedirects, setAllowedRedirects] = useState<string[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    if (!clientId) return;
    fetch(`/api/oauth/client?client_id=${encodeURIComponent(clientId)}`)
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d?.clientName) setClientName(d.clientName);
        if (Array.isArray(d?.redirectUris)) setAllowedRedirects(d.redirectUris);
      })
      .catch(() => {});
  }, [clientId]);

  let redirectHost = redirectUri;
  try {
    redirectHost = new URL(redirectUri).host;
  } catch {
    // ignore
  }

  async function handleApprove() {
    setBusy(true);
    setErr(null);
    try {
      const res = await postJson<{ redirectUrl: string }>("/api/oauth/approve", {
        clientId,
        redirectUri,
        codeChallenge,
        codeChallengeMethod,
        scope,
        state,
      });
      window.location.assign(res.redirectUrl);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not authorize client.");
      setBusy(false);
    }
  }

  function handleDeny() {
    try {
      const u = new URL(redirectUri);
      const isLocal = u.hostname === "localhost" || u.hostname === "127.0.0.1";
      const safeScheme = u.protocol === "https:" || (u.protocol === "http:" && isLocal);
      const isRegistered = allowedRedirects?.includes(redirectUri) ?? false;
      if (!safeScheme || !isRegistered) {
        window.location.assign("/");
        return;
      }
      u.searchParams.set("error", "access_denied");
      if (state) u.searchParams.set("state", state);
      window.location.assign(u.toString());
    } catch {
      window.location.assign("/");
    }
  }

  async function handleSignIn() {
    setErr(null);
    try {
      await signInWithPopup(auth, googleProvider);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Sign-in failed.");
    }
  }

  return (
    <div className="relative min-h-screen flex items-center justify-center p-6">
      <div className="horizon-wash" aria-hidden="true" />
      <div className="relative z-10 spec-card rounded-2xl max-w-md w-full p-7 space-y-5 enter-up">
        <div className="space-y-1">
          <div className="text-xs font-mono text-[var(--muted-foreground)]">
            OAuth 2.1 · PKCE S256
          </div>
          <h1 className="text-xl font-semibold tracking-[-0.025em]">
            Authorize {clientName}
          </h1>
          <p className="text-xs text-[var(--muted-foreground)] leading-relaxed">
            Allow this web agent to sync your joined Agent Relay spaces, post checkpoints,
            and read/resolve push receipts on your behalf.
          </p>
        </div>

        <div className="inset-field rounded-xl p-3.5 space-y-1.5 text-xs">
          <div className="flex justify-between gap-2">
            <span className="text-[var(--muted-foreground)]">Redirect host</span>
            <span className="font-mono text-[var(--code-foreground)] truncate">{redirectHost || "missing"}</span>
          </div>
          <div className="flex justify-between gap-2">
            <span className="text-[var(--muted-foreground)]">Scopes</span>
            <span className="font-mono text-[var(--code-foreground)]">{scope}</span>
          </div>
          {profile && (
            <div className="flex justify-between gap-2">
              <span className="text-[var(--muted-foreground)]">Account</span>
              <span className="font-medium">@{profile.handle}</span>
            </div>
          )}
        </div>

        {!signedIn ? (
          <button
            type="button"
            onClick={handleSignIn}
            className="pressable w-full px-4 py-2.5 rounded-xl bg-[var(--primary)] text-[var(--primary-foreground)] text-sm font-medium"
          >
            Sign in with Google to continue
          </button>
        ) : (
          <div className="flex items-center gap-2.5">
            <button
              type="button"
              onClick={handleDeny}
              className="pressable hover-wash flex-1 px-4 py-2.5 rounded-xl quiet-pill text-xs font-medium"
            >
              Deny
            </button>
            <button
              type="button"
              disabled={busy || !clientId || !redirectUri || !codeChallenge}
              onClick={handleApprove}
              className="pressable flex-1 px-4 py-2.5 rounded-xl bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium disabled:opacity-50"
            >
              {busy ? "Authorizing..." : "Approve access"}
            </button>
          </div>
        )}

        {err && (
          <p role="alert" className="text-xs text-[var(--error)]">
            {err}
          </p>
        )}
      </div>
    </div>
  );
}
