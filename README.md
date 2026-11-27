# Kanban

Schlankes, selbst gehostetes Projekt- und Ticket-Tool als Alternative zu Jira und OpenProject, mit allem, was man für ein kleines Team braucht, und nichts darüber hinaus.

**Stack:** Go (stdlib-Router, SQLite via `modernc.org/sqlite`, kein CGO) · React + TypeScript (Vite) · ein einziger Docker-Container mit Volume.

## Funktionen

- **Projekte** mit Schlüssel (`WEB`) und Ticket-Nummern (`WEB-42`). Jeder Benutzer wählt im Profil sein Standardprojekt.
- **Benutzer & Rollen**: globaler Admin plus pro Projekt *Owner* (Einstellungen, Lanes, Mitglieder), *Mitglied* (Tickets bearbeiten) oder *Betrachter* (nur lesen). Benutzer sehen nur die Projekte, denen sie zugeordnet sind.
- **Konfigurierbares Kanban-Board**: Lanes anlegen, umbenennen, sortieren (Drag & Drop) und löschen. Lanes lassen sich als „Erledigt“ markieren und mit WIP-Limit versehen.
- **Backlog + Sprints (optional pro Projekt)**
  - *Mit Sprints*: Sprints planen, per Drag & Drop befüllen, starten und abschließen (offene Tickets wandern ins Backlog oder in den nächsten Sprint). Das Board zeigt den aktiven Sprint.
  - *Ohne Sprints*: Das Board zeigt alle Tickets, das Backlog ist die priorisierte Liste aller offenen Tickets. Ältere erledigte Tickets (> 14 Tage) blendet das Board aus.
- **Drag & Drop** auf Board und Backlog, mit globaler Rangfolge (wie Jira-Rank).
- **Ticket-Seitenpanel** per Klick: Titel, Beschreibung (Markdown), Status, Zuständig, Priorität, Sprint, übergeordnetes Ticket, **Subtickets**, **Anhänge** (Drag & Drop, Bildvorschau), **Kommentare** mit **@Erwähnungen** und **Verlauf**. Teilbare Links: `/i/WEB-42`.
- **5 Prioritäten**: Kritisch, Hoch, Mittel, Niedrig, Sehr niedrig.
- **Schätzungen** (Story Points oder Stunden, pro Projekt einstellbar) mit Summen pro Lane, Sprint und Backlog.
- **Versionen** (Release-Ziele) pro Projekt; Tickets einer Version zuordnen, danach filtern, Versionen als veröffentlicht markieren.
- **E-Mail-Benachrichtigungen (SMTP)** bei Zuweisung, Statuswechsel, Kommentar und @Erwähnung, an Beobachter (Ersteller, Zuständige, Kommentierende). Pro Benutzer abschaltbar.
- **Live-Updates** (Server-Sent Events): Änderungen anderer erscheinen sofort.
- **Suche** (`Strg/⌘ + K`) über alle sichtbaren Projekte, **Filter** auf Board und Backlog (Text, Zuständig, Priorität).
- **API & MCP für KI-Agenten**: persönliche API-Tokens, REST-API und ein MCP-Server unter `/mcp`. Damit arbeiten Claude Code, Claude Desktop, Cursor & Co. direkt mit Tickets und Sprints, siehe [docs/API.md](docs/API.md).
- **Deutsch / Englisch**, pro Benutzer wählbar. Helles und dunkles Theme folgt dem System.

## Start mit Docker Compose

```bash
cp .env.example .env      # APP_URL und SMTP anpassen
docker compose up -d --build
```

Dann `http://localhost:8080` öffnen. Beim ersten Aufruf legst du den Administrator und optional das erste Projekt an. Ist die Instanz öffentlich erreichbar, setze vorher in `.env` ein `SETUP_TOKEN` (z. B. `openssl rand -hex 16`). Es wird auf der Einrichtungsseite abgefragt.

Daten (SQLite-DB und Anhänge) liegen im Volume `kanban-data` unter `/data`.

### Konfiguration (Umgebungsvariablen)

| Variable | Standard | Bedeutung |
|---|---|---|
| `SETUP_TOKEN` | – | **Empfohlen.** Wenn gesetzt, muss bei der Ersteinrichtung dieser Wert eingegeben werden. So kann niemand eine frisch gestartete Instanz übernehmen. |
| `APP_URL` | `http://localhost:8080` | Öffentliche URL, wird für Links in E-Mails verwendet |
| `APP_NAME` | `Kanban` | Name in Oberfläche und E-Mails |
| `MAX_UPLOAD_MB` | `25` | Maximale Größe pro Anhang |
| `COOKIE_SECURE` | `auto` | `auto` = Secure-Cookie, wenn `APP_URL` mit https beginnt |
| `TRUST_PROXY` | `false` | Hinter einem Reverse Proxy auf `true` setzen, damit die Login-Sperre die echte Client-IP sieht |
| `SMTP_HOST` | – | Leer = keine E-Mails |
| `SMTP_PORT` | `587` | |
| `SMTP_SECURITY` | `starttls` | `starttls`, `tls` (z. B. Port 465) oder `none` |
| `SMTP_USER` / `SMTP_PASSWORD` | – | Optional |
| `SMTP_FROM` | `SMTP_USER` | z. B. `Kanban <kanban@example.com>` |

Unter *Administration → E-Mail* siehst du die aktive SMTP-Konfiguration und kannst eine Test-Mail senden.

### Hinter einem Reverse Proxy

Der Container spricht reines HTTP auf Port 8080. TLS übernimmt dein Proxy (Caddy, Traefik, nginx). Setze `TRUST_PROXY=true` und `APP_URL` auf die öffentliche https-Adresse. Für die Live-Updates darf der Proxy `/api/projects/*/events` nicht puffern. nginx: `proxy_buffering off;` (der Server sendet zusätzlich `X-Accel-Buffering: no`).

### Backup

```bash
docker compose exec kanban sh -c 'cd /data && tar czf - .' > kanban-backup-$(date +%F).tgz
```

SQLite läuft im WAL-Modus. Für ein garantiert konsistentes Backup den Container kurz stoppen oder `sqlite3 kanban.db ".backup backup.db"` verwenden.

## Sicherheit

- Ohne Anmeldung sind nur Login, Ersteinrichtung (nur solange es keinen Benutzer gibt, optional mit `SETUP_TOKEN`), `/healthz` und die statischen Frontend-Dateien erreichbar. Alles andere antwortet mit 401.
- Rechte werden bei jedem Zugriff pro Projekt geprüft (Owner/Mitglied/Betrachter). Tickets fremder Projekte sind nicht sichtbar, auch nicht über IDs.
- Passwörter werden mit bcrypt gehasht. Sessions laufen über ein HttpOnly-Cookie mit SameSite=Lax und sind bei https `Secure`. Gegen CSRF ist ein `X-Requested-With`-Header Pflicht.
- Login-Sperre pro IP und pro Account.
- API-Tokens werden nur als Hash gespeichert und sind widerrufbar. Ein Admin-Passwort-Reset widerruft alle Tokens des Benutzers.
- Security-Header: Content-Security-Policy, HSTS (bei https), `X-Frame-Options`, `nosniff`. Anhänge werden in einer Sandbox ausgeliefert, nur Bilder und PDFs inline.
- Container: läuft als Benutzer ohne Root-Rechte, schreibgeschütztes Dateisystem, keine Linux-Capabilities (siehe `docker-compose.yml`).
- Die Testsuite enthält eigene Security-Tests (Zugriff ohne Login, fremde Projekte, Rollen, CSRF, Tokens, Path Traversal).

## KI-Agenten (MCP)

Token unter *Profil → API-Tokens & KI-Agenten* erstellen, dann z. B. in Claude Code:

```bash
claude mcp add --transport http kanban https://kanban.example.com/mcp --header "Authorization: Bearer kb_…"
```

Alle Tools, Konfigurationen für andere Clients und die REST-Endpunkte stehen in [docs/API.md](docs/API.md).

## CI/CD (GitLab)

`.gitlab-ci.yml` führt bei jedem Push Backend- und Frontend-Tests aus und baut das Docker-Image:

| Auslöser | Image-Tags in der Container-Registry des Projekts |
|---|---|
| Push auf den Default-Branch | `:<commit-sha>`, `:latest` |
| Git-Tag (z. B. `v1.2.0`) | `:<commit-sha>`, `:v1.2.0` |
| Merge Request | wird gebaut, aber nicht gepusht |

Der Image-Build nutzt den Docker-Daemon des Runners: entweder den in die Jobs gemounteten Socket (`volumes = ["/var/run/docker.sock:/var/run/docker.sock"]` in der `config.toml`) oder ein vom Runner gesetztes `DOCKER_HOST`.

Fertiges Image statt lokalem Build verwenden: in `docker-compose.yml` `build: .` durch
`image: <registry>/marcel.aust/kanboard:latest` ersetzen, dann `docker compose pull && docker compose up -d`.

## Entwicklung

Voraussetzungen: Go ≥ 1.27, Node ≥ 22.

```bash
make dev-backend    # API auf :8080, Daten in ./data
make dev-frontend   # Vite auf :5173, proxied /api → :8080
```

`make build` erzeugt ein einzelnes Binary `bin/kanban` mit eingebettetem Frontend.

### Struktur

```
backend/
  main.go        Konfiguration, Serverstart
  db.go          Schema & Migrationen (PRAGMA user_version)
  http.go        Router, Middleware, SPA-Auslieferung
  auth.go        Sessions, Login, Setup, Benutzer
  projects.go    Projekte, Lanes, Mitglieder
  sprints.go     Sprints
  versions.go    Versionen (Release-Ziele)
  issues.go      Tickets, Ranking/Drag & Drop, Suche
  comments.go    Kommentare, @Mentions, Anhänge
  sse.go         Live-Updates
  mail.go        SMTP-Versand & Benachrichtigungen
  tokens.go      Persönliche API-Tokens (Bearer)
  mcp.go         MCP-Server (/mcp) für KI-Agenten
frontend/src/
  pages/         Board, Backlog, Einstellungen, Admin, Profil, Login, Setup
  components/    Layout, Ticket-Panel, Karten, Filter, UI-Bausteine
  i18n.tsx       Übersetzungen DE/EN
```
