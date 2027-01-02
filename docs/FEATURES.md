# TsugiBoard Feature Ledger

Baseline snapshot: project behaviour specification observed **2026-12-25**.
This ledger was seeded from the design spec
(`docs/superpowers/specs/2026-12-25-tsugi-board-design.md`, §5 and §12).
Future behaviour changes enter only through the reviewed PR process; nothing
auto-merges.

Status values: **Implemented**, **Deferred**, **Diverged**, **Not-applicable**.

## Functional specification (§5)

| Spec § | Behaviour | Status | Notes |
|---|---|---|---|
| 5.1 | Projects with name, archive state, mutable display name, immutable slug | Implemented | §12.1 slug generation and uniqueness |
| 5.1 | Task public id `slug#number`; per-project numbers never reused | Implemented | §12.1; collision renumber on cross-project move |
| 5.1 | Task fields: id, project, number, title, description, due_date, status, tags, url, human, priority, escalated, taken_by, claimed, blocked, waits_on, position, timestamps | Implemented | Stable TaskOut JSON; optional fields omitted when unset/hidden; due_date is date-only YYYY-MM-DD; claim_key never exposed |
| 5.1 | Comments with author and timestamps; 16 KiB body limit | Implemented | Oversize/empty rejected atomically in service layer |
| 5.1 | Image attachments stored under the data volume and served by URL | Implemented | Upload cap configurable, default 10 MiB |
| 5.1 | Append-only event log with configurable retention (default 1000) | Implemented | Retention precedence board > server > 1000 (§12.7) |
| 5.2 | Fixed columns `backlog, todo, doing, review, done, closed`; defaults Backlog off, Closed off, Priority on | Implemented | Column order is enum order |
| 5.2 | Backlog/Closed toggles hide tasks in place; direct task fetch still works | Implemented | §12.2; stored status/priority preserved byte-for-byte |
| 5.2 | Done/closed/archived do not block dependents; `next_task` skips them; open-count excludes them | Implemented | Closed counts as finished only when enabled; archived blockers resolve waits while edges stay stored |
| 5.3 | Browser board with drag-and-drop between/within columns and persisted positions | Implemented | Web UI at `/` |
| 5.3 | Multi-select and group move/tag/delete; per-column add button | Implemented | Web UI; column `+` limited to Backlog/To do, explicit `status` remains available via REST/MCP |
| 5.3 | Task panel: fields, waits-on picker, comments, images, move-to-project, resizable/expandable | Implemented | Web UI |
| 5.3 | Sidebar projects with drag reorder, archive/restore, archived group, settings/about | Implemented | Shared server state |
| 5.3 | List view with sorting and grouping by status/priority | Implemented | Web UI |
| 5.3 | Mobile-friendly layout: drawer sidebar, wrapping topbar, full-screen task panel, scrollable board/list | Implemented | Responsive CSS + sidebar drawer toggle; Home and Overview stack on small screens |
| 5.3 | Stage timing history (created + each status move) and list Duration column (Doing→Done) | Implemented | Durable `task_stage_history`; `TaskOut` adds `doing_started_at`, `done_at`, `doing_to_done_seconds`; `TaskDetail` adds `stage_history` |
| 5.3 | Task archive/restore (`archived` patch, `archived_at`, `is:archived` filter, Archived toggle/panel action) | Implemented | Hidden from board/list/search/next_task/open_count by default; direct fetch works; exports include archived; archived blockers resolve waits while preserving edges |
| 5.3 | Cross-project Home dashboard (sidebar Home; fresh browser landing) | Implemented | Reuses GET /api/board?done=all across projects; excludes archived projects/tasks and done/closed; count strip plus Needs attention / In progress / Upcoming / Other open work (grouped by project); filter + human-only apply; task panel opens from rows and live events refresh |
| 5.3 | Per-project Overview (view toggle beside Board/List) | Implemented | Reuses GET /api/board?done=all&project=<slug> + filter q; archived tasks excluded by default and shown only with an explicit `is:archived` filter; counts Open, Doing, Review, Done (7d), Overdue, Due this week, Blocked, Waiting, Needs human; sections Needs attention / In progress (doing/review, overlapping Needs attention) / Upcoming / Recently updated grouped by status; filter + human-only apply; archived project banner; task panel + live events integrate; no new backend endpoint |
| 5.3 | Human-only filter toggle; filter/search box and keyboard shortcuts | Implemented | Per spec §5.3 |
| 5.3 | Settings page: column/priority toggles, hidden properties, theme, EN/ZH language, retention, what's-new | Implemented | PWA/notification and editor settings excepted below |
| 5.3 | Escalated, waiting, taken_by, archived, and blocked badges; footer trust notice | Implemented | No-auth warning stated in UI |
| 5.3 | PWA install prompt and offline mode | Deferred | Server v1 omits; documented divergence |
| 5.3 | OS/Web Push notifications | Deferred | Server v1 omits |
| 5.3 | Opening descriptions/links in a local `file://` editor | Deferred | Server has no local editor; `file://` links stay plain text |
| 5.4 | `GET /api/board` board order, newest-50 done/closed cap unless `done=all`, filter and project scope | Implemented | Shared service layer |
| 5.4 | Task CRUD, comments, image upload/serve, project create/rename/archive/restore/reorder, settings, events | Implemented | Strict JSON, body caps |
| 5.4 | Stable TaskOut contract with optional fields only when set | Implemented | OpenAPI schema + code projection |
| 5.4 | `GET /api/events` long-poll with opaque cursor, `reset: true` on unknown/trimmed cursor, project filter | Implemented | §12.7 extra event kinds and two-event cross-project move |
| 5.4 | `GET /api-docs` OpenAPI and `GET /healthz` 200 `ok` | Implemented | Embedded `docs/openapi.yaml` |
| 5.5 | MCP Streamable HTTP at `/mcp` with exactly eight tools | Implemented | §12.8 amended: added claim_task and release_task; no standalone comment/project/image/delete tools |
| 5.5 | Keyed agent claims: next_task/claim_task return claim key; claim_task/release_task, blocked state, REST claim/release endpoints | Implemented | Claimed tasks lock mutating updates unless matching claim or force:true; comment-only allowed; claims end on leaving doing/archive/release; key never exposed |
| 5.5 | Claim awareness: `claimed`/`blocked` in TaskOut; `is:claimed`/`is:blocked` filters; UI holder/blocked badges + release | Implemented | Coordination only, not security (no auth) |
| 5.5 | `list_projects` excludes archived projects with no open tasks | Implemented | Returns slug/name/archived/open_count; open_count excludes done, closed, and archived tasks |
| 5.5 | `list_tasks` / `get_task` honest filtering; done/closed and archived only when requested | Implemented | Archived requires non-negated `is:archived`; hidden columns/properties withheld |
| 5.5 | `next_task` skips human, waiting, backlog, closed, archived; priority/due_date/position/created/id order; atomic claim sets doing + taken_by + claim key | Implemented | §12.4; due dates sort earliest first with undated last; response includes claim key |
| 5.5 | `add_task` error surface for disabled columns/properties | Implemented | Tool errors name the refused field |
| 5.5 | `update_task` atomic mutation + optional comment; oversize/empty/refused saves nothing | Implemented | Enforced in service layer shared with REST |
| 5.5 | Handoff guidance (Completed/Remaining/Verified/Next step; escalate = review+escalated) | Implemented | Guidance in tool descriptions; not enforced |
| 5.5 | Project resolution from caller git remote | Diverged | Server cannot see caller repo; agents pass `project` explicitly |
| 5.6 | Shared filter grammar: AND, negation, quotes, all documented qualifiers, ranges, counts, dates, `id:` forms | Implemented | §12.6 semantics; parser/matcher shared by REST/MCP/UI |
| 5.6 | Hidden properties cannot be filtered or bypassed | Implemented | Filter terms on hidden properties match nothing |
| 5.7 | CLI thin HTTP client: `add`, `export` (md/json), `mcp`, `--version`, `--server`/`TSUGI_SERVER_URL` | Implemented | §12.10 export shape; single file output; export reads all statuses including archived via `GET /api/tasks?all=true` (Implemented-after-fix in Task 9) with graceful fallback to `/api/board?done=all` on older servers; md/json include due, archived, and blocked metadata |
| 5.7 | `connect`, `share`, `join`, `sync`, `service`, `update` subcommands | Diverged | Not present; central server deployment replaces them |
| 5.7 | `mcp` subcommand prints MCP URL + client config snippets | Implemented | Claude Code, Codex, Gemini CLI snippets |
| 5.8 | Server config via file/env/flags with defaults port 4242, listen, data_dir, mcp_http, retention, image cap, hosts | Implemented | Env wins over file; explicit flags override both |
| 5.8 | Board settings persisted server-side and shared by all clients | Implemented | Columns, priority, hidden properties, theme, language, retention |
| 5.8 | Path-prefix serving and `hosts` allow-list | Diverged | Inert parity settings per §12.9; v1 serves root path only, unknown hosts not rejected |
| 5.8 | Per-machine-only settings beyond bind config | Not-applicable | Server topology has no per-machine editor/listen preferences |

## Normative decisions (§12)

| Spec § | Decision | Status | Notes |
|---|---|---|---|
| 12.1 | Immutable slug, unique slug generation, non-reused task numbers, collision renumber on move | Implemented | Public refs remain unique |
| 12.2 | Column/priority toggles hide in place, direct fetch still works, emit settings.updated | Implemented | Stored data preserved exactly |
| 12.3 | Permissive delete unblocks dependents; cycles/self-refs rejected; cross-project moves drop crossing edges; escalated clears only on status change; taken_by lifecycle | Implemented | Atomicity covers all refusals |
| 12.4 | `next_task` eligible set, optional project scope, priority/due_date/position/created/id order, atomic claim with key | Implemented | Concurrency-tested; claim key required for later mutations |
| 12.5 | Hidden properties enforced in service layer for reads, writes, comments, filters; no data loss | Implemented | REST and MCP behave identically |
| 12.6 | Plain-text search scope, count/date/due/id/priority semantics, explicit status and state queries | Implemented | Includes `is:archived`, `is:claimed`, `is:blocked`; unknown qualifier treated as text |
| 12.7 | Extended event kinds, two events for cross-project moves, retention precedence and oldest-first trim | Implemented | `from_project`/`to_project` fields |
| 12.8 | MCP surface updated to eight tools (claim_task, release_task added); update_task mutation/comment rules plus claim lock/force; ledger baseline pinned 2026-12-25 | Implemented | This ledger seeded from that baseline; claim additions recorded above |
| 12.9 | Root-path serving; hosts allow-list inert; `mcp_http=false` disables `/mcp` with 404; no stdio MCP mode | Diverged | Path-prefix/hosts and stdio are divergences; `mcp_http` toggle works |
| 12.10 | CI publishes linux/darwin arm64/amd64 binaries; container runs server, binaries act as HTTP clients; single-file export | Implemented | Image build/run pending first CI tag or Pi deploy (no Docker on authoring host); export includes hidden-column and archived tasks via explicit export read (Implemented-after-fix, Task 9) |

## Delivery and security (§6–§8)

| Spec § | Behaviour | Status | Notes |
|---|---|---|---|
| 6 | No authentication; LAN/Tailscale trust warning in docs, UI, and compose header | Implemented | Anyone reaching the port has full access |
| 6 | Body caps, strict JSON, no shell execution, `file://` never fetched | Implemented | Comment 16 KiB, image cap 10 MiB default |
| 7 | Single Go binary, embedded frontend/OpenAPI, SQLite WAL data volume, shared service layer | Implemented | `modernc.org/sqlite`, cgo-free |
| 8 | Dockerfile multi-stage non-root distroless runtime, healthcheck on `/healthz`, arm64+amd64 | Implemented | Authored and statically reviewed; build/run verification pending CI/Pi |
| 8 | Compose single service, configurable port, named volume, restart policy | Implemented | Authored; compose parsing checked locally, runtime pending |
| 8 | CI vet/test/race and tag release binaries + multi-arch image | Implemented | Workflow authored; first run pending push/tag |

## End-to-end acceptance verification (Task 9, spec §11)

Mechanically verified against the real server mux (REST + MCP + embedded web)
and real MCP client in `internal/e2e/e2e_test.go`:

| Spec §11 criterion | Test |
|---|---|
| 2 Human flow: project/tasks (tags, priority, human, waits-on), column moves incl. backlog/closed, comments, image upload/fetch, every filter qualifier group, archive/restore + MCP exclusion | `TestSpec11HumanFlow` |
| 3 Agent flow: eight-tool MCP surface, `add_task`, `next_task` skips human/waiting/closed/backlog/done, claim key lock + atomic `update_task` handoff to review+escalated with clientInfo attribution, oversize/empty comment refusals save nothing | `TestSpec11AgentMCPFlow` |
| 4 Events: PATCH move long-poll `task.moved` <=1s, unknown cursor `reset:true`, cross-project move two events under both projects, settings toggle `settings.updated` | `TestSpec11EventsLongPoll` |
| 2/4 Toggles: backlog off excludes board/list while direct fetch works, re-enable restores order+priorities; hidden tags reject REST+MCP writes and omit reads | `TestSpec11ToggleHideRestore` |
| 2/5 CLI: in-process `add` prints ref; md/json export contains task+comment and hidden-column tasks via all-status export read (Implemented-after-fix) | `TestSpec11CLIRoundTripAndExport` |
