# CLAUDE.md

Guidance for AI coding agents (Claude Code & co.) working in this repository.

## What this is

**Kanban** is a lean, self-hosted project tracker (a deliberately simple alternative to Jira/OpenProject):
projects, Kanban board, backlog with optional sprints, issues with subtasks/links/attachments/comments,
estimates, versions, notifications, GitLab integration, OIDC login, theming, import from Jira/OpenProject,
and a REST API + MCP server for AI agents. One Go binary serves the API and the embedded React build; one
Docker image; SQLite storage. License: AGPL-3.0-or-later (see LICENSE).

Product philosophy: **keep it simple.** Prefer one good default over configuration. No workflow engines,
custom field schemes or Gantt charts. Every feature must be usable by non-technical team members.
Almost all configuration lives in the admin UI, not in env vars.

## Commands

```bash
make dev-backend        # Go API on :8080 (DATA_DIR=./data)
make dev-frontend       # Vite on :5173, proxies /api and /mcp to :8080
make test               # go test -race (30 min timeout) + vitest
make build              # frontend build -> backend/web/dist (embedded) + bin/kanban
docker compose up -d --build

bin/kanban help                         # serve | import <source> | export json | version
bin/kanban import openproject --help    # sources: jira, openproject, json
```

Fast checks before finishing any change:

```bash
cd backend  && gofmt -l . && go vet ./... && go test -count=1 ./...
cd frontend && npx tsc -p . --noEmit && npm test && npm run build
```

CI (`.gitlab-ci.yml`) runs the same in `golang:1.27` and `node:24-alpine`, then builds/pushes the image using the
runner's Docker socket. Keep `go.mod`'s `go` directive at a version the CI image has (`1.27.0`).

## Backend layout (`backend/`, module `kanban`)

```
cmd/kanban            entry point → app.Main (CLI dispatch: serve, import, export, help, version)
web                   embeds the built frontend (web/dist, filled by `make web` / Dockerfile)
internal/app          wiring only: builds services, router (http.go: every route) + middleware (CSRF, security headers, CSP), SPA,
                      SSE endpoints, MCP adapter, CLI, cleanup loop. Exposes RoutePatterns() for tests.
internal/auth         login + limits, sessions (cookie), API tokens (Bearer), OIDC SSO, setup, user admin
internal/projects     projects, lanes, members
internal/planning     sprints, versions, issue types (is_epic flag, adopt_links)
internal/issues       issues, ranking (drag & drop), search, comments + @mentions, attachments, links, activity,
                      epics (epics.go: membership, roadmap dates, type changes)
internal/notify       notification fan-out: in-app inbox + e-mail (DE/EN templates), SMTP status/test mail
internal/gitlab       per-project GitLab settings, webhook receiver, issue refs
internal/settings     bootstrap Config (env) + admin settings (encrypted secrets) + effective values + theme
internal/mcp          MCP server (/mcp): transport, protocol, tool registry, tools_*.go, views; talks to the
                      REST API in-process via mcp.Backend
internal/importer     import model (Bundle …) + source registry; adapters jira/, openproject/, jsonfile/;
                      sourcehttp/ (shared safe HTTP client); writer/ (Apply, Export, report)
internal/access       roles + project permission checker (Authorizer), user/project scanners
internal/domain       shared JSON types (User, Project, Issue, …) and small domain rules
internal/store        SQLite open, append-only migrations, Querier, Tx helper; storetest/ for tests
internal/realtime     pub/sub hub behind SSE (project + user topics); Publisher interface, Type* constants
internal/mail         SMTP: message rendering, Transport interface, Mailer queue (Start/Stop), Outbox
internal/secrets      AES-256-GCM for settings secrets, DATA_DIR/secret.key handling
internal/blob         Store interface (file + memory) for attachments and the logo
internal/clock        Clock interface (System, Fake)
internal/ratelimit    sliding-window failure counter (login, webhooks)
internal/httpx        API error type (code + message), JSON responses, request decoding, path params
internal/textx        input cleaning and length limits;  internal/tokenutil  random secrets + hashing
```

Dependency direction: `app` → feature packages → shared building blocks (`access`, `store`, `domain`, `httpx`,
`realtime`, `blob`, `clock`, …). Feature packages don't import each other; they use small consumer-side
interfaces (e.g. `issues.Notifier`, `gitlab.Issues`, `access.Authorizer`, the `Site` interfaces implemented by
`settings.Service`) that `app` satisfies when wiring. Import adapters depend only on the `importer` model.

## Frontend layout (`frontend/src/`)

```
app/         App (login gate, routes, lazy pages), queryClient (401 handling), meta.ts (SOURCE_URL, version)
api/         client.ts (api(), CSRF header, ApiError), queryKeys.ts (ALL React Query keys), types.ts,
             one module per resource (auth, tokens, users, projects, sprints, versions, issues)
hooks/       queries, useInvalidate, useRun/useSubmit (mutation + toast + invalidate), useProjectEvents, …
lib/         pure logic: ranking, filters, estimates, dates, lanes, epics (epicIndex, effectiveTarget), keyboard
             (isTypingEvent), markdown, …
i18n/        de.ts, en.ts (en must have every de key), index.tsx
components/  ui/ primitives, Picker/Select, Dialog (confirmDialog), Settings (PageTabs, SettingsSection,
             SettingsRow, SaveBar, SecretInput), issue/, issue-panel/, layout/, markdown/, sprint/
pages/       board/, backlog/, project-settings/, admin/, profile/, auth/
features/    self-contained features (attachments viewer, editor, links, notifications, gitlab, oidc, roadmap, settings,
             theme), each with its own api.ts, i18n.ts, <name>.css, tests. roadmap/: epics timeline (pure date math in
             scale.ts, rows in model.ts), mobile list, PDF = print view + browser print dialog (no PDF library)
test/        fixtures + render helper (providers, fetch mock) for component tests
```

## Conventions & rules

- **Authorization in every handler.** Resolve the caller's project role through `access` (`Authorizer`), then
  check edit/manage/admin. Non-members get 404, not 403. IDs in request bodies (lane, sprint, version, parent,
  assignee, prev/next, link targets) must belong to the same project.
- **New routes:** implement the handler in the feature package and register it in `internal/app/http.go`
  (`routes()`, with the `public` / `a.authed` / `a.admin` wrappers). The security suite asserts against
  `App.RoutePatterns()`: classify every new route in `internal/app/security_test.go` (`publicRoutes` /
  `protectedRoutes`), otherwise the inventory test fails; the suite then checks 401 / cross-project / viewer
  access automatically.
- **CSRF:** cookie-authenticated mutations need the `X-Requested-With` header (the frontend `api()` sends it).
  Bearer-token requests and `/api/webhooks/*` are exempt.
- **Migrations:** only ever APPEND to the migration list in `internal/store`; never edit an existing entry.
- **Errors:** return `httpx` API errors with a machine-readable code; the frontend translates `err.<code>`.
  Developer-facing messages are English.
- **Live updates:** publish via `realtime.Publisher` with the `realtime.Type*` constants; notifications go
  through the notify service (in-app row + e-mail to watchers/recipients).
- **Epics:** at most one epic type per project, never the default type. Epics are never in an open sprint (a closed one
  is history they keep), never a parent/subtask, never in an epic; only top-level non-epics have `epic_id` (subtasks follow their parent's epic);
  `start_date`/`target_date` only on epics. Type changes must keep this (`internal/issues/epics.go`, `planning/types.go`).
- **Activity log:** record field changes on issues; the panel renders them via i18n `act.*` / `field.*`.
- **Inputs:** clean names/titles with `textx`, cap lengths, accept only http/https URLs, never render raw HTML
  (react-markdown without rehype-raw).
- **Time & files:** use `clock.Clock` and `blob.Store` in new code (testable); avoid `time.Now`/`os.*` in handlers.
- **Configuration:** env vars only for bootstrap (`PORT`, `DATA_DIR`, optional `SETUP_TOKEN`). Everything else
  is an admin setting read at call time through `settings.Service` (DB setting → legacy env fallback → default).
  Secrets are encrypted (`secrets`, `DATA_DIR/secret.key`); APIs only expose `*_set` flags.
- **Frontend:** all strings in DE and EN (`i18n/` + `features/*/i18n.ts`, parity is type-checked). Query keys
  only from `api/queryKeys.ts`. Reuse `Picker`/`Select`, `confirmDialog`, settings components, `useRun`/`useSubmit`.
  No new runtime npm dependencies without a strong reason.
- **Shortcuts:** global keyboard shortcuts must never fire while typing — use `isTypingEvent` /
  `escapeLeavesField`.
- **Mobile:** the mobile layout applies at `(max-width: 820px), (pointer: coarse) and (max-height: 500px)` (phones in
  portrait and landscape; `MOBILE_MEDIA` / `isMobileLayout()` / `isCoarsePointer()` in `lib/viewport.ts` for JS).
  Text fields must be ≥ 16px on touch screens (iOS zooms into smaller ones); wide tables need a stacked mobile layout;
  touch targets ~36px+; nothing may rely on hover alone. Overlays render through a portal on `document.body`.
- **MCP:** tools are table entries in `internal/mcp/tools_*.go`, registered in the registry; they call the REST
  API in-process as the token's user (permissions, activity, SSE and mails stay consistent) and address things by
  name (lane name, username, issue key). Update `docs/API.md` and the MCP tests when adding tools.
- **Importers:** adapters map into `importer.Bundle` and never touch the DB; use `sourcehttp` (credentials only to
  the configured host, retries, size limits). The writer handles mapping, idempotency (`import_map`) and dry runs.
- **Language:** code, comments, docs, CLI output and commit messages in English. User-facing UI text in DE + EN.
- **License:** AGPL-3.0-or-later. Keep the in-app "Source code" link (`frontend/src/app/meta.ts`) working.

## Gotchas

- SQLite runs with `_txlock=immediate` and a small connection pool: inside a transaction use the tx (Querier),
  never the DB handle, or you can stall/deadlock.
- The frontend build is embedded at compile time (`backend/web/dist`). `make web` copies it there; in dev use Vite.
- Ranks are floats (midpoint insertion); rebalancing renumbers when gaps get too small.
- `go test -race ./...` takes ~10+ minutes for `internal/app` (use the Makefile target with `-timeout 30m`).
- Cookies on `localhost` are shared across ports — when running several local instances use different hostnames
  (`foo.localhost`).
- Long-lived SSE streams (`/api/projects/{key}/events`, `/api/me/events`) keep connections open: headless browser
  tooling must not wait for network idle / the load event.
- OIDC and the import adapters are tested against in-process fakes (`oidc` tests, `jiratest`, `optest`); real
  providers/instances are documented in `docs/`.
- "Behind a reverse proxy" (Admin → Security) only when a proxy really sets X-Forwarded-For; set `SETUP_TOKEN`
  for internet-facing installs.
