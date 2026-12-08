<?php

namespace Tests\Feature;

use App\Livewire\Dashboard;
use App\Livewire\Dashboard\AppPanel;
use App\Models\InstalledApp;
use App\Modules\Dns\Records;
use App\Modules\Time\Clients;
use App\Modules\Time\ClientSetup;
use App\Modules\Time\Overview;
use App\Modules\Time\Settings;
use App\Modules\Time\Sources;
use App\Modules\Time\TimeDns;
use App\Modules\Time\TimeModule;
use App\Services\Catalog\Catalog;
use App\Services\Dashboard\AppFigures;
use App\Services\Dashboard\Problems;
use App\Services\Docker\ContainerSpec;
use App\Support\Settings as CoreSettings;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Blade;
use Illuminate\Support\Facades\Http;
use Livewire\Livewire;

/**
 * The PK95 Time module against an in-memory fake of the app API (host network:
 * http://host.docker.internal:8123, pk95time docs/api.md), with PK95 DNS on
 * http://host.docker.internal:8053 for the DNS records of the client setup.
 */
class TimeModuleTest extends FeatureTestCase
{
    private InstalledApp $time;

    /** @var list<array{method: string, path: string, query: array<string, mixed>, body: mixed}> */
    private array $calls = [];

    /** @var array<string, mixed> state of the fake PK95 Time */
    private array $ts = [];

    /** @var list<array<string, mixed>> records of the fake PK95 DNS */
    private array $records = [];

    protected function setUp(): void
    {
        parent::setUp();
        config(['pk95.catalog_dir' => base_path('catalog'), 'pk95.modules' => ['time' => TimeModule::class]]);
        $this->signIn();
        $menu = [['key' => 'overview', 'label' => 'Übersicht', 'icon' => 'clock'], ['key' => 'sources', 'label' => 'Zeitquellen', 'icon' => 'signal'],
            ['key' => 'clients', 'label' => 'Clients', 'icon' => 'list'], ['key' => 'client-setup', 'label' => 'Clients einrichten', 'icon' => 'info'],
            ['key' => 'settings', 'label' => 'Einstellungen', 'icon' => 'cog']];
        $this->time = InstalledApp::factory()->create(['app_id' => 'time', 'version' => '1.0.0', 'tag' => '1.0.0',
            'manifest' => ['id' => 'time', 'name' => 'PK95 Time', 'version' => '1.0.0', 'protocol' => 1, 'icon' => 'clock', 'menu' => $menu,
                'capabilities' => ['events', 'backup'], 'events' => ['time.synced', 'time.unsynced']]]);

        $this->ts = [
            'network' => ['ip_mode' => 'managed', 'ipv4' => '192.0.2.123', 'ipv6' => '2001:db8:5:1::123', 'dns_name' => 'zeit.muster.internal'],
            'defaults' => ['interface' => 'eth0', 'subnet4' => '192.0.2.0/24', 'prefixes6' => ['2001:db8:5:1::/64'],
                'host_ips' => ['192.0.2.10', '2001:db8:5:1::10'], 'ipv4' => '192.0.2.124', 'ipv4_source' => 'env'],
            'serverState' => 'serving',
            'syncState' => 'synced',
            'portError' => '',
            'sources' => [
                1 => $this->source(1, ['kind' => 'preset', 'preset' => 'pool-de', 'name' => 'NTP-Pool Deutschland', 'max_sources' => 4, 'servers' => [
                    $this->server('de.pool.ntp.org', '203.0.113.41', 'candidate', 255, 120, 0.611),
                    $this->server('de.pool.ntp.org', '203.0.113.42', 'unreachable', 0, null, null),
                ]]),
                2 => $this->source(2, ['kind' => 'preset', 'preset' => 'ptb', 'name' => 'PTB (amtliche Zeit Deutschlands)', 'prefer' => true, 'servers' => [
                    $this->server('ptbtime1.ptb.de', '198.51.100.17', 'selected', 255, 33, 0.218),
                ]]),
                3 => $this->source(3, ['kind' => 'server', 'address' => 'ntp.example.com', 'name' => 'ntp.example.com', 'state' => 'unreachable', 'servers' => [
                    $this->server('ntp.example.com', '203.0.113.99', 'unreachable', 0, null, null),
                ]]),
            ],
            'server' => ['enabled' => true, 'allow' => ['192.0.2.0/24', '2001:db8:5::/48'], 'deny' => [],
                'ratelimit' => ['enabled' => true, 'interval' => 3, 'burst' => 8, 'leak' => 2],
                'local' => ['enabled' => true, 'stratum' => 10, 'orphan' => true], 'nts' => ['enabled' => false]],
            'settings' => ['min_sources' => 1, 'offset_warn_ms' => 100, 'unsync_grace_minutes' => 10, 'source_unreachable_minutes' => 30,
                'stats_days' => 90, 'resolve_client_names' => false],
            'warnings' => [
                ['level' => 'warning', 'code' => 'source_unreachable', 'message' => 'Zeitquelle „ntp.example.com“ ist nicht erreichbar.'],
                ['level' => 'warning', 'code' => 'mixed_smear', 'message' => 'Google verschmiert Schaltsekunden, die anderen Quellen nicht.'],
            ],
            'nextId' => 10,
        ];

        Http::fake([
            'host.docker.internal:8123/*' => fn (Request $r) => $this->api($r),
            'host.docker.internal:8053/*' => fn (Request $r) => $this->dns($r),
        ]);
    }

    /** @return array<string, mixed> */
    private function source(int $id, array $extra): array
    {
        return array_replace(['id' => $id, 'kind' => 'server', 'preset' => '', 'address' => '', 'name' => '', 'nts' => false, 'iburst' => true,
            'prefer' => false, 'max_sources' => 0, 'min_poll' => 6, 'max_poll' => 10, 'enabled' => true, 'state' => 'ok', 'servers' => [],
            'created_at' => 1765188000000, 'updated_at' => 1765188000000], $extra);
    }

    /** @return array<string, mixed> */
    private function server(string $name, string $address, string $state, int $reach, ?int $lastRx, ?float $offset): array
    {
        return ['name' => $name, 'address' => $address, 'state' => $state, 'stratum' => $reach ? 2 : 0, 'poll_s' => 1024, 'reach' => $reach,
            'last_rx_s' => $lastRx, 'offset_ms' => $offset, 'error_ms' => 3.1, 'samples' => 12, 'std_dev_ms' => 0.094, 'freq_ppm' => 0.003,
            'skew_ppm' => 0.021, 'nts' => null];
    }

    /** @return list<array<string, mixed>> */
    private static function presets(): array
    {
        return [
            ['id' => 'ptb', 'name' => 'PTB (amtliche Zeit Deutschlands)', 'pool' => false, 'servers' => ['ptbtime1.ptb.de', 'ptbtime2.ptb.de'], 'nts' => false, 'smear' => false, 'help' => 'Stratum 1.'],
            ['id' => 'cloudflare', 'name' => 'Cloudflare', 'pool' => false, 'servers' => ['time.cloudflare.com'], 'nts' => true, 'smear' => false, 'help' => 'Anycast, unterstützt NTS.'],
            ['id' => 'google', 'name' => 'Google', 'pool' => false, 'servers' => ['time1.google.com'], 'nts' => false, 'smear' => true, 'help' => 'Verschmiert Schaltsekunden.'],
            ['id' => 'pool-de', 'name' => 'NTP-Pool Deutschland', 'pool' => true, 'servers' => ['de.pool.ntp.org'], 'nts' => false, 'smear' => false, 'help' => 'Freiwillige Server.'],
        ];
    }

    private function api(Request $r)
    {
        $url = parse_url($r->url());
        $path = rawurldecode($url['path']);
        parse_str($url['query'] ?? '', $query);
        $method = $r->method();
        $body = json_decode($r->body(), true) ?? [];
        $this->calls[] = ['method' => $method, 'path' => $path, 'query' => $query, 'body' => $body];
        $s = &$this->ts;
        $invalid = fn (array $fields) => Http::response(['error' => 'Bitte Eingaben prüfen.', 'fields' => $fields], 422);
        $configured = $s['network']['ipv4'] !== '';
        $state = $configured ? $s['serverState'] : 'unconfigured';
        $address = fn (string $ip) => ['address' => $ip, 'present' => $ip !== '', 'listening' => $state === 'serving', 'error' => $state === 'port_in_use' ? $s['portError'] : ''];
        $warnings = $state === 'port_in_use'
            ? array_merge([['level' => 'critical', 'code' => 'port_in_use', 'message' => $s['portError'].' Der Zeitserver beantwortet keine Anfragen.']], $s['warnings'])
            : $s['warnings'];

        if ($method === 'GET' && $path === '/api/status') {
            return Http::response([
                'version' => '1.0.0', 'core_mode' => true, 'started_at' => 1765188000000,
                'chronyd' => ['state' => 'running', 'pid' => 41, 'since' => 1765188001000, 'restarts' => 0, 'last_exit' => '', 'version' => '4.6.1', 'clock_control' => false],
                'server' => ['state' => $state, 'message' => '', 'ip_mode' => $s['network']['ip_mode'], 'interface' => 'eth0',
                    // like the app: an object with an empty address before setup, null without IPv6
                    'ipv4' => $address($s['network']['ipv4']), 'ipv6' => $s['network']['ipv6'] !== '' ? $address($s['network']['ipv6']) : null],
                'sync' => ['state' => $s['syncState'], 'synchronized' => $s['syncState'] === 'synced', 'reference' => 'ptbtime1.ptb.de', 'reference_ip' => '198.51.100.17',
                    'reference_id' => 'C6336411', 'stratum' => 2, 'offset_ms' => 0.412, 'last_offset_ms' => 0.038, 'rms_offset_ms' => 0.121,
                    'frequency_ppm' => -12.304, 'residual_freq_ppm' => 0.002, 'skew_ppm' => 0.041, 'root_delay_ms' => 18.2, 'root_dispersion_ms' => 0.9,
                    'update_interval_s' => 1031.4, 'leap' => 'normal', 'last_sync_at' => now()->subSeconds(40)->getTimestampMs(), 'since' => 1765188065000],
                'now' => now()->addMilliseconds(1500)->utc()->format('Y-m-d\TH:i:s.v\Z'),
                'warnings' => $warnings,
            ]);
        }
        if ($method === 'GET' && $path === '/api/dashboard') {
            return Http::response([
                'sync' => ['state' => $s['syncState'], 'reference' => 'ptbtime1.ptb.de', 'stratum' => 2, 'offset_ms' => 0.412, 'rms_offset_ms' => 0.121, 'last_sync_at' => 1765191540000],
                'server' => ['state' => $state, 'ipv4' => $s['network']['ipv4'], 'ipv6' => $s['network']['ipv6']],
                'sources' => ['total' => 3, 'reachable' => 2, 'selected' => 1],
                'clients' => ['active_24h' => 27, 'requests_24h' => 41230, 'dropped_24h' => 12],
                'warnings' => $warnings,
            ]);
        }
        if ($path === '/api/network') {
            if ($method === 'PUT') {
                foreach (['ip_mode', 'ipv4', 'ipv6', 'dns_name'] as $key) {
                    if (array_key_exists($key, $body)) {
                        $s['network'][$key] = (string) $body[$key];
                    }
                }
            }
            if ($method === 'DELETE') {
                $s['network'] = ['ip_mode' => 'managed', 'ipv4' => '', 'ipv6' => '', 'dns_name' => $s['network']['dns_name']];

                return Http::response('', 204);
            }

            return Http::response($s['network'] + ['defaults' => $s['defaults']]);
        }
        if ($method === 'GET' && $path === '/api/network/check') {
            $ip = (string) ($query['ip'] ?? '');

            return Http::response(match ($ip) {
                '192.0.2.50' => ['ip' => $ip, 'ok' => false, 'port_in_use' => false, 'message' => "Die Adresse {$ip} ist im Netz bereits vergeben (MAC bc:24:11:00:00:50)."],
                '192.0.2.60' => ['ip' => $ip, 'ok' => true, 'port_in_use' => true, 'message' => "Port 123 auf {$ip} ist belegt."],
                default => ['ip' => $ip, 'ok' => true, 'port_in_use' => false, 'message' => ''],
            });
        }
        if ($method === 'GET' && $path === '/api/sources/presets') {
            return Http::response(self::presets());
        }
        if ($method === 'POST' && $path === '/api/sources/test') {
            return Http::response(($body['address'] ?? '') === 'ntp.example.com'
                ? ['ok' => false, 'message' => 'Keine Antwort von ntp.example.com (Zeitüberschreitung).']
                : ['ok' => true, 'address' => '203.0.113.40', 'stratum' => 3, 'offset_ms' => 1.2, 'delay_ms' => 14.8, 'nts' => (bool) ($body['nts'] ?? false), 'message' => '']);
        }
        if ($path === '/api/sources') {
            if ($method === 'POST') {
                if (($body['kind'] ?? '') === 'server' && ($body['address'] ?? '') === '192.0.2.123') {
                    return $invalid(['address' => 'Das ist eine eigene Adresse des Servers.']);
                }
                $id = $s['nextId']++;
                $s['sources'][$id] = $this->source($id, $body + ['state' => 'pending']);

                return Http::response($s['sources'][$id], 201);
            }

            return Http::response(['items' => array_values($s['sources']), 'min_sources' => 1]);
        }
        if (preg_match('#^/api/sources/(\d+)$#', $path, $m)) {
            $id = (int) $m[1];
            if (! isset($s['sources'][$id])) {
                return Http::response(['error' => 'Zeitquelle nicht gefunden.'], 404);
            }
            $enabled = array_filter($s['sources'], fn ($x) => $x['enabled']);
            if ($method === 'DELETE') {
                if (count($enabled) === 1 && $s['sources'][$id]['enabled']) {
                    return Http::response(['error' => 'Die letzte Zeitquelle kann nicht gelöscht werden.'], 409);
                }
                unset($s['sources'][$id]);

                return Http::response('', 204);
            }
            if ($method === 'PUT') {
                if (isset($body['kind']) || isset($body['preset'])) {
                    return $invalid(['kind' => 'Die Art einer Zeitquelle lässt sich nicht ändern.']);
                }
                if (($body['enabled'] ?? true) === false && $id === 2) {
                    return $invalid(['enabled' => 'Die letzte eingeschaltete Zeitquelle kann nicht ausgeschaltet werden.']);
                }
                $s['sources'][$id] = array_replace($s['sources'][$id], $body);
            }

            return Http::response($s['sources'][$id]);
        }
        if ($path === '/api/server') {
            if ($method === 'PUT') {
                if (isset($body['nts'])) {
                    return $invalid(['nts.enabled' => 'NTS für Clients folgt in einer späteren Version.']);
                }
                foreach ((array) ($body['allow'] ?? []) as $i => $cidr) {
                    if (! str_contains((string) $cidr, '/') && ! filter_var($cidr, FILTER_VALIDATE_IP)) {
                        return $invalid(["allow.{$i}" => "„{$cidr}“ ist kein Netz (CIDR)."]);
                    }
                }
                $s['server'] = array_replace_recursive($s['server'], $body);
                if (array_key_exists('allow', $body)) {
                    $s['server']['allow'] = $body['allow'];
                }

                return Http::response($s['server'] + ['restarted' => isset($body['ratelimit']) || isset($body['local']) || isset($body['enabled'])]);
            }

            return Http::response($s['server']);
        }
        if ($path === '/api/settings') {
            if ($method === 'PUT') {
                if (($body['stats_days'] ?? 90) < 7) {
                    return $invalid(['stats_days' => 'Bitte 7 bis 365 Tage angeben.']);
                }
                $s['settings'] = array_replace($s['settings'], array_intersect_key($body, $s['settings']));
            }

            return Http::response($s['settings']);
        }
        if ($path === '/api/clients') {
            if ($method === 'DELETE') {
                return Http::response('', 204);
            }
            $items = [
                ['address' => '192.0.2.51', 'name' => 'pc-01.muster.internal', 'family' => 'ipv4', 'requests' => 1440, 'dropped' => 0, 'interval_s' => 64,
                    'requests_total' => 98211, 'dropped_total' => 3, 'first_seen_at' => 1764500000000, 'last_seen_at' => 1765191590000, 'last_seen_s' => 10],
                ['address' => '2001:db8:5:1::77', 'name' => '', 'family' => 'ipv6', 'requests' => 36, 'dropped' => 4, 'interval_s' => 1024,
                    'requests_total' => 400, 'dropped_total' => 4, 'first_seen_at' => 1764500000000, 'last_seen_at' => 1765191000000, 'last_seen_s' => 600],
            ];
            $search = (string) ($query['search'] ?? '');
            $items = array_values(array_filter($items, fn ($c) => $search === '' || str_contains($c['address'], $search) || str_contains($c['name'], $search)));

            return Http::response(['items' => $items, 'total' => count($items), 'hours' => (int) ($query['hours'] ?? 24)]);
        }
        if ($method === 'GET' && $path === '/api/stats') {
            $at = 1765105200000;

            return Http::response(['range' => $query['range'] ?? '24h',
                'offset' => [['at' => $at, 'offset_ms' => 0.398, 'rms_offset_ms' => 0.12, 'frequency_ppm' => -12.3, 'stratum' => 2, 'state' => 'synced'],
                    ['at' => $at + 300000, 'offset_ms' => 3.1, 'rms_offset_ms' => 0.5, 'frequency_ppm' => -12.3, 'stratum' => 10, 'state' => 'local']],
                'requests' => [['at' => $at, 'requests' => 1712, 'dropped' => 3, 'clients' => 25], ['at' => $at + 300000, 'requests' => 1650, 'dropped' => 0, 'clients' => 24]]]);
        }
        if ($method === 'GET' && $path === '/api/client-setup') {
            $ready = $configured && $state === 'serving';

            return Http::response(['ready' => $ready, 'message' => $ready ? '' : 'Der Zeitserver beantwortet noch keine Anfragen.',
                'ipv4' => $s['network']['ipv4'], 'ipv6' => $s['network']['ipv6'], 'dns_name' => $s['network']['dns_name'], 'port' => 123, 'nts' => false,
                'allow' => $s['server']['allow'], 'stratum' => 2, 'synchronized' => true]);
        }

        return Http::response(['error' => 'Unbekannter Pfad.'], 404);
    }

    private function dns(Request $r)
    {
        $url = parse_url($r->url());
        parse_str($url['query'] ?? '', $query);
        $body = json_decode($r->body(), true);
        $this->calls[] = ['method' => 'DNS '.$r->method(), 'path' => $url['path'], 'query' => $query, 'body' => $body];
        if ($url['path'] === '/api/records' && $r->method() === 'GET') {
            return Http::response(array_values(array_filter($this->records, fn ($rec) => ! isset($query['name']) || $rec['name'] === $query['name'])));
        }
        if ($url['path'] === '/api/records' && $r->method() === 'POST') {
            $record = $body + ['id' => max([0, ...array_column($this->records, 'id')]) + 1];
            $this->records[] = $record;

            return Http::response($record, 201);
        }
        if (preg_match('#^/api/records/(\d+)$#', $url['path'], $m)) {
            $i = array_search((int) $m[1], array_column($this->records, 'id'), true);
            if ($i === false) {
                return Http::response(['error' => 'Nicht gefunden.'], 404);
            }
            if ($r->method() === 'DELETE') {
                array_splice($this->records, $i, 1);

                return Http::response('', 204);
            }
            $this->records[$i] = ['id' => (int) $m[1]] + $body;

            return Http::response($this->records[$i]);
        }
        if ($url['path'] === '/api/zones') {
            return Http::response([]);
        }
        if ($url['path'] === '/api/settings') {
            return Http::response(['conditional' => []]);
        }

        return Http::response(['error' => 'Nicht gefunden.'], 404);
    }

    /** @return list<string> "TYPE name → value [managed_by]" of the fake PK95 DNS */
    private function dnsRecords(): array
    {
        return array_map(fn ($r) => "{$r['type']} {$r['name']} → {$r['value']} [".($r['managed_by'] ?? '').']', $this->records);
    }

    /** @return list<array<string, mixed>> */
    private function sent(string $method, string $path): array
    {
        return array_values(array_filter($this->calls, fn ($c) => $c['method'] === $method && $c['path'] === $path));
    }

    // --- catalog, module -----------------------------------------------------------------

    public function test_catalog_entry_runs_on_the_host_network_with_net_admin(): void
    {
        $app = (new Catalog(base_path('catalog')))->get('time');

        $this->assertSame('http://host.docker.internal:8123', $app->baseUrl());
        $this->assertSame(['time', 'ghcr.io/philippkuhlmann/pk95-time', 'clock'], [$app->module, $app->image, $app->icon]);
        $this->assertSame(['NET_ADMIN', 'NET_RAW'], $app->capAdd);
        $spec = ContainerSpec::for($app, 'latest', str_repeat('t', 48));
        $this->assertSame('host', $spec['HostConfig']['NetworkMode']);
        $this->assertSame(['/var/lib/pk95time'], array_column($spec['HostConfig']['Mounts'], 'Target'));
        $this->assertContains('PK95TIME_LISTEN=0.0.0.0:8123', $spec['Env']);
        $this->assertContains('PK95TIME_DATA_DIR=/var/lib/pk95time', $spec['Env']);
        $this->assertSame(['1.0.0', '2.0.0'], [(new TimeModule)->minVersion(), (new TimeModule)->maxVersion()]);
        $this->assertSame(TimeModule::class, (require base_path('config/pk95.php'))['modules']['time']);
    }

    public function test_the_default_ip_comes_from_cores_env_or_setting_only(): void
    {
        $app = (new Catalog(base_path('catalog')))->get('time');
        $env = fn () => ContainerSpec::for($app, 'latest', 't')['Env'];

        config(['pk95.defaults.time_default_ip' => '']);
        $this->assertContains('PK95TIME_DEFAULT_IP=', $env());
        config(['pk95.defaults.time_default_ip' => '192.168.1.30']);
        $this->assertContains('PK95TIME_DEFAULT_IP=192.168.1.30', $env());
        CoreSettings::put('time_default_ip', '192.168.1.31');
        $this->assertContains('PK95TIME_DEFAULT_IP=192.168.1.31', $env());
        CoreSettings::put('time_default_ip', 'zeit.example.com');
        $this->assertContains('PK95TIME_DEFAULT_IP=', $env());
    }

    public function test_public_files_carry_only_example_addresses(): void
    {
        $docs = file_get_contents(base_path('docs/lxc-setup.md'));
        $section = substr($docs, strpos($docs, '## Zeitserver (PK95 Time)'));
        $section = substr($section, 0, strpos($section, "\n## ", 5) ?: null);
        $this->assertStringContainsString('PK95TIME_DEFAULT_IP', $section);
        $this->assertStringContainsString('bindaddress', $section);

        foreach (['catalog/time.yaml' => file_get_contents(base_path('catalog/time.yaml')), 'lxc-setup.md (Zeitserver)' => $section] as $source => $text) {
            preg_match_all('/\b\d{1,3}(?:\.\d{1,3}){3}\b/', $text, $ips);
            foreach ($ips[0] as $ip) {
                $this->assertTrue($ip === '0.0.0.0' || str_starts_with($ip, '192.168.1.') || str_starts_with($ip, '192.0.2.'), "{$source}: {$ip} is not an example address");
            }
        }
    }

    public function test_the_menu_icons_exist_and_every_page_opens(): void
    {
        foreach (['clock', 'signal', 'list', 'info', 'cog'] as $icon) {
            $this->assertStringContainsString('<path', Blade::render('<x-icon name="'.$icon.'" />'), "icon {$icon}");
        }
        foreach (array_keys((new TimeModule)->pages()) as $key) {
            $this->get(route('apps.page', [$this->time, $key]))->assertOk();
        }
    }

    // --- overview ------------------------------------------------------------------------

    public function test_overview_shows_sync_server_skew_warnings_and_the_history(): void
    {
        Livewire::test(Overview::class, ['installedApp' => $this->time])
            ->assertSee('Synchron')->assertSee('ptbtime1.ptb.de')->assertSee('Stratum')->assertSee('+0,412 ms')->assertSee('−12,304 ppm')
            ->assertSee('192.0.2.123')->assertSee('2001:db8:5:1::123')->assertSee('Antwortet')
            ->assertSeeHtml('data-clock-note')->assertSeeHtml('data-skew')
            ->assertSee('Zeitquelle „ntp.example.com“ ist nicht erreichbar.')->assertSee('Zu den Zeitquellen')
            ->assertSeeHtml('wire:poll.30s')
            ->call('setRange', '90d')->assertSet('range', '90d')
            ->call('setRange', 'kaputt')->assertSet('range', '24h');
        $this->assertSame(['range' => '24h'], $this->sent('GET', '/api/stats')[0]['query']);
    }

    public function test_a_held_port_shows_its_error_per_address(): void
    {
        $this->ts['serverState'] = 'port_in_use';
        $this->ts['portError'] = 'Port 123 auf 192.0.2.123 ist belegt.';

        Livewire::test(Overview::class, ['installedApp' => $this->time])
            ->assertSee('Port 123 belegt')->assertSee('Port 123 auf 192.0.2.123 ist belegt.');
    }

    public function test_the_wizard_suggests_checks_and_saves_the_address(): void
    {
        $this->ts['network'] = ['ip_mode' => 'managed', 'ipv4' => '', 'ipv6' => '', 'dns_name' => ''];

        $page = Livewire::test(Overview::class, ['installedApp' => $this->time])
            ->assertSet('net.ipv4', '192.0.2.124')->assertSee('2001:db8:5:1::/64')->assertDontSeeHtml('wire:poll.30s');

        // taken: the check's message on the field, nothing saved
        $page->set('net.ipv4', '192.0.2.50')->call('setup')
            ->assertHasErrors(['net.ipv4'])->assertSee('Die Adresse 192.0.2.50 ist im Netz bereits vergeben');
        $this->assertSame([], $this->sent('PUT', '/api/network'));

        // a held port 123 does not stop the save
        $page->set('net.ipv4', '192.0.2.60')->set('net.ipv6', '2001:db8:5:1::123')->set('net.dns_name', 'Zeit.Muster.Internal.')
            ->call('setup')->assertHasNoErrors();
        $this->assertSame([['ip_mode' => 'managed', 'ipv4' => '192.0.2.60', 'ipv6' => '2001:db8:5:1::123', 'dns_name' => 'zeit.muster.internal']],
            array_column($this->sent('PUT', '/api/network'), 'body'));
        $this->assertSame(['192.0.2.50', '192.0.2.60', '2001:db8:5:1::123'], array_map(fn ($c) => $c['query']['ip'], $this->sent('GET', '/api/network/check')));
    }

    public function test_the_wizard_checks_one_address_on_request(): void
    {
        $this->ts['network'] = ['ip_mode' => 'managed', 'ipv4' => '', 'ipv6' => '', 'dns_name' => ''];

        Livewire::test(Overview::class, ['installedApp' => $this->time])
            ->set('net.ipv4', '192.0.2.60')->call('checkIp', 'ipv4')
            ->assertSet('ipChecks.ipv4.port_in_use', true)->assertSee('Port 123 auf 192.0.2.60 ist belegt.')
            ->set('net.ip_mode', 'existing')->assertSet('net.ipv4', '192.0.2.10');

        // PK95 Time 1.0.2+ names a free existing address itself, "" = none to suggest (not the main one)
        $this->ts['defaults']['existing_ipv4'] = '192.0.2.11';
        Livewire::test(Overview::class, ['installedApp' => $this->time])->set('net.ip_mode', 'existing')->assertSet('net.ipv4', '192.0.2.11');
        $this->ts['defaults']['existing_ipv4'] = '';
        Livewire::test(Overview::class, ['installedApp' => $this->time])->set('net.ip_mode', 'existing')->assertSet('net.ipv4', '');
    }

    // --- sources -------------------------------------------------------------------------

    public function test_sources_list_servers_reach_and_the_missing_answer(): void
    {
        Livewire::test(Sources::class, ['installedApp' => $this->time])
            ->assertSee('NTP-Pool Deutschland')->assertSee('PTB (amtliche Zeit Deutschlands)')->assertSee('ntp.example.com')
            ->assertSee('198.51.100.17')->assertSee('Ausgewählt')->assertSee('noch keine Antwort')
            ->assertSee('Google verschmiert Schaltsekunden, die anderen Quellen nicht.');
    }

    public function test_create_a_preset_and_a_server_with_field_errors(): void
    {
        $page = Livewire::test(Sources::class, ['installedApp' => $this->time])
            ->call('create')->assertSet('editing', 'new')->assertSet('form.kind', 'preset')->assertSet('form.preset', 'cloudflare')
            ->set('form.nts', true)->call('save')->assertHasNoErrors()->assertSet('editing', null);
        $this->assertSame(['kind' => 'preset', 'preset' => 'cloudflare', 'nts' => true],
            array_intersect_key($this->sent('POST', '/api/sources')[0]['body'], array_flip(['kind', 'preset', 'nts', 'address'])));

        $page->call('create')->set('form.kind', 'server')->set('form.address', '192.0.2.123')->call('save')
            ->assertHasErrors(['form.address'])->assertSee('Das ist eine eigene Adresse des Servers.');
        $this->assertArrayNotHasKey('max_sources', $this->sent('POST', '/api/sources')[1]['body']);
    }

    public function test_edit_never_sends_kind_or_preset(): void
    {
        Livewire::test(Sources::class, ['installedApp' => $this->time])
            ->call('edit', 1)->assertSet('editing', '1')->assertSet('form.max_sources', '4')
            ->set('form.max_sources', '6')->call('save')->assertHasNoErrors();
        $body = $this->sent('PUT', '/api/sources/1')[0]['body'];
        $this->assertArrayNotHasKey('kind', $body);
        $this->assertArrayNotHasKey('preset', $body);
        $this->assertSame(6, $body['max_sources']);
    }

    public function test_the_switch_shows_the_apps_refusal_and_delete_its_conflict(): void
    {
        Livewire::test(Sources::class, ['installedApp' => $this->time])
            ->call('toggle', 2, true, 'PTB (amtliche Zeit Deutschlands)')
            ->assertHasErrors(['toggle.2.enabled'])->assertSee('Die letzte eingeschaltete Zeitquelle kann nicht ausgeschaltet werden.')
            ->call('toggle', 3, true, 'ntp.example.com')->assertHasNoErrors()
            ->assertDispatched('notice', kind: 'success', text: 'Zeitquelle „ntp.example.com“ ausgeschaltet.');
        $this->assertSame(['enabled' => false], $this->sent('PUT', '/api/sources/3')[0]['body']);

        $this->ts['sources'][1]['enabled'] = false;
        $this->ts['sources'][3]['enabled'] = false;
        Livewire::test(Sources::class, ['installedApp' => $this->time])
            ->call('deleteSource', 2, 'PTB (amtliche Zeit Deutschlands)')
            ->assertDispatched('notice', kind: 'error', text: 'Die letzte Zeitquelle kann nicht gelöscht werden.');
        $this->assertArrayHasKey(2, $this->ts['sources']);
    }

    public function test_a_source_is_tested_before_and_after_adding(): void
    {
        Livewire::test(Sources::class, ['installedApp' => $this->time])
            ->call('test', 2)->assertSet('tested.ok', true)->assertSet('tested.host', 'ptbtime1.ptb.de')->assertSee('203.0.113.40')
            ->call('test', 3)->assertSet('tested.ok', false)->assertSee('Keine Antwort von ntp.example.com (Zeitüberschreitung).')
            ->call('create')->set('form.kind', 'server')->set('form.address', '')->call('testForm')->assertHasErrors(['form.address']);
        $this->assertSame(['address' => 'ptbtime1.ptb.de', 'nts' => false], $this->sent('POST', '/api/sources/test')[0]['body']);
    }

    // --- clients -------------------------------------------------------------------------

    public function test_clients_with_window_search_and_chart(): void
    {
        Livewire::test(Clients::class, ['installedApp' => $this->time])
            ->assertSee('pc-01.muster.internal')->assertSee('2001:db8:5:1::77')
            ->set('hours', 720)->set('search', 'pc-01')
            ->assertSee('pc-01.muster.internal')->assertDontSee('2001:db8:5:1::77')
            ->call('clearCounters')->assertDispatched('notice');
        $last = collect($this->sent('GET', '/api/clients'))->last();
        $this->assertSame(['hours' => '720', 'search' => 'pc-01'], $last['query']);
        $this->assertCount(1, $this->sent('DELETE', '/api/clients'));
    }

    // --- client setup --------------------------------------------------------------------

    public function test_client_setup_fills_in_the_name_and_warns_for_proxmox(): void
    {
        Livewire::test(ClientSetup::class, ['installedApp' => $this->time])
            ->assertSee('zeit.muster.internal')->assertSee('2001:db8:5:1::123')->assertSee('w32tm')
            ->assertSeeHtml('data-setup-os="windows-domain"')->assertSeeHtml('data-setup-os="dhcp"')->assertSeeHtml('data-proxmox-warning')->assertSeeHtml('data-time-chain')->assertSee('Proxmox-Host (stellt die Uhr)')
            ->assertDontSeeHtml('data-create-dns')
            // systemd-timesyncd: drop-in file, switch on, check, help
            ->assertSee("printf '[Time]\\nNTP=zeit.muster.internal\\nFallbackNTP=de.pool.ntp.org\\n' | sudo tee /etc/systemd/timesyncd.conf.d/pk95.conf")
            ->assertSee('sudo timedatectl set-ntp true')->assertSee('timedatectl timesync-status')
            ->assertSeeHtml('data-timesyncd-help')->assertSee('UDP-Port 123 zu zeit.muster.internal')
            ->assertSeeHtml('data-lxc-note')->assertSee('LXC-Container auf Proxmox: nichts einrichten')->assertSee('ConditionCapability=CAP_SYS_TIME');

        $this->ts['network']['dns_name'] = '';
        Livewire::test(ClientSetup::class, ['installedApp' => $this->time])->assertSee('server 192.0.2.123 iburst');
    }

    public function test_core_creates_moves_renames_and_removes_the_records_in_pk95_dns(): void
    {
        $dnsApp = InstalledApp::factory()->create(['app_id' => 'dns', 'version' => '1.5.0', 'tag' => '1.5.0']);

        $this->assertSame('ok', TimeDns::syncAndRecord()['state']);
        $this->assertSame(['A zeit.muster.internal → 192.0.2.123 [core]', 'AAAA zeit.muster.internal → 2001:db8:5:1::123 [core]'], $this->dnsRecords());
        $this->assertSame(['name' => 'zeit.muster.internal', 'ttl' => 300, 'enabled' => true, 'managed_by' => 'core'],
            array_intersect_key($this->sent('DNS POST', '/api/records')[0]['body'], array_flip(['name', 'ttl', 'enabled', 'managed_by'])));
        // nothing to do the second time
        $this->assertSame([], TimeDns::sync()['changed']);
        $this->assertCount(2, $this->sent('DNS POST', '/api/records'));

        Livewire::test(ClientSetup::class, ['installedApp' => $this->time])
            ->assertSeeHtml('data-dns-sync="ok"')->assertSee('automatisch')->assertSee('von Core gepflegt')
            ->assertDontSeeHtml('data-sync-dns')->assertDontSeeHtml('data-adopt-dns');
        Livewire::test(Settings::class, ['installedApp' => $this->time])->assertSeeHtml('data-dns-badge="ok"')->assertSee('in PK95 DNS');
        // PK95 DNS shows whose records they are
        Livewire::test(Records::class, ['installedApp' => $dnsApp])->assertSeeHtml('data-record-time')->assertSee('PK95 Time');

        // a new address moves the records, the toast says so
        $page = Livewire::test(Settings::class, ['installedApp' => $this->time])
            ->call('openWizard')->set('net.ipv4', '192.0.2.125')->call('saveAddress')->assertHasNoErrors()
            ->assertDispatched('notice', kind: 'success', text: 'Adresse gespeichert. chronyd startet neu, nach wenigen Sekunden antwortet der Zeitserver auf 192.0.2.125. In PK95 DNS: A zeit.muster.internal → 192.0.2.125.');
        $this->assertSame(['A zeit.muster.internal → 192.0.2.125 [core]', 'AAAA zeit.muster.internal → 2001:db8:5:1::123 [core]'], $this->dnsRecords());
        $this->assertSame([1], array_map(fn ($c) => (int) basename($c['path']), $this->sent('DNS PUT', '/api/records/1')));

        // a new name: the records move to it
        $page->set('dnsName', 'ntp.muster.internal')->call('saveDnsName');
        $this->assertSame(['A ntp.muster.internal → 192.0.2.125 [core]', 'AAAA ntp.muster.internal → 2001:db8:5:1::123 [core]'], $this->dnsRecords());

        // no address any more: the records go
        $page->call('removeNetwork');
        $this->assertSame([], $this->dnsRecords());
        $this->assertSame(['name' => '', 'ids' => []], CoreSettings::get(TimeDns::SETTING));
    }

    public function test_a_record_core_did_not_create_stays_until_the_user_hands_it_over(): void
    {
        InstalledApp::factory()->create(['app_id' => 'dns', 'version' => '1.5.0', 'tag' => '1.5.0']);
        $this->records = [['id' => 7, 'name' => 'zeit.muster.internal', 'type' => 'A', 'value' => '192.0.2.99', 'ttl' => 600, 'ptr' => true, 'enabled' => true, 'managed_by' => '']];

        $this->assertSame('conflict', TimeDns::sync()['state']);
        $this->assertSame(['A zeit.muster.internal → 192.0.2.99 []', 'AAAA zeit.muster.internal → 2001:db8:5:1::123 [core]'], $this->dnsRecords());

        Livewire::test(ClientSetup::class, ['installedApp' => $this->time])
            ->assertSeeHtml('data-dns-record="A" data-dns-state="other"')->assertSee('anderer Eintrag: 192.0.2.99')
            ->call('adoptDns')->assertDispatched('notice', kind: 'success', text: 'In PK95 DNS geändert: A zeit.muster.internal → 192.0.2.123.');
        // TTL and PTR stay, the address and the owner change
        $this->assertSame(['id' => 7, 'name' => 'zeit.muster.internal', 'type' => 'A', 'value' => '192.0.2.123', 'ttl' => 600, 'ptr' => true, 'enabled' => true, 'managed_by' => 'core'],
            $this->records[0]);
        $this->assertSame('ok', TimeDns::sync(false)['state']);
    }

    public function test_without_automation_or_with_a_cname_core_leaves_pk95_dns_alone(): void
    {
        InstalledApp::factory()->create(['app_id' => 'dns', 'version' => '1.5.0', 'tag' => '1.5.0']);
        CoreSettings::put('automation_dns', false);
        $this->assertSame('off', TimeDns::sync()['state']);
        Livewire::test(ClientSetup::class, ['installedApp' => $this->time])->assertSeeHtml('data-dns-sync="off"')->assertSee('ausgeschaltet');

        CoreSettings::put('automation_dns', true);
        $this->records = [['id' => 3, 'name' => 'zeit.muster.internal', 'type' => 'CNAME', 'value' => 'ntp.muster.internal', 'managed_by' => '']];
        $result = TimeDns::sync();
        $this->assertSame(['conflict', false], [$result['state'], $result['records']['A']['adoptable']]);
        $this->assertSame([], $this->sent('DNS POST', '/api/records'));
        Livewire::test(ClientSetup::class, ['installedApp' => $this->time])->assertDontSeeHtml('data-adopt-dns')->assertSee('anderer Eintrag: CNAME → ntp.muster.internal');
    }

    public function test_removing_pk95_time_removes_only_cores_records(): void
    {
        InstalledApp::factory()->create(['app_id' => 'dns', 'version' => '1.5.0', 'tag' => '1.5.0']);
        TimeDns::sync();
        // someone took the AAAA record over in PK95 DNS
        $this->records[1]['managed_by'] = '';
        $this->time->delete();

        $this->assertSame('no_time', TimeDns::syncAndRecord()['state']);
        $this->assertSame(['AAAA zeit.muster.internal → 2001:db8:5:1::123 []'], $this->dnsRecords());
    }

    // --- settings ------------------------------------------------------------------------

    public function test_settings_save_their_section_and_map_the_field_errors(): void
    {
        $page = Livewire::test(Settings::class, ['installedApp' => $this->time])
            ->assertSet('loaded', true)->assertSet('server.allow', "192.0.2.0/24\n2001:db8:5::/48")->assertSet('dnsName', 'zeit.muster.internal')
            ->set('server.allow', "192.0.2.0/24\nkaputt")->call('saveServer', 'access')
            ->assertHasErrors(['server.allow'])->assertSee('„kaputt“ ist kein Netz (CIDR).');
        $this->assertSame(['enabled', 'allow', 'deny'], array_keys($this->sent('PUT', '/api/server')[0]['body']));

        // another section keeps the error of the first one and saves only its own keys
        $page->set('server.ratelimit.burst', '16')->call('saveServer', 'ratelimit')
            ->assertHasErrors(['server.allow'])->assertDispatched('notice', kind: 'success', text: 'Ratenlimit gespeichert. chronyd wurde neu gestartet.');
        $this->assertSame(['ratelimit'], array_keys($this->sent('PUT', '/api/server')[1]['body']));
        $this->assertSame(16, $this->ts['server']['ratelimit']['burst']);
        // "nts" is reserved: Core never sends it
        foreach ($this->sent('PUT', '/api/server') as $call) {
            $this->assertArrayNotHasKey('nts', $call['body']);
        }

        $page->set('s.stats_days', '3')->call('saveSettings')->assertHasErrors(['s.stats_days'])
            ->set('s.stats_days', '30')->set('s.resolve_client_names', true)->call('saveSettings')->assertHasNoErrors(['s.stats_days']);
        $this->assertSame([30, true], [$this->ts['settings']['stats_days'], $this->ts['settings']['resolve_client_names']]);
    }

    public function test_settings_change_the_dns_name_the_address_and_remove_it(): void
    {
        $page = Livewire::test(Settings::class, ['installedApp' => $this->time])
            ->set('dnsName', 'ntp.muster.internal')->call('saveDnsName')->assertHasNoErrors();
        $this->assertSame(['ip_mode' => 'managed', 'ipv4' => '192.0.2.123', 'ipv6' => '2001:db8:5:1::123', 'dns_name' => 'ntp.muster.internal'],
            $this->sent('PUT', '/api/network')[0]['body']);
        // the unchanged addresses are not checked again
        $this->assertSame([], $this->sent('GET', '/api/network/check'));

        $page->call('openWizard')->assertSet('wizardOpen', true)->assertSet('net.ipv4', '192.0.2.123')
            ->set('net.ipv4', '192.0.2.125')->call('saveAddress')->assertHasNoErrors()->assertSet('wizardOpen', false);
        $this->assertSame('192.0.2.125', $this->ts['network']['ipv4']);
        $this->assertSame(['192.0.2.125'], array_map(fn ($c) => $c['query']['ip'], $this->sent('GET', '/api/network/check')));

        $page->call('removeNetwork')->assertDispatched('notice', kind: 'success');
        $this->assertSame('', $this->ts['network']['ipv4']);
    }

    // --- dashboard -----------------------------------------------------------------------

    public function test_dashboard_tile_and_problems(): void
    {
        $f = app(AppFigures::class)->for($this->time);
        $this->assertSame([true, 'synced', '192.0.2.123', 3, 2, 27], [$f['ok'], $f['sync'], $f['ipv4'], $f['sources'], $f['reachable'], $f['clients']]);

        Livewire::withoutLazyLoading()->test(AppPanel::class, ['appId' => 'time'])
            ->assertSee('Synchron')->assertSee('+0,412 ms')->assertSee('Quellen erreichbar')->assertSee('192.0.2.123')
            ->assertSee(route('apps.page', [$this->time, 'overview']), false);

        $problems = app(Problems::class)->collect();
        $page = fn (string $key) => route('apps.page', [$this->time, $key]);
        $this->assertContains(['tone' => 'warn', 'text' => 'PK95 Time: Zeitquelle „ntp.example.com“ ist nicht erreichbar.', 'href' => $page('sources'), 'app' => 'time'], $problems);
        $this->assertContains('time', Dashboard::PANELS);
    }

    public function test_dashboard_without_an_address_points_to_the_setup(): void
    {
        $this->ts['network'] = ['ip_mode' => 'managed', 'ipv4' => '', 'ipv6' => '', 'dns_name' => ''];

        Livewire::withoutLazyLoading()->test(AppPanel::class, ['appId' => 'time'])
            ->assertSeeHtml('data-time-unconfigured')->assertSee('Zur Einrichtung');
        $problems = array_values(array_filter(app(Problems::class)->collect(), fn ($p) => $p['app'] === 'time'));
        $this->assertSame([['tone' => 'warn', 'text' => 'PK95 Time: Zeitserver noch nicht eingerichtet', 'href' => route('apps.page', [$this->time, 'overview']), 'app' => 'time']], $problems);
    }
}
