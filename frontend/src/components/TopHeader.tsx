import type { SpaceDoc } from "../lib/types";

interface Props {
  route: "attention" | "space";
  attentionCount: number;
  space: SpaceDoc | null;
  spaceTab: "workspace" | "access";
  onToggleSidebar: () => void;
  onChangeSpaceTab: (tab: "workspace" | "access") => void;
  onOpenRules: () => void;
  onOpenCmd: () => void;
}

export function TopHeader({
  route,
  attentionCount,
  space,
  spaceTab,
  onToggleSidebar,
  onChangeSpaceTab,
  onOpenRules,
  onOpenCmd,
}: Props) {
  return (
    <header
      className="h-14 px-4 sm:px-6 flex items-center justify-between gap-3 sticky top-0 z-20 backdrop-blur-md shrink-0"
      style={{
        background: "color-mix(in srgb, var(--background) 84%, transparent)",
        borderBottom: "1px solid var(--hairline)",
      }}
    >
      <div className="flex items-center gap-2.5 sm:gap-3 min-w-0">
        <button
          type="button"
          onClick={onToggleSidebar}
          aria-label="Toggle sidebar"
          className="pressable hover-wash p-1.5 rounded-md text-[var(--muted-foreground)] hover-ink shrink-0"
        >
          <svg
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.45"
            strokeLinecap="round"
          >
            <rect x="2" y="2.5" width="12" height="11" rx="2" />
            <path d="M5.75 2.5v11" />
          </svg>
        </button>

        {route === "attention" || !space ? (
          <>
            <h1 className="text-lg font-semibold tracking-[-0.025em] truncate">Attention</h1>
            <span
              className={`px-2 py-0.5 rounded-full text-xs tabular-nums ${
                attentionCount > 0 ? "ember-pill" : "ok-pill"
              }`}
            >
              {attentionCount} open
            </span>
          </>
        ) : (
          <>
            <h1 className="text-base sm:text-lg font-semibold tracking-[-0.025em] truncate">
              {space.name}
            </h1>
            <div
              className="seg-2 hidden sm:inline-grid"
              data-idx={spaceTab === "access" ? "1" : "0"}
              role="tablist"
              aria-label="Space tabs"
            >
              <span className="seg-2-thumb" aria-hidden="true" />
              <button
                type="button"
                role="tab"
                aria-selected={spaceTab === "workspace"}
                onClick={() => onChangeSpaceTab("workspace")}
                className={`relative z-10 px-3 py-1 text-xs font-medium whitespace-nowrap ${
                  spaceTab === "workspace"
                    ? "text-[var(--foreground)]"
                    : "text-[var(--muted-foreground)]"
                }`}
              >
                Workspace
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={spaceTab === "access"}
                onClick={() => onChangeSpaceTab("access")}
                className={`relative z-10 px-3 py-1 text-xs font-medium whitespace-nowrap ${
                  spaceTab === "access"
                    ? "text-[var(--foreground)]"
                    : "text-[var(--muted-foreground)]"
                }`}
              >
                Access &amp; Sync
              </button>
            </div>
          </>
        )}
      </div>

      <div className="flex items-center gap-2 shrink-0">
        {route === "space" && space && spaceTab === "workspace" && (
          <button
            type="button"
            onClick={onOpenRules}
            className="pressable hover-wash px-2.5 py-1.5 rounded-lg quiet-pill text-xs font-medium tabular-nums"
          >
            Rules ({space.rules?.length || 0})
          </button>
        )}
        <button
          type="button"
          onClick={onOpenCmd}
          className="pressable px-3.5 py-1.5 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] text-xs font-medium"
        >
          Push
        </button>
      </div>
    </header>
  );
}
