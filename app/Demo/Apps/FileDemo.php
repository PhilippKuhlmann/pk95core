<?php

namespace App\Demo\Apps;

use App\Http\Support\Format;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Http;

/**
 * PK95 File in demo mode: srv-file01 (192.168.10.12), joined to ad.muster.example, with the six
 * shares of Muster GmbH, their snapshots (the real retention: recent, daily, weekly), the SMB
 * sessions of the office and their open files. Times are Unix milliseconds like the app's.
 */
class FileDemo extends DemoApp
{
    public const VERSION = '1.1.0';

    /** domain SID of MUSTER, as AdDemo::DOMAIN_SID; groups are DOMAIN_SID-<rid> */
    public const DOMAIN_SID = 'S-1-5-21-2847163950-1093826457-3920571846';

    /** AD security groups the shares use → RID (as in AdDemo) */
    public const GROUPS = [
        'Geschäftsführung' => 1103, 'Vertrieb' => 1104, 'Buchhaltung' => 1105, 'Technik' => 1106, 'IT-Admins' => 1107, 'Alle Mitarbeiter' => 1108,
    ];

    private const GIB = 1073741824;

    private const TOTAL_BYTES = 2199023255552; // 2 TiB mount point

    private const SERVER = [
        'hostname' => 'srv-file01', 'fqdn' => 'srv-file01.ad.muster.example', 'netbios_name' => 'SRV-FILE01', 'ip' => '192.168.10.12',
        'realm' => 'ad.muster.example', 'workgroup' => 'MUSTER', 'dc' => ['hostname' => 'srv-dc01', 'ip' => '192.168.10.10'],
    ];

    private const WEEKDAYS = [1, 2, 3, 4, 5];

    /**
     * name → description, permissions [group, access], soft quota GiB (0 = none), used GiB, files,
     * recycle bin GiB, snapshot times (empty = off), keep [recent, daily, weekly], recycle days
     */
    private const SHARES = [
        'Allgemein' => ['Vorlagen, Formulare und Telefonliste für alle', [['Alle Mitarbeiter', 'change'], ['IT-Admins', 'full']], 100, 38.4, 21480, 1.2,
            ['07:00', '12:00', '17:00'], [12, 14, 8], 30],
        'Buchhaltung' => ['Rechnungen, Belege und Jahresabschlüsse', [['Buchhaltung', 'change'], ['Geschäftsführung', 'read']], 100, 93.1, 81234, 2.6,
            ['07:00', '12:00', '17:00'], [12, 14, 8], 60],
        'Vertrieb' => ['Angebote, Kundenprojekte und Präsentationen', [['Vertrieb', 'change'], ['Geschäftsführung', 'read']], 250, 126.7, 44312, 3.4,
            ['07:00', '12:00', '17:00'], [12, 14, 8], 30],
        'Technik' => ['CAD-Zeichnungen, Projektordner und Prüfprotokolle', [['Technik', 'change'], ['Geschäftsführung', 'read'], ['IT-Admins', 'full']], 500, 312.5, 158902, 9.8,
            ['07:00', '12:00', '17:00'], [12, 14, 8], 30],
        'Scans' => ['Eingang der Scanner drucker-eg und drucker-og', [['Alle Mitarbeiter', 'change']], 0, 14.2, 6120, 0.4,
            [], [12, 14, 8], 14],
        'Home' => ['Persönliche Ablage, verbunden als \\\\srv-file01\\home\\%USERNAME%', [['Alle Mitarbeiter', 'change']], 0, 187.3, 96410, 3.9,
            ['12:30'], [5, 14, 8], 30],
    ];

    /** user → [computer, IP, shares, connected minutes ago, protocol, encrypted] */
    private const SESSIONS = [
        'l.fischer' => ['PC-BUCHHALTUNG1', '192.168.10.131', ['Buchhaltung', 'Allgemein', 'Home'], 212, 'SMB3_11', true],
        'j.schaefer' => ['PC-BUCHHALTUNG2', '192.168.10.132', ['Buchhaltung', 'Home'], 198, 'SMB3_11', true],
        'a.schmidt' => ['NB-SCHMIDT', '192.168.10.121', ['Vertrieb', 'Allgemein', 'Home'], 143, 'SMB3_11', true],
        's.wagner' => ['NB-WAGNER', '192.168.10.124', ['Vertrieb', 'Allgemein', 'Home'], 187, 'SMB3_11', true],
        'm.hoffmann' => ['NB-HOFFMANN', '192.168.10.125', ['Technik', 'Home'], 229, 'SMB3_11', true],
        'd.koch' => ['NB-KOCH', '192.168.10.126', ['Technik', 'Allgemein', 'Home'], 176, 'SMB3_11', true],
        'f.neumann' => ['PC-TECHNIK1', '192.168.10.135', ['Technik', 'Allgemein'], 164, 'SMB3_02', false],
        't.becker' => ['MAC-BECKER', '192.168.10.140', ['Technik', 'Allgemein', 'Home'], 96, 'SMB3_11', true],
        'l.richter' => ['PC-EMPFANG', '192.168.10.110', ['Allgemein', 'Scans'], 241, 'SMB3_11', true],
    ];

    /** [share, path, user, mode, oplock, minutes ago] */
    private const OPEN_FILES = [
        ['Buchhaltung', '2026/Rechnungseingang/Dezember/RE-2026-1187.pdf', 'l.fischer', 'read', 'none', 4],
        ['Buchhaltung', 'Lohn/2026/Lohnjournal_11-2026.xlsx', 'l.fischer', 'write', 'batch', 37],
        ['Buchhaltung', 'Jahresabschluss/2025/Bilanz_2025_Entwurf.xlsx', 'j.schaefer', 'write', 'batch', 58],
        ['Vertrieb', 'Präsentationen/Produktvorstellung_2027.pptx', 'a.schmidt', 'read', 'level2', 21],
        ['Vertrieb', 'Angebote/2026/ANG-2026-0412_Stadtwerke_Musterstadt.docx', 's.wagner', 'write', 'batch', 12],
        ['Vertrieb', 'Kunden/Musterbau AG/Rahmenvertrag_2027.pdf', 's.wagner', 'read', 'none', 46],
        ['Technik', 'Projekte/P-2611_Hallenneubau/Zeichnungen/Grundriss_EG_rev3.dwg', 'm.hoffmann', 'write', 'exclusive', 74],
        ['Technik', 'Prüfprotokolle/2026/PP-2026-118.pdf', 'd.koch', 'read', 'none', 9],
        ['Technik', 'Projekte/P-2604_Lüftung/Stückliste.xlsx', 'f.neumann', 'write', 'batch', 31],
        ['Allgemein', 'IT/Anleitungen/VPN_einrichten.pdf', 't.becker', 'read', 'none', 15],
        ['Allgemein', 'Telefonliste.xlsx', 'l.richter', 'read', 'level2', 63],
        ['Allgemein', 'Urlaubsplanung_2027.xlsx', 'd.koch', 'write', 'batch', 18],
        ['Scans', '2026-12/Scan_Posteingang_0834.pdf', 'l.richter', 'read', 'none', 6],
        ['Home', 'a.schmidt/Notizen/Strategie_2027.docx', 'a.schmidt', 'write', 'batch', 27],
    ];

    private const MACOS_NOTICE = 'Die macOS-Unterstützung gilt für neue Verbindungen. Bereits verbundene Macs behalten das bisherige Verhalten, bis sie die Freigabe trennen und neu verbinden.';

    public function manifest(): array
    {
        return [
            'id' => 'file', 'name' => 'PK95 File', 'version' => self::VERSION, 'protocol' => 1, 'icon' => 'box',
            'menu' => [
                ['key' => 'server', 'label' => 'Dateiserver', 'icon' => 'server'],
                ['key' => 'shares', 'label' => 'Freigaben', 'icon' => 'box'],
                ['key' => 'sessions', 'label' => 'Sitzungen', 'icon' => 'user'],
            ],
            'capabilities' => ['events', 'backup'],
            'events' => [],
        ];
    }

    protected function get(string $path, array $query): mixed
    {
        $path = rawurldecode($path);

        if (preg_match('#^/api/shares/([^/]+)(/.*)?$#', $path, $m)) {
            $share = $this->share($m[1]);
            $rest = $m[2] ?? '';

            return match (true) {
                $share === null => null,
                $rest === '' => $share,
                $rest === '/snapshots' => ['items' => $this->snapshots($share['name']), 'backend' => 'rsync'],
                default => null,
            };
        }

        return match ($path) {
            '/api/setup' => $this->setup(),
            '/api/setup/ip-check' => $this->ipCheck((string) ($query['ip'] ?? '')),
            '/api/status' => $this->status(),
            '/api/dashboard' => $this->dashboard(),
            '/api/shares' => ['items' => $items = $this->shares(), 'total' => count($items)],
            '/api/sessions' => ['items' => $items = $this->sessions(), 'total' => count($items)],
            '/api/open-files' => ['items' => $items = $this->openFiles((string) ($query['share'] ?? '')), 'total' => count($items)],
            '/api/settings' => $this->settings(),
            '/api/orphans' => ['items' => []],
            '/api/jobs' => ['items' => []],
            default => null,
        };
    }

    protected function write(string $method, string $path, array $body): mixed
    {
        $path = rawurldecode($path);
        $job = fn (string $kind) => Http::response(['job' => ['id' => substr(md5($kind.$path), 0, 12), 'kind' => $kind, 'state' => 'queued']], 202);

        if ($path === '/api/settings' && $method === 'PUT') {
            $settings = $this->settings();
            $new = array_replace($settings, array_intersect_key($body, $settings));
            $changed = array_key_exists('macos', $body) && (bool) $body['macos'] !== (bool) $settings['macos'];

            return $new + ['notice' => $changed ? self::MACOS_NOTICE : ''];
        }
        if ($path === '/api/setup' && $method === 'POST') {
            return Http::response(['error' => 'Der Dateiserver ist bereits eingerichtet.'], 409);
        }
        if ($path === '/api/join' && $method === 'POST') {
            return Http::response(['state' => 'joining'], 202);
        }
        if ($path === '/api/shares' && $method === 'POST') {
            $name = trim((string) ($body['name'] ?? ''));
            if ($this->share($name) !== null) {
                return Http::response(['error' => 'Bitte Eingaben prüfen.', 'fields' => ['name' => 'Eine Freigabe mit diesem Namen gibt es bereits.']], 422);
            }

            return self::created(array_replace($this->shareData($name, ['', [], 0, 0, 0, 0, ['07:00', '12:00', '17:00'], [12, 14, 8], 30]),
                array_diff_key($body, ['permissions' => 0, 'adopt' => 0]), ['status' => 'ok']));
        }
        if (preg_match('#^/api/shares/([^/]+)(/.*)?$#', $path, $m)) {
            $share = $this->share($m[1]);
            $rest = $m[2] ?? '';
            if ($share === null) {
                return null;
            }

            return match (true) {
                $rest === '/permissions' => ! empty($body['propagate']) ? $job('permissions') : array_replace($share, ['permissions' => (array) ($body['permissions'] ?? [])]),
                $rest === '/snapshots' && $method === 'POST' => $job('snapshot'),
                str_starts_with($rest, '/snapshots/') && $method === 'DELETE' => $job('snapshot_delete'),
                $rest === '' && $method === 'PUT' => array_replace($share, array_diff_key($body, ['name' => 0])),
                $rest === '' && $method === 'DELETE' => self::noContent(),
                default => parent::write($method, $path, $body),
            };
        }
        if (str_starts_with($path, '/api/sessions/') && $method === 'DELETE') {
            return self::noContent();
        }

        return parent::write($method, $path, $body);
    }

    // --- server ----------------------------------------------------------------------------

    /** @return array<string, mixed> */
    private function setup(): array
    {
        $joined = self::ms(47 * 86400 + 3 * 3600);

        return [
            'state' => 'ready', 'error' => '',
            'log' => ['Datenordner geprüft (zfs, 2 TB)', 'Adresse 192.168.10.12 auf eth0 eingerichtet', 'Offline-Beitritt zu ad.muster.example', 'winbind verbunden', 'Fertig'],
            'started_at' => $joined - 34000, 'finished_at' => $joined,
            'defaults' => ['hostname' => 'srv-file01', 'ip' => '192.168.10.12', 'ip_source' => 'probe', 'interface' => 'eth0', 'subnet' => '192.168.10.0/24',
                'host_ips' => ['192.168.10.5']],
            'storage' => ['path' => '/srv/files', 'fs_type' => 'zfs', 'total_bytes' => self::TOTAL_BYTES, 'free_bytes' => $this->storage()['free_bytes'],
                'on_system_disk' => false, 'xattr' => true, 'hardlinks' => true, 'reflink' => false, 'problems' => [], 'warnings' => []],
            'server' => self::SERVER,
        ];
    }

    /** @return array<string, mixed> */
    private function ipCheck(string $ip): array
    {
        $taken = ['192.168.10.1' => 'b0:f2:08:4c:1a:01', '192.168.10.5' => 'bc:24:11:4a:1c:05', '192.168.10.10' => 'bc:24:11:7e:20:0a',
            '192.168.10.12' => 'bc:24:11:5d:93:0c', '192.168.10.20' => '00:11:32:7b:4c:20', '192.168.10.40' => '00:80:77:3e:91:40'];
        $mac = $taken[$ip] ?? null;

        return ['ip' => $ip, 'ok' => $mac === null, 'message' => $mac !== null ? "Die Adresse {$ip} ist im Netz bereits vergeben (MAC {$mac})." : ''];
    }

    /** @return array<string, mixed> */
    private function status(): array
    {
        $checked = self::ms(self::rng('file.trust')->getInt(20, 280));
        $service = fn (int $pid) => ['state' => 'running', 'pid' => $pid, 'restarts' => 0, 'last_exit' => ''];

        return [
            'version' => self::VERSION, 'core_mode' => true, 'state' => 'ready', 'started_at' => self::ms(11 * 86400 + 4 * 3600),
            'smbd' => $service(214), 'winbindd' => $service(198),
            'trust' => ['ok' => true, 'checked_at' => $checked, 'message' => ''],
            'ip' => ['address' => self::SERVER['ip'], 'mode' => 'managed', 'interface' => 'eth0', 'present' => true, 'conflict' => false],
            'idmap' => ['backend' => 'rid', 'range' => [10000, 64999], 'max_rid' => 54999, 'next_rid' => 1187, 'percent' => 2, 'checked_at' => $checked, 'warning' => ''],
            'server' => ['hostname' => self::SERVER['hostname'], 'fqdn' => self::SERVER['fqdn'], 'realm' => self::SERVER['realm'],
                'workgroup' => self::SERVER['workgroup'], 'dc' => 'srv-dc01.ad.muster.example'],
        ];
    }

    /** @return array<string, mixed> */
    private function dashboard(): array
    {
        $last = 0;
        $next = PHP_INT_MAX;
        $count = 0;
        foreach (self::SHARES as $name => $def) {
            if ($def[6] === []) {
                continue;
            }
            $count += count($this->snapshots($name));
            // the last weekday slot: on a weekend or early on a Monday it lies up to three days back
            $last = max($last, self::slots($def[6], 3)[0]->getTimestampMs());
            $next = min($next, self::nextSlot($def[6])->getTimestampMs());
        }
        $warnings = [];
        foreach ($this->shares() as $share) {
            if (in_array($share['status'], ['soft_quota_warning', 'soft_quota_exceeded'], true)) {
                $pct = intdiv($share['usage']['bytes'] * 100, $share['soft_quota']['size_bytes']);
                $warnings[] = ['level' => 'warning', 'code' => 'soft_quota', 'message' => "Freigabe „{$share['name']}“: {$pct} % des Kontingents belegt."];
            }
        }

        return [
            'shares' => count(self::SHARES), 'sessions' => count(self::SESSIONS), 'open_files' => count(self::OPEN_FILES),
            'storage' => $this->storage(),
            'snapshots' => ['last_run_at' => $last, 'last_ok' => true, 'next_run_at' => $next, 'failed_shares' => [], 'count' => $count],
            'warnings' => $warnings,
        ];
    }

    /** @return array<string, int> */
    private function storage(): array
    {
        $shares = $snapshots = $recycle = 0;
        foreach ($this->shares() as $share) {
            $shares += $share['usage']['bytes'];
            $snapshots += $share['usage']['snapshot_bytes'];
            $recycle += $share['usage']['recycle_bytes'];
        }
        $used = $shares + $snapshots + $recycle + (int) (6.8 * self::GIB);
        $free = self::TOTAL_BYTES - $used;

        return ['total_bytes' => self::TOTAL_BYTES, 'used_bytes' => $used, 'free_bytes' => $free, 'free_percent' => intdiv($free * 100, self::TOTAL_BYTES),
            'share_bytes' => $shares, 'snapshot_bytes' => $snapshots, 'recycle_bytes' => $recycle, 'scanned_at' => self::scannedAt()];
    }

    /** @return array<string, mixed> */
    private function settings(): array
    {
        return ['scan_interval_minutes' => 60, 'disk_warn_percent' => 20, 'disk_critical_percent' => 10, 'snapshot_min_free_percent' => 15,
            'smb_encryption' => 'desired', 'min_protocol' => 'SMB3_00', 'macos' => true];
    }

    // --- shares ----------------------------------------------------------------------------

    /** @return list<array<string, mixed>> */
    private function shares(): array
    {
        return array_map(fn (string $name) => $this->shareData($name, self::SHARES[$name]), array_keys(self::SHARES));
    }

    /** @return array<string, mixed>|null the share of a name (case-insensitive like Samba) */
    private function share(string $name): ?array
    {
        foreach (array_keys(self::SHARES) as $known) {
            if (strcasecmp($known, $name) === 0) {
                return $this->shareData($known, self::SHARES[$known]);
            }
        }

        return null;
    }

    /**
     * @param  array<int, mixed>  $def  one row of SHARES
     * @return array<string, mixed>
     */
    private function shareData(string $name, array $def): array
    {
        [$description, $permissions, $quotaGib, $usedGib, $files, $recycleGib, $times, $keep, $recycleDays] = $def;
        $used = (int) round($usedGib * self::GIB);
        $quota = $quotaGib * self::GIB;
        $status = match (true) {
            $quota > 0 && $used >= $quota => 'soft_quota_exceeded',
            $quota > 0 && $used * 100 >= $quota * 90 => 'soft_quota_warning',
            default => 'ok',
        };
        $snapshotBytes = array_sum(array_column($this->snapshots($name), 'unique_bytes'));

        return [
            'name' => $name, 'description' => $description, 'enabled' => true, 'hidden' => str_ends_with($name, '$'), 'path' => 'shares/'.$name,
            'unc' => '\\\\'.self::SERVER['fqdn'].'\\'.$name, 'unc_short' => '\\\\'.self::SERVER['netbios_name'].'\\'.$name,
            'permissions' => array_map(fn (array $p) => self::group($p[0]) + ['access' => $p[1]], $permissions),
            'fixed_permissions' => [
                ['sid' => self::DOMAIN_SID.'-512', 'name' => 'MUSTER\\Domain Admins', 'type' => 'group', 'access' => 'full'],
                ['sid' => 'S-1-5-18', 'name' => 'NT AUTHORITY\\SYSTEM', 'type' => 'well_known', 'access' => 'full'],
            ],
            'abe' => true,
            'recycle' => ['enabled' => true, 'keep_days' => $recycleDays, 'max_file_mb' => $name === 'Technik' ? 2048 : 0, 'exclude' => ['*.tmp', '~$*', '*.~*']],
            'snapshots' => ['enabled' => $times !== [], 'schedule' => ['times' => $times !== [] ? $times : ['07:00', '12:00', '17:00'], 'weekdays' => self::WEEKDAYS],
                'keep' => ['recent' => $keep[0], 'daily' => $keep[1], 'weekly' => $keep[2]], 'estimate_bytes' => (int) round($used * 0.6)],
            'soft_quota' => ['size_bytes' => $quota, 'warn_percent' => 90, 'lock_when_exceeded' => false],
            'usage' => ['bytes' => $used, 'files' => $files, 'recycle_bytes' => (int) round($recycleGib * self::GIB), 'snapshot_bytes' => $snapshotBytes,
                'scanned_at' => self::scannedAt()],
            'status' => $status,
            'created_at' => self::ms(47 * 86400 - (int) array_search($name, array_keys(self::SHARES), true) * 1800),
        ];
    }

    /** @return array{sid: string, name: string, type: string} */
    private static function group(string $name): array
    {
        return ['sid' => self::DOMAIN_SID.'-'.self::GROUPS[$name], 'name' => 'MUSTER\\'.$name, 'type' => 'group'];
    }

    /**
     * The snapshots of a share as the retention keeps them: the last N, the newest of each of the
     * last days and of the last weeks (and one taken by hand in Technik). Newest first.
     *
     * @return list<array<string, mixed>>
     */
    private function snapshots(string $name): array
    {
        $def = self::SHARES[$name] ?? null;
        if ($def === null || $def[6] === []) {
            return [];
        }
        [, , , $usedGib, $files, , $times, [$recent, $daily, $weekly]] = $def;
        $slots = self::slots($times, 70);
        if ($name === 'Technik') {
            // „Jetzt sichern“ before a big drawing revision two days ago
            $slots[] = Carbon::now(Format::timezone())->subDays(2)->setTime(15, 42, 7);
            usort($slots, fn (Carbon $a, Carbon $b) => $b->getTimestamp() <=> $a->getTimestamp());
        }

        $out = [];
        $days = $weeks = [];
        foreach ($slots as $i => $at) {
            $keptBy = [];
            if ($i < $recent) {
                $keptBy[] = 'recent';
            }
            $day = $at->format('Y-m-d');
            if (! isset($days[$day]) && count($days) < $daily) {
                $days[$day] = true;
                $keptBy[] = 'daily';
            }
            $week = $at->format('o-W');
            if (! isset($weeks[$week]) && count($weeks) < $weekly) {
                $weeks[$week] = true;
                $keptBy[] = 'weekly';
            }
            if ($keptBy === []) {
                continue;
            }
            $id = '@GMT-'.$at->copy()->utc()->format('Y.m.d-H.i.s');
            $rng = self::rng('file.snapshot.'.$name.$id);
            $out[] = [
                'id' => $id, 'created_at' => $at->getTimestampMs(), 'manual' => $at->second === 7,
                'files' => max(0, $files - count($out) * $rng->getInt(4, 38)),
                'unique_bytes' => (int) ($usedGib * self::GIB * $rng->getInt(8, 55) / 10000),
                'duration_ms' => $rng->getInt(9000, 95000), 'kept_by' => $keptBy,
            ];
        }

        return $out;
    }

    /**
     * Scheduled snapshot times (local time, Mon–Fri) before now, newest first.
     *
     * @param  list<string>  $times  "HH:MM"
     * @return list<Carbon>
     */
    private static function slots(array $times, int $days): array
    {
        $now = Carbon::now(Format::timezone());
        $out = [];
        for ($d = 0; $d <= $days; $d++) {
            $day = $now->copy()->startOfDay()->subDays($d);
            if (! in_array($day->isoWeekday(), self::WEEKDAYS, true)) {
                continue;
            }
            foreach (array_reverse($times) as $time) {
                [$h, $m] = array_map('intval', explode(':', $time));
                $at = $day->copy()->setTime($h, $m);
                if ($at->lt($now)) {
                    $out[] = $at;
                }
            }
        }

        return $out;
    }

    /** @param  list<string>  $times */
    private static function nextSlot(array $times): Carbon
    {
        $now = Carbon::now(Format::timezone());
        for ($d = 0; $d <= 7; $d++) {
            $day = $now->copy()->startOfDay()->addDays($d);
            if (! in_array($day->isoWeekday(), self::WEEKDAYS, true)) {
                continue;
            }
            foreach ($times as $time) {
                [$h, $m] = array_map('intval', explode(':', $time));
                $at = $day->copy()->setTime($h, $m);
                if ($at->gt($now)) {
                    return $at;
                }
            }
        }

        return $now->addDay();
    }

    // --- sessions --------------------------------------------------------------------------

    /** @return list<array<string, mixed>> */
    private function sessions(): array
    {
        $out = [];
        $i = 0;
        foreach (self::SESSIONS as $user => [$host, $ip, $shares, $minutes, $protocol, $encrypted]) {
            $files = array_values(array_filter(self::OPEN_FILES, fn ($f) => $f[2] === $user));
            $out[] = [
                'id' => self::sessionId($user), 'pid' => 3100 + 47 * $i++, 'user' => 'MUSTER\\'.$user, 'machine' => $ip, 'hostname' => $host,
                'protocol' => $protocol, 'encrypted' => $encrypted, 'signed' => true, 'connected_at' => self::ms($minutes * 60 + 17),
                'shares' => array_values(array_unique([...$shares, ...array_column($files, 0)])), 'open_files' => count($files),
            ];
        }

        return $out;
    }

    /** @return list<array<string, mixed>> */
    private function openFiles(string $share): array
    {
        $out = [];
        foreach (self::OPEN_FILES as [$name, $path, $user, $mode, $oplock, $minutes]) {
            if ($share !== '' && strcasecmp($share, $name) !== 0) {
                continue;
            }
            $out[] = ['share' => $name, 'path' => $path, 'user' => 'MUSTER\\'.$user, 'session_id' => self::sessionId($user),
                'mode' => $mode, 'oplock' => $oplock, 'opened_at' => self::ms($minutes * 60 + 31)];
        }

        return $out;
    }

    private static function sessionId(string $user): string
    {
        return (string) (41000 + array_search($user, array_keys(self::SESSIONS), true) * 113);
    }

    // --- time ------------------------------------------------------------------------------

    /** Unix milliseconds of now minus the given seconds. */
    private static function ms(int $seconds): int
    {
        return self::agoTs($seconds) * 1000;
    }

    /** the hourly usage scan: at the last full hour */
    private static function scannedAt(): int
    {
        return Carbon::now('UTC')->startOfHour()->getTimestampMs();
    }
}
