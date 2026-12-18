# CLAUDE.md

Guidance for AI coding agents (Claude Code & co.) working in this repository.

## What this is

**Kanban** is a lean, self-hosted project tracker (a deliberately simple alternative to Jira/OpenProject): board,
backlog with optional sprints, issues (subtasks, links, attachments, comments, labels, types, estimates, versions),
epics + roadmap, support boards + customer portal, search, notifications, GitLab, OIDC, theming,
Jira/OpenProject/JSON import, REST API + MCP server.
One Go binary serves the API and the embedded React build; one Docker image; SQLite. License: AGPL-3.0-or-later.

Product philosophy: **keep it simple.** One good default over configuration; no workflow engines, custom field
schemes or Gantt charts; usable by non-technical people. Configuration lives in the admin UI, not in env vars.
User-facing behaviour is documented in `README.md` (feature list) and `docs/*.md` (one page per feature; `API.md` =
REST + MCP). Update them when behaviour changes.

## Commands

```bash
make dev-backend        # Go API on :8080, data in ./data (repo root)
make dev-frontend       # Vite on :5173, proxies /api and /mcp to localhost:8080 (fixed port)
make test               # go test -race -timeout 30m + vitest
make build              # frontend → backend/web/dist (embedded) + bin/kanban
docker compose up -d --build

bin/kanban help         # serve (default) | import <jira|openproject|json> | export json | version
```

Fast checks before finishing any change (GitHub CI runs the same, with `go test -race`):

```bash
cd backend  && gofmt -l . && go vet ./... && go test -count=1 ./...
cd frontend && npx tsc -p . --noEmit && npm test && npm run build
```

CI: `.github/workflows/ci.yml` (Go from `go.mod`, Node 24; image: PRs build it, main pushes `:latest`; pushes and
the owner's PRs on a self-hosted runner (Docker + buildx) when `vars.SELF_HOSTED_RUNNER` is true, fork PRs always
GitHub-hosted; actions pinned to commit SHAs) and `.gitlab-ci.yml` (`golang:1.27`,
`node:24-alpine`, image via the runner's Docker socket). Releases: a pushed tag `vX.Y.Z` runs `release.yml` (GitHub
release with `make dist` binaries + `make release-notes`, image `:X.Y.Z` via `.github/push-image.sh`) and the GitLab
release jobs. Image tags on both: main → `:latest`, tag `vX.Y.Z` → `:X.Y.Z`, nothing else.
The version reaches the build as `VERSION` (Makefile, Dockerfile build arg → Go ldflags, `APP_VERSION` for Vite):
the release tag, else `git describe --tags --match 'v[0-9]*' --always` (`v1.2.0-3-gabc1234`; computed by the Makefile,
`push-image.sh` and the GitLab image job, since the Docker build context has no `.git`). `package.json` stays at
`0.0.0-dev`, the fallback without git.
`go.mod` says `go 1.27.0`; keep it at a version the CI images and the Dockerfile (`golang:1.27-alpine`) have.

## Local instance with data (manual checks, screenshots)

Use a throwaway instance, never someone's real data dir:

```bash
make build                                            # the UI is embedded at build time; without it "/" is 404
D=$(mktemp -d); PORT=8090 DATA_DIR=$D bin/kanban      # own port + empty data dir (run in the background)
curl -X POST localhost:8090/api/setup -H 'X-Requested-With: x' -H 'Content-Type: application/json' \
  -d '{"email":"admin@example.com","username":"admin","name":"Admin","password":"<test password, 8+ chars>",
       "lang":"en","project_key":"WEB","project_name":"Website"}'
bin/kanban import json --file seed.json --create-users --yes --data-dir "$D"   # seed data, server may keep running
```

- `seed.json` is the `kanban export json` format (`docs/import.md` → "JSON format"): users, lanes, sprints, versions,
  labels, types incl. an epic type, issues with epics/dates/estimates, comments, links. Keep it outside the repo, use
  invented names (`example.com`), and dates relative to today so sprints and the roadmap look alive.
- More data afterwards: REST with the session cookie (`POST /api/auth/login` `{"login","password"}`, every mutation
  needs `X-Requested-With`) or an API token (`POST /api/me/tokens`, then `Authorization: Bearer kb_…`).
- Open it as `http://<name>.localhost:8090`: cookies on `localhost` are shared across ports, so several local
  instances need different host names.
- Iterating on the frontend: `make dev-backend` + `make dev-frontend` (Vite proxies only to :8080).

## Backend layout (`backend/`, module `kanban`)

```
cmd/kanban            entry point → app.Main
web                   embeds web/dist (filled by `make web` / the Dockerfile)
internal/app          wiring: app.go (services, cleanup + mail digest/portal mail loops), http.go (EVERY route,
                      authed/admin/self/customer/public wrappers, CSRF guard, security headers/CSP), spa.go (the embedded
                      React build: caching, ETags, X-Kanban-Build), events.go (SSE), mcp_backend.go,
                      import_cli.go (CLI). Integration + security tests live here (*_test.go).
internal/auth         login + rate limits, sessions (cookie), setup, user admin; tokens.go (API tokens), oidc.go (SSO),
                      passwords.go (invitation / reset links), customers.go (customers = companies, their accounts)
internal/projects     projects, lanes, members; support.go (support board on/off, customers with access)
internal/portal       customer portal API (/api/portal/*): own DTOs, visibility (visibleSQL), tickets, replies, files
internal/planning     sprints, versions, labels, issue types (types.go: is_epic, adopt_links)
internal/issues       issues.go (CRUD, activity, watchers), rank.go (drag & drop), search.go (/api/search),
                      comments (@mentions), attachments, onetime.go (one-time upload/download links), links,
                      clone.go (duplicate), epics.go (membership, roadmap dates, type changes), customer.go
                      (customer tickets: customer_id, contacts, shared files)
internal/notify       in-app inbox, e-mail (DE/EN templates, mail.html), digest.go (bundled mails), SMTP status/test,
                      portal.go (e-mails to customers: durable queue portal_mail, status changes from issue_log;
                      invitation / reset e-mails)
internal/gitlab       per-project settings, webhook receiver, issue refs (MRs/commits)
internal/settings     bootstrap Config (env), admin settings with encrypted secrets, effective values, theme, manifest
internal/mcp          MCP server at /mcp (doc.go explains the files); tools call the REST API in-process (Backend)
internal/importer     Bundle model + source registry; jira/, openproject/, jsonfile/ adapters (+ jiratest/, optest/
                      fakes); sourcehttp/ (safe HTTP client); writer/ (Apply, Export, ExportZip, report, http.go: web
                      export/import of one project as a ZIP)
internal/access       roles, Authorizer (Checker), user/project scanners
internal/domain       shared JSON types (User, Project, Issue, SearchHit, …) and small domain rules
internal/store        SQLite Open, append-only `migrations`, Querier, Tx, contains_word(); storetest/ (temp DB)
internal/realtime     SSE pub/sub hub (project + user topics), Publisher, Type* constants
internal/mail         rendering, Transport, Mailer queue (Start/Stop), Outbox
internal/textx        input cleaning, length limits, Fold/WordIndex/ContainsWord (search matching)
internal/secrets, blob (Store: Dir + Memory), clock (System, Fake), ratelimit, httpx (API errors, JSON, Decode,
                      PathInt), tokenutil (random secrets + hashing)
```

Dependencies: `app` wires everything. Service-to-service calls go through small consumer-side interfaces that `app`
satisfies (`issues.Notifier`, `issues.Limits`, `gitlab.Issues`/`Notifier`/`Site`, `auth.Site`/`Assignments`/
`AccountMail`, `issues.CustomerMail`, `portal.Mail`, `notify.Site`, `access.Authorizer`). Feature packages may import
*lower* ones for helpers and types only
(`planning` ← `projects` ← `issues`; `notify.Notification`; `settings` types in `auth`; `writer` uses `issues`,
`planning`, `projects`). Never create cycles or import upwards. Import adapters depend only on the `importer` model.

## Frontend layout (`frontend/src/`)

```
app/         App (login gate, routes, lazy pages), IssueRedirect (/i/KEY, /browse/KEY), queryClient (401 → signed out),
             meta.ts (SOURCE_URL, APP_VERSION)
api/         client.ts (api(), CSRF header, ApiError), queryKeys.ts (ALL React Query keys), types.ts, one module per
             resource (auth, tokens, users, projects, sprints, versions, labels, issueTypes, issues)
hooks/       queries, useInvalidate, useRun/useSubmit (mutation + toast/inline error), useMoveIssue, useOpenIssue
             (open an issue from search/notifications: panel over the current project page, else /i/KEY),
             useProjectEvents (SSE), useWindowEvent (APP_EVENTS), useMobileLayout,
             usePointerDuringDrag (where the pointer is during a @hello-pangea/dnd drag: link group, outside a list)
lib/         pure, tested logic: calendar (YYYY-MM-DD day math, typed-date parsing), dates, epics, estimates, filters,
             format, issueLink (issueHere, panel URLs, new tab: ⌘/Ctrl/middle click → /i/KEY?full=1), issueKeys (keys in text, remark plugin), keyboard (isTypingEvent, escapeLeavesField), lanes, markdown, projectKey,
             ranking, roles, viewport (MOBILE_MEDIA, isMobileLayout, isCoarsePointer), clipboard, build (new build on the server:
             notice, reload after a failed chunk)
i18n/        de.ts (source of keys), en.ts (typed against de), index.tsx (merges feature dicts, errorText, formatDate)
components/  ui/ primitives (Modal, toast, icons, form, …), issue/IssueRef.tsx (link to a mentioned issue), Picker.tsx (Picker + Select), ContextMenu.tsx (right-click menu with submenus), DatePicker.tsx (every date
             field), Dialog.tsx (confirmDialog + DialogHost), Settings.tsx (PageTabs, SettingsSection, SettingsRow,
             SaveBar, SecretInput, useSettingsForm), issue/, issue-panel/ (fullPanel.ts: full screen, device setting
             + ?full=1; SortableRows.tsx: subtasks / epic issues reordered and pulled out by dragging), layout/ (Sidebar, SearchModal,
             panelHistory, shortcuts), markdown/, sprint/
pages/       board/, backlog/, project-settings/, admin/, profile/, auth/
features/    self-contained areas with own i18n.ts + <name>.css (+ api.ts where they call the API): attachments, editor,
             gitlab, issue-menu (right-click menu of issues: IssueMenuHost in Layout, issueMenuProps on cards and rows), links,
             notifications, oidc, roadmap, settings, theme, transfer (project export ZIP, admin
             import), account (set-password page, "Forgot password?"), portal (customer portal app: PortalApp,
             TicketView; German texts use "Sie"), support (team side: CustomersTab, CustomerTicket panel parts,
             CustomersAdmin). roadmap/: scale.ts (date math), model.ts (rows), view.ts (filters, period, hidden
             epics, release flags, PDF options: all in the URL), Filters, Timeline, RoadmapList (phones), Pdf.tsx
             (print view + browser print dialog, no PDF library). panel-drop/: dragging board cards / backlog rows
             onto the open issue panel (panelDrop.ts: pointer tracking, drop zones via useDropZone, autoscroll;
             rules.ts: which section takes which issue; pages call startPanelDrag/endPanelDrag)
test/        render.tsx (renderWithProviders, mockFetch), fixtures.ts, datePicker.ts (pickDate), panelDrop.ts
             (dragOver/dropOnto a panel section)
```

## Conventions & rules

**Backend**
- **Authorization in every handler:** resolve the project role through `access.Authorizer`, then check
  `CanEdit`/`CanManage`/admin. Non-members get 404, not 403. IDs in request bodies (lane, sprint, version, parent,
  epic, assignee, labels, type, prev/next) must belong to the same project. Issue links are the one exception: they
  may cross projects (`issues/links.go`: edit the source, read the target; a reader without access to the other
  project gets only its key and done state, `foreign.hidden`).
- **Customer accounts** (`users.customer_id`, `User.IsCustomer()`) only reach the portal: `a.authed`/`a.admin` answer
  404 for them, `access.Role` is always "" for them, their API tokens never authenticate. Only `/me`, `/me/password`
  (`a.self`) and `/api/portal/*` (`a.customer`) serve them. Portal handlers expose their own DTOs; never return a
  team type (IssueDetail, Comment …) to a customer. A customer ticket = an epic with `customer_id` on a support
  board the customer has access to (`access.CustomerTicketSQL` / `VisibleToCustomerSQL`, the one definition);
  comments/attachments are internal unless `visibility = 'external'` / `external = 1`, and the portal serves only
  external files (`issues.ShareLinkedFiles` shares what the team links in replies and descriptions, never what a
  customer links). Customers are never watchers, members or mention targets. Adding accounts to a customer needs
  admin or owner of all its boards (`auth.managesCustomer`): its accounts see its tickets on every board.
- **New routes:** handler in the feature package, registered in `internal/app/http.go` `routes()` with `public` /
  `a.authed` / `a.admin` (or `a.self` / `a.customer`, see above). `users.must_change_password` (a password an admin
  set) closes every route but `a.self` ones and logout with 403 `password_change_required`. Every `/api/…` route must be listed in
  `internal/app/security_test.go` (`publicRoutes`, `protectedRoutes` or `customerRoutes`), or the inventory test
  fails; `TestSecCustomerAccountsReachOnlyThePortal` calls every protected route as a customer. The suite then checks 401, CSRF and (for project-scoped
  prefixes in `projectScoped()`, with placeholders filled by `secFix.path()`) cross-project and viewer access;
  extend those two helpers for a new prefix or placeholder, or the automatic checks skip the route.
- **CSRF:** cookie-authenticated mutations need `X-Requested-With` (frontend `api()` sends it). Bearer requests,
  `/api/webhooks/*` and `/api/uploads/*` are exempt.
- **Migrations:** only APPEND to `migrations` in `internal/store/store.go`; never edit an existing entry.
- **Errors:** return `httpx` errors with a machine-readable code; the frontend shows `err.<code>` (i18n), else
  `err.generic`. Developer-facing messages in English.
- **Live updates:** publish via `realtime.Publisher` with `realtime.Type*`; notifications go through `notify`
  (inbox row + e-mail).
- **Activity log:** record field changes on issues; the panel renders them via i18n `act.*` / `field.*`.
- **Inputs:** clean with `textx`, cap lengths, only http/https URLs, never render raw HTML (react-markdown without
  rehype-raw).
- **Time & files:** use `clock.Clock` and `blob.Store` in new code; no `time.Now`/`os.*` in handlers.
- **Configuration:** env only for bootstrap (`PORT`, `DATA_DIR`, optional `SETUP_TOKEN`; `TZ` in Docker). Everything
  else is an admin setting read at call time through `settings.Service` (DB → legacy env fallback → default).
  Secrets are encrypted (`secrets`, `DATA_DIR/secret.key`); APIs only expose `*_set` flags.
- **Public addresses** (several domains, `docs/configuration.md`): links, redirects and cookies of a request use
  `settings.RequestURL(r)` / `CookieSecure(r)` (only listed addresses count); links without a request (e-mails,
  webhook URL) use the project's `settings.ProjectURL(p.BaseURL)`. `AppURL()` only where neither exists.
- **MCP:** a tool is a `var toolX = tool{…}` in `internal/mcp/tools_*.go`, listed in `registry` (`registry.go`). Tools
  call the REST API in-process as the token's user and address things by name (lane, username, issue key). Update
  `docs/API.md` and the tests (`internal/mcp/mcp_test.go` with the fake backend, `internal/app/mcp_test.go` end-to-end).
- **Importers:** adapters map into `importer.Bundle`, never touch the DB, use `sourcehttp`. The writer handles
  mapping, idempotency (`import_map`) and dry runs.

**Frontend**
- All strings in DE and EN: base keys in `i18n/de.ts` + `en.ts`, feature keys in `features/<name>/i18n.ts` (a new
  feature dict must be spread into both maps in `i18n/index.tsx`). Parity is type-checked.
- Query keys only from `api/queryKeys.ts` (nesting drives invalidation). Reuse `Picker`/`Select`, `DatePicker`,
  `confirmDialog`, the `Settings` components, `useRun`/`useSubmit`. No new runtime npm dependencies without a
  strong reason.
- Global shortcuts never fire while typing: `isTypingEvent` / `escapeLeavesField`.
- **Mobile** layout at `(max-width: 820px), (pointer: coarse) and (max-height: 500px)` (keep CSS `@media` blocks and
  `lib/viewport.ts` in sync). Text fields ≥ 16px on touch screens (iOS zoom), wide tables get a stacked layout,
  touch targets ~36px+, nothing hover-only. Overlays render through a portal on `document.body`.
- **UI changes:** before pushing, look at the change in a running instance (see above): desktop (~1440×900) and phone
  (390×844 with touch emulation), each in light and dark (color mode is per device: localStorage
  `kanban:color-mode` = `light`/`dark`, or emulate `prefers-color-scheme`), and in both languages if text changed
  (`PATCH /api/me {"lang":"de"}`). Refresh a `docs/screenshots/*.png` that no longer matches, with seed data only.

**General**
- Code, comments, docs, CLI output and commit messages in English. Commit subject style: `Area: what changed`
  (e.g. `Search: …`, `Epics: …`), body explains the why.
- AGPL: keep the in-app "Source code" link (`SOURCE_URL` in `frontend/src/app/meta.ts`, `VITE_SOURCE_URL`) working.

## Domain rules

- **Epics** (`internal/issues/epics.go`, `planning/types.go`, `docs/epics-roadmap.md`): at most one epic type per
  project, never the default type. Epics are never in an open sprint (a closed one is history they keep), never a
  parent/subtask, never in an epic. Only top-level non-epics have `epic_id`; subtasks follow their parent's epic.
  `start_date`/`target_date` only on epics; an epic's estimate is the sum of its issues'. Type changes must keep all
  of this (the UI asks before dropping sprint/parent/epic/dates).
- **Dates:** date-only values are `YYYY-MM-DD` local calendar days (sprints, versions, epic dates); timestamps are
  RFC 3339 UTC. In the frontend never `new Date('YYYY-MM-DD')` (parses as UTC): use `lib/calendar` (`isoOf`,
  `dateOf`, `addDays`, `parseTypedDate` for 31.1.2027 / 31/01/2027 / 2027-01-31), `lib/dates`, and `formatDate`
  from `i18n`.
- **Search** (`/api/search`, ⌘K, MCP `search_issues`): the query must start a word ("the" finds "theme", not
  "whether"; a query starting with punctuation like "#12" may match anywhere), case-insensitive for every Unicode
  letter ("über" finds "Über"), or an exact issue key. Implemented once in `textx.WordIndex`/`ContainsWord` and
  exposed to SQL as `contains_word(text, query)` (registered in `internal/store`); use it instead of `LIKE`, which
  folds only A–Z. Snippets/highlights (`search.go`, `SearchModal.tsx`) follow the same rule. The board/backlog
  text filter is a plain client-side substring match on title/key.
- **Issue keys in text** (`lib/issueKeys.ts`): `Markdown` and the panel title link `KEY-123` of projects the user can
  see (`useProjectKeys`), never inside code or links; clicks go through `IssueRef` → `useOpenIssue`.
- **Ranks** are floats (midpoint insertion); rebalancing renumbers when gaps get too small.
- **issue_log** (SLA raw data, all projects) is written by SQLite triggers (issue insert / lane change, lane done
  toggle, comment insert), so every code path is covered; don't write it from Go. Lane timestamps use the issue's
  `updated_at` when it changed, so set `updated_at` with a lane change. The portal mailer reads lane rows by id (a
  run handles what the previous run saw; ids are AUTOINCREMENT, never reused) for status mails;
  `issues.customer_lane_id` / `customer_done` are the lane the customer last heard of and whether it was done: set
  both wherever the customer already knows of a move (portal actions).

## Tests

**Go**
- `internal/app` tests run the real router on a temp SQLite (`helpers_test.go`): `newEnv(t)`, or `newFixture(t)` =
  setup admin + project `WEB` (lanes To Do / In Progress / Review / Done) + clients `owner` (ollie), `member` (mia),
  `viewer` (vic), `outsider` (otto). `c.must(method, path, body, wantStatus, &out)`, `c.do`, `c.upload`,
  `newToken`, `e.bearerClient`. `TEST_LOGS=1` shows server logs.
- Feature packages: `storetest.Open(t)` (migrated temp DB + row builders), `clock.NewFake`, `blob.NewMemory`.
- `go test -race ./...` takes about 2 minutes for `internal/app` (use `make test-backend`); for a quick loop run the
  touched package with `-run`. Its `TestMain` sets `auth.PasswordCost = bcrypt.MinCost`: at the default cost the
  password hashing in the fixtures took most of the time under `-race` (20+ minutes on a CI runner).

**Frontend** (Vitest, default environment `node`)
- Component tests start with `// @vitest-environment jsdom`.
- `renderWithProviders(ui, { lang = 'en', me, route, client })` (query cache pre-seeded with the signed-in user,
  `MemoryRouter`); factories in `test/fixtures.ts` (`issue`, `issueDetail`, `lane`, `sprint`, `project`,
  `projectData`, `me`, …).
- `mockFetch({ 'GET /api/projects/WEB/issues?include_closed=1': [...], 'POST /api/...': (init) => body })` keys are
  `"METHOD /url"` with the exact query string (or the bare URL); unknown routes answer 404. Install with
  `vi.stubGlobal('fetch', f.fn)`; `f.calls` records requests.
- `confirmDialog` falls back to `window.confirm(title)` without a mounted `DialogHost`:
  `vi.stubGlobal('confirm', () => true)`.
- Date fields: `pickDate(field, '2027-03-31')` (types + Enter). Mobile/touch: stub `matchMedia`.

## Gotchas

- SQLite runs with `_txlock=immediate` and a pool of 8: inside a transaction use the tx (`store.Querier`), never the
  DB handle, or you can stall/deadlock.
- The frontend is embedded at compile time (`backend/web/dist`, filled by `make web`); `go run` without it serves no UI.
- Live updates: ONE Server-Sent Events stream per tab, `/api/events?project=KEY` (personal + project events), shared
  in the frontend via `lib/eventStream.ts` (`subscribeEvents`); hidden tabs close it. Never open another EventSource:
  browsers allow 6 HTTP/1.1 connections per host across all tabs, and two streams per tab made requests hang with 3
  tabs. The old `/api/projects/{key}/events` and `/api/me/events` remain for other clients. Long-lived streams keep
  connections open: headless browser tooling must not wait for network idle / the load event.
- OIDC and import adapters are tested against in-process fakes (`oidc_test.go`, `jiratest`, `optest`).
- "Behind a reverse proxy" (Admin → Security) only when a proxy really sets X-Forwarded-For; set `SETUP_TOKEN` for
  internet-facing installs.
