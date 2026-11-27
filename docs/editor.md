# Editor: Bilder einfügen und Checklisten

Beschreibungen, Kommentare und der „Neues Ticket“-Dialog nutzen einen gemeinsamen Markdown-Editor.

**Toolbar und Tastenkürzel (im Textfeld)**

| Aktion | Kürzel |
|---|---|
| Fett / Kursiv / Code | `⌘/Strg+B` / `⌘/Strg+I` / `⌘/Strg+E` |
| Link | `⌘/Strg+K` |
| Aufzählung, nummerierte Liste, Checkliste, Zitat | Toolbar |
| Listen ein- und ausrücken | `Tab` / `Shift+Tab` (nur in Listenzeilen, sonst normaler Fokuswechsel) |
| Speichern / Senden | `⌘/Strg+Enter` |
| Bearbeiten abbrechen (Beschreibung) | `Esc` |

`Enter` in einer Liste oder Checkliste legt automatisch den nächsten Punkt an. `Enter` auf einem leeren Punkt beendet die Liste. Mit „Vorschau“ siehst du das Ergebnis vor dem Speichern. `@` schlägt Projektmitglieder vor.

**Bilder und Dateien**
- Screenshot mit `⌘/Strg+V` einfügen oder Dateien ins Textfeld ziehen. Sie werden als Anhang des Tickets hochgeladen und erscheinen direkt im Text (Bilder als Vorschau, andere Dateien als Link).
- Es gilt das Upload-Limit (*Administration → Allgemein → Maximale Dateigröße*).
- Im „Neues Ticket“-Dialog werden eingefügte Bilder hochgeladen, sobald das Ticket angelegt ist.
- Ein Klick auf ein Bild öffnet es in voller Größe.
- Externe Bilder (fremde Server) werden aus Sicherheitsgründen nur als Link angezeigt.

**Klickbare Checklisten**
- `- [ ] Aufgabe` wird zu einer Checkbox. Abhaken speichert sofort, ohne den Bearbeiten-Modus.
- In der Beschreibung darf jeder mit Bearbeitungsrecht abhaken. In Kommentaren nur der Autor des Kommentars.
- Betrachter sehen die Checkboxen nur, ohne sie ändern zu können.
- Checkboxen in Code-Blöcken bleiben Text.
