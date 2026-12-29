import { onAuthStateChanged, signOut, type User } from "firebase/auth";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AttentionView, type AttentionItem } from "./components/AttentionView";
import { CommandPalette } from "./components/CommandPalette";
import {
  ConnectedAgentsDrawerContent,
  DrawerShell,
  NodeDetailContent,
  RulesDrawerContent,
} from "./components/Drawers";
import { FirstRunModal } from "./components/FirstRunModal";
import { NewSpaceModal } from "./components/NewSpaceModal";
import { OAuthConsentPage } from "./components/OAuthConsentPage";
import { Sidebar } from "./components/Sidebar";
import { SignInGate } from "./components/SignInGate";
import { TopHeader } from "./components/TopHeader";
import { WorkspaceView } from "./components/WorkspaceView";
import { useGlobalRelayData, useSpaceLive } from "./hooks/useRelayData";
import { ApiError, apiFetch, delJson, patchJson, postJson } from "./lib/api";
import { auth } from "./lib/firebase";
import type { MePayload, StrandDoc, TimelineEvent } from "./lib/types";

export default function App() {
  const [fbUser, setFbUser] = useState<User | null>(null);
  const [authReady, setAuthReady] = useState(false);
  const [me, setMe] = useState<MePayload | null>(null);
  const [authErr, setAuthErr] = useState<string | null>(null);
  const [inviteOnlyEmail, setInviteOnlyEmail] = useState<string | null>(null);

  const [route, setRoute] = useState<"attention" | "space">("attention");
  const [activeSpaceId, setActiveSpaceId] = useState<string | null>(null);
  const [spaceTab, setSpaceTab] = useState<"workspace" | "access">("workspace");
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [theme, setTheme] = useState<"light" | "dark">(() =>
    typeof document !== "undefined" && document.documentElement.dataset.theme === "dark"
      ? "dark"
      : "light"
  );

  const [drawer, setDrawer] = useState<
    | { kind: "node"; node: TimelineEvent }
    | { kind: "rules" }
    | { kind: "account" }
    | null
  >(null);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [newSpaceOpen, setNewSpaceOpen] = useState(false);
  const [firstRunOpen, setFirstRunOpen] = useState(false);
  const [toast, setToast] = useState<string | null>(null);
  const toastTimer = useRef<number | null>(null);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    if (toastTimer.current) window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => setToast(null), 2400);
  }, []);

  const copyText = useCallback(
    (text: string, label = "Copied to clipboard") => {
      if (navigator.clipboard?.writeText) {
        navigator.clipboard.writeText(text).catch(() => {});
      }
      showToast(label);
    },
    [showToast]
  );

  const loadMe = useCallback(async () => {
    try {
      const data = await apiFetch<MePayload>("/api/me");
      setMe(data);
      setAuthErr(null);
      setInviteOnlyEmail(null);
    } catch (e) {
      if (e instanceof ApiError && e.status === 403) {
        setInviteOnlyEmail(auth.currentUser?.email || "your account");
      } else {
        setAuthErr(e instanceof Error ? e.message : "Could not load account.");
      }
      setMe(null);
    }
  }, []);

  useEffect(() => {
    return onAuthStateChanged(auth, async (u) => {
      setFbUser(u);
      setAuthReady(true);
      if (u) {
        await loadMe();
      } else {
        setMe(null);
        setInviteOnlyEmail(null);
        setAuthErr(null);
      }
    });
  }, [loadMe]);

  const authorizedUid = me ? fbUser?.uid ?? null : null;
  const { spaces, invites } = useGlobalRelayData(authorizedUid);

  // Handle /join/{code} and /s/{spaceId} deep links after auth.
  useEffect(() => {
    if (!me) return;
    const p = window.location.pathname;
    if (p.startsWith("/join/")) {
      const code = p.slice("/join/".length).split("/")[0];
      if (code) {
        postJson<{ space: { id: string; name: string } }>(`/api/join/${code}`)
          .then((res) => {
            setActiveSpaceId(res.space.id);
            setRoute("space");
            setSpaceTab("workspace");
            window.history.replaceState({}, "", "/");
            showToast(`Joined ${res.space.name}`);
          })
          .catch((e) => {
            window.history.replaceState({}, "", "/");
            showToast(e instanceof Error ? e.message : "Invalid invite link");
          });
      }
    } else if (p.startsWith("/s/")) {
      const sid = p.slice("/s/".length).split("/")[0];
      if (sid) {
        setActiveSpaceId(sid);
        setRoute("space");
        setSpaceTab("workspace");
        window.history.replaceState({}, "", "/");
      }
    }
  }, [me, showToast]);

  // Select first space automatically once loaded if none selected
  useEffect(() => {
    if (!activeSpaceId && spaces.length > 0 && window.location.pathname === "/") {
      setActiveSpaceId(spaces[0].id);
      setRoute("space");
    }
  }, [spaces, activeSpaceId]);

  const activeSpace = useMemo(
    () => spaces.find((s) => s.id === activeSpaceId) || null,
    [spaces, activeSpaceId]
  );

  const { strands, events, messages, newBridgeIds } = useSpaceLive(
    activeSpace?.id ?? null,
    Boolean(me && activeSpace)
  );

  // Global keyboard shortcuts: '/' opens 0ms CommandPalette, 'Escape' closes overlays.
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const tag = (document.activeElement as HTMLElement | null)?.tagName;
      const typing = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
      if (e.key === "/" && !typing && me) {
        e.preventDefault();
        setCmdOpen(true);
      } else if (e.key === "Escape") {
        setCmdOpen(false);
        setNewSpaceOpen(false);
      }
    }
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [me]);

  const extraAttention = useMemo<AttentionItem[]>(() => {
    if (!activeSpace) return [];
    const items: AttentionItem[] = [];
    for (const ev of events) {
      if (ev.type === "bridge" && ev.receipt && ev.receipt !== "resolved") {
        items.push({
          kind: "push",
          id: ev.id,
          spaceId: activeSpace.id,
          spaceName: activeSpace.name,
          title: ev.label || "Pending push",
          status: ev.receipt,
        });
      }
      if (ev.type === "collision" && !ev.resolved) {
        items.push({
          kind: "collision",
          id: ev.id,
          spaceId: activeSpace.id,
          spaceName: activeSpace.name,
          title: ev.title || "Collision",
          status: "collision",
        });
      }
    }
    return items;
  }, [activeSpace, events]);

  const attentionCount = useMemo(() => {
    let decisions = 0;
    for (const sp of spaces) {
      decisions += (sp.openDecisions || []).filter((d) => !d.locked).length;
    }
    return invites.length + extraAttention.length + decisions;
  }, [invites.length, extraAttention.length, spaces]);

  const spaceAlerts = useMemo(() => {
    const m: Record<string, boolean> = {};
    if (activeSpace && extraAttention.length > 0) m[activeSpace.id] = true;
    for (const sp of spaces) {
      if ((sp.openDecisions || []).some((d) => !d.locked)) m[sp.id] = true;
    }
    return m;
  }, [activeSpace, extraAttention.length, spaces]);

  const connectedNames = useMemo(() => {
    const names = new Set<string>();
    for (const s of me?.sessions || []) {
      names.add(s.clientName.replace(" Web", ""));
    }
    if (names.size === 0 && (me?.tokens?.length || 0) > 0) {
      names.add("CLI Token");
    }
    return Array.from(names);
  }, [me]);

  const toggleTheme = () => {
    const next = theme === "dark" ? "light" : "dark";
    setTheme(next);
    document.documentElement.dataset.theme = next;
    try {
      localStorage.setItem("relay-theme", next);
    } catch {
      // ignore
    }
  };

  // Dedicated OAuth 2.1 consent route
  if (window.location.pathname === "/oauth/authorize") {
    return <OAuthConsentPage signedIn={Boolean(me)} profile={me?.profile ?? null} />;
  }

  if (!authReady) {
    return (
      <div className="min-h-screen flex items-center justify-center text-xs text-[var(--muted-foreground)]">
        Loading Relay...
      </div>
    );
  }

  if (!fbUser || !me) {
    return (
      <SignInGate
        errorMsg={authErr}
        inviteOnlyEmail={inviteOnlyEmail}
        onSignedOut={() => signOut(auth)}
      />
    );
  }

  const selfUid = fbUser.uid;
  const mcpUrl = me.mcpUrl || `${window.location.origin}/mcp`;

  async function handleAction<T>(fn: () => Promise<T>, okMsg?: string) {
    try {
      const res = await fn();
      if (okMsg) showToast(okMsg);
      return res;
    } catch (e) {
      showToast(e instanceof Error ? e.message : "Action failed");
      return undefined;
    }
  }

  return (
    <div className="relative min-h-screen flex">
      <div className="horizon-wash" aria-hidden="true" />

      <Sidebar
        uid={selfUid}
        profile={me.profile}
        route={route}
        activeSpaceId={activeSpaceId}
        spaces={spaces}
        attentionCount={attentionCount}
        spaceAlerts={spaceAlerts}
        connectedNames={connectedNames}
        peerFocus={{}}
        collapsed={sidebarCollapsed}
        mobileOpen={mobileOpen}
        theme={theme}
        onToggleTheme={toggleTheme}
        onCloseMobile={() => setMobileOpen(false)}
        onOpenCmd={() => setCmdOpen(true)}
        onSelectAttention={() => {
          setRoute("attention");
          setMobileOpen(false);
        }}
        onSelectSpace={(id) => {
          setActiveSpaceId(id);
          setRoute("space");
          setSpaceTab("workspace");
          setMobileOpen(false);
        }}
        onOpenNewSpace={() => setNewSpaceOpen(true)}
        onOpenAccount={() => setDrawer({ kind: "account" })}
      />

      <div className="relative z-10 flex-1 min-w-0 flex flex-col h-screen">
        <TopHeader
          route={route}
          attentionCount={attentionCount}
          space={activeSpace}
          spaceTab={spaceTab}
          onToggleSidebar={() => {
            if (window.innerWidth < 1024) setMobileOpen((v) => !v);
            else setSidebarCollapsed((v) => !v);
          }}
          onChangeSpaceTab={setSpaceTab}
          onOpenRules={() => setDrawer({ kind: "rules" })}
          onOpenCmd={() => setCmdOpen(true)}
        />

        <main className="flex-1 min-h-0 flex flex-col">
          {route === "attention" || !activeSpace ? (
            <AttentionView
              invites={invites}
              spaces={spaces}
              extraItems={extraAttention}
              onAcceptInvite={(id) =>
                handleAction(async () => {
                  const res = await postJson<{ space: { id: string } }>(
                    `/api/invites/${id}/accept`
                  );
                  if (res?.space?.id) {
                    setActiveSpaceId(res.space.id);
                    setRoute("space");
                  }
                }, "Joined space")
              }
              onDeclineInvite={(id) =>
                handleAction(
                  () => postJson(`/api/invites/${id}/decline`),
                  "Invite declined"
                )
              }
              onOpenSpace={(sid) => {
                setActiveSpaceId(sid);
                setRoute("space");
                setSpaceTab("workspace");
              }}
            />
          ) : (
            <WorkspaceView
              space={activeSpace}
              strands={strands}
              events={events}
              messages={messages}
              newBridgeIds={newBridgeIds}
              selfUid={selfUid}
              spaceTab={spaceTab}
              onChangeSpaceTab={setSpaceTab}
              selectedNodeId={drawer?.kind === "node" ? drawer.node.id : null}
              onSelectNode={(node) => setDrawer({ kind: "node", node })}
              onSyncSpace={async () => {
                await handleAction(
                  () => postJson(`/api/spaces/${activeSpace.id}/read`),
                  "Space synced"
                );
              }}
              onSeedCheckpoint={async () => {
                await handleAction(
                  () =>
                    postJson(`/api/spaces/${activeSpace.id}/checkpoint`, {
                      title: "Kickoff context linked",
                      detail: "First checkpoint created in this space.",
                      signals: [`space = ${activeSpace.name}`],
                    }),
                  "First checkpoint added"
                );
              }}
              onPushFromStrip={async (target: StrandDoc, msg: string) => {
                await handleAction(
                  () =>
                    postJson(`/api/spaces/${activeSpace.id}/push`, {
                      targetStrandId: target.id,
                      targetHandle: target.handle,
                      kind: "bug",
                      detail: msg,
                    }),
                  `Pushed to @${target.handle} (Queued)`
                );
              }}
              onAskFromStrip={async (target: StrandDoc, question: string) => {
                await handleAction(
                  () =>
                    postJson(`/api/spaces/${activeSpace.id}/room/messages`, {
                      agent: "ag",
                      text: `@${target.handle}: ${question}`,
                    }),
                  `Posted to Agent Room for @${target.handle}`
                );
              }}
              onAdvanceBridge={async (bridgeId: string) => {
                await handleAction(
                  () =>
                    postJson(
                      `/api/spaces/${activeSpace.id}/bridges/${bridgeId}/advance`
                    ),
                  "Receipt updated"
                );
              }}
              onResolveCollision={async (cid: string, choice: string) => {
                await handleAction(
                  () =>
                    postJson(
                      `/api/spaces/${activeSpace.id}/collisions/${cid}/resolve`,
                      { choice }
                    ),
                  `Locked: ${choice}`
                );
              }}
              onDiscussCollision={async (c: TimelineEvent) => {
                await handleAction(() =>
                  postJson(`/api/spaces/${activeSpace.id}/room/messages`, {
                    agent: "human",
                    text: `Agents, gather evidence on "${c.title}" (${c.leftClaim} vs ${c.rightClaim}).`,
                  })
                );
              }}
              onSendRoomMessage={async (text: string) => {
                await handleAction(() =>
                  postJson(`/api/spaces/${activeSpace.id}/room/messages`, {
                    agent: "human",
                    text,
                  })
                );
              }}
              onChangeRoomMode={async (mode) => {
                await handleAction(
                  () => patchJson(`/api/spaces/${activeSpace.id}/room/mode`, { mode }),
                  `Room mode: ${mode}`
                );
              }}
              onInviteHandle={async (handle: string) => {
                await handleAction(
                  () => postJson(`/api/spaces/${activeSpace.id}/invite`, { handle }),
                  `Invited ${handle}`
                );
              }}
              onChangeRole={async (targetUid, role) => {
                await handleAction(
                  () =>
                    patchJson(`/api/spaces/${activeSpace.id}/members/${targetUid}`, {
                      role,
                    }),
                  `Updated role to ${role}`
                );
              }}
              onUpdateStrand={async (sid, patch) => {
                await handleAction(
                  () => patchJson(`/api/spaces/${activeSpace.id}/strands/${sid}`, patch),
                  "Sync setting updated"
                );
              }}
              onCopy={copyText}
            />
          )}
        </main>
      </div>

      {/* Drawers */}
      <DrawerShell open={drawer !== null} onClose={() => setDrawer(null)}>
        {drawer?.kind === "node" && activeSpace && (
          <NodeDetailContent
            node={drawer.node}
            strands={strands}
            selfUid={selfUid}
            onClose={() => setDrawer(null)}
            onQueuePull={(nodeId) =>
              handleAction(async () => {
                await postJson(`/api/spaces/${activeSpace.id}/pull`, {
                  sourceNodeId: nodeId,
                });
                setDrawer(null);
              }, "Queued pull for your agent")
            }
            onOpenPush={() => setCmdOpen(true)}
          />
        )}
        {drawer?.kind === "rules" && activeSpace && (
          <RulesDrawerContent
            space={activeSpace}
            onClose={() => setDrawer(null)}
            onAddRule={async (label) => {
              await handleAction(
                () => postJson(`/api/spaces/${activeSpace.id}/rules`, { label }),
                "Rule locked"
              );
            }}
            onDeleteRule={async (ruleId) => {
              await handleAction(
                () => delJson(`/api/spaces/${activeSpace.id}/rules/${ruleId}`),
                "Rule unlocked"
              );
            }}
            onLockDecision={async (did, choice) => {
              await handleAction(
                () =>
                  postJson(`/api/spaces/${activeSpace.id}/decisions/${did}/lock`, {
                    choice,
                  }),
                `Locked: ${choice}`
              );
            }}
          />
        )}
        {drawer?.kind === "account" && (
          <ConnectedAgentsDrawerContent
            profile={me.profile}
            email={me.email}
            isAdmin={me.isAdmin}
            mcpUrl={mcpUrl}
            sessions={me.sessions || []}
            tokens={me.tokens || []}
            onClose={() => setDrawer(null)}
            onRefreshMe={loadMe}
            onOpenOnboarding={() => setFirstRunOpen(true)}
            onSignOut={() => {
              setDrawer(null);
              signOut(auth);
            }}
            onToast={showToast}
            onCopy={copyText}
          />
        )}
      </DrawerShell>

      <CommandPalette
        open={cmdOpen}
        spaces={spaces}
        activeSpace={activeSpace}
        strands={strands}
        selfUid={selfUid}
        onClose={() => setCmdOpen(false)}
        onJumpAttention={() => setRoute("attention")}
        onJumpSpace={(sid) => {
          setActiveSpaceId(sid);
          setRoute("space");
          setSpaceTab("workspace");
        }}
        onPush={async (targetHandle, kind, detail) => {
          if (!activeSpace) return;
          await handleAction(
            () =>
              postJson(`/api/spaces/${activeSpace.id}/push`, {
                targetHandle,
                kind,
                detail,
              }),
            `Pushed ${kind} (Queued)`
          );
        }}
      />

      <NewSpaceModal
        open={newSpaceOpen}
        onClose={() => setNewSpaceOpen(false)}
        onCreate={async (kind, name, inviteHandle) => {
          const res = await handleAction(() =>
            postJson<{ space: { id: string; name: string } }>("/api/spaces", {
              kind,
              name,
              inviteHandle,
            })
          );
          if (res?.space?.id) {
            setActiveSpaceId(res.space.id);
            setRoute("space");
            setSpaceTab("workspace");
            showToast(`Opened ${res.space.name}`);
          }
        }}
      />

      <FirstRunModal
        open={firstRunOpen}
        profile={me.profile}
        mcpUrl={mcpUrl}
        onClose={() => setFirstRunOpen(false)}
        onOpenNewSpace={() => setNewSpaceOpen(true)}
        onCopy={copyText}
        onRefreshMe={loadMe}
      />

      {toast && (
        <div
          role="status"
          className="fixed bottom-5 left-1/2 -translate-x-1/2 z-50 px-3.5 py-2 rounded-full bg-[var(--card)] text-xs font-medium whitespace-nowrap enter-up"
          style={{
            border: "1px solid var(--hairline-strong)",
            boxShadow: "var(--pop-shadow)",
          }}
        >
          {toast}
        </div>
      )}
    </div>
  );
}
