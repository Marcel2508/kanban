# Users and roles

## Roles

| Role | Can |
|---|---|
| **Admin** (global) | Everything: all projects, Administration (users, email, SSO, security, appearance) |
| **Owner** (per project) | Project settings, lanes, issue types (including the epic type), members, GitLab integration; deleting versions, labels and other people's comments and attachments; everything a member can |
| **Member** (per project) | Create, edit, duplicate, move, delete and comment on issues, upload attachments, plan and run sprints, plan epics on the roadmap, create and edit versions, create and rename labels |
| **Viewer** (per project) | Read only (they can still export the roadmap as a PDF) |

People only see projects they are a member of (admins see all). Other projects are not reachable, not even by ID.

**Customer accounts** (marked *External* in Administration → Users) belong to a customer of a
[support board](support.md) and only use the customer portal; they are never members or admins.

Epics, the roadmap and its PDF export are described in [epics-roadmap.md](epics-roadmap.md).

## Creating users

Admins create users under **Administration → Users** (name, username, email, password, language, admin flag) and can
give access to projects right away. Project owners add existing users to their project under **Project settings →
Members**.

Accounts can also be created automatically:
- **SSO / OIDC** creates an account on first sign-in, if enabled (see [oidc.md](oidc.md)).
- **Imports** with `--create-users` create accounts for people from Jira/OpenProject (see [import.md](import.md)).
  These accounts have **no password**: an admin sets one in the edit-user dialog, or the person signs in with SSO
  (accounts are linked by email if linking is enabled).
- **Project imports in the web UI** create such accounts **deactivated**; an admin activates them first.

Sign-in works with the email address or the username. **Forgot password?** on the sign-in page sends a link (valid
2 hours) to choose a new password. It doesn't work for accounts that only sign in with SSO, nor for team accounts
while password sign-in is switched off (admins keep it). A new password ends all sessions and revokes API tokens.

## Language

The interface is available in German and English. Before sign-in it follows the browser's language (German → DE,
anything else → EN); the **DE / EN** switch below the sign-in form overrides that on the device. Signed in, the
profile language applies: change it with the **DE / EN** switch at the bottom of the sidebar or under **Profile**. It
is also the language of notification emails. New accounts get the browser's language (setup, SSO) or the one the admin
picks.

## Deactivating

In the edit-user dialog, untick **Active**. The person is signed out immediately and can no longer sign in (also not
via SSO or API tokens). Everything stays as it is, the account just disappears from pickers and @mentions; tick
**Active** again to restore it. Use this for people who may come back.

## Deleting

**Delete user** in the edit-user dialog removes an account for good:

- Sign-in, password, SSO link, API tokens, sessions, project memberships, watches and notifications are removed.
- Issues assigned to the person become unassigned (recorded in each issue's history).
- Comments, attachments and history entries **keep the person's name**, so you can still see who wrote what.
- Email address and username become free again and can be used for a new account.

This cannot be undone. You cannot delete or deactivate your own account, and you cannot remove your own admin rights.

Via the API: `DELETE /api/users/{id}` (admins), see [API.md](API.md).
