# TsugiBoard REST API

The authoritative REST reference is the OpenAPI 3.0 document in
[`openapi.yaml`](openapi.yaml). It is embedded in the server binary and served
at `GET /api-docs` (for example `curl http://localhost:4242/api-docs`), so the
live endpoint always matches the repository copy.

- **Base URL:** `http://<host>:4242` by default.
- **Format:** JSON; unknown fields are rejected. Errors are
  `{"error": "..."}` with status 400 (validation/hidden write/cycle/blocked
  without claim), 404 (unknown ref), 409 (claimed task mutated without its
  matching `claim` key or `force: true`, or another constraint conflict), or
  413 (oversized body/image).
- **Auth:** none. Anyone reaching the port can read and write everything;
  use a trusted LAN or Tailscale only.
- **Surfaces:** `/api/board`, `/api/tasks`, `/api/tasks/{idOrRef}`
  (including comments, images, `POST .../claim`, and `POST .../release`),
  `/api/projects`, `/api/settings`, and `/api/events` (long-poll with cursor
  and `reset: true` semantics); `/healthz` for healthchecks; `/` for the web
  UI; `/mcp` for MCP (when `mcp_http` is enabled).
- **Task payloads and filters:** optional `due_date`, `archived_at`,
  `claimed`, and `blocked` fields; `GET /api/tasks?all=true` exports include
  archived tasks, while board/list reads hide archived tasks unless the filter
  contains `is:archived`. `PATCH /api/tasks/{idOrRef}` accepts `claim` and
  `force` for claimed tasks; comment-only patches remain allowed without them.

Agent-oriented workflow guidance, handoff conventions, filter examples, and
event consumption are in [`agent-guide.md`](agent-guide.md). The feature
ledger is [`FEATURES.md`](FEATURES.md).
