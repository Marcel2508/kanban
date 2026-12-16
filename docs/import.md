# Import & export

Kanban imports projects from **Jira** and **OpenProject**, and from any other tool via an open **JSON format**.
Imports run **per project** with the command `kanban import`, which ships in the same binary as the server.

```text
source (Jira, OpenProject, JSON)  ──►  intermediate format  ──►  Kanban database
```

| Source | Guide |
|---|---|
| Jira Cloud / Server / Data Center | [import-jira.md](import-jira.md) |
| OpenProject | [import-openproject.md](import-openproject.md) |
| JSON (your own scripts, another Kanban instance) | below |
| Another Kanban instance, in the browser | [Project export & import in the web UI](#project-export--import-in-the-web-ui) |

## Quick start (Docker)

```bash
# 1. Dry run: shows mappings and counts, saves nothing
docker compose exec kanban kanban import jira --url https://company.atlassian.net --email me@company.com --token … --project ABC --dry-run

# 2. Import
docker compose exec kanban kanban import jira --url https://company.atlassian.net --email me@company.com --token … --project ABC
```

The command runs inside the running container and uses the same database as the server; there is no need to stop the server.
If Kanban is open in a browser during the import, reload the page afterwards.

Without Docker: `DATA_DIR=/path/to/data ./kanban import …` (or `--data-dir`).

All commands:

```bash
kanban import --help                 # sources and common options
kanban import jira --help            # source-specific options
kanban export json --project WEB --out web.json --with-attachments web-files
kanban version
```

## Common options

| Option | Meaning |
|---|---|
| `--dry-run` | Read, map and validate everything, but **save nothing** (attachments are not downloaded, so size limits only show up in the real run). Shows the same report as a real import. |
| `--into KEY` | Import into an **existing project**. Without this option a new project is created. |
| `--key KEY` | Key for the new project (default: the source key, e.g. `ABC`). |
| `--create-users` | Create missing users (see below). |
| `--status-map 'A=Lane,B=Lane'` | Map source statuses to specific lanes, e.g. `'In Review=Review,Blocked=In Progress'`. |
| `--user-map 'a=b,…'` | Map people explicitly: source username, email or display name = Kanban username or email, e.g. `'jdoe=john,Anna Schmidt=anna@company.com'`. Wins over the automatic matching. `Name=-` skips a person (never matched or created). |
| `--no-attachments` | Don't import attachments. |
| `--as USER` | Who imports (shown in the history, and reporter of issues whose reporter is unmapped). Default: the first active admin. New projects require an admin; `--into` requires an admin or an owner of the project. |
| `--lang de\|en` | Language of the texts the import writes: default lanes and types of a new project, the “(imported)” / “(importiert)” comment prefix, “(untitled)” / “(ohne Titel)”, and the language of created users. Default: the language of the importing user (`--as`). |
| `--yes` | No confirmation prompt (for scripts). Without a terminal there is never a prompt. |
| `--json` | Print the report as JSON. |
| `--data-dir DIR` | Data directory (default: `$DATA_DIR` or `./data`). |

## What is imported

| Source | Kanban |
|---|---|
| Project (key, name, description) | Project. Sprints are enabled if the source has sprints. |
| Statuses in workflow order | Lanes in the same order; done statuses become done lanes. With `--into`, lanes with the same name are reused and missing ones are appended. |
| Issues | Title, description (as Markdown), status, priority, assignee, reporter, estimate, version, sprint, order, created and updated date |
| Issue numbers | **are preserved**: `ABC-123` stays `ABC-123`. If a number is already taken in the target project, the issue gets the next free number; if only the project key differs, the number stays and the key changes (`ABC-123` → `WEB-123`). Either way **references in descriptions and comments are rewritten**, and the report lists all changed keys. |
| Subtasks | Subtasks (one level). Deeper hierarchies become “relates to” links. |
| Epics | The source's epic type becomes the project's **epic type**, its issues become epics with their start / target date (roadmap), and the issues below an epic become **members of the epic** (not subtasks, not links). See [Epics](#epics). |
| Comments | with author and date |
| Attachments | downloaded and stored (the instance's upload limit applies); images embedded in text point to the new attachments |
| Links | blocks / duplicate / relates |
| Sprints, versions | with state and dates. Only one sprint can be active: if several are active, the most recently started stays active and the others are treated as closed. |
| Type | Issue type of the project, matched by name (case-insensitive); missing ones are created with an icon and colour guessed from the name. A new project gets only the source's types: the type list of a JSON file, or (Jira, OpenProject) the types its imported issues use; the first one becomes the default. Without any type information it gets the defaults Task/Aufgabe, Bug, Story. Jira sub-tasks get no type. |
| Labels | Labels of the project, matched by name; missing ones are created. |

Every imported issue gets a history entry “imported the issue (jira ABC-123)” with the source and its original key.

### Epics

A Kanban project has at most one epic type. Epics are never in a sprint, are never subtasks, have no
subtasks and belong to no epic; only top-level issues belong to an epic (subtasks follow their
parent's epic), and only epics carry a start and target date. The import applies these rules:

| Situation | Result |
|---|---|
| New project, or the target project has no epic type yet | the source's epic type becomes the epic type (with `--into`, an existing type of the same name is marked; the report says so). It never becomes the default type: an existing type of that name that is the target project's default, or whose issues are subtasks or have subtasks, stays a normal type (warning). |
| The target project's epic type has the same name (case-insensitive), or is the type an earlier run gave the source's epics (renamed since) | the source's epic type is mapped to it |
| The target project has an epic type with another name | the source's epic type is imported as a **normal type**; its issues are no epics and memberships become “relates to” links (warning). If you later make it the epic type, these links can be turned into membership (Kanban offers it when you pick the epic type, see [epics-roadmap.md](epics-roadmap.md#turning-epics-on); API: `adopt_links`). |
| Epic in an open sprint | imported without sprint (warning); a closed sprint is kept as history |
| Subtask of an epic | becomes a top-level issue of the epic (warning) |
| Epic below an epic, subtask with an epic of its own, “epic” that is not an epic | “relates to” link instead of membership (warning) |
| Epic not part of the import | the issue is imported without epic (warning), unless an earlier run imported the epic into the same project |
| Start date after the target date | the start date is dropped (warning); dates on issues that are not epics are ignored |

The report counts epics (“of them epics”, included in “Issues”) and epic memberships (“Epic members”) —
also in a dry run. When a re-run leaves issues that break these rules (for example because the source changed its
hierarchy), Kanban corrects them and lists each correction with the number of issues as a warning.

## User mapping

1. People from the source are matched to Kanban users by `--user-map`, then to the account an earlier run of the same
   source matched, then by **email address** (case-insensitive), otherwise by username.
2. With `--create-users`, missing people are **created**, as long as the source provides an email address. People who
   **left the source** are not created: deactivated accounts, and display names starting with `[X]` (a common convention
   for former staff in Jira). They are still matched if they already have a Kanban account. The report shows them as
   “unmapped (inactive in source)”.
   They have no password: they sign in via SSO (accounts are linked by email), or an admin sends an invitation or sets a
   password (Administration → Users).
3. Unmapped people:
   - The assignee stays empty.
   - The importing user (`--as`) becomes the reporter.
   - Comments are posted by the importing user and start with the author's name in bold and “(imported)” (in German: “(importiert)”, see `--lang`), so the
     author stays visible.

Mapped people who appear in the import (as assignee, reporter, or author of a comment or attachment) become members of
the project (role “member”). Existing roles are never changed.
`@mentions` in texts are rewritten to the Kanban username of the mapped person.

Tip: run `--dry-run` first. The report shows “matched”, “created” or “unmapped” for every person,
so you can create accounts or align email addresses beforehand.

## Importing again

An import can be **repeated any number of times**. Kanban remembers which source object belongs to which local object (table `import_map`).

| Object | Behavior on the second run |
|---|---|
| Issues | are **updated**: title, description, status, assignee, priority, estimate, sprint, version, type, labels, parent, epic membership, start / target date (a date the source no longer provides keeps its local value) |
| Comments, attachments, links | only **new** ones are added; nothing is duplicated |
| Project | a project created by an earlier run is reused automatically |

This makes the import suitable for a transition period in which both systems run in parallel. Note: changes to these fields in Kanban are overwritten with the source's state.

Types are matched **by name**, with one exception: if you renamed the epic type in Kanban after the first run, the
next run recognises it (the issues an earlier run imported with the source's epic type now have the project's epic
type) and maps the source's epic type to it, with a warning. The epics stay epics.

## Report

```text
Import from jira (https://company.atlassian.net) → ABC (new project)

                  created   updated   skipped
Lanes                   5         0         0
Users                   1         0         1
Sprints                 4         0         0
Versions                3         0         0
Issues                212         0         0
  of them epics         6         0         0
Epic members           58         0         2
Comments              530         0         0
Attachments            87         0         2
Links                  41         0         3

Users:
  Anna Schneider <anna@company.com>      matched → anna
  Ben Hoffmann <ben@company.com>         created → ben
  External contractor                    unmapped

Status → Lane:
  To Do                        → To Do
  In Review                    → Review
  Done                         → Done

Warnings (3):
  - ABC-17: attachment "video.mov" skipped: larger than 25 MB (upload limit)
  …
```

## Project export & import in the web UI

Moving a project to another instance needs no command line:

- **Export** (project owners and admins): *Project settings → General → Export project* downloads
  **one file**, `WEB-2026-12-02.kanban.zip`. It holds `project.json` (the JSON format below) and the
  attachment files under `attachments/`. It contains everything of the project, member e-mail
  addresses included, so treat it like a backup.
- **Import** (admins): *Administration → Projects → Import project*. Choose the file and the target:
  - **New project**: with the key from the file, or another one. A key that is already taken is
    refused: choose another one, or update. A second import of the same file under another key is
    a copy: the first import stays the project that updates go to.
  - **Update an existing project**: only a project that holds an earlier import of the same project
    (from the same instance). Its imported issues are overwritten by the file, new ones are added,
    nothing is duplicated. Any other project with issues is refused, as every issue would be added
    a second time.

  **Check** runs a dry run and shows what would happen (counts, people, changed keys, notes);
  **Import** then stores it. People are matched by **e-mail address** only; the report lists the
  existing accounts, which become members of the project (viewers of the exported project stay
  viewers, everyone else becomes a member; owners are appointed here). People this instance does not
  know are created **deactivated** and without password: activate them under *Administration →
  Users*, then they sign in with SSO, through an invitation link (**Send invitation** in the account) or with a
  password you set there. Issue numbers are kept where
  possible; a changed key is rewritten in all texts.

Not part of the file: history, watchers, notifications, GitLab settings, API tokens, and links to
issues of other projects. It is a copy in one direction, not a sync: when both instances keep
working on a project they drift apart, and a later update overwrites the fields of imported issues
on the target. Decide per project which instance leads. A project exported back to the instance it
came from is a new project there (its issues are that instance's own, not an earlier import).

Limits: the upload may have 4 GB, `project.json` 128 MB, each attachment the instance's upload limit
(larger ones are skipped with a note), and each file in the ZIP backs one attachment. One import runs
at a time. The upload is kept in the data directory while it is read, not in memory. The command line
reads the same ZIP: `kanban import json --file WEB-2026-12-02.kanban.zip`.

## JSON format (for scripts and migrations)

`kanban export json` writes a project in exactly the format `kanban import json` reads. Use it to:

- **move a project between Kanban instances** (including attachments with `--with-attachments`),
- **back up individual projects**,
- **import from any other tool**: a small script (Trello, GitHub Issues, CSV …) produces this JSON file.

```bash
kanban export json --project WEB --out web.json --with-attachments web-files
kanban import json --file web.json --create-users
```

All references inside the file use `external_id` (free-form strings, unique per kind).
Only `issues[].external_id` is required and every issue should have a `title` (an empty one becomes “(untitled)” / “(ohne Titel)”, see `--lang`);
everything else is optional.

```json
{
  "source": "trello",
  "source_url": "https://trello.com/b/abc123",
  "project": { "external_id": "board-1", "key": "WEB", "name": "Website", "use_sprints": false, "estimation": "points" },
  "users": [
    { "external_id": "u1", "name": "Anna Schneider", "email": "anna@company.com", "username": "anna", "active": true }
  ],
  "statuses": [
    { "external_id": "todo", "name": "To Do", "is_done": false, "position": 0 },
    { "external_id": "done", "name": "Done", "is_done": true, "position": 1 }
  ],
  "sprints": [
    { "external_id": "s1", "name": "Sprint 1", "goal": "", "state": "active", "start_date": "2026-11-01", "end_date": "2026-11-14" }
  ],
  "versions": [ { "external_id": "v1", "name": "1.0", "release_date": "2026-12-01", "released": false } ],
  "labels": [ { "name": "ui", "color": "teal" } ],
  "issue_types": [
    { "name": "Story", "icon": "story", "color": "green", "is_default": true },
    { "name": "Bug", "icon": "bug", "color": "red" },
    { "name": "Epic", "icon": "epic", "color": "purple", "is_epic": true }
  ],
  "issues": [
    {
      "external_id": "card-3", "key": "WEB-3", "number": 3,
      "title": "Relaunch", "status_id": "todo", "type": "Epic",
      "start_date": "2026-10-01", "target_date": "2026-12-15"
    },
    {
      "external_id": "card-17", "key": "WEB-17", "number": 17,
      "title": "Redesign the home page",
      "description": "Markdown allowed. Image: ![Draft](attachment:att-1)",
      "status_id": "todo", "priority": "high", "type": "Story",
      "assignee_id": "u1", "reporter_id": "u1",
      "parent_id": "", "epic_id": "card-3", "sprint_id": "s1", "version_id": "v1",
      "estimate": 5, "labels": ["ui"], "rank": 1,
      "created_at": "2026-10-01T09:00:00Z", "updated_at": "2026-10-05T12:00:00Z",
      "comments": [ { "external_id": "c1", "author_id": "u1", "author_name": "Anna", "body": "Looks good", "created_at": "2026-10-02T10:00:00Z" } ],
      "attachments": [ { "external_id": "att-1", "filename": "draft.png", "path": "files/draft.png" } ]
    }
  ],
  "links": [ { "type": "blocks", "source_id": "card-17", "target_id": "card-18" } ]
}
```

| Field | Values |
|---|---|
| `priority` | `highest`, `high`, `medium`, `low`, `lowest` (otherwise `medium`) |
| `sprints[].state` | `planned`, `active`, `closed` |
| `links[].type` | `blocks` (source blocks target), `duplicates`, `relates` |
| `project.estimation` | `points`, `hours`, `none` |
| Timestamps | RFC 3339 (`2026-10-01T09:00:00Z`); date fields `YYYY-MM-DD` |
| `attachments[].path` | relative to the JSON file, inside its folder: absolute paths, `../` and symlinks pointing outside are skipped with a warning (so keep `--with-attachments` below the JSON file's folder when exporting) |
| `attachment:<external_id>` | usable as a link target in descriptions/comments; rewritten to the stored attachment on import |
| `parent_id` | one level; deeper levels become “relates to” links; a subtask of an epic becomes a member of the epic |
| `issue_types[].is_epic` | marks the epic type (one per project, never the default); see [Epics](#epics) |
| `epic_id` | `external_id` of the epic this top-level issue belongs to (optional) |
| `start_date`, `target_date` | `YYYY-MM-DD`, start ≤ target; epics only (roadmap) |
| `start_after_release` | `true`: the epic starts the day after the release before its version's (then without `start_date`); epics only |
| `project.is_support`, `issues[].customer` | [support board](support.md) (sprints off) and the customer (company name) of a customer ticket, an epic: the import creates the customer if needed and gives it access. Customer accounts are not part of an export |
| `comments[].external`, `attachments[].external` | `true`: a reply to / from the customer, a file visible to the customer (customer tickets) |
| `comments[].from_customer` | `true`: written by a customer account (they are not exported) |
| `labels`, `issue_types` | optional definitions with colour / icon (`export json` writes them). Existing labels and types of the target project keep their configuration; `is_default` applies to new projects. Issues may also name labels and types that are not listed |
| colours | `blue`, `green`, `orange`, `purple`, `red`, `teal`, `pink`, `yellow`, `indigo`, `gray` |
| `issue_types[].icon` | `task`, `bug`, `story`, `feature`, `epic`, `improvement`, `question`, `chore` |

Important for repeated imports: `source`, `source_url` and the `external_id`s must stay the same on every run.

## Troubleshooting

| Problem | Solution |
|---|---|
| The project key already exists | import into that project with `--into KEY`, or choose another key with `--key NEW` |
| No active admin found | finish the initial setup in the browser first |
| Only admins may create new projects | use `--as` with an admin, or import as an owner with `--into` |
| Attachment skipped as “larger than … MB” | raise the upload limit under *Administration → General* and repeat the import (only missing attachments are downloaded) |
| People shown as “unmapped” | align the email addresses in Kanban or use `--create-users`, then import again |
| `database is locked` | a very rare conflict with the running server; simply repeat the command |
