package access

// Customer tickets in SQL. A customer ticket is an epic with a customer on a support board; its
// customer sees it while the customer has access to the board. Every query that decides what a
// customer (or a customer e-mail) may see uses these fragments, so the rule lives in one place.

// CustomerTicketSQL matches issue i (projects joined as p) as a customer ticket.
const CustomerTicketSQL = `(i.customer_id IS NOT NULL AND p.is_support = 1
	AND EXISTS (SELECT 1 FROM issue_types t WHERE t.id = i.type_id AND t.is_epic = 1))`

// VisibleToCustomerSQL matches issue i (projects joined as p) as a ticket customer ? sees in the
// portal: a customer ticket of that customer on a board it has access to. One placeholder.
const VisibleToCustomerSQL = `(i.customer_id = ? AND ` + CustomerTicketSQL + `
	AND EXISTS (SELECT 1 FROM project_customers pc WHERE pc.project_id = p.id AND pc.customer_id = i.customer_id))`
