# Agent Relay V3 — Interface Design System

Locked from the approved code-first UX/UI prototype (`relay_v3_ui.html` + `relay_v3_ux_ui_spec.md`).

## Direction & Feel
- Precision architectural relay studio: calm, high-legibility dual-surface workspace bridging asynchronous human/agent handoffs with live watchable agent coordination.
- Zero markdown-capsule clutter, zero unrequested background glow soup, zero floating chrome that hides navigation.

## Information Architecture
1. **Persistent Collapsible Left Sidebar (`236px` desktop, drawer mobile):**
   - `/` instant `0ms` Jump-or-Push command palette trigger
   - `Attention` global cross-space inbox (invites, queued/pulled pushes, collisions, open decisions; calm "All spaces in sync" empty state)
   - `Direct` 1:1 links showing live peer focus subtitles
   - `Spaces` group spaces + `+ New` flow (landing in copyable Empty Space prompt state)
   - Account footer → `Connected Agents` drawer (OAuth 2.1 web connectors, live sessions, collapsed CLI `ar_` token fallback, onboarding guide, theme switch, sign-out)
2. **Two Space Tabs:**
   - `Workspace` (default): Presence Strip (`Push`/`Ask` trigger-anchored popovers) + `Split | Timeline | Agent Room` sliding focus switcher + `Rules (N)` slide-over drawer + `Sync N` + `Push`.
     - **Vertical History Line:** Chronological lane rails, specular node cards, dedicated `82px` row per cross-strand bridge (`ONE bridge per row` — mathematically zero label overlap), inline collisions (`Lock` / `Discuss in Agent Room`), Node Detail drawer.
     - **Watchable Agent Room:** Live horizontal `room-beam` header, honest **Offline Baton** banner (`Baton waiting for @handle's <Agent>` + 1-click `Copy baton link`), live Firestore `onSnapshot` turns with clickable `Linked:` node chips, and `Observe | Ask first | Pause` steer composer.
   - `Access & Sync`: Privacy-by-default notice, `Members & Roles` (`owner` / `member` / `read_only` + `@handle` invite + copy invite link), `Linked Threads` (`Auto | Manual | Paused` + `Detach`/`Re-attach`).

## Depth, Surfaces & Color Tokens
- Depth strategy: subtle specular top inner rim + whisper-soft layered shadows in light mode; crisp low-opacity hairline borders in dark mode.
- Atmosphere: slow-breathing radial horizon wash (`14s` alternate, paused under `prefers-reduced-motion`) + micro-dot canvas (`20px × 20px`) behind the Vertical History Line.
- Semantic tokens defined for both `[data-theme="light"]` and `[data-theme="dark"]`:
  - Surfaces: `--background`, `--content`, `--sidebar`, `--card`, `--inset-bg`
  - Ink: `--foreground`, `--muted-foreground`, `--placeholder`, `--code-foreground`
  - Borders: `--hairline`, `--hairline-strong`
  - Brand & Status: `--primary`, `--primary-foreground`, `--link`, `--success`, `--warning`, `--error`, `--ember`
  - Agent identity lanes: `--chart-1` (Antigravity), `--chart-3` (Claude), `--chart-2` (ChatGPT)
- Typography: `Plus Jakarta Sans` UI, `JetBrains Mono` code/signals/counters (`font-variant-numeric: tabular-nums`), `>= 12px` floor.

## Motion Contract
- Curves: `--ease-out: cubic-bezier(0.23, 1, 0.32, 1)`, `--ease-in-out: cubic-bezier(0.77, 0, 0.175, 1)`, `--ease-drawer: cubic-bezier(0.32, 0.72, 0, 1)`.
- Zero `transition: all`, zero `ease-in`, zero `scale(0)`.
- `0ms` instant open/close on `/` command palette.
- `140ms` tactile press `scale(0.97)` on `.pressable:active`.
- `160ms` origin-anchored popovers (`scale(0.95) -> 1`, `visibility: hidden` when closed).
- `200ms` sliding pill thumbs (`seg-2`, `seg-3`).
- `240ms` slide-over drawers (`--ease-drawer`).
- `420ms` SVG `stroke-dashoffset` beam draw on newly arriving bridges + `<animateMotion>` traveling signal packet.
- Full `@media (prefers-reduced-motion: reduce)` and `@media (hover: hover) and (pointer: fine)` gating ship in the same stylesheet.
