# Erscheinungsbild (Theming)

Unter **Administration → Erscheinungsbild** passen Admins das Aussehen der Instanz an. Änderungen gelten sofort für alle Benutzer – auch auf der Anmelde- und Einrichtungsseite. Offene Tabs übernehmen sie spätestens, wenn das Fenster wieder in den Vordergrund kommt.

| Einstellung | Wirkung |
|---|---|
| **Name der App** | Seitenleiste, mobiler Header, Browser-Tab, Anmeldeseite, Titel des MCP-Servers, Absendername und Betreff von E-Mails. Leer = Standard „Kanban“ (bzw. die alte Umgebungsvariable `APP_NAME`, falls gesetzt). |
| **Akzentfarbe** | Buttons, Links, aktive Tabs, Badges, Fokusrahmen, Favicon. Zehn Vorschläge oder eine eigene Farbe (Hex). Aus der Farbe werden automatisch Varianten für Hell und Dunkel berechnet: Buttons erreichen mindestens 4,5:1 Kontrast zur Schrift (wenn nötig wird die Farbe leicht abgedunkelt oder die Schrift dunkel), farbiger Text mindestens 4,5:1 zum Hintergrund. Eine Live-Vorschau zeigt beide Modi. |
| **Logo** | PNG, JPEG oder WebP, max. 1 MB und 2048 × 2048 px. Ersetzt das Standard-Icon in Seitenleiste, mobilem Header, Anmeldeseite und Favicon. Ein **breites Logo** (Seitenverhältnis über 2:1, z. B. ein Schriftzug) ersetzt zusätzlich den Namen; ein quadratisches erscheint neben dem Namen. |

**Auf Standard zurücksetzen** entfernt Name, Farbe und Logo wieder.

## Technik

- Gespeichert in der Tabelle `app_settings` (Schlüssel `theme.app_name`, `theme.accent`, `theme.logo_mime`, `theme.version`); das Logo liegt unter `DATA_DIR/branding/logo`.
- `GET /api/theme` (öffentlich) liefert `{app_name, default_app_name, accent, logo_url, version}`; `GET /api/theme/logo?v=<version>` liefert das Logo (lange gecacht, die Version ändert sich bei jeder Anpassung).
- Ändern nur für Admins: `PUT /api/admin/theme {app_name?, accent?}` (leere Werte = Standard), `POST /api/admin/theme/logo` (multipart, Feld `file`), `DELETE /api/admin/theme/logo`.
- Sicherheit: Der Dateityp wird aus dem Inhalt erkannt, nicht aus Dateiname oder Header; SVG und HTML werden abgelehnt. Das Logo wird mit `nosniff` und einer Sandbox-CSP ausgeliefert. Die Farbe muss ein Hex-Wert `#rrggbb` sein.
- Frontend: `src/features/theme/` – `color.ts` (Kontrast-Berechnung), `api.ts` (lädt das Theme, setzt CSS-Variablen und Favicon), `Brand.tsx` (Logo/Name), `AppearanceSettings.tsx` (Admin-Tab).
