# Importing from Jira

`kanban import jira` imports **one Jira project per run** through the REST API: Jira Cloud (API v3) and Jira Server / Data Center (API v2).
It only reads; Jira stays unchanged. Common options such as `--into`, `--dry-run`, `--create-users` and `--status-map` apply to all sources
(see `kanban import --help` and [import.md](import.md)).

## 1. Create credentials

**Jira Cloud** (`https://company.atlassian.net`)
1. <https://id.atlassian.com/manage-profile/security/api-tokens> → *Create API token*.
2. Pass the **account's email address** (`--email`) and the token to the import. Authentication uses Basic auth with email and token.

**Jira Server / Data Center 8.14 or later**
1. Profile → *Personal Access Tokens* → *Create token*.
2. Do **not** pass `--email`; the token is sent as a bearer token.

**Older Jira Server (before 8.14, no personal access tokens)**
1. Pass your Jira **username** with `--user` and the **password** in `JIRA_TOKEN` (or `JIRA_PASSWORD`, or `--token-file`).
   Authentication uses Basic auth over the REST API, which every Jira Server version supports unless an admin disabled it.
2. After several failed sign-ins Jira demands a CAPTCHA and refuses REST sign-ins with 403: sign in once in the browser,
   then run the import again. If your Jira only allows SSO sign-in, ask an admin for a local account or a token.

**Permissions:** an ordinary account is enough: *Browse projects* in the project, plus permission to view attachments for
attachments. **Admin rights are not required.** Without admin rights, Jira may hide email addresses (see
[User mapping](#user-mapping-without-email-addresses)).

**Self-signed or internal certificate:** pass the CA certificate (PEM) with `--ca-file /data/jira-ca.pem`. You can get it with
`openssl s_client -showcerts -connect jira.company.com:443 </dev/null`. Plain `http://` works too, but then the password
travels unencrypted.

Preferably **don't** put the token or password on the command line (it would end up in the shell history); use the environment
variable `JIRA_TOKEN` or `--token-file` instead.

## 2. Check first, then import

```bash
# Jira Cloud – inside the Docker container
docker compose exec -e JIRA_TOKEN=… kanban kanban import jira \
  --url https://company.atlassian.net --email me@company.com --project ABC --dry-run

# Jira Server / Data Center – with a token file, into an existing project
docker compose exec kanban kanban import jira \
  --url https://jira.company.com --token-file /data/jira.token --project OPS --into OPS --dry-run

# old Jira Server – username and password (asked for without echo, kept out of the shell history)
read -rs JIRA_TOKEN && export JIRA_TOKEN
docker compose exec -e JIRA_TOKEN="$JIRA_TOKEN" kanban kanban import jira \
  --url https://jira.company.com --user jdoe --project OPS --dry-run
```

`--dry-run` shows what would happen: status mapping, matched and missing users, number of issues, comments and attachments, and warnings.
If everything looks right, run the same command without `--dry-run`. A second run updates instead of duplicating.

### Jira-specific options

| Option | Meaning |
|---|---|
| `--url` | Address of the Jira instance (for Server including the context path if any, e.g. `https://company.com/jira`) |
| `--email` | Cloud only: email of the account that owns the API token |
| `--user` | Server/DC: username for sign-in with a password (versions without personal access tokens) |
| `--token`, `--token-file`, `JIRA_TOKEN` | API token (Cloud), personal access token (Server/DC) or, with `--user`, the password (also `JIRA_PASSWORD`) |
| `--ca-file` | PEM file with additional trusted CA certificates (self-signed / internal certificate) |
| `--project` | Jira project key, e.g. `ABC` (required) |
| `--jql` | Additional filter, e.g. `--jql 'statusCategory != Done'` (combined with the project using AND) |
| `--since` | Only issues updated since `YYYY-MM-DD` – handy for a follow-up import |
| `--api` | `auto` (default: Cloud → v3, Server → v2), `2` or `3` |

## What is imported

| Jira | Kanban |
|---|---|
| Project (key, name, description) | Project; issue numbers stay the same (`ABC-123` → `ABC-123`) |
| Statuses of all issue types | Lanes, ordered by category (*To Do* → *In Progress* → *Done*); the done category becomes a done lane |
| Summary, description | Title, description as Markdown (Cloud: Atlassian Document Format, Server: wiki markup – both converted) |
| Priority | Highest/Blocker/Critical → Critical, High/Major → High, Medium → Medium, Low/Minor → Low, Lowest/Trivial → Lowest (German names too; renamed priorities by their default position 1–5) |
| Assignee, reporter | Assignee, reporter (matched by email, otherwise username) |
| Sub-tasks | Subtasks (without an issue type of their own) |
| Epic issue type (hierarchy level 1 on Cloud, the type named “Epic” on Server/DC, or the type of an issue an *Epic Link* points to) | The project's **epic type** |
| Epics | Epics; the epic's *Start date* becomes its start date and its *due date* its target date. Without them, Advanced Roadmaps' *Target start* / *Target end* are used. The fields are found by name/type (also German “Startdatum”); dates on issues that are not epics are ignored |
| Children of an epic (*Parent* on Cloud, *Epic Link* on Server/DC and older Cloud projects) | **Members of the epic** |
| Other parents (not sub-tasks, not the epic type, e.g. an initiative above an epic) | “Relates to” link to the parent (Kanban has epics and one subtask level) |
| Sprints (active, future, closed) | Sprints with goal and dates; an issue lands in its active or next sprint |
| Fix versions | Versions; with several fix versions the first one counts |
| Story points | Estimate in story points. If no issue has story points: original estimate in hours (one unit per project, so with story points the hour estimates are dropped) |
| Rank (backlog order) | Order in backlog and board |
| Issue type (Bug, Story, Task, Epic …) | Issue type of the same name (created if missing, icon and colour guessed from the name) |
| Labels and components | Labels of the same name |
| @mentions (`[~jdoe]`) | `@username` of the mapped Kanban user |
| Comments | Comments with original author and time |
| Attachments | Attachments (downloaded). Images embedded in the text (`!screen.png!`) show inline, `[^file]` links point to the attachment |
| Links *Blocks*, *Duplicate*, *Relates* (and others) | blocks, duplicate of, relates to (only between imported issues) |
| Created/updated date | preserved |

**Not imported:** workflows and transition rules, custom fields (except sprint, story points, rank, epic link and the epic
start dates), worklogs,
watchers, votes, change history, permission schemes, dashboards and filters.

## Known limitations

- Sub-tasks whose parent issue is excluded by `--jql`/`--since` are imported as regular issues (with a warning).
- Epics: a Kanban project has one epic type. If several Jira types are epics (hierarchy level 1), the one named “Epic”
  (otherwise the first by name) becomes the epic type; the others are normal types and the children of their issues
  get “relates to” links. Epics below an epic and sub-tasks with an *Epic Link* of their own also become “relates to”
  links (sub-tasks follow their parent's epic). All of these are reported as warnings; see also
  [Epics](import.md#epics) for the rules in the target project.
- Children whose epic is excluded by `--jql`/`--since` keep their epic if an earlier run imported it (Cloud, *Parent*
  field); otherwise they are imported without epic, with a warning.
- Embedded images and files are linked to the imported attachment by file name; if the file is not an attachment of the
  issue (or `--no-attachments` is used), a reference “📎 filename” remains.
- Formatting without a Markdown equivalent (colors, underline, macros) is lost; the text is kept.
- When rate-limited or briefly unavailable (HTTP 429, 502, 503, 504), the import waits automatically (`Retry-After`) and retries.
- Credentials are only sent to the given Jira address; redirects to other hosts are rejected
  (exception: Cloud attachments served by Atlassian media services – then without credentials).

## User mapping without email addresses

People are matched by email first, then by username. Jira often hides email addresses: in Jira Cloud through the users'
privacy settings, in Jira Server through *email visibility* (“hidden” for everyone but admins; “masked” addresses like
`anna at company dot com` are understood). The import warns with a count.

1. Run with `--dry-run`: the report lists every person as matched, created or **unmapped**.
2. Map the unmapped ones with `--user-map` (Jira username, email or display name = Kanban username or email):

```bash
--user-map 'jdoe=john,Anna Schmidt=anna@company.com,m.mueller=marcel'
```

People who left (deactivated in Jira, or named `[X] Name`) are never created (an existing Kanban account is still
matched). Their comments keep their name; issues assigned to them stay unassigned (see [User mapping](import.md#user-mapping)).
To leave out anyone else, map them to `-`, e.g. `--user-map 'Old Account=-'`.

Alternatively create the Kanban users beforehand with the same usernames as in Jira. `--create-users` can only create people
whose email address is visible.

## Troubleshooting

| Message | Cause |
|---|---|
| `returned 401 … authentication failed` | Wrong URL, email, username, token or password; for Server/DC don't pass `--email` |
| `returned 403 … permission denied` | The account may not browse the project, or (with `--user`) Jira demands a CAPTCHA after failed sign-ins: sign in once in the browser |
| `x509: certificate signed by unknown authority` | Self-signed / internal certificate: pass `--ca-file` |
| `--user-map: no Kanban user …` | The right-hand side of `--user-map` must be an existing Kanban username or email |
| `attachment URL on foreign host … refused` | Only on Jira Cloud; on Server attachments are loaded from `--url` even if Jira's base URL setting differs |
| `returned 404 … not found` | Wrong project key or URL (context path on Server?) |
| `does not look like a Jira instance` | `--url` doesn't point to Jira (e.g. to Confluence or a login page) |
| `REST API v3 is only available on Jira Cloud` | Use `--api 2` or `auto` for Server/DC |
