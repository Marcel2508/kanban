# GitLab-Integration

Optional pro Projekt. Merge Requests und Commits werden automatisch mit Tickets verknüpft. Auf Wunsch verschieben sich Tickets beim Öffnen oder Mergen eines MR in eine andere Lane.

## Einrichten

1. **Kanban:** *Projekteinstellungen → GitLab-Integration*.
   - Integration aktivieren und speichern.
   - Optional die Lanes für „MR geöffnet“ (z. B. *Review*) und „MR gemergt“ (z. B. *Erledigt*) wählen.
   - „Secret erzeugen“ klicken. Das Secret wird **nur einmal** angezeigt.
2. **GitLab:** *Settings → Webhooks → Add new webhook*.
   - **URL:** die angezeigte Webhook-URL, `https://<kanban>/api/webhooks/gitlab/<KEY>`
     (sie ergibt sich aus der öffentlichen Adresse unter *Administration → Allgemein*; dort muss die von GitLab aus erreichbare URL stehen)
   - **Secret token:** das erzeugte Secret
   - **Trigger:** *Push events* und *Merge request events*
3. Mit *Test → Push events* prüfen, ob „Letztes Ereignis“ in den Einstellungen aktualisiert wird.

Nur Projekt-Owner und Admins können die Integration ändern. Mitglieder und Betrachter sehen die Einstellungen ohne Secret.

## Wie Tickets erkannt werden

Der Ticket-Key des Projekts (z. B. `WEB-12`, Groß-/Kleinschreibung egal) wird gesucht in:

| Ereignis | Durchsucht |
|---|---|
| Merge Request | Titel, Beschreibung, Source-Branch (z. B. `feature/web-12-login`) |
| Push | jede Commit-Nachricht (höchstens 100 Commits pro Push) |

Es werden nur Tickets **dieses** Projekts verknüpft. Keys anderer Projekte und `XWEB-12` werden ignoriert. Mehrere Keys in einem MR verknüpfen mehrere Tickets.

## Automatische Lane-Wechsel

| MR-Aktion | Wirkung |
|---|---|
| geöffnet / wieder geöffnet | Ticket → Lane „MR geöffnet“ (falls gesetzt) |
| gemergt | Ticket → Lane „MR gemergt“ (falls gesetzt) |
| aktualisiert, geschlossen | nur der Link wird aktualisiert, kein Lane-Wechsel |

- Ein Wechsel erscheint im Ticket-Verlauf ohne Benutzer und löst Live-Update und Benachrichtigung aus (Absender „GitLab“).
- Steht das Ticket schon in der Ziel-Lane, passiert nichts. Wiederholt zugestellte Webhooks sind damit unschädlich.
- Pushes verschieben nie.

## Im Ticket

Das Ticket-Panel zeigt unter „GitLab“:
- **Merge Requests** mit Status (offen, gemergt, geschlossen), `gruppe/projekt!iid`, Autor und Link
- **Commits** mit Kurz-SHA, erster Zeile der Nachricht und Link

## Sicherheit

- Der Webhook ist nur mit gültigem `X-Gitlab-Token` erreichbar; Session-Cookies genügen nicht.
- Unbekanntes Projekt, deaktivierte Integration und falsches Secret liefern dieselbe Antwort (401). So lässt sich nicht herausfinden, welche Projekte es gibt.
- Fehlversuche werden pro IP begrenzt (429).
- Gespeichert wird nur der SHA-256-Hash des Secrets. Neu erzeugen macht das alte Secret sofort ungültig.
- Payloads über 1 MB werden abgelehnt (413).
- Links aus GitLab werden nur übernommen, wenn sie mit `http(s)://` beginnen.

## API

| Methode | Pfad | Rechte |
|---|---|---|
| GET | `/api/projects/{key}/gitlab` | Projektmitglied |
| PUT | `/api/projects/{key}/gitlab` | Owner: `enabled`, `repo_url`, `open_lane_id`, `merged_lane_id`, `link_commits` (`null` = nicht verschieben) |
| POST | `/api/projects/{key}/gitlab/secret` | Owner; liefert `secret` einmalig |
| GET | `/api/issues/{KEY-n}/refs` | Leserecht auf das Ticket |
| POST | `/api/webhooks/gitlab/{key}` | `X-Gitlab-Token` |
