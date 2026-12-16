# API & MCP for AI agents

Kanban offers two interfaces for scripts and AI agents:

1. **MCP server** at `/mcp`. AI agents such as Claude Code, Claude Desktop, Cursor or VS Code use it directly as a tool source.
2. **REST API** at `/api`. This is the same API the web UI uses.

Both authenticate with a **personal API token**. A token always acts *as its owner*: it only sees the owner's projects and has the owner's role, so a viewer's token cannot change anything. Every change shows up in the history under the owner's name, triggers live updates and sends the usual notifications.

## Creating a token

*Profile → API tokens & AI agents → Create token.* The token (`kb_…`) is shown **only once**; only a hash is stored. Tokens can be revoked there at any time and can optionally expire. Tip: create a dedicated user for an agent (e.g. `claude-bot`) so the history shows at a glance what the agent changed.

Tokens cannot create other tokens; that is only possible in the web UI.

## Setting up MCP

Transport: **Streamable HTTP**, endpoint `https://<your-domain>/mcp`, header `Authorization: Bearer kb_…`.

**Claude Code**

```bash
claude mcp add --transport http kanban https://kanban.example.com/mcp \
  --header "Authorization: Bearer kb_YOUR_TOKEN"
```

**Claude Desktop / Cursor / other clients** (JSON configuration)

```json
{
  "mcpServers": {
    "kanban": {
      "type": "http",
      "url": "https://kanban.example.com/mcp",
      "headers": { "Authorization": "Bearer kb_YOUR_TOKEN" }
    }
  }
}
```

Clients that only support stdio can connect through `npx mcp-remote https://kanban.example.com/mcp --header "Authorization: Bearer kb_…"`.

### Tools

| Tool | Purpose |
|---|---|
| `whoami` | Current user and accessible projects with role |
| `list_projects` | All accessible projects (with `uses_sprints` and `support_board`) |
| `get_project` | Whether it uses sprints or is a support board, lanes (order, done flag, WIP limit), members, sprints, versions, labels, issue types (`is_epic` marks the epic type), estimation unit and, with an epic type, all epics (closed sprints included) with status, done flag, start/target date, target version and progress |
| `list_issues` | Issues of a project in rank order, including the estimate sum. Filters: `status`, `assignee` (`me`/`none`/username), `sprint` (`active`/`backlog`/name), `version` (name/`none`), `label` (name/`none`), `type` (name/`none`), `epic` (epic key/`none`; subtasks count with their parent, `none` leaves out the epics themselves), `priority`, `blocked`, `text`, `include_done`, `top_level`, `limit` |
| `get_issue` | Issue with description, subtasks, links, comments, attachments, watchers (`watching`: whether you watch it), GitLab merge requests and commits that reference it (`gitlab_refs`, only when there are any) and history; its epic (key + title), or for an epic its dates, progress and issues (`children`) |
| `search_issues` | Full-text search across all accessible projects; `epic` (key or `none`) narrows it to one epic's issues or to issues without epic, `limit` up to 100; hits add `project`, `epic_title` and, for description matches, `snippet`. Matches start a word, case is ignored (also umlauts) |
| `create_issue` | Create an issue or a subtask (`parent_key`); `type` by name (default: the project's default type; the epic type creates an epic); `labels` is a list of names, unknown ones are created; `epic` (key of an epic in the same project; not for subtasks or epics), `start_date`/`target_date` (`YYYY-MM-DD`, epics only) |
| `clone_issue` | Copy an issue (optionally with its subtasks) into the first lane, linked to the original |
| `update_issue` | Change fields, including `type`, `estimate`, `version`, `labels` (the complete new list of names; `[]` removes all), `epic` (key), `start_date`/`target_date` and `start_after_release` (epics: start the day after the previous release). `null` clears type, assignee, sprint, version, estimate, parent, epic or dates (`"none"` works for epic and dates too). A subtask detached with `parent_key: null` keeps its former parent's epic unless `epic` is passed |
| `rank_issue` | Change the order (`top`/`bottom`/`before`/`after`), optionally the status |
| `delete_issue` | Delete an issue permanently (marked as destructive); an epic's issues stay, without epic |
| `add_comment` | Markdown comment; `@username` notifies the user. `visibility: "external"` makes it a reply to the customer (customer tickets of [support boards](support.md)); default internal |
| `update_comment`, `delete_comment` | Edit a comment (author only) or delete it (author or project owner). Comment ids come from `get_issue` |
| `get_attachment` | Read an attachment: text files (up to 512 KB) as text, images (PNG, JPEG, GIF, WebP up to 5 MB) as an image the agent can look at |
| `create_download_link` | One-time download URL for saving an attachment to the agent's disk (see below) |
| `upload_attachment` | Attach a small or generated file inline: `text` (UTF-8) or `content_base64`, plus `filename` and optional `mime` |
| `create_upload_link` | One-time upload URL for files on the agent's disk (see below) |
| `delete_attachment` | Delete an attachment (uploader or project owner). Attachment ids come from `get_issue` |
| `link_issues`, `unlink_issues` | Add or remove links: `blocks`, `blocked_by`, `duplicates`, `relates`; also between projects (edit rights on `issue_key`, read access to `other_key`) |
| `watch_issue` | Watch an issue (`watch: false` stops watching); watchers are notified about comments and status changes |
| `list_notifications` | Your in-app notifications, newest first: `kind` (`assigned`, `mention`, `comment`, `status`), issue, who (`by`), `detail`, `read`; plus the `unread` count. `unread_only`, `limit` (1–100, default 30), `before` (an id, for paging; `has_more` says older ones exist) |
| `mark_notifications_read` | Mark notifications read: `ids` (from `list_notifications`) or `all: true`; returns the remaining `unread` count |
| `create_sprint`, `update_sprint`, `start_sprint`, `complete_sprint` | Sprint lifecycle: create (name, goal, dates), change name, goal or dates (`null` clears a date), start (one active sprint per project), complete (open issues to the backlog or a planned sprint) |
| `create_version`, `update_version` | Create, rename or release versions (release targets); `release_date` (`YYYY-MM-DD`, `null` clears it in `update_version`) places the version as a release on the roadmap |
| `create_label`, `update_label`, `delete_label` | Create a label (optional `color`), rename or recolour it (members), delete it everywhere (project owners). Colours: `blue`, `green`, `orange`, `purple`, `red`, `teal`, `pink`, `yellow`, `indigo`, `gray` |
| `create_issue_type`, `update_issue_type`, `delete_issue_type` | Configure the project's issue types (project owners): `name`, `icon` (`task`, `bug`, `story`, `feature`, `epic`, `improvement`, `question`, `chore`; guessed from the name when omitted), `color`, `position`, `is_default`, `is_epic` (the project's epic type; `update_issue_type` also takes `adopt_links`: "relates" links to its epics become epic membership). Deleting leaves its issues without type |

Not available as tools (web UI or REST API): project settings (lanes, members, sprints/estimates switch, GitLab), deleting sprints and versions, users, tokens and administration.

**Files on disk.** An agent with a shell (Claude Code, Cursor …) should not pass a file through the conversation just to move it. `create_upload_link` and `create_download_link` return a URL that is valid for 15 minutes, works once and acts as the token's owner (permissions are checked again on use). Transfer with plain curl, without a token:

```bash
curl -sS -F "file=@screenshot.png" -F "file=@log.txt" https://kanban.example.com/api/uploads/<link>
curl -sS -o report.pdf https://kanban.example.com/api/downloads/<link>
```

An upload responds with the stored attachments. Inline uploads through `upload_attachment` are limited by the MCP request size (32 MB of base64); both ways respect the server's upload limit.

Agents use **names instead of IDs**: the status by lane name (`"In Progress"`), people by username or `"me"`, issues and epics by key (`WEB-42`). For invalid values the error message lists the allowed ones or says what is wrong (e.g. “WEB-4 is not an epic”); rule violations of the REST API come back with their message and error code (e.g. `epic_sprint`, see [Epics](#epics)).

**Epics.** Issues in `list_issues`, `get_issue`, `search_issues` and `get_project`'s epics show `epic` (the key of their epic); epics show `is_epic`, `start_date`, `target_date` and `progress` (“3/8 issues done”); with `start_after_release` the `start_date` shown is the computed day. Making a type the epic type, adopting old “relates” links and turning epics off is `update_issue_type` (`is_epic`, `adopt_links`).

Technical details: JSON-RPC 2.0. Supported protocol versions: 2025-11-25, 2025-06-18, 2025-03-26 and 2024-11-05. The server answers with `application/json` (no server push stream; `GET /mcp` returns 405). Requests with a foreign `Origin` header get 403 (DNS rebinding protection); every public address (*Administration → General*) counts as our own. Links in results use the address the request came in on.

## REST API

All endpoints live under `/api` and accept JSON. With a token:

```bash
TOKEN=kb_…
curl -H "Authorization: Bearer $TOKEN" https://kanban.example.com/api/projects
curl -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
     -d '{"title":"New issue","priority":"high"}' \
     https://kanban.example.com/api/projects/WEB/issues
```

Errors are returned as `{"error":"<code>","message":"…"}` with a matching HTTP status (400, 401, 403, 404, 409, 413, 429).

### Sign-in and setup

| Method | Path | Description |
|---|---|---|
| GET · POST | `/setup` | Public: whether first-run setup is needed · create the first admin and project (only while no user exists; `setup_token` when `SETUP_TOKEN` is set) |
| POST | `/auth/login` · `/auth/logout` | Browser sign-in (`login`: username or e-mail, `password`; sets the session cookie) · sign-out |
| POST | `/auth/password/forgot` | "Forgot password": `email`; sends a reset link (valid 2 hours) when the address belongs to an account that may use a password. Same answer for every address; at most 3 requests per address and 10 per client in 10 minutes (429) |
| POST | `/auth/password/token` | Whom an invitation / reset link is for: `token` in the body; answers `purpose` (`invite`/`reset`), `name`, `email`, `customer`; 400 `token_invalid` |
| POST | `/auth/password/reset` | Redeem a link: `token`, `password`. Sets the password, ends all sessions, revokes API tokens and the account's other links, and signs in. Links also stop working when the account's e-mail or password changes or it is deactivated |
| GET | `/auth/oidc/config` · `/auth/oidc/start` · `/auth/oidc/callback` | Single sign-on (OIDC): whether it is enabled, whether password sign-in is allowed (`password_login`), "Forgot password?" works (`password_reset`: e-mail is set up) and, while SSO is on, existing accounts are linked by e-mail (`link_by_email`) · redirect to the provider · return from it |
| POST · GET | `/uploads/{link}` · `/downloads/{link}` | One-time upload/download links (see `upload-link` / `download-link` below); the link is the credential |
| GET | `/healthz` (no `/api` prefix) | Liveness check: `ok`, or 503 when the database is unreachable |

### Account and projects

| Method | Path | Description |
|---|---|---|
| GET | `/me` | Current user + projects |
| PATCH | `/me` | `name`, `lang`, `notify_email`, `default_project_id` (`clear_default_project: true` removes it), `done_days` (board without sprints: done lanes show the last N days, 0 = all, default 14) |
| POST | `/me/password` | Change your password: `current`, `new` (not for SSO-only accounts). While `must_change_password` is set (an admin set the password), `current` is not needed and `new` must differ (400 `password_unchanged`); until then every route but `GET`/`PATCH /me`, this one and sign-out answers 403 `password_change_required` |
| GET · POST · DELETE | `/me/tokens` · `/me/tokens/{id}` | List, create (`name`, `expires_in_days`) and revoke API tokens (browser session only) |
| GET | `/projects` | Accessible projects |
| POST | `/projects` | Create a project (admin): `key`, `name`, `description`, `use_sprints`, `is_support` (a support board, see below; not with `use_sprints`: 400 `support_no_sprints`) |
| GET | `/projects/{key}` | `project`, `lanes`, `members`, `sprints`, `versions`, `labels`, `issue_types`; for owners also `public_urls` (the addresses the project's links may use, the main one first); on support boards `customers` (with their `accounts`) |
| PATCH | `/projects/{key}` | Owner: `name`, `description`, `use_sprints`, `estimation` (`points`/`hours`/`none`), `base_url` (one of `public_urls` for links in emails and the GitLab webhook URL, `""` = main address; other values: 400 `unknown_url`), `is_support` (support board; switches sprints off, `use_sprints: true` on one is 400 `support_no_sprints`), `waiting_lane_id` (the "waiting for customer" lane, `null` = none; never a done lane: 400 `waiting_lane_done`) |
| DELETE | `/projects/{key}` | Delete a project with all its issues and attachments (admin) |
| POST · PATCH · DELETE | `/projects/{key}/lanes` · `/lanes/{id}` | Manage lanes (owner); delete with `?move_to=<laneId>`; `PUT /projects/{key}/lanes/order` reorders |
| PUT · DELETE | `/projects/{key}/members/{userId}` | Set member/role (`role`: owner, member, viewer) · remove |
| GET | `/events?project=KEY` | Server-Sent Events, one stream per client: personal events (`{"type":"notification"}`) and, with `project`, that project's live updates (`issue`, `issue_deleted`, `project`, `project_deleted`). 404 for a project you can't see; losing access while connected sends `project_deleted` and keeps the personal events |
| GET | `/projects/{key}/events` | Server-Sent Events for one project's live updates (older; prefer `/events`) |

### Issues

| Method | Path | Description |
|---|---|---|
| GET | `/projects/{key}/issues` | Issues (without closed sprints, except epics; `?include_closed=1` for all) |
| POST | `/projects/{key}/issues` | `title`, `description`, `lane_id`, `priority`, `assignee_id`, `sprint_id`, `parent_id`, `version_id`, `label_ids`, `type_id` (omitted: the project's default type; `null`: no type), `estimate`, `epic_id`, `start_date`, `target_date` (see [Epics](#epics)), `position` (`top`/`bottom`) |
| GET | `/issues/{KEY-n}` | Details incl. `subtasks`, `children` (an epic's issues, epics only), `comments`, `attachments`, `activities`, `watcher_ids` |
| PATCH | `/issues/{KEY-n}` | Any subset of the fields; `null` clears values. `label_ids` replaces the issue's labels |
| POST | `/issues/{KEY-n}/move` | Drag & drop: `lane_id`, `sprint_id`, `prev_id`, `next_id` |
| POST | `/issues/{KEY-n}/clone` | Copy into the first lane (`{"subtasks": true}` copies subtasks too). Copies title, description, type, priority, estimate, version, labels, sprint (unless closed), parent, epic and roadmap dates; not assignee, comments, attachments, links. Links the copy to the original (relates) |
| DELETE | `/issues/{KEY-n}` | Delete (including subtasks; an epic's issues stay, without epic) |
| POST · PATCH · DELETE | `/issues/{KEY-n}/comments` · `/comments/{id}` | Comments: `body`; on create `visibility` (`internal`, default, or `external`: a reply to the customer, customer tickets only, else 400 `not_customer_ticket`; files it links become visible to the customer). Comments carry `visibility` and `by_customer` |
| POST | `/issues/{KEY-n}/attachments` | `multipart/form-data`, field `file` (repeatable) |
| POST | `/attachments/{id}/download-link` | One-time download link: `{path, expires_at, filename, size}`. `GET {path}` then needs no token or cookie; valid 15 minutes, single use |
| POST | `/issues/{KEY-n}/upload-link` | One-time upload link: `{path, expires_at, max_upload_mb}`. `POST {path}` with `multipart/form-data` (field `file`) then needs no token or cookie; valid 15 minutes, single use |
| GET · DELETE | `/attachments/{id}` | Download · delete. `?inline=1` serves images, PDF, plain text, MP4/WebM/QuickTime video and common audio types inline (sandboxed, range requests for seeking); other types are always downloads |
| POST · DELETE | `/issues/{KEY-n}/watch` | Watch on/off: `{"watching": true\|false}` |
| GET | `/projects/{key}/links` | All issue links touching a project's issues, links to other projects with `foreign` (that end; `hidden` without access) |
| GET | `/projects/{key}/export` | The project as one ZIP file (`project.json` + `attachments/`), owners and admins; see [import.md](import.md#project-export--import-in-the-web-ui) |
| POST | `/admin/import` | Import a project file (multipart form: `file` = export ZIP or JSON bundle, `dry_run=1` reports only, `into` = key of a project holding an earlier import of it to update, else `key` for the new project, default the file's). People are matched by e-mail; unknown ones are created deactivated. Answers the import report plus `file_project` (`key`, `name`). Errors: `project_exists` and `not_imported` (409), `import_running` (409, one import at a time), `import_file`, `import_failed`, `too_large` (413) |
| POST · DELETE | `/issues/{KEY-n}/links` · `/links/{id}` | Add a link (`target_key`, `type`) · remove; see [links.md](links.md) |
| PATCH | `/links/{id}` | Change a link's type as seen from one of its issues: `issue_key`, `type` (`blocks`, `blocked_by`, `duplicates`, `duplicated_by`, `relates`); the same rights as adding it from that issue. One history entry per side (`link_changed`); 409 `link_exists` when the pair is already linked that way |
| GET | `/issues/{KEY-n}/refs` | GitLab merge requests and commits referencing the issue |
| GET | `/search?q=…&project=KEY&epic=KEY&limit=N` | Search (title, description or exact key; 2–200 characters, longer queries answer 400 `too_long`). The text must start a word ("the" finds "theme", not "whether"; a query starting with punctuation such as `#12` matches anywhere); case is ignored for every letter ("über" finds "Über"). `epic`: only issues of that epic, subtasks counted with their parent (`invalid_epic` if it is no epic, 404 if not visible), or `none` for issues without epic (epics excluded). `limit` 1–100, default 30. Each hit is an issue plus `project_name`, `status` (lane name), `status_tone` (`todo`/`active`/`done`), `type_name`/`type_icon`/`type_color`, `is_epic`, `assignee_name`, `epic_title` (for subtasks: the parent's epic) and, when only the description matched, `snippet` (about 120 characters around the match as plain text: Markdown markers removed, whitespace collapsed). |

### Support boards and customer portal

How it works: [support.md](support.md). Customer accounts (users with `customer_id`) reach only `/me` (GET, PATCH: `name`, `lang`, `notify_email`), `/me/password` and the portal routes; every other route answers 404 for them, and an API token of a customer account never authenticates. Team accounts get 404 from the portal routes.

| Method | Path | Description |
|---|---|---|
| GET · POST · PATCH | `/customers` · `/customers/{id}` | Customers (companies), admins: list (with active `accounts` and `projects`) · create · rename (`name`, 409 `customer_exists`) |
| GET · POST | `/customers/{id}/accounts` | A customer's accounts (`pending`: invited, no password yet) · invite one: `email`, `name`, `lang`, `project` (the board whose address the link uses); answers the account plus `invite_url` (the link, for the inviter to pass on) and `mailed` (false without SMTP: nothing was sent). Admins, and owners of *every* board the customer has access to (else 404). 409 `email_is_team` / `user_exists`, and for non-admins `email_team_domain` (an address of the team's single sign-on domain); 30 invitations per person in 10 minutes |
| POST | `/users/{id}/invite` | A new invitation link for an account without password (the old one stops working; 409 `account_active` once it has one): customer accounts for whoever manages the customer, team accounts for admins (409 `password_login_disabled` for single sign-on accounts, and for non-admin accounts while password sign-in is limited to admins); `project` and the answer as above; counts towards the same limit |
| POST · DELETE | `/projects/{key}/customers` · `/projects/{key}/customers/{customerId}` | Owner of a support board: create a customer with access (`name`; 409 `customer_exists`) or, admins only, give an existing one access (`customer_id`; else 403 `admin_only`) · remove the access. Both answer the board's customers (viewers get them without accounts) |
| PATCH | `/issues/{KEY-n}` | Also `customer_id` (epics of a support board only: 400 `customer_not_epic`, `customer_no_access`; 409 `customer_has_history` when the ticket holds replies or shared files of another customer, or another customer opened it; clears the contacts) and `contact_ids` (active accounts of that customer, else 400 `invalid_contact`). Details of a customer ticket carry `customer_id`, `customer_name` and `contacts` (viewers: without e-mail). Files the team links in the description of a customer ticket become visible to the customer (not those a customer linked) |
| PATCH | `/attachments/{id}` | `external`: show a file of a customer ticket to the customer, or not (editors) |
| GET | `/issues/{KEY-n}/portal` | The ticket exactly as its customer sees it (team, read only) |
| GET | `/portal/projects` | Customer accounts: the support boards of their customer (`key`, `name`) |
| GET | `/portal/tickets?state=open\|done\|all&project=KEY` | Their customer's tickets, latest activity first: `key`, `project_key`, `project_name`, `title`, `status` (lane name), `done`, `waiting`, `priority`, `reporter`, `created_at`, `updated_at` |
| GET | `/portal/tickets/{KEY-n}` | One ticket plus `description`, `replies` (`author`, `from_team`, `body`, `edited`), `files`, `can_reply` |
| POST | `/portal/projects/{key}/tickets` | Open a ticket: `title`, `description`, `priority` (20 per 10 minutes) |
| POST | `/portal/tickets/{KEY-n}/comments` | Reply: `body`. Leaves the "waiting for customer" lane, reopens a done ticket (409 `ticket_closed` after 30 days) |
| POST | `/portal/tickets/{KEY-n}/close` | "Problem solved": moves it to the first done lane (409 `no_done_lane`); an optional `reason` is saved as the customer's reply |
| POST · GET | `/portal/tickets/{KEY-n}/attachments` · `/portal/attachments/{id}` | Upload files (multipart `file`, visible to the customer) · download a file visible to the customer (`?inline=1` as for team downloads) |

Limits per customer account (429 `too_many_attempts`): 20 new tickets, 60 replies and "Problem solved" together, 30 uploads, each per 10 minutes.

### Epics

One issue type per project can be the epic type (`is_epic`). Its issues — epics — group other issues for the roadmap. Issues (lists and details) carry `epic_id` and `epic_key`, `start_date` and `target_date` (`YYYY-MM-DD`, epics only), `start_after_release` (epics) and, for epics, `child_count` / `child_done` (their issues, done ones by done lane). Rules, with their error codes (400 unless noted):

- Only top-level issues that are not epics have an `epic_id`; subtasks belong to their parent's epic (`subtask_epic`, also when `epic_id` and `parent_id` come in one request). An issue that becomes a subtask leaves its epic; a subtask that becomes top-level (`parent_id: null`) keeps its former parent's epic unless the request sets `epic_id`. The epic must be an epic of the same project (`invalid_epic`).
- Epics are never put into a sprint (`epic_sprint` for a `sprint_id` on create, update or move; a closed sprint an issue was in before it became an epic stays as history), never subtasks or parents (`epic_parent`) and never in an epic (`epic_nested`).
- Only epics have dates (`epic_dates`); the start date must not be after the target date (`date_order`). Other date formats than `YYYY-MM-DD` are refused (`validation`).
- `start_after_release` (boolean, epics only, `PATCH`): the epic starts the day after the latest release date before its version's; `start_date` stays `null` and clients compute the day from the project's versions (it moves along with the releases). Setting it clears `start_date`; a `start_date` of its own turns it off. Creating an issue ignores it (set it with `PATCH`). `true` on a non-epic is refused with `epic_dates`. Recorded in the activity log as the field `start_after_release` (`on` / empty).
- A type whose issues are or have subtasks cannot become the epic type (409 `epic_type_conflict`); otherwise its issues leave their open sprint and epic. These bulk changes are recorded in each issue's history. Changing an issue's type to the epic type takes it out of its open sprint, parent and epic (refused with `epic_parent` if it has subtasks); changing it away takes its issues out of it and drops its dates.
- Deleting an epic keeps its issues; they leave the epic (recorded in their history).

Epics are always listed, also when they kept a closed sprint (other issues of closed sprints only with `?include_closed=1`). Changes are recorded in the activity log as the fields `epic`, `start_date` and `target_date`. The roadmap's releases are the versions with a `release_date`; an epic without `target_date` is placed at its version's release date. How epics and the roadmap work in the UI: [epics-roadmap.md](epics-roadmap.md).

### Sprints and versions

| Method | Path | Description |
|---|---|---|
| POST · PATCH · DELETE | `/projects/{key}/sprints` · `/sprints/{id}` | `name`, `goal`, `start_date`, `end_date` |
| POST | `/sprints/{id}/start` · `/sprints/{id}/complete` | Start (`start_date`, `end_date`) · complete (`move_to`: sprint ID or `null`) |
| POST · PATCH · DELETE | `/projects/{key}/versions` · `/versions/{id}` | Versions: `name`, `description`, `release_date`, `released` (delete: owner only) |
| POST · PATCH · DELETE | `/projects/{key}/labels` · `/labels/{id}` | Labels: `name` (unique per project, max 40), `color` (`blue`, `green`, `orange`, `purple`, `red`, `teal`, `pink`, `yellow`, `indigo`, `gray`; default: next in that order). Delete: owner only, removes the label from all issues |
| POST · PATCH · DELETE | `/projects/{key}/issue-types` · `/issue-types/{id}` | Issue types (owner only): `name` (unique per project, max 30), `icon` (`task`, `bug`, `story`, `feature`, `epic`, `improvement`, `question`, `chore`), `color` (label colours), `position`, `is_default` (exactly one type is the default for new issues), `is_epic` (at most one epic type, never the default: `epic_default`; `PATCH` with `adopt_links: true` also turns "relates" links between its epics and top-level issues without epic into epic membership). Deleting a type leaves its issues without type (deleting or unflagging the epic type takes the issues out of its epics). New projects start with Task/Aufgabe, Bug and Story |

### Notifications and integrations

| Method | Path | Description |
|---|---|---|
| GET | `/notifications` | In-app notifications, newest first: `{unread, items, has_more}` (`?unread=1`, `?before=<id>`, `?limit=` 1–100, default 50) |
| POST | `/notifications/read` | Mark as read: `{"ids":[…]}` (up to 500) or `{"all":true}`; returns `{unread}` |
| GET | `/me/events` | Per-user Server-Sent Events (new notifications; older, prefer `/events`) |
| GET · PUT | `/projects/{key}/gitlab` | GitLab integration settings (read: members, without the secret's prefix; write: owner) |
| POST | `/projects/{key}/gitlab/secret` | Generate a new webhook secret (owner; returned once) |
| POST | `/webhooks/gitlab/{key}` | GitLab webhook receiver (authenticated with `X-Gitlab-Token`) |

### Administration

| Method | Path | Description |
|---|---|---|
| GET · POST · PATCH · DELETE | `/users` · `/users/{id}` | Manage users (admin; project owners may list team accounts). Users carry `customer_id` and `customer_name` for customer accounts (never admins: 400 `customer_account`), `invited` (no password chosen yet), `sso_only` and `must_change_password`. POST: `access` = `password` (default; `password`, optional `must_change_password`), `invite` (answers `invite_url` and `mailed` too; the link is valid 14 days) or `sso` (single sign-on only; 400 `sso_disabled` without SSO, `sso_link_disabled` without linking by e-mail); while password sign-in is limited to admins, other accounts can only be `sso` (403 `password_login_disabled`). PATCH with `password` may set `must_change_password` (team accounts that may use a password, not yourself); it ends the account's sessions, API tokens and open invitation / reset links. DELETE anonymizes the account: sign-in, tokens, memberships and assignments are removed, the name stays in comments and history (a customer account's name becomes "Former customer") |
| POST | `/users/{id}/password-reset` | A password reset link (admin) for an active account with a password: `{url, mailed}`, valid 2 hours and once, e-mailed when e-mail is set up; the current password works until it is used. Optional `project` picks the board address for the link (as for invitations). 409 `no_password_yet` (send an invitation instead) / `account_inactive` / `password_login_disabled` (single sign-on account, or a non-admin account while password sign-in is limited to admins); counts towards the invitation limit (429) |
| GET | `/users/{id}/projects` | A user's project memberships (admin) |
| GET · PUT | `/admin/settings/general` | Public address (`app_url`), further addresses (`extra_urls`, a list of origins, at most 20), `max_upload_mb` |
| GET · PUT | `/admin/settings/email` | SMTP (`host`, `port`, `security`, `user`, `from`, write-only `password`, `password_remove`) and `digest_minutes` (bundling window for notification emails, 0 = off, default 5) |
| GET | `/admin/smtp` | Effective SMTP status: `configured`, host, port, sender, encryption, user, `app_url` |
| GET · PUT | `/admin/settings/sso` | OIDC (`enabled`, `issuer`, `client_id`, write-only `client_secret`, …); `redirect_uris` lists the redirect URI of every public address |
| POST | `/admin/settings/sso/test` | Run OIDC discovery against `issuer` |
| GET · PUT | `/admin/settings/security` | `trust_proxy` (reverse proxy) |
| POST | `/admin/test-email` | Send a test email with the saved SMTP settings (`to`, default: your own address) |
| GET | `/theme` · `/theme/logo` | Public: app name, accent color, logo |
| GET | `/manifest.webmanifest` (no `/api` prefix) | Public: web app manifest for “Add to Home Screen” |
| PUT · POST · DELETE | `/admin/theme` · `/admin/theme/logo` | Set app name/accent color · upload/remove the logo |

Priorities: `highest`, `high`, `medium`, `low`, `lowest`. Estimate (`estimate`): a number from 0 to 9999 or `null`; the unit is set per project (story points or hours).

Without a token (browser session cookie), state-changing requests also require the `X-Requested-With` header as CSRF protection. Bearer-token requests don't need it.
