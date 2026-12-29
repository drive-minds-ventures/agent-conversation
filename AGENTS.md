# Agent Relay — Repository Rules

- Stack: **Go `1.24+`** backend (`main.go`, `internal/*`) embedding a **Vite + React 19 + TypeScript + Tailwind CSS v4** frontend (`frontend/`).
- Before finishing any change, run `cd frontend && npm run build`, `go vet ./...`, and `go test -race ./...`.
- Always open Firestore with `firestore.NewClientWithDatabase(ctx, cfg.ProjectID, cfg.FirestoreDatabaseID)` (`agent-relay-db`) — never `app.Firestore(ctx)`.
- Keep all V3, identity, allowlist, token, and OAuth writes strictly server-side via the Go Admin SDK; client `onSnapshot` subscriptions in `firestore.rules` remain read-only and scoped to verified allowlisted members.
- Use `/api/health` for health checks (`/healthz` is reserved on Cloud Run).
- Never log or commit real secrets, tokens (`ar_`, `aro_`, `arr_`), or built binaries (`/server`, `/frontend/dist`).
- Route all write inputs through `internal/scrub` and wrap peer-authored MCP read payloads with `scrub.WrapUntrustedJSON`.
- Keep MCP `ServerOptions.Instructions` and `relay_checkpoint` descriptions domain-neutral (code, planning, trips, research, memos).
- Put custom CSS rules that share elements with Tailwind v4 utilities (e.g., `.seg-2`, `.seg-3`) inside `@layer components` in `frontend/src/styles/theme.css`.
