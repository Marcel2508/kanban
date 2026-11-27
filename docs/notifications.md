# In-app notifications

Besides emails there is a **bell** in the sidebar (in the header on mobile). The red counter shows unread notifications; the same counter appears in the browser tab, e.g. “(3) Kanban”.

## When is a notification sent?

The same events as for emails, to everyone involved except the person who made the change:

| Event | Who is notified |
|---|---|
| Issue assigned to you | the new assignee |
| Status change (lane) | watchers of the issue |
| New comment | watchers of the issue |
| @mention in a comment | the mentioned person (instead of “comment”, so nothing arrives twice) |
| GitLab events (when the integration is enabled) | watchers of the issue |

Watchers are the reporter, the assignee, commenters and mentioned people. The eye icon in the issue lets you start or stop watching yourself.

In-app notifications are always on. The “Email notifications” switch in the profile only affects emails.

## Usage

- Clicking the bell opens the list, grouped into **Today** and **Earlier**.
- Clicking an entry opens the issue and marks all unread entries for that issue as read.
- **Mark all as read** and **Unread only** at the top of the list.
- `Esc` or a click outside closes the list.
- New notifications appear immediately (live stream), also across several open tabs.

## Privacy & retention

- You only see your own notifications. If you lose access to a project, its notifications are hidden; if an issue is deleted, they disappear.
- Read notifications are deleted after 90 days, and at most the newest 500 are kept per person.

## API

| Method | Path | Description |
|---|---|---|
| GET | `/api/notifications?limit=50&before=<id>&unread=1` | `{unread, items[], has_more}`; `items`: `id, kind, issue_key, issue_title, project_key, actor_id, actor_name, detail, read, created_at` (newest first, `limit` max. 100) |
| POST | `/api/notifications/read` | `{"ids":[1,2]}` or `{"all":true}`; responds with `{unread}` |
| GET | `/api/me/events` | Server-Sent Events for the current user: `{"type":"notification"}` on every change |

`kind` is `assigned`, `status`, `comment`, `mention` or a newer type such as `gitlab_mr`. Clients should render unknown types generically.
