<?php

namespace App\Demo\Apps;

use Illuminate\Support\Carbon;

/**
 * PK95 Uptime in demo mode: the monitors of Muster GmbH (public apps behind PK95 Proxy, servers,
 * network), their 24 h bars, incidents and the status pages. drucker-eg is down since a few
 * minutes, paperless had a 4-minute outage about 6 h ago, the certificate of wiki expires soon.
 * Shapes as in ~/code/Uptime shared/api.ts (MonitorListItem, MonitorDetail, Incident, …).
 */
class UptimeDemo extends DemoApp
{
    private const HALF_HOUR = 1_800_000;

    public function manifest(): array
    {
        return [
            'id' => 'uptime',
            'name' => 'PK95 Uptime',
            'version' => '1.2.4',
            'protocol' => 1,
            'icon' => 'signal',
            'menu' => [
                ['key' => 'monitors', 'label' => 'Monitore', 'icon' => 'signal'],
                ['key' => 'status-pages', 'label' => 'Statusseiten', 'icon' => 'globe'],
            ],
            'capabilities' => ['events', 'backup'],
            'events' => ['monitor.down', 'monitor.up', 'certificate.expiring', 'certificate.renewed'],
        ];
    }

    protected function get(string $path, array $query): mixed
    {
        if ($path === '/api/monitors') {
            return array_map(fn (array $m) => $this->summary($m) + ['bars24h' => $this->bars($m)], $this->monitors());
        }
        if (preg_match('#^/api/monitors/([\w-]+)(/incidents)?$#', $path, $match) === 1) {
            $monitor = $this->monitors()[$match[1]] ?? null;
            if ($monitor === null) {
                return null;
            }

            return isset($match[2])
                ? array_slice($this->incidents($monitor), 0, max(1, (int) ($query['limit'] ?? 50)))
                : $this->detail($monitor);
        }
        if ($path === '/api/status-pages') {
            return array_values($this->statusPages());
        }
        if (preg_match('#^/api/status-pages/([\w-]+)$#', $path, $match) === 1) {
            return $this->statusPages()[$match[1]] ?? null;
        }
        if ($path === '/api/channels') {
            return $this->channels();
        }

        return null;
    }

    protected function actionChanges(string $method, string $path, array $body): ?array
    {
        if ($method === 'POST' && preg_match('#^(/api/monitors/[\w-]+)/(pause|resume)$#', $path, $m) === 1) {
            return [$m[1], ['status' => $m[2] === 'pause' ? 'paused' : 'up']];
        }

        return null;
    }

    protected function write(string $method, string $path, array $body): mixed
    {
        $monitors = $this->monitors();

        // POST /api/monitors (form, Core's automation): the new monitor, still pending
        if ($method === 'POST' && $path === '/api/monitors') {
            $config = (array) ($body['config'] ?? []);
            $id = 'm-'.substr(md5((string) ($body['name'] ?? '').json_encode($config)), 0, 8);
            $monitor = $this->define($id, (string) ($body['name'] ?? 'Neuer Monitor'), (string) ($body['group'] ?? ''), $config + ['type' => 'http'],
                ['latency' => 40, 'created' => 0, 'interval' => (int) ($body['intervalSeconds'] ?? 60)]);

            return self::created(['status' => 'pending', 'lastCheckAt' => null, 'lastLatencyMs' => null, 'lastMessage' => null,
                'uptime24h' => null, 'beats' => []] + $this->detail($monitor));
        }
        if ($method === 'POST' && $path === '/api/monitors/test') {
            return ['status' => 'up', 'latencyMs' => 42, 'message' => 'Statuscode 200', 'certExpiresAt' => null];
        }
        if (preg_match('#^/api/monitors/([\w-]+)(?:/(pause|resume|check-now))?$#', $path, $match) === 1) {
            $monitor = $monitors[$match[1]] ?? null;
            if ($method === 'DELETE') {
                return ['ok' => true];
            }
            if ($monitor === null) {
                return null;
            }
            $detail = $this->detail($monitor);
            if ($method === 'PUT') {
                $detail = array_merge($detail, array_intersect_key($body, array_flip(['name', 'group', 'intervalSeconds', 'timeoutSeconds', 'retries', 'retryIntervalSeconds'])));
            }

            return ($match[2] ?? null) === 'pause' ? ['status' => 'paused'] + $detail : $detail;
        }
        if ($path === '/api/status-pages' && $method === 'POST') {
            return self::created(['id' => 'sp-'.substr(md5((string) ($body['slug'] ?? '')), 0, 8), 'createdAt' => self::agoTs(0) * 1000] + $body);
        }
        if (preg_match('#^/api/status-pages/([\w-]+)$#', $path, $match) === 1) {
            return $method === 'DELETE' ? ['ok' => true] : ['id' => $match[1], 'createdAt' => self::agoTs(40 * 86400) * 1000] + $body;
        }

        return ['ok' => true];
    }

    // ---- sample monitors ---------------------------------------------------------------

    /**
     * The monitors with what drives their numbers: down/warn periods (seconds ago, from → to,
     * null = still going on), latency, certificate and long-term availability.
     *
     * @return array<string, array<string, mixed>>
     */
    private function monitors(): array
    {
        $http = fn (string $host, string $path = '/', string $accepted = '200-399') => ['type' => 'http', 'url' => 'https://'.$host.$path,
            'method' => 'GET', 'acceptedStatus' => $accepted, 'keyword' => '', 'keywordInverted' => false,
            'followRedirects' => true, 'ignoreTlsErrors' => false, 'certWarnDays' => 14];
        $day = 86400;

        $list = [
            // public apps (PK95 Proxy), created by Core's automation when ProxApps rolled them out
            $this->define('nextcloud', 'Nextcloud (nextcloud.muster.example)', 'Apps', $http('nextcloud.muster.example'),
                ['latency' => 212, 'cert' => 89 * $day - 14 * 3600, 'created' => 45 * $day, 'up7d' => 99.95, 'up30d' => 99.91, 'up90d' => 99.94,
                    'incidents' => [[12 * $day + 3 * 3600, 7 * 60, 'Statuscode 503, erwartet 200-399']]]),
            $this->define('vault', 'Vaultwarden (vault.muster.example)', 'Apps', $http('vault.muster.example', '/alive'),
                ['latency' => 38, 'cert' => 61 * $day, 'created' => 44 * $day, 'up7d' => 100.0, 'up30d' => 100.0, 'up90d' => 99.99]),
            $this->define('git', 'Gitea (git.muster.example)', 'Apps', $http('git.muster.example', '/api/healthz'),
                ['latency' => 57, 'cert' => 47 * $day, 'created' => 38 * $day, 'up7d' => 100.0, 'up30d' => 99.98, 'up90d' => 99.98,
                    'incidents' => [[23 * $day + 2 * 3600, 3 * 60, 'Statuscode 502, erwartet 200-399']]]),
            $this->define('wiki', 'BookStack (wiki.muster.example)', 'Apps', $http('wiki.muster.example', '/status'),
                ['latency' => 94, 'cert' => 8 * $day + 5 * 3600, 'created' => 31 * $day, 'up7d' => 100.0, 'up30d' => 99.99, 'up90d' => 99.99,
                    'warnSince' => 4 * $day + 2 * 3600]),
            $this->define('paperless', 'Paperless-ngx (paperless.muster.example)', 'Apps', $http('paperless.muster.example'),
                ['latency' => 148, 'cert' => 88 * $day + 20 * 3600, 'created' => 26 * 3600, 'up7d' => 99.72, 'up30d' => 99.72, 'up90d' => 99.72,
                    'down' => [[6 * 3600 + 4 * 60, 6 * 3600, 'Statuscode 502, erwartet 200-399']]]),
            $this->define('status', 'Statusseiten (status.muster.example)', 'Apps', $http('status.muster.example', '/api/public/status', '200-299'),
                ['latency' => 29, 'cert' => 72 * $day, 'created' => 52 * $day, 'up7d' => 100.0, 'up30d' => 100.0, 'up90d' => 99.99]),

            // servers
            $this->define('dc01', 'srv-dc01 (LDAP)', 'Server', ['type' => 'tcp', 'host' => '192.168.10.10', 'port' => 389],
                ['latency' => 1, 'created' => 58 * $day, 'up7d' => 100.0, 'up30d' => 100.0, 'up90d' => 99.98]),
            $this->define('file01', 'srv-file01 (SMB)', 'Server', ['type' => 'tcp', 'host' => '192.168.10.12', 'port' => 445],
                ['latency' => 1, 'created' => 58 * $day, 'up7d' => 100.0, 'up30d' => 99.99, 'up90d' => 99.97]),
            $this->define('nas01', 'nas01', 'Server', ['type' => 'ping', 'host' => '192.168.10.20'],
                ['latency' => 1, 'created' => 58 * $day, 'up7d' => 99.97, 'up30d' => 99.96, 'up90d' => 99.95,
                    'down' => [[19 * 3600 + 7 * 60, 19 * 3600 + 4 * 60, 'Keine Antwort von 192.168.10.20']]]),

            // network and devices
            $this->define('router', 'Router (FRITZ!Box)', 'Netzwerk', ['type' => 'ping', 'host' => '192.168.10.1'],
                ['latency' => 1, 'created' => 58 * $day, 'up7d' => 100.0, 'up30d' => 100.0, 'up90d' => 99.99]),
            $this->define('dns', 'Interner DNS (192.168.10.5)', 'Netzwerk',
                ['type' => 'dns', 'host' => 'nextcloud.muster.example', 'recordType' => 'A', 'expected' => '192.168.10.5', 'resolver' => '192.168.10.5'],
                ['latency' => 3, 'created' => 57 * $day, 'up7d' => 100.0, 'up30d' => 100.0, 'up90d' => 100.0]),
            $this->define('dyndns', 'DynDNS home.muster.example', 'Netzwerk',
                ['type' => 'dns', 'host' => 'home.muster.example', 'recordType' => 'A', 'expected' => '198.51.100.24', 'resolver' => '1.1.1.1'],
                ['latency' => 14, 'created' => 50 * $day, 'interval' => 300, 'up7d' => 100.0, 'up30d' => 99.93, 'up90d' => 99.96]),
            $this->define('drucker-eg', 'drucker-eg', 'Netzwerk', ['type' => 'ping', 'host' => '192.168.10.40'],
                ['latency' => 2, 'created' => 56 * $day, 'up7d' => 99.21, 'up30d' => 98.87, 'up90d' => 99.12,
                    'down' => [[12 * 60, null, 'Keine Antwort von 192.168.10.40']],
                    'incidents' => [[3 * $day + 5 * 3600, 41 * 60, 'Keine Antwort von 192.168.10.40'], [9 * $day + 7 * 3600, 2 * 3600 + 15 * 60, 'Keine Antwort von 192.168.10.40']]]),
        ];

        return array_column($list, null, 'id');
    }

    /**
     * @param  array<string, mixed>  $config
     * @param  array<string, mixed>  $o
     * @return array<string, mixed>
     */
    private function define(string $id, string $name, string $group, array $config, array $o): array
    {
        return [
            'id' => $id, 'name' => $name, 'group' => $group, 'config' => $config,
            'interval' => (int) ($o['interval'] ?? 60),
            'latency' => (int) $o['latency'],
            'certIn' => $o['cert'] ?? null,
            'created' => (int) $o['created'],
            'down' => $o['down'] ?? [],
            'warnSince' => $o['warnSince'] ?? null,
            'up7d' => $o['up7d'] ?? 100.0, 'up30d' => $o['up30d'] ?? 100.0, 'up90d' => $o['up90d'] ?? 100.0,
            'incidents' => $o['incidents'] ?? [],
        ];
    }

    // ---- derived values ----------------------------------------------------------------

    private static function nowMs(): int
    {
        return Carbon::now('UTC')->getTimestampMs();
    }

    /** "down" while a down period runs (seconds ago), "warn" with the certificate warning. */
    private function stateAt(array $m, int $msAgo): array
    {
        foreach ($m['down'] as [$from, $to, $cause]) {
            if ($msAgo <= $from * 1000 && $msAgo >= (int) ($to ?? 0) * 1000) {
                return ['down', $cause];
            }
        }
        if ($m['warnSince'] !== null && $msAgo <= $m['warnSince'] * 1000) {
            return ['warn', null];
        }

        return ['up', null];
    }

    private function status(array $m): string
    {
        return $this->stateAt($m, 0)[0];
    }

    private function lastCheckAt(array $m): int
    {
        return self::nowMs() - self::rng('uptime-last-'.$m['id'])->getInt(4, max(5, $m['interval'] - 5)) * 1000;
    }

    private function certExpiresAt(array $m): ?int
    {
        return $m['certIn'] === null ? null : self::nowMs() + (int) $m['certIn'] * 1000;
    }

    private function certDays(array $m): ?int
    {
        return $m['certIn'] === null ? null : intdiv((int) $m['certIn'], 86400);
    }

    private function message(array $m, string $status, ?string $cause): string
    {
        if ($status === 'down') {
            return (string) $cause;
        }
        $days = $this->certDays($m);

        return match ($m['config']['type']) {
            'http' => 'Statuscode 200'.($status === 'warn' && $days !== null ? ', Zertifikat läuft in '.$days.' Tagen ab' : ''),
            'tcp' => 'Verbindung hergestellt',
            'ping' => 'Antwort erhalten',
            'dns' => $m['config']['recordType'].'-Eintrag: '.$m['config']['expected'],
            default => 'OK',
        };
    }

    private function target(array $config): string
    {
        return match ($config['type']) {
            'http' => (string) $config['url'],
            'tcp', 'certificate' => $config['host'].':'.$config['port'],
            'ping' => (string) $config['host'],
            'dns' => $config['host'].' ('.$config['recordType'].')',
            default => 'Push',
        };
    }

    /** A latency around the monitor's usual value (deterministic per key). */
    private function latency(array $m, string $key): int
    {
        $base = $m['latency'];
        $jitter = self::rng('uptime-lat-'.$m['id'].'-'.$key)->getInt(-25, 45);

        return max(1, (int) round($base * (100 + $jitter) / 100));
    }

    /**
     * 48 sections of 30 min, oldest first, the last one still running.
     *
     * @return list<array{at: int, end: int, up: int, warn: int, down: int}>
     */
    private function bars(array $m): array
    {
        $now = self::nowMs();
        $interval = $m['interval'] * 1000;
        $lastStart = intdiv($now, self::HALF_HOUR) * self::HALF_HOUR;
        $created = $now - $m['created'] * 1000;
        $bars = [];
        for ($i = 0; $i < 48; $i++) {
            $at = $lastStart - (47 - $i) * self::HALF_HOUR;
            $end = $at + self::HALF_HOUR;
            $from = max($at, $created);
            $until = min($end, $now);
            $checks = $until > $from ? intdiv($until - $from, $interval) : 0;
            $down = 0;
            foreach ($m['down'] as [$fromAgo, $toAgo]) {
                $overlap = min($until, $now - (int) ($toAgo ?? 0) * 1000) - max($from, $now - $fromAgo * 1000);
                if ($overlap > 0) {
                    $down += max(1, intdiv($overlap, $interval));
                }
            }
            $down = min($down, $checks);
            $warn = $m['warnSince'] !== null && $from >= $now - $m['warnSince'] * 1000 ? $checks - $down : 0;
            $bars[] = ['at' => $at, 'end' => $end, 'up' => $checks - $down - $warn, 'warn' => $warn, 'down' => $down];
        }

        return $bars;
    }

    private function uptime24h(array $m): ?float
    {
        $ok = $all = 0;
        foreach ($this->bars($m) as $bar) {
            $ok += $bar['up'] + $bar['warn'];
            $all += $bar['up'] + $bar['warn'] + $bar['down'];
        }

        return $all === 0 ? null : round($ok / $all * 100, 2);
    }

    /**
     * The latest 60 checks, oldest first.
     *
     * @return list<array{at: int, status: string, latencyMs: ?int, message: ?string}>
     */
    private function beats(array $m): array
    {
        $last = $this->lastCheckAt($m);
        $now = self::nowMs();
        $beats = [];
        for ($k = 0; $k < 60; $k++) {
            $at = $last - (59 - $k) * $m['interval'] * 1000;
            if ($at < $now - $m['created'] * 1000) {
                continue;
            }
            [$status, $cause] = $this->stateAt($m, $now - $at);
            $beats[] = [
                'at' => $at,
                'status' => $status,
                'latencyMs' => $status === 'down' ? ($m['config']['type'] === 'http' ? $this->latency($m, 'b'.$k) : null) : $this->latency($m, 'b'.$k),
                'message' => $status === 'up' ? null : $this->message($m, $status, $cause),
            ];
        }

        return $beats;
    }

    /** Epoch ms since the current status holds. */
    private function statusSince(array $m): int
    {
        $now = self::nowMs();
        $status = $this->status($m);
        if ($status === 'down') {
            foreach ($m['down'] as [$from, $to]) {
                if ($to === null) {
                    return $now - $from * 1000;
                }
            }
        }
        if ($status === 'warn') {
            return $now - $m['warnSince'] * 1000;
        }
        $since = $now - $m['created'] * 1000;
        foreach ($m['down'] as [, $to]) {
            if ($to !== null) {
                $since = max($since, $now - $to * 1000);
            }
        }

        return $since;
    }

    /**
     * MonitorSummary.
     *
     * @return array<string, mixed>
     */
    private function summary(array $m): array
    {
        $status = $this->status($m);
        $cause = $this->stateAt($m, 0)[1];

        return [
            'id' => $m['id'],
            'name' => $m['name'],
            'type' => $m['config']['type'],
            'target' => $this->target($m['config']),
            'group' => $m['group'],
            'status' => $status,
            'statusSince' => $this->statusSince($m),
            'retrying' => 0,
            'lastCheckAt' => $this->lastCheckAt($m),
            'lastLatencyMs' => $status === 'down' && $m['config']['type'] !== 'http' ? null : $this->latency($m, 'last'),
            'lastMessage' => $this->message($m, $status, $cause),
            'certExpiresAt' => $this->certExpiresAt($m),
            'uptime24h' => $this->uptime24h($m),
            'beats' => $this->beats($m),
        ];
    }

    /**
     * MonitorDetail.
     *
     * @return array<string, mixed>
     */
    private function detail(array $m): array
    {
        $latencies = array_map(fn (int $k) => $this->latency($m, 'avg'.$k), range(1, 24));

        return $this->summary($m) + [
            'intervalSeconds' => $m['interval'],
            'timeoutSeconds' => $m['config']['type'] === 'http' ? 10 : 5,
            'retries' => $m['config']['type'] === 'ping' ? 2 : 1,
            'retryIntervalSeconds' => 30,
            'config' => $m['config'],
            'channelIds' => [],
            'pushUrl' => null,
            'uptime7d' => $m['up7d'],
            'uptime30d' => $m['up30d'],
            'uptime90d' => $m['up90d'],
            'avgLatency24hMs' => (int) round(array_sum($latencies) / count($latencies)),
            'createdAt' => self::nowMs() - $m['created'] * 1000,
        ];
    }

    /**
     * Incidents, newest first: the down periods of the last 24 h and older ones.
     *
     * @return list<array<string, mixed>>
     */
    private function incidents(array $m): array
    {
        $now = self::nowMs();
        $out = [];
        foreach ($m['down'] as [$from, $to, $cause]) {
            $out[] = ['startedAt' => $now - $from * 1000, 'resolvedAt' => $to === null ? null : $now - $to * 1000, 'cause' => $cause];
        }
        foreach ($m['incidents'] as [$ago, $duration, $cause]) {
            $out[] = ['startedAt' => $now - $ago * 1000, 'resolvedAt' => $now - ($ago - $duration) * 1000, 'cause' => $cause];
        }
        usort($out, fn (array $a, array $b) => $b['startedAt'] <=> $a['startedAt']);

        return array_map(fn (array $i, int $n) => ['id' => $m['id'].'-i'.(count($out) - $n), 'monitorId' => $m['id']] + $i, $out, array_keys($out));
    }

    // ---- status pages and channels -----------------------------------------------------

    /**
     * @return array<string, array<string, mixed>>
     */
    private function statusPages(): array
    {
        $entry = fn (string $id, string $name, string $group) => ['monitorId' => $id, 'publicName' => $name, 'group' => $group];

        return [
            'sp-muster' => [
                'id' => 'sp-muster', 'slug' => 'muster-gmbh', 'title' => 'Muster GmbH – Systemstatus',
                'description' => 'Aktueller Status unserer Online-Dienste für Mitarbeitende, Kunden und Partner.',
                'enabled' => true, 'range' => '30d',
                'monitors' => [
                    $entry('nextcloud', 'Nextcloud (Dateien & Kalender)', 'Zusammenarbeit'),
                    $entry('wiki', 'Wiki', 'Zusammenarbeit'),
                    $entry('paperless', 'Dokumentenarchiv', 'Zusammenarbeit'),
                    $entry('vault', 'Passwort-Tresor', 'Werkzeuge'),
                    $entry('git', 'Git-Server', 'Werkzeuge'),
                ],
                'createdAt' => self::agoTs(40 * 86400) * 1000,
            ],
            'sp-intern' => [
                'id' => 'sp-intern', 'slug' => 'it-intern', 'title' => 'IT intern',
                'description' => 'Server, Netzwerk und Drucker im Büro Musterstadt.',
                'enabled' => false, 'range' => '7d',
                'monitors' => [
                    $entry('dc01', 'Anmeldung (Domäne)', 'Server'),
                    $entry('file01', 'Dateiserver', 'Server'),
                    $entry('nas01', 'NAS / Sicherungen', 'Server'),
                    $entry('router', 'Internet', 'Netzwerk'),
                    $entry('drucker-eg', 'Drucker Erdgeschoss', 'Geräte'),
                ],
                'createdAt' => self::agoTs(33 * 86400) * 1000,
            ],
        ];
    }

    /**
     * Uptime's own notification channels (in Core mode the alerts go to Core instead).
     *
     * @return list<array<string, mixed>>
     */
    private function channels(): array
    {
        return [
            ['id' => 'ch-telegram', 'name' => 'IT-Bereitschaft (Telegram)', 'enabled' => false, 'defaultForNewMonitors' => false,
                'config' => ['type' => 'telegram', 'chatId' => '-1001234567890'], 'secretsSet' => ['botToken'],
                'lastSuccessAt' => self::agoTs(61 * 86400) * 1000, 'lastErrorAt' => null, 'lastError' => null],
            ['id' => 'ch-mail', 'name' => 'it@muster.example', 'enabled' => false, 'defaultForNewMonitors' => false,
                'config' => ['type' => 'email', 'host' => 'mail.muster.example', 'port' => 587, 'secure' => false, 'username' => 'uptime',
                    'from' => 'uptime@muster.example', 'to' => 'it@muster.example'], 'secretsSet' => ['password'],
                'lastSuccessAt' => self::agoTs(61 * 86400) * 1000, 'lastErrorAt' => null, 'lastError' => null],
        ];
    }
}
