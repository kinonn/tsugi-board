# TsugiBoard

TsugiBoard is a server-first kanban board for one always-on machine (such as a
Raspberry Pi): a human uses the browser while coding agents use the same tasks
over MCP or REST. It ships as one Go binary inside a small non-root container,
with SQLite and uploaded images kept in a single Docker volume.

> **No authentication — read this first.** Anyone who can reach the server port
> can read and write every project, task, comment, image, and the MCP endpoint.
> Run it only on a trusted LAN or Tailscale tailnet, and bind the published port
> to that interface rather than the public internet.

## Features

- **Views:** cross-project Home dashboard, per-project Overview, Kanban Board,
  and sortable/grouped List, with a shared filter box and global search.
- **Tasks:** due dates, priorities, tags, URLs, human-only flag, `waits_on`
  dependencies, comments, image attachments, archive/restore, and stage timing
  (Doing to Done duration).
- **Agents:** eight MCP tools with atomic `next_task` queuing, keyed claims
  (lock, blocked state, release), handoff/escalation guidance, and long-poll
  events.
- **Shared rules:** REST, MCP, and the web UI use the same service layer;
  column toggles, priority, and hidden properties are server-side settings
  shared by all clients.
- **Filters:** plain text plus qualifiers for tags, status, project, dates
  (`created:`, `updated:`, `due:`), priority, counts, `waits_on` state, and
  `is:human`, `is:waiting`, `is:escalated`, `is:archived`, `is:claimed`,
  `is:blocked`.

## Quick start

Requires Docker with the Compose plugin. On the Pi or any Linux host:

```sh
docker compose up -d --build
docker compose logs -f
```

Open the board at `http://localhost:4242/` (or `http://<host>:4242/`). The
defaults are Backlog off, Closed off, Priority on. To publish a different host
port, set `TSUGI_PORT` in the shell (for example `TSUGI_PORT=8080 docker compose
up -d`); the container always listens on 4242 internally.

Recommended hardening for the `ports:` line in `compose.yaml`: replace the
default host binding with your LAN or Tailscale address, for example
`"192.168.1.50:4242:4242"` or `"100.x.y.z:4242:4242"`.

- **Web UI:** `http://<host>:4242/` (a cross-project Home dashboard for humans, plus per-project Overview, Board, and List views)
- **MCP endpoint (Streamable HTTP):** `http://<host>:4242/mcp`
- **REST API + OpenAPI:** `http://<host>:4242/api/*`, spec at
  `http://<host>:4242/api-docs`
- **Health:** `http://<host>:4242/healthz` returns `ok`; the container
  `HEALTHCHECK` runs the hidden `tsugi healthcheck` subcommand because the
  runtime image has no shell or curl.

Stop without deleting data: `docker compose down`. The named volume
`tsugi-board-data` is mounted at `/data` and holds the SQLite database and
`images/`. The container runs as the distroless `nonroot` user (uid/gid 65532);
the named volume is initialised with that ownership, but a host bind mount
needs `chown -R 65532:65532 <dir>` first.

### Connect agents

Point your MCP client at `http://<host>:4242/mcp`. The `tsugi` CLI prints
ready-to-paste snippets for Claude Code, Codex, and Gemini CLI:

```sh
# Build the thin client locally, or download a release binary.
go build -o tsugi ./cmd/tsugi
./tsugi mcp --server http://<host>:4242

# Or run the client binary inside the container (no shell needed):
docker compose exec tsugi-board /tsugi mcp --server http://<host>:4242
```

For **OpenCode**, add a remote MCP server in `~/.config/opencode/opencode.jsonc`
with OAuth disabled (TsugiBoard has no auth):

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "tsugi": {
        "type": "remote",
        "url": "http://<host>:4242/mcp",
        "oauth": false
      }
    }
  }
}
```

To let agents resolve the right board project and follow the claim-to-PR
workflow, add this to `~/.config/opencode/AGENTS.md` (the convention is
slug = repository name):

```md
# TsugiBoard

- The TsugiBoard project slug matches the current GitHub repository name: the repo URL basename without `.git` (e.g. `coffee-timer.git` -> `coffee-timer`).
- When asked about tasks, use the `tsugi` MCP tools with that project slug: `list_tasks` (e.g. filter `status:todo -is:human`) to inspect, `next_task` to claim the next eligible task.
- Always claim the highest-priority eligible task first; `next_task` orders by priority (P0 -> P3, unset = P2) then due date, so prefer it over manually picking from `list_tasks`. Use `claim_task` to claim a specific task and `release_task` to hand one back.
- Whenever you claim a task with `next_task` or `claim_task`, keep the returned `claim` key, proceed to work on it immediately: call `get_task`, do the work, then update the task's status with `update_task` (passing `claim`) or release it with `release_task`. Do not claim a task and stop without updating it.
- For coding tasks, always follow the SDLC: understand the task and relevant code, plan, implement with tests, verify, review, and deliver through a PR.
- Create a new branch for every feature or fix; never commit directly to the default branch. Commit and push the work, then open a PR referencing the task ref (e.g. `api#12`) with a description of what was done and verified.
- Complete a coding task by calling `update_task` with `status: "done"` and a comment containing the PR URL — only after the PR has been created. Never move a coding task to `done` before its PR exists.
- Never modify tasks marked `human: true`; they are human-owned.
```

The server exposes exactly eight MCP tools: `list_projects`, `list_tasks`,
`get_task`, `next_task`, `claim_task`, `release_task`, `add_task`,
`update_task`. There is no stdio MCP mode. Claiming a task returns a claim key
that must be passed to mutating `update_task` calls for that task; comment-only
updates remain allowed without it. The MCP server also sends handoff guidance
to connected agents (Completed / Remaining / Verified / Next step, escalate
via `status: "review"` + `escalated: true`, hand back via `release_task` or
`status: "todo"`), so there is no need to duplicate it in `AGENTS.md`. See
[`docs/agent-guide.md`](docs/agent-guide.md) for tool-by-tool usage, claim keys,
handoff comments, filters, events, and visibility rules.

### CLI

`tsugi` is also a thin HTTP client for workstations (server URL from
`--server`, else `TSUGI_SERVER_URL`, else `http://localhost:4242`):

```sh
./tsugi --server http://<host>:4242 add "Fix login" -p api --tags bug --priority P1
./tsugi --server http://<host>:4242 export -f md -o board.md
./tsugi --server http://<host>:4242 export -f json -o board.json
./tsugi --version
```

Release CI builds `tsugi` binaries for linux/darwin on arm64/amd64. With no
arguments (`tsugi` or `tsugi serve`) the binary runs the server.

## Backup and restore

Backup is a copy of the `tsugi-board-data` volume. Stop the service for a
consistent snapshot:

```sh
docker compose down
docker run --rm -v tsugi-board-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/tsugi-board-backup.tgz -C /data .
```

Restore into an empty volume with the same command swapping the mount roles
(extract the archive into `/data`), then `docker compose up -d`. Data survives
container recreation and image upgrades; `docker compose down -v` deletes the
volume.

## Updating

Back up the volume first (see above), then pull the new source and rebuild:

```sh
docker compose down
git pull --ff-only
docker compose up -d --build
docker compose ps
curl http://localhost:4242/healthz   # prints: ok
```

The `tsugi-board-data` volume is reattached on rebuild, and SQLite migrations
run automatically on startup. Never use `docker compose down -v` unless you
intend to delete the data. After upgrading, reload open browser tabs to pick up
new UI code, and update agent instructions to keep/pass the `claim` key on
mutating `update_task` calls (or use `release_task` / `force: true`).

## Configuration

Server config comes from defaults, an optional JSON file (`TSUGI_CONFIG` or
`--config`), then `TSUGI_*` environment variables (env wins over file), and
finally explicit command-line flags. In the container, the data dir is `/data`
and the listen address is `0.0.0.0`.

| Env / flag | Default | Purpose |
|---|---|---|
| `TSUGI_PORT` / `--port` | `4242` | Listen port inside the server |
| `TSUGI_LISTEN` / `--listen` | `0.0.0.0` | Bind address |
| `TSUGI_DATA_DIR` / `--data-dir` | `./data` (`/data` in image) | SQLite DB + images |
| `TSUGI_MCP_HTTP` / `--mcp-http` | `true` | Set `false` to make `/mcp` return 404 |
| `TSUGI_EVENTS_RETENTION` / `--events-retention` | `1000` | Retained events; board Settings wins over this |
| `TSUGI_IMAGE_MAX_BYTES` / `--image-max-bytes` | `10485760` | Upload cap (10 MiB) |
| `TSUGI_CONFIG` / `--config` | — | Optional JSON config file |

Board settings (column toggles, priority, hidden properties, theme, language,
event retention) live in the server database and are shared by all clients via
the UI or `/api/settings`. The `hosts` setting and path-prefix serving are
inert parity options in v1; the board is served at `/`.

## Verification status

The Go test suite and `go vet` were run on the authoring host. The authoring
host has **no Docker or Podman daemon**, so `docker build` / `docker compose
up` and the container runtime could not be executed there; `compose.yaml` and
CI were validated statically (YAML parse and review against `cmd/tsugi`).

PR checklist:

- [x] `go test ./...` and `go vet ./...` pass locally.
- [x] `compose.yaml` and `.github/workflows/ci.yml` parse as YAML.
- [ ] **Pending CI/Pi:** `go test -race ./...` on ubuntu-latest CI.
- [ ] **Pending CI/Pi:** tag build of the multi-arch image (`linux/arm64` +
  `linux/amd64`) and release binaries.
- [ ] **Pending Pi deploy:** `docker compose up -d --build`, container becomes
  healthy via `/healthz`, board loads at `/`, `/mcp` responds, and a task
  created before `docker compose down && docker compose up -d` still exists.

## Documentation

- [`docs/agent-guide.md`](docs/agent-guide.md) - MCP connection, eight tools,
  handoff/escalation, filters, events, visibility/toggles, CLI.
- [`docs/api.md`](docs/api.md) — REST pointer; authoritative OpenAPI in
  [`docs/openapi.yaml`](docs/openapi.yaml), served live at `/api-docs`.
- [`docs/FEATURES.md`](docs/FEATURES.md) — feature ledger seeded from
  the 2026-12-25 baseline (Implemented / Deferred / Diverged / Not-applicable).
- Licence: [MIT](LICENSE).
