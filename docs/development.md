# Entwicklung

## Demo-Modus

```bash
composer demo        # oder: php artisan pk95:demo [--port=18099] [--host=127.0.0.1]
```

Startet Core auf http://127.0.0.1:18099 mit Beispieldaten der erfundenen Muster GmbH. Docker, Proxmox und die
App-Container werden dafür nicht gebraucht. Alle Apps mit Core-Modul laufen (Proxy, DNS, DynDNS, AD, File, Time,
Uptime, ProxApps), dazu Ereignisse, Benachrichtigungskanäle, Sicherungen und die Automatik. Anmeldung: Benutzer `demo`,
Passwort `pk95-demo-2026`. Die Anmeldeseite zeigt beides im Demo-Modus an.

- Eingeschaltet wird er nur mit `PK95_DEMO=1` (`1`, `true`, `yes`, `on`). Das setzt `pk95:demo` selbst, `.env`
  bleibt unberührt. Dann beantwortet `App\Demo\DemoBackend` jede HTTP-Anfrage von Core: Docker über
  `App\Demo\DemoDocker` (alle Container laufen), die App-APIs über `app/Demo/Apps/*Demo.php`. Andere Ziele wie
  Registries oder Benachrichtigungsdienste bekommen eine leere Antwort, nichts verlässt den Rechner.
- Schreibende Aktionen melden Erfolg, ändern aber nichts. Jobs laufen synchron (`QUEUE_CONNECTION=sync`).
- Die Daten liegen in `storage/demo/` (SQLite, App-Schlüssel; per `storage/demo/.gitignore` ignoriert). Bei jedem
  Start wird die Datenbank neu angelegt (`database/seeders/DemoSeeder.php`), damit alle Zeiten aktuell sind.
- Die Demo ist nur lesbar: Speichern, Ändern und Löschen antwortet mit „In der Demo nicht möglich.“
  (`App\Demo\DemoLock`). Gesperrt ist alles, was dort nicht ausdrücklich erlaubt ist. Zum Entwickeln hebt
  `PK95_DEMO_WRITABLE=1 composer demo` das auf; auf einem öffentlichen Server nie setzen.
- Im Container: `docker run -e PK95_DEMO=1 ghcr.io/philippkuhlmann/pk95core` startet dieselbe Demo, die Daten liegen
  dann in `/tmp/pk95-demo` und werden bei jedem Start neu angelegt. Den Demoserver mit Core und allen Apps beschreibt
  [deploy/demo/README.md](../deploy/demo/README.md).
- Eine neue App bekommt ihre Demo-Daten in `app/Demo/Apps/<App>Demo.php` (eingetragen in `DemoBackend::APPS`)
  und einen Test in `tests/Feature/Demo/`.

**Release:** Ein Git-Tag `v1.2.3` baut das Image als `1.2.3`, `1.2` und `latest`, mit der Version im Image
(`PK95_VERSION`). Pushes auf `main` bauen nur `main` und `sha-…`, laufende Installationen bekommen davon nichts.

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
