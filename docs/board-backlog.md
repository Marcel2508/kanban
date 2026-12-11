# Board, backlog and search

## Board

The board shows one column per lane (configured under *Project settings → Lanes*, with done lanes and WIP limits).
Drag a card to another lane to change its status, or within a lane to change the order; on touch screens drag after a
long press, or change the status in the issue panel.

- **With sprints**, the board shows the **active sprint** only: its goal, end date, remaining days and progress in
  issues and story points. Without an active sprint it links to the backlog.
- **Without sprints**, the board shows all issues. Finished issues stay in the done lane for a while (default 14 days,
  per person under *Profile → Done lane on the board*: 3, 7, 14, 30, 90 days or all); “Show *n* older done issues”
  brings the rest back.
- A lane with more issues than its WIP limit is marked “WIP limit exceeded”.
- Cards show type, key, priority, labels, the epic, estimate, version, subtasks done, comments, attachments,
  a lock for blocked issues and the assignee.

## Backlog and sprints

The backlog lists every open issue in priority order; drag & drop sets the order. Projects with sprints (turned on in
*Project settings → General*) also show the sprints above it:

- **Create sprint**, then drag issues into it. **Start sprint** asks for name, goal, start and end; only one sprint
  runs at a time. **Complete sprint** says how many issues are done and moves the open ones to a planned sprint or
  back to the backlog.
- Adding an issue to the **running sprint** (by dragging, in the panel or in the “New issue”
  dialog) asks first, because it changes the sprint's
  scope.
- Each section ends with a quick-add row: type a title and press Enter (not in the running sprint).
- Epics are not listed (they never run in a sprint); **More → Show epics** lists them, see
  [epics-roadmap.md](epics-roadmap.md#board-backlog-and-filters).

**Subtasks** are listed under their parent, indented. The arrow in front of a parent shows or hides its subtasks;
**Show subtasks** / **Hide subtasks** at the top does it for all of them (remembered on the device). Dragging an
open parent moves it together with its subtasks. Dragging a subtask **out of its parent's block** turns it into an
issue of its own at the drop position: Kanban asks first, keeps the connection as a “Relates to” link, and the issue
keeps its parent's epic (and joins the sprint it was dropped into). The same is available in the issue's “⋯” menu as
**Turn into a separate issue**.

![Backlog with a sprint and subtasks](screenshots/backlog.png)

## Filters

Board and backlog share a filter bar: a text filter (title or key; <kbd>/</kbd> jumps into it, <kbd>Esc</kbd>
clears it), one-click avatars for the people in the project, and **Assignee** (also “Assigned to me”,
“Unassigned”), **Type**, **Priority**, **Version**, **Label** and, once the project has epics, **Epic** (an epic or
“Without epic”). **More** filters blocked or not estimated issues and can show the epics themselves.

The backlog also has a **Status** filter: **Open** (default: the backlog without done issues; sprints always show
all of theirs), **All incl. done**, **Done only** or a single lane. With done issues, issues of closed sprints are
listed too; they stay where they are and can't be dragged. In the backlog, filters also look at subtasks: a matching
subtask shows up under its parent.

“*n* of *m*” shows how many issues match, **Reset** clears all filters. Filters are kept per project and page for the
browser tab.

## Search

**Search** in the sidebar (on phones the magnifier in the header) or <kbd>⌘/Ctrl</kbd>+<kbd>K</kbd> searches all
projects you can see:

- It finds issues whose **title** or **description** contains the search term **at the start of a word** (“pay” finds
  “PayPal” and “payments”, “the” finds “theme” but not “whether”), and the exact **key** (`WEB-12`). Case is ignored
  for every letter, including umlauts (“über” finds “Über”). A term that starts with punctuation (`#12`, `.env`) may
  match anywhere. At least two characters.
- Each hit shows type, priority, title, status and assignee, below it the key and the epic (⚡) or, for subtasks, the
  parent (↳), and the project when the hits come from several projects. When only the description matches, a line of
  it is shown with the match highlighted.
- An exact key comes first, then the most recently updated issues (up to 30).
- <kbd>↑</kbd>/<kbd>↓</kbd> and <kbd>Enter</kbd> open a hit, <kbd>Esc</kbd> closes the search. A hit from the
  project you are in opens as the side panel **over the current page** (board, backlog, roadmap …; ✕ goes back);
  others open in their project.

![Search dialog](screenshots/search.png)

AI agents search with the MCP tool `search_issues` (also by epic), see [API.md](API.md).

## Date fields

Every date (sprint start and end, release date of a version, an epic's start and target date) uses the same field:

- **Type** the date, e.g. `31/01/2027` or `31.1.27` (day first, in both languages) or `2027-01-31`. While you type,
  the calendar follows; <kbd>Enter</kbd> or leaving the field saves it, an invalid date goes back to the old value.
- Or **pick** it in the calendar that opens on click (weeks start on Monday): **Today** and **Remove** at the bottom.
  With the keyboard, <kbd>↓</kbd> moves from the field into the calendar; the arrow keys move by day and week,
  <kbd>Page Up</kbd>/<kbd>Page Down</kbd> by month (with <kbd>Shift</kbd> by year), <kbd>Enter</kbd> picks,
  <kbd>Esc</kbd> closes.
- Days that are not allowed (e.g. a start after the target date) can't be picked.
- On touch screens a tap opens only the calendar, without the keyboard covering it.

![Calendar of an epic's target date](screenshots/date-picker.png)

## Keyboard shortcuts

<kbd>?</kbd> (or *Keyboard shortcuts* in the sidebar) shows the overview. Single-key shortcuts never fire while you are
typing in a field or while a dialog or menu is open.

| Shortcut | Action |
|---|---|
| <kbd>C</kbd> | New issue (on the roadmap: new epic) |
| <kbd>⌘/Ctrl</kbd>+<kbd>K</kbd> | Search |
| <kbd>/</kbd> | Focus the filter |
| <kbd>G</kbd> then <kbd>B</kbd> / <kbd>L</kbd> / <kbd>R</kbd> / <kbd>S</kbd> | Board / backlog / roadmap / project settings |
| <kbd>E</kbd> | Roadmap: switch editing on or off |
| <kbd>⌘/Ctrl</kbd>+<kbd>Enter</kbd> | Send comment / save description |
| <kbd>Esc</kbd> | Close panel or dialog |

The editor has its own shortcuts, see [editor.md](editor.md).
