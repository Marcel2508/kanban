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

## Opening issues

A click on a card, a backlog row, a search hit, a notification or an issue key in text opens the issue in the **side
panel** over the current page.

- **Full screen:** the arrows in the panel header (or <kbd>F</kbd>) let the panel fill the page next to the sidebar,
  with the fields in a column on the right. The choice is remembered on this device until you switch back. On phones
  the panel always fills the screen.
- **New tab:** ⌘/Ctrl-click or middle-click opens the issue in a new tab, full screen over its project's board
  (closing it shows the board). The panel's “⋯” menu has *Open in new tab* as well.
- **Copy link:** the link button in the panel header copies the issue's address (`/i/WEB-12?full=1`); opened in a
  new tab, it shows the issue full screen.
- **Addresses:** `/i/WEB-12` opens an issue on its project's board, `/i/WEB-12?full=1` full screen. `/browse/WEB-12`
  (the address format of Jira) opens it full screen, so tools that link keys Jira-style point at Kanban.
- **Drag onto the open issue:** while an issue is open in the panel, drag a card from the board or a row from the
  backlog onto it (with the mouse). The sections that take it are outlined:
  - **Subtasks:** it becomes a subtask (also when it was a subtask of another issue: it moves here). Epics,
    issues with subtasks of their own and issues of other projects can't become subtasks.
  - **Links:** let go on one of the groups shown there (“Blocked by”, “Relates to” …) for that link type, anywhere
    else in the section for “relates to”. The type can be changed in the list afterwards.
  - **Issues in this epic** (the open issue is an epic): it joins the epic.

  Let go anywhere else on the panel and nothing changes.
- **Drag inside the open issue** (mouse, or a long press on touch screens):
  - **Subtasks** and an epic's **issues** can be put in another order. It is their order everywhere (the board and
    the backlog use the same one).
  - Pull a subtask **out of the list** to make it an issue of its own (after asking, as in the “⋯” menu); pull an
    issue out of an epic's list to take it out of the epic.
  - Drag a **link** onto another of its groups (“Blocked by”, “Relates to” …) to change its type.

### Right-click menu

A right-click on a board card, a backlog row or an issue in the panel's subtask and epic lists opens a menu:

- **Open in new tab**, **Copy** → *Link* (to the full-screen view) or *Key*
- **Move to top** / **Move to bottom** of its list as shown (filters apply): its lane, its sprint or the backlog, its
  parent's subtasks. Done issues listed at the end of the backlog don't move.
- **Status**, **Sprint**, **Assign to me**, **Assignee**, **Priority**, **Epic**, each showing the current value
- **Watch**, **Duplicate** (also with subtasks), **Delete** (asks first)

What an issue can't have is left out: no sprint or epic for subtasks and epics, no moving or sprint change in a
closed sprint. Viewers get the first group and *Watch*. Keyboard: on a focused card or row the context menu key (or
Shift+F10) opens it; ↑ ↓, → and ← into and out of a submenu, Enter, Esc. Shift + right-click shows the browser's
menu. Touch screens have no such menu (a long press drags there); the panel has every action.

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
| <kbd>F</kbd> | Open issue: full screen on or off |
| <kbd>⌘/Ctrl</kbd>+<kbd>Enter</kbd> | Send comment / save description |
| <kbd>Esc</kbd> | Close panel or dialog |

The editor has its own shortcuts, see [editor.md](editor.md).
