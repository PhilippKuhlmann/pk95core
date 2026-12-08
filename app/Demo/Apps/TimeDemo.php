<?php

namespace App\Demo\Apps;

use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Http;

/**
 * PK95 Time in demo mode: the time server of Muster GmbH on its own address 192.168.10.13 /
 * 2001:db8:4711:10::123 (zeit.muster.internal) next to the PK95 LXC (192.168.10.5), synced to
 * the PTB servers with the German NTP pool as a second source and the FRITZ!Box as a spare that
 * is switched off. Clients are the PCs, notebooks and servers of AdDemo / FileDemo. Times are
 * Unix milliseconds.
 */
class TimeDemo extends DemoApp
{
    public const VERSION = '1.0.0';

    public const IPV4 = '192.168.10.13';

    public const IPV6 = '2001:db8:4711:10::123';

    public const DNS_NAME = 'zeit.muster.internal';

    /** the PK95 LXC's own addresses (as in DyndnsDemo) */
    private const HOST_IPS = ['192.168.10.5', '2001:db8:4711:10:be24:11ff:fe4a:1c05'];

    /** addresses that answer ARP / NDP in the demo LAN → MAC */
    private const TAKEN = [
        '192.168.10.1' => 'b0:f2:08:4c:1a:01', '192.168.10.5' => 'bc:24:11:4a:1c:05', '192.168.10.10' => 'bc:24:11:7e:20:0a',
        '192.168.10.12' => 'bc:24:11:5d:93:0c', '192.168.10.20' => '00:11:32:7b:4c:20', '192.168.10.40' => '00:80:77:3e:91:40',
    ];

    private const ALLOW = ['192.168.10.0/24', '2001:db8:4711::/48', 'fe80::/10'];

    /** installed this long ago, in seconds */
    private const INSTALLED = 12 * 86400 + 3 * 3600;

    /** id → kind, preset, address, name, prefer, max_sources, enabled, servers [name, address, state, stratum, reach, last_rx_s, offset_ms] */
    private const SOURCES = [
        1 => ['preset', 'ptb', '', 'PTB (amtliche Zeit Deutschlands)', true, 0, true, [
            ['ptbtime1.ptb.de', '198.51.100.17', 'selected', 1, 255, 33, 0.218],
            ['ptbtime2.ptb.de', '198.51.100.18', 'candidate', 1, 255, 412, 0.304],
            ['ptbtime3.ptb.de', '198.51.100.19', 'candidate', 1, 251, 870, -0.127],
        ]],
        2 => ['preset', 'pool-de', '', 'NTP-Pool Deutschland', false, 4, true, [
            ['de.pool.ntp.org', '203.0.113.41', 'candidate', 2, 255, 120, 0.611],
            ['de.pool.ntp.org', '203.0.113.87', 'candidate', 2, 255, 260, -0.442],
            ['de.pool.ntp.org', '198.51.100.140', 'outlier', 3, 247, 515, 4.873],
            ['de.pool.ntp.org', '203.0.113.152', 'unreachable', 0, 0, null, null],
        ]],
        3 => ['server', '', '192.168.10.1', 'FRITZ!Box (Reserve)', false, 0, false, []],
    ];

    /** address → name, family, interval (log2 s), seen until (seconds ago), first seen (days ago) */
    private const CLIENTS = [
        '192.168.10.10' => ['srv-dc01.muster.internal', 6, 20, 12],
        '192.168.10.12' => ['srv-file01.muster.internal', 6, 45, 12],
        '192.168.10.20' => ['nas.muster.internal', 10, 300, 12],
        '192.168.10.101' => ['pc-empfang.muster.internal', 10, 600, 11],
        '192.168.10.102' => ['pc-buchhaltung1.muster.internal', 10, 840, 11],
        '192.168.10.103' => ['pc-buchhaltung2.muster.internal', 10, 1250, 11],
        '192.168.10.104' => ['pc-technik1.muster.internal', 10, 95, 10],
        '192.168.10.121' => ['nb-schmidt.muster.internal', 10, 3 * 3600, 10],
        '192.168.10.122' => ['nb-weber.muster.internal', 10, 2 * 86400, 10],
        '192.168.10.123' => ['nb-wagner.muster.internal', 10, 1900, 9],
        '192.168.10.124' => ['nb-hoffmann.muster.internal', 10, 75, 9],
        '192.168.10.125' => ['nb-koch.muster.internal', 10, 5 * 86400, 9],
        '192.168.10.126' => ['mac-becker.muster.internal', 11, 2400, 8],
        '192.168.10.40' => ['drucker-eg.muster.internal', 12, 4000, 12],
        '192.168.10.41' => ['drucker-og.muster.internal', 12, 9000, 12],
        '192.168.10.60' => ['', 8, 30, 6],
        '192.168.10.61' => ['', 8, 50, 6],
        '2001:db8:4711:10::51' => ['nextcloud.muster.internal', 7, 40, 7],
        '2001:db8:4711:10::52' => ['vault.muster.internal', 7, 70, 7],
        '2001:db8:4711:10:5054:ff:fe3c:a160' => ['', 10, 16 * 86400, 12],
    ];

    public function manifest(): array
    {
        return [
            'id' => 'time', 'name' => 'PK95 Time', 'version' => self::VERSION, 'protocol' => 1, 'icon' => 'clock',
            'menu' => [
                ['key' => 'overview', 'label' => 'Übersicht', 'icon' => 'clock'],
                ['key' => 'sources', 'label' => 'Zeitquellen', 'icon' => 'signal'],
                ['key' => 'clients', 'label' => 'Clients', 'icon' => 'list'],
                ['key' => 'client-setup', 'label' => 'Clients einrichten', 'icon' => 'info'],
                ['key' => 'settings', 'label' => 'Einstellungen', 'icon' => 'cog'],
            ],
            'capabilities' => ['events', 'backup'],
            'events' => ['time.synced', 'time.unsynced', 'time.source_unreachable', 'time.source_reachable',
                'time.offset_high', 'time.offset_ok', 'time.port_in_use', 'time.serving', 'time.ip_conflict'],
        ];
    }

    protected function get(string $path, array $query): mixed
    {
        if (preg_match('#^/api/sources/(\d+)$#', $path, $m)) {
            return isset(self::SOURCES[(int) $m[1]]) ? self::source((int) $m[1]) : null;
        }

        return match ($path) {
            '/api/status' => $this->status(),
            '/api/dashboard' => $this->dashboard(),
            '/api/network' => self::network(),
            '/api/network/check' => self::check((string) ($query['ip'] ?? ''), (string) ($query['mode'] ?? 'managed')),
            '/api/sources' => ['items' => array_map(fn (int $id) => self::source($id), array_keys(self::SOURCES)), 'min_sources' => 1],
            '/api/sources/presets' => self::presets(),
            '/api/server' => self::server(),
            '/api/clients' => self::clients((int) ($query['hours'] ?? 24), (string) ($query['search'] ?? '')),
            '/api/stats' => self::stats((string) ($query['range'] ?? '24h')),
            '/api/client-setup' => $this->clientSetup(),
            '/api/settings' => self::settings(),
            default => null,
        };
    }

    protected function actionChanges(string $method, string $path, array $body): ?array
    {
        return match ("{$method} {$path}") {
            // back to "unconfigured": the address fields empty, the rest stays
            'DELETE /api/network' => ['/api/network', ['ipv4' => '', 'ipv6' => '', 'dns_name' => '']],
            // clearing the counters changes nothing the demo could show; keep the list readable
            'DELETE /api/clients' => ['/api/clients', []],
            default => null,
        };
    }

    protected function write(string $method, string $path, array $body): mixed
    {
        if ($path === '/api/network') {
            return match ($method) {
                'PUT' => array_merge(self::network(), array_intersect_key($body, array_flip(['ip_mode', 'ipv4', 'ipv6', 'dns_name']))),
                'DELETE' => self::noContent(),
                default => null,
            };
        }
        if ($path === '/api/sources/test' && $method === 'POST') {
            $address = trim((string) ($body['address'] ?? ''));
            if ($address === '') {
                return Http::response(['error' => 'Bitte eine Adresse angeben.', 'fields' => ['address' => 'Bitte eine Adresse angeben.']], 422);
            }

            return str_ends_with($address, '.invalid')
                ? ['ok' => false, 'message' => "Keine Antwort von {$address} (Zeitüberschreitung)."]
                : ['ok' => true, 'address' => '203.0.113.40', 'stratum' => 2, 'offset_ms' => 1.214, 'delay_ms' => 14.8, 'nts' => (bool) ($body['nts'] ?? false), 'message' => ''];
        }
        if ($path === '/api/sources' && $method === 'POST') {
            $kind = (string) ($body['kind'] ?? 'server');
            $preset = collect(self::presets())->firstWhere('id', (string) ($body['preset'] ?? ''));

            return self::created(array_merge(self::blankSource(4), [
                'kind' => $kind,
                'preset' => $kind === 'preset' ? (string) ($body['preset'] ?? '') : '',
                'address' => $kind === 'preset' ? '' : (string) ($body['address'] ?? ''),
                'name' => (string) (($body['name'] ?? '') ?: ($kind === 'preset' ? ($preset['name'] ?? '') : ($body['address'] ?? ''))),
                'nts' => (bool) ($body['nts'] ?? false),
                'iburst' => (bool) ($body['iburst'] ?? true),
                'prefer' => (bool) ($body['prefer'] ?? false),
                'max_sources' => $kind === 'pool' ? (int) ($body['max_sources'] ?? 4) : 0,
                'min_poll' => (int) ($body['min_poll'] ?? 6),
                'max_poll' => (int) ($body['max_poll'] ?? 10),
            ]));
        }
        if (preg_match('#^/api/sources/(\d+)$#', $path, $m) && isset(self::SOURCES[$id = (int) $m[1]])) {
            return match ($method) {
                'PUT' => array_merge(self::source($id), array_diff_key($body, array_flip(['kind', 'preset', 'id']))),
                'DELETE' => self::noContent(),
                default => null,
            };
        }
        if ($path === '/api/server' && $method === 'PUT') {
            $restart = array_intersect_key($body, array_flip(['enabled', 'ratelimit', 'local'])) !== [];

            return array_replace_recursive(self::server(), $body) + ['restarted' => $restart];
        }
        if ($path === '/api/settings' && $method === 'PUT') {
            return array_merge(self::settings(), array_intersect_key($body, self::settings()));
        }
        if ($path === '/api/clients' && $method === 'DELETE') {
            return self::noContent();
        }

        return ['ok' => true];
    }

    // ---- status --------------------------------------------------------------------------

    /** the network with the remembered changes (PUT/DELETE /api/network) */
    private function currentNetwork(): array
    {
        return array_merge(self::network(), $this->remembered('/api/network'));
    }

    private function status(): array
    {
        $net = $this->currentNetwork();
        $configured = (string) $net['ipv4'] !== '';
        $now = Carbon::now('UTC');
        $address = fn (string $ip) => ['address' => $ip, 'present' => $configured, 'listening' => $configured, 'error' => ''];

        return [
            'version' => self::VERSION,
            'core_mode' => true,
            'started_at' => self::ms(3 * 86400 + 7 * 3600),
            'chronyd' => ['state' => 'running', 'pid' => 41, 'since' => self::ms(3 * 86400 + 7 * 3600 - 1), 'restarts' => 0, 'last_exit' => '',
                'version' => '4.6.1', 'clock_control' => false],
            'server' => [
                'state' => $configured ? 'serving' : 'unconfigured',
                'message' => '',
                'ip_mode' => (string) $net['ip_mode'],
                'interface' => 'eth0',
                'ipv4' => $address((string) $net['ipv4']),
                'ipv6' => (string) $net['ipv6'] !== '' ? $address((string) $net['ipv6']) : null,
            ],
            'sync' => [
                'state' => 'synced',
                'synchronized' => true,
                'reference' => 'ptbtime1.ptb.de',
                'reference_ip' => '198.51.100.17',
                'reference_id' => 'C6336411',
                'stratum' => 2,
                'offset_ms' => 0.412,
                'last_offset_ms' => 0.038,
                'rms_offset_ms' => 0.121,
                'frequency_ppm' => -12.304,
                'residual_freq_ppm' => 0.002,
                'skew_ppm' => 0.041,
                'root_delay_ms' => 18.2,
                'root_dispersion_ms' => 0.9,
                'update_interval_s' => 1031.4,
                'leap' => 'normal',
                'last_sync_at' => self::ms(33),
                'since' => self::ms(3 * 86400 + 7 * 3600 - 65),
            ],
            'now' => $now->format('Y-m-d\TH:i:s.v\Z'),
            'warnings' => [],
        ];
    }

    private function dashboard(): array
    {
        $status = $this->status();
        $clients = self::clients(24, '');
        $requests = array_sum(array_column($clients['items'], 'requests'));

        return [
            'sync' => array_intersect_key($status['sync'], array_flip(['state', 'reference', 'stratum', 'offset_ms', 'rms_offset_ms', 'last_sync_at'])),
            'server' => [
                'state' => $status['server']['state'],
                'ipv4' => $status['server']['ipv4']['address'],
                'ipv6' => $status['server']['ipv6']['address'] ?? '',
            ],
            'sources' => ['total' => count(self::SOURCES), 'reachable' => 2, 'selected' => 1],
            'clients' => ['active_24h' => $clients['total'], 'requests_24h' => $requests, 'dropped_24h' => array_sum(array_column($clients['items'], 'dropped'))],
            'warnings' => $status['warnings'],
        ];
    }

    private static function network(): array
    {
        return [
            'ip_mode' => 'managed',
            'ipv4' => self::IPV4,
            'ipv6' => self::IPV6,
            'dns_name' => self::DNS_NAME,
            'defaults' => [
                'interface' => 'eth0',
                'subnet4' => '192.168.10.0/24',
                'prefixes6' => ['2001:db8:4711:10::/64'],
                'host_ips' => self::HOST_IPS,
                'ipv4' => self::IPV4,
                'ipv4_source' => 'env',
            ],
        ];
    }

    private static function check(string $ip, string $mode): array
    {
        $own = $ip === self::IPV4 || $ip === self::IPV6;
        if ($mode === 'existing') {
            return in_array($ip, self::HOST_IPS, true)
                ? ['ip' => $ip, 'ok' => true, 'port_in_use' => false, 'message' => '']
                : ['ip' => $ip, 'ok' => false, 'port_in_use' => false, 'message' => "Die Adresse {$ip} ist auf keiner Schnittstelle des LXC eingerichtet."];
        }
        if (in_array($ip, self::HOST_IPS, true)) {
            return ['ip' => $ip, 'ok' => false, 'port_in_use' => true, 'message' => "Die Adresse {$ip} gehört schon dem LXC. Port 123 auf {$ip} ist belegt."];
        }
        if (isset(self::TAKEN[$ip])) {
            return ['ip' => $ip, 'ok' => false, 'port_in_use' => false, 'message' => "Die Adresse {$ip} ist im Netz bereits vergeben (MAC ".self::TAKEN[$ip].').'];
        }
        $inside = str_starts_with($ip, '192.168.10.') || str_starts_with($ip, '2001:db8:4711:10:');

        return $inside || $own
            ? ['ip' => $ip, 'ok' => true, 'port_in_use' => false, 'message' => '']
            : ['ip' => $ip, 'ok' => false, 'port_in_use' => false, 'message' => "Die Adresse {$ip} liegt nicht im Netz von eth0."];
    }

    // ---- sources ---------------------------------------------------------------------------

    private static function blankSource(int $id): array
    {
        return [
            'id' => $id, 'kind' => 'server', 'preset' => '', 'address' => '', 'name' => '', 'nts' => false, 'iburst' => true,
            'prefer' => false, 'max_sources' => 0, 'min_poll' => 6, 'max_poll' => 10, 'enabled' => true, 'state' => 'pending',
            'servers' => [], 'created_at' => self::ms(0), 'updated_at' => self::ms(0),
        ];
    }

    private static function source(int $id): array
    {
        [$kind, $preset, $address, $name, $prefer, $max, $enabled, $servers] = self::SOURCES[$id];

        return array_merge(self::blankSource($id), [
            'kind' => $kind, 'preset' => $preset, 'address' => $address, 'name' => $name, 'prefer' => $prefer,
            'max_sources' => $max, 'enabled' => $enabled, 'state' => $enabled ? 'ok' : 'disabled',
            'servers' => array_map(fn (array $s) => [
                'name' => $s[0], 'address' => $s[1], 'state' => $s[2], 'stratum' => $s[3],
                'poll_s' => $s[4] === 0 ? 64 : 1024, 'reach' => $s[4], 'last_rx_s' => $s[5], 'offset_ms' => $s[6],
                'error_ms' => $s[6] === null ? null : round(abs($s[6]) / 4 + 2.4, 1), 'samples' => $s[4] === 0 ? 0 : 12,
                'std_dev_ms' => $s[6] === null ? null : 0.094, 'freq_ppm' => 0.003, 'skew_ppm' => 0.021, 'nts' => null,
            ], $servers),
            'created_at' => self::ms(self::INSTALLED - ($id - 1) * 60),
            'updated_at' => self::ms($id === 3 ? 9 * 86400 : self::INSTALLED - ($id - 1) * 60),
        ]);
    }

    private static function presets(): array
    {
        return [
            ['id' => 'ptb', 'name' => 'PTB (amtliche Zeit Deutschlands)', 'pool' => false, 'servers' => ['ptbtime1.ptb.de', 'ptbtime2.ptb.de', 'ptbtime3.ptb.de'],
                'nts' => false, 'smear' => false, 'help' => 'Gesetzliche Zeit für Deutschland, Stratum 1.'],
            ['id' => 'cloudflare', 'name' => 'Cloudflare', 'pool' => false, 'servers' => ['time.cloudflare.com'],
                'nts' => true, 'smear' => false, 'help' => 'Anycast, unterstützt NTS.'],
            ['id' => 'google', 'name' => 'Google', 'pool' => false, 'servers' => ['time1.google.com', 'time2.google.com', 'time3.google.com', 'time4.google.com'],
                'nts' => false, 'smear' => true, 'help' => 'Verschmiert Schaltsekunden. Nicht mit anderen Quellen mischen.'],
            ['id' => 'pool-de', 'name' => 'NTP-Pool Deutschland', 'pool' => true, 'servers' => ['de.pool.ntp.org'],
                'nts' => false, 'smear' => false, 'help' => 'Freiwillige Server, wechseln laufend.'],
        ];
    }

    // ---- server, clients, stats, setup, settings -----------------------------------------------

    private static function server(): array
    {
        return [
            'enabled' => true,
            'allow' => self::ALLOW,
            'deny' => [],
            'ratelimit' => ['enabled' => true, 'interval' => 3, 'burst' => 8, 'leak' => 2],
            'local' => ['enabled' => true, 'stratum' => 10, 'orphan' => true],
            'nts' => ['enabled' => false],
        ];
    }

    private static function clients(int $hours, string $search): array
    {
        $hours = max(1, min(720, $hours));
        $window = $hours * 3600;
        $items = [];
        foreach (self::CLIENTS as $address => [$name, $poll, $seenAgo, $firstDays]) {
            if ($seenAgo > $window) {
                continue;
            }
            if ($search !== '' && ! str_contains($address, $search) && ! str_contains($name, strtolower($search))) {
                continue;
            }
            $interval = 2 ** $poll;
            $active = min($window, $firstDays * 86400) - $seenAgo;
            // notebooks and PCs are switched off at night: about 40 % of the window
            $share = str_starts_with($name, 'pc-') || str_starts_with($name, 'nb-') || str_starts_with($name, 'mac-') ? 0.4 : 1.0;
            $requests = max(1, (int) round(max(0, $active) * $share / $interval));
            $dropped = $address === '192.168.10.60' ? (int) round($requests * 0.02) : 0;
            $items[] = [
                'address' => $address, 'name' => $name, 'family' => str_contains($address, ':') ? 'ipv6' : 'ipv4',
                'requests' => $requests, 'dropped' => $dropped, 'interval_s' => $interval,
                'requests_total' => (int) round($firstDays * 86400 * $share / $interval), 'dropped_total' => $dropped * 3,
                'first_seen_at' => self::ms($firstDays * 86400), 'last_seen_at' => self::ms($seenAgo), 'last_seen_s' => $seenAgo,
            ];
        }
        usort($items, fn ($a, $b) => $b['requests'] <=> $a['requests']);

        return ['items' => $items, 'total' => count($items), 'hours' => $hours];
    }

    private static function stats(string $range): array
    {
        [$step, $count] = match ($range) {
            '7d' => [3600, 168],
            '30d' => [3600, 720],
            '90d' => [86400, 90],
            default => [300, 288],
        };
        $range = in_array($range, ['7d', '30d', '90d'], true) ? $range : '24h';
        $installed = Carbon::now('UTC')->getTimestamp() - self::INSTALLED;
        $last = intdiv(Carbon::now('UTC')->getTimestamp(), $step) * $step;
        $offset = [];
        $requests = [];
        for ($i = $count - 1; $i >= 0; $i--) {
            $at = $last - $i * $step;
            if ($at < $installed) {
                continue;
            }
            $rng = self::rng("time {$step} {$at}");
            $hour = (int) Carbon::createFromTimestamp($at, 'Europe/Berlin')->format('G');
            $weekday = (int) Carbon::createFromTimestamp($at, 'Europe/Berlin')->format('N') <= 5;
            // a short outage of the internet line five days ago: the server ran on its own clock
            $local = abs($at - (Carbon::now('UTC')->getTimestamp() - 5 * 86400 - 3 * 3600)) < max($step, 1200);
            $jitter = $rng->getInt(-350, 350) / 1000;
            $offset[] = [
                'at' => $at * 1000,
                'offset_ms' => round(($local ? 6.8 : 0.35) + $jitter, 3),
                'rms_offset_ms' => round(0.1 + abs($jitter) / 5, 3),
                'frequency_ppm' => round(-12.3 + $rng->getInt(-20, 20) / 1000, 3),
                'stratum' => $local ? 10 : 2,
                'state' => $local ? 'local' : 'synced',
            ];
            $work = $step >= 86400 ? 0.6 : (($weekday && $hour >= 7 && $hour < 18) ? 1.0 : 0.35);
            $perHour = (int) round((900 + 1400 * $work) * ($rng->getInt(90, 110) / 100));
            $requests[] = [
                'at' => $at * 1000,
                'requests' => (int) round($perHour * $step / 3600),
                'dropped' => $rng->getInt(0, 20) === 0 ? (int) round($step / 300) : 0,
                'clients' => $step >= 86400 ? 19 : ($work >= 1.0 ? $rng->getInt(15, 19) : $rng->getInt(7, 10)),
            ];
        }

        return ['range' => $range, 'offset' => $offset, 'requests' => $requests];
    }

    private function clientSetup(): array
    {
        $status = $this->status();
        $net = $this->currentNetwork();
        $ready = $status['server']['state'] === 'serving';

        return [
            'ready' => $ready,
            'message' => $ready ? '' : 'Der Zeitserver ist noch nicht eingerichtet.',
            'ipv4' => (string) $net['ipv4'],
            'ipv6' => (string) $net['ipv6'],
            'dns_name' => (string) $net['dns_name'],
            'port' => 123,
            'nts' => false,
            'allow' => self::ALLOW,
            'stratum' => 2,
            'synchronized' => true,
        ];
    }

    private static function settings(): array
    {
        return [
            'min_sources' => 1,
            'offset_warn_ms' => 100,
            'unsync_grace_minutes' => 10,
            'source_unreachable_minutes' => 30,
            'stats_days' => 90,
            'resolve_client_names' => true,
        ];
    }

    /** Unix milliseconds of now minus the given seconds. */
    private static function ms(int $secondsAgo): int
    {
        return Carbon::now('UTC')->subSeconds($secondsAgo)->getTimestampMs();
    }
}
