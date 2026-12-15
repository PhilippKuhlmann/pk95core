# PK95 Demoserver

Core, alle Apps und die eigenständigen Programme (ProxBackup, Monitoring, Zentrale, Patch) im
Demo-Modus (`PK95_DEMO=1`) auf einem eigenen LXC, damit Besucher der
PK95-Webseite alles anklicken können. Nur Beispieldaten, nichts verlässt die Container, keine
Volumes. Jede Stunde startet `pk95-demo-reset.timer` alle Container neu: Danach ist alles wieder
im Ausgangszustand und auf dem neuesten Release.

Besucher können alles ansehen, aber nichts speichern, ändern, löschen oder hochladen: Core und die
Apps antworten darauf mit „In der Demo nicht möglich.“

Anmeldung überall: Benutzer `demo`, Passwort `pk95-demo-2026` (steht auf jeder Anmeldeseite).

## Ports

| Oberfläche | Port auf dem LXC | Beispieladresse |
|---|---|---|
| Core | 18080 | `https://demo.example.com` |
| Time | 18123 | `https://time.demo.example.com` |
| AD | 18389 | `https://ad.demo.example.com` |
| DNS | 18053 | `https://dns.demo.example.com` |
| DynDNS | 18470 | `https://dyndns.demo.example.com` |
| File | 18445 | `https://file.demo.example.com` |
| Proxy | 18090 | `https://proxy.demo.example.com` |
| Uptime | 13001 | `https://uptime.demo.example.com` |
| ProxApps | 18081 | `https://proxapps.demo.example.com` |
| ProxBackup | 18007 | `https://proxbackup.demo.example.com` |
| Monitoring | 18443 | `https://monitoring.demo.example.com` |
| Zentrale | 18097 | `https://zentrale.demo.example.com` |
| Patch | 18446 | `https://patch.demo.example.com` |

## Einrichten

1. Unprivilegierter LXC (Debian, 2 Kerne, 4 GB RAM, 16 GB Platte, `nesting=1`) mit Docker und
   dem Compose-Plugin. Kein Docker-Socket nach außen, keine Freigaben.
2. Dateien nach `/opt/pk95-demo`:

   ```bash
   mkdir -p /opt/pk95-demo && cd /opt/pk95-demo
   for f in compose.yaml .env.example pk95-demo-reset.service pk95-demo-reset.timer pk95-demo-egress.service; do
     curl -fsSLO "https://raw.githubusercontent.com/PhilippKuhlmann/pk95core/main/deploy/demo/$f"
   done
   cp .env.example .env   # echte Adressen und die IP des Proxys eintragen
   ```

3. Starten und den stündlichen Neustart einschalten:

   ```bash
   docker compose up -d
   cp pk95-demo-reset.service pk95-demo-reset.timer /etc/systemd/system/
   systemctl daemon-reload && systemctl enable --now pk95-demo-reset.timer
   ```

4. Ausgehende Verbindungen der Container sperren (Antworten an Besucher bleiben erlaubt, auch
   der Weg ins LAN ist zu). Die Images holt der Host selbst, das bleibt möglich:

   ```bash
   cp pk95-demo-egress.service /etc/systemd/system/
   systemctl daemon-reload && systemctl enable --now pk95-demo-egress.service
   ```

5. In PK95 Proxy je Oberfläche einen Host anlegen: Name aus `.env`, Ziel `<LXC-IP>:<Port>`.
   Den LXC von außen nur über den Proxy erreichbar machen.

## Hinweise

- ProxBackup hat für die Demo ein eigenes Image (`pk95proxbackup-demo`), darin ist der Demo-Modus
  fest eingebaut. Die übrigen laufen mit ihrem normalen Image.
- Monitoring legt beim Start 30 Tage Verlauf an und ist nach einem Neustart erst nach etwa einer
  halben Minute erreichbar.
- Die Oberflächen der Apps laufen im Demo-Modus ohne Core-Token; Core selbst bildet Docker und
  die Apps nach (`App\Demo`), auch er ist mit den Apps auf dem LXC nicht verbunden.
- Fehlversuche beim Anmelden zählen je Besucher, solange `DEMO_TRUSTED_PROXIES` die Adresse des
  Proxys enthält. Ohne sie würden acht Fehlversuche die Anmeldung für alle sperren.
