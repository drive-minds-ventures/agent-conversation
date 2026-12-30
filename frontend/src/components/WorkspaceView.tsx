import { useState } from "react";
import type { RoomMessage, SpaceDoc, StrandDoc, TimelineEvent } from "../lib/types";
import { AccessSyncView } from "./AccessSyncView";
import { AgentRoomPane } from "./AgentRoomPane";
import { PresenceStrip } from "./PresenceStrip";
import { TimelinePane } from "./TimelinePane";

interface Props {
  space: SpaceDoc;
  strands: StrandDoc[];
  events: TimelineEvent[];
  messages: RoomMessage[];
  newBridgeIds: Set<string>;
  selfUid: string;
  spaceTab: "workspace" | "access";
  onChangeSpaceTab: (tab: "workspace" | "access") => void;
  selectedNodeId: string | null;
  onSelectNode: (node: TimelineEvent) => void;
  onSyncSpace: () => Promise<void>;
  onSeedCheckpoint: () => Promise<void>;
  onPushFromStrip: (target: StrandDoc, msg: string) => Promise<void>;
  onAskFromStrip: (target: StrandDoc, question: string) => Promise<void>;
  onAdvanceBridge: (bridgeId: string) => Promise<void>;
  onResolveCollision: (collisionId: string, choice: string) => Promise<void>;
  onDiscussCollision: (collision: TimelineEvent) => Promise<void>;
  onSendRoomMessage: (text: string) => Promise<void>;
  onChangeRoomMode: (mode: "Observe" | "Ask first" | "Pause") => Promise<void>;
  onInviteHandle: (handle: string) => Promise<void>;
  onChangeRole: (uid: string, role: "member" | "read_only") => Promise<void>;
  onUpdateStrand: (
    strandId: string,
    patch: { cadence?: "Auto" | "Manual" | "Paused"; detached?: boolean }
  ) => Promise<void>;
  onCopy: (text: string, label: string) => void;
}

export function WorkspaceView({
  space,
  strands,
  events,
  messages,
  newBridgeIds,
  selfUid,
  spaceTab,
  onChangeSpaceTab,
  selectedNodeId,
  onSelectNode,
  onSyncSpace,
  onSeedCheckpoint,
  onPushFromStrip,
  onAskFromStrip,
  onAdvanceBridge,
  onResolveCollision,
  onDiscussCollision,
  onSendRoomMessage,
  onChangeRoomMode,
  onInviteHandle,
  onChangeRole,
  onUpdateStrand,
  onCopy,
}: Props) {
  const [focusView, setFocusView] = useState<"split" | "timeline" | "room">(() =>
    typeof window !== "undefined" && window.innerWidth < 768 ? "timeline" : "split"
  );
  const [pingNodeId, setPingNodeId] = useState<string | null>(null);

  const unseen = Math.max(0, (space.seq || 0) - (space.lastReadSeq?.[selfUid] ?? 0));
  const focusIdx = focusView === "timeline" ? "1" : focusView === "room" ? "2" : "0";

  const mobileTabs = (
    <div
      className="sm:hidden px-4 py-2 flex items-center justify-between gap-2 shrink-0"
      style={{ borderBottom: "1px solid var(--hairline)" }}
    >
      <div className="seg-2 flex-1" data-idx={spaceTab === "access" ? "1" : "0"}>
        <span className="seg-2-thumb" aria-hidden="true" />
        <button
          type="button"
          onClick={() => onChangeSpaceTab("workspace")}
          className="relative z-10 px-2 py-1 text-xs font-medium"
        >
          Workspace
        </button>
        <button
          type="button"
          onClick={() => onChangeSpaceTab("access")}
          className="relative z-10 px-2 py-1 text-xs font-medium"
        >
          Access &amp; Sync
        </button>
      </div>
    </div>
  );

  if (spaceTab === "access") {
    return (
      <div className="flex-1 flex flex-col min-h-0">
        {mobileTabs}
        <AccessSyncView
          space={space}
          strands={strands}
          selfUid={selfUid}
          onInviteHandle={onInviteHandle}
          onCopyInviteLink={() =>
            onCopy(
              `${window.location.origin}/join/${space.inviteCode}`,
              "Invite link copied"
            )
          }
          onChangeRole={onChangeRole}
          onUpdateStrand={onUpdateStrand}
        />
      </div>
    );
  }

  if (events.length === 0 && messages.length === 0) {
    const promptText = `Link this conversation to Relay space "${space.name}" (call relay_sync first). Follow caller_cadence: post one atomic checkpoint per meaningful decision, finding, blocker, or changed plan — skip routine chatter, and when catching up after a gap, review the whole conversation since your last checkpoint.`;
    return (
      <div className="flex-1 flex flex-col min-h-0">
        {mobileTabs}
        <div className="flex-1 flex items-center justify-center p-6">
          <div className="spec-card rounded-2xl max-w-lg w-full p-7 space-y-4 text-center enter-up">
            <h2 className="text-lg font-semibold tracking-[-0.02em]">
              {space.name} is ready for its first session
            </h2>
            <p className="text-xs sm:text-sm text-[var(--muted-foreground)] leading-relaxed">
              No checkpoints yet. Open Claude Web or Antigravity Web and paste this line to
              link your first thread:
            </p>
            <div className="inset-field rounded-xl px-4 py-3 text-left font-mono text-xs text-[var(--code-foreground)] wrap-anywhere">
              {promptText}
            </div>
            <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
              <button
                type="button"
                onClick={() => onCopy(promptText, "Prompt copied")}
                className="pressable px-4 py-2 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium"
              >
                Copy prompt
              </button>
              <button
                type="button"
                onClick={onSeedCheckpoint}
                className="pressable hover-wash px-4 py-2 rounded-lg quiet-pill text-xs font-medium"
              >
                Add first checkpoint
              </button>
            </div>
          </div>
        </div>
      </div>
    );
  }

  function handleJumpNode(nodeId: string) {
    if (focusView === "room") setFocusView("split");
    setPingNodeId(null);
    requestAnimationFrame(() => {
      setPingNodeId(nodeId);
      setTimeout(() => setPingNodeId(null), 1200);
    });
  }

  return (
    <div className="flex-1 flex flex-col min-h-0">
      {mobileTabs}
      <div
        className="px-4 sm:px-6 py-3 flex flex-wrap items-center justify-between gap-3 shrink-0"
        style={{
          borderBottom: "1px solid var(--hairline)",
          background: "color-mix(in srgb, var(--background) 78%, transparent)",
        }}
      >
        <PresenceStrip
          strands={strands}
          selfUid={selfUid}
          onPush={onPushFromStrip}
          onAsk={onAskFromStrip}
        />
        <div className="flex items-center gap-2 shrink-0">
          <div className="seg-3" data-idx={focusIdx} role="tablist" aria-label="Workspace layout">
            <span className="seg-3-thumb" aria-hidden="true" />
            {(["split", "timeline", "room"] as const).map((v) => (
              <button
                key={v}
                type="button"
                onClick={() => setFocusView(v)}
                className={`relative z-10 px-3 py-1 text-xs font-medium whitespace-nowrap ${
                  focusView === v
                    ? "text-[var(--foreground)]"
                    : "text-[var(--muted-foreground)]"
                }`}
              >
                {v === "split" ? "Split" : v === "timeline" ? "Timeline" : "Agent Room"}
              </button>
            ))}
          </div>
          <button
            type="button"
            disabled={unseen === 0}
            onClick={onSyncSpace}
            className={`pressable hover-wash hidden sm:inline-flex px-2.5 py-1.5 rounded-lg text-xs font-medium tabular-nums disabled:opacity-75 ${
              unseen > 0 ? "quiet-pill" : "ok-pill"
            }`}
          >
            {unseen > 0 ? `Sync ${unseen}` : "In sync"}
          </button>
        </div>
      </div>

      <div className="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-12">
        <section
          className={`${
            focusView === "room"
              ? "hidden"
              : focusView === "timeline"
              ? "lg:col-span-12"
              : "lg:col-span-7"
          } flex flex-col min-w-0 min-h-0 dot-canvas`}
          style={
            focusView === "split" ? { borderRight: "1px solid var(--hairline)" } : undefined
          }
        >
          <TimelinePane
            strands={strands}
            events={events}
            newBridgeIds={newBridgeIds}
            selectedNodeId={selectedNodeId}
            pingNodeId={pingNodeId}
            onSelectNode={onSelectNode}
            onAdvanceBridge={onAdvanceBridge}
            onResolveCollision={onResolveCollision}
            onDiscussCollision={async (c) => {
              await onDiscussCollision(c);
              if (focusView === "timeline") setFocusView("split");
            }}
          />
        </section>

        <section
          className={`${
            focusView === "timeline"
              ? "hidden"
              : focusView === "room"
              ? "lg:col-span-12"
              : "lg:col-span-5"
          } flex flex-col min-w-0 min-h-0`}
        >
          <AgentRoomPane
            space={space}
            strands={strands}
            messages={messages}
            selfUid={selfUid}
            onSendMessage={onSendRoomMessage}
            onChangeMode={onChangeRoomMode}
            onJumpNode={handleJumpNode}
            onCopyBaton={() =>
              onCopy(`${window.location.origin}/s/${space.id}`, "Baton link copied")
            }
          />
        </section>
      </div>
    </div>
  );
}
