# Benachrichtigungen in der App

Neben E-Mails gibt es eine **Glocke** in der Seitenleiste (auf dem Handy in der Kopfleiste). Der rote Zähler zeigt ungelesene Benachrichtigungen; derselbe Zähler steht im Browser-Tab, z. B. „(3) Kanban“.

## Wann gibt es eine Benachrichtigung?

Dieselben Ereignisse wie bei E-Mails, an alle Beteiligten außer der Person, die die Änderung gemacht hat:

| Ereignis | Wer wird benachrichtigt |
|---|---|
| Ticket wird dir zugewiesen | die neue zuständige Person |
| Statuswechsel (Lane) | Beobachter des Tickets |
| Neuer Kommentar | Beobachter des Tickets |
| @Erwähnung in einem Kommentar | die erwähnte Person (statt „Kommentar“, damit nichts doppelt kommt) |
| GitLab-Ereignisse (wenn die Integration aktiv ist) | Beobachter des Tickets |

Beobachter sind Ersteller, Zuständige, Kommentierende und Erwähnte. Über das Augen-Symbol im Ticket kann man selbst beobachten oder aufhören.

In-App-Benachrichtigungen sind immer aktiv. Der Schalter „E-Mail-Benachrichtigungen“ im Profil betrifft nur E-Mails.

## Bedienung

- Klick auf die Glocke öffnet die Liste, gruppiert nach **Heute** und **Früher**.
- Klick auf einen Eintrag öffnet das Ticket und markiert alle ungelesenen Einträge dieses Tickets als gelesen.
- **Alle als gelesen markieren** und **Nur ungelesene** oben in der Liste.
- `Esc` oder ein Klick daneben schließt die Liste.
- Neue Benachrichtigungen erscheinen sofort (Live-Stream), auch in mehreren offenen Tabs.

## Datenschutz & Aufbewahrung

- Man sieht nur eigene Benachrichtigungen. Verliert man den Zugriff auf ein Projekt, werden dessen Benachrichtigungen ausgeblendet; wird ein Ticket gelöscht, verschwinden sie.
- Gelesene Benachrichtigungen werden nach 90 Tagen gelöscht, pro Person bleiben höchstens die neuesten 500.

## API

| Methode | Pfad | Beschreibung |
|---|---|---|
| GET | `/api/notifications?limit=50&before=<id>&unread=1` | `{unread, items[], has_more}`; `items`: `id, kind, issue_key, issue_title, project_key, actor_id, actor_name, detail, read, created_at` (neueste zuerst, `limit` max. 100) |
| POST | `/api/notifications/read` | `{"ids":[1,2]}` oder `{"all":true}`; antwortet mit `{unread}` |
| GET | `/api/me/events` | Server-Sent Events des eigenen Benutzers: `{"type":"notification"}` bei jeder Änderung |

`kind` ist `assigned`, `status`, `comment`, `mention` oder ein neuerer Typ wie `gitlab_mr`. Clients sollten unbekannte Typen allgemein anzeigen.
