# PK95 Core im Proxmox-LXC einrichten

## 1. LXC anlegen (auf dem Proxmox-Host)

Debian 13, unprivileged, mit Nesting (für Docker) und keyctl. VMID, Template-Name und Speicher an die eigene Umgebung anpassen:

```bash
pct create 950 local:vztmpl/debian-13-standard_13.1-2_amd64.tar.zst \
  --hostname pk95core --cores 2 --memory 2048 --swap 512 \
  --rootfs local-lvm:16 --net0 name=eth0,bridge=vmbr0,ip=dhcp \
  --unprivileged 1 --features nesting=1,keyctl=1 --onboot 1
pct start 950
```

> Später läuft PK95 Proxy mit `network_mode: host` und eigener Firewall (nftables) in diesem LXC.
> Ob das unprivileged klappt, prüfen wir am Anfang von Phase 5. Notfalls wird der LXC privileged.

## 2. Docker installieren (im LXC)

```bash
apt update && apt install -y ca-certificates curl
install -m 0755 -d /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/debian/gpg -o /etc/apt/keyrings/docker.asc
echo "deb [signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/debian $(. /etc/os-release && echo $VERSION_CODENAME) stable" \
  > /etc/apt/sources.list.d/docker.list
apt update && apt install -y docker-ce docker-ce-cli containerd.io docker-compose-plugin
```

## 3. Core starten

`docker-compose.yml` aus diesem Repository nach `/opt/pk95/` kopieren, dann:

```bash
mkdir -p /opt/pk95/core /opt/pk95/backups
cd /opt/pk95 && docker compose up -d
docker logs pk95core | grep Einrichtungscode
```

Danach `http://<LXC-IP>:8080` öffnen, den Einrichtungscode eingeben und das Admin-Konto anlegen.

### Hinter einem Reverse Proxy (HTTPS)

Läuft Core unter einer Domain hinter einem Proxy, kommen Adresse und Proxy in eine `.env` neben
`docker-compose.yml`, danach `docker compose up -d`:

```bash
APP_URL=https://core.example.de
TRUSTED_PROXIES=192.168.1.5         # IP des Proxys (Beispiel), kommagetrennt auch mehrere
# SESSION_SECURE_COOKIE=true        # Login dann nur noch über HTTPS, nicht mehr über die LXC-IP
```

Ohne `TRUSTED_PROXIES` ignoriert Core `X-Forwarded-Proto` und erzeugt `http://`-Links: Der Browser
blockiert dann Stylesheet und Skripte als gemischte Inhalte.

**Passkeys:** Unter *Benutzermenü → Passwort und Passkeys* lässt sich die Anmeldung per Fingerabdruck, Gesicht
oder Geräte-PIN einrichten. Das geht nur über HTTPS und nur unter genau der Adresse in `APP_URL`, nicht über die
LXC-IP. Ändert sich die Domain, gelten die alten Passkeys nicht mehr; das Passwort funktioniert immer.

## Datenablage

| Pfad im LXC | Inhalt |
|---|---|
| `/opt/pk95/core` | Core: SQLite-Datenbank, Anwendungsschlüssel (`app/private/app.key`). Ordner 0750, Dateien 0640, Schlüssel 0600 (setzt Core bei jedem Start) |
| `/srv/pk95/certs/<domain>/` | Let's-Encrypt-Zertifikate für andere Anwendungen (PK95 Proxy, Bind-Mount). Abholen per `scp` mit dem Benutzer `certsync` (nur SFTP, Gruppe `pk95-certs`, gid 2001 = Einstellung `proxy_certs_gid`) |
| `/srv/pk95/files/` | Freigaben von PK95 File (eigener Proxmox-Mountpoint, siehe [Dateiserver](#dateiserver-pk95-file)); nicht in den Sicherungen von Core |
| `/opt/pk95/backups/<app>/` | App-Sicherungen (`<Zeit>-<id>-<volume>.tar.gz`), erstellt von einem kurzlebigen `alpine`-Hilfscontainer. Enthalten die Geheimnisse der Apps: Ordner 0750, Archive 0640 |
| Docker-Volumes `pk95-<app>-<name>` | Daten der Apps (`docker volume ls --filter label=pk95.managed=1`) |

Ein Proxmox-Backup des LXC (vzdump/PBS) sichert alles zusammen. Den Anwendungsschlüssel nicht verlieren:
Mit ihm sind die Service-Tokens der Apps verschlüsselt.

## Zertifikate für andere Anwendungen (certsync)

PK95 Proxy legt die Let's-Encrypt-Zertifikate, die unter **Proxy → Zertifikate → Let's Encrypt für andere
Anwendungen** stehen, auf dem LXC unter `/srv/pk95/certs/<domain>/` ab (`fullchain.pem`, `privkey.pem`,
Gruppe `pk95-certs`, Dateien 0640). Andere Rechner holen sie mit dem Benutzer `certsync` per `scp` ab:

```bash
scp certsync@<LAN-IP>:/srv/pk95/certs/<domain>/fullchain.pem ./
scp certsync@<LAN-IP>:/srv/pk95/certs/<domain>/privkey.pem ./
```

Täglich per Cron, etwa um 04:15 nach `/etc/ssl/<domain>/`:

```
15 4 * * * scp -q certsync@<LAN-IP>:/srv/pk95/certs/<domain>/fullchain.pem certsync@<LAN-IP>:/srv/pk95/certs/<domain>/privkey.pem /etc/ssl/<domain>/
```

Alle Domains auf einmal, jede in einen eigenen Ordner `/etc/ssl/<domain>/`:

```
15 4 * * * scp -rq certsync@<LAN-IP>:/srv/pk95/certs/<domain1> certsync@<LAN-IP>:/srv/pk95/certs/<domain2> /etc/ssl/
```

`certsync` darf nur SFTP (lesend). `scp` ab OpenSSH 9 überträgt von selbst über SFTP, auch rekursiv mit `-r`; ältere
Versionen brauchen `scp -s`. Unter Proxy → Zertifikate stehen die Befehle fertig zum Kopieren, mit Auswahl der Domain.

**Was die Installation einrichtet** (`install/proxmox.sh` ruft dafür `install/certsync.sh` auf):

- Gruppe `pk95-certs` (gid 2001) und Benutzer `certsync` (uid 2001, ohne Passwort, Shell `nologin`).
  Die gid muss zur Einstellung **Gruppen-ID (gid) von pk95-certs** in Core passen (Standard 2001). Weicht sie ab,
  zeigt Core das unter Proxy → Zertifikate an.
- SSH für `certsync` (`/etc/ssh/sshd_config.d/pk95-certsync.conf`): nur Schlüssel, nur SFTP und nur lesend
  (`internal-sftp -R`), eingesperrt in `/srv/pk95`, ohne Weiterleitungen und ohne Terminal. Die Pfade
  `/srv/pk95/certs/…` gelten auch dort.
- Die Schlüssel stehen in `/opt/pk95/ssh/authorized_keys/certsync` (root, 0644).

**Schlüssel hinzufügen:** in Core unter **Proxy → Zertifikate → Zugang für certsync** den öffentlichen Schlüssel des
abholenden Rechners einfügen (etwa `~/.ssh/id_ed25519.pub`). Erlaubt sind `ssh-ed25519`, `ecdsa-sha2-*` und `ssh-rsa`
ab 3072 Bit, ohne Optionen wie `command=` oder `from=`. Dort lassen sie sich auch wieder entfernen.

**Bestehende Installationen** richten den Zugang einmal auf dem Proxmox-Host ein (`<CTID>` = Nummer des LXC). Das
Skript lässt sich gefahrlos wiederholen und übernimmt einen Schlüssel aus `/etc/ssh/authorized_keys/certsync`:

```bash
pct exec <CTID> -- bash -c "$(curl -fsSL https://raw.githubusercontent.com/PhilippKuhlmann/pk95core/main/install/certsync.sh)"
```
## Dateiserver (PK95 File)

PK95 File ist ein Samba-Dateiserver in der Domäne von PK95 AD (die App braucht PK95 AD im Zustand „eingerichtet“).
Er braucht zwei Dinge vom Proxmox-Host und aus dem LAN. Alle Werte hier sind Beispiele.

**Eigener Mountpoint für die Daten.** Die Freigaben liegen nicht auf der Systemplatte des LXC und nicht in den Sicherungen
von Core (Bind-Mount), sondern auf einem eigenen Proxmox-Mountpoint unter `/srv/pk95/files`, den das
Proxmox-Backup mitsichert (`backup=1`; pxar behält die NT-ACLs in den `user.*`-Attributen und die Hardlinks der
Vorgängerversionen):

```bash
pct set 950 -mp0 local-zfs:50,mp=/srv/pk95/files,backup=1
```

Vorgängerversionen brauchen grob das Doppelte der Daten: Auf 50 GB passen etwa 20 bis 25 GB Freigaben. Der
Mountpoint lässt sich später mit `pct resize 950 mp0 +50G` vergrößern. Ohne eigenen Mountpoint meldet der
Einrichtungsassistent „Die Daten lägen auf der Systemplatte des LXC“.

Die Rechte auf den Freigaben prüft allein Samba über die NT-ACLs. Wer auf dem LXC oder dem Proxmox-Host direkt in
`/srv/pk95/files` arbeitet, umgeht sie: Den Ordner nur PK95 File überlassen, nichts anderes darauf mounten oder per
Skript darin ändern.

**Eigene IP-Adresse im LAN.** Der Dateiserver antwortet auf einer zweiten Adresse im Netz des LXC (z. B.
`192.168.1.20`, der LXC selbst hat etwa `192.168.1.10`). Sie muss **außerhalb des DHCP-Bereichs** des Routers
liegen, sonst vergibt der Router sie später an ein anderes Gerät. Die App legt sie beim Start selbst auf `eth0` und
prüft vorher per ARP, dass sie frei ist.

- Ist am LXC in Proxmox die **Firewall mit IP-Filter** (`ipfilter=1`) aktiv, lässt Proxmox nur die eingetragenen
  Adressen durch: die zusätzliche Adresse in Proxmox unter *Firewall → IPSet `ipfilter-net0`* eintragen.
- Vorschlag im Assistenten: Steht in der `.env` neben `docker-compose.yml` die Adresse, schlägt der Assistent sie vor
  (danach `docker compose up -d`). Ohne den Eintrag sucht die App eine freie Adresse direkt nach der des LXC.

```bash
PK95FILE_DEFAULT_IP=192.168.1.20    # optional
```

Danach PK95 File unter **Apps** aktivieren und unter *PK95 File → Dateiserver* einrichten: Core legt in PK95 AD das
Computerkonto und den DNS-Eintrag `files.<Domäne>` an und lässt den Server beitreten, ohne Administrator-Kennwort.

## Zeitserver (PK95 Time)

PK95 Time ist ein NTP-Server (chrony) für das LAN: Es holt die Zeit von eigenen Zeitquellen (PTB, NTP-Pool, …) und
gibt sie an PCs, Server, Drucker und Router weiter. Alle Werte hier sind Beispiele.

**Eigene IP-Adresse im LAN.** Wie PK95 File antwortet der Zeitserver auf einer eigenen Adresse im Netz des LXC
(z. B. `192.168.1.30`, der LXC selbst hat etwa `192.168.1.10`), optional zusätzlich auf einer IPv6-Adresse. Port
123/udp auf der Adresse des LXC kann schon belegt sein; chrony bekommt deshalb nur `bindaddress` mit der eigenen
Adresse. Die Adresse muss **außerhalb des DHCP-Bereichs** des Routers liegen. Die App legt sie selbst auf `eth0`
und prüft vorher per ARP (IPv6: Neighbour Solicitation), dass sie frei ist. Mit IP-Filter in der Proxmox-Firewall
(`ipfilter=1`) die Adresse ins IPSet `ipfilter-net0` eintragen. Vorschlag im Einrichtungsassistenten:

```bash
PK95TIME_DEFAULT_IP=192.168.1.30    # optional, in der .env neben docker-compose.yml
```

Danach PK95 Time unter **Apps** aktivieren und unter *PK95 Time → Übersicht* die Adresse einrichten. Ist PK95 DNS
installiert, legt *Clients einrichten* auf Wunsch den DNS-Eintrag (z. B. `zeit.<Domäne>`) dort an.

**PK95 AD im selben LXC.** Der Domänencontroller bringt ein eigenes chrony mit. Hört es auf `0.0.0.0:123`, belegt
es Port 123 auf allen Adressen, auch auf der von PK95 Time, und PK95 Time meldet „Port 123 belegt“. Das chrony des
Domänencontrollers darf deshalb nur auf seiner eigenen Adresse lauschen (`bindaddress 192.168.1.10`) oder gar nicht
als Server arbeiten (`port 0`). Windows-Rechner in der Domäne holen die Zeit weiter vom Domänencontroller; der
Domänencontroller kann PK95 Time als Zeitquelle nehmen.

**Die Uhr stellt der Proxmox-Host.** Ein LXC darf die Systemuhr nicht stellen: chrony läuft mit `-x`, gleicht nichts
an der Uhr selbst ab und gibt die Uhr des Proxmox-Hosts weiter (wie das chrony von PK95 AD). Der Proxmox-Host
muss seine Zeit deshalb **direkt von externen Quellen** holen (Standard von Proxmox: chrony mit dem Debian-Pool) und
**nie von PK95 Time** – sonst richtet sich der Host nach seiner eigenen Uhr, die PK95 Time nur weiterreicht, und
niemand gleicht sie mehr ab. Wie weit die Uhr des Hosts abweicht, zeigt die Übersicht von PK95 Time
(„Abweichung“); ab 100 ms (einstellbar) gibt es eine Warnung.

## Sicherheit

- Core hat über den Docker-Socket root-gleiche Rechte im LXC. Port 8080 nur im LAN freigeben.
  Sobald PK95 Proxy läuft, Core nur noch über HTTPS erreichbar machen (`SESSION_SECURE_COOKIE=true`).
- Die Apps veröffentlichen keine Ports. Sie sind nur im Docker-Netz `pk95` erreichbar, außer ihr Katalog-Eintrag sagt etwas anderes.

## Updates von Core und den Apps

Unter **Apps** steht Core als erste Karte, darunter die Apps. Jede Karte zeigt bei einem Update
„installiert 1.0.0 → neu 1.1.0“ und den Knopf **Aktualisieren**. Core prüft alle 6 Stunden, „Nach Updates
suchen“ oben auf der Seite sofort. **Alle aktualisieren** installiert alle Updates nacheinander: ProxApps,
Uptime, Proxy, DNS, zuletzt Core selbst, sobald kein App-Update mehr läuft. Am Ende steht eine Zusammenfassung
unter Ereignisse und auf der Seite.

Versionen: Die Images heißen `latest` nur für Releases (Git-Tag `v1.2.3`), Builds von `main` heißen `main`.
Beim Installieren und Aktualisieren setzt Core `latest` auf die konkrete Version (z. B. `1.2.3`), danach gelten
die Update-Regeln (nur Fehlerbehebungen, neue Funktionen, alle). Gibt es noch kein Release, bleibt die App auf
`latest` und Core zeigt neue Builds als „Build abc1234 vom …“. Braucht das Core-Modul eine andere Version
einer App, steht das als Hinweis auf ihrer Karte; automatische Updates auf eine unpassende Version
unterbleiben.

Beim Aktualisieren startet Core einen kurzlebigen Hilfscontainer `pk95core-updater` (`docker:28-cli`). Er führt
für das Compose-Projekt, aus dem Core gestartet wurde, `docker compose pull` und `up -d` aus. Danach wartet er
bis zu 3 Minuten auf `/up` der neuen Version und startet sonst wieder das vorige Image. Das Ergebnis erscheint
unter Ereignisse und auf der Karte. Voraussetzung: Core wurde mit `docker compose` gestartet, wie bei der
Installation.

Nach einem gelungenen Update löscht Core die alten Images der App (oder die eigenen). Das vorige bleibt als Rückweg,
ebenso jedes Image, zu dem es noch einen Container gibt.

Kommt eine Benachrichtigung nicht an, etwa weil das Internet ausgefallen ist, versucht Core es bis zu 24 Stunden lang
weiter: nach 1, 2, 5, 10 und 30 Minuten, danach stündlich.

Von Hand im LXC:

```bash
cd /opt/pk95 && docker compose pull && docker compose up -d
```

### Von 1.43 auf 2.0 und zurück

Core 2.0 ist neu geschrieben, benutzt aber dieselben Daten: Konten, Passkeys, „Angemeldet bleiben“,
Einstellungen, Kanäle, Ereignisse, Sicherungen und die Zugänge zu den Apps bleiben. Die Apps laufen währenddessen
weiter. Weil es eine neue Hauptversion ist, installiert Core sie nie von selbst, auch nicht mit der Regel
„Automatisch: alle Versionen“. Du startest das Update mit **Aktualisieren**.

- Andere angemeldete Browser ohne „Angemeldet bleiben“ melden sich einmal neu an.
- Vor dem ersten Start legt 2.0 eine Kopie der alten Datenbank an: `/opt/pk95/core/database-vor-2.0.sqlite`.
  Sie enthält Passwort-Hashes und verschlüsselte Zugänge und ist nur für Core lesbar. Sobald du sicher bei 2.0
  bleibst, kannst du sie löschen.
- PK95 ProxApps braucht unter Core 2.0 ebenfalls Version 2.0. Aktualisiere zuerst Core, dann ProxApps.

Zurück geht es jederzeit. Trage in `/opt/pk95/docker-compose.yml` die alte Version ein und starte Core neu:

```yaml
    image: ghcr.io/philippkuhlmann/pk95core:1.43.1
```

```bash
cd /opt/pk95 && docker compose up -d
```

Was du in 2.0 geändert hast, kennt auch 1.43, die Kopie brauchst du dafür nicht. Läuft ProxApps schon in
Version 2.0, bleiben seine Seiten unter 1.43 gesperrt.
