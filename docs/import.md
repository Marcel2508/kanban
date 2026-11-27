# Import & Export

Kanban übernimmt Projekte aus **Jira** und **OpenProject**, und über ein offenes **JSON-Format** aus jedem anderen Tool.
Importiert wird **projektweise** mit dem Kommandozeilenbefehl `kanban import`, der im selben Binary steckt wie der Server.

```text
Quelle (Jira, OpenProject, JSON)  ──►  Zwischenformat  ──►  Kanban-Datenbank
```

| Quelle | Anleitung |
|---|---|
| Jira Cloud / Server / Data Center | [import-jira.md](import-jira.md) |
| OpenProject | [import-openproject.md](import-openproject.md) |
| JSON (eigene Skripte, andere Kanban-Instanz) | unten |

## Schnellstart (Docker)

```bash
# 1. Probelauf: zeigt Zuordnungen und Zahlen, speichert nichts
docker compose exec kanban kanban import jira --url https://firma.atlassian.net --email ich@firma.de --token … --project ABC --dry-run

# 2. Import
docker compose exec kanban kanban import jira --url https://firma.atlassian.net --email ich@firma.de --token … --project ABC
```

Der Befehl läuft im laufenden Container und nutzt dieselbe Datenbank wie der Server. Der Server muss dafür nicht angehalten werden.
Ist Kanban während des Imports im Browser geöffnet, die Seite danach neu laden.

Ohne Docker: `DATA_DIR=/pfad/zu/data ./kanban import …` (oder `--data-dir`).

Alle Befehle:

```bash
kanban import --help                 # Quellen und gemeinsame Optionen
kanban import jira --help            # quellenspezifische Optionen
kanban export json --project WEB --out web.json --with-attachments web-dateien
kanban version
```

## Gemeinsame Optionen

| Option | Bedeutung |
|---|---|
| `--dry-run` | Alles lesen, zuordnen und prüfen, aber **nichts speichern** (Anhänge werden nicht heruntergeladen). Zeigt denselben Bericht wie ein echter Import. |
| `--into KEY` | In ein **bestehendes Projekt** importieren. Ohne diese Option wird ein neues Projekt angelegt. |
| `--key KEY` | Schlüssel für das neue Projekt (Standard: Schlüssel der Quelle, z. B. `ABC`). |
| `--create-users` | Fehlende Benutzer anlegen (siehe unten). |
| `--status-map 'A=Lane,B=Lane'` | Status der Quelle gezielt auf Lanes legen, z. B. `'In Review=Review,Blocked=In Arbeit'`. |
| `--no-attachments` | Anhänge nicht übernehmen. |
| `--as BENUTZER` | Wer importiert (erscheint im Verlauf). Standard: erster aktiver Admin. Für neue Projekte muss es ein Admin sein, für `--into` ein Admin oder Owner des Projekts. |
| `--yes` | Ohne Rückfrage (für Skripte). Ohne Terminal wird nie gefragt. |
| `--json` | Bericht maschinenlesbar ausgeben. |
| `--data-dir DIR` | Datenverzeichnis (Standard: `$DATA_DIR` bzw. `./data`). |

## Was übernommen wird

| Quelle | Kanban |
|---|---|
| Projekt (Schlüssel, Name, Beschreibung) | Projekt. Sprints werden aktiviert, wenn die Quelle Sprints hat. |
| Status in Workflow-Reihenfolge | Lanes in gleicher Reihenfolge; Erledigt-Status werden Erledigt-Lanes. Bei `--into` werden gleichnamige Lanes wiederverwendet, fehlende hinten angehängt. |
| Tickets | Titel, Beschreibung (als Markdown), Status, Priorität, Zuständig, Ersteller, Schätzung, Version, Sprint, Reihenfolge, Erstell- und Änderungsdatum |
| Ticket-Nummern | **bleiben erhalten**: `ABC-123` wird `ABC-123`. Ist eine Nummer im Zielprojekt schon belegt (oder der Schlüssel anders), wird neu nummeriert und **Verweise in Beschreibungen und Kommentaren werden angepasst**. Der Bericht listet alle geänderten Keys. |
| Unteraufgaben | Subtickets (eine Ebene). Tiefere Hierarchien werden als „verwandt mit“ verknüpft. |
| Kommentare | mit Autor und Datum |
| Anhänge | heruntergeladen und gespeichert (Upload-Limit der Instanz gilt); eingebettete Bilder in Texten zeigen auf die neuen Anhänge |
| Verknüpfungen | blockiert / Duplikat / verwandt |
| Sprints, Versionen | mit Status und Daten. Nur ein Sprint kann aktiv sein: bei mehreren aktiven bleibt der zuletzt gestartete aktiv, die anderen gelten als abgeschlossen. |
| Labels | Kanban hat (noch) keine Labels; sie werden als Zeile `Labels: a, b` an die Beschreibung angehängt. |

Jedes importierte Ticket bekommt im Verlauf den Eintrag „importiert aus …“ mit dem ursprünglichen Key.

## Benutzer-Zuordnung

1. Personen aus der Quelle werden über ihre **E-Mail-Adresse** mit Kanban-Benutzern verbunden (Groß-/Kleinschreibung egal), sonst über den Benutzernamen.
2. Mit `--create-users` werden fehlende Personen **angelegt**, sofern die Quelle eine E-Mail-Adresse liefert.
   Sie haben kein Passwort: Sie melden sich per SSO an (die Konten werden über die E-Mail verknüpft), oder ein Admin setzt ein Passwort.
3. Nicht zugeordnete Personen:
   - Zuständig bleibt leer.
   - Als Ersteller wird der importierende Admin eingetragen.
   - Kommentare beginnen mit **„Name (importiert):“**, damit der Autor sichtbar bleibt.

Alle zugeordneten Personen werden Mitglied des Projekts (Rolle „Mitglied“). Bestehende Rollen werden nie verändert.

Tipp: erst `--dry-run` laufen lassen. Der Bericht zeigt pro Person „zugeordnet“, „neu angelegt“ oder „nicht zugeordnet“.
So lassen sich vorher Konten anlegen oder E-Mail-Adressen angleichen.

## Erneut importieren

Ein Import lässt sich **beliebig oft wiederholen**. Kanban merkt sich, welches Objekt der Quelle zu welchem lokalen Objekt gehört (Tabelle `import_map`).

| Objekt | Verhalten beim zweiten Lauf |
|---|---|
| Tickets | werden **aktualisiert**: Titel, Beschreibung, Status, Zuständig, Priorität, Schätzung, Sprint, Version, übergeordnetes Ticket |
| Kommentare, Anhänge, Verknüpfungen | nur **neue** werden ergänzt; nichts wird verdoppelt |
| Projekt | ein neu angelegtes Projekt wird automatisch wiederverwendet |

Damit eignet sich der Import auch für eine Übergangszeit, in der beide Systeme parallel laufen. Aber Achtung: Änderungen an diesen Feldern in Kanban werden dabei mit dem Stand der Quelle überschrieben.

## Bericht

```text
Import aus jira (https://firma.atlassian.net) → ABC (neues Projekt)

                      neu  aktualisiert  übersprungen
Lanes                   5             0             0
Benutzer                2             0             1
Sprints                 4             0             0
Versionen               3             0             0
Tickets               212             0             0
Kommentare            530             0             0
Anhänge                87             0             2
Verknüpfungen          41             0             3

Benutzer:
  Anna Schneider <anna@firma.de>         zugeordnet → anna
  Ben Hoffmann <ben@firma.de>            neu angelegt → ben
  Externer Dienstleister                 nicht zugeordnet

Status → Lane:
  To Do                        → To Do
  In Review                    → Review
  Done                         → Done

Hinweise (3):
  - ABC-17: Anhang "video.mov" übersprungen: größer als 25 MB (Upload-Limit)
  …
```

## JSON-Format (für Skripte und Umzüge)

`kanban export json` schreibt ein Projekt in genau dem Format, das `kanban import json` liest. Damit kann man:

- **ein Projekt zwischen Kanban-Instanzen umziehen** (inklusive Anhänge mit `--with-attachments`),
- **ein Backup einzelner Projekte** anlegen,
- **aus jedem anderen Tool importieren**: ein kleines Skript (Trello, GitHub Issues, CSV …) erzeugt diese JSON-Datei.

```bash
kanban export json --project WEB --out web.json --with-attachments web-dateien
kanban import json --file web.json --create-users
```

Alle Verweise innerhalb der Datei laufen über `external_id` (frei wählbare Strings, eindeutig pro Art).
Pflicht sind nur `issues[].external_id` und `issues[].title`; alles andere ist optional.

```json
{
  "source": "trello",
  "source_url": "https://trello.com/b/abc123",
  "project": { "external_id": "board-1", "key": "WEB", "name": "Website", "use_sprints": false, "estimation": "points" },
  "users": [
    { "external_id": "u1", "name": "Anna Schneider", "email": "anna@firma.de", "username": "anna", "active": true }
  ],
  "statuses": [
    { "external_id": "todo", "name": "To Do", "is_done": false, "position": 0 },
    { "external_id": "done", "name": "Done", "is_done": true, "position": 1 }
  ],
  "sprints": [
    { "external_id": "s1", "name": "Sprint 1", "goal": "", "state": "active", "start_date": "2026-11-01", "end_date": "2026-11-14" }
  ],
  "versions": [ { "external_id": "v1", "name": "1.0", "release_date": "2026-12-01", "released": false } ],
  "issues": [
    {
      "external_id": "card-17", "key": "WEB-17", "number": 17,
      "title": "Startseite überarbeiten",
      "description": "Markdown erlaubt. Bild: ![Entwurf](attachment:att-1)",
      "status_id": "todo", "priority": "high", "type": "Story",
      "assignee_id": "u1", "reporter_id": "u1",
      "parent_id": "", "sprint_id": "s1", "version_id": "v1",
      "estimate": 5, "labels": ["ui"], "rank": 1,
      "created_at": "2026-10-01T09:00:00Z", "updated_at": "2026-10-05T12:00:00Z",
      "comments": [ { "external_id": "c1", "author_id": "u1", "author_name": "Anna", "body": "Sieht gut aus", "created_at": "2026-10-02T10:00:00Z" } ],
      "attachments": [ { "external_id": "att-1", "filename": "entwurf.png", "path": "dateien/entwurf.png" } ]
    }
  ],
  "links": [ { "type": "blocks", "source_id": "card-17", "target_id": "card-18" } ]
}
```

| Feld | Werte |
|---|---|
| `priority` | `highest`, `high`, `medium`, `low`, `lowest` (sonst `medium`) |
| `sprints[].state` | `planned`, `active`, `closed` |
| `links[].type` | `blocks` (Quelle blockiert Ziel), `duplicates`, `relates` |
| `project.estimation` | `points`, `hours`, `none` |
| Zeitangaben | RFC 3339 (`2026-10-01T09:00:00Z`); Datumsfelder `YYYY-MM-DD` |
| `attachments[].path` | relativ zur JSON-Datei (oder absolut) |
| `attachment:<external_id>` | in Beschreibungen/Kommentaren als Link-Ziel; wird beim Import auf den gespeicherten Anhang umgeschrieben |
| `parent_id` | eine Ebene; tiefere Ebenen werden zu „verwandt mit“-Verknüpfungen |

Wichtig für wiederholte Importe: `source`, `source_url` und die `external_id`s müssen bei jedem Lauf gleich bleiben.

## Fehlerbehebung

| Meldung | Lösung |
|---|---|
| `Projekt KEY existiert bereits` | mit `--into KEY` in dieses Projekt importieren oder mit `--key NEU` einen anderen Schlüssel wählen |
| `kein aktiver Admin vorhanden` | zuerst die Ersteinrichtung im Browser abschließen |
| `nur Admins dürfen neue Projekte anlegen` | `--as` mit einem Admin, oder als Owner mit `--into` importieren |
| Anhang „größer als … MB“ übersprungen | Upload-Limit unter *Administration → Allgemein* erhöhen und den Import wiederholen (nur fehlende Anhänge werden geladen) |
| Personen „nicht zugeordnet“ | E-Mail-Adressen in Kanban angleichen oder `--create-users` verwenden, dann erneut importieren |
| `database is locked` | sehr seltener Konflikt mit dem laufenden Server; den Befehl einfach wiederholen |
