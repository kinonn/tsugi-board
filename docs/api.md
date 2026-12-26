# TsugiBoard REST API

The authoritative REST reference is the OpenAPI 3.0 document in
[`openapi.yaml`](openapi.yaml). It is embedded in the server binary and served
at `GET /api-docs` (for example `curl http://localhost:4242/api-docs`), so the
live endpoint always matches the repository copy.

- **Base URL:** `http://<server-host>:4242` by default.
- **Format:** JSON; unknown fields are rejected. Errors are
  `{"error": "..."}` with status 400 (validation/hidden write/cycle), 404
  (unknown ref), 409 (conflict), or 413 (oversized body/image).
- **Auth:** none. Anyone reaching the port can read and write everything;
  use a trusted LAN or Tailscale only.
- **Surfaces:** `/api/board`, `/api/tasks`, `/api/tasks/{idOrRef}`
  (including comments and images), `/api/projects`, `/api/settings`, and
  `/api/events` (long-poll with cursor and `reset: true` semantics);
  `/healthz` for healthchecks; `/` for the web UI; `/mcp` for MCP (when
  `mcp_http` is enabled).

Agent-oriented workflow guidance, handoff conventions, filter examples, and
event consumption are in [`agent-guide.md`](agent-guide.md). The feature
ledger is [`FEATURES.md`](FEATURES.md).
