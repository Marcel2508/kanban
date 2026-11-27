# Ticket-Verknüpfungen

Tickets desselben Projekts lassen sich verknüpfen:

| Art | Bedeutung aus Sicht des Tickets |
|---|---|
| **Blockiert von** | Dieses Ticket kann erst weiter, wenn das andere erledigt ist |
| **Blockiert** | Das andere Ticket wartet auf dieses |
| **Duplikat von** | Dieses Ticket beschreibt dasselbe wie das andere |
| **Hat Duplikat** | Das andere Ticket ist ein Duplikat von diesem |
| **Verwandt mit** | Lose Beziehung, in beide Richtungen |

**Bedienung:** Im Ticket-Panel unter *Verknüpfungen* → „+ Verknüpfung“, Art wählen, dann das Ticket per Key oder Titel suchen. Das × an einem Eintrag entfernt die Verknüpfung (Mitglieder und Owner; Betrachter sehen sie nur).

**Blockiert-Anzeige:** Ein Ticket gilt als blockiert, solange mindestens ein Ticket, das es blockiert, nicht in einer Erledigt-Lane liegt. Blockierte Tickets zeigen ein Schloss auf der Board-Karte und in der Backlog-Zeile (Tooltip „Blockiert von WR-3, WR-7“) sowie einen Hinweis im Panel. Hinzufügen und Entfernen erscheint im Verlauf beider Tickets.

## API

| Methode | Pfad | Beschreibung |
|---|---|---|
| GET | `/api/projects/{key}/links` | Alle Verknüpfungen des Projekts: `id`, `type` (`blocks`, `duplicates`, `relates`), `source_key`, `target_key`, `source_id`, `target_id`, `created_at` |
| POST | `/api/issues/{KEY-n}/links` | `{target_key, type}`; `type`: `blocks`, `blocked_by`, `duplicates`, `duplicated_by`, `relates` (alternativ `direction: "incoming"`). Fehler: 400 (gleiches Ticket, anderes Projekt), 409 `link_exists` |
| DELETE | `/api/links/{id}` | Verknüpfung entfernen |

Gespeichert wird jede Verknüpfung einmal mit Richtung (`source` blockiert/dupliziert `target`); `blocked_by` und `duplicated_by` werden beim Anlegen umgedreht. Löscht man ein Ticket, verschwinden seine Verknüpfungen mit.

## MCP

- `get_issue` liefert `links` (`type` aus Sicht des Tickets, `key`, `title`, `status`) und `issue.blocked_by`.
- `list_issues` hat den Filter `blocked` (`true`/`false`) und gibt pro Ticket `blocked_by` zurück.
- `link_issues {issue_key, type, other_key}` und `unlink_issues {issue_key, other_key, type?}`.
