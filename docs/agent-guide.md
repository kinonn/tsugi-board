# TsugiBoard Agent Guide

TsugiBoard is a server-first kanban board shared by humans in the browser and
agents over MCP/REST. This guide shows how to connect, use every MCP tool
correctly, hand work off, and consume live events.

> **Trust model:** there is no authentication. Anyone who can reach the server
> port can read and write the whole board (REST, MCP, and UI). Deploy on a
> trusted LAN or Tailscale tailnet only.

## 1. Connect over MCP

- **Transport:** Streamable HTTP only. There is **no stdio MCP mode**.
- **Endpoint:** `http://<host>:4242/mcp` (default port 4242).
- **Tool count:** eight tools: `list_projects`, `list_tasks`, `get_task`,
  `next_task`, `claim_task`, `release_task`, `add_task`, `update_task`. There
  are no MCP tools for comments, projects, images, or deletion; those are
  REST/UI operations (see §6).
- **Caller name:** the MCP client name (`clientInfo.name`, fallback `agent`)
  is recorded as `taken_by` and the claim holder when claiming a task, and as
  the comment author when you pass a comment to `update_task`. It is cosmetic
  attribution, not authentication.
- **Claims:** `next_task` / `claim_task` return a claim key. Keep it for the
  life of the task and pass `claim` on every mutating `update_task` until the
  task leaves `doing` (or is archived/released). The key is never returned by
  `get_task`, `list_tasks`, or exports. Claims are collision coordination,
  not security: anyone with server access can still use `force:true`.

Print ready-made snippets from the `tsugi` CLI (workstation binary or inside
the container):

```sh
tsugi mcp --server http://<host>:4242
# or: docker compose exec tsugi-board /tsugi mcp --server http://<host>:4242
```

Equivalent client configuration snippets:

**Claude Code**

```sh
claude mcp add --transport http tsugi http://<host>:4242/mcp
```

**Codex** (`~/.codex/config.toml`)

```toml
[mcp_servers.tsugi]
url = "http://<host>:4242/mcp"
```

**Gemini CLI** (`~/.gemini/settings.json`)

```json
{
  "mcpServers": {
    "tsugi": {
      "httpUrl": "http://<host>:4242/mcp"
    }
  }
}
```

If `mcp_http` is disabled on the server (`TSUGI_MCP_HTTP=false`), `/mcp`
returns 404 while the REST API and web UI keep working.

## 2. Task reference and fields

- Public refs look like `api#12`: `<project-slug>#<per-project-number>`.
  Numbers are never reused. A numeric global `id` and the `ref` field appear
  in task payloads.
- A task moved to another project keeps its number unless the target project
  already uses it; then it receives the target's next unused number. Always
  use the returned `ref` after a move.
- `status` is one of `backlog`, `todo`, `doing`, `review`, `done`, `closed`.
  Column order is fixed in that enum order.
- `priority` is `P0` (highest) through `P3`; unset sorts as `P2` while the
  Priority setting is enabled.
- Optional payload fields (`description`, `due_date`, `tags`, `url`,
  `priority`, `escalated`, `taken_by`, `claimed`, `blocked`, `waiting_on`,
  `waits_on`, comments count, image count, `archived_at`, `doing_started_at`,
  `done_at`, `doing_to_done_seconds`) are omitted when unset, disabled, or
  hidden by board settings. `due_date` is date-only `YYYY-MM-DD`; empty
  clears it. `archived_at` is present only on archived tasks.
- `human: true` means human-owned: agents must leave that task alone;
  `next_task` skips it.
- `waits_on` lists every ref of tasks in the same project that block this
  task. `waiting_on` is the resolved list of currently unfinished blockers
  (done, archived, or closed-when-enabled blockers are excluded); it is
  omitted when nothing blocks the task.
- `taken_by` is set when a task enters `doing` (MCP client name, or `human`
  from the UI/REST) and cleared whenever it leaves `doing`. `claimed: true`
  means an active keyed claim exists; `blocked: true` means its holder marked
  it stuck. Claims end automatically when the task leaves `doing`, is
  archived, or is released.
- `escalated` marks a task handed to a human; it clears only when `status`
  changes (not on reorder or project-only move).

## 3. The eight MCP tools

All tools take a JSON object. Unknown fields are rejected.

### `list_projects`

Arguments: none (`{}`).

Returns `{ "projects": [{ "slug", "name", "archived", "open_count" }] }` in
sidebar order. Archived projects with no open tasks are excluded.
`open_count` counts tasks that are not `done`, `closed`, or archived.

### `list_tasks`

Arguments: `{ "project"?: string, "filter"?: string }`.

Returns `{ "tasks": [TaskOut ...] }`. Done and closed tasks are excluded
unless the filter explicitly asks for them (`status:done`, `status:closed`,
or `status:all`). Archived tasks are excluded unless the filter contains a
non-negated `is:archived`. Hidden columns and hidden properties are omitted,
and a filter referencing a hidden property matches nothing.

### `get_task`

Arguments: `{ "ref": string }` (`slug#number` or numeric id).

Returns `{ "task": TaskOut, "comments"?: [...], "waits_on": [refs],
"blocks": [refs], "stage_history": [{ "status", "entered_at" }] }`. `blocks`
lists tasks that wait on this one; `stage_history` records creation and each
status move in chronological order. `comments` is omitted when the comments
property is hidden. Direct fetch still works for a task in a hidden column or
archived.

### `next_task`

Arguments: `{ "project"?: string }`; omitted means across all projects.

Returns `{ "task": TaskOut, "claim": "<key>" }` or `{ "task": null }` when
nothing is eligible. Selection is atomic in one transaction, so two callers
can never claim the same task. Keep the returned claim key; mutating
`update_task` calls on the task need it until the claim ends.

Eligibility:

- `status` is exactly `todo` (never `backlog`, `doing`, `review`, `done`, or
  `closed`), and the task is not archived.
- `human` is false.
- Not waiting on any unfinished blocker (blocked unless every blocker is
  `done`, `archived`, or `closed` when that column is enabled; `review` does
  not unblock).
- Project is not archived, and the column/properties are enabled.

Order: priority ascending (unset counts as `P2`; when Priority is off the
priority axis is skipped), then due date (earliest first, undated last), then
position, then creation time, then global id.

Claiming sets `status: "doing"`, `taken_by` to your MCP client name, and
returns a new claim key.

### `claim_task`

Arguments: `{ "ref": string, "claim"?: string, "force"?: boolean }`.

Claims a specific eligible task and returns `{ "task": TaskOut, "claim":
"<key>" }`. Eligible tasks are unclaimed `todo`, non-human, not waiting on
unfinished blockers, not archived, in a non-archived project. It moves the
task to `doing`. Passing the matching claim key resumes your own blocked
claim (clears `blocked`). Without the key, a task held by another session —
even one with the same client name — is refused unless `force: true`, which
takes over the claim and mints a new key (the old key stops working).

### `release_task`

Arguments: `{ "ref": string, "claim"?: string, "force"?: boolean }`.

Hands a claimed task back to the queue: clears the claim, `blocked`, and
`taken_by`, and moves the task to `todo`. Requires the matching claim key
unless `force: true`; releasing an unclaimed task is an error. Returns
`{ "task": TaskOut }`.

### `add_task`

Arguments:

- `project` (required): existing project slug.
- `title` (required): non-empty title.
- `description` (optional): Markdown.
- `due_date` (optional): `YYYY-MM-DD` date-only.
- `tags` (optional): array of strings.
- `url` (optional): link string.
- `priority` (optional): `"P0"`..`"P3"`.
- `status` (optional): column name; defaults to `"todo"`.
- `waits_on` (optional): array of refs in the same project.
- `human` (optional): boolean.

Returns the created `TaskOut`. Disabled columns, hidden properties, invalid
values, archived projects, and cross-project `waits_on` refs are tool errors.

### `update_task`

Arguments: `{ "ref": string, ...patch, "claim"?: string, "force"?: boolean,
"comment"?: string }`.

Mutable fields: `title`, `description`, `due_date` (YYYY-MM-DD, empty string
clears), `status`, `tags`, `url`, `human`, `priority` (empty string clears),
`project` (target slug), `waits_on` (replacement array), `escalated`,
`archived` (`true` archives, `false` restores), `blocked` (`true`/`false` on
an actively claimed task). Optional `comment` is saved in the same
transaction.

Rules:

- At least one mutation or a comment is required; an empty call is an error.
- A comment-only update is allowed. Comments must be non-empty and at most
  16384 bytes (16 KiB).
- **Claim lock:** while a task has an active claim, any mutating update needs
  `claim` equal to that task's claim key, or `force: true`. A missing/wrong
  key is a tool error naming the holder; a comment-only update is still
  allowed without the key. `blocked` also requires an active claim.
- The whole call is **atomic**: an empty/oversize comment, hidden-property
  write, disabled column/priority, waits_on cycle or self-reference, claimed
  key mismatch, or any other validation failure saves nothing and appends no
  event.
- Leaving `doing` (done, review, closed, todo, backlog) ends the claim and
  clears `taken_by`, the claim key, and `blocked`.
- Deleting a task (REST/UI) is permissive: references to it are removed from
  other tasks' `waits_on`. Cycles and self-references are rejected on
  create/update.
- Archiving clears the task's holder/claim and emits `task.updated`. Archived
  tasks are hidden from the board, lists, search, and `next_task`; direct
  `get_task` still returns them. An archived blocker counts as resolved for
  `waits_on` (the edge stays stored and blocks again after restore).
- Cross-project moves drop `waits_on` edges that would cross projects; the
  call emits `task.moved` events under both projects.
- Setting `taken_by` happens automatically when entering/leaving `doing`.
  Moving a task to `doing` with `update_task` sets `taken_by` but does **not**
  create a keyed claim; use `next_task` or `claim_task` when you need a claim
  key and its lock.

## 4. Handoff workflow

Use a structured comment so the next agent or human can resume quickly:

```text
Completed: <what is done>
Remaining: <what is still open>
Verified: <tests/checks run and results>
Next step: <exact next action or command>
```

**Escalate to a human** (places the task in `review`, marks it escalated,
clears the claim, and leaves the task blocking dependents until moved; pass
the key you were given when claiming):

```json
{
  "ref": "api#12",
  "status": "review",
  "escalated": true,
  "claim": "<key from next_task or claim_task>",
  "comment": "Completed: reproduced the failure\nRemaining: decide on API shape\nVerified: failing test added\nNext step: human picks status todo or done"
}
```

**Hand back unfinished** (release the claim and return to todo via
`release_task`, then leave a separate comment-only `update_task` call):

```json
{ "ref": "api#12", "claim": "<key>", "force": false }
```

```json
{ "ref": "api#12", "comment": "Completed: explored fix\nRemaining: implement\nVerified: none\nNext step: resume from this note" }
```

Typical loop: `list_projects` → `next_task` (optionally with `project`) →
keep the returned `claim` key → `get_task` to read existing comments → do the
work → `update_task` with the claim key and handoff comment. Call
`update_task` with `status: "done"` only when the task is actually finished;
leaving `doing` ends the claim.

## 5. Filter syntax and examples

`list_tasks.filter` and `GET /api/board?q=` share one grammar. Whitespace is
AND; prefix a term with `-` to negate; double quotes make phrases or treat a
qualifier-looking string literally. Unknown qualifiers are plain text.

| Qualifier | Meaning |
|---|---|
| plain text | case-insensitive substring over title, description, tags, and comment bodies (visible ones only) |
| `tag:`, `status:`, `project:`, `title:`, `description:`, `url:`, `comment:` | field match (`status:` also accepts `all`) |
| `id:` | global id, per-project number (scope with `project:`), or public form `api#12` |
| `comments:`, `images:` | integer counts, with `=`, `<`, `<=`, `>`, `>=`, or `a..b` |
| `created:`, `updated:` | `YYYY-MM-DD` (that calendar day, server timezone) or date comparisons/ranges |
| `due:` | date-only due date: exact `YYYY-MM-DD`, comparisons with `<`, `<=`, `>`, `>=`, or `a..b`; undated tasks never match a due comparison |
| `priority:` | `P0`..`P3` equality with `<`, `<=`, `>`, `>=`, or `a..b`; unset counts as `P2` |
| `is:human`, `is:waiting`, `is:escalated` | boolean state |
| `is:archived` | opt archived tasks into `list_tasks` / board results; default results exclude them |
| `is:claimed`, `is:blocked` | active keyed claim / claim holder marked blocked |
| `has:` / `no:` | presence over `description`, `due`, `priority`, `tags`, `url`, `comments`, `images` |

Examples:

```text
tag:billing -status:done
tag:"needs review"
is:waiting
-is:human
priority:<=P1
comments:>2
images:1..3
id:api#12
"tag:bug"
has:url
no:tags
created:2026-11-05
updated:<2026-01-31
project:api status:todo
status:all
due:<=2027-06-30
is:archived status:all
is:claimed
-is:blocked
```

A filter naming a hidden property (for example `tags` hidden and the query
`tag:bug`, or `priority` hidden with `priority:P0`) matches nothing rather
than leaking or bypassing the setting.

## 6. Settings, visibility, and toggles

Board settings are server-side and shared by all clients. Read them at
`GET /api/settings`; change them at `PATCH /api/settings` (or the web UI).
Defaults: Backlog **off**, Closed **off**, Priority **on**, no hidden
properties, retention 1000 events.

- **Hidden properties:** `description`, `tags`, `url`, `comments`, `images`.
  Hiding is enforced in the shared service layer, so REST scripts and MCP
  tools see and write exactly the same thing: hidden fields are omitted from
  payloads, writes to them are rejected with an error naming the property,
  adding a comment while `comments` is hidden is rejected, and filters on
  them match nothing. Data is preserved and restored when unhidden.
- **Disabled columns:** turning Backlog or Closed off hides those tasks in
  place: they disappear from `list_tasks`, `next_task`, and board/list views,
  while a direct `get_task` / `GET /api/tasks/<ref>` still returns the task
  with its real status. Writing to a disabled column is rejected. Re-enabling
  restores positions and values exactly.
- **Priority off:** the `priority` field is omitted from payloads, ordering
  falls back to position, priority writes are rejected, and `priority:`
  filters match nothing. Stored priorities return when re-enabled.
- Every settings change emits a `settings.updated` event so all clients can
  refresh.

## 7. Events

Poll `GET /api/events?since=<cursor>&wait=25&project=<slug>` (the `project`
filter is optional; `wait` is seconds, default 25, max 60). The response is:

```json
{
  "events": [
    {
      "id": 42,
      "at": "2026-12-25T18:00:00Z",
      "kind": "task.moved",
      "task": "api#12",
      "project": "api",
      "from": "todo",
      "to": "doing",
      "author": "agent"
    }
  ],
  "last": "42.1a2b3c4d"
}
```

- Cursors are opaque strings. Omit `since` to start from the current head.
- Event kinds: `task.created`, `task.moved`, `task.updated`, `task.deleted`,
  `comment.added`, `project.created`, `project.updated`, `project.archived`,
  `project.restored`, `project.reordered`, `settings.updated`.
- One edit produces exactly one event (`task.moved` if the status changed,
  otherwise `task.updated`). Pure reorders emit none. A cross-project move
  emits two `task.moved` events, one per project, with `from_project` and
  `to_project`; a project-filtered follower on either side sees its event.
- **Cursor loss:** if your cursor is unknown, foreign, or older than retained
  history, the reply contains `"reset": true`, an empty `events` array, and
  a fresh `last`. Re-read the board (or `list_tasks`) to resynchronize, then
  keep polling from `last`. Never skip ahead without resyncing.
- Retention defaults to 1000 events; a board Settings value beats server
  config (`TSUGI_EVENTS_RETENTION`), which beats the default.

Example polling loop (pseudocode):

```text
cursor = ""
loop:
  resp = GET /api/events?since=<cursor>&wait=25
  if resp.reset:            refetch board / list_tasks
  else for e in resp.events: react to e (refetch affected project)
  cursor = resp.last
```

## 8. REST pointer and CLI

- **REST:** every UI and MCP capability is also available under `/api/*`.
  The authoritative reference is the OpenAPI 3 document served at
  `GET /api-docs` from `docs/openapi.yaml`; see `docs/api.md` for a short
  orientation. Notable REST-only mutations: create/rename/archive/restore/
  reorder projects, delete tasks, add comments (`POST
  /api/tasks/{ref}/comments`), upload images (`POST
  /api/tasks/{ref}/images`), and change settings. Claims have REST parity:
  `POST /api/tasks/{ref}/claim` and `POST /api/tasks/{ref}/release`; PATCH
  accepts `claim` and `force` for claimed tasks.
- **CLI (`tsugi`):** a thin HTTP client for workstations. Server URL comes
  from `--server`, else `TSUGI_SERVER_URL`, else `http://localhost:4242`.
  `tsugi` with no arguments (or `tsugi serve`) starts the server;
  `tsugi --version` prints the build version.

```sh
tsugi --server http://<host>:4242 add "Fix login" -p api -d "details" \
  --tags bug,auth --priority P1 --status todo --waits-on api#4 --human
tsugi --server http://<host>:4242 export -p api -f md -o board.md
tsugi --server http://<host>:4242 export -f json -o board.json
tsugi --server http://<host>:4242 mcp
```

`export` writes one file containing every task (all statuses, including
archived tasks), ordered by project, column order, and position, with comments
(bodies and authors); JSON carries the new optional task fields, Markdown adds
`Due`, `Archived`, and `Blocked` lines when set, and images are listed by
stored filename rather than embedded. There are no
`connect`, `share`, `join`, `sync`, `service`, or `update` subcommands — the
central server topology replaces them.
