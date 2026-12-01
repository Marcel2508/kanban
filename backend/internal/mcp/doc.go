// Package mcp implements the Model Context Protocol server mounted at /mcp
// (Streamable HTTP transport, JSON-RPC 2.0, JSON responses only).
//
// Layout:
//   - server.go    HTTP transport: method/origin/auth checks, body limits, batches
//   - protocol.go  JSON-RPC types and error codes
//   - session.go   per-request session and the JSON-RPC method table
//   - client.go    in-process REST client used by the tools
//   - registry.go  tool type, schema helpers and the ordered tool registry
//   - tools_*.go   the tools, grouped by area (one table entry per tool)
//   - resolve.go   name → ID resolution (lanes, users, sprints, versions)
//   - views.go     agent-friendly issue views
//   - args.go      tool argument helpers
//
// Tool calls never touch the database directly: they dispatch internal requests to the
// REST API as the authenticated user (see Backend.APIHandler), so permissions, activity
// log, live updates and notifications behave exactly as in the UI.
package mcp

// serverVersion is reported in serverInfo during initialize.
const serverVersion = "1.0.0"

// ProtocolVersions lists the supported MCP protocol versions, newest first.
var ProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// maxBatch bounds the JSON-RPC batch size (each call may run several internal requests).
const maxBatch = 20

// maxBody bounds the request body (inline attachments arrive base64-encoded in it).
const maxBody = 32 << 20

// instructions are sent to clients during initialize.
const instructions = `Kanban project tracker. Issues are addressed by keys like "WEB-42" (project key + number).
Workflow states are the project's lanes ("status"); call get_project to see lane names, members and sprints before creating or updating issues.
Users are referenced by username (or "me"). Priorities: highest, high, medium, low, lowest.
Issues can carry a numeric estimate (story points or hours, per project; see estimation_unit in get_project).
If a project uses sprints, the board shows only the active sprint; issues without sprint are in the backlog.
Issues can be assigned to a version (release target); see versions in get_project.
Epics are issues of the project's epic type (is_epic in get_project's issue_types): they group top-level issues (set "epic" on an issue; subtasks follow their parent), never run in a sprint and carry start/target dates for the roadmap. get_project lists the epics, list_issues filters by epic, get_issue of an epic shows its issues and progress. On the roadmap an epic without a target date uses its version's release date.
Issues can be linked (blocks, duplicates, relates); get_issue shows links and blocked_by.
Descriptions and comments support Markdown; mention people in comments with @username (they get notified).
Comments can be edited (by their author) and deleted; get_issue lists comment and attachment ids.
Watchers of an issue are notified about comments and status changes (watch_issue); list_notifications shows your own notifications (assignments, mentions, comments, status changes), mark_notifications_read clears them.
To attach a file from your disk, call create_upload_link and upload with curl -F "file=@path" <upload_url>; small or generated files can go inline via upload_attachment.
To read an attachment, use get_attachment (text and images inline) or create_download_link and curl -o <file> <download_url>.
You act with the permissions of the token's owner.`
