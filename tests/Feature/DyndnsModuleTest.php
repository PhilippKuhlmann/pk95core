<?php

namespace Tests\Feature;

use App\Livewire\Dashboard;
use App\Livewire\Dashboard\AppPanel;
use App\Livewire\Dashboard\ProblemList;
use App\Models\AppEvent;
use App\Models\InstalledApp;
use App\Modules\Dyndns\Accounts;
use App\Modules\Dyndns\DyndnsModule;
use App\Modules\Dyndns\Entries;
use App\Modules\Dyndns\History;
use App\Modules\Dyndns\Overview;
use App\Modules\Dyndns\Settings;
use App\Services\Catalog\Catalog;
use App\Services\Dashboard\AppFigures;
use App\Services\Dashboard\Problems;
use App\Services\Docker\ContainerSpec;
use Illuminate\Cache\Events\KeyWritten;
use Illuminate\Http\Client\Request;
use Illuminate\Log\Events\MessageLogged;
use Illuminate\Support\Facades\Blade;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Livewire\Livewire;

/**
 * The PK95 DynDNS module against an in-memory fake of the app API (host network:
 * http://host.docker.internal:8470, pk95dyndns docs/api.md). Secrets are write-only: the fake
 * keeps them apart and answers {"set": bool} like the app.
 */
class DyndnsModuleTest extends FeatureTestCase
{
    /** a secret typed into Core: it must reach the app and nothing else */
    private const SENTINEL = 'sentinel-Zq7xW2pLk9-secret';

    private InstalledApp $dyndns;

    /** @var list<array{method: string, path: string, query: array<string, mixed>, body: mixed}> */
    private array $calls = [];

    /** @var array<string, mixed> state of the fake PK95 DynDNS */
    private array $ds = [];

    protected function setUp(): void
    {
        parent::setUp();
        config(['pk95.catalog_dir' => base_path('catalog'), 'pk95.modules' => ['dyndns' => DyndnsModule::class]]);
        $this->signIn();
        $menu = [['key' => 'overview', 'label' => 'Übersicht', 'icon' => 'globe'], ['key' => 'entries', 'label' => 'Einträge', 'icon' => 'list'],
            ['key' => 'accounts', 'label' => 'Konten', 'icon' => 'key'], ['key' => 'history', 'label' => 'Verlauf', 'icon' => 'clock'],
            ['key' => 'settings', 'label' => 'Einstellungen', 'icon' => 'cog']];
        $this->dyndns = InstalledApp::factory()->create(['app_id' => 'dyndns', 'version' => '1.0.0', 'tag' => '1.0.0',
            'manifest' => ['id' => 'dyndns', 'name' => 'PK95 DynDNS', 'version' => '1.0.0', 'protocol' => 1, 'icon' => 'globe', 'menu' => $menu,
                'capabilities' => ['events', 'backup'], 'events' => []]]);

        $this->ds = [
            'accounts' => [
                1 => ['id' => 1, 'name' => 'Cloudflare privat', 'provider' => 'cloudflare', 'config' => [], 'state' => 'ok', 'state_message' => '', 'state_at' => 0,
                    'created_at' => 1764800000000, 'updated_at' => 1764800000000],
                2 => ['id' => 2, 'name' => 'spDYN', 'provider' => 'spdyn', 'config' => ['username' => 'nas.example.com'], 'state' => 'auth_failed',
                    'state_message' => 'Der Anbieter hat die Anmeldung abgelehnt (badauth).', 'state_at' => 1764840000000, 'created_at' => 1764800000000, 'updated_at' => 1764800000000],
            ],
            // kept apart like the app: never in an answer
            'secrets' => [1 => ['token' => 'stored-cloudflare-token'], 2 => ['password' => 'stored-spdyn-password']],
            'entries' => [
                3 => $this->entry(3, 'home.example.com', 1, 'cloudflare', ['state' => 'ok', 'ip_version' => 'both', 'ipv6_mode' => 'prefix', 'ipv6_iid' => '::211:32ff:fe12:3456',
                    'options' => ['zone' => '', 'ttl' => 0, 'proxied' => 'keep', 'create_missing' => false]]),
                4 => $this->entry(4, 'nas.example.com', 2, 'spdyn', ['state' => 'blocked', 'block_reason' => 'badauth', 'last_error' => 'badauth']),
            ],
            'history' => array_map(fn ($i) => ['id' => $i, 'at' => 1764800000000 + $i * 60000, 'kind' => $i % 10 === 0 ? 'ip_change' : 'update',
                'entry_id' => $i % 10 === 0 ? 0 : 3, 'hostname' => $i % 10 === 0 ? '' : 'home.example.com', 'provider' => $i % 10 === 0 ? '' : 'cloudflare',
                'family' => 'ipv4', 'old_ip' => '203.0.113.9', 'new_ip' => '203.0.113.10', 'trigger' => $i % 10 === 0 ? '' : 'change',
                'result' => $i === 59 ? 'error' : 'ok', 'code' => $i === 59 ? 'http_500' : 'good', 'message' => $i === 59 ? 'Der Anbieter antwortet mit einem Fehler.' : 'Aktualisiert.',
                'duration_ms' => 340], range(1, 60)),
            'warnings' => [
                ['level' => 'critical', 'code' => 'blocked', 'message' => 'Eintrag „nas.example.com“: Der Anbieter kennt den Namen nicht (nohost).'],
                ['level' => 'critical', 'code' => 'auth_failed', 'message' => 'Konto „spDYN“: Anmeldung abgelehnt.'],
                ['level' => 'warning', 'code' => 'cgnat', 'message' => 'Der Anschluss hat keine öffentliche IPv4-Adresse (CGNAT/DS-Lite).'],
                ['level' => 'warning', 'code' => 'sources_disagree', 'message' => 'Die Quellen für IPv4 liefern verschiedene Adressen.'],
            ],
            'settings' => [
                'check_interval_minutes' => 5, 'force_update_days' => 7, 'max_updates_per_day' => 48, 'dns_verify' => false, 'history_days' => 90,
                'ipv4_sources' => ['http'], 'ipv6_sources' => ['interface', 'http'],
                'ipv4_services' => ['https://api.ipify.org', 'https://ipv4.icanhazip.com'], 'ipv6_services' => ['https://api6.ipify.org'],
                'ipv6_interface' => '', 'fritzbox' => ['url' => 'http://fritz.box:49000', 'mode' => 'igd', 'username' => ''],
            ],
            'fritzPassword' => null,
            'updatedRecently' => [],
            'nextId' => 10,
        ];

        Http::fake(['host.docker.internal:8470/*' => fn (Request $r) => $this->api($r)]);
    }

    /** @return array<string, mixed> */
    private function entry(int $id, string $host, int $account, string $provider, array $extra = []): array
    {
        return array_replace([
            'id' => $id, 'hostname' => $host, 'account_id' => $account, 'provider' => $provider, 'ip_version' => 'ipv4', 'ipv6_mode' => '', 'ipv6_iid' => '',
            'options' => [], 'enabled' => true, 'state' => 'pending', 'block_reason' => '',
            'target' => ['ipv4' => '203.0.113.10', 'ipv6' => ($extra['ip_version'] ?? 'ipv4') === 'ipv4' ? '' : '2001:db8:1234:5600:211:32ff:fe12:3456'],
            'last_ipv4' => '203.0.113.10', 'last_ipv6' => '', 'last_update_at' => 1764800000000, 'last_attempt_at' => 1764800000000,
            'next_attempt_at' => 0, 'fail_count' => 0, 'last_error' => '', 'created_at' => 1764700000000, 'updated_at' => 1764700000000,
        ], $extra);
    }

    /** @return list<array<string, mixed>> */
    private static function providers(): array
    {
        return [
            ['id' => 'cloudflare', 'name' => 'Cloudflare', 'families' => ['ipv4', 'ipv6'], 'ip_versions' => ['ipv4', 'ipv6', 'both'], 'combined' => false,
                'can_create' => true, 'can_test' => true, 'max_entries' => 0, 'hostname_suffix' => '',
                'help' => 'API-Token mit der Berechtigung „Zone → DNS → Bearbeiten“ für die betroffene Zone.', 'docs_url' => 'https://developers.cloudflare.com/api/',
                'account_fields' => [['key' => 'token', 'label' => 'API-Token', 'type' => 'string', 'secret' => true, 'required' => true]],
                'entry_fields' => [
                    ['key' => 'zone', 'label' => 'Zone', 'type' => 'string', 'required' => false, 'help' => 'Leer lassen, um die Zone aus dem Hostnamen zu ermitteln.'],
                    ['key' => 'ttl', 'label' => 'TTL', 'type' => 'int', 'default' => 0, 'min' => 0, 'max' => 86400, 'help' => '0 = unverändert lassen, 1 = automatisch'],
                    ['key' => 'proxied', 'label' => 'Über Cloudflare leiten', 'type' => 'select', 'default' => 'keep',
                        'options' => [['value' => 'keep', 'label' => 'Unverändert'], ['value' => 'on', 'label' => 'Ja'], ['value' => 'off', 'label' => 'Nein']]],
                    ['key' => 'create_missing', 'label' => 'Eintrag anlegen, falls er fehlt', 'type' => 'bool', 'default' => false],
                ]],
            ['id' => 'spdyn', 'name' => 'spDYN / SPDNS (Securepoint)', 'families' => ['ipv4', 'ipv6'], 'ip_versions' => ['ipv4', 'ipv6', 'both'], 'combined' => false,
                'can_create' => false, 'can_test' => false, 'max_entries' => 0, 'hostname_suffix' => '',
                'help' => 'Benutzername oder Hostname und Kennwort oder Update-Token.', 'docs_url' => '',
                'account_fields' => [['key' => 'username', 'label' => 'Benutzername', 'type' => 'string', 'required' => true],
                    ['key' => 'password', 'label' => 'Kennwort oder Update-Token', 'type' => 'string', 'secret' => true, 'required' => true]],
                'entry_fields' => []],
            ['id' => 'duckdns', 'name' => 'DuckDNS', 'families' => ['ipv4', 'ipv6'], 'ip_versions' => ['ipv4', 'both'], 'combined' => true,
                'can_create' => false, 'can_test' => true, 'max_entries' => 0, 'hostname_suffix' => '.duckdns.org', 'help' => '', 'docs_url' => '',
                'account_fields' => [['key' => 'token', 'label' => 'Token', 'type' => 'string', 'secret' => true, 'required' => true]],
                'entry_fields' => []],
            ['id' => 'ionos', 'name' => 'IONOS', 'families' => ['ipv4', 'ipv6'], 'ip_versions' => ['ipv4', 'ipv6', 'both'], 'combined' => true,
                'can_create' => false, 'can_test' => true, 'max_entries' => 1, 'hostname_suffix' => '', 'help' => '', 'docs_url' => '',
                'account_fields' => [['key' => 'api_key', 'label' => 'API-Schlüssel', 'type' => 'string', 'secret' => true, 'required' => true]],
                'entry_fields' => []],
            ['id' => 'url', 'name' => 'Generisch (URL)', 'families' => ['ipv4', 'ipv6'], 'ip_versions' => ['ipv4', 'ipv6', 'both'], 'combined' => true,
                'can_create' => false, 'can_test' => false, 'max_entries' => 0, 'hostname_suffix' => '', 'help' => '', 'docs_url' => '',
                'account_fields' => [['key' => 'url', 'label' => 'Adresse', 'type' => 'url', 'secret' => true, 'required' => true],
                    ['key' => 'method', 'label' => 'Methode', 'type' => 'select', 'default' => 'GET', 'options' => [['value' => 'GET', 'label' => 'GET'], ['value' => 'POST', 'label' => 'POST']]],
                    ['key' => 'body', 'label' => 'Inhalt (POST)', 'type' => 'text', 'secret' => true],
                    ['key' => 'success_pattern', 'label' => 'Erfolg, wenn die Antwort passt (regulärer Ausdruck)', 'type' => 'regex', 'required' => false, 'placeholder' => '^(good|nochg)']],
                'entry_fields' => []],
        ];
    }

    // --- fake PK95 DynDNS ----------------------------------------------------------------

    private function api(Request $r)
    {
        $url = parse_url($r->url());
        $path = rawurldecode($url['path']);
        parse_str($url['query'] ?? '', $query);
        $method = $r->method();
        $body = json_decode($r->body(), true) ?? [];
        $this->calls[] = ['method' => $method, 'path' => $path, 'query' => $query, 'body' => $body];
        $s = &$this->ds;
        $invalid = fn (array $fields) => Http::response(['error' => 'Bitte Eingaben prüfen.', 'fields' => $fields], 422);
        $error = fn (int $status, string $msg) => Http::response(['error' => $msg], $status);
        $providers = collect(self::providers())->keyBy('id');
        $publicAccount = function (array $a) use ($s, $providers) {
            $secrets = [];
            foreach ($providers[$a['provider']]['account_fields'] as $f) {
                if ($f['secret'] ?? false) {
                    $secrets[$f['key']] = ['set' => isset($s['secrets'][$a['id']][$f['key']])];
                }
            }

            return $a + ['secrets' => $secrets, 'entries' => collect($s['entries'])->where('account_id', $a['id'])->count()];
        };

        if ($path === '/api/providers') {
            return Http::response(self::providers());
        }
        if ($path === '/api/status') {
            $states = collect($s['entries'])->countBy('state');

            return Http::response(['version' => '1.0.0', 'core_mode' => true, 'started_at' => 1764840000000,
                'scheduler' => ['state' => 'running', 'last_check_at' => 1764843600000, 'next_check_at' => 1764843900000],
                'ip' => [
                    'ipv4' => ['address' => '203.0.113.10', 'source' => 'http:api.ipify.org', 'since' => 1764800000000, 'checked_at' => 1764843600000, 'state' => 'ok', 'error' => ''],
                    'ipv6' => ['address' => '2001:db8:1234:5600:be24:11ff:fe00:1', 'source' => 'interface:eth0', 'prefix' => '2001:db8:1234:5600::/64',
                        'since' => 1764800000000, 'checked_at' => 1764843600000, 'state' => 'ok', 'error' => ''],
                ],
                'entries' => ['total' => count($s['entries'])] + array_map(fn ($st) => $states[$st] ?? 0, array_combine($k = ['ok', 'pending', 'retrying', 'blocked', 'disabled'], $k)),
                'warnings' => $s['warnings']]);
        }
        if ($path === '/api/dashboard') {
            return Http::response(['ipv4' => '203.0.113.10', 'ipv6' => '2001:db8:1234:5600:be24:11ff:fe00:1', 'ipv6_prefix' => '2001:db8:1234:5600::/64',
                'last_ip_change_at' => 1764800000000, 'entries' => ['total' => 2, 'ok' => 1, 'problems' => 1], 'accounts' => ['total' => 2, 'auth_failed' => 1],
                'updates_24h' => ['ok' => 2, 'failed' => 1], 'last_check_at' => 1764843600000, 'next_check_at' => 1764843900000, 'warnings' => $s['warnings']]);
        }
        if ($path === '/api/ip/detect' && $method === 'POST') {
            return Http::response([
                'ipv4' => ['address' => '203.0.113.10', 'state' => 'ok', 'source' => 'http:api.ipify.org', 'sources' => [
                    ['id' => 'http:api.ipify.org', 'address' => '203.0.113.10', 'code' => 'ok', 'ms' => 112],
                    ['id' => 'http:ipv4.icanhazip.com', 'address' => '', 'code' => 'timeout', 'ms' => 5000]]],
                'ipv6' => ['address' => '2001:db8:1234:5600:be24:11ff:fe00:1', 'prefix' => '2001:db8:1234:5600::/64', 'state' => 'ok', 'source' => 'interface:eth0', 'sources' => [
                    ['id' => 'interface:eth0', 'address' => '2001:db8:1234:5600:be24:11ff:fe00:1', 'code' => 'ok', 'ms' => 0]]],
            ]);
        }
        if ($path === '/api/interfaces') {
            $iid = (string) ($query['iid'] ?? '');
            if ($iid !== '' && ! preg_match('/^::[0-9a-f:]+$/i', $iid)) {
                return $invalid(['iid' => 'Ungültige Interface-ID.']);
            }

            return Http::response(['default_ipv6_interface' => 'eth0', 'interfaces' => [['name' => 'eth0', 'ipv6' => [
                ['address' => '2001:db8:1234:5600:be24:11ff:fe00:1', 'prefix_len' => 64, 'flags' => ['stable'], 'usable' => true],
                ['address' => '2001:db8:1234:5600:9d3a:1c2b:4e5f:6a7b', 'prefix_len' => 64, 'flags' => ['temporary'], 'usable' => false]]]],
                'preview' => $iid === '::211:32ff:fe12:3456' ? '2001:db8:1234:5600:211:32ff:fe12:3456' : '']);
        }

        // --- accounts
        if ($path === '/api/accounts') {
            if ($method === 'POST') {
                $p = $providers[$body['provider'] ?? ''] ?? null;
                if ($p === null) {
                    return $invalid(['provider' => 'Unbekannter Anbieter.']);
                }
                if ($errors = $this->accountErrors($body, $p, null)) {
                    return $invalid($errors);
                }
                $id = $s['nextId']++;
                $s['accounts'][$id] = ['id' => $id, 'name' => $body['name'], 'provider' => $p['id'], 'config' => (array) ($body['config'] ?? []), 'state' => 'ok',
                    'state_message' => '', 'state_at' => 0, 'created_at' => 1764850000000, 'updated_at' => 1764850000000];
                $s['secrets'][$id] = array_filter((array) ($body['secrets'] ?? []), fn ($v) => $v !== null);

                return Http::response($publicAccount($s['accounts'][$id]), 201);
            }

            return Http::response(array_values(array_map($publicAccount, $s['accounts'])));
        }
        if (preg_match('#^/api/accounts/(\d+)(/test)?$#', $path, $m)) {
            $id = (int) $m[1];
            $a = $s['accounts'][$id] ?? null;
            if ($a === null) {
                return $error(404, 'Das Konto gibt es nicht.');
            }
            if (($m[2] ?? '') === '/test') {
                return Http::response($a['provider'] === 'cloudflare'
                    ? ['ok' => true, 'message' => 'Token gültig, 3 Zonen sichtbar.']
                    : ['ok' => null, 'message' => 'Dieser Anbieter kann Zugangsdaten nur mit einer Aktualisierung prüfen.']);
            }
            if ($method === 'PUT') {
                if (array_key_exists('provider', $body) && $body['provider'] !== $a['provider']) {
                    return $invalid(['provider' => 'Der Anbieter lässt sich nicht ändern.']);
                }
                // a missing config keeps the stored one
                if ($errors = $this->accountErrors(['config' => $a['config']] + $body, $providers[$a['provider']], $id)) {
                    return $invalid($errors);
                }
                $s['accounts'][$id] = array_replace($a, ['name' => $body['name'] ?? $a['name'], 'config' => (array) ($body['config'] ?? $a['config'])]);
                // new credentials (any config, any secret) lift auth_failed
                if (array_key_exists('config', $body) || ! empty($body['secrets'])) {
                    $s['accounts'][$id] = array_replace($s['accounts'][$id], ['state' => 'ok', 'state_message' => '', 'state_at' => 0]);
                }
                foreach ((array) ($body['secrets'] ?? []) as $k => $v) {
                    if ($v === null) {
                        unset($s['secrets'][$id][$k]);
                    } else {
                        $s['secrets'][$id][$k] = $v;
                    }
                }

                return Http::response($publicAccount($s['accounts'][$id]));
            }
            if ($method === 'DELETE') {
                $used = collect($s['entries'])->where('account_id', $id)->count();
                if ($used > 0) {
                    return $error(409, "Das Konto wird von {$used} Einträgen verwendet.");
                }
                unset($s['accounts'][$id], $s['secrets'][$id]);

                return Http::response(null, 204);
            }

            return Http::response($publicAccount($a));
        }

        // --- entries
        if ($path === '/api/entries') {
            if ($method === 'POST') {
                if ($errors = $this->entryErrors($body)) {
                    return $invalid($errors);
                }
                $id = $s['nextId']++;
                $s['entries'][$id] = $this->entry($id, $body['hostname'], (int) $body['account_id'], $s['accounts'][(int) $body['account_id']]['provider'],
                    array_intersect_key($body, array_flip(['ip_version', 'ipv6_mode', 'ipv6_iid', 'options', 'enabled'])) + ['state' => 'pending']);

                return Http::response($s['entries'][$id], 201);
            }
            $list = collect($s['entries'])
                ->when(($query['state'] ?? '') !== '', fn ($c) => $c->where('state', $query['state']))
                ->when(($query['account_id'] ?? '') !== '', fn ($c) => $c->where('account_id', (int) $query['account_id']));

            return Http::response($list->values()->all());
        }
        if (preg_match('#^/api/entries/(\d+)(/update|/reset)?$#', $path, $m)) {
            $id = (int) $m[1];
            $e = $s['entries'][$id] ?? null;
            if ($e === null) {
                return $error(404, 'Den Eintrag gibt es nicht.');
            }
            $action = $m[2] ?? '';
            if ($action === '/update') {
                if ($e['state'] === 'blocked') {
                    return $error(409, 'Der Eintrag ist angehalten. Bitte erst die Sperre zurücksetzen.');
                }
                if (in_array($id, $s['updatedRecently'], true)) {
                    return $error(409, 'Der Eintrag wurde gerade erst aktualisiert. Bitte eine Minute warten.');
                }
                $s['updatedRecently'][] = $id;

                return Http::response(['queued' => true], 202);
            }
            if ($action === '/reset') {
                $s['entries'][$id] = array_replace($e, ['state' => 'pending', 'block_reason' => '', 'fail_count' => 0]);

                return Http::response($s['entries'][$id]);
            }
            if ($method === 'PUT') {
                if ($errors = $this->entryErrors($body, $id)) {
                    return $invalid($errors);
                }
                $s['entries'][$id] = array_replace($e, array_intersect_key($body, array_flip(['hostname', 'account_id', 'ip_version', 'ipv6_mode', 'ipv6_iid', 'options', 'enabled'])));
                // the provider comes from the account
                $s['entries'][$id]['provider'] = $s['accounts'][$s['entries'][$id]['account_id']]['provider'];

                return Http::response($s['entries'][$id]);
            }
            if ($method === 'DELETE') {
                unset($s['entries'][$id]);

                return Http::response(null, 204);
            }

            return Http::response($e);
        }

        // --- history
        if ($path === '/api/history') {
            if ($method === 'DELETE') {
                $s['history'] = [];

                return Http::response(null, 204);
            }
            $limit = (int) ($query['limit'] ?? 50);
            $before = (int) ($query['before'] ?? 0);
            $items = collect($s['history'])->sortByDesc('id')
                ->when($before > 0, fn ($c) => $c->where('id', '<', $before))
                ->when(($query['kind'] ?? '') !== '', fn ($c) => $c->where('kind', $query['kind']))
                ->when(($query['result'] ?? '') !== '', fn ($c) => $c->where('result', $query['result']))
                ->when(($query['entry_id'] ?? '') !== '', fn ($c) => $c->where('entry_id', (int) $query['entry_id']))
                ->values();
            $page = $items->take($limit)->all();

            return Http::response(['items' => $page, 'next_before' => $items->count() > $limit ? end($page)['id'] : 0]);
        }

        // --- settings
        if ($path === '/api/settings') {
            if ($method === 'PUT') {
                $fields = [];
                foreach ((array) ($body['ipv4_services'] ?? []) as $i => $u) {
                    if (! str_starts_with((string) $u, 'https://')) {
                        $fields["ipv4_services.{$i}"] = 'Nur https-Adressen.';
                    }
                }
                if (array_key_exists('ipv4_sources', $body) && $body['ipv4_sources'] === []) {
                    $fields['ipv4_sources'] = 'Mindestens eine Quelle.';
                }
                if (isset($body['check_interval_minutes']) && (! is_int($body['check_interval_minutes']) || $body['check_interval_minutes'] < 1 || $body['check_interval_minutes'] > 60)) {
                    $fields['check_interval_minutes'] = 'Bitte 1 bis 60 Minuten.';
                }
                if ($fields) {
                    return $invalid($fields);
                }
                if (array_key_exists('fritzbox', $body)) {
                    $fb = (array) $body['fritzbox'];
                    if (array_key_exists('password', $fb)) {
                        $s['fritzPassword'] = $fb['password'];
                    }
                    unset($fb['password']);
                    $s['settings']['fritzbox'] = array_replace($s['settings']['fritzbox'], $fb);
                    unset($body['fritzbox']);
                }
                $s['settings'] = array_replace($s['settings'], $body);
            }
            $out = $s['settings'];
            $out['fritzbox']['password'] = ['set' => $s['fritzPassword'] !== null];

            return Http::response($out);
        }
        if ($path === '/api/settings/fritzbox/test') {
            return Http::response($s['settings']['fritzbox']['mode'] === 'igd'
                ? ['ok' => true, 'ipv4' => '203.0.113.10', 'ipv6_prefix' => '2001:db8:1234:5600::/56', 'message' => '']
                : ['ok' => false, 'message' => 'Die FRITZ!Box lehnt die Anmeldung ab.']);
        }

        return $error(404, 'Unbekannte Route '.$path);
    }

    /** @return array<string, string> */
    private function accountErrors(array $body, array $provider, ?int $id): array
    {
        $errors = [];
        $name = trim((string) ($body['name'] ?? ''));
        if ($name === '' || mb_strlen($name) > 60) {
            $errors['name'] = 'Bitte einen Namen mit 1 bis 60 Zeichen.';
        } elseif (collect($this->ds['accounts'])->contains(fn ($a) => $a['id'] !== $id && mb_strtolower($a['name']) === mb_strtolower($name))) {
            $errors['name'] = 'Diesen Namen gibt es schon.';
        }
        $config = (array) ($body['config'] ?? []);
        $secrets = (array) ($body['secrets'] ?? []);
        $known = collect($provider['account_fields'])->keyBy('key');
        foreach ($config as $k => $v) {
            if (! isset($known[$k]) || ($known[$k]['secret'] ?? false)) {
                $errors["config.{$k}"] = 'Unbekanntes Feld.';
            } elseif (! is_string($v) && $v !== null) {
                $errors["config.{$k}"] = 'Text erwartet.';
            }
        }
        foreach ($secrets as $k => $v) {
            if (! ($known[$k]['secret'] ?? false)) {
                $errors["secrets.{$k}"] = 'Unbekanntes Feld.';
            } elseif ($v === null && ($known[$k]['required'] ?? false)) {
                $errors["secrets.{$k}"] = 'Pflichtfeld.';
            }
        }
        foreach ($known as $k => $f) {
            if (! ($f['required'] ?? false)) {
                continue;
            }
            if ($f['secret'] ?? false) {
                if ($id === null && ! is_string($secrets[$k] ?? null)) {
                    $errors["secrets.{$k}"] = 'Bitte ausfüllen.';
                }
            } elseif (trim((string) ($config[$k] ?? '')) === '') {
                $errors["config.{$k}"] = 'Bitte ausfüllen.';
            }
        }

        return $errors;
    }

    /** @return array<string, string> */
    private function entryErrors(array $body, int $entryId = 0): array
    {
        $errors = [];
        if (! preg_match('/^([a-z0-9-]+\.)+[a-z0-9-]+$/', (string) ($body['hostname'] ?? ''))) {
            $errors['hostname'] = 'Bitte einen vollständigen Hostnamen.';
        }
        $account = $this->ds['accounts'][(int) ($body['account_id'] ?? 0)] ?? null;
        $provider = $account ? collect(self::providers())->firstWhere('id', $account['provider']) : null;
        if ($account === null) {
            $errors['account_id'] = 'Das Konto gibt es nicht.';
        } elseif ($provider['max_entries'] > 0 && collect($this->ds['entries'])->where('account_id', $account['id'])->where('id', '!=', $entryId)->count() >= $provider['max_entries']) {
            $errors['account_id'] = "Mit einem {$provider['name']}-Konto ist nur ein Eintrag möglich. Bitte ein eigenes Konto anlegen.";
        }
        if ($provider && $provider['hostname_suffix'] !== '' && ! str_ends_with((string) ($body['hostname'] ?? ''), $provider['hostname_suffix'])) {
            $errors['hostname'] = 'Der Hostname muss auf '.$provider['hostname_suffix'].' enden.';
        }
        if ($provider && ! in_array($body['ip_version'] ?? 'ipv4', $provider['ip_versions'], true)) {
            $errors['ip_version'] = 'Dieser Anbieter unterstützt diese Auswahl nicht.';
        }
        // ipv4: ipv6_mode and ipv6_iid are ignored
        if (($body['ip_version'] ?? 'ipv4') !== 'ipv4' && ($body['ipv6_mode'] ?? '') === 'prefix' && ! str_starts_with((string) ($body['ipv6_iid'] ?? ''), '::')) {
            $errors['ipv6_iid'] = 'Ungültige Interface-ID (Format ::1234:5678:9abc:def0, die oberen 64 Bit leer).';
        }
        if (isset($body['options']['ttl']) && (! is_int($body['options']['ttl']) || $body['options']['ttl'] < 0 || $body['options']['ttl'] > 86400)) {
            $errors['options.ttl'] = is_int($body['options']['ttl']) ? 'Erlaubt: 0 bis 86400.' : 'Ganze Zahl erwartet.';
        }
        if (($body['options']['zone'] ?? '') === 'falsch') {
            $errors['options.zone'] = 'Diese Zone gibt es im Konto nicht.';
        }

        return $errors;
    }

    /** @return list<array<string, mixed>> */
    private function sent(string $method, string $path): array
    {
        return array_values(array_filter($this->calls, fn ($c) => $c['method'] === $method && $c['path'] === $path));
    }

    // --- catalog, module -----------------------------------------------------------------

    public function test_catalog_entry_runs_on_the_host_network_without_capabilities(): void
    {
        $app = (new Catalog(base_path('catalog')))->get('dyndns');

        $this->assertSame('http://host.docker.internal:8470', $app->baseUrl());
        $this->assertSame(['dyndns', 'ghcr.io/philippkuhlmann/pk95-dyndns', 'globe'], [$app->module, $app->image, $app->icon]);
        $this->assertSame([], $app->capAdd);
        $spec = ContainerSpec::for($app, 'latest', str_repeat('t', 48));
        $this->assertSame('host', $spec['HostConfig']['NetworkMode']);
        $this->assertSame(['/var/lib/pk95dyndns'], array_column($spec['HostConfig']['Mounts'], 'Target'));
        $this->assertContains('PK95DYNDNS_LISTEN=0.0.0.0:8470', $spec['Env']);
        $this->assertContains('PK95DYNDNS_DATA_DIR=/var/lib/pk95dyndns', $spec['Env']);
        // the key for the secrets lives in the app's volume: no setting, no env from Core
        $this->assertEmpty(array_filter($spec['Env'], fn ($e) => str_starts_with($e, 'PK95DYNDNS_SECRET_KEY')));
        $this->assertSame(['1.0.0', '2.0.0'], [(new DyndnsModule)->minVersion(), (new DyndnsModule)->maxVersion()]);
        $this->assertSame(DyndnsModule::class, (require base_path('config/pk95.php'))['modules']['dyndns']);
    }

    public function test_the_catalog_carries_no_live_values(): void
    {
        $catalog = file_get_contents(base_path('catalog/dyndns.yaml'));
        preg_match_all('/\b\d{1,3}(?:\.\d{1,3}){3}\b/', $catalog, $ips);
        $this->assertSame(['0.0.0.0'], array_values(array_unique($ips[0])));
        preg_match_all('/\b[a-z0-9-]+(?:\.[a-z0-9-]+)*\.(?:de|com|net|org|local|lan|intern|box)\b/i', $catalog, $hosts);
        $this->assertSame([], $hosts[0]);
    }

    public function test_the_menu_icons_exist_and_every_page_opens(): void
    {
        foreach (['globe', 'list', 'key', 'clock', 'cog'] as $icon) {
            $this->assertStringContainsString('<path', Blade::render('<x-icon name="'.$icon.'" />'), "icon {$icon}");
        }
        foreach (array_keys((new DyndnsModule)->pages()) as $key) {
            $this->get(route('apps.page', [$this->dyndns, $key]))->assertOk();
        }
    }

    // --- overview ------------------------------------------------------------------------

    public function test_overview_shows_addresses_entries_warnings_and_the_last_changes(): void
    {
        Livewire::test(Overview::class, ['installedApp' => $this->dyndns])
            ->assertSee('203.0.113.10')->assertSee('2001:db8:1234:5600:be24:11ff:fe00:1')->assertSee('2001:db8:1234:5600::/64')
            ->assertSee('Webdienst api.ipify.org')->assertSee('Schnittstelle eth0')
            ->assertSeeHtml('data-count="blocked"')->assertSee('1 Angehalten')
            ->assertSee('Der Anschluss hat keine öffentliche IPv4-Adresse (CGNAT/DS-Lite).')->assertSeeHtml('data-warning="cgnat"')
            ->assertSee('Konto „spDYN“: Anmeldung abgelehnt.')->assertSee('Zu den Konten')
            ->assertSee('Letzte Änderungen')->assertSee('home.example.com')
            ->assertSeeHtml('wire:poll.30s');
        $this->assertSame(['limit' => '8'], $this->sent('GET', '/api/history')[0]['query']);
    }

    public function test_detect_shows_the_answer_of_every_source(): void
    {
        Livewire::test(Overview::class, ['installedApp' => $this->dyndns])
            ->assertDontSeeHtml('data-detected')
            ->call('detect')
            ->assertSeeHtml('data-detected')->assertSee('Webdienst ipv4.icanhazip.com')->assertSee('Keine Antwort')->assertSee('5000 ms')
            ->call('closeDetect')->assertDontSeeHtml('data-detected');
        $this->assertCount(1, $this->sent('POST', '/api/ip/detect'));
    }

    // --- accounts ------------------------------------------------------------------------

    public function test_accounts_list_with_state_and_test(): void
    {
        Livewire::test(Accounts::class, ['installedApp' => $this->dyndns])
            ->assertSee('Cloudflare privat')->assertSee('spDYN / SPDNS (Securepoint)')->assertSee('Anmeldung abgelehnt')
            ->assertSee('Der Anbieter hat die Anmeldung abgelehnt (badauth).')
            // only providers that can check without an update offer the test
            ->assertSeeHtml("wire:click=\"test(1, 'Cloudflare privat')\"")->assertDontSeeHtml('wire:click="test(2,')
            ->call('test', 1, 'Cloudflare privat')
            ->assertSet('tested', ['account' => 'Cloudflare privat', 'ok' => true, 'message' => 'Token gültig, 3 Zonen sichtbar.'])
            ->assertSee('Verbindung „Cloudflare privat“: in Ordnung')
            ->call('test', 2, 'spDYN')->assertSet('tested.ok', null)->assertSee('nicht prüfbar')
            ->call('closeTest')->assertSet('tested', null);
    }

    public function test_create_account_builds_the_form_from_the_provider_and_sends_the_secret_once(): void
    {
        $page = Livewire::test(Accounts::class, ['installedApp' => $this->dyndns])
            ->call('create')
            ->assertSet('form.provider', 'cloudflare')->assertSet('form.config', [])
            ->assertSeeHtml('wire:submit="save(secrets())"')->assertSeeHtml('data-secret="token"')->assertSee('API-Token')
            ->assertSee('Anleitung des Anbieters')
            ->set('form.provider', 'spdyn')->assertSet('form.config', ['username' => ''])
            ->assertSeeHtml('data-secret="password"')->assertDontSeeHtml('data-secret="token"')
            // nothing typed: the app names the missing fields
            ->set('form.name', 'spDYN Büro')
            ->call('save', [])
            ->assertHasErrors(['form.config.username', 'form.secrets.password'])
            ->assertDispatched('notice', kind: 'error', text: 'Bitte Eingaben prüfen.')
            ->set('form.config.username', 'buero.example.com')
            // only the provider's secret fields go on, typed ones only
            ->call('save', ['password' => self::SENTINEL, 'token' => 'not-a-field-of-spdyn', 'empty' => ''])
            ->assertHasNoErrors()->assertSet('editing', null)
            ->assertDispatched('notice', kind: 'success', text: 'Konto „spDYN Büro“ angelegt.');

        $post = $this->sent('POST', '/api/accounts');
        $this->assertSame(['name' => 'spDYN Büro', 'provider' => 'spdyn', 'config' => ['username' => 'buero.example.com'], 'secrets' => ['password' => self::SENTINEL]],
            end($post)['body']);
        $this->assertSame(self::SENTINEL, $this->ds['secrets'][10]['password']);
        $this->assertStringNotContainsString(self::SENTINEL, json_encode($page->snapshot));
        $this->assertStringNotContainsString(self::SENTINEL, $page->html());
    }

    public function test_edit_account_shows_set_secrets_and_changes_only_what_was_asked(): void
    {
        $page = Livewire::test(Accounts::class, ['installedApp' => $this->dyndns])
            ->call('edit', 1)
            ->assertSet('secretSet', ['token' => true])
            ->assertSee('gesetzt')->assertSeeHtml('data-secret-state="set"')->assertDontSeeHtml('data-secret="token"')
            // required: no „Entfernen“
            ->assertDontSee('Entfernen')
            ->assertDontSee('stored-cloudflare-token')
            ->set('form.name', 'Cloudflare Haus')
            ->call('save', [])
            ->assertHasNoErrors()->assertDispatched('notice', kind: 'success', text: 'Konto „Cloudflare Haus“ gespeichert.');
        // a missing secret = unchanged; an unchanged config is not sent (the app would take it as new credentials)
        $this->assertSame(['name' => 'Cloudflare Haus', 'secrets' => []], $this->sent('PUT', '/api/accounts/1')[0]['body']);
        $this->assertSame('stored-cloudflare-token', $this->ds['secrets'][1]['token']);

        $page->call('edit', 1)->call('changeSecret', 'token')
            ->assertSeeHtml('data-secret-state="input"')->assertSeeHtml('data-secret="token"')->assertSee('Gespeicherten Wert behalten')
            ->call('save', ['token' => self::SENTINEL])->assertHasNoErrors();
        $this->assertSame(['token' => self::SENTINEL], $this->sent('PUT', '/api/accounts/1')[1]['body']['secrets']);
        $this->assertSame(self::SENTINEL, $this->ds['secrets'][1]['token']);
        $this->assertStringNotContainsString(self::SENTINEL, json_encode($page->snapshot));
        $this->assertStringNotContainsString(self::SENTINEL, $page->html());
    }

    public function test_an_optional_secret_can_be_cleared_with_null(): void
    {
        $this->ds['accounts'][5] = ['id' => 5, 'name' => 'Router-URL', 'provider' => 'url', 'config' => ['method' => 'POST'], 'state' => 'ok', 'state_message' => '',
            'state_at' => 0, 'created_at' => 1764800000000, 'updated_at' => 1764800000000];
        $this->ds['secrets'][5] = ['url' => 'https://router.example.com/update?token=x', 'body' => 'ip={ipv4}'];

        Livewire::test(Accounts::class, ['installedApp' => $this->dyndns])
            ->call('edit', 5)
            ->assertSet('form.config', ['method' => 'POST', 'success_pattern' => ''])
            ->assertSet('secretSet', ['url' => true, 'body' => true])
            // the regex field: a plain monospace text input
            ->assertSeeHtml('data-field-type="regex"')->assertSeeHtml('placeholder="^(good|nochg)"')
            ->assertSeeHtml('wire:click="clearSecret(&#039;body&#039;)"')->assertDontSeeHtml('clearSecret(&#039;url&#039;)')
            ->call('clearSecret', 'body')->assertSee('Wird beim Speichern entfernt.')
            ->set('form.config.success_pattern', '^good')
            ->call('save', [])->assertHasNoErrors();
        $put = $this->sent('PUT', '/api/accounts/5')[0]['body'];
        $this->assertSame(['body' => null], $put['secrets']);
        // account config goes as text
        $this->assertSame(['method' => 'POST', 'success_pattern' => '^good'], $put['config']);
        $this->assertSame(['url' => 'https://router.example.com/update?token=x'], $this->ds['secrets'][5]);
    }

    public function test_renaming_keeps_a_rejected_login_and_new_config_lifts_it(): void
    {
        $page = Livewire::test(Accounts::class, ['installedApp' => $this->dyndns])
            ->call('edit', 2)->set('form.name', 'spDYN NAS')->call('save', [])->assertHasNoErrors();
        $this->assertArrayNotHasKey('config', $this->sent('PUT', '/api/accounts/2')[0]['body']);
        $this->assertSame('auth_failed', $this->ds['accounts'][2]['state']);

        $page->call('edit', 2)->set('form.config.username', 'nas2.example.com')->call('save', [])->assertHasNoErrors();
        $this->assertSame(['username' => 'nas2.example.com'], $this->sent('PUT', '/api/accounts/2')[1]['body']['config']);
        $this->assertSame('ok', $this->ds['accounts'][2]['state']);
    }

    public function test_an_account_in_use_cannot_be_deleted(): void
    {
        Livewire::test(Accounts::class, ['installedApp' => $this->dyndns])
            ->call('deleteAccount', 1, 'Cloudflare privat')
            ->assertDispatched('notice', kind: 'error', text: 'Das Konto wird von 1 Einträgen verwendet.');
        $this->assertArrayHasKey(1, $this->ds['accounts']);

        unset($this->ds['entries'][3]);
        Livewire::test(Accounts::class, ['installedApp' => $this->dyndns])
            ->call('deleteAccount', 1, 'Cloudflare privat')
            ->assertDispatched('notice', kind: 'success', text: 'Konto „Cloudflare privat“ gelöscht.');
        $this->assertArrayNotHasKey(1, $this->ds['accounts']);
    }

    /**
     * A secret typed into Core reaches the app and nowhere else: not the component state that
     * goes back to the browser, not the HTML, the database, the session, the cache or the log.
     */
    public function test_a_secret_never_leaves_the_request(): void
    {
        $logged = [];
        Event::listen(MessageLogged::class, function (MessageLogged $e) use (&$logged) {
            $logged[] = $e->message.' '.json_encode($e->context);
        });
        $cached = [];
        Event::listen(KeyWritten::class, function (KeyWritten $e) use (&$cached) {
            $cached[] = serialize($e->value);
        });

        $accounts = Livewire::test(Accounts::class, ['installedApp' => $this->dyndns])
            ->call('create')->set('form.name', 'Cloudflare neu')->call('save', ['token' => self::SENTINEL])->assertHasNoErrors()
            ->call('edit', 10)->call('changeSecret', 'token')
            // a failing save keeps the dialog open: the value stays only in the browser's input
            ->set('form.name', '')->call('save', ['token' => self::SENTINEL])->assertHasErrors(['form.name'])
            ->assertSeeHtml('data-secret="token"');
        $settings = Livewire::test(Settings::class, ['installedApp' => $this->dyndns])
            ->set('s.fritzbox.mode', 'tr064')->set('s.fritzbox.username', 'dyndns')
            ->call('save', 'fritzbox', ['password' => self::SENTINEL])->assertHasNoErrors();
        $this->assertSame(self::SENTINEL, $this->ds['fritzPassword']);
        $this->assertCount(3, array_filter($this->calls, fn ($c) => str_contains((string) json_encode($c['body']), self::SENTINEL)));

        foreach (['accounts' => $accounts, 'settings' => $settings] as $name => $page) {
            $this->assertStringNotContainsString(self::SENTINEL, json_encode($page->snapshot), "{$name}: snapshot");
            $this->assertStringNotContainsString(self::SENTINEL, $page->html(), "{$name}: html");
        }
        foreach (DB::select("SELECT name FROM sqlite_master WHERE type = 'table'") as $table) {
            foreach (DB::table($table->name)->get() as $row) {
                $this->assertStringNotContainsString(self::SENTINEL, json_encode($row), "table {$table->name}");
            }
        }
        $this->assertStringNotContainsString(self::SENTINEL, json_encode(session()->all()));
        $this->assertStringNotContainsString(self::SENTINEL, implode("\n", $cached));
        $this->assertStringNotContainsString(self::SENTINEL, implode("\n", $logged));
        $this->assertStringNotContainsString(self::SENTINEL, json_encode(AppEvent::all()));
        // the full pages, too
        foreach (['accounts', 'settings'] as $key) {
            $this->assertStringNotContainsString(self::SENTINEL, $this->get(route('apps.page', [$this->dyndns, $key]))->getContent());
        }
    }

    // --- entries -------------------------------------------------------------------------

    public function test_entries_list_with_state_reason_filter_and_actions(): void
    {
        $page = Livewire::test(Entries::class, ['installedApp' => $this->dyndns])
            ->assertSee('home.example.com')->assertSee('nas.example.com')->assertSee('2001:db8:1234:5600:211:32ff:fe12:3456')
            ->assertSee('Präfix + Interface-ID')->assertSee('Cloudflare privat')
            ->assertSeeHtml('data-block-reason="badauth"')->assertSee('Der Anbieter hat die Zugangsdaten abgelehnt.')
            ->assertSee('Sperre zurücksetzen')->assertSeeHtml("wire:click=\"updateNow(3, 'home.example.com')\"")
            ->assertSeeHtml('data-segments="chips"')->assertSeeHtml('wire:target="state, account"')
            ->set('state', 'blocked')->assertDontSee('home.example.com')->assertSee('nas.example.com');
        $this->assertSame(['state' => 'blocked'], collect($this->sent('GET', '/api/entries'))->last()['query']);

        $page->set('state', '')->set('account', '1')->assertSee('home.example.com')->assertDontSee('nas.example.com')
            ->call('updateNow', 3, 'home.example.com')->assertDispatched('notice', kind: 'success', text: 'home.example.com wird jetzt aktualisiert.')
            ->call('updateNow', 3, 'home.example.com')->assertDispatched('notice', kind: 'error', text: 'Der Eintrag wurde gerade erst aktualisiert. Bitte eine Minute warten.')
            ->call('updateNow', 4, 'nas.example.com')->assertDispatched('notice', kind: 'error', text: 'Der Eintrag ist angehalten. Bitte erst die Sperre zurücksetzen.')
            ->call('unblock', 4, 'nas.example.com')->assertDispatched('notice', kind: 'success', text: 'Sperre von nas.example.com zurückgesetzt. Der Eintrag wird jetzt aktualisiert.');
        $this->assertSame('pending', $this->ds['entries'][4]['state']);

        $page->call('deleteEntry', 4, 'nas.example.com')->assertDispatched('notice', kind: 'success', text: 'Eintrag nas.example.com gelöscht.');
        $this->assertArrayNotHasKey(4, $this->ds['entries']);
    }

    public function test_create_entry_with_provider_options_prefix_and_preview(): void
    {
        Livewire::test(Entries::class, ['installedApp' => $this->dyndns])
            ->call('create')
            ->assertSet('form.account_id', '1')->assertSet('form.provider', 'cloudflare')
            ->assertSet('form.options', ['zone' => '', 'ttl' => '0', 'proxied' => 'keep', 'create_missing' => false])
            ->assertSee('0 = unverändert lassen, 1 = automatisch')
            ->assertSee('Über Cloudflare leiten')->assertSee('Eintrag anlegen, falls er fehlt')
            ->set('form.hostname', 'Kamera.Example.com')
            ->set('form.ip_version', 'both')->assertSee('Präfix + Interface-ID (Gerät hinter dem Router)')
            ->set('form.ipv6_mode', 'prefix')
            // half typed: the app answers 422, no address yet
            ->set('form.ipv6_iid', '::zz')->assertSee('Keine Vorschau')->assertHasNoErrors()
            ->set('form.ipv6_iid', '::211:32ff:fe12:3456')
            ->assertSeeHtml('data-iid-preview')->assertSee('2001:db8:1234:5600:211:32ff:fe12:3456')->assertDontSee('Keine Vorschau')
            ->set('form.options.zone', 'falsch')->set('form.options.ttl', 'abc')
            ->call('save')
            ->assertHasErrors(['form.options.zone', 'form.options.ttl'])
            ->set('form.options.zone', 'example.com')->set('form.options.ttl', '300')->set('form.options.proxied', 'off')
            ->call('save')->assertHasNoErrors()->assertSet('editing', null)
            ->assertDispatched('notice', kind: 'success', text: 'Eintrag kamera.example.com angelegt. Er wird in Kürze aktualisiert.');

        $this->assertSame(['hostname' => 'kamera.example.com', 'account_id' => 1, 'ip_version' => 'both', 'ipv6_mode' => 'prefix', 'ipv6_iid' => '::211:32ff:fe12:3456',
            'options' => ['zone' => 'example.com', 'ttl' => 300, 'proxied' => 'off', 'create_missing' => false], 'enabled' => true],
            collect($this->sent('POST', '/api/entries'))->last()['body']);
        $this->assertSame(['iid' => '::211:32ff:fe12:3456'], collect($this->sent('GET', '/api/interfaces'))->last()['query']);
    }

    public function test_another_account_brings_its_options_ip_versions_and_hostname_ending(): void
    {
        $this->ds['accounts'][6] = ['id' => 6, 'name' => 'Duck', 'provider' => 'duckdns', 'config' => [], 'state' => 'ok', 'state_message' => '',
            'state_at' => 0, 'created_at' => 1764800000000, 'updated_at' => 1764800000000];

        $page = Livewire::test(Entries::class, ['installedApp' => $this->dyndns])
            ->call('edit', 3)
            ->assertSet('form.ip_version', 'both')->assertSet('form.options.ttl', '0')->assertDontSeeHtml('data-hostname-suffix')
            // DuckDNS: IPv4 or both, no entry options, names end with .duckdns.org
            ->set('form.account_id', '6')
            ->assertSet('form.provider', 'duckdns')->assertSet('form.ip_version', 'both')->assertSet('form.options', [])
            ->assertDontSee('Über Cloudflare leiten')->assertDontSeeHtml('<option value="ipv6"')->assertSeeHtml('<option value="both"')
            ->assertSeeHtml('data-hostname-suffix=".duckdns.org"')->assertSee('Nur der Name vor .duckdns.org.')
            ->set('form.hostname', 'Home')->set('form.ip_version', 'ipv4')
            ->call('save')->assertHasNoErrors();
        // ipv4: no ipv6_mode / ipv6_iid (the app would ignore them)
        $this->assertSame(['hostname' => 'home.duckdns.org', 'account_id' => 6, 'ip_version' => 'ipv4', 'options' => [], 'enabled' => true],
            $this->sent('PUT', '/api/entries/3')[0]['body']);

        // editing again shows only the part in front of the ending
        $page->call('edit', 3)->assertSet('form.hostname', 'home')->assertSee('Eintrag home.duckdns.org')
            // back to Cloudflare: the full name
            ->set('form.account_id', '1')->assertSet('form.hostname', 'home.duckdns.org')->assertDontSeeHtml('data-hostname-suffix');
    }

    public function test_an_account_at_its_entry_limit_takes_no_further_entry(): void
    {
        $this->ds['accounts'] = [7 => ['id' => 7, 'name' => 'IONOS', 'provider' => 'ionos', 'config' => [], 'state' => 'ok', 'state_message' => '',
            'state_at' => 0, 'created_at' => 1764800000000, 'updated_at' => 1764800000000]] + $this->ds['accounts'];
        $this->ds['entries'][8] = $this->entry(8, 'shop.example.com', 7, 'ionos');

        $page = Livewire::test(Entries::class, ['installedApp' => $this->dyndns])
            ->call('create')
            // the first account that can take an entry
            ->assertSet('form.account_id', '1')
            ->assertSeeHtml('<option value="7" disabled>')->assertSee('IONOS (IONOS) – kein weiterer Eintrag möglich')
            ->set('form.account_id', '7')->assertSeeHtml('data-account-full')->assertSee('Mit einem IONOS-Konto ist nur ein Eintrag möglich.')
            ->set('form.hostname', 'test.example.com')->call('save')
            ->assertHasErrors(['form.account_id']);

        // its own entry can still be edited
        $page->call('edit', 8)->assertDontSeeHtml('data-account-full')->assertDontSeeHtml('<option value="7" disabled>')
            ->call('save')->assertHasNoErrors();
    }

    public function test_without_accounts_the_entries_page_points_to_the_accounts(): void
    {
        $this->ds['accounts'] = [];
        $this->ds['entries'] = [];
        Livewire::test(Entries::class, ['installedApp' => $this->dyndns])
            ->assertSeeHtml('data-no-accounts')->assertSee('Zu den Konten')->assertDontSee('Eintrag anlegen');
    }

    // --- history -------------------------------------------------------------------------

    public function test_history_filters_pages_and_clears(): void
    {
        $page = Livewire::test(History::class, ['installedApp' => $this->dyndns])
            ->assertCount('rows', 50)->assertSet('nextBefore', 11)
            ->assertSee('Aktualisierung')->assertSee('IP-Wechsel')->assertSee('203.0.113.9')->assertSee('http_500')
            ->assertSeeHtml('wire:target="kind, result, entry, resetFilters, reload"')
            ->call('more')->assertCount('rows', 60)->assertSet('nextBefore', 0)->assertDontSee('Ältere laden')
            ->set('kind', 'ip_change')->assertCount('rows', 6)
            ->set('kind', '')->set('result', 'error')->assertCount('rows', 1)->assertSee('Der Anbieter antwortet mit einem Fehler.')
            ->call('resetFilters')->assertCount('rows', 50);
        $this->assertSame(['limit' => '50', 'kind' => 'ip_change'], $this->sent('GET', '/api/history')[2]['query']);

        $page->call('clear')->assertDispatched('notice', kind: 'success', text: 'Verlauf gelöscht.')->assertCount('rows', 0)->assertSee('Der Verlauf ist leer.');
        $this->assertCount(1, $this->sent('DELETE', '/api/history'));
    }

    public function test_history_of_one_entry_from_the_link(): void
    {
        $this->get(route('apps.page', [$this->dyndns, 'history']).'?eintrag=3')->assertOk();
        Livewire::withQueryParams(['eintrag' => '3'])->test(History::class, ['installedApp' => $this->dyndns])
            ->assertSet('entry', '3')->assertCount('rows', 50);
        $this->assertSame('3', collect($this->sent('GET', '/api/history'))->last()['query']['entry_id']);

        Livewire::withQueryParams(['eintrag' => 'x', 'art' => 'kaputt'])->test(History::class, ['installedApp' => $this->dyndns])
            ->assertSet('entry', '')->assertSet('kind', '');
    }

    // --- settings ------------------------------------------------------------------------

    public function test_settings_save_only_their_section(): void
    {
        Livewire::test(Settings::class, ['installedApp' => $this->dyndns])
            ->assertSet('s.check_interval_minutes', '5')->assertSet('s.ipv4_services', "https://api.ipify.org\nhttps://ipv4.icanhazip.com")
            ->assertSet('s.fritzbox', ['url' => 'http://fritz.box:49000', 'mode' => 'igd', 'username' => '', 'password_set' => false])
            ->assertSee('Automatisch (Standardroute: eth0)')->assertSeeHtml('data-iface-addresses')->assertSee('nicht genutzt: temporär')
            ->set('s.check_interval_minutes', '10')->set('s.dns_verify', true)
            ->set('s.ipv4_services', "https://api.ipify.org\nhttp://unsicher.example.com")
            ->call('save', 'check')->assertHasNoErrors()->assertDispatched('notice', kind: 'success', text: 'Prüfung gespeichert.')
            // the unsaved IPv4 input stays
            ->assertSet('s.ipv4_services', "https://api.ipify.org\nhttp://unsicher.example.com")
            ->call('save', 'ipv4')->assertHasErrors(['s.ipv4_services'])
            ->set('s.check_interval_minutes', '99')->call('save', 'check')->assertHasErrors(['s.check_interval_minutes']);

        $this->assertSame(['check_interval_minutes' => 10, 'force_update_days' => 7, 'max_updates_per_day' => 48, 'history_days' => 90, 'dns_verify' => true],
            $this->sent('PUT', '/api/settings')[0]['body']);
        $this->assertSame(['ipv4_sources', 'ipv4_services'], array_keys($this->sent('PUT', '/api/settings')[1]['body']));
    }

    public function test_sources_are_switched_and_ordered(): void
    {
        Livewire::test(Settings::class, ['installedApp' => $this->dyndns])
            ->call('toggleSource', 'ipv4', 'fritzbox')->assertSet('s.ipv4_sources', ['http', 'fritzbox'])
            ->call('moveSource', 'ipv4', 'fritzbox', -1)->assertSet('s.ipv4_sources', ['fritzbox', 'http'])
            ->call('moveSource', 'ipv4', 'fritzbox', -1)->assertSet('s.ipv4_sources', ['fritzbox', 'http'])
            ->call('toggleSource', 'ipv4', 'nonsense')->assertSet('s.ipv4_sources', ['fritzbox', 'http'])
            ->call('toggleSource', 'ipv6', 'interface')->call('toggleSource', 'ipv6', 'http')->assertSet('s.ipv6_sources', [])
            ->call('save', 'ipv6')->assertHasNoErrors()
            ->call('save', 'ipv4')->assertHasNoErrors()
            ->call('toggleSource', 'ipv4', 'fritzbox')->call('toggleSource', 'ipv4', 'http')->call('save', 'ipv4')->assertHasErrors(['s.ipv4_sources']);
        $this->assertSame(['fritzbox', 'http'], $this->ds['settings']['ipv4_sources']);
        $this->assertSame([], $this->ds['settings']['ipv6_sources']);
    }

    public function test_the_fritzbox_password_is_write_only_and_the_test_uses_the_saved_settings(): void
    {
        $page = Livewire::test(Settings::class, ['installedApp' => $this->dyndns])
            ->assertDontSeeHtml('data-secret="password"')
            ->call('testFritzbox')->assertSet('fritzResult.ok', true)->assertSee('2001:db8:1234:5600::/56')
            ->set('s.fritzbox.mode', 'tr064')->assertSeeHtml('data-secret="password"')->assertSeeHtml("wire:submit=\"save('fritzbox', secrets())\"")
            ->set('s.fritzbox.username', 'dyndns')
            ->call('save', 'fritzbox', ['password' => 'geheim-1'])->assertHasNoErrors()
            ->assertSet('s.fritzbox.password_set', true)->assertSeeHtml('data-secret-state="set"');
        $this->assertSame(['fritzbox' => ['url' => 'http://fritz.box:49000', 'mode' => 'tr064', 'username' => 'dyndns', 'password' => 'geheim-1']],
            $this->sent('PUT', '/api/settings')[0]['body']);

        // saving again without touching it: no password key = unchanged
        $page->set('s.fritzbox.username', 'dyndns2')->call('save', 'fritzbox', [])->assertHasNoErrors();
        $this->assertArrayNotHasKey('password', $this->sent('PUT', '/api/settings')[1]['body']['fritzbox']);
        $this->assertSame('geheim-1', $this->ds['fritzPassword']);

        // remove it: null
        $page->call('clearPassword')->assertSee('Wird beim Speichern entfernt.')->call('save', 'fritzbox', [])->assertHasNoErrors()
            ->assertSet('passwordClear', false)->assertSet('s.fritzbox.password_set', false);
        $this->assertNull($this->sent('PUT', '/api/settings')[2]['body']['fritzbox']['password']);

        $page->call('testFritzbox')->assertSet('fritzResult.ok', false)->assertSee('Die FRITZ!Box lehnt die Anmeldung ab.');
        $this->assertStringNotContainsString('geheim-1', json_encode($page->snapshot));
    }

    // --- dashboard -----------------------------------------------------------------------

    public function test_dashboard_tile_and_problems(): void
    {
        $f = app(AppFigures::class)->for($this->dyndns);
        $this->assertSame([true, 2, 1, 1, 1, '2001:db8:1234:5600::/64'], [$f['ok'], $f['entries'], $f['entriesOk'], $f['entryProblems'], $f['authFailed'], $f['ipv6Prefix']]);

        Livewire::withoutLazyLoading()->test(AppPanel::class, ['appId' => 'dyndns'])
            ->assertSee('Einträge aktuell')->assertSee('203.0.113.10')->assertSee('2001:db8:1234:5600::/64')->assertSee('1 Fehler')
            ->assertSee('1 Konto mit abgelehnter Anmeldung')->assertSee(route('apps.page', [$this->dyndns, 'overview']), false);

        $problems = app(Problems::class)->collect();
        $page = fn (string $key) => route('apps.page', [$this->dyndns, $key]);
        $this->assertContains(['tone' => 'bad', 'text' => 'PK95 DynDNS: Eintrag „nas.example.com“: Der Anbieter kennt den Namen nicht (nohost).', 'href' => $page('entries'), 'app' => 'dyndns'], $problems);
        $this->assertContains(['tone' => 'bad', 'text' => 'PK95 DynDNS: Konto „spDYN“: Anmeldung abgelehnt.', 'href' => $page('accounts'), 'app' => 'dyndns'], $problems);
        $this->assertContains(['tone' => 'warn', 'text' => 'PK95 DynDNS: Der Anschluss hat keine öffentliche IPv4-Adresse (CGNAT/DS-Lite).', 'href' => $page('overview'), 'app' => 'dyndns'], $problems);
        // only the problem codes: a disagreement of the sources stays on the overview
        $this->assertEmpty(array_filter($problems, fn ($p) => str_contains($p['text'], 'verschiedene Adressen')));
        Livewire::withoutLazyLoading()->test(ProblemList::class)->assertSee('PK95 DynDNS: Konto „spDYN“: Anmeldung abgelehnt.');
        $this->assertContains('dyndns', Dashboard::PANELS);
        // the dashboard never asks for the accounts
        $this->assertEmpty(array_filter($this->calls, fn ($c) => str_starts_with($c['path'], '/api/accounts')));
    }
}
