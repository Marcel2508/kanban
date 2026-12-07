# Support boards & customer portal

A **support board** is a project whose customers can open tickets themselves, follow them and reply, in a separate,
simple **customer portal**. The team works on them on the normal board: customer tickets are **epics**, the work
behind them runs in normal issues of the epic (with subtasks, estimates, sprints in other projects …), which the
customer never sees.

## Turning it on

Project settings → **General** → **Support board** (owners). This

- switches sprints off (support boards run without them; work that belongs in a sprint lives in an internal project
  and is [linked](links.md) to the ticket),
- creates an epic type "Request" for customer tickets if the project has none (any epic type works),
- adds the tab **Customers** to the project settings and the **Waiting for customer** column choice in **Lanes**.

Existing epics stay internal until you give them a customer. Switching it off cuts the customers' access at once;
tickets, replies and accounts are kept for switching it on again.

Lanes, labels, types and priorities stay as configurable as on every board: name the lanes the way your customers
should read them, the portal shows the lane's name as the ticket's status.

**Waiting for customer** (radio in Project settings → Lanes): the lane that means "we need an answer". It is shown
to the customer ("Waiting for your reply"), and when the customer replies, the ticket goes back to the lane it came
from. It is optional; "Clear" removes the choice.

## Customers and accounts

A **customer** is a company. It has any number of **customer accounts** (its people). All accounts of a customer
see **all tickets of that customer** on the boards it has access to, never tickets of other customers and never
anything internal.

- Project settings → **Customers** (owners): give an existing customer access, or create a new one by name; remove
  the access again (its tickets stay, internal until it gets access again).
- **Invite account**: name, e-mail and the language of the e-mails. The person gets an e-mail with a link (valid
  14 days) to choose a password; until then the account is marked "Invited". "Send the link again" sends a new one
  (the old link stops working). Inviting needs working e-mail (Administration → E-mail).
- An e-mail address belongs to either a team account or a customer account, never both.
- **Administration → Users** lists customer accounts too, marked **External · Acme Corp** (filter All / Team /
  External). Admins deactivate or delete them there like other accounts; deleting a customer account also removes
  its name ("Former customer"). Customer accounts can never become admins or project members.
- **Administration → Customers** lists every customer with its active accounts and boards; rename them in place.

Customer accounts sign in on the normal sign-in page with their password, also when the team signs in with
[single sign-on](oidc.md) only. "Forgot password?" on the sign-in page sends a reset link (team accounts get it too,
unless password sign-in is switched off for them).

## Customer tickets

An **epic of a support board with a customer** is a customer ticket.

- Customers open tickets in the portal (subject, description, urgency = priority, files). The ticket lands in the
  board's first lane, as an epic of the customer, with its author as contact. **Everyone in the team of the board
  watches it** and gets a notification "opened the customer request".
- The team opens one for a customer (e.g. after a phone call) by creating an epic and choosing the **Customer** in
  the issue panel; **Contacts** picks which of the customer's accounts get its e-mails. People who open a ticket or
  reply become contacts automatically.
- On the board, epics of a support board are shown by default (Filter → More → Show epics hides them) and carry the
  customer's name. The roadmap shows them like other epics, with their target dates as the team's planning.
- In the issue panel a banner says what the customer sees: title, description, status, priority, the replies and
  shared files. **Preview as customer** shows the ticket exactly as the portal does.
- Changing the type of a customer ticket to a non-epic type takes it away from the customer.

### Internal notes and replies to the customer

Comments on a customer ticket are **internal notes** by default. Switch to **Reply to customer** above the editor
for an answer the customer sees (in the portal and by e-mail to the contacts); after sending, it switches back to an
internal note. Replies are marked "To customer", the customer's own "From customer". A reply can be edited or
deleted afterwards; it cannot be turned into an internal note or back.

Issue keys in a reply stay plain text in the portal, subtasks, linked issues and the history are never shown.

### Files

- Files a customer attaches are shared with the customer.
- Files of the team are internal; **Share with customer** under a file in the issue panel shows it in the portal.
- An image pasted into a reply (or into the description) is visible to the customer through that reply. The
  server decides on every download: a file is only delivered to a customer when it is shared, or linked in the
  description or a reply of a ticket the customer may see. An image only in an internal note is never served.

## The portal

Customer accounts only see the portal (`/portal`): **Your tickets** (open / done / all, by project when they have
several), a ticket with description, files, the conversation and a reply box, **New ticket**, and **Profile** (name,
language, e-mail notifications, password). Every other page and API of the team answers "not found" for them.

- **Problem solved** marks a ticket as done (it moves to the board's first done lane).
- A reply to a done ticket reopens it (back to the lane it was in before), up to 30 days after it was closed; later
  the portal asks for a new ticket.
- Light and dark mode, German and English, made for phones too.

## E-mails to customers

Contacts get an e-mail (in their language, with a link to the ticket in the portal) when

- their ticket arrived ("Your request has reached …"), or the team opened one for them,
- the team replied (with the text),
- the status changed, the ticket was marked as done or reopened.

They wait about one and a half minutes, so a reply and the status change that usually follows arrive as one e-mail,
and a reply edited or deleted right away goes out as it is then. Changes the customer made themselves (their reply,
"Problem solved") are not mailed back to them. The queue lives in the database: a restart loses nothing, failed
deliveries are retried (up to six times over about a day). Customers unsubscribe in their profile.

## History for SLA measurement

Every project now keeps a machine-readable log of lane changes (lane id, done or not, time) and comments (internal or
external, from the team or a customer), written by the database itself so every path is covered (board, panel,
GitLab, lane deletion, imports). It is the basis for measuring response and resolution times on support boards (next
step).

## Export and import

A support board's [project export](import.md) carries the support-board flag, the customer of each ticket (by name),
the visibility of comments and files. Customer **accounts** are not exported: an import never creates them as team
accounts; their comments keep the author's name. The import gives the named customers access to the board.

## API and MCP

REST: see [API.md](API.md#support-boards-and-customer-portal). MCP: `add_comment` takes `visibility: "external"`
for a reply to the customer; `get_issue` shows a ticket's customer, contacts and which comments are external.
