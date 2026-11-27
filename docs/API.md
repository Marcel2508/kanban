# API & MCP für KI-Agenten

Kanban hat zwei Schnittstellen für Skripte und KI-Agenten:

1. **MCP-Server** unter `/mcp`. KI-Agenten wie Claude Code, Claude Desktop, Cursor oder VS Code nutzen ihn direkt als Tool-Quelle.
2. **REST-API** unter `/api`. Das ist dieselbe API, die auch die Weboberfläche nutzt.

Beide authentifizieren sich mit einem **persönlichen API-Token**. Ein Token handelt immer *als sein Besitzer*: Es sieht nur dessen Projekte und hat dessen Rolle. Ein Betrachter-Token kann also nichts ändern. Jede Änderung erscheint im Verlauf unter dem Namen des Besitzers, löst Live-Updates aus und verschickt die üblichen E-Mails.

## Token anlegen

*Profil → API-Tokens & KI-Agenten → Token erstellen.* Der Token (`kb_…`) wird **nur einmal** angezeigt; gespeichert wird nur ein Hash. Tokens lassen sich dort jederzeit widerrufen und optional mit Ablaufdatum versehen. Tipp: Lege für einen Agenten einen eigenen Benutzer an (z. B. `claude-bot`). Dann sieht man im Verlauf sofort, was der Agent geändert hat.

Tokens können keine weiteren Tokens erzeugen. Das geht nur über die Weboberfläche.

## MCP einrichten

Transport: **Streamable HTTP**, Endpoint `https://<deine-domain>/mcp`, Header `Authorization: Bearer kb_…`.

**Claude Code**

```bash
claude mcp add --transport http kanban https://kanban.example.com/mcp \
  --header "Authorization: Bearer kb_DEIN_TOKEN"
```

**Claude Desktop / Cursor / andere Clients** (JSON-Konfiguration)

```json
{
  "mcpServers": {
    "kanban": {
      "type": "http",
      "url": "https://kanban.example.com/mcp",
      "headers": { "Authorization": "Bearer kb_DEIN_TOKEN" }
    }
  }
}
```

Clients, die nur stdio können, binden den Server über `npx mcp-remote https://kanban.example.com/mcp --header "Authorization: Bearer kb_…"` an.

### Tools

| Tool | Zweck |
|---|---|
| `whoami` | Eigener Benutzer und zugängliche Projekte mit Rolle |
| `list_projects` | Alle zugänglichen Projekte |
| `get_project` | Status-Lanes (Reihenfolge, Erledigt-Flag, WIP), Mitglieder, Sprints, Versionen, Schätz-Einheit |
| `list_issues` | Tickets eines Projekts in Rang-Reihenfolge, inkl. Summe der Schätzungen. Filter: `status`, `assignee` (`me`/`none`/Username), `sprint` (`active`/`backlog`/Name), `version` (Name/`none`), `priority`, `text`, `include_done`, `top_level`, `limit` |
| `get_issue` | Ticket mit Beschreibung, Subtickets, Kommentaren, Anhängen, Verlauf |
| `search_issues` | Volltextsuche über alle zugänglichen Projekte |
| `create_issue` | Ticket oder Subticket (`parent_key`) anlegen |
| `update_issue` | Felder ändern, inkl. `estimate` und `version`. `null` entfernt Zuständige, Sprint, Version, Schätzung oder Parent |
| `rank_issue` | Reihenfolge ändern (`top`/`bottom`/`before`/`after`), optional Status |
| `add_comment` | Kommentar in Markdown; `@username` benachrichtigt |
| `delete_issue` | Ticket endgültig löschen (als destruktiv markiert) |
| `create_sprint`, `start_sprint`, `complete_sprint` | Sprint-Lebenszyklus |
| `create_version`, `update_version` | Versionen (Release-Ziele) anlegen, umbenennen, als veröffentlicht markieren |

Agenten verwenden **Namen statt IDs**: Status über den Lane-Namen (`"In Arbeit"`), Personen über den Benutzernamen oder `"me"`, Tickets über den Key (`WEB-42`). Bei ungültigen Werten nennt die Fehlermeldung die erlaubten Werte.

Technisches: JSON-RPC 2.0. Unterstützte Protokollversionen: 2025-11-25, 2025-06-18, 2025-03-26 und 2024-11-05. Der Server antwortet mit `application/json` (kein Server-Push-Stream, `GET /mcp` liefert 405). Bei einem fremden `Origin`-Header antwortet er mit 403 (Schutz gegen DNS-Rebinding).

## REST-API

Alle Endpunkte liegen unter `/api` und nehmen JSON entgegen. Mit Token:

```bash
TOKEN=kb_…
curl -H "Authorization: Bearer $TOKEN" https://kanban.example.com/api/projects
curl -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
     -d '{"title":"Neues Ticket","priority":"high"}' \
     https://kanban.example.com/api/projects/WEB/issues
```

Fehler kommen als `{"error":"<code>","message":"…"}` mit passendem HTTP-Status zurück (400, 401, 403, 404, 409, 413, 429).

| Methode | Pfad | Beschreibung |
|---|---|---|
| GET | `/me` | Eigener Benutzer + Projekte |
| PATCH | `/me` | `name`, `lang`, `notify_email`, `default_project_id` |
| GET | `/projects` | Zugängliche Projekte |
| POST | `/projects` | Projekt anlegen (Admin): `key`, `name`, `description`, `use_sprints` |
| GET | `/projects/{key}` | `project`, `lanes`, `members`, `sprints`, `versions` |
| PATCH | `/projects/{key}` | Owner: `name`, `description`, `use_sprints`, `estimation` (`points`/`hours`/`none`) |
| GET | `/projects/{key}/issues` | Tickets (ohne geschlossene Sprints; `?include_closed=1` für alle) |
| POST | `/projects/{key}/issues` | `title`, `description`, `lane_id`, `priority`, `assignee_id`, `sprint_id`, `parent_id`, `version_id`, `estimate`, `position` (`top`/`bottom`) |
| GET | `/issues/{KEY-n}` | Detail inkl. `subtasks`, `comments`, `attachments`, `activities` |
| PATCH | `/issues/{KEY-n}` | Beliebige Teilmenge der Felder; `null` entfernt Werte |
| POST | `/issues/{KEY-n}/move` | Drag & Drop: `lane_id`, `sprint_id`, `prev_id`, `next_id` |
| DELETE | `/issues/{KEY-n}` | Löschen (inkl. Subtickets) |
| POST | `/issues/{KEY-n}/comments` | `body` |
| POST | `/issues/{KEY-n}/attachments` | `multipart/form-data`, Feld `file` (mehrfach möglich) |
| GET | `/attachments/{id}` | Download (`?inline=1` für Bilder/PDF) |
| POST/DELETE | `/issues/{KEY-n}/watch` | Beobachten an/aus |
| GET | `/search?q=…&project=KEY` | Suche |
| POST | `/projects/{key}/sprints` | `name`, `goal`, `start_date`, `end_date` |
| POST | `/sprints/{id}/start` · `/sprints/{id}/complete` | Start (`start_date`, `end_date`) · Abschluss (`move_to`: Sprint-ID oder `null`) |
| POST · PATCH · DELETE | `/projects/{key}/versions` · `/versions/{id}` | Versionen: `name`, `description`, `release_date`, `released` (Löschen nur Owner) |
| POST · PATCH · DELETE | `/projects/{key}/lanes` · `/lanes/{id}` | Lanes verwalten (Owner); Löschen mit `?move_to=<laneId>` |
| PUT · DELETE | `/projects/{key}/members/{userId}` | Mitglied/Rolle setzen (`role`: owner, member, viewer) · entfernen |
| GET | `/projects/{key}/events` | Server-Sent Events für Live-Updates |
| GET · PUT | `/admin/settings/general` | Admin: öffentliche Adresse (`app_url`), `max_upload_mb` |
| GET · PUT | `/admin/settings/email` | Admin: SMTP (`host`, `port`, `security`, `user`, `from`, `password` nur schreibend, `password_remove`) |
| GET · PUT | `/admin/settings/sso` | Admin: OIDC (`enabled`, `issuer`, `client_id`, `client_secret` nur schreibend, …) |
| POST | `/admin/settings/sso/test` | Admin: OIDC-Discovery gegen `issuer` testen |
| GET · PUT | `/admin/settings/security` | Admin: `trust_proxy` (Reverse Proxy) |
| POST | `/admin/test-email` | Admin: Test-E-Mail mit den gespeicherten SMTP-Einstellungen |

Prioritäten: `highest`, `high`, `medium`, `low`, `lowest`. Schätzung (`estimate`): Zahl 0–9999 oder `null`, Einheit pro Projekt (Story Points oder Stunden).

Ohne Token (Browser-Session per Cookie) verlangen schreibende Requests zusätzlich den Header `X-Requested-With` als CSRF-Schutz. Mit Bearer-Token entfällt das.
