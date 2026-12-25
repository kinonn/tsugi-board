# TsugiBoard Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build TsugiBoard — a , server-first kanban for humans (web UI) and agents (MCP + REST) — as one Go binary in a Docker container on Raspberry Pi, with full documented parity to the behaviour baseline (2026-12-25 baseline) minus share/join/sync/self-update/editor/PWA/push.

**Architecture:** One Go module, one binary (`tsugi`). Embedded frontend (`go:embed`), REST at `/api/*`, MCP Streamable HTTP at `/mcp`, SQLite (WAL) + `images/` on one data volume. Shared service layer used identically by HTTP and MCP. Vanilla-JS frontend, no build step.

**Tech Stack:** Go (pinned in `go.mod`), `modernc.org/sqlite` (pure Go, cgo-free), `modelcontextprotocol/go-sdk` (Streamable HTTP), stdlib `net/http` routing, embedded SQL migrations. Docker multi-stage (golang build → distroless/static), Compose, GitHub Actions CI.

**Spec:** `docs/superpowers/specs/2026-12-25-tsugi-board-design.md` (incl. normative §12 — §12 governs on conflict)

## Global Constraints

- Originality: no  () source, assets, or copied text. Behaviour/spec only from `docs/superpowers/specs/2026-12-25-tsugi-board-design.md`. Record sources in ``. Do not clone or read `external project` source.
- Licence MIT. Repo `~/projects/tsugi-board`. Display name **TsugiBoard**; binary/CLI `tsugi`; env `TSUGI_SERVER_URL`; `cmd/tsugi`.
- No login. LAN/Tailscale trust only. Docs + UI footer state: anyone reaching the port can read/write everything.
- Default port 4242, bind `0.0.0.0` in container. `/healthz` for healthchecks (200 `ok`).
- Comment body limit 16 KiB (16384 bytes); oversize or empty comment on `update_task` rejects the **entire** call (atomic, nothing saved).
- Image upload default cap 10 MiB, configurable.
- Events retention default 1000; precedence board Settings > server config > 1000.
- Columns enum order: `backlog, todo, doing, review, done, closed`. Backlog/Closed off by default? No — defaults: Backlog **off**, Closed **off**, Priority **on** (builder: pin these defaults in settings test; changing them is a spec amendment, not a builder choice).
- Project slug immutable (§12.1); task number kept on cross-project move unless collision → next counter value; numbers never reused.
- MCP tools exhaustive: `list_projects`, `list_tasks`, `get_task`, `next_task`, `add_task`, `update_task`. No other MCP tools.
- Docker Compose delivery; container must run non-root, volume at `/data`, `HEALTHCHECK` on `/healthz`.
- Host notes: host may lack `go`/`docker` on PATH. Use `golang` container or install pinned Go under `~/tools/go` for local test runs; CI is the authoritative build. Never claim a build passed without running it.

## Review Focus

1. **Concurrent `next_task` claims** — two agents race; a reasonable person expects exactly one winner per task. Pinned by Task 3 concurrency test.
2. **Cross-project move + waits_on** — move must renumber only on collision, drop crossing edges, emit both events; a follower of the old project must learn the task left. Pinned by Tasks 3–4 tests.
3. **Hidden-property bypass** — REST script or MCP filter tries to read/write/filter a hidden property (e.g. `tags` hidden, then `tag:bug`). Expected: omitted/rejected/no-match, never leaked. Pinned by Tasks 3–5 tests.
4. **Toggle off with existing data** — Backlog off while tasks sit there, then on again. Expected: tasks hidden in place, restored exactly, direct `GET /api/tasks/<id>` still works while hidden. Pinned by Task 3 tests.
5. **Event cursor loss** — follower presents an unknown/trimmed cursor. Expected: reply contains `"reset": true` and a fresh `last`; client re-reads board then continues, no events silently skipped. Pinned by Task 4 tests.

## File Structure

```
go.mod / go.sum
cmd/tsugi/main.go            # serve (default, no args) + client subcommands dispatch
internal/config/config.go    # flags/env/file config, TSUGI_ env wins
internal/store/store.go      # DB open, migrations, tx helpers
internal/store/types.go      # Project, Task, Comment, Event, Settings, Status consts
internal/store/projects.go   # slug gen, CRUD, archive/restore/reorder, counters
internal/store/tasks.go      # task CRUD, numbering, waits_on edges, positions
internal/store/comments.go   # comments, images metadata
internal/store/events.go     # append-in-tx, retention trim, cursor encode/decode
internal/store/settings.go   # persisted board settings (single row JSON)
internal/filter/filter.go    # Parse(query) -> Expr; Match(task, ctx) bool
internal/filter/filter_test.go
internal/service/service.go  # domain ops shared REST+MCP: NextTask, UpdateTask, AddTask, List, Get, visibility projection
internal/service/service_test.go
internal/httpapi/httpapi.go  # mux, /api/* handlers, long-poll events, images, /healthz, /api-docs
internal/httpapi/httpapi_test.go
internal/mcpserver/mcpserver.go # Streamable HTTP, 6 tools over service
internal/mcpserver/mcpserver_test.go
internal/cli/cli.go          # thin HTTP client: add, export, mcp-info, --version
internal/cli/cli_test.go
web/index.html               # board + list + task panel + settings shell
web/app.js                   # vanilla JS: drag/drop, multi-select, keyboard, filter/search, settings
web/style.css
web/embed.go                 # //go:embed directives
docs/agent-guide.md          # agent how-to (no source reading needed)
docs/api.md                  # REST reference; OpenAPI served at /api-docs from docs/openapi.yaml
docs/openapi.yaml
docs/FEATURES.md             # feature ledger seeded from 2026-12-25 baseline
                 # sources used, prohibition, divergence list
README.md                    # human quickstart: docker compose up, connect agents
Dockerfile                   # multi-stage golang -> distroless/static, non-root
compose.yaml                 # one service, /data volume, port publish
.dockerignore
.github/workflows/ci.yml     # go vet/test, container build arm64+amd64, binary artifacts
```

All store/service tests use a temp-file SQLite DB (real code path, no mocks of the DB).

---

### Task 1: Scaffold, config, store schema + projects/tasks/comments/events persistence

**Files:**
- Create: `go.mod`, `cmd/tsugi/main.go`, `internal/config/config.go`, `internal/store/*.go`, `web/embed.go`, `web/index.html` (placeholder shell serving 200), `.gitignore`
- Test: `internal/store/store_test.go`, `internal/config/config_test.go`

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `store.TaskStatus` type; consts `StatusBacklog="backlog"`, `StatusTodo`, `StatusDoing`, `StatusReview`, `StatusDone`, `StatusClosed`; `AllStatuses []TaskStatus` in enum order; `ColumnOrder []TaskStatus`.
  - `type Project struct { ID int64; Slug, Name string; Archived bool; Position int; CreatedAt, UpdatedAt time.Time }`
  - `type Task struct { ID, ProjectID int64; Number int; Title, Description, URL, TakenBy string; Status TaskStatus; Tags []string; Human, Escalated bool; Priority *string; Position int; WaitsOn []int64; CreatedAt, UpdatedAt time.Time }` with method `Ref() string` → `"<slug>#<number>"` (needs slug: store `ProjectSlug string` denormalised on read views below).
  - `type TaskView struct { Task; ProjectSlug string; CommentCount, ImageCount int }`
  - `type Comment struct { ID, TaskID int64; Body, Author string; CreatedAt time.Time }`
  - `type EventKind string` consts: `task.created`, `task.moved`, `task.updated`, `task.deleted`, `comment.added`, `project.created`, `project.updated`, `project.archived`, `project.restored`, `project.reordered`, `settings.updated`.
  - `type Event struct { Seq int64; Cursor, Kind, TaskRef, ProjectSlug, From, To, Author, FromProject, ToProject string; TaskID, ProjectID int64; At time.Time }`
  - `type Settings struct { BacklogEnabled, ClosedEnabled, PriorityEnabled bool; HiddenProperties []string; Theme, Language string; EventsRetention int }` + `DefaultSettings()`.
  - `store.Open(path string) (*Store, error)` — applies embedded ordered migrations, WAL mode, busy timeout.
  - `store.Slugify(name string) string` (§12.1 rules) and `(*Store).CreateProject(ctx, name) (Project, error)` allocating unique slug.
  - Project ops: `ListProjects(ctx, includeArchivedWithNoOpen bool)`, `RenameProject`, `ArchiveProject`, `RestoreProject`, `ReorderProjects(ctx, []int64)`.
  - Task ops (raw persistence, business rules live in service): `CreateTask`, `GetTaskByID`, `GetTaskByRef(slug, number)`, `UpdateTaskRow`, `DeleteTask` (removes waits_on refs to it — §12.3 permissive delete), `ListTasksByProject`, `NextProjectNumber` counter never reuses.
  - `AppendEventTx(tx, Event)` internal; `ListEventsSince(ctx, afterSeq int64, projectSlug string, limit int)`.
  - `config.Load() (Config, error)` with `Port int (4242)`, `Listen string`, `DataDir string`, `MCPHTTP bool (true)`, `EventsRetention int`, `Hosts []string` (inert, §12.9). Env wins: `TSUGI_PORT`, `TSUGI_LISTEN`, `TSUGI_DATA_DIR`, `TSUGI_MCP_HTTP`, `TSUGI_EVENTS_RETENTION`; flags `--port/--listen/--data-dir` override env.
  - `main`: no args or `serve` starts server (Task 4 wires handlers; Task 1 serves `/healthz` + embedded web shell so the binary runs end-to-end).

- [ ] **Step 1: Write failing tests** — `TestSlugifyAndUniqueSlugs` (cases: `"My API!"→my-api`, duplicate name → `my-api-2`, `""→project`, Unicode/spaces/case), `TestNumberingNeverReused` (create 2, delete #2, create → #3), `TestMigrationsIdempotent` (open same file twice), `TestDefaultSettings` (backlog off, closed off, priority on, retention 1000), `TestConfigEnvWins`.
- [ ] **Step 2: Run to verify fail** — `go test ./internal/store/ ./internal/config/` → FAIL (undefined symbols).
- [ ] **Step 3: Implement** store migrations (projects, tasks, task_tags or JSON column — builder pick, one place, tested), comments, images metadata table, waits_on join table, events table, settings singleton, project counters table. `modernc.org/sqlite` driver; no cgo.
- [ ] **Step 4: Run to verify pass** — `go test ./... && go vet ./...` PASS.
- [ ] **Step 5: Commit** — `git add go.mod go.sum cmd internal web .gitignore && git commit -m "feat(store): scaffold, config, sqlite schema, projects/tasks persistence"`

### Task 2: Filter grammar parser + matcher

**Files:**
- Create: `internal/filter/filter.go`
- Test: `internal/filter/filter_test.go` (table-driven, -documented examples verbatim from spec §5.6/§12.6)

**Interfaces:**
- Consumes: `store.TaskView`, `store.Comment` bodies.
- Produces:
  - `Parse(q string) (Expr, error)` — whitespace AND, `-` negation, double-quotes for phrases/literal qualifier text.
  - `type Expr struct { Terms []Term }`; `type Term struct { Negated bool; Qualifier, Value string }` (qualifier `""` = plain text).
  - `Match(e Expr, t TaskView, comments []Comment, imageCount int, settings Settings) bool`.
  - Qualifiers: `tag:`, `status:`, `project:`, `title:`, `description:`, `url:`, `comment:`, `id:`, `comments:`, `images:`, `created:`, `updated:`, `priority:`, `is:human|waiting|escalated`, `has:`/`no:` over `description|priority|tags|url|comments|images`.
  - Semantics exactly §12.6: plain text = case-insensitive substring over title/description/tags/comment bodies; counts compared numerically; ranges `< <= > >= a..b`; `id:` accepts global id, per-project number (with `project:` scoping), `api#12` form; unset priority = P2 when priority enabled, matches nothing when disabled; hidden property in filter → term matches nothing (§12.5, enforced in Match via settings).

- [ ] **Step 1: Write failing tests** — at minimum these cases pass/fail on fixture tasks: `tag:billing -status:done`, `tag:"needs review"`, `is:waiting`, `-is:human`, `priority:<=P1`, `comments:>2`, `images:1..3`, `id:api#12`, `"tag:bug"` literal, `has:url`, `no:tags`, `created:2026-11-05`, `updated:<2026-01-31`, hidden-`tags` + `tag:bug` → no match, unknown qualifier treated as plain text.
- [ ] **Step 2: Run to verify fail** — `go test ./internal/filter/` FAIL.
- [ ] **Step 3: Implement** tokenizer (quote-aware), term parser (range split on `..`, operator prefixes), matcher per §12.6.waiting computed by caller passing unresolved-blocker set OR store-derived flag on TaskView (`WaitingOn []string` refs) — pick one, document in code, test `is:waiting` both ways.
- [ ] **Step 4: Run to verify pass** — `go test ./internal/filter/` PASS.
- [ ] **Step 5: Commit** — `feat(filter): documented qualifier grammar with ranges and negation`

### Task 3: Service layer — visibility, toggles, next_task, atomic update, waits_on lifecycle

**Files:**
- Create: `internal/service/service.go`
- Test: `internal/service/service_test.go`

**Interfaces:**
- Consumes: Tasks 1–2.
- Produces: `service.Service` over `*store.Store` with:
  - `type TaskOut struct` — API/MCP-facing task JSON shape per §5.4 stable contract: `id, project, number, ref, title, description?, status, tags?, url?, human, comments?, images?, priority?, escalated?, taken_by?, waiting_on?, waits_on?, created_at, updated_at`. `?` = omitted when hidden/disabled/unset per §12.5/§12.2. Field omission via `omitempty` + explicit projection func `Project(t TaskView, c []Comment, s Settings) TaskOut`.
  - `CreateTask(ctx, in CreateInput, caller string) (TaskOut, error)`
  - `GetTask(ctx, ref TaskRef) (TaskOut, []CommentOut, error)` — works even when its column is hidden (§12.2); comments omitted if hidden.
  - `ListTasks(ctx, filter string, project string) ([]TaskOut, error)` — hidden columns excluded, done/closed excluded unless filter asks (§12.6 status).
  - `Board(ctx, project, q string) (map[TaskStatus][]TaskOut, error)` — board order = `position` asc; newest 50 done/closed unless `done=all`; hidden columns absent.
  - `NextTask(ctx, project string, caller string) (*TaskOut, error)` — §12.4 contract; single tx claim: `SELECT … ORDER BY priority(null→P2), position, created_at, id LIMIT 1` + conditional update `WHERE status='todo'`; rows-affected 0 → retry/next or `ErrNoTask`. Sentinel `ErrNoTask`.
  - `UpdateTask(ctx, ref, patch Patch, comment *string, caller string) (TaskOut, error)` — atomic tx: validate (comment ≤16384B & non-empty if present; hidden-property writes → `ErrHiddenProperty(name)`; disabled column/priority writes → error; waits_on cycle/self → `ErrCycle`; empty patch+no comment → error) then apply + append comment + append exactly one event (`task.moved` if status changed else `task.updated`; cross-project → two `task.moved` with from/to project, §12.7; pure reorder = caller uses `Reorder` which emits none). `escalated` clears only on status change (§12.3); `taken_by` set on entering doing (`caller`, or `"human"` via REST/UI path flag), cleared on leaving doing.
  - `MoveTaskProject` logic inside UpdateTask: keep number unless collision → allocate target next counter; drop crossing waits_on edges (§12.3).
  - `DeleteTask(ctx, ref)` — permissive (§12.3), emits `task.deleted`.
  - `AddComment(ctx, ref, body, author)` — for REST/UI (MCP has no standalone tool).
  - `SetSettings(ctx, patch)` — toggles hide in place (§12.2: no status/priority mutation), emits `settings.updated`; retention change trims events (§12.7).
  - Project ops passthrough with events (`project.*` kinds).
  - Errors: `ErrHiddenProperty`, `ErrCycle`, `ErrNoTask`, `ErrValidation` (message names the property/reason) — HTTP/MCP layers map 1:1, no string matching downstream.

- [ ] **Step 1: Write failing tests** — (a) `TestNextTaskSkipsHumanWaitingBacklogClosed` + priority order (P0 before unset=P2) + position tiebreak; (b) `TestNextTaskConcurrentClaim` — 2 goroutines, distinct tasks handed out, never same task twice; (c) `TestUpdateAtomicRefusal` — oversize (16385B)/empty comment with valid status change → task unchanged, no event; (d) `TestEscalatedClearsOnlyOnStatusChange`; (e) `TestWaitsOnCycleRejected`, self-ref rejected, delete-blocker unblocks dependent; (f) `TestCrossProjectMoveCollisionRenumberAndEdgeDrop` + two events; (g) `TestToggleHidesInPlace` — backlog off: board/list exclude, `GetTask` still returns, re-enable restores positions/priorities exactly; (h) `TestHiddenPropertyOmittedAndWriteRejected` for each toggleable property incl. comment add while hidden; (i) `TestTakenByLifecycle`.
- [ ] **Step 2: Run to verify fail** — `go test ./internal/service/` FAIL.
- [ ] **Step 3: Implement** service per §12.2–§12.5, §12.7. Blocking rule: blocked iff any waits_on target status not in {done} ∪ {closed if enabled}; review blocks.
- [ ] **Step 4: Run to verify pass** — `go test ./internal/service/ -race` PASS (race detector required for claim test).
- [ ] **Step 5: Commit** — `feat(service): next_task claim, atomic handoff, visibility and toggle rules`

### Task 4: REST API + events long-poll + images + OpenAPI surface

**Files:**
- Create: `internal/httpapi/httpapi.go`, `docs/openapi.yaml`
- Test: `internal/httpapi/httpapi_test.go` (httptest against real store+service)

**Interfaces:**
- Consumes: Tasks 1–3. Produces HTTP mux for `cmd/tsugi`.
- Endpoints (status codes: 200/201 success, 400 validation/hidden/cycle, 404 unknown ref, 409 conflict):
  - `GET /healthz` → 200 `ok`
  - `GET /api/board?project=&done=all&q=` → `{tasks:[TaskOut…]}` board order, newest-50 rule for done/closed
  - `GET /api/tasks/{idOrRef}`, `POST /api/tasks`, `PATCH /api/tasks/{idOrRef}`, `DELETE /api/tasks/{idOrRef}`
  - `POST /api/tasks/{idOrRef}/comments` `{body}` author `human`
  - `POST /api/tasks/{idOrRef}/images` (multipart, cap 10 MiB default) → stored under `<data>/images/<taskID>/`, returns `{id, filename, url}`; `GET /api/images/{taskID}/{filename}` serves with content-type sniffing, path-traversal impossible (basename only)
  - `GET /api/projects`, `POST /api/projects`, `PATCH /api/projects/{slug}` (rename name only — slug immutable), `POST /api/projects/{slug}/archive|restore`, `PUT /api/projects/reorder` `{slugs:[…]}`
  - `GET /api/settings`, `PATCH /api/settings`
  - `GET /api/events?since=&wait=25&project=` → `{events:[…], last:"<cursor>", reset?:bool}`; long-poll via in-process notify broadcast from store appends; unknown cursor (trimmed/foreign) → `reset:true` + current head cursor (Review Focus 5); cursor format opaque (`"<seq>.<headhash-prefix>"` style — builder pick, documented in OpenAPI)
  - `GET /api-docs` serves `docs/openapi.yaml`; `GET /` + static from embedded `web/`
  - Task JSON = `service.TaskOut` exactly (stable contract §5.4).
- `mcp_http=false` must 404 `/mcp` (mux conditional — handler registered by main only when enabled; test both modes).

- [ ] **Step 1: Write failing tests** — board shape/order + 50-cap vs `done=all`; events: create→poll receives `task.created` <1s, `wait` timeout returns empty with new `last`, unknown cursor → `reset:true`, project filter, cross-project move yields events under both projects; image upload round-trip + oversize 413; hidden property via REST rejected (400 naming property); settings PATCH emits event visible to poller.
- [ ] **Step 2: Run to verify fail** — `go test ./internal/httpapi/` FAIL.
- [ ] **Step 3: Implement** handlers as thin adapters over service (no business logic duplicated); strict JSON (unknown fields → 400); body caps via `http.MaxBytesReader`.
- [ ] **Step 4: Run to verify pass** — `go test ./internal/httpapi/` PASS.
- [ ] **Step 5: Commit** — `feat(api): REST board/tasks/projects/events/images + OpenAPI`

### Task 5: MCP Streamable HTTP server (6 tools)

**Files:**
- Create: `internal/mcpserver/mcpserver.go`
- Test: `internal/mcpserver/mcpserver_test.go`

**Interfaces:**
- Consumes: service, Task 4 conventions.
- Produces: `New(svc) http.Handler` mounted at `/mcp` by main (only when `mcp_http=true`). Tools exactly (§12.8) with descriptions encoding handoff guidance (Completed/Remaining/Verified/Next step; escalate = review+escalated; take = next_task sets taken_by):
  - `list_projects{}` → `{projects:[{slug,name,archived,open_count}]}` — archived-with-no-open excluded (§5.3/§12.8)
  - `list_tasks{project?, filter?}` → `{tasks:[TaskOut…]}` (done/closed excluded unless filter asks)
  - `get_task{ref}` → `{task, comments, waits_on, blocks}` (blocks = reverse refs, task refs as `slug#n`)
  - `next_task{project?}` → `{task}` or `{task:null}` on none; sets `taken_by` = MCP client name from protocol `clientInfo.name` (fallback `"agent"`)
  - `add_task{project, title, description?, tags?, url?, priority?, status?, waits_on?, human?}` → created TaskOut; disabled column/hidden property → tool error
  - `update_task{ref, …patch fields…, comment?, escalated?}` → atomic (§5.5/Task 3); at-least-one-mutation rule; errors surface service sentinel messages verbatim
- Caller attribution: thread client name through service `caller` param (Task 3 designed for it).

- [ ] **Step 1: Write failing tests** — in-process MCP client (SDK client over httptest server) or JSON-RPC calls: `tools/list` returns exactly the 6 names; round-trip `add_task → next_task (taken_by set, status doing) → update_task{status:review, escalated:true, comment} → get_task` shows comment author + escalated; oversize-comment update errors and task unchanged; hidden `tags` → `add_task` with tags errors.
- [ ] **Step 2: Run to verify fail** — `go test ./internal/mcpserver/` FAIL.
- [ ] **Step 3: Implement** with official Go SDK; structured errors; no standalone comment/project/delete/image tools.
- [ ] **Step 4: Run to verify pass** — `go test ./internal/mcpserver/` PASS.
- [ ] **Step 5: Commit** — `feat(mcp): six tools over shared service at /mcp`

### Task 6: Web frontend (board, list view, task panel, settings)

**Files:**
- Create: `web/index.html`, `web/app.js`, `web/style.css` (replace Task 1 placeholders)
- Test: `web/frontend_test.go` (Go test: embedded assets serve 200, API payloads consumed by JS fixtures — keep logic assertions in JS-free smoke: served HTML contains board mount points) + manual checklist in PR description.

**Interfaces:**
- Consumes: REST (Task 4) only; live updates via `GET /api/events` long-poll (§5.4): on event → refetch affected project board; on `reset:true` → full refetch.
- UI per §5.3: columns (enabled only) with drag/drop (HTML5 DnD or pointer events — builder pick, must support within-column reorder → `PATCH` positions, cross-column move, multi-select group drag), `+` per column, task panel (all fields §5.1, waits-on picker searching project tasks, image paste/drop, move-to-project, resizable/expandable panel), sidebar projects (drag reorder, ⋯ Archive/Restore, archived group), list view (sort/group by status/priority), human-only toggle, filter box + global search (⌘K / `/`), keyboard (`n`, `f`, `Tab`, `⌘↵`, `Esc` semantics), settings page (Backlog/Closed/Priority toggles, hidden-property toggles, theme, language EN/ZH, retention, what's-new), escalated/waiting/taken_by badges, footer trust notice (§6).
- i18n: EN default, ZH strings for chrome labels (task content never translated).

- [ ] **Step 1: Write failing test** — `TestWebAssetsServed` asserts `/`, `/app.js`, `/style.css` 200 and board container markers present.
- [ ] **Step 2: Run to verify fail** — `go test -run TestWebAssetsServed ./...` FAIL (placeholder lacks markers) — or document placeholder-pass and skip to impl with checklist. Builder: choose, note in commit.
- [ ] **Step 3: Implement** vanilla JS modules in one `app.js` (no bundler); all mutations via REST; optimistic updates only where rollback is trivial, else refetch board.
- [ ] **Step 4: Verify** — Go test PASS; run server, manual checklist: create/drag/multi-drag/list/settings-toggle/image-paste/filter-every-qualifier/archive-restore/keyboard pass recorded in PR body.
- [ ] **Step 5: Commit** — `feat(web): board, list view, task panel, settings, live events`

### Task 7: CLI thin client (`tsugi add/export/mcp`, serve dispatch)

**Files:**
- Create: `internal/cli/cli.go`; modify `cmd/tsugi/main.go`
- Test: `internal/cli/cli_test.go` (httptest server standing in for TsugiBoard)

**Interfaces:**
- Consumes: REST contract (Task 4). Produces:
  - Binary dispatch: no args / `serve` → server (flags per Task 1); `tsugi add|export|mcp` → client mode; `--version` prints `tsugi <semver>` (version from build ldflags `-X main.version`, default `dev`).
  - Client resolves base URL: `--server` flag > `TSUGI_SERVER_URL` > `http://localhost:4242`.
  - `add "<title>" [-p project] [-d desc] [--tags a,b] [--priority P1] [--status todo] [--waits-on api#12] [--human]` → POST `/api/tasks`; prints created ref (`api#12`).
  - `export [-f md|json] [-p project] [-o file]` → one file per §12.10: projects in sidebar order, columns enum order, position order; comments with bodies+authors; images by stored filename; JSON = board payload shape with comments.
  - `mcp` → prints connection instructions: URL `http://<host>:4242/mcp` + config snippets for Claude Code / Codex / Gemini CLI (streamable HTTP form). No stdio mode.
  - No `connect/share/join/sync/service/update` subcommands (unknown subcommand → usage + exit 2).

- [ ] **Step 1: Write failing tests** — fake server captures request: `add` sends expected JSON + prints ref; `export` md/json golden fixtures (2 projects, comments, positioned order); `mcp` output contains `/mcp` URL; env-vs-flag precedence.
- [ ] **Step 2: Run to verify fail** — `go test ./internal/cli/` FAIL.
- [ ] **Step 3: Implement** stdlib HTTP client, no new deps beyond Task 1 set.
- [ ] **Step 4: Run to verify pass** — `go test ./...` PASS.
- [ ] **Step 5: Commit** — `feat(cli): tsugi add/export/mcp thin client over REST`

### Task 8: Container, Compose, CI, docs, ledger,  notice

**Files:**
- Create: `Dockerfile`, `compose.yaml`, `.dockerignore`, `.github/workflows/ci.yml`, `README.md`, `docs/agent-guide.md`, `docs/api.md`, `docs/FEATURES.md`, `` (seeded in Task 1 commit-stub, completed here)
- Test: CI itself + `TestDocsExist` smoke optional (builder decide, cheap).

**Interfaces:**
- Produces:
  - `Dockerfile`: stage1 `golang:<pinned>-alpine` → `CGO_ENABLED=0 go build -o /tsugi ./cmd/tsugi`; stage2 `gcr.io/distroless/static-debian12:nonroot` (or scratch+ca-certs if distroless unavailable — note choice), `USER nonroot`, `EXPOSE 4242`, `VOLUME /data`, `ENTRYPOINT ["/tsugi","serve"]`, `HEALTHCHECK` = `tsugi` has no curl in distroless → healthcheck via `wget` absent… builder: use scratch-friendly check (`/tsugi --healthcheck` subcommand doing GET `/healthz`) OR busybox runtime. Pin one, test it.
  - `compose.yaml`: service `tsugi-board`, `build: .`, ports `${TSUGI_PORT:-4242}:4242`, volume `tsugi-data:/data`, `restart: unless-stopped`, env pass-through; header comment: bind LAN/Tailscale only, no auth warning.
  - CI: on push/PR `go vet ./...` + `go test ./...`; on tag `v*`: buildx linux/arm64+amd64 image (push only if registry secrets present — otherwise artifacts), plus binary artifacts `tsugi-linux-arm64/amd64`, `tsugi-darwin-arm64/amd64` (§12.10).
  - `docs/agent-guide.md`: connect MCP, tool-by-tool usage, handoff comment shape, filter examples, events consumption, visibility/toggle behaviour. `docs/api.md` mirrors `docs/openapi.yaml` (generated link, not hand-duplicated divergence).
  - `docs/FEATURES.md`: ledger seeded from 2026-12-25 baseline — every §5 behaviour row: Implemented / Deferred (PWA, push, editor, path-prefix/hosts inert) / Diverged (local resolution, share/join/sync exclusions) with spec-section refs.
  - ``: statement + sources used ( README/docs only, fetched 2026-12-25), prohibition on copying  code, divergence summary.
  - `README.md`: quickstart (`docker compose up -d`, board URL, `tsugi mcp` snippets), agent docs links, backup = volume copy.

- [ ] **Step 1: Write failing check** — local: `docker compose config` fails without files (record), Go doc-test if chosen fails.
- [ ] **Step 2: Implement** all files above.
- [ ] **Step 3: Verify** — `go test ./... && go vet ./...` PASS; `docker compose build && docker compose up -d && curl localhost:4242/healthz` (or `podman` fallback; if neither available on host, CI run is the evidence — state which in PR). Container data-survives-recreate check: create task, `docker compose down/up`, task still listed.
- [ ] **Step 4: Commit** — `feat(deploy): Dockerfile, compose, CI, agent docs,  ledger,  notice`

### Task 9: End-to-end acceptance pass (spec §11)

**Files:**
- Create: `internal/e2e/e2e_test.go` (build-tagged or plain integration test spinning httptest server + MCP client)
- Modify: `docs/FEATURES.md` (mark verified rows)

**Interfaces:**
- Consumes: everything. Proves §11 criteria 1–5 mechanically (6 is docs review in Task 8).

- [ ] **Step 1: Write failing test** — scripted flows: (1) human: create project/task w/ tags+priority+human+waits-on, move incl. backlog/closed columns, comment, image, filter each qualifier group, archive/restore project; (2) agent: MCP list → next (skips human/waiting/closed) → atomic handoff to review+escalated, refused oversize saves nothing; (3) events: drag-equivalent PATCH → poller sees `task.moved` ≤1s, cursor-reset path; (4) toggle hide/restore data integrity; (5) CLI add+export round-trip against same server.
- [ ] **Step 2: Run to verify fail** — `go test ./internal/e2e/` FAIL before fixes.
- [ ] **Step 3: Fix** defects found (small, in owning packages; keep commits per fix).
- [ ] **Step 4: Run full suite** — `go test ./... -race && go vet ./...` PASS; record outputs in PR.
- [ ] **Step 5: Commit** — `test(e2e): spec §11 acceptance flows` (+ ledger update).

## Post-plan setup (not code tasks)

- Weekly  cron (Hermes): diff  README/releases vs `docs/FEATURES.md`, open ledger-update **draft PR** on this repo, report to home channel. Never auto-merge, never read  source. Create after Task 8 (repo must exist on GitHub first decision: remote name/owner is user's call — plan assumes `tsugi-board` repo created under user's GitHub account before Task 8 CI/deploy steps that need it).
- First Pi deploy: install Docker on Pi, `docker compose up -d`, verify healthz + board from LAN/Tailscale, point agents' MCP configs at `/mcp`.

## Self-Review

- Spec coverage: §5.1→T1/3, §5.2→T1/3/6, §5.3→T6, §5.4→T4, §5.5→T5, §5.6/§12.6→T2, §5.7/§12.10→T7, §5.8/§12.9→T1/4/8, §6→T4/6/8, §7→structure, §8→T8, §9→post-plan cron + T8 ledger, §11→T9, §12.1→T1, §12.2→T3, §12.3→T3, §12.4→T3, §12.5→T2/3/4/5, §12.7→T3/4, §12.8→T5. No gaps found.
- Type consistency: `TaskOut`, `TaskView`, sentinel errors, `caller` threading defined in T3 and consumed identically in T4/T5/T7.
- Review Focus items each pinned: claim race T3b, cross-project T3f+T4, hidden bypass T3h+T4/T5, toggle T3g, cursor reset T4.
