# Importing from Jira

`kanban import jira` imports **one Jira project per run** through the REST API: Jira Cloud (API v3) and Jira Server / Data Center (API v2).
It only reads; Jira stays unchanged. Common options such as `--into`, `--dry-run`, `--create-users` and `--status-map` apply to all sources
(see `kanban import --help` and [import.md](import.md)).

## 1. Create credentials

**Jira Cloud** (`https://company.atlassian.net`)
1. <https://id.atlassian.com/manage-profile/security/api-tokens> → *Create API token*.
2. Pass the **account's email address** (`--email`) and the token to the import. Authentication uses Basic auth with email and token.

**Jira Server / Data Center** (8.14 or later)
1. Profile → *Personal Access Tokens* → *Create token*.
2. Do **not** pass `--email`; the token is sent as a bearer token.

**Permissions:** the account needs *Browse projects* in the project, plus permission to view attachments for attachments.
Admin rights are not required.

Preferably **don't** put the token on the command line (it would end up in the shell history); use the environment variable `JIRA_TOKEN`
or `--token-file` instead.

## 2. Check first, then import

```bash
# Jira Cloud – inside the Docker container
docker compose exec -e JIRA_TOKEN=… kanban kanban import jira \
  --url https://company.atlassian.net --email me@company.com --project ABC --dry-run

# Jira Server / Data Center – with a token file, into an existing project
docker compose exec kanban kanban import jira \
  --url https://jira.company.com --token-file /data/jira.token --project OPS --into OPS --dry-run
```

`--dry-run` shows what would happen: status mapping, matched and missing users, number of issues, comments and attachments, and warnings.
If everything looks right, run the same command without `--dry-run`. A second run updates instead of duplicating.

### Jira-specific options

| Option | Meaning |
|---|---|
| `--url` | Address of the Jira instance (for Server including the context path if any, e.g. `https://company.com/jira`) |
| `--email` | Cloud only: email of the account that owns the API token |
| `--token`, `--token-file`, `JIRA_TOKEN` | API token (Cloud) or personal access token (Server/DC) |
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
| Priority | Highest/Blocker/Critical → Critical, High/Major → High, Medium → Medium, Low/Minor → Low, Lowest/Trivial → Lowest |
| Assignee, reporter | Assignee, reporter (matched by email, otherwise username) |
| Sub-tasks | Subtasks |
| Epics / parent issues (not sub-tasks) | “Relates to” link to the epic (Kanban has only one subtask level) |
| Sprints (active, future, closed) | Sprints with goal and dates; an issue lands in its active or next sprint |
| Fix versions | Versions; with several fix versions the first one counts |
| Story points | Estimate in story points; without story points: original estimate in hours |
| Rank (backlog order) | Order in backlog and board |
| Issue type (Bug, Story, Task, Epic …) | Issue type of the same name (created if missing) |
| Labels | Labels |
| Comments | Comments with original author and time |
| Attachments | Attachments (downloaded) |
| Links *Blocks*, *Duplicate*, *Relates* (and others) | blocks, duplicate of, relates to (only between imported issues) |
| Created/updated date | preserved |

**Not imported:** workflows and transition rules, custom fields (except sprint, story points, rank, epic link), worklogs,
watchers, components, votes, change history, permission schemes, dashboards and filters.

## Known limitations

- **Email addresses in Jira Cloud** are often hidden, depending on the users' privacy settings. Those users can only be matched by name;
  the import warns with a count. Workaround: create the users in Kanban beforehand with matching names, or use `--create-users` and
  merge the accounts later.
- Sub-tasks whose parent issue is excluded by `--jql`/`--since` are imported as regular issues (with a warning).
- Images in the description appear as a reference “📎 filename”; the file itself is in the issue's attachments.
- Formatting without a Markdown equivalent (colors, underline, macros) is lost; the text is kept.
- When rate-limited (HTTP 429/503), the import waits automatically (`Retry-After`) and retries.
- Credentials are only sent to the given Jira address; redirects to other hosts are rejected
  (exception: Cloud attachments served by Atlassian media services – then without credentials).

## Troubleshooting

| Message | Cause |
|---|---|
| `returned 401 … authentication failed` | Wrong URL, email or token; for Server/DC don't pass `--email` |
| `returned 403 … permission denied` | The account may not browse the project |
| `returned 404 … not found` | Wrong project key or URL (context path on Server?) |
| `does not look like a Jira instance` | `--url` doesn't point to Jira (e.g. to Confluence or a login page) |
| `REST API v3 is only available on Jira Cloud` | Use `--api 2` or `auto` for Server/DC |
