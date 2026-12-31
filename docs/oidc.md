# Single sign-on (OIDC)

Kanban supports signing in through **any OpenID Connect provider**, e.g. Keycloak, Authelia, Authentik, GitLab, Google, Microsoft Entra ID, Zitadel or Dex. Kanban discovers the provider itself via the issuer's discovery URL (`<issuer>/.well-known/openid-configuration`).

Flow: authorization code flow with PKCE (S256). The `state` is bound to the browser and valid only once; the `nonce` is checked in the ID token. Signature, issuer, audience and expiry of the ID token are verified.

## Setup

Everything is configured under **Administration → Sign-in & SSO**, without a restart.

1. Create an **OIDC client** at the provider (confidential, authorization code). Use the address shown in the admin menu under “Redirect URI” as the **redirect URI** (public address + `/api/auth/oidc/callback`, e.g. `https://kanban.example.com/api/auth/oidc/callback`). With [further addresses](configuration.md#several-domains) register one redirect URI per address: a sign-in returns to the address it started on.
2. Enter the issuer URL, client ID and client secret in the admin menu and check them with **“Test connection”**.
3. Turn on “Enable SSO” and save. The button appears on the sign-in page right away.

| Field in the admin menu | Default | Meaning |
|---|---|---|
| Enable SSO | off | Shows the SSO button. Requires issuer URL and client ID. |
| Issuer URL | – | Base URL of the provider (discovery via `/.well-known/openid-configuration`). Must match the provider’s issuer exactly, including a trailing slash. |
| Client ID | – | Client ID |
| Client secret | – | Stored encrypted. Leave empty for public clients; PKCE is always used. |
| Button label | `SSO` | “Sign in with *name*” |
| Scopes | `openid email profile` | Requested scopes; add `groups` if you need groups |
| Create new users automatically | on | Create unknown users on their first sign-in, without project access; an admin grants that. Off = only existing or linked accounts. |
| Link existing accounts by email | on | Link an existing local account with a **verified** email address on the first SSO sign-in |
| Trust the provider’s email addresses | off | Treat the email as verified when the provider sends no `email_verified` (e.g. Entra ID). Only enable it if the provider manages email addresses reliably. |
| Allowed email domains | – | Only allow these domains, comma separated (e.g. `example.com, example.org`) |
| Admin group | – | Members of this group become admins on sign-in. Admin rights are never revoked automatically. |
| Groups claim | `groups` | Name of the claim holding the groups |
| Allow password sign-in | on | Off = SSO only. Administrators keep password sign-in as a break-glass, e.g. when the provider is down. Only applies while SSO is enabled. |

If SSO is off, or issuer or client ID are missing, password sign-in works as usual.

Older installations with `OIDC_*` environment variables keep working. The values appear in the admin menu as “from environment variable” and are carried over on the first save (see [configuration.md](configuration.md)).

## How accounts are matched

On sign-in, Kanban tries in this order:

1. **Known identity** (issuer + `sub`): sign in to the linked account.
2. **Local account with the same verified email** (only if “Link existing accounts by email” is on): the account is linked once. An account already linked to another identity is never re-linked.
3. **No account** (only if “Create new users automatically” is on): a new account is created without project access.
   - The username comes from `preferred_username` or the email; if it is taken, a number is appended.
   - No local password; sign-in only works via SSO.
   - An admin can set a password later. Admins can also create such accounts ahead of time (**Single sign-on only**
     under Administration → Users → New user; needs linking by email).
4. Deactivated accounts are rejected.

If email, name or groups are missing from the ID token, Kanban also reads them from the UserInfo endpoint. Authelia and Authentik, for example, need this.

The initial setup (first admin) still runs through the setup page with a password. If that admin later signs in via SSO with the same verified email, the account is linked automatically.

In user management, linked accounts carry the **SSO** badge. Users without a local password see a note instead of the password form in their profile.

## Examples

### Keycloak

Create a client under *Clients → Create client*:
- Client type `OpenID Connect`
- Client authentication **on**
- Standard flow **on**
- Valid redirect URIs: `https://kanban.example.com/api/auth/oidc/callback`

| Field | Value |
|---|---|
| Issuer URL | `https://keycloak.example.com/realms/<realm>` |
| Client ID | `kanban` |
| Client secret | `<from the “Credentials” tab>` |
| Button label | `Keycloak` |

Groups as a claim: *Client scopes → kanban-dedicated → Add mapper → By configuration → Group Membership*, Token Claim Name `groups`, “Full group path” **off**. Then enter e.g. `kanban-admins` as the admin group.

### Authelia

```yaml
# authelia configuration.yml
identity_providers:
  oidc:
    clients:
      - client_id: kanban
        client_name: Kanban
        client_secret: '$pbkdf2-sha512$...'   # authelia crypto hash generate pbkdf2
        authorization_policy: two_factor
        redirect_uris:
          - https://kanban.example.com/api/auth/oidc/callback
        scopes: [openid, email, profile, groups]
        require_pkce: true
        pkce_challenge_method: S256
        token_endpoint_auth_method: client_secret_basic
```

| Field | Value |
|---|---|
| Issuer URL | `https://auth.example.com` |
| Client ID | `kanban` |
| Client secret | `<plain-text secret>` |
| Button label | `Authelia` |
| Scopes | `openid email profile groups` |
| Admin group | `admins` |

### Authentik

*Applications → Providers → OAuth2/OpenID Provider*:
- Client type `Confidential`
- Redirect URI: `https://kanban.example.com/api/auth/oidc/callback`
- Set a signing key

| Field | Value |
|---|---|
| Issuer URL | `https://authentik.example.com/application/o/<app-slug>/` |
| Client ID | `<Client ID>` |
| Client secret | `<Client Secret>` |
| Button label | `Authentik` |

### GitLab (self-hosted or gitlab.com)

*Admin → Applications* (or *User Settings → Applications*):
- Redirect URI: `https://kanban.example.com/api/auth/oidc/callback`
- Scopes `openid email profile`
- Confidential

| Field | Value |
|---|---|
| Issuer URL | `https://git.example.com` |
| Client ID | `<Application ID>` |
| Client secret | `<Secret>` |
| Button label | `GitLab` |
| Groups claim | `groups_direct` |

### Google / Microsoft Entra ID

- Google: issuer URL `https://accounts.google.com`
- Entra ID: issuer URL `https://login.microsoftonline.com/<tenant-id>/v2.0`

Entra does not send `email_verified`. To link existing accounts, turn on “Trust the provider’s email addresses”.

## Troubleshooting

Sign-in errors end up on the sign-in page with a readable message (`?sso_error=…`). Details are in the server log (`oidc: …`); tokens and secrets are never logged.

| Message | Cause |
|---|---|
| The identity provider is currently unreachable | Issuer URL wrong or not reachable from the container. “Test connection” shows the exact error. |
| Signing in with the identity provider failed | Client secret, redirect URI or audience don't match; details in the log |
| The sign-in expired or was started in another browser | More than 10 minutes at the provider, or start and return in different browsers |
| Your e-mail domain is not allowed on this instance | “Allowed email domains” |
| An account with your e-mail address already exists | A local account with the same email exists but the email is not verified, or the account is already linked to another identity |
| There is no access for your single sign-on account yet | “Create new users automatically” is off and no matching account exists |

Behind a reverse proxy, the public https address must be set under *Administration → General*, because the redirect URI is derived from it. Every further domain must be listed there too; on an address that is not listed the sign-in returns to the main address.
