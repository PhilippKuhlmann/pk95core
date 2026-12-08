<?php

namespace App\Services\Dashboard;

use App\Models\InstalledApp;
use App\Modules\Ad\AdTime;
use App\Modules\Dns\CountrySplit as DnsCountrySplit;
use App\Modules\Proxy\AccessLog;
use App\Modules\Proxy\Waf;
use App\Modules\Time\Overview as TimeOverview;
use App\Modules\Uptime\Bars;
use App\Services\Apps\AppException;
use App\Support\Settings;
use Illuminate\Http\Client\Response;
use Illuminate\Support\Facades\Cache;
use Throwable;

/**
 * Figures of the last 24 h per app for the dashboard, from the apps' own APIs. Each app is
 * read at most every TTL seconds (the tiles and the problem list share the cached result), and
 * a failing app only gives {ok: false, error} for its own tile. An app Core has no figures for
 * gives {ok: true, none: true}: nothing to show, and nothing wrong.
 *
 * "warnings" (optional, any app): [{text, page}] for "Probleme & Warnungen", page = module page.
 */
class AppFigures
{
    public const TTL = 45;

    /** Certificates that expire within this many days are a problem. */
    public const CERT_WARN_DAYS = 14;

    /** The client filter (exclude_client) of PK95 Proxy, also on /api/stats. */
    public const PROXY_CLIENT_FILTER = '1.3.0';

    /**
     * @return array<string, mixed> {ok: true, ...}, {ok: true, none: true} or {ok: false, error: string}
     */
    public function for(InstalledApp $app): array
    {
        if ($app->status !== InstalledApp::RUNNING) {
            return ['ok' => false, 'error' => 'Die App läuft gerade nicht.'];
        }
        $method = match ($app->app_id) {
            'dns' => 'dns', 'proxy' => 'proxy', 'uptime' => 'uptime', 'proxapps' => 'proxapps', 'ad' => 'ad', 'file' => 'file', 'dyndns' => 'dyndns', 'time' => 'time',
            default => null,
        };
        if ($method === null) {
            return ['ok' => true, 'none' => true];
        }
        $key = "dashboard.figures.{$app->app_id}.".md5((string) json_encode(self::hiddenClients($app)));

        return Cache::remember($key, self::TTL, function () use ($app, $method) {
            try {
                return $this->{$method}($app);
            } catch (AppException $e) {
                return ['ok' => false, 'error' => $e->getMessage()];
            } catch (Throwable $e) {
                report($e);

                return ['ok' => false, 'error' => 'Die Antwort der App war nicht lesbar.'];
            }
        });
    }

    /**
     * Clients hidden on Proxy → Zugriffe, left out of the Proxy figures too (needs a Proxy that
     * knows exclude_client; older ones would ignore it and count everything).
     *
     * @return list<string>
     */
    public static function hiddenClients(InstalledApp $app): array
    {
        if ($app->app_id !== 'proxy' || ! $app->version || version_compare(ltrim($app->version, 'v'), self::PROXY_CLIENT_FILTER, '<')) {
            return [];
        }

        return array_values(array_filter((array) Settings::get(AccessLog::HIDDEN_SETTING), 'is_string'));
    }

    // ------------------------------------------------------------------------------------

    /** @return array<string, mixed> */
    private function dns(InstalledApp $app): array
    {
        $stats = self::json($app->client()->get('/api/stats', ['hours' => 24]));
        $t = (array) ($stats['totals'] ?? []);
        $queries = (int) ($t['queries'] ?? 0);

        return [
            'ok' => true,
            'queries' => $queries,
            'blockedPct' => (float) ($t['blocked_pct'] ?? ($queries ? ($t['blocked'] ?? 0) / $queries * 100 : 0)),
            'cachedPct' => $queries ? (int) ($t['cached'] ?? 0) / $queries * 100 : 0.0,
            'avgMs' => isset($t['avg_ms']) ? (float) $t['avg_ms'] : null,
            'series' => array_values((array) ($stats['series'] ?? [])),
            'daily' => ($stats['granularity'] ?? 'hour') === 'day',
            'countries' => $this->dnsCountries($app, $stats),
        ];
    }

    /**
     * Countries of the answers (PK95 DNS 1.2.0, split into let through and blocked since 1.3.0)
     * for the dashboard card; null before 1.2.0 (no top_countries).
     *
     * @param  array<mixed>  $stats
     * @return array{rows: list<array<string, mixed>>, split: bool, reached: int, unknownBlocked: int, available: bool}|null
     */
    private function dnsCountries(InstalledApp $app, array $stats): ?array
    {
        if (! array_key_exists('top_countries', $stats)) {
            return null;
        }
        $top = array_values((array) $stats['top_countries']);
        // the GeoIP database may still be loading; a failing /api/geo hides nothing
        $available = true;
        try {
            $geo = $app->client()->get('/api/geo');
            $available = ! $geo->successful() || ($geo->json('available') ?? true) !== false;
        } catch (AppException) {
            // keep the countries
        }

        return [
            'rows' => DnsCountrySplit::rows($top),
            'split' => DnsCountrySplit::hasSplit($top),
            'reached' => count($top),
            'unknownBlocked' => (int) ($stats['totals']['unknown_blocked'] ?? 0),
            'available' => $available,
        ];
    }

    /** @return array<string, mixed> */
    private function proxy(InstalledApp $app): array
    {
        $client = $app->client();
        $hidden = self::hiddenClients($app);
        $query = 'range=24h'.implode('', array_map(fn ($c) => '&exclude_client='.rawurlencode($c), $hidden));
        $stats = self::json($client->get('/api/stats', $query));
        $requests = (int) ($stats['requests'] ?? 0);

        // the rest is a bonus: a page that fails leaves its figure empty
        $optional = function (string $path, array $query = []) use ($client): ?array {
            try {
                $response = $client->get($path, $query);

                return $response->successful() ? (array) $response->json() : null;
            } catch (AppException) {
                return null;
            }
        };
        $security = $optional('/api/security');
        $hosts = collect($optional('/api/hosts') ?? [])->keyBy('id');
        $down = collect($optional('/api/hosts/checks') ?? [])
            ->filter(fn ($c) => ($c['upstream_known'] ?? false) && ! ($c['upstream_up'] ?? true) && ($hosts[$c['host_id'] ?? 0]['enabled'] ?? false))
            ->map(fn ($c) => ['domain' => (string) ($hosts[$c['host_id']]['domains'][0] ?? '?'), 'error' => (string) ($c['upstream_error'] ?? '')])
            ->values()->all();
        $certs = $optional('/api/certificates') ?? [];
        $limit = now()->getTimestamp() + self::CERT_WARN_DAYS * 86400;
        $expiring = collect([...($certs['hosts'] ?? []), ...($certs['custom'] ?? [])])
            ->filter(fn ($c) => ($c['enabled'] ?? true) && ($c['status'] ?? 'ok') === 'ok' && (int) ($c['not_after'] ?? 0) > 0 && (int) $c['not_after'] < $limit)
            ->map(fn ($c) => ['domain' => (string) ($c['domain'] ?? $c['name'] ?? '?'), 'days' => (int) floor(((int) $c['not_after'] - now()->getTimestamp()) / 86400)])
            ->sortBy('days')->values()->all();
        $updates = $optional('/api/updates');
        // web firewall (a Proxy without it: nothing); today = since local midnight
        $wafStatus = Waf::status($app);
        $wafToday = $wafStatus === null ? null : $optional('/api/waf/stats', ['from' => Waf::from(0), 'to' => now()->getTimestampMs()]);

        return [
            'ok' => true,
            'requests' => $requests,
            'errorPct' => $requests ? (int) ($stats['errors_5xx'] ?? 0) / $requests * 100 : 0.0,
            'bytes' => (int) ($stats['bytes'] ?? 0) + (int) ($stats['bytes_in'] ?? 0),
            'bans' => isset($security['bans_total']) ? (int) $security['bans_total'] : null,
            'hidden' => $hidden,
            'series' => array_values((array) ($stats['series'] ?? [])),
            'bucketMs' => (int) ($stats['bucket_ms'] ?? 3600000),
            'downHosts' => $down,
            'expiring' => $expiring,
            'vulns' => is_array($updates['vulns']['vulns'] ?? null) ? count($updates['vulns']['vulns']) : null,
            'waf' => $wafStatus === null ? null : [
                'hits' => isset($wafToday['hits']) ? (int) $wafToday['hits'] : null,
                'blocks' => isset($wafToday['hits']) ? (int) ($wafToday['blocks'] ?? 0) : null,
                'rules' => array_slice(array_values(array_filter((array) ($wafToday['top_rules'] ?? []), 'is_array')), 0, 3),
                'hosts' => array_slice(array_values(array_filter((array) ($wafToday['top_hosts'] ?? []), 'is_array')), 0, 3),
            ],
            // fail-open: without rules no host is protected, a host whose rules did not load runs without
            'warnings' => $wafStatus === null ? [] : [
                ...($wafStatus['rules_loaded'] ? [] : [['text' => 'Web-Firewall: Die Regeln sind nicht geladen, kein Host ist geschützt'
                    .($wafStatus['error'] !== '' ? ': '.$wafStatus['error'] : '.'), 'page' => 'waf', 'tone' => 'bad']]),
                ...array_map(fn (array $h) => ['text' => 'Web-Firewall für '.($h['domain'] ?? 'Host '.($h['host_id'] ?? '?')).' nicht geladen, der Host läuft ohne Schutz: '.trim((string) $h['error']),
                    'page' => 'waf', 'tone' => 'bad'], array_values(array_filter($wafStatus['hosts'], fn ($h) => trim((string) ($h['error'] ?? '')) !== ''))),
            ],
        ];
    }

    /** @return array<string, mixed> */
    private function uptime(InstalledApp $app): array
    {
        $monitors = collect(self::json($app->client()->get('/api/monitors')));
        $active = $monitors->where('status', '!=', 'paused');
        $withValue = $active->filter(fn ($m) => is_numeric($m['uptime24h'] ?? null));
        $outages = $monitors->sum(fn ($m) => is_array($m['bars24h'] ?? null) ? self::outages($m['bars24h']) : 0);
        $hasBars = $monitors->contains(fn ($m) => is_array($m['bars24h'] ?? null));
        // strips: failing monitors first, then by name
        $strips = $monitors->filter(fn ($m) => Bars::strip($m) !== null)
            ->sortBy(fn ($m) => [($m['status'] ?? '') === 'down' ? 0 : (($m['status'] ?? '') === 'warn' ? 1 : 2), mb_strtolower((string) ($m['name'] ?? ''))])
            ->take(8)->map(fn ($m) => ['name' => (string) ($m['name'] ?? '?'), 'status' => (string) ($m['status'] ?? ''), 'strip' => Bars::strip($m)])
            ->values()->all();

        return [
            'ok' => true,
            'total' => $monitors->count(),
            'up' => $monitors->where('status', 'up')->count(),
            'down' => $monitors->where('status', 'down')->count(),
            'warn' => $monitors->where('status', 'warn')->count(),
            'paused' => $monitors->where('status', 'paused')->count(),
            'availability' => $withValue->isNotEmpty() ? (float) $withValue->avg(fn ($m) => (float) $m['uptime24h']) : null,
            'outages' => $hasBars ? $outages : null,
            'downMonitors' => $monitors->where('status', 'down')->pluck('name')->map(fn ($n) => (string) $n)->values()->all(),
            'strips' => $strips,
        ];
    }

    /** @return array<string, mixed> */
    private function proxapps(InstalledApp $app): array
    {
        $answer = self::json($app->client()->post('/api/bridge/dashboard', ['mount' => [], 'query' => [], 'errors' => []]));
        $view = (array) ($answer['view'] ?? []);
        $counts = array_map('intval', (array) ($view['counts'] ?? []));

        return [
            'ok' => true,
            'deployed' => $counts['success'] ?? 0,
            'active' => ($counts['queued'] ?? 0) + ($counts['running'] ?? 0),
            'failed' => $counts['failed'] ?? 0,
            'connections' => count((array) ($view['connections'] ?? [])),
        ];
    }

    /** names of the Samba services in /api/status */
    private const AD_SERVICES = ['ldap' => 'LDAP', 'kerberos' => 'Kerberos', 'smb' => 'SMB', 'dns' => 'DNS'];

    /**
     * PK95 AD: the counts of /api/domain, a status line from /api/status and /api/domain (Samba
     * and its services, NTP, the DC's resolver, Unix IDs) and the locked accounts of the user list.
     * Every check that fails is a warning with the app's own message.
     *
     * @return array<string, mixed>
     */
    private function ad(InstalledApp $app): array
    {
        $client = $app->client();
        $status = self::json($client->get('/api/status'));
        $state = (string) ($status['state'] ?? '');
        if ($state !== 'ready') {
            $text = $state === 'provisioning' ? 'PK95 AD: Die Domäne wird gerade eingerichtet.' : 'PK95 AD: Domäne noch nicht eingerichtet';

            return ['ok' => true, 'ready' => false, 'state' => $state, 'warnings' => [['text' => $text, 'page' => 'domain']]];
        }
        $domain = self::json($client->get('/api/domain'));
        $readAt = now()->getTimestampMs();
        $counts = (array) ($domain['counts'] ?? []);

        $checks = [];
        $samba = (array) ($status['samba'] ?? []);
        $sambaState = (string) ($samba['state'] ?? 'running');
        $down = array_values(array_map(fn ($k) => self::AD_SERVICES[$k] ?? strtoupper((string) $k),
            array_keys(array_filter((array) ($samba['services'] ?? []), fn ($up) => ! $up))));
        $checks['samba'] = match (true) {
            // starting, or stopped for a backup: on its way, not a problem
            in_array($sambaState, ['starting', 'backup'], true) => ['label' => 'Samba', 'ok' => true, 'message' => ''],
            $sambaState !== 'running' => ['label' => 'Samba', 'ok' => false,
                'message' => 'Samba läuft nicht'.($sambaState === 'restarting' ? ' und wird neu gestartet' : '').(($samba['last_exit'] ?? '') !== '' ? ': '.$samba['last_exit'] : '.')],
            $down !== [] => ['label' => 'Samba', 'ok' => false,
                'message' => (count($down) === 1 ? 'Der Dienst '.$down[0].' antwortet nicht.' : 'Die Dienste '.implode(', ', $down).' antworten nicht.')],
            default => ['label' => 'Samba', 'ok' => true, 'message' => ''],
        };
        $ntp = (array) ($domain['ntp'] ?? $status['ntp'] ?? []);
        // the clock (PK95 AD 1.4.0): compact "ntp.time"; older versions have none
        $time = AdTime::normalize($ntp['time'] ?? null, $readAt);
        if ($ntp !== []) {
            $checks['ntp'] = match (true) {
                ! ($ntp['available'] ?? true) => ['label' => 'NTP', 'ok' => false, 'tone' => 'warn', 'message' => (string) (($ntp['message'] ?? '') ?: 'NTP ist nicht verfügbar.')],
                in_array($time['status'] ?? null, ['warn', 'error'], true) => ['label' => 'NTP', 'ok' => false, 'tone' => AdTime::tone($time['status']),
                    'message' => $time['message'] !== '' ? $time['message'] : 'Die Uhr weicht ab: '.AdTime::line($time)],
                default => ['label' => 'NTP', 'ok' => true, 'message' => ''],
            };
        }
        foreach (['resolver' => 'DNS-Auflösung', 'idmap' => 'Unix-IDs'] as $key => $label) {
            if (is_array($domain[$key] ?? null)) {
                $checks[$key] = ['label' => $label, 'ok' => (bool) ($domain[$key]['ok'] ?? true), 'message' => (string) (($domain[$key]['message'] ?? '') ?: "{$label}: Problem.")];
            }
        }
        $checks = array_map(fn ($c) => $c + ['tone' => $c['ok'] ? 'ok' : 'warn'], $checks);

        // locked accounts from the user list (at most 2000 items): a bonus, empty when it fails
        $locked = null;
        try {
            $users = $client->get('/api/users');
            if ($users->successful()) {
                $locked = collect((array) $users->json('items'))->where('locked', true)->count();
            }
        } catch (AppException) {
            // shown as "–"
        }

        return [
            'ok' => true,
            'ready' => true,
            'realm' => (string) ($domain['realm'] ?? $status['domain']['realm'] ?? ''),
            'users' => (int) ($counts['users'] ?? 0),
            'groups' => (int) ($counts['groups'] ?? 0),
            'computers' => (int) ($counts['computers'] ?? 0),
            'gpos' => (int) ($counts['gpos'] ?? 0),
            'locked' => $locked,
            'time' => $time,
            'checks' => array_values($checks),
            'warnings' => array_values(array_map(fn ($c) => ['text' => 'PK95 AD: '.$c['message'], 'page' => 'domain', 'tone' => $c['tone']],
                array_filter($checks, fn ($c) => ! $c['ok']))),
        ];
    }

    /** dashboard warning codes of PK95 File that belong to the shares page (else: server) */
    private const FILE_SHARE_CODES = ['soft_quota', 'permissions', 'snapshot'];

    /**
     * PK95 File: not set up yet (state of /api/status) or the figures of /api/dashboard (storage,
     * shares, sessions, open files, snapshots). Its warnings become problems, "critical" as bad.
     *
     * @return array<string, mixed>
     */
    private function file(InstalledApp $app): array
    {
        $client = $app->client();
        $status = self::json($client->get('/api/status'));
        $state = (string) ($status['state'] ?? '');
        if ($state !== 'ready') {
            [$text, $tone] = match ($state) {
                'joining' => ['PK95 File: Der Dateiserver tritt gerade der Domäne bei.', 'warn'],
                'failed' => ['PK95 File: Der Beitritt zur Domäne ist fehlgeschlagen.', 'bad'],
                default => ['PK95 File: Dateiserver noch nicht eingerichtet', 'warn'],
            };

            return ['ok' => true, 'ready' => false, 'state' => $state, 'warnings' => [['text' => $text, 'page' => 'server', 'tone' => $tone]]];
        }
        $dashboard = self::json($client->get('/api/dashboard'));
        $storage = (array) ($dashboard['storage'] ?? []);
        $warnings = array_values(array_filter((array) ($dashboard['warnings'] ?? []), 'is_array'));
        $disk = collect($warnings)->firstWhere('code', 'disk');

        return [
            'ok' => true,
            'ready' => true,
            'fqdn' => (string) ($status['server']['fqdn'] ?? ''),
            'shares' => (int) ($dashboard['shares'] ?? 0),
            'sessions' => (int) ($dashboard['sessions'] ?? 0),
            'openFiles' => (int) ($dashboard['open_files'] ?? 0),
            'total' => (int) ($storage['total_bytes'] ?? 0),
            'used' => (int) ($storage['used_bytes'] ?? 0),
            'free' => (int) ($storage['free_bytes'] ?? 0),
            'freePercent' => isset($storage['free_percent']) ? (int) $storage['free_percent'] : null,
            'diskTone' => is_array($disk) ? (($disk['level'] ?? '') === 'critical' ? 'bad' : 'warn') : 'ok',
            'snapshots' => (int) ($dashboard['snapshots']['count'] ?? 0),
            'snapshotsOk' => (bool) ($dashboard['snapshots']['last_ok'] ?? true),
            'warnings' => array_map(fn (array $w) => [
                'text' => 'PK95 File: '.(string) ($w['message'] ?? $w['code'] ?? ''),
                'page' => in_array($w['code'] ?? '', self::FILE_SHARE_CODES, true) ? 'shares' : 'server',
                'tone' => ($w['level'] ?? '') === 'critical' ? 'bad' : 'warn',
            ], $warnings),
        ];
    }

    /** warning codes of PK95 DynDNS that are problems on the dashboard → the page that deals with them */
    public const DYNDNS_PROBLEMS = ['auth_failed' => 'accounts', 'blocked' => 'entries', 'detection_failed' => 'overview', 'cgnat' => 'overview'];

    /**
     * PK95 DynDNS: the figures of /api/dashboard (addresses, entries, accounts, updates of 24 h,
     * checks) and as problems the warnings of /api/status with the codes of DYNDNS_PROBLEMS
     * ("critical" as bad); the others (sources disagree, no IPv6, retrying) stay on its overview.
     *
     * @return array<string, mixed>
     */
    private function dyndns(InstalledApp $app): array
    {
        $client = $app->client();
        $d = self::json($client->get('/api/dashboard'));
        $status = self::json($client->get('/api/status'));
        $warnings = array_values(array_filter((array) ($status['warnings'] ?? []), fn ($w) => is_array($w) && isset(self::DYNDNS_PROBLEMS[$w['code'] ?? ''])));

        return [
            'ok' => true,
            'ipv4' => (string) ($d['ipv4'] ?? ''),
            'ipv6' => (string) ($d['ipv6'] ?? ''),
            'ipv6Prefix' => (string) ($d['ipv6_prefix'] ?? ''),
            'lastChange' => (int) ($d['last_ip_change_at'] ?? 0),
            'entries' => (int) ($d['entries']['total'] ?? 0),
            'entriesOk' => (int) ($d['entries']['ok'] ?? 0),
            'entryProblems' => (int) ($d['entries']['problems'] ?? 0),
            'accounts' => (int) ($d['accounts']['total'] ?? 0),
            'authFailed' => (int) ($d['accounts']['auth_failed'] ?? 0),
            'updatesOk' => (int) ($d['updates_24h']['ok'] ?? 0),
            'updatesFailed' => (int) ($d['updates_24h']['failed'] ?? 0),
            'lastCheck' => (int) ($d['last_check_at'] ?? 0),
            'warnings' => array_map(fn (array $w) => [
                'text' => 'PK95 DynDNS: '.(string) ($w['message'] ?? $w['code']),
                'page' => self::DYNDNS_PROBLEMS[$w['code']],
                'tone' => ($w['level'] ?? '') === 'critical' ? 'bad' : 'warn',
            ], $warnings),
        ];
    }

    /**
     * PK95 Time: the figures of /api/dashboard (sync, server, sources, clients of 24 h) and all its
     * warnings as problems ("critical" as bad), each linked to the page that deals with it. While the
     * server has no address yet that is the one problem, linked to the setup on the overview.
     *
     * @return array<string, mixed>
     */
    private function time(InstalledApp $app): array
    {
        $d = self::json($app->client()->get('/api/dashboard'));
        $serverState = (string) ($d['server']['state'] ?? '');
        $warnings = array_values(array_filter((array) ($d['warnings'] ?? []), 'is_array'));
        $problems = array_map(fn (array $w) => [
            'text' => 'PK95 Time: '.(string) ($w['message'] ?? $w['code'] ?? ''),
            'page' => TimeOverview::WARNING_PAGES[$w['code'] ?? ''] ?? 'overview',
            'tone' => ($w['level'] ?? '') === 'critical' ? 'bad' : 'warn',
        ], $warnings);
        if ($serverState === 'unconfigured') {
            $problems = [['text' => 'PK95 Time: Zeitserver noch nicht eingerichtet', 'page' => 'overview', 'tone' => 'warn']];
        }

        return [
            'ok' => true,
            'unconfigured' => $serverState === 'unconfigured',
            'sync' => (string) ($d['sync']['state'] ?? ''),
            'reference' => (string) ($d['sync']['reference'] ?? ''),
            'stratum' => (int) ($d['sync']['stratum'] ?? 0),
            'offsetMs' => isset($d['sync']['offset_ms']) ? (float) $d['sync']['offset_ms'] : null,
            'lastSync' => (int) ($d['sync']['last_sync_at'] ?? 0),
            'server' => $serverState,
            'ipv4' => (string) ($d['server']['ipv4'] ?? ''),
            'ipv6' => (string) ($d['server']['ipv6'] ?? ''),
            'sources' => (int) ($d['sources']['total'] ?? 0),
            'reachable' => (int) ($d['sources']['reachable'] ?? 0),
            'clients' => (int) ($d['clients']['active_24h'] ?? 0),
            'requests' => (int) ($d['clients']['requests_24h'] ?? 0),
            'dropped' => (int) ($d['clients']['dropped_24h'] ?? 0),
            'warnings' => $problems,
        ];
    }

    /**
     * @return array<mixed>
     */
    private static function json(Response $response): array
    {
        if (! $response->successful()) {
            throw new AppException((string) ($response->json('error') ?? "Die App antwortet mit HTTP {$response->status()}."));
        }

        return (array) $response->json();
    }

    /**
     * Failed sections in a row count as one outage (like the label of Uptime\Bars).
     *
     * @param  array<mixed>  $bars
     */
    private static function outages(array $bars): int
    {
        $count = 0;
        $in = false;
        foreach ($bars as $bar) {
            $down = is_array($bar) && (int) ($bar['down'] ?? 0) > 0;
            if ($down && ! $in) {
                $count++;
            }
            $in = $down;
        }

        return $count;
    }
}
