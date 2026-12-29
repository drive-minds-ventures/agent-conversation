import { bindSpotlightMove } from "../lib/agents";
import type { InviteDoc, SpaceDoc } from "../lib/types";

export interface AttentionItem {
  kind: "invite" | "push" | "collision" | "decision";
  id: string;
  spaceId: string;
  spaceName: string;
  title: string;
  status?: string;
  from?: string;
}

interface Props {
  invites: InviteDoc[];
  spaces: SpaceDoc[];
  extraItems: AttentionItem[];
  onAcceptInvite: (id: string) => void;
  onDeclineInvite: (id: string) => void;
  onOpenSpace: (spaceId: string) => void;
}

export function AttentionView({
  invites,
  spaces,
  extraItems,
  onAcceptInvite,
  onDeclineInvite,
  onOpenSpace,
}: Props) {
  const decisionItems: AttentionItem[] = [];
  for (const sp of spaces) {
    for (const d of sp.openDecisions || []) {
      if (!d.locked) {
        decisionItems.push({
          kind: "decision",
          id: d.id,
          spaceId: sp.id,
          spaceName: sp.name,
          title: d.label,
          status: "decision",
        });
      }
    }
  }

  const inviteItems: AttentionItem[] = invites.map((inv) => ({
    kind: "invite",
    id: inv.id,
    spaceId: inv.spaceId,
    spaceName: inv.spaceName,
    from: `@${inv.fromHandle}`,
    title: `Invite to ${inv.spaceName}`,
  }));

  const items = [...inviteItems, ...extraItems, ...decisionItems];

  return (
    <div className="flex-1 overflow-y-auto px-4 sm:px-8 py-6 sm:py-8">
      <div className="max-w-3xl mx-auto space-y-6">
        <p className="text-sm text-[var(--muted-foreground)]">
          Incoming pushes, active collisions, open decisions, and invites across every space.
        </p>

        {items.length > 0 ? (
          <div className="space-y-2.5">
            {items.map((it) => {
              if (it.kind === "invite") {
                return (
                  <article
                    key={`inv-${it.id}`}
                    onPointerMove={bindSpotlightMove}
                    className="spec-card rounded-xl p-4 flex flex-wrap items-center justify-between gap-3 enter-up"
                  >
                    <div className="space-y-0.5">
                      <div className="text-xs text-[var(--muted-foreground)]">
                        Invite from {it.from}
                      </div>
                      <div className="text-sm font-semibold">{it.title}</div>
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => onAcceptInvite(it.id)}
                        className="pressable px-3 py-1.5 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium"
                      >
                        Accept
                      </button>
                      <button
                        type="button"
                        onClick={() => onDeclineInvite(it.id)}
                        className="pressable hover-wash px-3 py-1.5 rounded-lg quiet-pill text-xs text-[var(--muted-foreground)]"
                      >
                        Decline
                      </button>
                    </div>
                  </article>
                );
              }
              const badgeCls =
                it.kind === "decision"
                  ? "quiet-pill text-[var(--foreground)]"
                  : "ember-pill";
              const badgeText =
                it.kind === "push"
                  ? it.status === "pulled"
                    ? "Pulled"
                    : "Queued"
                  : it.kind === "collision"
                  ? "Collision"
                  : "Open decision";

              return (
                <article
                  key={`${it.kind}-${it.spaceId}-${it.id}`}
                  onPointerMove={bindSpotlightMove}
                  className="spec-card rounded-xl p-4 flex flex-wrap items-center justify-between gap-3 enter-up"
                >
                  <div className="space-y-0.5 min-w-0">
                    <div className="flex items-center gap-2 text-xs">
                      <span className={`px-2 py-0.5 rounded-full ${badgeCls}`}>
                        {badgeText}
                      </span>
                      <span className="text-[var(--muted-foreground)]">{it.spaceName}</span>
                    </div>
                    <div className="text-sm font-semibold truncate">{it.title}</div>
                  </div>
                  <button
                    type="button"
                    onClick={() => onOpenSpace(it.spaceId)}
                    className="pressable hover-wash px-3 py-1.5 rounded-lg quiet-pill text-xs font-medium"
                  >
                    Open Space
                  </button>
                </article>
              );
            })}
          </div>
        ) : (
          <div className="spec-card rounded-2xl p-10 text-center space-y-2">
            <div className="inline-flex w-10 h-10 rounded-full ok-pill items-center justify-center text-sm font-semibold">
              &#10003;
            </div>
            <h2 className="text-base font-semibold">All spaces in sync</h2>
            <p className="text-xs text-[var(--muted-foreground)]">
              No pending pushes, collisions, or invites waiting on you.
            </p>
          </div>
        )}
      </div>
    </div>
  );
}
