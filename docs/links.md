# Issue links

Issues can be linked, also across projects:

| Type | Meaning from the issue's point of view |
|---|---|
| **Blocked by** | This issue can only continue once the other one is done |
| **Blocks** | The other issue is waiting for this one |
| **Duplicate of** | This issue describes the same thing as the other one |
| **Has duplicate** | The other issue is a duplicate of this one |
| **Relates to** | Loose relation, in both directions |

**Usage:** in the issue panel under *Links* → “+ Link”, choose the type, then search the issue by key or title. The list holds the issues of all projects you can see, this project's first; type the key prefix (`OPS-`) to narrow it to one project. The × on an entry removes the link (members and owners; viewers only see links). To change a link's type, drag it onto another group of the list (“Blocked by”, “Relates to” …); a link to an issue you cannot see stays as it is.

**Across projects:**

| | Rule |
|---|---|
| Create | Edit rights (member, owner) on the issue you link from, read access to the other issue |
| Remove | Edit rights in one of the two projects |
| See | Everyone who can see one of the two issues. A reader without access to the other project sees only its key with “No access” instead of the title, and whether it is open or done (so a blocked issue still shows as blocked); it does not open |

A link to another project's issue shows that project's name and the issue's status there; a click opens it on its project's board. Such an issue counts as done in its done lane or when it was left in a closed sprint, as on its own board, and its changes refresh the linked boards live. A project export (`kanban export json`) leaves links to other projects out.

**Blocked indicator:** an issue counts as blocked as long as at least one issue blocking it is not in a done lane. Blocked issues show a lock on the board card and in the backlog row (tooltip “Blocked by WR-3, WR-7”) and a notice in the panel. Adding and removing links is recorded in the history of both issues.

## API

| Method | Path | Description |
|---|---|---|
| GET | `/api/projects/{key}/links` | All links touching the project's issues: `id`, `type` (`blocks`, `duplicates`, `relates`), `source_key`, `target_key`, `source_id`, `target_id`, `created_at`; for a link to another project `foreign` describes that end: `id`, `key`, `project_key`, `project_name`, `title`, `status`, `status_tone` (`todo`, `active`, `done`), `done`. Without access to that project `foreign` is `{"hidden": true, "key": …, "done": …}` (no title, status or project name) and the end's id is `0` |
| POST | `/api/issues/{KEY-n}/links` | `{target_key, type}`; `type`: `blocks`, `blocked_by`, `duplicates`, `duplicated_by`, `relates` (alternatively `direction: "incoming"`). Errors: 400 (same issue, target not found or not visible), 403 (no edit rights on the issue), 409 `link_exists`. A link to another project's issue returns `foreign` |
| DELETE | `/api/links/{id}` | Remove a link (edit rights in one of the two projects) |

Each link is stored once with a direction (`source` blocks/duplicates `target`); `blocked_by` and `duplicated_by` are reversed when created. Deleting an issue removes its links.

## MCP

- `get_issue` returns `links` (`type` from the issue's point of view, `key`, `title`, `status`; `project` for another project's issue; `hidden: true` and `done` instead of title and status for one in a project you cannot see) and `issue.blocked_by`.
- `list_issues` has the filter `blocked` (`true`/`false`) and returns `blocked_by` per issue.
- `link_issues {issue_key, type, other_key}` (also across projects) and `unlink_issues {issue_key, other_key, type?}`.
