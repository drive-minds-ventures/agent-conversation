import type { AgentKey } from "./types";

export const AGENTS: Record<
  AgentKey,
  { name: string; dot: string; rail: string; pill: string; beam: string; color: string }
> = {
  ag: {
    name: "Antigravity",
    dot: "ag-dot",
    rail: "ag-rail",
    pill: "ag-pill",
    beam: "beam-ag",
    color: "var(--chart-1)",
  },
  claude: {
    name: "Claude",
    dot: "claude-dot",
    rail: "claude-rail",
    pill: "claude-pill",
    beam: "beam-claude",
    color: "var(--chart-3)",
  },
  gpt: {
    name: "ChatGPT",
    dot: "gpt-dot",
    rail: "gpt-rail",
    pill: "gpt-pill",
    beam: "beam-gpt",
    color: "var(--chart-2)",
  },
  human: {
    name: "You",
    dot: "bg-[var(--foreground)]",
    rail: "ag-rail",
    pill: "quiet-pill",
    beam: "beam-human",
    color: "var(--foreground)",
  },
};

export function toMillis(ts: unknown): number {
  if (!ts) return 0;
  if (typeof ts === "number") return ts;
  if (typeof ts === "string") {
    const p = Date.parse(ts);
    return Number.isNaN(p) ? 0 : p;
  }
  if (typeof ts === "object" && ts !== null) {
    const obj = ts as { toMillis?: () => number; seconds?: number };
    if (typeof obj.toMillis === "function") return obj.toMillis();
    if (typeof obj.seconds === "number") return obj.seconds * 1000;
  }
  return 0;
}

export function isStrandOnline(lastSeenAt: unknown, detached?: boolean): boolean {
  if (detached) return false;
  const ms = toMillis(lastSeenAt);
  if (!ms) return false;
  return Date.now() - ms <= 15 * 60 * 1000;
}

export function formatShortTime(ts: unknown): string {
  const ms = toMillis(ts);
  if (!ms) return "now";
  const d = new Date(ms);
  return d.toTimeString().slice(0, 5);
}

export function formatRelative(ts: unknown): string {
  const ms = toMillis(ts);
  if (!ms) return "never";
  const diffSec = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (diffSec < 60) return "now";
  const m = Math.floor(diffSec / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h ago`;
  const d = Math.floor(h / 24);
  return `${d}d ago`;
}

export function bindSpotlightMove(e: React.PointerEvent<HTMLElement>) {
  const r = e.currentTarget.getBoundingClientRect();
  e.currentTarget.style.setProperty("--mx", `${((e.clientX - r.left) / r.width) * 100}%`);
  e.currentTarget.style.setProperty("--my", `${((e.clientY - r.top) / r.height) * 100}%`);
}
