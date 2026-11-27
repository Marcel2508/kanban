# Import aus Jira

`kanban import jira` übernimmt **ein Jira-Projekt pro Lauf** über die REST-API: Jira Cloud (API v3) und Jira Server / Data Center (API v2).
Gelesen wird nur, Jira bleibt unverändert. Allgemeine Optionen wie `--into`, `--dry-run`, `--create-users` und `--status-map` gelten für alle Quellen
(siehe `kanban import --help`).

## 1. Zugang anlegen

**Jira Cloud** (`https://firma.atlassian.net`)
1. <https://id.atlassian.com/manage-profile/security/api-tokens> → *API-Token erstellen*.
2. Beim Import die **E-Mail-Adresse des Kontos** (`--email`) und den Token angeben. Angemeldet wird per Basic-Auth mit E-Mail und Token.

**Jira Server / Data Center** (ab 8.14)
1. Profil → *Persönliche Zugriffstokens* → *Token erstellen*.
2. Beim Import **kein** `--email` angeben; der Token wird als Bearer-Token geschickt.

**Berechtigung:** Das Konto braucht im Projekt *Projekte durchsuchen* (*Browse projects*). Für Anhänge zusätzlich das Recht, Anhänge zu sehen.
Admin-Rechte sind nicht nötig.

Den Token am besten **nicht** direkt auf die Kommandozeile schreiben (landet sonst in der Shell-History), sondern per Umgebungsvariable `JIRA_TOKEN`
oder `--token-file`.

## 2. Erst prüfen, dann importieren

```bash
# Jira Cloud – im Docker-Container
docker compose exec -e JIRA_TOKEN=… kanban kanban import jira \
  --url https://firma.atlassian.net --email ich@firma.de --project ABC --dry-run

# Jira Server / Data Center – mit Token-Datei, in ein bestehendes Projekt
docker compose exec kanban kanban import jira \
  --url https://jira.firma.de --token-file /data/jira.token --project OPS --into OPS --dry-run
```

`--dry-run` zeigt, was passieren würde: Status-Zuordnung, gefundene und fehlende Benutzer, Anzahl Tickets, Kommentare und Anhänge sowie Warnungen.
Passt alles, denselben Befehl ohne `--dry-run` ausführen. Ein zweiter Lauf aktualisiert, statt zu duplizieren.

### Jira-spezifische Optionen

| Option | Bedeutung |
|---|---|
| `--url` | Adresse der Jira-Instanz (bei Server ggf. inkl. Kontextpfad, z. B. `https://firma.de/jira`) |
| `--email` | Nur Cloud: E-Mail des Kontos zum API-Token |
| `--token`, `--token-file`, `JIRA_TOKEN` | API-Token (Cloud) bzw. Personal Access Token (Server/DC) |
| `--project` | Jira-Projektschlüssel, z. B. `ABC` (Pflicht) |
| `--jql` | Zusätzlicher Filter, z. B. `--jql 'statusCategory != Done'` (wird mit dem Projekt UND-verknüpft) |
| `--since` | Nur Tickets, die seit `JJJJ-MM-TT` geändert wurden – praktisch für einen Nachimport |
| `--api` | `auto` (Standard: Cloud → v3, Server → v2), `2` oder `3` |

## Was übernommen wird

| Jira | Kanban |
|---|---|
| Projekt (Schlüssel, Name, Beschreibung) | Projekt; Ticket-Nummern bleiben gleich (`ABC-123` → `ABC-123`) |
| Status aller Vorgangstypen | Lanes – sortiert nach Kategorie (*Zu erledigen* → *In Arbeit* → *Fertig*), Fertig-Kategorie = Erledigt-Lane |
| Zusammenfassung, Beschreibung | Titel, Beschreibung als Markdown (Cloud: Atlassian Document Format, Server: Wiki-Markup werden umgewandelt) |
| Priorität | Highest/Blocker/Critical → Kritisch, High/Major → Hoch, Medium → Mittel, Low/Minor → Niedrig, Lowest/Trivial → Sehr niedrig |
| Bearbeiter, Melder | Zuständig, Erstellt von (Zuordnung per E-Mail, sonst Benutzername) |
| Unteraufgaben | Subtickets |
| Epics / übergeordnete Tickets (keine Unteraufgaben) | Verknüpfung „verwandt mit“ zum Epic (Kanban kennt nur eine Subticket-Ebene) |
| Sprints (aktiv, zukünftig, abgeschlossen) | Sprints mit Ziel und Datum; ein Ticket landet im aktiven bzw. nächsten Sprint |
| Lösungsversionen (*Fix Versions*) | Versionen; bei mehreren Lösungsversionen zählt die erste |
| Story Points | Schätzung in Story Points; ohne Story Points: ursprüngliche Schätzung in Stunden |
| Rang (Backlog-Reihenfolge) | Reihenfolge in Backlog und Board |
| Labels | Fußzeile in der Beschreibung (Kanban hat keine Labels) |
| Kommentare | Kommentare mit Original-Autor und -Zeit |
| Anhänge | Anhänge (werden heruntergeladen) |
| Verknüpfungen *Blocks*, *Duplicate*, *Relates* (u. a.) | blockiert, Duplikat von, verwandt mit (nur zwischen importierten Tickets) |
| Erstellt-/Geändert-Datum | bleiben erhalten |

**Nicht übernommen:** Workflows und Übergangsregeln, eigene Felder (außer Sprint, Story Points, Rang, Epic-Link), Arbeitsprotokolle (*Worklogs*),
Beobachter, Komponenten, Abstimmungen, Änderungshistorie, Berechtigungsschemata, Dashboards und Filter.

## Bekannte Einschränkungen

- **E-Mail-Adressen in Jira Cloud** sind je nach Datenschutz-Einstellung der Benutzer oft unsichtbar. Diese Benutzer lassen sich nur über den Namen
  zuordnen; der Import warnt mit der Anzahl. Abhilfe: Benutzer vorher in Kanban mit passendem Namen anlegen oder `--create-users` nutzen und die
  Konten später zusammenführen.
- Unteraufgaben, deren übergeordnetes Ticket durch `--jql`/`--since` nicht mit importiert wird, werden als normale Tickets übernommen (Warnung).
- Bilder in der Beschreibung erscheinen als Hinweis „📎 dateiname“; die Datei selbst liegt in den Anhängen des Tickets.
- Formatierungen ohne Markdown-Entsprechung (Farben, Unterstreichung, Makros) gehen verloren; der Text bleibt erhalten.
- Bei Ratenbegrenzung (HTTP 429/503) wartet der Import automatisch (`Retry-After`) und versucht es erneut.
- Zugangsdaten werden nur an die angegebene Jira-Adresse geschickt; Weiterleitungen auf fremde Hosts werden abgelehnt
  (Ausnahme Cloud-Anhänge über Atlassian-Mediendienste – dann ohne Zugangsdaten).

## Fehlersuche

| Meldung | Ursache |
|---|---|
| `returned 401 … authentication failed` | Falsche URL, E-Mail oder Token; bei Server/DC kein `--email` angeben |
| `returned 403 … permission denied` | Konto darf das Projekt nicht durchsuchen |
| `returned 404 … not found` | Projektschlüssel oder URL falsch (Kontextpfad bei Server?) |
| `does not look like a Jira instance` | `--url` zeigt nicht auf Jira (z. B. auf Confluence oder eine Login-Seite) |
| `REST API v3 is only available on Jira Cloud` | Bei Server/DC `--api 2` oder `auto` verwenden |
