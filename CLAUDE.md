# CLAUDE.md

Guidance for AI coding agents (Claude Code & co.) working in this repository.

## What this is

**Kanban** is a lean, self-hosted project tracker (a deliberately simple alternative to Jira/OpenProject):
projects, Kanban board, backlog with optional sprints, issues with subtasks/links/attachments/comments,
estimates, versions, notifications, GitLab integration, OIDC login, theming, and a REST API + MCP server
for AI agents. One Go binary serves the API and the embedded React build; one Docker image; SQLite storage.

Product philosophy: **keep it simple.** Prefer one good default over configuration. No workflow engines,
custom field schemes or Gantt charts. Every feature must be usable by non-technical team members.

## Commands

```bash
make dev-backend        # Go API on :8080 (DATA_DIR=./data)
make dev-frontend       # Vite on :5173, proxies /api and /mcp to :8080
make test               # all tests (go test -race + vitest)
make build              # frontend build -> backend/web/dist (embedded) + bin/kanban
docker compose up -d --build
```

Fast checks before finishing any change:

```bash
cd backend  && gofmt -l . && go vet ./... && go test -count=1 ./...
cd frontend && npx tsc -p . --noEmit && npm test && npm run build
```

CI (`.gitlab-ci.yml`) runs the same in `golang:1.27` and `node:24-alpine`, then builds/pushes the image
(docker-in-docker without TLS). Keep `go.mod`'s `go` directive at a version the CI image has (`1.27.0`).

## Layout

```
backend/                Go, package main, stdlib net/http router (Go 1.22+ patterns)
  main.go               bootstrap (PORT, DATA_DIR, SETUP_TOKEN), newApp(), server, timeouts, cleanup loop
  config.go             effective runtime config: a.appURL(), a.smtpSettings(), a.ssoSettings(), a.trustProxy(), …
  settings.go           app_settings key/value store (settingGet/settingSet) + secret encryption (DATA_DIR/secret.key)
  settings_admin.go     admin settings API: general / email / sso / security (+ SSO discovery test)
  http.go               ALL routes + middleware (CSRF guard, security headers, CSP), SPA handler
  db.go                 SQLite open + append-only migrations (PRAGMA user_version)
  auth.go               sessions, login limiter, setup, /me, users (admin)
  tokens.go             personal API tokens (Bearer, stored as SHA-256)
  oidc.go               OIDC login (discovery, PKCE, state/nonce), user linking/provisioning
  projects.go           projects, lanes, members, role helpers
  sprints.go versions.go issues.go (incl. ranking, search) comments.go (comments + attachments)
  links.go              issue links (blocks/duplicates/relates)
  notifications.go      in-app notifications + per-user SSE stream
  mail.go               SMTP + notification fan-out (in-app + e-mail)
  sse.go                live-update hub (per project and per user)
  gitlab.go             per-project GitLab webhook, MR/commit refs, lane automation
  theme.go              app name / accent color / logo (public GET /api/theme)
  mcp.go                MCP server (/mcp, JSON-RPC, Streamable HTTP) — dispatches internally to the REST API
  *_test.go             httptest against app.routes(); helpers_test.go has env/fixture/client helpers
  security_test.go      security suite incl. a ROUTE INVENTORY parsed from http.go
frontend/src/
  api.ts hooks.ts i18n.tsx main.tsx App.tsx styles.css
  components/           Layout, IssuePanel, IssueBits (cards, filters, create modal), Picker, Dialog, ui
  pages/                Board, Backlog, ProjectSettings, Admin, Profile, Login, Setup
  components/Settings.tsx  reusable settings UI: PageTabs, SettingsSection, SettingsRow, SaveBar, SecretInput
  features/<name>/      self-contained features (editor, links, notifications, gitlab, oidc, settings, theme):
                        components, api.ts, i18n.ts, <name>.css, tests
docs/                   API.md (REST + MCP) and per-feature docs
```

## Configuration model

- Env vars only for bootstrap: `PORT`, `DATA_DIR`, optional `SETUP_TOKEN`. Everything else is an admin setting
  stored in `app_settings` and read **at call time** through the accessors in `config.go` (no restart needed).
  Precedence: stored setting → legacy env var (fallback for old deployments) → default. Never read `a.cfg.*`
  directly for these settings in new code.
- Secrets (SMTP password, OIDC client secret) are AES-256-GCM encrypted with `DATA_DIR/secret.key`; APIs return only
  `*_set` flags. New admin settings: add a field to the section in `settings_admin.go`, an accessor in `config.go`,
  and a `SettingsRow` in `features/settings/`.

## Conventions & rules

- **Authorization in every handler.** Load the object, resolve the caller's project role
  (`projectForUser`, `issueForUser`, `roleForProjectID`), then check `canEdit` / `canManage` / `IsAdmin`.
  Non-members get 404, not 403. IDs in request bodies (lane, sprint, version, parent, assignee, prev/next,
  link targets) must be validated to belong to the same project.
- **New routes:** register in `http.go` with `a.authed(...)`, `a.admin(...)` or (rarely) `a.public(...)`,
  AND classify them in `security_test.go` (`publicRoutes` / `protectedRoutes`) — `TestSecRouteInventoryComplete`
  fails otherwise. The security suite then automatically checks 401 / cross-project / viewer access.
- **CSRF:** cookie-authenticated mutations require the `X-Requested-With` header (the frontend `api()` sends it).
  Bearer-token requests and `/api/webhooks/*` are exempt.
- **Migrations:** only ever APPEND to `migrations` in `db.go`; never edit an existing entry.
- **Handlers** have the signature `func(w, r, u *User) error`; return `errStatus(code, "machine_code", msg)` —
  the frontend translates `err.<machine_code>` via i18n.
- **Live updates:** after a mutation call `a.hub.publish(projectID, Event{...})`; notifications go through
  `a.notify(notification{...})` (creates in-app rows + e-mails for watchers/recipients).
- **Activity log:** record field changes with `addActivity`; the panel renders them via i18n `act.*` / `field.*`.
- **Inputs:** clean names/titles (`cleanName`, `cleanTitle`), cap text lengths, accept only http/https URLs,
  never render raw HTML (react-markdown without rehype-raw).
- **Frontend i18n:** every user-facing string exists in DE and EN. Base strings in `i18n.tsx`, feature strings in
  `features/<name>/i18n.ts` (merged; TypeScript enforces de/en key parity).
- **Shortcuts:** global keyboard shortcuts must never fire while typing — use `isTypingEvent` /
  `escapeLeavesField` from `components/ui.tsx`.
- **Styling:** design tokens are CSS variables in `styles.css` (light + dark); the accent palette is derived at
  runtime from the theme. Reuse `Picker`, `confirmDialog`, `EmptyState`, `Skeleton`, chips/pills — don't add
  new UI libraries. No new npm dependencies without a strong reason.
- **MCP:** tools live in `mcp.go`; they call the REST API internally as the token's user, so permissions,
  activity, SSE and mails stay consistent. Tools address things by names (lane name, username, issue key).
  Update `docs/API.md` and the expected tool list in `mcp_test.go` when adding tools.

## Gotchas

- SQLite runs with `_txlock=immediate` and 8 connections: inside a transaction use the `tx` (querier), never
  `a.db`, or you can deadlock/stall.
- The frontend build is embedded at compile time (`backend/web/dist`, `//go:embed`). `make web` copies it there;
  in dev use Vite.
- Ranks are floats (midpoint insertion); `rebalance` renumbers when gaps get too small.
- Cookies on `localhost` are shared across ports — when running several local instances use different hostnames
  (`foo.localhost`).
- "Behind a reverse proxy" (admin → Sicherheit) only when a proxy really sets X-Forwarded-For; `SETUP_TOKEN` should be
  set for internet-facing installs.
- Long-lived SSE streams (`/api/projects/{key}/events`, `/api/me/events`) keep connections open: headless browser
  tooling must not wait for network idle.
- OIDC is tested against an in-process mock provider (`oidc_test.go`); real providers are documented in docs/oidc.md.
