# Issue links

Issues of the same project can be linked:

| Type | Meaning from the issue's point of view |
|---|---|
| **Blocked by** | This issue can only continue once the other one is done |
| **Blocks** | The other issue is waiting for this one |
| **Duplicate of** | This issue describes the same thing as the other one |
| **Has duplicate** | The other issue is a duplicate of this one |
| **Relates to** | Loose relation, in both directions |

**Usage:** in the issue panel under *Links* → “+ Link”, choose the type, then search the issue by key or title. The × on an entry removes the link (members and owners; viewers only see links).

**Blocked indicator:** an issue counts as blocked as long as at least one issue blocking it is not in a done lane. Blocked issues show a lock on the board card and in the backlog row (tooltip “Blocked by WR-3, WR-7”) and a notice in the panel. Adding and removing links is recorded in the history of both issues.

## API

| Method | Path | Description |
|---|---|---|
| GET | `/api/projects/{key}/links` | All links of the project: `id`, `type` (`blocks`, `duplicates`, `relates`), `source_key`, `target_key`, `source_id`, `target_id`, `created_at` |
| POST | `/api/issues/{KEY-n}/links` | `{target_key, type}`; `type`: `blocks`, `blocked_by`, `duplicates`, `duplicated_by`, `relates` (alternatively `direction: "incoming"`). Errors: 400 (same issue, other project), 409 `link_exists` |
| DELETE | `/api/links/{id}` | Remove a link |

Each link is stored once with a direction (`source` blocks/duplicates `target`); `blocked_by` and `duplicated_by` are reversed when created. Deleting an issue removes its links.

## MCP

- `get_issue` returns `links` (`type` from the issue's point of view, `key`, `title`, `status`) and `issue.blocked_by`.
- `list_issues` has the filter `blocked` (`true`/`false`) and returns `blocked_by` per issue.
- `link_issues {issue_key, type, other_key}` and `unlink_issues {issue_key, other_key, type?}`.
