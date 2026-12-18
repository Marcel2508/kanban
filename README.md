# Kanban

**A lean, self-hosted project and issue tracker** for teams that find Jira or OpenProject too heavy.
Board, backlog, sprints, issues with everything you need, and an interface that lets AI agents work along directly.
One container, one SQLite file, almost everything configurable in the admin menu.

License: [AGPL-3.0-or-later](LICENSE)

![Board with an active sprint](docs/screenshots/board.png)

---

## Features

**Plan & work**
- **Projects** with issue keys (`WEB-42`); everyone picks their default project.
- **Kanban board** with freely configurable lanes, done lanes and WIP limits. Drag & drop on board and backlog.
  Without sprints, finished issues leave the done lane after a while (per person: 3 days to all).
- **Backlog & sprints**, optional per project. The sprint header shows goal, remaining time and progress in issues and story points.
  Without sprints, the backlog is simply the prioritized list of all open issues.
- **Issues** in a side panel or **full screen** (also in a new tab with ⌘/Ctrl-click; drag cards onto the open issue to make them subtasks, links or epic issues; reorder subtasks and epic issues, pull them out, drag links to another type): **type** (Task, Bug, Story … configurable per project), status, assignee, priority, **labels**, estimate (story points or hours), version, sprint,
  **subtasks**, **links** (blocks / duplicate / relates, also to other projects; blocked issues show a lock), **attachments** (images, videos, audio, text and PDFs open in a built-in viewer),
  **comments with @mentions** (editable), issue keys like `WEB-12` in titles, descriptions and comments as links, **watching** and a complete **history**. Issues can be **duplicated** (optionally with subtasks), and a subtask
  can be turned into an issue of its own (both in the issue's “⋯” menu). A **right-click menu** on cards and rows opens, copies, moves to the top or bottom and changes status, sprint, assignee, priority and epic. The backlog shows subtasks indented under their parent
  (per issue or all at once); dragging a subtask out of its parent's block detaches it there, linked to its former parent.
- **Labels and issue types** per project: coloured labels (also created right in the issue) and types with their own icon,
  shown on cards and backlog rows; configured under *Project settings*.
- **Editor** with toolbar and preview: paste screenshots with Ctrl+V or drag & drop, **clickable checklists** (`- [ ]`), Markdown.
- **Versions** (release targets) with release date and “released” state.
- **Epics** (optional, one issue type per project): collect issues into a larger piece of work, with progress, target
  version and start (also “from the previous release”) / target date. Hidden on board and backlog unless shown; an epic filter finds their issues.
- **Roadmap**: the open epics on a timeline (months, quarters, year; done ones via the status filter) with release
  flags and a today line; plan by dragging bars, edges and releases (after switching on **Edit**, so nothing moves by
  accident), grab an empty spot to pan. On phones a list by
  month. Filters by status, version, labels and period, single epics hidden by hand; the view (and the PDF options) is a
  shareable link. **PDF export** of what the roadmap shows, as a timeline or by release, as a customer version or with
  details.
- **Search** (`⌘/Ctrl+K`) across all your projects: matches at the start of words in title and description, or the key;
  hits show type, status, assignee, epic and the matching text, and open over the page you are on.
- **Filters** by text, person, type, priority, version, label, epic, status (the backlog can also show done issues)
  and blocked / not estimated, **keyboard shortcuts** (`C` new issue, `/` filter,
  `G`→`B`/`L`/`S`/`R`, `?` overview). Shortcuts never fire while you are typing.
- **Date fields** with a calendar: type a date (`31/01/2027`, `2027-01-31`) or pick it.

**Collaboration**
- **Notifications** in the app (bell, live) and by email, on assignment, status change, comment and mention.
  Several changes in quick succession arrive as one email (HTML and plain text).
- **Live updates**: other people's changes appear immediately, without reloading.
- **Support boards & customer portal**: customers (companies) open tickets, follow them and reply in a simple portal
  of their own; the team works on them as epics with internal notes, replies to the customer, shared files, a
  "waiting for customer" column and e-mails to the customer's contacts.
- **Roles per project**: owner, member, viewer; plus global admins. People who leave can be deactivated or deleted;
  their name stays on comments and in the history.

**Integration & operations**
- **GitLab integration** (per project): `WEB-12` in an MR title, branch or commit links automatically.
  MR opened → “Review”, merged → “Done” (lanes configurable). MRs and commits appear in the issue.
- **SSO / OIDC** with any provider: Keycloak, Authelia, Authentik, GitLab, Google, Entra …
- **API & MCP for AI agents**: personal API tokens, REST API and an MCP server at `/mcp`.
  Claude Code, Claude Desktop, Cursor & co. work directly with issues, sprints, versions, labels, issue types and epics.
- **Import from Jira and OpenProject** (per project, repeatable) and JSON export/import on the command line for scripts.
- **Project export/import as one file** in the browser, for moving projects between instances: owners export, admins import with a dry run first.
- **Theming**: app name, accent color (contrast checked automatically) and logo.
- **English and German UI** (per user); **light and dark mode**: follows the system or is switched in the sidebar
  (stored per device).
- **Uses big screens**: on wide and ultra-wide monitors the board fills the width, the issue panel grows and shows its
  fields as a side rail, and the board makes room for it instead of being covered.
- **Made for phones too**: touch-friendly layout in portrait and landscape, tables become cards, and iOS doesn't zoom
  into text fields. Drag & drop works with a long press, every field can also be changed without dragging. Add it to
  the home screen and it opens full screen with its own icon, like an app.

## Screenshots

| | |
|---|---|
| ![Issue panel](docs/screenshots/issue-panel.png) **Issue panel**: type, labels, epic, fields, subtasks, links | ![Comments, attachments and GitLab](docs/screenshots/issue-comments.png) **Attachments, GitLab commits, comments with an image** |
| ![Backlog with sprint](docs/screenshots/backlog.png) **Backlog** with sprint planning via drag & drop, subtasks indented | ![Notifications](docs/screenshots/notifications.png) **Notifications**, live |
| ![Roadmap](docs/screenshots/roadmap.png) **Roadmap**: epics, releases and today on a timeline | ![Epic](docs/screenshots/epic-panel.png) **Epic** with progress, dates and its issues |
| ![Roadmap PDF by release](docs/screenshots/roadmap-pdf.png) **Roadmap PDF** by release, for customers | ![Support board](docs/screenshots/support-board.png) **Support board**: customer tickets and the work behind them |
| ![Customer ticket](docs/screenshots/customer-ticket.png) **Customer ticket**: customer, contacts, internal and external replies | ![Customer portal](docs/screenshots/portal-ticket.png) **Customer portal**: the customer's view of a ticket |
| ![Search](docs/screenshots/search.png) **Search** (`⌘/Ctrl+K`) with the matching text | ![Date picker](docs/screenshots/date-picker.png) **Date fields**: type or pick |
| ![Dark mode](docs/screenshots/board-dark.png) **Dark mode** | ![Custom theme](docs/screenshots/themed.png) **Theming**: own name, color and logo |
| ![Appearance](docs/screenshots/admin-appearance.png) **Administration → Appearance** | ![Sign-in and SSO](docs/screenshots/admin-sso.png) **Administration → Sign-in & SSO** |
| ![Attachment viewer](docs/screenshots/viewer.png) **Attachment viewer**: images, videos, audio, text | ![Sign-in](docs/screenshots/login.png) **Sign-in** |
| ![Issue types](docs/screenshots/settings-types.png) **Project settings → Issue types** | ![Labels](docs/screenshots/settings-labels.png) **Project settings → Labels** |
| <img src="docs/screenshots/mobile.png" alt="Board on a phone" width="260"> **Board on a phone** | <img src="docs/screenshots/mobile-issue.png" alt="Issue on a phone" width="260"> **Issue on a phone** |
| <img src="docs/screenshots/mobile-roadmap.png" alt="Roadmap on a phone" width="260"> **Roadmap on a phone**: epics by month | <img src="docs/screenshots/mobile-portal.png" alt="Customer portal on a phone" width="260"> **Customer portal on a phone** |

![Ultra-wide monitor](docs/screenshots/wide.png)
**Ultra-wide monitor (3440 × 1440)**: lanes fill the width, the board makes room for the issue panel, fields in a side rail.

---

## Installation (Docker Compose)

```bash
git clone https://github.com/Marcel2508/kanban.git && cd kanban
cp .env.example .env          # optional: set SETUP_TOKEN (recommended for internet-facing instances)
docker compose up -d --build
```

Then open `http://localhost:8080` and go through the **initial setup**: create the administrator and optionally the first project.
Everything else is configured afterwards in the admin menu.

Instead of building locally you can use the prebuilt image (linux/amd64 and arm64): in `docker-compose.yml` remove
`build: .` and set `image: ghcr.io/marcel2508/kanban:1.2.0` (a release; `:latest` follows the main branch), then run
`docker compose pull && docker compose up -d`. Without Docker, download the binary for Linux or macOS from the
[releases](https://github.com/Marcel2508/kanban/releases) and run `DATA_DIR=./data ./kanban`.

The container runs as a non-root user, with a read-only file system and without Linux capabilities.

## Configuration: almost everything in the admin menu

Only these remain environment variables:

| Variable | Purpose |
|---|---|
| `PORT` | Port on the host (Compose mapping; fixed to `8080` inside the container) |
| `SETUP_TOKEN` | Optional, **recommended for internet-facing instances**: must be entered during the initial setup so nobody else can take over a freshly started instance |
| `TZ` | Time zone (default `Europe/Berlin`) |

Everything else is set under **Administration** and takes effect immediately, without a restart:

| Tab | Settings |
|---|---|
| **General** | Public address (taken over automatically during setup), further addresses for [several domains](docs/configuration.md#several-domains), maximum file size |
| **Email** | SMTP server, port, encryption, credentials, sender, bundling of notification emails, test email |
| **Sign-in & SSO** | OIDC provider, client ID/secret, button label, account linking, admin group, password sign-in on/off, “Test connection” |
| **Security** | “Runs behind a reverse proxy” (for the login lockout); shows cookie and HSTS status |
| **Appearance** | App name, accent color, logo |

The tabs **Users** and **Projects** manage accounts (invitation link, password or SSO; reset links) and all projects of the instance (see [docs/users.md](docs/users.md)).

Passwords and secrets (SMTP, OIDC) are stored **encrypted** in the database. The key is the automatically created file
`secret.key` in the data directory. Details, precedence rules and migrating from older environment-variable setups: [docs/configuration.md](docs/configuration.md).

### Behind a reverse proxy

The container speaks HTTP on port 8080; your proxy (Caddy, Traefik, nginx) handles TLS.
Afterwards set the **public address** to `https://…` in the admin menu and enable “Runs behind a reverse proxy” under **Security**.
For live updates the proxy must not buffer Server-Sent Events. Kanban sends `X-Accel-Buffering: no`, which nginx
honours; other proxies may need buffering turned off for `/api/events` (and the older `/api/…/events`).
Prefer a proxy that speaks HTTP/2 to browsers: over HTTP/1.1 a browser opens at most 6 connections per host across
all tabs, and each open tab keeps one for live updates (hidden tabs close theirs).
The proxy should pass Kanban's `Cache-Control` headers through unchanged: files under `/assets/` carry a content
hash and are cached for good, everything else is revalidated on every load. After an update, tabs that were open
show “New version available” with a reload button (with their next request to the server).

### Backup

Everything lives in the `kanban-data` volume: database, attachments, logo **and `secret.key`**. Without `secret.key`, stored secrets
can no longer be decrypted and must be re-entered.

```bash
docker compose exec kanban sh -c 'cd /data && tar czf - .' > kanban-backup-$(date +%F).tgz
```

Single projects can also be exported as JSON (see below), e.g. to move them to another instance.

---

## Importing from Jira / OpenProject

Projects are imported **one at a time** with the `kanban import` subcommand, which ships in the same binary as the server:

```bash
# Check first: shows status → lane mapping, matched users, counts and warnings; saves nothing
docker compose exec -e JIRA_TOKEN=… kanban kanban import jira \
  --url https://company.atlassian.net --email me@company.com --project ABC --dry-run

docker compose exec -e OPENPROJECT_TOKEN=… kanban kanban import openproject \
  --url https://openproject.example.com --project website-relaunch --dry-run
```

Issues keep their numbers (`ABC-123` stays `ABC-123`), and sprints, versions, estimates, issue types, labels (Jira labels,
OpenProject categories), subtasks, comments, attachments and links are carried over. Users are matched by email or username; `--user-map` maps the rest by hand and `--create-users` creates missing ones. Imports can be repeated: a second run updates
instead of duplicating.

`kanban export json --project WEB --out web.json --with-attachments web-files` exports a project in the open JSON format that
`kanban import json` reads: for backups, migrations between instances, or your own import scripts (Trello, GitHub Issues, CSV …).

Details: [docs/import.md](docs/import.md), [docs/import-jira.md](docs/import-jira.md), [docs/import-openproject.md](docs/import-openproject.md).

## AI agents (MCP & API)

1. Create a token under **Profile → API tokens & AI agents**; it is shown only once.
2. Connect the agent, e.g. Claude Code:

```bash
claude mcp add --transport http kanban https://kanban.example.com/mcp --header "Authorization: Bearer kb_…"
```

The agent works with the permissions of its user. It can:
- read and search projects, issues and links
- create, change, duplicate, reorder and comment on issues; read, upload and delete attachments
- manage sprints, versions, labels and issue types

For agents, a dedicated user (e.g. `claude-bot`) is recommended so the history shows what the agent changed.
All tools, JSON configuration for other clients and the REST endpoints: [docs/API.md](docs/API.md).

## Security

- Without signing in, only the sign-in page, the initial setup (only while no user exists), the SSO callback, GitLab webhooks (with secret),
  one-time attachment links handed out to AI agents, the theme (name, colour, logo), the web app manifest, `/healthz` and the
  static frontend files are reachable. Everything else responds with 401.
- Permissions are checked per project on every access; other projects are not reachable, not even via IDs.
- Passwords are hashed with bcrypt; sessions use HttpOnly cookies (SameSite=Lax, Secure with https); CSRF protection via a header.
- Login lockout per IP and per account, with the same response time for known and unknown accounts.
- API tokens and webhook secrets are only stored as hashes; SMTP and OIDC secrets are encrypted (AES-256-GCM).
- Content Security Policy, HSTS (with https), `nosniff`, `X-Frame-Options`; attachments are served in a sandbox (except
  PDFs, which browsers can't show sandboxed).
- The test suite includes a dedicated security suite. Among other things it verifies that every route is classified and that nothing
  is reachable without signing in, from other projects, or as a viewer.

## CI/CD and releases

GitHub Actions (`.github/workflows/`) runs the backend and frontend tests on every push and pull request. A pull
request also checks that the Docker image builds; the main branch publishes it as `ghcr.io/marcel2508/kanban:latest`
(linux/amd64 and arm64). With the repository variable `SELF_HOSTED_RUNNER=true`, pushes and the owner's own pull
requests (tests, image, release binaries) run on a self-hosted runner with Docker and buildx; pull requests from forks
stay on GitHub-hosted runners with a read-only token (set "Require approval for all external contributors" under
Settings → Actions). A release is a pushed version tag:

```bash
git tag v1.2.0 && git push origin v1.2.0      # v1.2.0-rc.1 makes a pre-release
```

The tag's workflow runs the tests again, then publishes a GitHub release (commits since the previous tag, binaries for
Linux and macOS on amd64/arm64, `SHA256SUMS`) and the image `ghcr.io/marcel2508/kanban:1.2.0`. The version comes
from the tag: the app shows it (bottom of the sidebar), `kanban version` prints it. Builds between releases (`:latest`,
`make build`) show the last tag plus the commits since and the commit, as `git describe` writes it:
`v1.2.0-3-gabc1234`.

`.gitlab-ci.yml` does the same on a GitLab instance: tests, the image in the project's container registry (`:latest`
from the default branch, `:1.2.0` from tag `v1.2.0`) and, for version tags, a GitLab release with the binaries in
the generic package registry. The image build uses the runner's Docker
daemon: either the socket mounted into the jobs (`volumes = ["/var/run/docker.sock:/var/run/docker.sock"]` in
`config.toml`) or a `DOCKER_HOST` provided by the runner.

## Development

Requirements: Go ≥ 1.27, Node 22.12+ or 24.

```bash
make dev-backend    # API on :8080, data in ./data
make dev-frontend   # Vite on :5173, proxies /api and /mcp to :8080
make test           # Go tests (incl. security suite, -race) + Vitest
make build          # build the frontend, embed it, create bin/kanban
```

**Stack:**
- Backend: Go with the standard library router; SQLite via `modernc.org/sqlite`, without CGO.
- Frontend: React, TypeScript and Vite with TanStack Query.
- The built frontend is embedded into the Go binary.

Architecture, conventions and pitfalls for contributors (and AI agents) are described in [CLAUDE.md](CLAUDE.md).

### Further documentation

| Topic | File |
|---|---|
| Configuration & admin menu | [docs/configuration.md](docs/configuration.md) |
| Board, backlog, filters, search, date fields, shortcuts | [docs/board-backlog.md](docs/board-backlog.md) |
| REST API & MCP tools | [docs/API.md](docs/API.md) |
| Import & export | [docs/import.md](docs/import.md) |
| Import from Jira | [docs/import-jira.md](docs/import-jira.md) |
| Import from OpenProject | [docs/import-openproject.md](docs/import-openproject.md) |
| SSO / OIDC (Keycloak, Authelia, Authentik, GitLab …) | [docs/oidc.md](docs/oidc.md) |
| GitLab integration | [docs/gitlab.md](docs/gitlab.md) |
| Notifications | [docs/notifications.md](docs/notifications.md) |
| Labels and issue types | [docs/labels-types.md](docs/labels-types.md) |
| Epics, roadmap & PDF export | [docs/epics-roadmap.md](docs/epics-roadmap.md) |
| Support boards & customer portal | [docs/support.md](docs/support.md) |
| Issue links | [docs/links.md](docs/links.md) |
| Editor (images, checklists) | [docs/editor.md](docs/editor.md) |
| Attachments & viewer | [docs/attachments.md](docs/attachments.md) |
| Users, roles, deactivating & deleting | [docs/users.md](docs/users.md) |
| Theming | [docs/theming.md](docs/theming.md) |

## License

Kanban is free software licensed under the GNU Affero General Public License v3.0 or later (AGPL-3.0-or-later), see [LICENSE](LICENSE).
Copyright (C) 2026 Marcel Aust.

If you run a modified version as a network service, AGPL §13 requires you to offer its source code to your users; the in-app
“Source code” link points to this repository, so fork maintainers should point it to their own repository.
