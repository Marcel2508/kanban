# Appearance (theming)

Under **Administration → Appearance**, admins customize the look of the instance. Changes apply to all users immediately, including the sign-in and setup pages. Open tabs pick them up at the latest when the window comes back to the foreground.

| Setting | Effect |
|---|---|
| **App name** | Sidebar, mobile header, browser tab, sign-in page, MCP server title, sender name and subject of emails. Empty = default “Kanban” (or the legacy environment variable `APP_NAME`, if set). |
| **Accent color** | Buttons, links, active tabs, badges, focus rings, favicon. Ten presets or a custom color (hex). Buttons and other fills use exactly this color in light and dark mode (only a color that would nearly vanish against the page, e.g. near-white in light mode, is adjusted); their text is white, or dark if white lacks contrast. Thin lines and icons (at least 3:1) and colored text (at least 4.5:1) are darkened or lightened where needed. A live preview shows both modes. |
| **Logo** | PNG, JPEG or WebP, max. 1 MB and 2048 × 2048 px. Replaces the default icon in the sidebar, mobile header, sign-in page and favicon. A **wide logo** (aspect ratio above 2:1, e.g. a wordmark) also replaces the name; a square one is shown next to the name. |

**Reset to defaults** removes name, color and logo again.

## Technical details

- Stored in the `app_settings` table (keys `theme.app_name`, `theme.accent`, `theme.logo_mime`, `theme.version`); the logo lives at `DATA_DIR/branding/logo`.
- `GET /api/theme` (public) returns `{app_name, default_app_name, accent, logo_url, version}`; `GET /api/theme/logo?v=<version>` serves the logo (cached long-term; the version changes with every update).
- Changes are admin-only: `PUT /api/admin/theme {app_name?, accent?}` (empty values = default), `POST /api/admin/theme/logo` (multipart, field `file`), `DELETE /api/admin/theme/logo`.
- Security: the file type is detected from the content, not from the file name or header; SVG and HTML are rejected. The logo is served with `nosniff` and a sandbox CSP. The color must be a hex value `#rrggbb`.
- Frontend: `src/features/theme/` – `color.ts` (contrast calculation), `api.ts` (loads the theme, sets CSS variables and the favicon), `Brand.tsx` (logo/name), `AppearanceSettings.tsx` (admin tab).

## Light and dark mode

Everyone picks their own mode with the switch at the bottom of the sidebar (or under **Profile → Appearance**):
**Match system** (default), **Light** or **Dark**. The choice is stored per device (browser storage) and applied before the
page is drawn, so there is no flash of the wrong theme. The accent color above gets matching variants for both modes.

## Home screen

On phones, “Add to Home Screen” (Safari share menu, Chrome menu) installs Kanban with its own icon; it then opens full
screen without the browser bar. The name under the icon is the app name set here (shortened to 12 characters where the
phone needs a short name), the status bar follows light/dark mode. The icon itself is the built-in one
(`frontend/public/icons`), not the uploaded logo. On iPhones the home-screen app has its own login, so sign in once
there.
