# Importing from OpenProject

`kanban import openproject` imports **one OpenProject project** into Kanban through API v3: work packages, comments, attachments,
relations, versions or sprints, statuses, priorities and estimates. For several projects, run the command once per project.
Common options are described in [import.md](import.md).

## 1. Create an API key

In OpenProject: **avatar (top right) → My account → Access tokens → API → “+ API token”**. Copy the key that is shown.

The user behind the key needs at least these permissions in the project:
- **View work packages** (including comments and attachments)
- **View members** and access to user profiles

The API only returns **email addresses** to an **administrator**. With an admin key, people are reliably matched to Kanban users by
email address. Without an email, matching falls back to the username; otherwise the field stays empty (the import shows a warning).

## 2. Test first, then import

Preferably pass the key via an environment variable or a file. Command-line arguments are visible to other users in the
process list.

```bash
# Dry run: shows mappings (statuses → lanes, people, counts) and warnings, changes nothing
docker compose exec -e OPENPROJECT_TOKEN=… kanban \
  kanban import openproject --url https://openproject.example.com --project website-relaunch --dry-run

# Import (new project; the key is derived from the identifier, e.g. website-relaunch → WR)
docker compose exec -e OPENPROJECT_TOKEN=… kanban \
  kanban import openproject --url https://openproject.example.com --project website-relaunch

# Import into an existing Kanban project
docker compose exec -e OPENPROJECT_TOKEN=… kanban \
  kanban import openproject --url https://openproject.example.com --project website-relaunch --into WEB
```

`--project` is the **identifier** from the project URL (`…/projects/website-relaunch/…`) or the numeric project ID.
Common options such as `--dry-run`, `--into`, `--create-users` and `--no-attachments` apply to all importers;
`kanban import --help` lists them.

### OpenProject options

| Option | Meaning |
|---|---|
| `--url` | Base URL of the OpenProject instance, also with a sub-path (`https://example.com/openproject`) |
| `--project` | Project identifier or ID (required) |
| `--token-file` | File containing the API key (alternative to `OPENPROJECT_TOKEN`) |
| `--token` | API key directly (not recommended, see above) |
| `--versions-as` | `auto` (default), `versions` or `sprints`, see below |
| `--include-closed` | Also import work packages in closed statuses (default `true`; `--include-closed=false` for open ones only) |
| `--since` | Only work packages updated since this date (`YYYY-MM-DD`) |

## What is imported?

| OpenProject | Kanban |
|---|---|
| Project (name, description) | Project; key derived from the identifier |
| Statuses (order, “closed”) | Lanes in workflow order: the default / “new”-like status first, closed statuses last (they become done lanes), OpenProject’s status order in between. Only statuses actually in use |
| Work package: subject, description | Issue with title and Markdown description. The number is preserved (`#1234` → `WR-1234`) as long as it is free in the target project |
| Type (Task, Bug, Epic, Phase, Milestone …) | Issue type of the same name (created if missing, icon and colour guessed from the name). The type named **Epic** (any case) becomes the project's **epic type** |
| Start / finish date of an epic | Start and target date of the epic (roadmap); dates of other work packages are not imported |
| Category | Label of the same name (created if missing) |
| Priority | Immediate/Urgent → Critical, High → High, Normal → Medium, Low → Low; unknown priorities by their position |
| Assignee (otherwise accountable) | Assignee |
| Author | Reporter |
| Parent work package | A child of an epic becomes a **member of the epic** (a top-level issue). Other children become subtasks, one level below the epic level: Epic → Feature → Task becomes epic, member and subtask. Deeper levels, and epics with a parent, are linked to their parent as “relates to” (with a warning) |
| Story points / estimated work | Estimate in story points, or in hours if the project doesn't use story points |
| Version | Version or sprint, see below |
| Comments | Comments with author and time. Pure field changes in the activity log are not imported |
| Attachments | Attachments (file, type, author) |
| Relations | blocks / blocked by → “blocks”; duplicates → “duplicate”; all others (follows, precedes, includes, part of, requires, relates) → “relates to” |
| @mentions and `#123` references in text | `@username` or `WR-123` |
| Created / updated | original timestamps |

**Not imported:** custom fields, time tracking (logged time), costs and budgets, wiki, forums, meetings,
documents, Gantt dependencies with lags, watchers and work package activity without comments.
Groups and placeholder users as assignees are left empty (with a warning).

## Versions or sprints?

OpenProject uses **versions** both for releases and, in the Backlogs module, as **sprints**. `--versions-as` controls the mapping:

- `auto` (default): if the project uses story points, versions **with a start and end date** become sprints and all others versions.
  The import mentions this in a warning. Without story points all versions stay versions.
- `versions`: all versions become Kanban versions. Closed versions count as released; the end date becomes the release date.
- `sprints`: all versions become sprints.

Sprint state: closed or already finished versions → closed; running → **active** (if they overlap, the most recently
started one; the others become planned); future → planned.

## Notes

- Epics follow Kanban's rules (one epic type per project, epics are never in a sprint, see
  [Epics](import.md#epics)). Work packages whose parent is not part of the import (e.g. excluded by `--since`) are
  imported without parent and without epic, with a warning.

- With many work packages the import takes a while: comments, attachments and relations are requested per work package
  (at most 4 requests in parallel). When rate-limited or briefly unavailable (HTTP 429, 502, 503, 504), the import waits automatically and retries.
- Attachments that OpenProject keeps in external storage (e.g. S3) are downloaded directly from there without the API key.
  The key is never sent to another server.
- Error messages: **401** = wrong or expired key; **403** = the user lacks permissions in the project;
  **404** = wrong project identifier, or the user is not a member.
