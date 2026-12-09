# Labels and issue types

Both are set up per project under **Project settings** and show on board cards, backlog rows and in the issue panel.

## Issue types

The type says what kind of issue it is: Task, Bug, Story … It shows as a coloured icon in front of the key.

- New projects start with **Task, Bug and Story** (“Aufgabe” instead of “Task” when the person creating the project uses the German interface). Under *Project settings → Issue types* owners rename them, pick an icon
  (task, bug, story, feature, epic, improvement, question, chore) and a colour, add more and delete them.
- One type is the **default**: new issues get it automatically. Deleting a type leaves its issues without a type.
- An issue has exactly one type (or none). Change it with the first button below the title in the issue panel, or in the
  “New issue” dialog.
- One type can be the **epic type** (tick **Epic**; never the default type). Its issues are epics: they collect other
  issues and appear on the roadmap, see [epics-roadmap.md](epics-roadmap.md).

![Issue types in the project settings](screenshots/settings-types.png)

## Labels

Labels are coloured tags that group issues across status and version, e.g. “frontend”, “Customer X” or “payment”.
An issue can have any number of them.

- In the issue panel (or the “New issue” dialog), click the **Labels** field and tick labels. Typing a name that
  doesn't exist yet offers “Create label”, so new labels can be made on the spot.
- Under *Project settings → Labels* you rename labels, change their colour (ten colours) and see how many issues use
  each. Deleting a label removes it from all issues; the issues themselves stay.
- Members create, rename and recolour labels; only project owners delete them.

![Labels in the project settings](screenshots/settings-labels.png)

## Filtering

Board and backlog have a **Type** and a **Label** filter next to assignee, priority and version (“No type” / “No labels”
find issues without). Type and label changes are recorded in the issue's history, and **Duplicate** (in the issue's
“⋯” menu) copies both.

Imports carry types and labels over: Jira issue types, labels and components, OpenProject types and categories (see
[import.md](import.md)). AI agents set them by name, see [API.md](API.md).
