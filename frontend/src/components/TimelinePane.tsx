import { useEffect } from "react";
import { AGENTS, bindSpotlightMove, formatShortTime } from "../lib/agents";
import type { StrandDoc, TimelineEvent } from "../lib/types";
import { BridgeRow } from "./BridgeRow";

interface Props {
  strands: StrandDoc[];
  events: TimelineEvent[];
  newBridgeIds: Set<string>;
  selectedNodeId: string | null;
  pingNodeId: string | null;
  onSelectNode: (node: TimelineEvent) => void;
  onAdvanceBridge: (bridgeId: string) => void;
  onResolveCollision: (collisionId: string, choice: string) => void;
  onDiscussCollision: (collision: TimelineEvent) => void;
}

export function TimelinePane({
  strands,
  events,
  newBridgeIds,
  selectedNodeId,
  pingNodeId,
  onSelectNode,
  onAdvanceBridge,
  onResolveCollision,
  onDiscussCollision,
}: Props) {
  useEffect(() => {
    if (!pingNodeId) return;
    const el = document.getElementById(`node-${pingNodeId}`);
    if (el) {
      el.scrollIntoView({ behavior: "smooth", block: "center" });
    }
  }, [pingNodeId]);

  return (
    <div className="flex-1 overflow-y-auto px-4 sm:px-6 py-5">
      <div className="relative py-1">
        {/* Vertical strand rails */}
        <div className="hidden sm:flex sm:gap-2 absolute inset-0 pointer-events-none">
          {strands.map((s) => (
            <div key={s.id} className="flex-1 min-w-0 flex justify-center">
              <div className={`w-[1.5px] h-full ${(AGENTS[s.agent] || AGENTS.ag).rail}`} />
            </div>
          ))}
        </div>

        <div className="relative space-y-2">
          {events.map((ev) => {
            if (ev.type === "node") {
              const laneIdx = Math.max(
                0,
                strands.findIndex((s) => s.id === ev.strandId)
              );
              const s = strands[laneIdx] || strands[0];
              const ag = s ? AGENTS[s.agent] || AGENTS.ag : AGENTS.ag;
              const isBug = ev.kind === "bug";
              const isPing = pingNodeId === ev.id;

              return (
                <div key={ev.id} className="block sm:flex sm:gap-2 sm:items-start">
                  {strands.map((col, idx) => {
                    if (idx !== laneIdx) {
                      return <div key={col.id} className="hidden sm:block sm:flex-1 sm:min-w-0" />;
                    }
                    return (
                      <div key={col.id} className="min-w-0 sm:flex-1 px-0 sm:px-2 py-1.5 relative z-10">
                        <button
                          id={`node-${ev.id}`}
                          type="button"
                          onPointerMove={bindSpotlightMove}
                          onClick={() => onSelectNode(ev)}
                          data-selected={selectedNodeId === ev.id ? "true" : "false"}
                          className={`spec-card pressable block w-full min-w-0 overflow-hidden text-left rounded-xl p-3 enter-up ${
                            isPing ? "node-ping" : ""
                          }`}
                        >
                          <div className="flex items-center justify-between gap-2 text-xs">
                            <span className="inline-flex min-w-0 items-center gap-1.5 text-[var(--muted-foreground)] tabular-nums">
                              <span
                                className={`w-2 h-2 rounded-full shrink-0 ${
                                  isBug ? "ember-dot" : ag.dot
                                }`}
                              />
                              <span className="truncate">
                                {ag.name} · {formatShortTime(ev.createdAt)}
                              </span>
                            </span>
                            <span className="inline-flex shrink-0 items-center gap-1.5">
                              {isBug && (
                                <span className="px-1.5 py-0.5 rounded ember-pill font-medium">
                                  Bug
                                </span>
                              )}
                              {(ev.detail || (ev.signals && ev.signals.length > 0)) && (
                                <span className="text-[var(--muted-foreground)] opacity-70">
                                  Details
                                </span>
                              )}
                            </span>
                          </div>
                          <div className="mt-1 text-sm font-semibold tracking-[-0.015em] text-balance wrap-anywhere line-clamp-2">
                            {ev.title}
                          </div>
                          {(ev.summary || ev.detail) && (
                            <p className="mt-0.5 text-xs text-[var(--muted-foreground)] truncate">
                              {ev.summary || ev.detail}
                            </p>
                          )}
                        </button>
                      </div>
                    );
                  })}
                </div>
              );
            }

            if (ev.type === "bridge") {
              return (
                <BridgeRow
                  key={ev.id}
                  event={ev}
                  strands={strands}
                  isNew={newBridgeIds.has(ev.id)}
                  onAdvance={onAdvanceBridge}
                />
              );
            }

            if (ev.type === "collision") {
              if (ev.resolved) {
                return (
                  <div
                    key={ev.id}
                    className="relative z-10 px-3.5 py-2 rounded-xl bg-[var(--card)] text-xs flex items-center justify-between gap-2"
                    style={{ border: "1px solid var(--hairline)" }}
                  >
                    <span className="text-[var(--muted-foreground)] min-w-0 wrap-anywhere">
                      {ev.title}
                    </span>
                    <span className="text-[var(--success)] font-medium shrink-0">
                      Locked: {ev.resolved}
                    </span>
                  </div>
                );
              }
              return (
                <div
                  key={ev.id}
                  onPointerMove={bindSpotlightMove}
                  className="relative z-10 spec-card rounded-xl p-3.5 space-y-2.5 text-xs enter-up"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="inline-flex min-w-0 items-center gap-2 font-semibold">
                      <span className="w-2 h-2 rounded-full ember-dot shrink-0" />
                      <span className="min-w-0 wrap-anywhere">Collision: {ev.title}</span>
                    </span>
                    <button
                      type="button"
                      onClick={() => onDiscussCollision(ev)}
                      className="pressable text-[var(--link)] font-medium"
                    >
                      Discuss in Agent Room
                    </button>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-[var(--muted-foreground)]">
                    <div className="inset-field px-2.5 py-1.5 rounded-lg min-w-0 wrap-anywhere">
                      {ev.leftClaim}
                    </div>
                    <div className="inset-field px-2.5 py-1.5 rounded-lg min-w-0 wrap-anywhere">
                      {ev.rightClaim}
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => ev.optA && onResolveCollision(ev.id, ev.optA)}
                      className="pressable hover-wash px-2.5 py-1 rounded-md quiet-pill font-medium text-[var(--foreground)]"
                    >
                      Lock: {ev.optA}
                    </button>
                    <button
                      type="button"
                      onClick={() => ev.optB && onResolveCollision(ev.id, ev.optB)}
                      className="pressable hover-wash px-2.5 py-1 rounded-md quiet-pill font-medium text-[var(--foreground)]"
                    >
                      Lock: {ev.optB}
                    </button>
                  </div>
                </div>
              );
            }
            return null;
          })}
        </div>
      </div>
    </div>
  );
}
