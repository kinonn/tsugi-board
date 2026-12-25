# TsugiBoard () — Design Spec

- **Date:** 2026-12-25
- **Status:** Approved design, pending plan
- **Target repo:** `~/projects/tsugi-board`
- **Display name:** TsugiBoard
- **CLI / API namespace:** `tsugi` (binary `tsugi`, env `TSUGI_SERVER_URL`)
- ** reference:** external project (observed behaviour only)

## 1. Intent and why

the external project is a single-binary kanban board built for one user-machine: a human in the
browser and coding agents over MCP working on the same tasks. Multi-computer
use is handled client-side (share/join/sync between local instances).

We want the opposite topology: **one always-on server on a Raspberry Pi** that
every browser and every agent connects to, deployed as a container. Single
copy of the board, single backup, no per-machine sync.

The  project is . This is a ** reimplementation**:
the functional spec below was derived exclusively from the project's public
user-facing documentation (README, screenshots, published MCP/REST behaviour
descriptions). No  source code was read for this spec, and none may be
copied into this repo. Behavioural compatibility is the goal; code must be
original.

## 2. Goals, non-goals, anti-goals

### Goals

- Server-first kanban: projects, board columns, tasks, comments, images,
  for humans (web UI) and agents (MCP + REST) on the same data.
- Functional parity with the project's documented behaviour (see §5), minus the
  explicitly excluded local-instance features (§3).
- Runs as one Docker container on an ARM64 Raspberry Pi using tens of MB of
  RAM; one persistent data volume; zero external services.
- Agent-readable documentation shipped in the repo (`AGENTS.md`,
  `docs/agent-guide.md`, OpenAPI under `/api-docs`, MCP tool descriptions)
  so an agent can use the board without reading our source.
- A mechanism that keeps this implementation tracking  feature
  changes (§9).

### Non-goals

- No general-purpose project-management suite (no sprints, epics, time
  tracking, Gantt, reporting).
- No multi-tenancy, workspaces, or per-user permissions.
- No migration/importer from the project's SQLite schema in v1 (backlog; a
  JSON/Markdown export exists , import is a later addition).
- No public-internet deployment story: LAN/Tailscale trust model only (§6).

### Anti-goals (failure even if it "works")

- Copying  code, assets, or text beyond short factual labels
  (column names, tool names) — the  contamination this project exists
  to avoid.
- Forking  or vendoring its binary — same contamination, worse
  operationally.
- A second database server (Postgres etc.) — violates the one-container,
  one-volume operational simplicity that is the point of the Pi deployment.
- Silent auto-applying  changes — tracking produces proposals, a
  human (or a reviewed PR) applies them.

## 3. Locked decisions (from grill, 2026-12-25)

| Decision | Choice |
|---|---|
| Auth / exposure | LAN/Tailscale only, **no login**. Server binds as configured; docs state plainly: anyone who can reach the port can use the board and the MCP endpoint. |
| Container runtime | Docker + Compose. Deliverable includes `Dockerfile` (multi-stage, Go build → scratch/distroless-style runtime) and `compose.yaml`. Docker is installed on the Pi at deploy time, not required to develop. |
| Scope | **Full functional parity** with  documented behaviour, except the three local-instance features below. |
|  tracking | Weekly cron: diff  README + releases → feature ledger + draft PR(s) on this repo. Never auto-merge. |
| Licence / location | **MIT**, `~/projects/tsugi-board`, with a  notice (``). |

### Explicitly out of scope (topology makes them obsolete)

- `share` / `join` — with one central server there is nothing to join.
- `sync` (git-backed board replication between machines) — replaced by the
  container volume; backup/export covers the requirement.
- Self-update of a local binary ( `the external project update`) — container image updates
  replace it.
- `file://` editor-opening integration — a server has no local editor to
  open files in. `file://` links in descriptions remain plain text links.
- PWA install prompt / offline mode and OS push notifications via Web Push —
  deferred; settings toggles exist in , server v1 omits them
  (documented divergence, tracked in §9 ledger as Deferred).

Everything else documented  is in scope.

## 4. Approaches considered

**A. Go single binary + SQLite + embedded frontend (chosen).**
One static Go binary serves the web UI (embedded assets), REST API, and MCP
endpoint; SQLite (embedded, WAL mode) on a mounted volume is the only store.
Matches the deployment target exactly: ARM64 binary in a ~30 MB image, tens of
MB RAM, one volume to back up. Tradeoff accepted: vanilla-JS frontend is more
manual than a framework, and there is no Go toolchain on the dev host today
(builds run in container/CI; host `go` install is a dev-only convenience).

**B. Python/FastAPI.** Fastest to write, mature MCP SDK, host already has
Python 3.13. Rejected: ~150 MB+ runtime image, pip dependency churn, weaker
long-term fit for an always-on appliance.

**C. TypeScript/Node + React.** Best frontend DX and MCP SDK maturity.
Rejected: Node runtime in the container, ARM build complexity, largest
footprint, npm supply-chain surface.

## 5. Functional specification

Derived from  README behaviour (observed, not copied). Column/status
names, tool names, and filter qualifiers are short factual labels required
for behavioural compatibility and are not code.

### 5.1 Domain model

- **Project**: named board partition. Has archives state. Tasks belong to
  exactly one project. A task's public id is `<project>#<n>` where `n` is a
  per-project sequence that never reuses numbers (kept across moves between
  projects).
- **Task**: `id` (integer, global), `project`, `per-project number`,
  `title`, `description` (Markdown), `status` (column), `tags` (string list),
  `url` (optional link), `human` (bool — agents leave it alone),
  `priority` (P0 highest … P3, unset counts as P2 for ordering),
  `escalated` (bool, set by agents handing to human; cleared when the task
  next moves), `taken_by` (agent client name while in `doing`, cleared on
  leaving `doing`), `waits_on` (task references, same project),
  `position` (ordering within column), `created_at`, `updated_at`.
- **Comment**: `id`, `task`, `body` (Markdown), `author` (agent client name
  or `human`), timestamps. Max body size 16 KiB.
- **Image/attachment**: uploaded via paste/drop in UI or API; stored on the
  volume; referenced from description/comment markdown.
- **Event**: append-only change log (see §5.8), retained last N=1000
  (configurable).

### 5.2 Columns and statuses

Default enabled columns, left to right: `backlog` (optional, agents leave
alone), `todo`, `doing`, `review`, `done`, plus `closed` (optional; finished
like done: does not block dependents, never taken by `next_task`, project
open-count excludes it). Backlog and Closed are settings toggles; when off,
those statuses are hidden and unavailable to agents. Column order is fixed
by the enum, not user-configurable in v1.

### 5.3 Human web UI

Browser board at `/`:

- Columns render tasks in board order; drag-and-drop moves tasks between
  and within columns (reorder persists `position`); multi-select (⌘-click /
  rubber-band) moves/tags/deletes together, dragging one drags the group;
  `+` at top of a column creates a task starting in that column.
- Task panel (click a card): title, description (Markdown), tags, URL,
  priority P0–P3, Human toggle, Waits-on picker (search within project),
  comments thread, images (paste/drop), move-to-another-project picker;
  panel resizable by dragging its left edge, expandable to full window,
  double-click edge resets size.
- Sidebar: project list (drag to reorder, applies to everyone — server
  state), archived-projects group with ⋯ menu Archive/Restore, settings,
  about/whats-new.
- List view: same tasks as sortable/groupable rows (group by status or
  priority).
- Human-only filter toggle; filter box (`f`) and global search (`/` or
  ⌘K) across all projects; keyboard shortcuts `n` new, `f` filter, `Tab`
  to description, `⌘↵` save+close, `Esc` behaviour per  (keep
  typed description/tags, cancel other fields).
- Settings board page: toggles for Backlog column, Closed column,
  Priority feature, Notifications (deferred §3), Theme (system/light/dark),
  Language (EN/ZH), task-property visibility (tags/comments/etc. hidden in
  UI **and** withheld from agents — hiding is a permission, not just CSS),
  events retention count, what's-new notes.
- Escalated tasks show an **Escalated** badge until next moved; waiting
  tasks are dimmed showing what they wait on; doing cards name the agent
  that took them and time since last change.
- PWA/install-app and OS notifications: **deferred** (§3).

### 5.4 REST API (`/api/*`)

JSON; all state-changing calls write an event in the same transaction.

- `GET /api/board?project=<slug>&done=all&q=<filter>` — tasks in board
  order; only newest 50 `done` (and 50 `closed`) unless `done=all`.
- `GET /api/tasks/<id>` — `{task, comments, waits_on, blocks}`.
- `POST /api/tasks`, `PATCH /api/tasks/<id>` (title/description/status/
  tags/url/human/priority/project/waits_on; move-to-project keeps number),
  `DELETE /api/tasks/<id>`.
- `POST /api/tasks/<id>/comments`, image upload endpoint.
- `GET /api/projects`, create/rename/archive/restore/reorder projects.
- `GET /api/events?since=<cursor>&wait=<seconds>&project=<slug>` —
  long-poll: returns `{events:[…], last:"<cursor>"}` immediately on change
  or after timeout; `reset:true` when cursor is unknown (board dropped or
  replaced) — client must re-read board then continue from `last`.
  Event kinds: `task.created`, `task.moved`, `task.updated`,
  `task.deleted`, `comment.added`; one edit = one event (`task.moved` if
  column changed else `task.updated`; pure reorder emits none; cross-project
  move reported under new project). Each event: `id`, `at`, `kind`, `task`
  (`api#12`), `project`, `from`/`to`, `author` where applicable.
- Task JSON contract (stable for scripts): `id`, `project`, `title`,
  `description`, `status`, `tags`, `url`, `human`, `comments` (count),
  `created_at`, `updated_at`, plus `priority`, `escalated`, `waiting_on`
  only when set. Anything else is UI-internal and may change.
- `GET /api-docs` serves OpenAPI 3 spec; `GET /healthz` for container
  healthchecks.

### 5.5 MCP server (`/mcp`, Streamable HTTP)

Tools (names/shapes behaviourally compatible with ):

- `list_projects` — excludes archived projects with no open tasks.
- `list_tasks` / `get_task` — honest filtering (§5.6); closed/done excluded
  unless explicitly requested (`status:closed|all`).
- `next_task` — highest-priority available task: skips `human`, skips
  waiting-on-unfinished (only `done`/`closed`-if-enabled unblocks; `review`
  still blocks), skips closed/done, respects property-visibility settings;
  taking it sets status `doing` and `taken_by` = caller client name.
- `add_task` — create with error surface for disabled columns/properties.
- `update_task` — **atomic**: status change + comment (signed with client
  name) both saved or neither; empty comment, comment >16 KiB, or any
  refused change saves nothing. Handoff conventions:
  to-human = `status:"review"` + `escalated:true` + comment;
  to-agent = `status:"todo"` + comment. Handoff comment shape (guidance in
  tool description, not enforced): Completed / Remaining / Verified /
  Next step.
- Project resolution: agents may pass an explicit project; a matching
  convenience is resolving from the caller's git remote — **server-side
  this is best-effort/no-op** (the server cannot see the caller's repo);
  agents pass `project` explicitly. Documented divergence from the project's
  local resolution.

### 5.6 Filter grammar (shared by UI filter, search, `list_tasks`, `next_task`)

Whitespace = AND. `-` negates a qualifier. Quotes for phrases or literal
qualifier-looking text. Qualifiers: `tag:`, `status:`, `project:`,
`title:`, `description:`, `url:`, `comment:`, `id:`, `comments:`,
`images:`, `created:`, `updated:`, `priority:` (equality or range with
`<`, `<=`, `>`, `>=`, `a..b`), `is:human`, `is:waiting`, `is:escalated`,
`has:` / `no:` over `description|priority|tags|url|comments|images`.
Anything else is plain text. Agents cannot filter through a property
hidden in Settings.

### 5.7 CLI (thin client, `tsugi` binary)

Server deployment means the CLI is an HTTP client, not local DB access:

- `add "<title>"` (`-p`, `-d`, `--tags`, `--priority`, `--status`,
  `--waits-on`, `--human`), `export` (Markdown default, `-f json`,
  `-p`, `-o`), `--version`, `--server <url>` (default from env
  `TSUGI_SERVER_URL` or `http://localhost:4242`).
- No `connect`/`share`/`join`/`sync`/`service`/`update` subcommands
  (§3 exclusions); `mcp` subcommand prints connection instructions for
  MCP clients (URL + config snippets).

### 5.8 Settings and configuration

Server config (file or env, env wins): `port` (4242), `listen` bind address,
`data_dir` (volume path), `mcp_http` (true), events retention, optional
`hosts` allow-list for reverse-proxy hostnames (served at root or a path
prefix; such hosts cannot change sharing — n/a here, kept for parity of
the setting only). Board settings (persisted server-side, shared by all
clients): columns toggles, priority toggle, property visibility, theme,
language, retention. Per-machine-only settings from  (editor,
listen) do not exist server-side beyond bind config.

## 6. Security model

No authentication (locked decision). The threat model is the trusted LAN /
Tailscale tailnet. Consequences stated plainly in docs and in the UI footer:

- Anyone reaching the port can read/write everything, including via MCP.
- Bind defaults: `0.0.0.0:4242` inside the container; Compose publishes the
  port on the host. Recommended host binding is the LAN/Tailscale interface.
- Bodies capped (comment 16 KiB; image size cap configurable, default
  10 MiB); JSON parsing strict; no shell execution anywhere; `file://`
  links never fetched server-side.
- `taken_by` attribution is by client-supplied MCP client name — cosmetic,
  not a security identity. Documented as such.

## 7. Architecture

One Go module, one binary, packages by responsibility:

- `cmd/tsugi` — main; flags/env config; CLI subcommands dispatch.
- `internal/store` — SQLite (modernc.org/sqlite, pure Go — no cgo, so the
  ARM64 container build stays trivial) schema + migrations, transactions,
  event log append in same tx.
- `internal/filter` — filter grammar parser + predicate over tasks.
- `internal/httpapi` — REST handlers, board payload assembly, long-poll
  events (in-process notify channel + DB cursor), image storage.
- `internal/mcp` — MCP Streamable HTTP server (official Go SDK
  `modelcontextprotocol/go-sdk`), tool handlers over the same service layer.
- `internal/service` — domain operations shared by REST and MCP
  (next_task selection, atomic handoff update, waits-on blocking rules).
- `web/` — embedded vanilla-JS frontend (no build step; `go:embed`),
  board/list/task-panel/settings views, drag-and-drop, keyboard shortcuts.
- `docs/` — `agent-guide.md`, `api.md` (OpenAPI source), `FEATURES.md`
  feature ledger, ``.

Data: one SQLite file + `images/` dir in the data volume. Backup = copy
the volume. No other state.

## 8. Delivery

- `Dockerfile`: multi-stage (golang:alpine build → distroless/static or
  scratch runtime), `linux/arm64` + `linux/amd64`, non-root user, volume at
  `/data`, `HEALTHCHECK` on `/healthz`.
- `compose.yaml`: one service, port publish configurable, volume mount,
  restart unless-stopped.
- CI (GitHub Actions): `go vet` + `go test ./...` + container build for
  arm64/amd64 on tag.
- Tests: store-level (transactions, events, numbering), filter grammar
  (-documented examples as cases), service rules (next_task
  skipping, atomic handoff rejection), MCP smoke (tools/list + a
  create→next→handoff round-trip), HTTP API tests via httptest.

## 9.  tracking (locked: weekly cron → ledger + draft PR)

- Job (Hermes cron, weekly): fetch  README + releases feed;
  diff against `docs/FEATURES.md` ledger entries (feature, first-seen
   version/date, our status: Implemented / Deferred / Not-applicable
  / Diverged, spec section ref).
- New/changed  behaviour → ledger rows + a **draft PR** on this
  repo containing a spec amendment proposal (behaviour description only,
  from docs — never  code diffs). Human reviews and merges; the
  implementation plan is then regenerated for that feature.
- The cron never merges, never touches `main` directly, and never reads
   source beyond README/releases/docs pages.

## 10. Open points left to the builder (minor, settled in plan)

- Exact JSON field names beyond the stable contract in §5.4.
- SQLite driver final pick (`modernc.org/sqlite` recommended for cgo-free
  builds; fallback `mattn/go-sqlite3` with CGO in builder stage only).
- MCP SDK version pin and session handling for Streamable HTTP.
- Image storage layout under the volume (`images/<task-id>/<file>`).
- Migration tooling: embedded ordered SQL migrations in `store`, applied
  at boot.

## 11. Acceptance criteria

1. `docker compose up` on ARM64 Pi → board at `:4242`, MCP at `/mcp`,
   data survives container recreate via volume.
2. Human flow: create project/task with tags/priority/human/waits-on,
   drag between columns incl. backlog/closed, comment, attach image,
   filter with every documented qualifier, archive/restore project.
3. Agent flow: MCP `list_projects` → `next_task` (skips human/waiting/
   closed correctly) → `update_task` atomic handoff to review+escalated;
   refused updates (empty/oversize comment) save nothing.
4. `GET /api/events` long-poll delivers `task.moved` within ~1 s of a UI
   drag; cursor reset path exercised.
5. Originality: repo contains no  code; `` records
   sources used (README/docs only) and the prohibition.
6. `docs/agent-guide.md` + OpenAPI let a fresh agent operate the board
   without reading source; weekly  cron job exists and reports
   to the home channel.

## 12. Normative decisions (builder check, 2026-12-25)

Where this section conflicts with earlier sections, this section governs.
These decisions close the builder-check questions; the plan must treat
them as requirements, not options.

### 12.1 Project identity and task numbering

- A project has an immutable `slug` assigned at creation and a mutable
  display `name`. Renaming changes the display name only; the slug, and
  therefore every `slug#n` reference agents hold, stays valid forever.
- Slug generation: Unicode-normalise, lowercase, map runs of
  non-alphanumeric characters to a single `-`, trim leading/trailing `-`;
  empty result becomes `project`; collisions append `-2`, `-3`, … in
  creation order. Slugs never change afterwards.
- A task keeps its per-project number across a move to another project,
  **unless** the target project already uses that number, in which case
  the moved task is allocated the target's next unused number (per-project
  counter, monotonically increasing, numbers never reused after delete).
  Public IDs (`slug#n`) are unique at all times.
- `waits_on` references store global task IDs internally; the public
  `slug#n` form always resolves against the task's current project/number.

### 12.2 Column / priority toggles hide in place

- Turning Backlog, Closed, or Priority off **hides, never moves or
  clears**: stored statuses and priority values are preserved byte-for-byte
  and restored exactly when the feature is re-enabled.
- While Backlog/Closed is off, its tasks are excluded from board payloads,
  list views, `list_tasks`, and `next_task`. Direct fetch
  `GET /api/tasks/<id>` still returns the task (so references never break),
  with its real status.
- While Priority is off, ordering falls back to column position and the
  `priority` field is omitted from API/MCP payloads; filters on
  `priority:` match nothing.
- Toggling emits a `settings.updated` event (§12.7) so all clients refresh.

### 12.3 waits_on lifecycle

- **Delete is permissive:** deleting a task removes every `waits_on`
  reference to it; dependents become unblocked as a consequence.
- **Cycles and self-reference are rejected** at create/update time
  (HTTP 400 / MCP error) and, per atomicity, nothing from that call saves.
- **Cross-project moves drop crossing edges:** after a move, any
  `waits_on` edge whose endpoints are no longer in the same project is
  removed (both the moved task's outgoing refs to the old project and
  other tasks' refs to the moved task).
- `escalated` clears **only when `status` changes** (the §5.3 "until next
  moves" rule). Cross-project moves and reorders without a status change
  leave it set.
- `taken_by`: set by `next_task` and by `update_task` to the caller's MCP
  client name when the task enters `doing`; a human UI/REST move into
  `doing` sets `taken_by: "human"`. Cleared whenever the task leaves
  `doing`, for any reason.

### 12.4 next_task selection contract

- Eligible: status `todo` only (never backlog — agents leave it alone —
  never review/doing/done/closed/hidden), `human=false`, not waiting on
  unfinished tasks, project not archived, columns/properties enabled per
  settings.
- Optional `project` argument restricts to one project; omitted = across
  all projects.
- Order: priority (unset = P2) ascending, then column `position`, then
  `created_at`, then global `id`. First eligible task wins.
- The claim is atomic: selection + status→`doing` + `taken_by` happen in
  one transaction; two concurrent callers can never receive the same task
  (the loser gets the next eligible task or "none").

### 12.5 Property visibility

- Toggleable properties: `description`, `tags`, `url`, `comments`,
  `images`. Hiding is enforced in the **service layer** — REST and MCP
  behave identically, so HTTP scripts cannot bypass the human's setting.
- Reads: hidden properties are omitted from payloads (`comments` hides
  both the count and the thread bodies).
- Writes: setting a hidden property via REST/MCP is rejected with an
  error naming the hidden property; adding a comment while `comments`
  is hidden is rejected the same way. Nothing is silently dropped.
- Filters: a filter referencing a hidden property matches nothing.
- Hiding never deletes data; unhiding restores it exactly.

### 12.6 Filter grammar semantics

- Plain text: case-insensitive substring match over title, description,
  tags, and comment bodies (only those present/visible per §12.5).
- `comments:` / `images:` compare **counts** (equality or range:
  `comments:>2`, `images:1..3`).
- `id:` accepts a global id, a per-project number (scoped by an optional
  `project:` term), or the public form `api#12`.
- `created:` / `updated:` accept a date `YYYY-MM-DD` (that calendar day,
  server timezone) or ranges with `<`, `<=`, `>`, `>=`, `a..b`.
- `priority:` with unset priority counts as P2 (when Priority is on).
- `status:` accepts any column name present in the enum, including
  `done`/`closed` when explicitly asked for (board defaults still cap
  them at newest 50).

### 12.7 Event coverage

- The closed kind list in §5.4 is extended with `project.created`,
  `project.updated`, `project.archived`, `project.restored`,
  `project.reordered`, and `settings.updated`, so every other client
  learns about shared-state changes without polling the whole board.
- A cross-project move emits **two** `task.moved` events — one under the
  old project, one under the new project — carrying `from_project` /
  `to_project` fields, so a client filtered to either project learns of
  the departure/arrival. An unfiltered follower sees both.
- Retention precedence: board Settings value > server config > default
  1000. Lowering retention below current size trims oldest first.

### 12.8 MCP surface is exhaustive

- Tools are exactly: `list_projects`, `list_tasks`, `get_task`,
  `next_task`, `add_task`, `update_task`. No standalone comment,
  project-management, image, or delete tools (those exist over REST/UI).
- `update_task` may mutate: title, description, status, tags, url,
  human, priority, project, waits_on, escalated, plus an optional
  comment saved atomically in the same call. Comment-only updates
  (no other field) are allowed. At least one mutation or a comment is
  required; an empty call is an error.
- Parity baseline is pinned:  README/releases as fetched
  **2026-12-25**. The initial `docs/FEATURES.md` ledger is seeded from
  that snapshot; later  changes enter only via §9.

### 12.9 Hosting and config scope

- v1 serves at the root path only. Path-prefix serving and the `hosts`
  allow-list are **inert parity settings**: stored, shown in config
  docs, ignored at runtime (unknown hosts are not rejected). Recorded
  in the ledger as Diverged; §9 may promote them later.
- `mcp_http=false` disables the `/mcp` endpoint (404); REST and UI are
  unaffected. There is no stdio MCP mode in the server build (§5.7
  `mcp` CLI subcommand prints client connection instructions instead).

### 12.10 CLI distribution and export

- CI publishes the same Go binary as workstation artifacts:
  `linux/arm64`, `linux/amd64`, `darwin/arm64`, `darwin/amd64`. Run
  outside the container it acts as an HTTP client via `--server` /
  `TSUGI_SERVER_URL`; inside the container it is the server binary.
- `export` writes **one file**: all tasks (every status, including
  done/closed/backlog), ordered by project, column order, position;
  comments with bodies and authors included; images listed by stored
  filename reference, not embedded. `-f json` emits the board payload
  shape (tasks + comments); `-p` restricts to one project; `-o` writes
  to file instead of stdout.

