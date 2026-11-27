# Import aus OpenProject

`kanban import openproject` übernimmt **ein OpenProject-Projekt** über die API v3 nach Kanban: Arbeitspakete, Kommentare, Anhänge,
Beziehungen, Versionen bzw. Sprints, Status, Prioritäten und Schätzungen. Für mehrere Projekte rufst du den Befehl einmal pro Projekt auf.

## 1. API-Schlüssel anlegen

In OpenProject: **Avatar oben rechts → Mein Konto → Zugriffstokens → API → „+ API-Token“**. Den angezeigten Schlüssel kopieren.

Der Benutzer hinter dem Schlüssel braucht im Projekt mindestens:
- **Arbeitspakete ansehen** (inkl. Kommentare und Anhänge)
- **Mitglieder ansehen** und Zugriff auf die Benutzerprofile

**E-Mail-Adressen** liefert die API nur einem **Administrator**. Mit einem Admin-Schlüssel werden Personen zuverlässig über ihre
E-Mail-Adresse mit Kanban-Benutzern verknüpft. Ohne E-Mail erfolgt die Zuordnung über den Benutzernamen, sonst bleibt das Feld leer
(der Import nennt dazu eine Warnung).

## 2. Erst testen, dann importieren

Den Schlüssel am besten per Umgebungsvariable oder Datei übergeben. Kommandozeilen-Parameter sind für andere Benutzer im
Prozessmonitor sichtbar.

```bash
# Testlauf: zeigt Zuordnungen (Status → Lanes, Personen, Anzahl) und Warnungen, ändert nichts
docker compose exec -e OPENPROJECT_TOKEN=… kanban \
  kanban import openproject --url https://openproject.example.com --project website-relaunch --dry-run

# Import (neues Projekt, Schlüssel wird aus dem Bezeichner vorgeschlagen, z. B. website-relaunch → WR)
docker compose exec -e OPENPROJECT_TOKEN=… kanban \
  kanban import openproject --url https://openproject.example.com --project website-relaunch

# In ein bestehendes Kanban-Projekt importieren
docker compose exec -e OPENPROJECT_TOKEN=… kanban \
  kanban import openproject --url https://openproject.example.com --project website-relaunch --into WEB
```

`--project` ist der **Bezeichner** aus der Projekt-URL (`…/projects/website-relaunch/…`) oder die numerische Projekt-ID.
Allgemeine Optionen wie `--dry-run`, `--into`, `--create-users` und `--no-attachments` gelten für alle Importer.
`kanban import --help` zeigt sie an.

### Optionen für OpenProject

| Option | Bedeutung |
|---|---|
| `--url` | Basis-URL der OpenProject-Instanz, auch mit Unterpfad (`https://example.com/openproject`) |
| `--project` | Projekt-Bezeichner oder ID (Pflicht) |
| `--token-file` | Datei mit dem API-Schlüssel (Alternative zu `OPENPROJECT_TOKEN`) |
| `--token` | API-Schlüssel direkt (nicht empfohlen, siehe oben) |
| `--versions-as` | `auto` (Standard), `versions` oder `sprints`, siehe unten |
| `--include-closed` | Auch Arbeitspakete in geschlossenen Status übernehmen (Standard `true`; `--include-closed=false` nur offene) |
| `--since` | Nur Arbeitspakete, die seit diesem Datum geändert wurden (`YYYY-MM-DD`) |

## Was wird übernommen?

| OpenProject | Kanban |
|---|---|
| Projekt (Name, Beschreibung) | Projekt; Schlüssel aus dem Bezeichner |
| Status (Reihenfolge, „geschlossen“) | Lanes in derselben Reihenfolge, geschlossene Status werden Erledigt-Lanes. Nur tatsächlich verwendete Status |
| Arbeitspaket: Betreff, Beschreibung | Ticket mit Titel und Markdown-Beschreibung. Die Nummer bleibt erhalten (`#1234` → `WR-1234`), solange sie im Zielprojekt frei ist |
| Typ (Task, Bug, Epic, Phase, Meilenstein …) | wird als Information übernommen; alle Typen werden normale Tickets |
| Priorität | Sofort/Dringend → Kritisch, Hoch → Hoch, Normal → Mittel, Niedrig → Niedrig; unbekannte Prioritäten nach ihrer Reihenfolge |
| Zugewiesen an (sonst Verantwortlich) | Zuständig |
| Autor | Erstellt von |
| Übergeordnetes Arbeitspaket | Subticket, eine Ebene. Tiefere Ebenen werden als „verwandt mit“ ihrem Eltern-Ticket verknüpft |
| Story Points / Geschätzter Aufwand | Schätzung in Story Points, oder in Stunden, wenn das Projekt keine Story Points nutzt |
| Version | Version oder Sprint, siehe unten |
| Kommentare | Kommentare mit Autor und Zeitpunkt. Reine Feldänderungen im Verlauf werden nicht übernommen |
| Anhänge | Anhänge (Datei, Typ, Autor) |
| Beziehungen | blockiert / blockiert durch → „blockiert“; dupliziert → „Duplikat“; alle anderen (folgt, vorher, enthält, Teil von, benötigt, verwandt) → „verwandt mit“ |
| @-Erwähnungen und `#123`-Verweise im Text | `@benutzername` bzw. `WR-123` |
| Erstellt / Aktualisiert | Original-Zeitstempel |

**Nicht übernommen:** benutzerdefinierte Felder, Zeiterfassung (gebuchte Zeiten), Kosten und Budgets, Wiki, Foren, Besprechungen,
Dokumente, Gantt-Abhängigkeiten mit Abständen, Beobachter und Arbeitspaket-Verläufe ohne Kommentar.
Gruppen und Platzhalter-Benutzer als Zuständige werden leer gelassen (mit Warnung).

## Versionen oder Sprints?

OpenProject nutzt **Versionen** sowohl für Releases als auch, im Backlogs-Modul, als **Sprints**. Mit `--versions-as` steuerst du die Zuordnung:

- `auto` (Standard): Nutzt das Projekt Story Points, werden Versionen **mit Start- und Enddatum** zu Sprints, alle anderen zu Versionen.
  Der Import weist in einer Warnung darauf hin. Ohne Story Points bleiben alle Versionen Versionen.
- `versions`: Alle Versionen werden Kanban-Versionen. Geschlossene Versionen gelten als veröffentlicht, das Enddatum wird Releasedatum.
- `sprints`: Alle Versionen werden Sprints.

Sprint-Status: geschlossene oder bereits beendete Versionen → abgeschlossen; laufende → **aktiv** (bei Überschneidungen der zuletzt
gestartete, die übrigen werden geplant); zukünftige → geplant.

## Hinweise

- Bei vielen Arbeitspaketen dauert der Import etwas: Kommentare, Anhänge und Beziehungen werden pro Arbeitspaket abgefragt
  (höchstens 4 Anfragen gleichzeitig). Bei Rate-Limits (HTTP 429/503) wartet der Import automatisch und versucht es erneut.
- Anhänge, die OpenProject in einem externen Speicher (z. B. S3) ablegt, werden ohne API-Schlüssel direkt von dort geladen.
  Der Schlüssel wird nie an einen anderen Server gesendet.
- Fehlermeldungen: **401** = Schlüssel falsch oder abgelaufen; **403** = dem Benutzer fehlen Rechte im Projekt;
  **404** = Projekt-Bezeichner falsch oder der Benutzer ist kein Mitglied.
