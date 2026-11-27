# Kanban

**Schlankes, selbst gehostetes Projekt- und Ticket-Tool**, gedacht für Teams, denen Jira oder OpenProject zu schwer sind.
Board, Backlog, Sprints, Tickets mit allem, was man braucht, und eine Schnittstelle, über die KI-Agenten direkt mitarbeiten können.
Ein Container, eine SQLite-Datei, fast alles im Admin-Menü einstellbar.

![Board mit aktivem Sprint](docs/screenshots/board.png)

---

## Funktionen

**Planen & arbeiten**
- **Projekte** mit Ticket-Keys (`WEB-42`); jeder wählt sein Standardprojekt.
- **Kanban-Board** mit frei konfigurierbaren Lanes, Erledigt-Lanes und WIP-Limits. Drag & Drop auf Board und Backlog.
- **Backlog & Sprints**, pro Projekt optional. Sprint-Kopf mit Ziel, Restlaufzeit und Fortschritt in Tickets und Story Points.
  Ohne Sprints ist das Backlog einfach die priorisierte Liste aller offenen Tickets.
- **Tickets** im Seitenpanel: Status, Zuständig, Priorität, Schätzung (Story Points oder Stunden), Version, Sprint,
  **Subtickets**, **Verknüpfungen** (blockiert / Duplikat / verwandt; blockierte Tickets mit Schloss-Symbol), **Anhänge**,
  **Kommentare mit @Erwähnungen** und vollständiger **Verlauf**.
- **Editor** mit Toolbar und Vorschau: Screenshots per Strg+V oder Drag & Drop einfügen, **klickbare Checklisten** (`- [ ]`), Markdown.
- **Versionen** (Release-Ziele) mit Releasedatum und „veröffentlicht“-Status.
- **Suche** (`⌘/Strg+K`), **Filter** nach Text, Person, Priorität und Version, **Tastenkürzel** (`C` neues Ticket, `/` Filter,
  `G`→`B`/`L`/`S`, `?` Übersicht). Kürzel greifen nie, während man tippt.

**Zusammenarbeit**
- **Benachrichtigungen** in der App (Glocke, live) und per E-Mail, bei Zuweisung, Statuswechsel, Kommentar und Erwähnung.
- **Live-Updates**: Änderungen anderer erscheinen sofort, ohne Neuladen.
- **Rollen pro Projekt**: Owner, Mitglied, Betrachter; dazu globale Admins.

**Integration & Betrieb**
- **GitLab-Integration** (pro Projekt): `WEB-12` in MR-Titel, Branch oder Commit verknüpft automatisch.
  MR geöffnet → „Review“, gemergt → „Erledigt“ (Lanes wählbar). MRs und Commits erscheinen im Ticket.
- **SSO / OIDC** mit beliebigem Anbieter: Keycloak, Authelia, Authentik, GitLab, Google, Entra …
- **API & MCP für KI-Agenten**: persönliche API-Tokens, REST-API und ein MCP-Server unter `/mcp`.
  Claude Code, Claude Desktop, Cursor & Co. arbeiten so direkt mit Tickets, Sprints und Versionen.
- **Theming**: App-Name, Akzentfarbe (Kontrast automatisch geprüft) und Logo.
- **Deutsch / Englisch**, helles und dunkles Theme, mobil bedienbar.

## Screenshots

| | |
|---|---|
| ![Ticket-Panel](docs/screenshots/issue-panel.png) **Ticket-Panel**: Felder, Subtickets, Verknüpfungen | ![Kommentare, Anhänge und GitLab](docs/screenshots/issue-comments.png) **Anhänge, GitLab-Commits, Kommentare mit Bild** |
| ![Backlog mit Sprint](docs/screenshots/backlog.png) **Backlog** mit Sprint-Planung per Drag & Drop | ![Benachrichtigungen](docs/screenshots/notifications.png) **Benachrichtigungen**, live |
| ![Dark Mode](docs/screenshots/board-dark.png) **Dark Mode** | ![Eigenes Theme](docs/screenshots/themed.png) **Theming**: eigener Name, Farbe und Logo |
| ![Erscheinungsbild](docs/screenshots/admin-appearance.png) **Administration → Erscheinungsbild** | ![Anmeldung und SSO](docs/screenshots/admin-sso.png) **Administration → Anmeldung & SSO** |
| ![Login](docs/screenshots/login.png) **Login** | <img src="docs/screenshots/mobile.png" alt="Mobil" width="260"> **Mobil** |

---

## Installation (Docker Compose)

```bash
git clone ssh://git@git.marcel-aust.de:2222/marcel.aust/kanboard.git kanban && cd kanban
cp .env.example .env          # optional: SETUP_TOKEN setzen (empfohlen bei öffentlich erreichbaren Instanzen)
docker compose up -d --build
```

Dann `http://localhost:8080` öffnen und die **Ersteinrichtung** durchlaufen: Administrator anlegen, optional das erste Projekt.
Alles Weitere stellst du danach im Admin-Menü ein.

Statt lokal zu bauen, kannst du das fertige Image aus der GitLab-Registry nutzen: in `docker-compose.yml`
`build: .` durch `image: <registry>/marcel.aust/kanboard:latest` ersetzen, dann `docker compose pull && docker compose up -d`.

Der Container läuft ohne Root, mit schreibgeschütztem Dateisystem und ohne Linux-Capabilities.

## Konfiguration: fast alles im Admin-Menü

Als Umgebungsvariable bleiben nur:

| Variable | Zweck |
|---|---|
| `PORT` | Port auf dem Host (Compose-Mapping; im Container fest `8080`) |
| `SETUP_TOKEN` | Optional, **empfohlen für öffentlich erreichbare Instanzen**: muss bei der Ersteinrichtung eingegeben werden, damit niemand eine frisch gestartete Instanz übernimmt |
| `TZ` | Zeitzone (Standard `Europe/Berlin`) |

Alles andere stellst du unter **Administration** ein; es gilt sofort, ohne Neustart:

| Tab | Einstellungen |
|---|---|
| **Allgemein** | Öffentliche Adresse (wird bei der Einrichtung automatisch übernommen), maximale Upload-Größe |
| **E-Mail** | SMTP-Server, Port, Verschlüsselung, Zugangsdaten, Absender, Test-E-Mail |
| **Anmeldung & SSO** | OIDC-Anbieter, Client-ID/Secret, Button-Name, Kontoverknüpfung, Admin-Gruppe, Passwort-Login an/aus, „Verbindung prüfen“ |
| **Sicherheit** | „Läuft hinter einem Reverse Proxy“ (für die Login-Sperre); Anzeige von Cookie- und HSTS-Status |
| **Erscheinungsbild** | App-Name, Akzentfarbe, Logo |

Passwörter und Secrets (SMTP, OIDC) liegen **verschlüsselt** in der Datenbank. Der Schlüssel ist die automatisch erzeugte Datei
`secret.key` im Datenverzeichnis. Details, Vorrangregeln und die Migration von älteren Env-Konfigurationen: [docs/configuration.md](docs/configuration.md).

### Hinter einem Reverse Proxy

Der Container spricht HTTP auf Port 8080; TLS übernimmt dein Proxy (Caddy, Traefik, nginx).
Danach im Admin-Menü die **öffentliche Adresse** auf `https://…` setzen und unter **Sicherheit** „Reverse Proxy“ aktivieren.
Für Live-Updates darf der Proxy Server-Sent Events nicht puffern (nginx: `proxy_buffering off;`).

### Backup

Alles liegt im Volume `kanban-data`: Datenbank, Anhänge, Logo **und `secret.key`**. Ohne `secret.key` lassen sich gespeicherte Secrets
nicht mehr entschlüsseln und müssen neu eingegeben werden.

```bash
docker compose exec kanban sh -c 'cd /data && tar czf - .' > kanban-backup-$(date +%F).tgz
```

---

## KI-Agenten (MCP & API)

1. Im **Profil → API-Tokens & KI-Agenten** einen Token erstellen; er wird nur einmal angezeigt.
2. Den Agenten verbinden, z. B. Claude Code:

```bash
claude mcp add --transport http kanban https://kanban.example.com/mcp --header "Authorization: Bearer kb_…"
```

Der Agent arbeitet mit den Rechten seines Benutzers. Er kann:
- Projekte, Tickets und Verknüpfungen lesen und suchen
- Tickets anlegen, ändern, umsortieren und kommentieren
- Sprints und Versionen verwalten

Für Agenten empfiehlt sich ein eigener Benutzer, z. B. `claude-bot`, damit man im Verlauf sieht, was der Agent geändert hat.
Alle Tools, JSON-Konfiguration für andere Clients und die REST-Endpunkte: [docs/API.md](docs/API.md).

## Sicherheit

- Ohne Anmeldung erreichbar sind nur Login, Ersteinrichtung (nur solange es keinen Benutzer gibt), SSO-Callback, GitLab-Webhooks (mit Secret),
  `/healthz` und die statischen Frontend-Dateien. Alles andere antwortet mit 401.
- Rechte werden bei jedem Zugriff pro Projekt geprüft; fremde Projekte sind auch über IDs nicht erreichbar.
- Passwörter werden mit bcrypt gehasht; Sessions laufen über HttpOnly-Cookies (SameSite=Lax, Secure bei https); CSRF-Schutz per Header.
- Login-Sperre pro IP und pro Account, gleiche Antwortzeit für bekannte und unbekannte Konten.
- API-Tokens und Webhook-Secrets werden nur gehasht gespeichert; SMTP- und OIDC-Secrets verschlüsselt (AES-256-GCM).
- Content-Security-Policy, HSTS (bei https), `nosniff`, `X-Frame-Options`; Anhänge werden in einer Sandbox ausgeliefert.
- Die Testsuite enthält eine eigene Security-Suite. Sie prüft unter anderem, dass jede Route klassifiziert ist und ohne Login, aus fremden Projekten
  und als Betrachter nichts erreichbar ist.

## CI/CD (GitLab)

`.gitlab-ci.yml` führt bei jedem Push Backend- und Frontend-Tests aus und baut das Docker-Image:

| Auslöser | Image-Tags in der Container-Registry des Projekts |
|---|---|
| Push auf den Default-Branch | `:<commit-sha>`, `:latest` |
| Git-Tag (z. B. `v1.2.0`) | `:<commit-sha>`, `:v1.2.0` |
| Merge Request | wird gebaut, aber nicht gepusht |

Der Image-Build nutzt den Docker-Daemon des Runners: entweder den in die Jobs gemounteten Socket
(`volumes = ["/var/run/docker.sock:/var/run/docker.sock"]` in der `config.toml`) oder ein vom Runner gesetztes `DOCKER_HOST`.

## Entwicklung

Voraussetzungen: Go ≥ 1.27, Node ≥ 22.

```bash
make dev-backend    # API auf :8080, Daten in ./data
make dev-frontend   # Vite auf :5173, leitet /api und /mcp an :8080 weiter
make test           # Go-Tests (inkl. Security-Suite, -race) + Vitest
make build          # Frontend bauen, einbetten, bin/kanban erzeugen
```

**Stack:**
- Backend: Go mit dem Router der Standardbibliothek; SQLite über `modernc.org/sqlite`, ohne CGO.
- Frontend: React, TypeScript und Vite mit TanStack Query.
- Das gebaute Frontend wird ins Go-Binary eingebettet.

Architektur, Konventionen und Stolperfallen für Mitwirkende (und KI-Agenten) stehen in [CLAUDE.md](CLAUDE.md).

### Weitere Dokumentation

| Thema | Datei |
|---|---|
| Konfiguration & Admin-Menü | [docs/configuration.md](docs/configuration.md) |
| REST-API & MCP-Tools | [docs/API.md](docs/API.md) |
| SSO / OIDC (Keycloak, Authelia, Authentik, GitLab …) | [docs/oidc.md](docs/oidc.md) |
| GitLab-Integration | [docs/gitlab.md](docs/gitlab.md) |
| Benachrichtigungen | [docs/notifications.md](docs/notifications.md) |
| Ticket-Verknüpfungen | [docs/links.md](docs/links.md) |
| Editor (Bilder, Checklisten) | [docs/editor.md](docs/editor.md) |
| Theming | [docs/theming.md](docs/theming.md) |
