# Editor: pasting images and checklists

Descriptions, comments and the “New issue” dialog share one Markdown editor.

**Toolbar and shortcuts (inside the text field)**

| Action | Shortcut |
|---|---|
| Bold / Italic / Code | `⌘/Ctrl+B` / `⌘/Ctrl+I` / `⌘/Ctrl+E` |
| Link | `⌘/Ctrl+K` |
| Bulleted list, numbered list, checklist, quote, insert file or image | Toolbar |
| Indent / outdent list items | `Tab` / `Shift+Tab` (only on list lines, otherwise normal focus change) |
| Save / send | `⌘/Ctrl+Enter` |
| Cancel editing (description, existing comment) | `Esc` |

`Enter` in a list, checklist or quote starts the next item automatically; `Enter` on an empty item ends it. Use “Preview” to see the result before saving. `@` suggests project members.

**Images and files**
- Paste a screenshot with `⌘/Ctrl+V` or drop files onto the text field. They are uploaded as attachments of the issue and appear right in the text (images as a preview, other files as a link).
- The upload limit applies (*Administration → General → Maximum file size*).
- In the “New issue” dialog, pasted or dropped files are uploaded as soon as the issue has been created.
- `⌘/Ctrl+Enter` does nothing while uploads are still running.
- Clicking an image opens it in full size.
- External images (other servers) are shown only as a link, for security reasons.

**Clickable checklists**
- `- [ ] Task` becomes a checkbox. Ticking it saves immediately, without entering edit mode.
- In the description, everyone who can edit the issue may tick boxes; in comments only the comment's author.
- Viewers see the checkboxes but cannot change them.
- Checkboxes inside code blocks stay plain text.
