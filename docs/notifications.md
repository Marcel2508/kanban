# In-app notifications

Besides emails there is a **bell** in the sidebar (in the header on mobile). The red counter shows unread notifications; the same counter appears in the browser tab, e.g. “(3) Kanban”.

## When is a notification sent?

The same events as for emails, to everyone involved except the person who made the change:

| Event | Who is notified |
|---|---|
| Issue assigned to you | the new assignee |
| Status change (lane) | watchers of the issue |
| New comment | watchers of the issue |
| @mention in a new comment | the mentioned person, if they are an active member of the project (instead of “comment”, so nothing arrives twice) |
| Issue moved by GitLab (merge request opened or merged, when the integration is enabled) | watchers of the issue, as a status change by “GitLab” |
| A customer opened a ticket on a [support board](support.md) | the board's team (everyone watches the new ticket) |

Customer accounts never get in-app notifications or these e-mails, not even when mentioned: they get their own
e-mails about their tickets, see [support.md](support.md#e-mails-to-customers).

Watchers are the reporter, the assignee, commenters and mentioned people (and whoever duplicates an issue, for the copy). The eye icon in the issue lets you start or stop watching yourself. Linked merge requests and commits notify nobody.

In-app notifications are always on. The “Email notifications” switch in the profile only affects emails.

## Email

People who keep “Email notifications” switched on in their profile also get the events by email (once SMTP is set up,
see [configuration.md](configuration.md)). So that busy issues don't fill the inbox, emails are **bundled**:

- The first event starts a window per person (default **5 minutes**, *Administration → Email → Bundle notifications*:
  off, 5, 15, 30 or 60 minutes). When it ends, one email summarises everything that happened, grouped by issue, with
  comment texts quoted and a link to each issue.
- Quoted comments keep their basic formatting (bold, italic, code, lists, links to http/https addresses); the
  plain-text version of the email shows them as written.
- A single event looks like a normal notification email.
- Links point to the project's address (*Project settings → General → Address for links*, when the board runs on
  [several domains](configuration.md#several-domains)), else to the public address.
- The bell in the app is not delayed; only emails are bundled.
- Pending emails are stored in the database, so a restart or update loses nothing. When they are sent, the profile
  switch and project access are checked again: who switched emails off or left the project in the meantime gets nothing.
- “Off” sends every email immediately, as before.

## Usage

- Clicking the bell opens the list, grouped into **Today** and **Earlier**.
- Clicking an entry opens the issue and marks the unread entries for that issue in the list as read.
- **Mark all as read** and **Unread only** at the top of the list.
- `Esc` or a click outside closes the list.
- New notifications appear immediately (live stream), also across several open tabs.

## Privacy & retention

- You only see your own notifications. If you lose access to a project, its notifications are hidden; if an issue is deleted, they disappear.
- Read notifications older than 90 days are deleted, and at most the newest 500 are kept per person.

## API

| Method | Path | Description |
|---|---|---|
| GET | `/api/notifications?limit=50&before=<id>&unread=1` | `{unread, items[], has_more}`; `items`: `id, kind, issue_key, issue_title, project_key, actor_id, actor_name, detail, read, created_at` (newest first, `limit` max. 100) |
| POST | `/api/notifications/read` | `{"ids":[1,2]}` or `{"all":true}`; responds with `{unread}` |
| GET | `/api/events` | Server-Sent Events for the current user: `{"type":"notification"}` on every change (with `?project=KEY` also that project's live updates; `/api/me/events` is the older personal-only stream) |

`kind` is `assigned`, `status`, `comment` or `mention` (GitLab lane changes arrive as `status`). Clients should render unknown kinds generically, as newer versions may add some.
