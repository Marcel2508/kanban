# GitLab integration

Optional, per project. Merge requests and commits are linked to issues automatically. If you want, issues move to another lane when a merge request is opened or merged.

## Setup

1. **Kanban:** *Project settings → Integrations → GitLab integration*.
   - Enable the integration and save.
   - Optionally choose the lanes for “MR opened → move issue to” (e.g. *Review*) and “MR merged → move issue to”
     (preset to the first done lane).
   - **Link commits** (on by default): commits mentioning an issue key show up on the issue. When off, push events
     are ignored.
   - Click “Generate secret”. The secret is shown **only once**.
2. **GitLab:** *Settings → Webhooks → Add new webhook*.
   - **URL:** the webhook URL shown in Kanban, `https://<kanban>/api/webhooks/gitlab/<KEY>`
     (derived from the project's address, by default the public address under *Administration → General*; it must
     be reachable from GitLab)
   - **Secret token:** the generated secret
   - **Trigger:** *Push events* and *Merge request events*
3. Use *Test → Push events* and check that “Last event” is updated in the settings.

Only project owners and admins can change the integration. Members and viewers see the settings read-only and only whether a secret is set.

## How issues are detected

The project's issue key (e.g. `WEB-12`, case-insensitive) is searched in:

| Event | Searched |
|---|---|
| Merge request | title, description, source branch (e.g. `feature/web-12-login`) |
| Push | every commit message (at most 100 commits per push) |

Only issues of **this** project are linked. Keys of other projects and `XWEB-12` are ignored. Several keys in one merge request link several issues (at most 25 per event).

## Automatic lane changes

| MR action | Effect |
|---|---|
| opened / reopened | issue → “MR opened” lane (if set) |
| merged | issue → “MR merged” lane (if set) |
| updated, closed | only the reference is updated, no lane change |

- A change appears in the issue history without a user and triggers live updates and notifications (sender “GitLab”).
- If the issue is already in the target lane, nothing happens, so redelivered webhooks are harmless.
- Pushes never move issues.

## In the issue

The issue panel shows under “GitLab”:
- **Merge requests** with state (open, merged, closed), `group/project!iid`, author and link
- **Commits** with short SHA, first line of the message and link

## Clickable keys in GitLab

Kanban answers Jira-style issue addresses: `https://<kanban>/browse/WEB-12` opens the issue full screen. A GitLab
integration that links issue keys to `<tracker URL>/browse/<KEY>` (such as GitLab's Jira integration, which can be set
for a whole group) can point at Kanban, so keys in commits, merge requests and comments become links to the issues.
This is only about the links: Kanban doesn't offer Jira's API, so for MRs and commits on the issue use the webhook
above. GitLab's Jira form asks for credentials anyway: enter any user name and token, and turn off its comments on
commit/merge request mentions and its transitions, which would call Jira's API on Kanban and fail (so does *Test
settings*). GitLab's default key pattern also matches words like `UTF-8`; to link only Kanban's keys, set its
*Jira issue regex* to your project keys, e.g. `(WEB|API)-\d+`.

## Security

- The webhook only accepts requests with a valid `X-Gitlab-Token`; session cookies are not enough.
- Unknown project, disabled integration and wrong secret all get the same response (401), so nobody can find out which projects exist.
- Failed attempts are rate-limited per IP (429).
- Only the SHA-256 hash of the secret is stored. Regenerating it invalidates the old secret immediately.
- Payloads over 1 MB are rejected (413).
- Links from GitLab are only stored if they start with `http(s)://`.

## API

| Method | Path | Permission |
|---|---|---|
| GET | `/api/projects/{key}/gitlab` | project member |
| PUT | `/api/projects/{key}/gitlab` | owner: `enabled`, `repo_url`, `open_lane_id`, `merged_lane_id`, `link_commits` (`null` = don't move) |
| POST | `/api/projects/{key}/gitlab/secret` | owner; returns `secret` once |
| GET | `/api/issues/{KEY-n}/refs` | read access to the issue |
| POST | `/api/webhooks/gitlab/{key}` | `X-Gitlab-Token` |
