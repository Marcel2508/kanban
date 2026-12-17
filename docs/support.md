# Support boards & customer portal

A **support board** is a project whose customers open tickets themselves, follow them and reply, in a
**customer portal** of their own. The team works on them on the normal board: customer tickets are epics,
and the work behind them runs in normal issues of the epic (with subtasks and estimates), which the customer
never sees.

![A support board: customer tickets with their customer, the work behind them in the same lanes](screenshots/support-board.png)

## Turning it on

**Support board** when creating a project (Administration → Projects → New project), or later under Project
settings → **General** (owners). This

- switches sprints off (work that belongs in a sprint lives in an internal project and is [linked](links.md) to
  the ticket),
- creates an epic type "Request" for customer tickets if the project has none (any epic type works),
- adds the tab **Customers** to the project settings and the **Waiting for customer** column in **Lanes**.

Existing epics stay internal until you give them a customer. Switching it off cuts the customers' access at once;
tickets, replies and accounts are kept for switching it on again.

Name the lanes the way your customers should read them: the portal shows the lane name as the status.

**Waiting for customer** (Project settings → Lanes): the lane that means "we need an answer". The portal shows
"Waiting for your reply"; when the customer replies, the ticket goes back to the lane it was in before. It is
optional and can't be a done lane.

## Customers and accounts

A **customer** is a company with any number of **customer accounts** (its people). All accounts of a customer
see all tickets of that customer on every board the customer has access to, never tickets of other customers
and never anything internal.

- Project settings → **Customers** (owners): create a customer for the board, or remove a customer's access (its
  tickets stay, internal until it gets access again). Giving an *existing* customer access to another board is
  for admins, because its accounts then see their tickets there too.
- **Invite person**: name, e-mail and the language of the e-mails. The person gets an e-mail with a link (valid
  14 days, works once) to choose a password; until then the account is marked "Invited", and "Send the
  invitation again" makes a new link (the old one stops working). After both, the dialog shows the link with
  **Copy link**, for when the e-mail doesn't arrive or e-mail isn't set up (then nothing is mailed and the link
  is the only way). Treat it like a password. Owners invite people only into customers whose boards they all
  own, and not with an address of the team's single sign-on domain; otherwise an admin does.
- An e-mail address belongs to either a team account or a customer account, never both.
- Administration → **Users** lists customer accounts too, marked "External · Acme Corp" (filter All / Team /
  External). Admins deactivate or delete them there; deleting a customer account also removes its name ("Former
  customer"). Customer accounts can never become admins or project members.
- Administration → **Customers** lists every customer with its active accounts and boards; rename them in place.

Customer accounts sign in on the normal sign-in page with their password, also when the team signs in with
[single sign-on](oidc.md) only. "Forgot password?" on the sign-in page sends a reset link, valid two hours (shown
only when e-mail is set up; without e-mail, an admin creates the link under Administration → Users → the account →
**Send reset link**).

## Customer tickets

An **epic of a support board with a customer** is a customer ticket.

![A customer ticket in the panel: customer, contacts, start date and the issues behind it](screenshots/customer-ticket.png)

- Customers open tickets in the portal (subject, description, urgency = priority, files). The ticket lands in the
  board's first lane that is neither done nor "waiting", with its author as contact. The board's whole team
  watches it and gets the notification "opened the customer ticket".
- For a ticket the team opens (after a phone call, say): create an epic of the customer-ticket type and choose the
  **Customer** in the issue panel. **Contacts** picks which of the customer's accounts get its e-mails. People who
  open a ticket or reply become contacts automatically.
- A customer ticket starts on the day the request came in: tickets opened in the portal get today as their
  start date, and so does an epic the team makes a customer ticket, unless it has a start date already (or starts
  “from previous release”) or its target date is earlier. On the roadmap such a ticket runs from its start up to today until the team plans a
  target date, so the support board's open requests show there at a glance.
- On the board, epics of a support board are shown by default (Filter → More → Show epics hides them) and carry the
  customer's name. The roadmap shows them like other epics, with their target dates as the team's planning.
- In the issue panel a banner marks a customer ticket; **Preview as customer** shows it as the portal does.
  Setting the customer back to "Internal" or to another customer asks first: the customer loses the ticket and
  the contacts are removed.
- A ticket's replies and shared files belong to its customer: once there are any, the ticket can't move to another
  customer (open a new ticket instead). Changing its type to a non-epic type takes it away from the customer (the
  panel asks first).

### Internal notes and replies to the customer

Comments on a customer ticket are **internal notes** by default. Switch to **Reply to the customer** above the
editor for an answer the customer sees in the portal and the contacts get by e-mail (the hint below names them);
after sending, it switches back to an internal note. Replies are marked "To the customer", the customer's own "From the customer". A reply can
be edited or deleted afterwards, but not turned into an internal note.

In the portal, issue keys in a reply stay plain text; the epic's issues, links and the history are never shown.

### Files

A file is shown to the customer when the customer uploaded it, when the team ticks **Visible to customer** under it
in the issue panel, or when the team links it in a reply or in the description (a pasted screenshot). A file that
is only in an internal note, or that only the customer links, never is.

## The portal

![The customer portal: the customer's tickets](screenshots/portal.png)

![The customer portal: a ticket with the conversation](screenshots/portal-ticket.png)

<img src="screenshots/mobile-portal.png" alt="The portal on a phone" width="260">

Customer accounts only see the portal (`/portal`): their tickets (open / done / all, by project when they have
several), a ticket with description, files, the conversation and a reply box, a form for a new ticket, and the
profile (name, colour mode, e-mails, password; the language is switched in the footer). Every other page and API of the team answers
"not found" for them.

- "Problem solved" next to the title marks a ticket as done (it moves to the board's first done lane). The dialog
  asks for a reason (optional), which becomes the customer's reply.
- A reply to a done ticket reopens it, up to 30 days after it was closed; later the portal asks for a new ticket.

## E-mails to customers

Contacts get an e-mail, in their language and with a link to the ticket in the portal, when

- the ticket they opened arrived (to its author), or the team opened one for them,
- the team made them a contact of a ticket,
- the team replied (with the text),
- the ticket waits for their reply ("We need your reply", with a button to reply in the portal), its status
  changed, or it was marked as done or reopened (also when the lane it is in becomes a done lane or stops being one).

E-mails go out about two minutes later, so a reply and the status change that usually follows arrive as one
e-mail, and a reply edited or deleted right away goes out as it is then. Changes the customer made themselves
(their reply, "Problem solved") are not mailed back to them. Nothing is lost on a restart, and failed deliveries
are retried for about a day. Customers unsubscribe in their profile.

## Export and import

A support board's [project export](import.md) carries the support-board flag, the customer of each ticket (by
name) and which comments and files are visible to the customer. Customer **accounts** are not exported: an import
never creates them as team accounts, and their replies keep the author's name. The import gives the named
customers access to the board; a customer with the same name that exists already is the same customer (the
report says so).

## API and MCP

REST: see [API.md](API.md#support-boards-and-customer-portal). MCP: `add_comment` takes `visibility: "external"`
for a reply to the customer; `get_issue` shows a ticket's customer, contacts and which comments are external.
