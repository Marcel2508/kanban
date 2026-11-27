# Single Sign-On (OIDC)

Kanban unterstützt die Anmeldung über **jeden OpenID-Connect-Provider**, z. B. Keycloak, Authelia, Authentik, GitLab, Google, Microsoft Entra ID, Zitadel oder Dex. Den Provider findet Kanban selbst über die Discovery-URL des Issuers (`<issuer>/.well-known/openid-configuration`).

Ablauf: Authorization Code Flow mit PKCE (S256). Der `state` ist an den Browser gebunden und nur einmal gültig, die `nonce` wird im ID-Token geprüft. Signatur, Issuer, Audience und Ablaufzeit des ID-Tokens werden verifiziert.

## Einrichtung

Alles wird unter **Administration → Anmeldung & SSO** eingestellt, ohne Neustart.

1. Beim Provider einen **OIDC-Client** (confidential, Authorization Code) anlegen. Als **Redirect-URI** die Adresse eintragen, die im Admin-Menü unter „Redirect-URI“ angezeigt wird (öffentliche Adresse + `/api/auth/oidc/callback`, z. B. `https://kanban.example.com/api/auth/oidc/callback`).
2. Im Admin-Menü Issuer-URL, Client-ID und Client-Secret eintragen und mit **„Verbindung prüfen“** testen.
3. „SSO aktivieren“ einschalten und speichern. Der Button erscheint sofort auf der Anmeldeseite.

| Feld im Admin-Menü | Standard | Bedeutung |
|---|---|---|
| SSO aktivieren | aus | Zeigt den SSO-Button. Braucht Issuer-URL und Client-ID. |
| Issuer-URL | – | Basis-URL des Providers (Discovery über `/.well-known/openid-configuration`) |
| Client-ID | – | Client-ID |
| Client-Secret | – | Wird verschlüsselt gespeichert. Bei öffentlichen Clients leer lassen, PKCE ist immer aktiv. |
| Button-Beschriftung | `SSO` | „Mit *Name* anmelden“ |
| Scopes | `openid email profile` | Angefragte Scopes; für Gruppen ggf. `groups` ergänzen |
| Neue Benutzer automatisch anlegen | an | Unbekannte Benutzer beim ersten Login anlegen, ohne Projektzugriff; den vergibt der Admin. Aus = nur vorhandene oder verknüpfte Konten. |
| Bestehende Konten per E-Mail verknüpfen | an | Vorhandenes lokales Konto mit **bestätigter** E-Mail-Adresse beim ersten SSO-Login verknüpfen |
| E-Mail-Adressen des Anbieters vertrauen | aus | E-Mail als bestätigt behandeln, wenn der Provider kein `email_verified` sendet (z. B. Entra ID). Nur aktivieren, wenn der Provider E-Mails verlässlich verwaltet. |
| Erlaubte E-Mail-Domains | – | Nur diese Domains zulassen, kommagetrennt (z. B. `firma.de, firma.com`) |
| Admin-Gruppe | – | Mitglieder dieser Gruppe werden beim Login Admin. Admin-Rechte werden nie automatisch entzogen. |
| Gruppen-Claim | `groups` | Name des Gruppen-Claims |
| Anmeldung mit Passwort erlauben | an | Aus = nur noch SSO. Administratoren behalten den Passwort-Login als Notfallzugang (Break-Glass), z. B. wenn der Provider ausfällt. Wirkt nur, solange SSO aktiv ist. |

Ist SSO aus oder fehlen Issuer bzw. Client-ID, funktioniert der Passwort-Login normal.

Ältere Installationen mit `OIDC_*`-Umgebungsvariablen laufen weiter. Die Werte erscheinen im Admin-Menü als „aus Umgebungsvariable“ und werden beim ersten Speichern übernommen (siehe [configuration.md](configuration.md)).

## Wie Konten zugeordnet werden

Die Zuordnung läuft beim Login in dieser Reihenfolge:

1. **Bekannte Identität** (Issuer + `sub`): Login ins verknüpfte Konto.
2. **Lokales Konto mit derselben bestätigten E-Mail** (nur wenn „per E-Mail verknüpfen“ an ist): Das Konto wird einmalig verknüpft. Ein Konto, das schon mit einer anderen Identität verknüpft ist, wird nie umgehängt.
3. **Kein Konto vorhanden** (nur wenn „automatisch anlegen“ an ist): Ein neues Konto wird ohne Projektzugriff angelegt.
   - Benutzername aus `preferred_username` bzw. der E-Mail; ist er schon vergeben, wird eine Zahl angehängt.
   - Kein lokales Passwort, die Anmeldung erfolgt nur per SSO.
   - Ein Admin kann später ein Passwort setzen.
4. Deaktivierte Konten werden abgewiesen.

Fehlen E-Mail, Name oder Gruppen im ID-Token, liest Kanban sie zusätzlich vom UserInfo-Endpoint. Das ist z. B. bei Authelia und Authentik so.

Die Ersteinrichtung (erster Admin) läuft weiterhin über die Setup-Seite mit Passwort. Meldet sich dieser Admin später per SSO mit derselben bestätigten E-Mail an, wird sein Konto automatisch verknüpft.

In der Benutzerverwaltung tragen verknüpfte Konten das Badge **SSO**. Benutzer ohne lokales Passwort sehen im Profil keinen Bereich zum Passwortändern.

## Beispiele

### Keycloak

Client anlegen unter *Clients → Create client*:
- Client type `OpenID Connect`
- Client authentication **an**
- Standard flow **an**
- Valid redirect URIs: `https://kanban.example.com/api/auth/oidc/callback`

| Feld | Wert |
|---|---|
| Issuer-URL | `https://keycloak.example.com/realms/<realm>` |
| Client-ID | `kanban` |
| Client-Secret | `<aus dem Tab „Credentials“>` |
| Button-Beschriftung | `Keycloak` |

Gruppen als Claim: *Client scopes → kanban-dedicated → Add mapper → By configuration → Group Membership*, Token Claim Name `groups`, „Full group path“ **aus**. Danach z. B. als Admin-Gruppe `kanban-admins` eintragen.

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

| Feld | Wert |
|---|---|
| Issuer-URL | `https://auth.example.com` |
| Client-ID | `kanban` |
| Client-Secret | `<Klartext-Secret>` |
| Button-Beschriftung | `Authelia` |
| Scopes | `openid email profile groups` |
| Admin-Gruppe | `admins` |

### Authentik

*Applications → Providers → OAuth2/OpenID Provider*:
- Client type `Confidential`
- Redirect URI: `https://kanban.example.com/api/auth/oidc/callback`
- Signing key setzen

| Feld | Wert |
|---|---|
| Issuer-URL | `https://authentik.example.com/application/o/<app-slug>/` |
| Client-ID | `<Client ID>` |
| Client-Secret | `<Client Secret>` |
| Button-Beschriftung | `Authentik` |

### GitLab (selbst gehostet oder gitlab.com)

*Admin → Applications* (oder *User Settings → Applications*):
- Redirect URI: `https://kanban.example.com/api/auth/oidc/callback`
- Scopes `openid email profile`
- Confidential

| Feld | Wert |
|---|---|
| Issuer-URL | `https://git.example.com` |
| Client-ID | `<Application ID>` |
| Client-Secret | `<Secret>` |
| Button-Beschriftung | `GitLab` |
| Gruppen-Claim | `groups_direct` |

### Google / Microsoft Entra ID

- Google: Issuer-URL `https://accounts.google.com`
- Entra ID: Issuer-URL `https://login.microsoftonline.com/<tenant-id>/v2.0`

Entra sendet kein `email_verified`. Für die Verknüpfung bestehender Konten deshalb „E-Mail-Adressen des Anbieters vertrauen“ einschalten.

## Fehlersuche

Fehler beim Login landen mit einer verständlichen Meldung auf der Login-Seite (`?sso_error=…`). Details stehen im Server-Log (`oidc: …`); Tokens und Secrets werden nie geloggt.

| Meldung | Ursache |
|---|---|
| Identity Provider nicht erreichbar | Issuer-URL falsch oder vom Container aus nicht erreichbar. „Verbindung prüfen“ zeigt den genauen Fehler. |
| Anmeldung fehlgeschlagen | Client-Secret, Redirect-URI oder Audience passen nicht; Details im Log |
| Anmeldung abgelaufen | Länger als 10 Minuten beim Provider, oder Start und Rückkehr in verschiedenen Browsern |
| E-Mail-Domain nicht freigegeben | „Erlaubte E-Mail-Domains“ |
| Konto existiert bereits | Lokales Konto mit derselben E-Mail, die aber nicht bestätigt ist, oder bereits mit anderer Identität verknüpft |
| Kein Zugang | „Automatisch anlegen“ aus und kein passendes Konto |

Hinter einem Reverse Proxy muss unter *Administration → Allgemein* die öffentliche https-Adresse eingetragen sein, weil sich daraus die Redirect-URI ergibt.
