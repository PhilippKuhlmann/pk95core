# Entwicklung

Core ist ein einzelnes Go-Programm, die Oberfläche ist darin eingebaut. Gebraucht werden Go und Node.js (nur für
Stile und Skripte).

```bash
npm ci && npm run build      # Stile und Skripte nach public/build, vor dem ersten Start
go run .                     # Core auf Port 8080
go vet ./... && go test ./...
```

- Die Seiten sind [templ](https://templ.guide)-Dateien (`.templ`). Nach einer Änderung `templ generate` ausführen und
  die erzeugte `_templ.go` mit einchecken.
- `npm run watch` baut Stile und Skripte bei jeder Änderung neu.
- Das Aussehen kommt aus dem PK95 Design in `public/pk95/`. Der Ordner ist eine Kopie und wird nicht hier geändert.
  Farben, Knöpfe, Tabellen und Fenster nur über die Bausteine in `internal/ui` und die `pk-`-Klassen.
- Aufbau, Pakete und die Regeln für eine Seite stehen in [go-rewrite.md](go-rewrite.md) (englisch).

**Neue App:** `catalog/<id>.yaml`, das Modul in `internal/apps/modules.go`, die Seiten in `internal/modules/<app>/`,
angemeldet in `internal/web/web.go`, und Beispieldaten in `internal/demo/<app>.go`.

## Einstellungen

Die Umgebungsvariablen einer Installation stehen in `docker-compose.yml`. Zum Entwickeln sind dazu nützlich:

| Variable | Standard | Bedeutung |
|---|---|---|
| `PK95_LISTEN` | `:8080` | Adresse und Port |
| `PK95_STORAGE` | `/app/storage` | Ordner für Datenbank und Schlüssel |
| `PK95_DOCKER_SOCKET` | `/var/run/docker.sock` | Docker Engine API |
| `PK95_CATALOG` | eingebaut | Ordner mit einem anderen App-Katalog |

## Demo-Modus

```bash
PK95_DEMO=1 PK95_LISTEN=127.0.0.1:18099 go run .
```

Startet Core auf http://127.0.0.1:18099 mit Beispieldaten der erfundenen Muster GmbH. Docker, Proxmox und die
App-Container werden dafür nicht gebraucht. Alle Apps mit Core-Modul laufen (Proxy, DNS, DynDNS, AD, File, Time,
Uptime, ProxApps), dazu Ereignisse, Benachrichtigungskanäle, Sicherungen und die Automatik. Anmeldung: Benutzer `demo`,
Passwort `pk95-demo-2026`. Die Anmeldeseite zeigt beides im Demo-Modus an.

- Eingeschaltet wird er nur mit `PK95_DEMO=1` (`1`, `true`, `yes`, `on`). Dann beantwortet `internal/demo` jede Anfrage
  von Core an Docker und an die Apps selbst. Nichts verlässt den Rechner.
- Datenbank und Schlüssel liegen in einem neuen temporären Ordner. Jeder Start beginnt frisch, eine vorhandene
  Installation wird nie angefasst.
- Die Demo ist nur lesbar: Speichern, Ändern und Löschen antwortet mit „In der Demo nicht möglich.“ Gesperrt ist alles,
  was nicht ausdrücklich erlaubt ist. Zum Entwickeln hebt `PK95_DEMO_WRITABLE=1` das auf; auf einem öffentlichen Server
  nie setzen.
- Im Container: `docker run -e PK95_DEMO=1 ghcr.io/philippkuhlmann/pk95core` startet dieselbe Demo. Den Demoserver mit
  Core und allen Apps beschreibt [deploy/demo/README.md](../deploy/demo/README.md).

## Release

Ein Git-Tag `v1.2.3` baut das Image als `1.2.3`, `1.2` und `latest`, mit der Version im
Programm. Pushes auf `main` bauen nur `main` und `sha-…`, laufende Installationen bekommen davon nichts.

```bash
git tag v1.2.3 && git push origin v1.2.3
```

## Stand

- [x] Phase 1: Grundgerüst: Setup/Login, Katalog, Container-Lebenszyklus über die Docker API, dynamische Seitenleiste, Modul-Schnittstelle
- [x] Phase 2: PK95 Uptime anbinden (Core-Modus in der App, Modul `Uptime`)
- [x] Phase 3: Ereignisse und zentrale Benachrichtigungen (Telegram, E-Mail, ntfy, Webhook), Update-Prüfung
  gegen die Registry mit Regeln und Rückkehr bei Fehlern, Sicherungen der App-Volumes mit Wiederherstellung
- [x] Phase 4: ProxApps anbinden (alle Seiten über eine Komponenten-Brücke)
- [x] Phase 5: PK95 Proxy containerisieren und anbinden (Modul `Proxy`, Core-Modus im Panel)
- [x] Automatik: Mit ProxApps ausgerollte Apps bekommen einen Proxy-Host (aktiv, sobald DNS passt), einen
  DNS-Eintrag in PK95 DNS (A/AAAA: gleiche Domain → LAN-IP des Proxy, dort als „von Core“ markiert) und
  Monitore in PK95 Uptime; beim Entfernen
  räumt Core alles wieder ab
- [x] Phase 6: PK95 DNS anbinden (DNS-Filter wie AdGuard Home / Pi-hole, Repo pk95dns, Modul `Dns`;
  verschlüsselte Upstreams über DoH, DoH3, DoQ und DoT)
- [x] PK95 DNS als vollwertiger DNS-Server: eigene Zonen und Einträge (A, AAAA, CNAME, MX, TXT, SRV, PTR) unter
  „DNS-Einträge“; das Modul braucht PK95 DNS ab 1.1.0
- [x] Core aktualisiert sich selbst: unter Apps → PK95 Core, mit Rückkehr zur vorigen Version, wenn die neue
  nicht startet
- [x] PK95 Time anbinden (NTP-Server mit chrony auf eigener IP, Repo pk95time, Modul `Time`): Zeitquellen,
  Clients, Anleitungen für Windows, Linux, macOS und Router, DNS-Eintrag in PK95 DNS
