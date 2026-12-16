# PK95 Core

Zentrale Weboberfläche für die PK95-Apps: Reverse Proxy, DNS-Filter, Active Directory, Dateiserver, Zeitserver,
Uptime-Monitoring und mehr, verwaltet an einer Stelle. Core läuft als Docker-Container, am einfachsten in einem
Proxmox-LXC. Apps aus dem Katalog installierst du per Klick: Core startet sie als eigene Container daneben, spricht
über eine API mit ihnen und zeigt ihre Seiten direkt in der eigenen Oberfläche.

Alle PK95-Module im Überblick: [pk95.de](https://pk95.de/). Online ausprobieren: [Demo](https://core.demo.pk95.de/) mit Beispieldaten, sie setzt sich jede volle Stunde zurück.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/dashboard-dark.png">
  <img alt="PK95 Core: Dashboard mit Kennzahlen aller Apps" src="docs/screenshots/dashboard-light.png">
</picture>

## Funktionen

- **Apps per Klick:** installieren, starten, stoppen, aktualisieren und entfernen, ohne Kommandozeile.
- **Eine Oberfläche für alles:** die Seiten jeder App erscheinen in der Seitenleiste von Core, im selben Design.
- **Dashboard:** Kennzahlen, Probleme und Warnungen aller Apps auf einen Blick.
- **Updates mit Regeln:** je App nur melden oder automatisch einspielen (Patch, Minor), mit Rückkehr zur vorigen
  Version, wenn die neue nicht startet. Core aktualisiert sich auf dieselbe Weise selbst.
- **Sicherungen** der App-Daten mit Wiederherstellung.
- **Ereignisse und Benachrichtigungen** zentral über Telegram, E-Mail, ntfy oder Webhook.
- **Automatik:** neue Dienste bekommen auf Wunsch Proxy-Host, DNS-Eintrag und Monitor; beim Entfernen räumt Core auf.
- **Anmeldung** mit Passwort oder Passkey (Fingerabdruck, Gesicht, Geräte-PIN).
- **Demo-Modus** mit Beispieldaten zum Ausprobieren, ganz ohne Docker.

## Die Apps

| App | Wofür | Repository |
|---|---|---|
| PK95 Proxy | Reverse Proxy mit Let's Encrypt, Web Application Firewall, Zugriffslisten und Ländersperren | Image `ghcr.io/philippkuhlmann/pk95-proxy` |
| PK95 DNS | DNS-Filter gegen Werbung und Tracker für das ganze Netz, eigene DNS-Zonen | [pk95dns](https://github.com/PhilippKuhlmann/pk95dns) |
| PK95 DynDNS | hält DynDNS-Einträge (IPv4 und IPv6) bei vielen Anbietern aktuell | [pk95dyndns](https://github.com/PhilippKuhlmann/pk95dyndns) |
| PK95 AD | Active-Directory-Domänencontroller (Samba) für Windows-Clients | [pk95ad](https://github.com/PhilippKuhlmann/pk95ad) |
| PK95 File | Dateiserver (Samba) in der PK95-AD-Domäne | [pk95file](https://github.com/PhilippKuhlmann/pk95file) |
| PK95 Time | interner NTP-Zeitserver (chrony) auf eigener IP | [pk95time](https://github.com/PhilippKuhlmann/pk95time) |
| PK95 Uptime | Uptime-Monitoring mit Statusseiten | Image `ghcr.io/philippkuhlmann/pk95-uptime` |
| PK95 ProxApps | Apps als Debian-LXC auf Proxmox VE ausrollen | [proxapps](https://github.com/PhilippKuhlmann/proxapps) |

Jede App läuft auch ohne Core; wie, steht in ihrem Repository. Unter Core sieht das so aus:

```
Proxmox-Host
└─ LXC pk95core (Docker)
   ├─ pk95core        ← diese Oberfläche (Port 8080), steuert Docker über den Socket
   ├─ pk95-proxy      ← PK95 Proxy (Host-Netz, 80/443)
   ├─ pk95-dns        ← PK95 DNS (Host-Netz, 53)
   ├─ pk95-time       ← PK95 Time (Host-Netz, NTP 123/udp auf eigener IP)
   └─ pk95-…          ← weitere Apps im gemeinsamen Netz pk95
```

## Screenshots

Unter **Apps** installierst und aktualisierst du die Apps aus dem Katalog:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/apps-dark.png">
  <img alt="PK95 Core: Apps installieren und aktualisieren" src="docs/screenshots/apps-light.png">
</picture>

Die Seiten einer App, hier PK95 DNS, erscheinen direkt in Core:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/app-page-dark.png">
  <img alt="PK95 Core: Übersicht von PK95 DNS in Core" src="docs/screenshots/app-page-light.png">
</picture>

Anmeldung mit Passwort oder Passkey:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/login-dark.png">
  <img alt="PK95 Core: Anmeldung mit Passwort oder Passkey" src="docs/screenshots/login-light.png">
</picture>

## Installation

Core braucht einen Linux-Rechner mit Docker. Empfohlen ist ein eigener LXC auf Proxmox VE; das Installationsskript
legt ihn mit einem Befehl an. Ohne Proxmox geht es auch von Hand mit Docker Compose.

### Auf Proxmox (ein Befehl, empfohlen)

Auf dem **Proxmox-Host** als `root` in der Shell (Weboberfläche → Node → „Shell“) einfügen:

```bash
bash -c "$(curl -fsSL https://raw.githubusercontent.com/PhilippKuhlmann/pk95core/main/install/proxmox.sh)"
```

Das Skript fragt Schritt für Schritt, Enter übernimmt jeweils den Vorschlag in Klammern:

```
1. Container     CT-ID [nächste freie] · Hostname [pk95core]
2. Ressourcen    CPU-Kerne [2] · RAM in MB [2048] · Disk in GB [16] · Speicher (Auswahlliste)
3. Netzwerk      Bridge (Auswahlliste) · VLAN-Tag [leer] · IP mit Präfix oder dhcp [dhcp] · Gateway
                 Zusammenfassung → Jetzt installieren? [J/n]
```

Ungültige Eingaben (vergebene ID, Hostname mit Großbuchstaben, zu wenig RAM …) werden sofort angemerkt
und neu abgefragt. Danach erledigt das Skript alles allein:

1. lädt bei Bedarf die Debian-13-Vorlage,
2. legt einen unprivilegierten LXC mit Nesting und Keyctl für Docker an, der mit dem Host startet,
3. installiert darin Docker und startet PK95 Core,
4. richtet den SFTP-Zugang `certsync` für die Zertifikate anderer Anwendungen ein (siehe unten),
5. zeigt die Adresse und den **Einrichtungscode** an.

Danach weiter mit [Erste Schritte](#erste-schritte).

**Vorschläge vorbelegen** lassen sich mit Variablen vor dem Befehl. Ohne Terminal (z. B. aus einem anderen Skript)
läuft die Installation mit ihnen ganz ohne Fragen:

```bash
CTID=250 IP=192.0.2.50/24 GW=192.0.2.1 bash -c "$(curl -fsSL https://raw.githubusercontent.com/PhilippKuhlmann/pk95core/main/install/proxmox.sh)"
```

| Variable | Standard | Bedeutung |
|---|---|---|
| `CTID` | nächste freie ID | ID des Containers |
| `CT_HOSTNAME` | `pk95core` | Hostname |
| `CORES` / `MEMORY` / `DISK` | `2` / `2048` / `16` | Kerne, RAM in MB, Disk in GB |
| `STORAGE` | `local-lvm`, sonst `local-zfs`, sonst der erste passende | Speicher für die Disk |
| `TEMPLATE_STORAGE` | `local` | Speicher der Vorlagen |
| `BRIDGE` / `VLAN` | `vmbr0` / – | Netzwerk |
| `IP` / `GW` | `dhcp` / – | feste Adresse mit Präfix (`192.0.2.50/24`) und Gateway |

### Eigenständig mit Docker Compose (ohne Proxmox-Skript)

Auf einem Debian- oder Ubuntu-Rechner (VM, LXC mit Nesting oder Server) mit Docker und dem Compose-Plugin, als `root`:

```bash
mkdir -p /opt/pk95/core /opt/pk95/backups && cd /opt/pk95
curl -fsSL -o docker-compose.yml https://raw.githubusercontent.com/PhilippKuhlmann/pk95core/main/docker-compose.yml
docker compose pull && docker compose up -d
docker logs pk95core | grep Einrichtungscode
```

- Core steuert Docker über den Socket (`/var/run/docker.sock`) und startet die Apps als Container auf demselben Rechner.
  Ein eigener Rechner oder LXC nur für PK95 ist deshalb am sinnvollsten.
- Apps mit Host-Netz (Proxy auf 80/443, DNS auf 53, Time auf 123/udp) brauchen diese Ports auf dem Rechner frei.
- Die Daten liegen unter `/opt/pk95/` (siehe [Datenablage](docs/lxc-setup.md#datenablage)).
- Die einzelnen Schritte, auch zum Anlegen des LXC von Hand, stehen in [docs/lxc-setup.md](docs/lxc-setup.md).

### Erste Schritte

1. `http://<IP>:8080` öffnen, den **Einrichtungscode** eingeben und das Admin-Konto anlegen.
2. Links auf **Apps** gehen und unter **Verfügbar** bei der gewünschten App auf **Installieren** klicken. Core lädt
   das Image, startet den Container und blendet die Seiten der App in der Seitenleiste ein.
3. Was eine App danach noch braucht (eigene IP-Adresse, Domain, Zugangsdaten), fragt sie auf ihren Seiten ab.

### Unter einer Domain mit HTTPS

Läuft Core hinter einem Reverse Proxy, etwa PK95 Proxy, kommen Adresse und Proxy in eine `.env` neben
`docker-compose.yml`:

```bash
APP_URL=https://core.example.com
TRUSTED_PROXIES=192.0.2.5
```

Danach `docker compose up -d`. Erst unter einer Domain mit HTTPS lassen sich **Passkeys** anlegen
(Benutzermenü → **Passwort und Passkeys**). Einzelheiten:
[docs/lxc-setup.md → Hinter einem Reverse Proxy](docs/lxc-setup.md#hinter-einem-reverse-proxy-https).

## Updates

Unter **Apps** zeigt Core neue Versionen von sich selbst und von jeder App. **Aktualisieren** spielt sie ein; unter
**Updates** legst du fest, ob Core nur meldet oder Patch- und Minor-Versionen im Wartungsfenster selbst einspielt.
Startet eine neue Version nicht, kehrt Core zur vorigen zurück.

## Dokumentation

- **Einrichtung von Hand, Datenablage, Reverse Proxy:** [docs/lxc-setup.md](docs/lxc-setup.md)
- **Zertifikate für andere Anwendungen (certsync):** [docs/certsync.md](docs/certsync.md)
- **Vertrag zwischen Core und den Apps:** [docs/app-protocol.md](docs/app-protocol.md)
- **Entwicklung, Demo-Modus, Release, Stand:** [docs/development.md](docs/development.md)

## Entwicklung

```bash
composer install && npm ci && npm run build
cp .env.example .env && php artisan key:generate && touch database/database.sqlite && php artisan migrate
php artisan serve
php artisan test
```

Zum Ausprobieren ohne Docker: `composer demo` startet Core auf http://127.0.0.1:18099 mit Beispieldaten
(Benutzer `demo`, Passwort `pk95-demo-2026`). Alle Screenshots oben stammen aus diesem Demo-Modus. Mehr in
[docs/development.md](docs/development.md).

Neue App: `catalog/<id>.yaml`, ein Modul in `app/Modules/<App>/` und der Eintrag in `config/pk95.php`.

## Lizenz

PK95 Core ist freie Software unter der [GNU Affero General Public License, Version 3](LICENSE)
(AGPL-3.0-only), Copyright © 2026 Philipp Kuhlmann. Du darfst es nutzen, ändern und weitergeben. Gibst du es weiter
oder bietest du eine geänderte Version über ein Netzwerk an, gehört der Quellcode unter derselben Lizenz dazu.
Mitgelieferte Bibliotheken, Schriften und Daten behalten ihre eigenen Lizenzen.
