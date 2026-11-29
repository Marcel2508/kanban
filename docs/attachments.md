# Attachments

Files can be attached to any issue: drop them onto the attachment area of the issue panel, tap/click it to pick files
(on phones this offers the camera and photo library), or paste a screenshot into the description or a comment
(`⌘/Ctrl+V`, see [editor.md](editor.md)). Members and owners can attach files; viewers only see them.

The maximum file size is set by an admin under **Administration → General** (1–1024 MB, default 25 MB).

## Viewer

Clicking or tapping an attachment, or an image in a description or comment, opens it in a full-screen viewer
instead of a new tab:

| Type | Shown as |
|---|---|
| Images (PNG, JPEG, GIF, WebP, AVIF) | Picture, fitted to the screen |
| Video (MP4, WebM, QuickTime) | Player with seeking |
| Audio (MP3, M4A/AAC, Ogg, WAV, WebM) | Player |
| Plain text | Text (the first 512 KB) |
| PDF | Card with **Open** (the browser's PDF viewer in a new tab) and **Download** |
| Everything else | Card with **Download** |

- `←`/`→` or a horizontal swipe steps through the issue's attachments. `Esc`, the close button or the phone's
  back gesture closes the viewer and leaves the issue open.
- The bar at the top shows size, uploader and time, and has **open in new tab** and **download** buttons.
  Downloading is always an explicit action, so phones don't ask "download?" when you only want to look.
- `Ctrl`/`⌘`-click on an attachment still opens it in a new tab.

## Deleting

The uploader (while they can still edit the project) and project owners can delete an attachment. The deletion is
recorded in the issue's history.

## From AI agents

Agents connected through MCP can work with attachments too: `get_attachment` reads text files and images (an agent
can look at a screenshot), `upload_attachment` sends small or generated files inline, and `create_upload_link` /
`create_download_link` hand out one-time URLs (15 minutes, single use) that an agent with a shell uses with curl to move
files between its disk and the issue. Details in [API.md](API.md#setting-up-mcp).

## Security and storage

- Only the types in the table above are ever served inline; everything else (HTML, SVG, scripts, archives …) is sent
  as a download with `Content-Type: application/octet-stream`.
- Inline files are served in a sandbox (`Content-Security-Policy: sandbox`) with `X-Content-Type-Options: nosniff`.
  PDFs are the exception because browsers' PDF viewers don't render inside a sandbox; they rely on `nosniff` and the
  viewer's own isolation.
- Access is checked on every request like for the issue itself: people without access to the project get 404.
- Files are stored in `DATA_DIR/attachments/` (the `kanban-data` volume); include it in backups.
