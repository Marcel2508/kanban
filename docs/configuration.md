# Configuration

Kanban is configured almost entirely **in the admin menu**. Changes take effect immediately, without a restart.

## What remains an environment variable?

| Variable | Purpose |
|---|---|
| `PORT` | Port the server listens on (fixed to `8080` in the container) |
| `DATA_DIR` | Data directory (fixed to `/data` in the container) |
| `SETUP_TOKEN` | *Optional, recommended for internet-facing instances.* Must be entered during the initial setup so nobody else can take over a freshly started instance. Only needed until the first admin exists. |
| `TZ` | Time zone of the container (`docker-compose.yml` default `Europe/Berlin`) |

That's why `docker-compose.yml` only contains the port, the volume, hardening options, the time zone and the optional `SETUP_TOKEN`.

## Admin menu

**Administration → General**
- **Public address**: the main URL Kanban is reachable at, e.g. `https://kanban.example.com`. It is taken from the browser's address automatically during the initial setup. Links in emails and GitLab webhook URLs use it unless a project has an address of its own; the SSO redirect URI, the MCP origin check, secure cookies and HSTS (with `https://`) use it for every request that doesn't come in via one of the further addresses.
- **Further addresses**: other domains the same board is reachable at, one per line (see [Several domains](#several-domains)). When the current address is not listed, the page offers to take it over as the main address or to add it as a further one.
- **Maximum file size** for attachments and pasted images (1–1024 MB, default 25).

**Administration → Email**
- SMTP server, port, encryption (STARTTLS / TLS / none), username, password, sender.
- “Test email” checks the saved settings.
- Empty server = no email delivery. In-app notifications still work.
- “Bundle notifications” (default: every 5 minutes) collects notification emails per person and sends one summary
  instead of one email per change; “Off” sends every email at once. See [notifications.md](notifications.md#email).

**Administration → Sign-in & SSO**
- Enable SSO, issuer URL, client ID, client secret, button label, scopes.
- “Test connection” runs OIDC discovery against the entered issuer URL (also before saving).
- The redirect URI to register with the provider is shown.
- Accounts: create new users automatically, link existing accounts by email, trust the provider's email addresses, allowed email domains, admin group, groups claim.
- Allow password sign-in on/off. When off, admins can still sign in with a password as a break-glass. This only applies while SSO is enabled.
- Details and examples for Keycloak, Authelia, Authentik and GitLab: [oidc.md](oidc.md).

**Administration → Security**
- **Runs behind a reverse proxy**: uses `X-Forwarded-For` / `X-Real-IP` as the client address for the login lockout. Only enable it if a proxy really sits in front; otherwise attackers can spoof their address. The page warns when the current request carries no proxy header.
- Shows the client address as Kanban sees it, plus the status of secure cookies and HSTS for the address you are using (both automatic with an `https://` address).

**Administration → Appearance**
- App name, accent color, logo; see [theming.md](theming.md).

## Several domains

One installation can serve several domains, e.g. `https://kanban.example.com` for the team and
`https://support.example.org` for customers: point them all at the container (ingress, reverse proxy) and list the
others under *Administration → General → Further addresses*. The reverse proxy must pass the original `Host` header
(most do) or set `X-Forwarded-Host` (counted only with “Runs behind a reverse proxy”); otherwise every request looks
like one on the main address.

- **In the browser** everything works under every domain. Copied links and the MCP address in the profile use the
  address you are on. Sign-in is per domain: a session on one domain doesn't sign you in on another.
- **Requests via a listed address** get links, redirects and cookies for that address: the SSO redirect URI, secure
  cookies and HSTS (with `https://`; cookies are also Secure whenever the request itself came over https), links in
  MCP results and the MCP origin check. Requests via an address that
  is not listed are treated like requests via the main address, so a forged `Host` header can't put a foreign domain
  into links. `X-Forwarded-Host` counts only with “Runs behind a reverse proxy”.
- **Emails** are sent without a request. Their links use the **project's address**: owners choose one of the listed
  addresses under *Project settings → General → Address for links* (shown once further addresses exist), default
  the main address. In a summary of several projects each issue links to its project's address. The link to the
  notification settings uses the first issue's: someone who sees one project only stays on its address. The project's
  address is also the base of its GitLab webhook URL.
- **SSO**: register the redirect URI of every address at the identity provider. *Administration → Sign-in & SSO*
  lists them all.
- When the admin removes an address, projects that used it fall back to the main address (their choice comes back if
  the address is added again). Project exports don't contain the address.
- Project owners see all listed addresses when choosing one; don't list a domain whose name should stay hidden from
  them.

## Passwords and secrets

The SMTP password and the OIDC client secret are stored **encrypted** in the database (AES-256-GCM). Kanban creates the key on first start as `DATA_DIR/secret.key` (permissions `0600`). The UI and the API never return these values; they only show “Set”. To change a secret, enter a new value; to delete it, use “Remove”.

> **Backup:** always back up the complete data directory **including `secret.key`**. Without the key the stored secrets can no longer be decrypted and have to be re-entered in the admin menu. All other data stays readable.

## Migrating from environment variables (older installations)

Earlier versions were configured through environment variables (`APP_URL`, `APP_NAME`, `MAX_UPLOAD_MB`, `TRUST_PROXY`, `COOKIE_SECURE`, `SMTP_*`, `OIDC_*`, `PASSWORD_LOGIN`). They are **still read as initial values**, so nothing breaks:

- **General, Security, Appearance:** per field, the value from the admin menu wins, then the environment variable, then the default.
- **Email, Sign-in & SSO:** as long as the section has never been saved in the admin menu, the environment variables apply. The admin menu marks them as “from environment variable”. On the **first save**, all values including the secret are carried over. From then on only the stored values count for that section, so fields can also be cleared.

Recommended migration: open the admin menu, review and save each section once, then remove the old variables from `docker-compose.yml` or `.env`.
