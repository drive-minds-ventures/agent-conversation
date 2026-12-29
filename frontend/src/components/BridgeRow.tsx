import { useEffect, useRef, useState } from "react";
import { AGENTS } from "../lib/agents";
import type { StrandDoc, TimelineEvent } from "../lib/types";

interface Props {
  event: TimelineEvent;
  strands: StrandDoc[];
  isNew: boolean;
  onAdvance: (bridgeId: string) => void;
}

export function BridgeRow({ event, strands, isNew, onAdvance }: Props) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const corePathRef = useRef<SVGPathElement | null>(null);
  const [size, setSize] = useState({ w: 600, h: 82 });
  const animatedRef = useRef(false);

  const reduced =
    typeof window !== "undefined" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const update = () => {
      const r = el.getBoundingClientRect();
      if (r.width > 12) {
        setSize({ w: Math.round(r.width), h: Math.max(82, Math.round(r.height)) });
      }
    };
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  useEffect(() => {
    if (!isNew || reduced || animatedRef.current) return;
    const p = corePathRef.current;
    if (!p || typeof p.getTotalLength !== "function") return;
    animatedRef.current = true;
    const len = p.getTotalLength();
    p.style.strokeDasharray = `${len}`;
    p.style.strokeDashoffset = `${len}`;
    p.getBoundingClientRect();
    p.style.transition = "stroke-dashoffset 420ms cubic-bezier(0.23, 1, 0.32, 1)";
    p.style.strokeDashoffset = "0";
  }, [isNew, reduced, size.w]);

  const n = Math.max(1, strands.length);
  const fromIdx = Math.max(
    0,
    strands.findIndex((s) => s.id === event.fromStrandId)
  );
  const toIdx = Math.max(
    0,
    strands.findIndex((s) => s.id === event.toStrandId)
  );
  const fromStrand = strands[fromIdx] || strands[0];
  const toStrand = strands[toIdx] || strands[0];
  const fromAgent = fromStrand ? AGENTS[fromStrand.agent] : AGENTS.ag;
  const toAgent = toStrand ? AGENTS[toStrand.agent] : AGENTS.claude;

  const lanePct = (idx: number) => ((idx + 0.5) / n) * 100;
  const x1 = (lanePct(fromIdx) / 100) * size.w;
  const x2 = (lanePct(toIdx) / 100) * size.w;
  const y1 = 6;
  const y2 = size.h - 6;
  const d = `M ${x1.toFixed(1)} ${y1} C ${x1.toFixed(1)} ${(size.h * 0.58).toFixed(1)}, ${x2.toFixed(1)} ${(size.h * 0.42).toFixed(1)}, ${x2.toFixed(1)} ${y2}`;

  const color =
    event.kind === "bug"
      ? "var(--ember)"
      : event.kind === "resolved"
      ? "var(--success)"
      : fromAgent.color;

  const pillCls =
    event.kind === "bug"
      ? "ember-pill"
      : event.kind === "resolved"
      ? "ok-pill"
      : fromAgent.pill;

  const receiptText =
    event.receipt === "pulled"
      ? ` — Pulled by ${toAgent.name}`
      : event.receipt === "queued"
      ? " — Queued"
      : event.receipt === "resolved"
      ? " — Resolved"
      : "";

  const canAdvance = Boolean(event.receipt && event.receipt !== "resolved");

  return (
    <div className="relative z-10 py-1.5">
      {/* Dedicated 82px row — ONE bridge per row guarantees zero label overlap */}
      <div ref={containerRef} className="hidden sm:block relative h-[82px] w-full">
        <svg
          width={size.w}
          height={size.h}
          viewBox={`0 0 ${size.w} ${size.h}`}
          className="absolute inset-0 w-full h-full pointer-events-none"
          aria-hidden="true"
        >
          <path
            d={d}
            fill="none"
            stroke={color}
            strokeWidth={7}
            strokeOpacity={0.14}
            strokeLinecap="round"
          />
          <path
            ref={corePathRef}
            d={d}
            fill="none"
            stroke={color}
            strokeWidth={1.9}
            strokeOpacity={0.92}
            strokeLinecap="round"
          />
          <circle cx={x1} cy={y1} r={3} fill={color} />
          <circle cx={x2} cy={y2} r={3.8} fill={color} />
          {!reduced && (
            <circle r={3.4} fill={color}>
              <animateMotion
                dur={event.kind === "bug" ? "2.1s" : "2.7s"}
                repeatCount="indefinite"
                path={d}
              />
            </circle>
          )}
        </svg>
        <div className="absolute inset-0 flex items-center justify-center pointer-events-none">
          <span
            className={`pointer-events-auto inline-flex items-center gap-1.5 px-3 py-1 rounded-full bg-[var(--card)] text-xs font-medium whitespace-nowrap ${pillCls}`}
            style={{ boxShadow: "var(--card-shadow)" }}
          >
            <span>
              {event.label}
              {receiptText}
            </span>
            {canAdvance && (
              <button
                type="button"
                onClick={() => onAdvance(event.id)}
                className="pressable px-1.5 py-0.5 rounded-full bg-[var(--background)] text-[var(--foreground)] hover:opacity-80"
              >
                Advance
              </button>
            )}
          </span>
        </div>
      </div>

      {/* Mobile compact receipt */}
      <div
        className={`sm:hidden px-3 py-2 rounded-lg bg-[var(--card)] flex items-center justify-between gap-2 text-xs ${pillCls}`}
      >
        <span className="font-medium truncate">
          {event.label}
          {receiptText}
        </span>
        {canAdvance && (
          <button
            type="button"
            onClick={() => onAdvance(event.id)}
            className="pressable px-2 py-0.5 rounded-full bg-[var(--background)] text-[var(--foreground)] shrink-0"
          >
            Advance
          </button>
        )}
      </div>
    </div>
  );
}
