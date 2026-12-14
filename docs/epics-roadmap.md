# Epics and roadmap

An **epic** collects issues into a larger piece of work, e.g. “Checkout relaunch” or “Customer portal”. It shows how
far its issues are, has a start and a target date, and appears on the **roadmap**, a timeline of all epics of the
project that can also be exported as a PDF. Epics are optional: a project without an epic type works as before.

## Epics

### Turning epics on

Under **Project settings → Issue types**, a project owner ticks **Epic** next to the type that should be the epic type
(for example a type “Epic” with the epic icon, added with “Add type”).

- A project has **at most one** epic type. Ticking another type moves the flag; **No epic type** turns epics off.
- The **default type cannot be the epic type** (and the epic type cannot become the default), so new issues are never
  epics by accident.
- Kanban asks before it changes anything: issues of that type **become epics**, which means they leave their open sprint (closed sprints stay as history) and
  no longer belong to another epic. If a different type was the epic type before, the issues in its epics lose their
  epic.
- A type whose issues are subtasks or have subtasks cannot become the epic type (an error says so). Turn those subtasks
  into issues of their own first, or pick another type.
- Turning epics off (or moving the flag, or deleting the epic type) makes the old epics normal issues again: their
  issues lose the epic, and start and target dates are removed. Kanban asks first here too.

**Epics from an import.** Older imports modelled epics as “Relates to” links. When you pick the epic type and issues
are linked to an issue of that type with “Relates to”, Kanban offers **Add linked issues to the epics?**. “Add them”
makes each such issue (top level, not yet in an epic) a member of the linked epic; the links stay. With several such
links, the oldest one wins. Current imports map epics directly, see [import.md](import.md#epics).

### What an epic is

An epic is an issue like any other (title, description, status, assignee, comments, attachments, history), with a few
rules:

- It **never runs in a sprint**, is **never a subtask**, has **no subtasks** and belongs to **no epic** itself.
- Only **top-level issues** join an epic, and each issue belongs to at most one. **Subtasks belong to their parent's
  epic** automatically; a subtask's panel shows that epic read only, with “via WEB-12”.
- **Start and target date** are only available on epics.
- Turning an issue into an epic (changing its type) drops its open sprint, parent and epic; Kanban asks first if there
  is something to drop. An issue with subtasks cannot become an epic.
- Changing an epic to another type asks first (if it has issues or dates): its issues lose the epic, and its dates are
  removed.
- Deleting an epic keeps its issues; they just no longer belong to an epic. An issue that becomes a subtask leaves its
  epic; a subtask that becomes an issue of its own keeps its parent's epic.

### Adding issues to an epic

From either side:

- **From the issue:** the **Epic** field in the issue panel (search by title or key; each epic shows “done/total”), or
  the Epic field in the “New issue” dialog. Choosing another epic moves the issue; “No epic” takes it out.
- **From the epic:** under **Issues in this epic**, **Add issue** searches the project's issues (issues of another
  epic are marked “in …” and move over), and **+ New issue in epic** creates a new issue right there (type a title,
  press Enter). The × next to an issue removes it from the epic.

Every change is recorded in the issue's history.

### Progress, dates and target version

The epic's panel shows its issues with status, priority and assignee, and a **progress bar**: “3 of 8 done · 2 in
progress” (done means in a done lane, in progress in any lane between the first and the done lanes). Drag the issues to
change their order (the same order as on the board and in the backlog), or pull one out of the list to take it out of
the epic. Instead of Sprint and Parent, an epic has:

- **Target version**: the version (release) the epic is meant for.
- **Start** and **Target date**: the period on the roadmap. The start cannot be after the target date. Type the date
  or pick it in the calendar (see [Date fields](board-backlog.md#date-fields)). Instead of a date, the start can be
  **from previous release** (see [Roadmap](#roadmap)).
- **Estimate**: not set directly; it shows the sum of its issues' estimates.

If an epic has no target date of its own but its target version has a release date, the roadmap uses that date.

![An epic in the side panel](screenshots/epic-panel.png)

### Board, backlog and filters

- Epics are **hidden on the board and in the backlog**, since they never run in a sprint; the roadmap is their place.
  **More → Show epics** in the filter bar lists them anyway (in the backlog, and on the board of projects without
  sprints). They cannot be dropped into a sprint. On a [support board](support.md) epics are the customers' tickets
  and are shown by default; the same switch hides them.
- Cards and backlog rows show a small **tag with the epic's title**.
- The **Epic** filter (next to the other filters, once the project has epics) shows the issues of one epic or
  **Without epic**. Subtasks count under their parent's epic. With **Show epics** on, the chosen epic is listed
  too.
- The **search** (<kbd>⌘/Ctrl</kbd>+<kbd>K</kbd>) shows each hit's epic (or, for a subtask, its parent), see
  [board-backlog.md](board-backlog.md#search).

## Roadmap

Open it with **Roadmap** in the sidebar or the shortcut <kbd>G</kbd> then <kbd>R</kbd>. Without epics (or without an
epic type) it still shows the releases on the timeline, so they can be planned and new ones added; the empty row
offers “New epic” (or, without an epic type, the way to the issue types for owners). With neither epics nor
releases, and on phones, the page explains how to start.

![Roadmap with epics, releases and the today line](screenshots/roadmap.png)

**What is shown.** One row per epic, with title and progress on the left and the timeline on the right:

- A **bar** from start to target date; its darker part is the progress (share of done issues). Done epics are green
  and marked ✓.
- A **milestone ◆** for an epic that has only a target date.
- An **open bar** for an epic that has only a start date (e.g. a [customer ticket](support.md)): from its start up
  to today, with a dotted open end and “open” instead of a date; the tooltip says “since …”. Its right edge sets a
  target date; the bar itself can't be moved. A done epic without target date ends on the day it was last changed.
- **Releases**: every version with a release date is a flag in the row above the epics, with a dashed line through the
  timeline (released versions are green).
- A red line marks **today**.

An epic needs a **date** to be placed on the timeline: a target date (its own or the release date of its target
version) or a start date. Epics without any wait in the tray **Epics without a date** below the timeline. Versions that are not
released and have no release date wait there too, as **Releases without a date** (◆ name): dragged onto the timeline
they get their release date (or click one to pick the date: keyboard, touch screens).

**Start from the previous release.** Instead of a start date of its own, an epic can tick **from previous release**
under its start date: it then starts the day after the release before its target version's (e.g. version 1.0 on
15 Jan, the epic aims at 2.0: it starts on 16 Jan), shown as “16/01/2027 (after 1.0)”. The start is not stored but
computed, so it moves along when that release moves. Without a target version with a date, or without an earlier
release (e.g. its version was deleted), the epic has no start: a milestone at its target date, or in the tray
without one. The computed start may also lie after the target date (a release moved); the epic is then shown as a
milestone too. Setting a start date of its own, also by dragging the bar or its left
edge, turns the option off.

**Titles in bars.** A title that fits goes into its bar with the progress (“3/8”). If it doesn't quite fit, but at least
60 % of it (and 12 characters) does, it is cut with “…” inside the bar and the progress moves next to the bar; the
tooltip has the whole title. Otherwise title and progress stand next to the bar. The PDF follows the same rule.

Hovering a bar (or focusing it with the keyboard) shows period, target date (and whether it comes from the version),
target version, progress, status and assignee; a click opens
the epic in the side panel.

**Filters** decide what the roadmap shows, on screen and in the PDF:

| Filter | Shows |
|---|---|
| **Status** | **Open only** (default) or **Open + done** |
| **Version** | one version, or epics without version (once the project has versions) |
| **With label** / **Without label** | epics with at least one of the chosen labels / with none of them (the epic's own labels; once the project has labels) |
| **Period** | **Automatic** (around the epics, default), **From now, 3/6/12 months** (moves along with the current month) or a **fixed period** (stays as it is). With a chosen period the timeline shows exactly those months and only the epics that reach into them; the tray stays |
| **Releases** | which release flags appear: all versions with a release date; with a version, label or hidden-epic filter only the versions of the epics shown, so a customer view doesn't show internal releases. Single releases can be switched on or off. The tray's releases without a date follow the same rule (one dragged out of the tray is switched on) |
| **Progress** | **shown** (default) or **hidden**: without it the bars have no darker part, and “3 of 8”, “3/8” and the tooltip's progress are gone, on screen, on the phone and in the PDF. For views meant for customers |

The eye at the right of an epic's row (on hover or keyboard focus, always on touch screens) **hides** that epic;
**n hidden** in the filter bar shows single ones or all of them again. **Reset** goes back to the default filters and
period; progress and the PDF options stay.

**Shareable view.** Filters, period, hidden epics, progress and the PDF options are part of the page's address. **Copy link**
copies it: whoever opens it (members of the project) sees the same view with today's data, e.g. one link “Roadmap for
customers” for the whole team. New epics show up there when they pass the filters; only what was hidden by hand stays
hidden. So for a customer view prefer **With label** (e.g. a label “customer”: only epics carrying it get through) over
hiding: a new internal epic then stays out by itself. Labels or versions deleted after the link was made are ignored.

**Zoom.** **Months**, **Quarters** or **Year**; the choice is remembered on the device. **Today** scrolls back to
today. To scroll sideways, grab an empty spot of the timeline with the mouse and drag (or use the scrollbar / a
swipe on touch screens).

**Edit.** So that nothing moves by accident, the roadmap opens locked: dragging and the clicks that create or date
releases work only after switching on **Edit** at the top (or <kbd>E</kbd>; members and owners, not in the phone
list, which has nothing to drag). It is off again the next time the roadmap is opened. Clicking an epic opens it in either state.

**Planning by drag & drop** (with **Edit** on and a mouse; on touch screens a swipe scrolls the timeline, and dates are
changed in the epic's panel):

| Drag | Changes |
|---|---|
| A bar | start and target date together |
| The left or right edge of a bar | the start or the target date |
| A milestone ◆ | the target date |
| An epic from the tray onto the timeline | gives it a target date (where you drop it) |
| A release without a date from the tray onto the timeline | gives the version its release date |
| A release flag | the version's release date |

While dragging, the new dates are shown next to the bar; <kbd>Esc</kbd> cancels. A target date that came from the
version becomes the epic's own once you drag it.

**Releases from the roadmap.** With **Edit** on, click an empty spot in the release row to create a **new release** there: enter a name
(the release date is filled in from the click and can be changed); it is a normal version with a release date. **New epic** (or <kbd>C</kbd>) opens the “New issue” dialog with
the epic type preselected.

**On a phone** the roadmap is a list instead of a timeline: epic cards grouped by the month of their target date, with
period, progress, status and version; running epics without target date come first, the epics without any date
at the end. Tap a card to open the epic;
dates are changed in the epic's panel. The filters are there too (hiding single epics only on larger screens); zoom,
Today and the legend are not.

<img src="screenshots/mobile-roadmap.png" alt="Roadmap on a phone" width="260">

**Viewers** see the roadmap read only (marked “Read-only access”, no **Edit**): no dragging, no new releases or epics. They can export the
PDF.

## Roadmap as PDF

**Export PDF** at the top of the roadmap (once the project has an epic) shows a **print preview** of what the roadmap
shows: its filters, period, hidden epics and release flags (see above; with the automatic period the months around the
epics shown, in the Releases layout around their releases and today). The preview's toolbar has the PDF's own options:

| Option | Meaning |
|---|---|
| **Title** | Heading of the document (default: “*Project* – Roadmap”) |
| **Layout** | **Timeline** (default): the epics as bars, as on the roadmap. **Releases**: a time axis with the releases, each with its epics (see below) |
| **Progress** | Only in the Timeline layout: progress in the bars, labelled as a percentage (customer version) or “3/8” (with Details, where the list also shows “3 of 8”). The same switch as **Progress** in the roadmap's filter bar |
| **Today line** | Marks today in red |
| **Details (list, issue keys, status)** | The internal version (off by default). In the Releases layout it is called **Issue keys** and adds only the keys before the epic titles |

They are part of the page's address too, so a copied link brings them along.

In the **Timeline** layout, without **Details** you get the **customer version**: only the timeline over the full
width, with epic titles and progress (unless it is hidden), but no issue keys, assignees or status. **Details** adds a
list of the epics with their keys and status next to the timeline. The PDF shows every epic with a target date whose bar
or milestone falls into the period (bars that reach beyond it are cut off at its edges, e.g. a February–June epic in a
January–March PDF); epics without target date are left out.

The **Releases** layout is meant for customers who think in releases: a time axis with every release (version with a
release date) whose flag is shown and that has epics shown, as a point at its date, and a card per release listing the
epics of that version, whatever their own dates, alternately above and below the axis. Each card is marked
**Released** (green, with the release date; versions marked as released), **Next release** (the first one not released
yet, framed) or **Planned** (with the month). In releases not out yet, done epics are grey with a ✓; a card lists up to
8 epics and counts the rest, and a layout taller than the page is scaled down to fit it. Epics without a release date (no version, or a version without date), including those without any date, are
listed in a card **Without release** past the end of the axis. Epics of a release whose flag is hidden, or that lies
outside the period, are left out. Each epic's dot has the colour of its first label (else the epic type's colour), and
the labels used form the legend.

![The PDF in the Releases layout](screenshots/roadmap-pdf.png)

Long periods are shown in quarters (more than 15 months) or years (more than 36 months).

**Print / save as PDF** opens the browser's **print dialog**: choose **Save as PDF** as the printer (and landscape, if
your browser doesn't pick it). The page is A4 landscape, with app logo, “as of” date and a legend (in the Releases layout the labels, if any). **Close** or
<kbd>Esc</kbd> goes back to the roadmap.

## API and MCP

Epics are issues with `epic_id`, `start_date` and `target_date`; the epic type is `is_epic` on the issue type. AI agents
set an issue's epic (`epic`, by key) and an epic's dates with `create_issue` / `update_issue`, filter `list_issues` by
`epic`, make a type the epic type with `update_issue_type` (`is_epic`, `adopt_links`) and set release dates with
`create_version` / `update_version`; `get_project` lists the epics with dates, target version and progress. Rules and
error codes: [API.md](API.md#epics).
