# Konfiguration

Kanban wird fast vollständig **im Admin-Menü** eingerichtet. Änderungen wirken sofort, ohne Neustart.

## Was bleibt als Umgebungsvariable?

| Variable | Zweck |
|---|---|
| `PORT` | Port, auf dem der Server lauscht (im Container fest `8080`) |
| `DATA_DIR` | Datenverzeichnis (im Container fest `/data`) |
| `SETUP_TOKEN` | *Optional, empfohlen bei öffentlich erreichbaren Instanzen.* Muss bei der Ersteinrichtung eingegeben werden, damit niemand anderes eine frisch gestartete Instanz übernimmt. Wird nur gebraucht, bis der erste Admin existiert. |

Die `docker-compose.yml` enthält deshalb nur Port, Volume, Härtung und optional `SETUP_TOKEN`.

## Admin-Menü

**Administration → Allgemein**
- **Öffentliche Adresse**: die URL, unter der Kanban erreichbar ist, z. B. `https://kanban.example.com`. Wird bei der Ersteinrichtung automatisch aus der Adresse im Browser übernommen. Sie wird verwendet für Links in E-Mails, die SSO-Redirect-URI, GitLab-Webhook-URLs, die MCP-Origin-Prüfung sowie für sichere Cookies und HSTS (bei `https://`).
- **Maximale Dateigröße** für Anhänge und eingefügte Bilder (1–1024 MB, Standard 25).

**Administration → E-Mail**
- SMTP-Server, Port, Verschlüsselung (STARTTLS / TLS / keine), Benutzername, Passwort, Absender.
- „Test-E-Mail senden“ prüft die gespeicherten Einstellungen.
- Leerer Server = kein E-Mail-Versand. In-App-Benachrichtigungen funktionieren trotzdem.

**Administration → Anmeldung & SSO**
- SSO an/aus, Issuer-URL, Client-ID, Client-Secret, Button-Beschriftung, Scopes.
- „Verbindung prüfen“ führt die OIDC-Discovery gegen die eingetragene Issuer-URL aus (auch vor dem Speichern).
- Die Redirect-URI zum Eintragen beim Anbieter wird angezeigt.
- Konten: automatisch anlegen, per E-Mail verknüpfen, E-Mail-Adressen vertrauen, erlaubte Domains, Admin-Gruppe, Gruppen-Claim.
- Passwort-Login an/aus. Ausgeschaltet bleibt er für Admins als Notfallzugang. Das wirkt nur, solange SSO aktiv ist.
- Details und Beispiele für Keycloak, Authelia, Authentik und GitLab: [oidc.md](oidc.md).

**Administration → Sicherheit**
- **Läuft hinter einem Reverse Proxy**: nutzt `X-Forwarded-For` / `X-Real-IP` als Client-Adresse für die Login-Sperre. Nur einschalten, wenn wirklich ein Proxy davor sitzt, sonst können Angreifer ihre Adresse fälschen. Die Seite warnt, wenn die aktuelle Anfrage keinen Proxy-Header trägt.
- Anzeige: Client-Adresse, wie Kanban sie sieht, sowie der Status von sicheren Cookies und HSTS (beide automatisch bei einer `https://`-Adresse).

**Administration → Erscheinungsbild**
- App-Name, Akzentfarbe, Logo, siehe [theming.md](theming.md).

## Passwörter und Secrets

Das SMTP-Passwort und das OIDC-Client-Secret werden **verschlüsselt** in der Datenbank gespeichert (AES-256-GCM). Den Schlüssel legt Kanban beim ersten Start als `DATA_DIR/secret.key` an (Rechte `0600`). Die Oberfläche und die API geben diese Werte nie zurück, sie zeigen nur „gesetzt“. Ein Secret ändern: neuen Wert eintragen. Entfernen: „Entfernen“.

> **Backup:** Sichere immer das komplette Datenverzeichnis **inklusive `secret.key`**. Ohne den Schlüssel lassen sich die gespeicherten Secrets nicht mehr entschlüsseln, sie müssen dann im Admin-Menü neu eingetragen werden. Alle übrigen Daten bleiben lesbar.

## Umstieg von Umgebungsvariablen (ältere Installationen)

Frühere Versionen wurden über Umgebungsvariablen konfiguriert (`APP_URL`, `APP_NAME`, `MAX_UPLOAD_MB`, `TRUST_PROXY`, `COOKIE_SECURE`, `SMTP_*`, `OIDC_*`, `PASSWORD_LOGIN`). Diese werden **weiterhin als Startwerte gelesen**, es bricht also nichts:

- **Allgemein, Sicherheit, Erscheinungsbild:** pro Feld gilt der Wert aus dem Admin-Menü, sonst die Umgebungsvariable, sonst der Standard.
- **E-Mail, Anmeldung & SSO:** Solange der Bereich nie im Admin-Menü gespeichert wurde, gelten die Umgebungsvariablen. Im Admin-Menü sind sie mit „aus Umgebungsvariable“ markiert. Beim **ersten Speichern** werden alle Werte inklusive Secret übernommen. Ab dann gelten für diesen Bereich nur noch die gespeicherten Werte, sodass sich Felder auch leeren lassen.

Empfohlener Umstieg: Admin-Menü öffnen, jeden Bereich einmal prüfen und speichern, danach die alten Variablen aus `docker-compose.yml` bzw. `.env` entfernen.
