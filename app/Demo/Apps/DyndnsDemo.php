<?php

namespace App\Demo\Apps;

use GuzzleHttp\Promise\PromiseInterface;
use Illuminate\Support\Facades\Http;

/**
 * PK95 DynDNS in demo mode: the office line of Muster GmbH (public IPv4 198.51.100.24, IPv6 from
 * 2001:db8:4711::/48, LAN prefix 2001:db8:4711:10::/64), detected by the FRITZ!Box and web
 * services, with names at Cloudflare, deSEC and an old DuckDNS name switched off. The history is
 * built from IP changes every few days back to the installation. Times are Unix milliseconds.
 */
class DyndnsDemo extends DemoApp
{
    public const VERSION = '1.0.0';

    public const IPV4 = '198.51.100.24';

    /** the LAN's /64 of the /48 the router gets */
    private const PREFIX = '2001:db8:4711:10';

    private const PREFIX64 = '2001:db8:4711:10::/64';

    /** the PK95 LXC's own address (Proxmox MAC bc:24:11:4a:1c:05) */
    private const IPV6 = '2001:db8:4711:10:be24:11ff:fe4a:1c05';

    /** installed (and first detection) this long ago, in seconds */
    private const INSTALLED = 47 * 86400 + 6 * 3600;

    private const ACCOUNTS = [
        1 => ['name' => 'Cloudflare (muster.example)', 'provider' => 'cloudflare', 'config' => [], 'secrets' => ['token'], 'age' => 47 * 86400 + 5 * 3600],
        2 => ['name' => 'deSEC Ausweichname', 'provider' => 'desec', 'config' => ['username' => ''], 'secrets' => ['token'], 'age' => 47 * 86400 + 4 * 3600],
        3 => ['name' => 'DuckDNS (alt)', 'provider' => 'duckdns', 'config' => [], 'secrets' => ['token'], 'age' => 46 * 86400 + 2 * 3600],
    ];

    /** id → hostname, account, ip version, ipv6 mode, interface ID, options, enabled */
    private const ENTRIES = [
        1 => ['home.muster.example', 1, 'both', 'prefix', '::5054:ff:fe3c:a160', ['zone' => 'muster.example', 'ttl' => 60, 'proxied' => 'off', 'create_missing' => false], true],
        2 => ['vpn.muster.example', 1, 'both', 'prefix', '::3a10:d5ff:fe8e:2a01', ['zone' => 'muster.example', 'ttl' => 60, 'proxied' => 'off', 'create_missing' => false], true],
        3 => ['nas.muster.example', 1, 'both', 'prefix', '::211:32ff:fe7b:4c20', ['zone' => 'muster.example', 'ttl' => 60, 'proxied' => 'off', 'create_missing' => false], true],
        4 => ['pk95.muster.example', 1, 'both', 'host', '', ['zone' => 'muster.example', 'ttl' => 1, 'proxied' => 'off', 'create_missing' => true], true],
        5 => ['muster-gmbh.dedyn.io', 2, 'both', 'host', '', [], true],
        6 => ['muster-vpn.duckdns.org', 3, 'ipv4', '', '', [], false],
    ];

    /** the DuckDNS name was switched off this long ago (before the history starts) */
    private const DISABLED_AGO = 33 * 86400 + 5 * 3600;

    private const SOURCES_V4 = ['https://api.ipify.org', 'https://ipv4.icanhazip.com', 'https://v4.ident.me', 'https://1.1.1.1/cdn-cgi/trace'];

    private const SOURCES_V6 = ['https://api6.ipify.org', 'https://ipv6.icanhazip.com', 'https://v6.ident.me'];

    /** @var array{0: int, 1: list<array<string, mixed>>}|null history (newest first) and when it was built */
    private ?array $history = null;

    public function manifest(): array
    {
        return [
            'id' => 'dyndns', 'name' => 'PK95 DynDNS', 'version' => self::VERSION, 'protocol' => 1, 'icon' => 'globe',
            'menu' => [
                ['key' => 'overview', 'label' => 'Übersicht', 'icon' => 'globe'],
                ['key' => 'entries', 'label' => 'Einträge', 'icon' => 'list'],
                ['key' => 'accounts', 'label' => 'Konten', 'icon' => 'key'],
                ['key' => 'history', 'label' => 'Verlauf', 'icon' => 'clock'],
                ['key' => 'settings', 'label' => 'Einstellungen', 'icon' => 'cog'],
            ],
            'capabilities' => ['events', 'backup'],
            'events' => [],
        ];
    }

    protected function get(string $path, array $query): mixed
    {
        if (preg_match('#^/api/accounts/(\d+)$#', $path, $m)) {
            return isset(self::ACCOUNTS[(int) $m[1]]) ? $this->account((int) $m[1]) : null;
        }
        if (preg_match('#^/api/entries/(\d+)$#', $path, $m)) {
            return isset(self::ENTRIES[(int) $m[1]]) ? $this->entry((int) $m[1]) : null;
        }

        return match ($path) {
            '/api/providers' => self::providers(),
            '/api/status' => $this->status(),
            '/api/dashboard' => $this->dashboard(),
            '/api/ip' => $this->status()['ip'],
            '/api/interfaces' => self::interfaces((string) ($query['iid'] ?? '')),
            '/api/accounts' => array_map(fn (int $id) => $this->account($id), array_keys(self::ACCOUNTS)),
            '/api/entries' => $this->entries((string) ($query['state'] ?? ''), (string) ($query['account_id'] ?? '')),
            '/api/history' => $this->historyPage($query),
            '/api/settings' => self::settings(),
            default => null,
        };
    }

    protected function write(string $method, string $path, array $body): mixed
    {
        if ($path === '/api/ip/detect' && $method === 'POST') {
            return $this->detect();
        }
        if ($path === '/api/settings' && $method === 'PUT') {
            $settings = self::settings();
            foreach (array_intersect_key($body, $settings) as $key => $value) {
                $settings[$key] = $key === 'fritzbox' ? self::fritzbox((array) $value, $settings['fritzbox']) : $value;
            }

            return $settings;
        }
        if ($path === '/api/settings/fritzbox/test' && $method === 'POST') {
            return ['ok' => true, 'ipv4' => self::IPV4, 'ipv6_prefix' => '2001:db8:4711::/48', 'message' => ''];
        }
        if (preg_match('#^/api/accounts/(\d+)/test$#', $path, $m) && isset(self::ACCOUNTS[(int) $m[1]])) {
            return self::ACCOUNTS[(int) $m[1]]['provider'] === 'cloudflare'
                ? ['ok' => true, 'message' => 'Token gültig, 1 Zone sichtbar (muster.example).']
                : ['ok' => null, 'message' => 'Dieser Anbieter kann Zugangsdaten nur mit einer Aktualisierung prüfen.'];
        }
        if (preg_match('#^/api/accounts/(\d+)$#', $path, $m) && isset(self::ACCOUNTS[$id = (int) $m[1]])) {
            $used = count(array_filter(self::ENTRIES, fn ($e) => $e[1] === $id));

            return match ($method) {
                'DELETE' => $used > 0
                    ? Http::response(['error' => $used === 1 ? 'Das Konto wird von einem Eintrag verwendet.' : "Das Konto wird von {$used} Einträgen verwendet."], 409)
                    : self::noContent(),
                'PUT' => array_replace($this->account($id), ['name' => (string) ($body['name'] ?? self::ACCOUNTS[$id]['name']), 'state' => 'ok']),
                default => parent::write($method, $path, $body),
            };
        }
        if ($path === '/api/accounts' && $method === 'POST') {
            return self::created(['id' => 4, 'name' => (string) ($body['name'] ?? ''), 'provider' => (string) ($body['provider'] ?? ''),
                'config' => (array) ($body['config'] ?? []), 'secrets' => [], 'state' => 'ok', 'state_message' => '', 'state_at' => 0, 'entries' => 0,
                'created_at' => self::ms(0), 'updated_at' => self::ms(0)]);
        }
        if (preg_match('#^/api/entries/(\d+)(/update|/reset)?$#', $path, $m) && isset(self::ENTRIES[$id = (int) $m[1]])) {
            return match (true) {
                ($m[2] ?? '') === '/update' => Http::response(['queued' => true], 202),
                ($m[2] ?? '') === '/reset' => $this->entry($id),
                $method === 'PUT' => array_replace($this->entry($id), array_intersect_key($body, array_flip(['hostname', 'ip_version', 'ipv6_mode', 'ipv6_iid', 'options', 'enabled']))),
                $method === 'DELETE' => self::noContent(),
                default => parent::write($method, $path, $body),
            };
        }
        if ($path === '/api/entries' && $method === 'POST') {
            return self::created(['id' => 7, 'hostname' => (string) ($body['hostname'] ?? ''), 'account_id' => (int) ($body['account_id'] ?? 0),
                'state' => 'pending'] + $this->entry(1));
        }
        if ($path === '/api/history' && $method === 'DELETE') {
            return self::noContent();
        }

        return parent::write($method, $path, $body);
    }

    // --- status ----------------------------------------------------------------------------

    /** @return array<string, mixed> */
    private function status(): array
    {
        $entries = array_map(fn (int $id) => $this->entry($id), array_keys(self::ENTRIES));
        $states = array_count_values(array_column($entries, 'state'));
        [$last, $next] = self::checks();

        return [
            'version' => self::VERSION, 'core_mode' => true, 'started_at' => self::ms(11 * 86400 + 4 * 3600 + 40),
            'scheduler' => ['state' => 'running', 'last_check_at' => $last, 'next_check_at' => $next],
            'ip' => [
                'ipv4' => ['address' => self::IPV4, 'source' => 'fritzbox', 'since' => $this->lastChange(), 'checked_at' => $last, 'state' => 'ok', 'error' => ''],
                'ipv6' => ['address' => self::IPV6, 'source' => 'interface:eth0', 'prefix' => self::PREFIX64, 'since' => self::ms(self::INSTALLED),
                    'checked_at' => $last, 'state' => 'ok', 'error' => ''],
            ],
            'entries' => ['total' => count($entries)] + array_map(fn (string $s) => $states[$s] ?? 0,
                ['ok' => 'ok', 'pending' => 'pending', 'retrying' => 'retrying', 'blocked' => 'blocked', 'disabled' => 'disabled']),
            'warnings' => [],
        ];
    }

    /** @return array<string, mixed> */
    private function dashboard(): array
    {
        $status = $this->status();
        $day = array_filter($this->history(), fn ($h) => $h['kind'] === 'update' && $h['at'] >= self::ms(86400));
        $failed = count(array_filter($day, fn ($h) => $h['result'] !== 'ok'));

        return [
            'ipv4' => self::IPV4, 'ipv6' => self::IPV6, 'ipv6_prefix' => self::PREFIX64, 'last_ip_change_at' => $this->lastChange(),
            'entries' => ['total' => $status['entries']['total'], 'ok' => $status['entries']['ok'],
                'problems' => $status['entries']['retrying'] + $status['entries']['blocked']],
            'accounts' => ['total' => count(self::ACCOUNTS), 'auth_failed' => 0],
            'updates_24h' => ['ok' => count($day) - $failed, 'failed' => $failed],
            'last_check_at' => $status['scheduler']['last_check_at'], 'next_check_at' => $status['scheduler']['next_check_at'],
            'warnings' => [],
        ];
    }

    /** @return array<string, mixed> the answer of every source („Adressen jetzt ermitteln“) */
    private function detect(): array
    {
        $rng = self::rng('dyndns.detect');
        $ms = fn (int $min, int $max) => $rng->getInt($min, $max);

        return [
            'ipv4' => ['address' => self::IPV4, 'state' => 'ok', 'source' => 'fritzbox', 'sources' => [
                ['id' => 'fritzbox', 'address' => self::IPV4, 'code' => 'ok', 'ms' => $ms(18, 45)],
                ['id' => 'http:api.ipify.org', 'address' => self::IPV4, 'code' => 'ok', 'ms' => $ms(90, 180)],
                ['id' => 'http:ipv4.icanhazip.com', 'address' => self::IPV4, 'code' => 'ok', 'ms' => $ms(60, 140)],
            ]],
            'ipv6' => ['address' => self::IPV6, 'prefix' => self::PREFIX64, 'state' => 'ok', 'source' => 'interface:eth0', 'sources' => [
                ['id' => 'interface:eth0', 'address' => self::IPV6, 'code' => 'ok', 'ms' => 0],
                ['id' => 'http:api6.ipify.org', 'address' => self::IPV6, 'code' => 'ok', 'ms' => $ms(110, 210)],
            ]],
        ];
    }

    /** @return array<string, mixed>|PromiseInterface 422 for a bad interface ID */
    private static function interfaces(string $iid): mixed
    {
        if ($iid !== '' && ! preg_match('/^::[0-9a-f]{1,4}(:[0-9a-f]{1,4}){0,3}$/i', $iid)) {
            return Http::response(['error' => 'Bitte Eingaben prüfen.', 'fields' => ['iid' => 'Ungültige Interface-ID.']], 422);
        }

        return [
            'default_ipv6_interface' => 'eth0',
            'interfaces' => [['name' => 'eth0', 'ipv6' => [
                ['address' => self::IPV6, 'prefix_len' => 64, 'flags' => ['stable'], 'usable' => true],
                ['address' => self::PREFIX.':5d1e:83a0:2b7c:91f4', 'prefix_len' => 64, 'flags' => ['temporary'], 'usable' => false],
            ]]],
            'preview' => $iid !== '' ? self::withPrefix($iid) : '',
        ];
    }

    /** "::5054:ff:fe3c:a160" → the address in the LAN prefix */
    private static function withPrefix(string $iid): string
    {
        $groups = explode(':', ltrim($iid, ':'));

        return count($groups) === 4 ? self::PREFIX.':'.implode(':', $groups) : self::PREFIX.'::'.implode(':', $groups);
    }

    /** @return array{0: int, 1: int} last and next check (every 5 minutes) */
    private static function checks(): array
    {
        $now = self::agoTs(0);
        $last = intdiv($now, 300) * 300 + 3;
        $last = $last > $now ? $last - 300 : $last;

        return [$last * 1000, ($last + 300) * 1000];
    }

    // --- accounts and entries ----------------------------------------------------------------

    /** @return array<string, mixed> */
    private function account(int $id): array
    {
        $a = self::ACCOUNTS[$id];

        return [
            'id' => $id, 'name' => $a['name'], 'provider' => $a['provider'], 'config' => $a['config'],
            'secrets' => array_fill_keys($a['secrets'], ['set' => true]),
            'state' => 'ok', 'state_message' => '', 'state_at' => 0,
            'entries' => count(array_filter(self::ENTRIES, fn ($e) => $e[1] === $id)),
            'created_at' => self::ms($a['age']), 'updated_at' => self::ms($a['age']),
        ];
    }

    /** @return list<array<string, mixed>> */
    private function entries(string $state, string $account): array
    {
        $out = [];
        foreach (array_keys(self::ENTRIES) as $id) {
            $e = $this->entry($id);
            if (($state === '' || $e['state'] === $state) && ($account === '' || (string) $e['account_id'] === $account)) {
                $out[] = $e;
            }
        }

        return $out;
    }

    /** @return array<string, mixed> */
    private function entry(int $id): array
    {
        [$host, $account, $version, $mode, $iid, $options, $enabled] = self::ENTRIES[$id];
        $ipv6 = $version === 'ipv4' ? '' : ($mode === 'prefix' ? self::withPrefix($iid) : self::IPV6);
        $updates = array_values(array_filter($this->history(), fn ($h) => $h['entry_id'] === $id && $h['result'] === 'ok'));
        $last = (int) ($updates[0]['at'] ?? 0);
        $created = self::ms(self::INSTALLED - 3600 - $id * 240);

        return [
            'id' => $id, 'hostname' => $host, 'account_id' => $account, 'provider' => self::ACCOUNTS[$account]['provider'],
            'ip_version' => $version, 'ipv6_mode' => $mode, 'ipv6_iid' => $iid, 'options' => (object) $options, 'enabled' => $enabled,
            'state' => $enabled ? 'ok' : 'disabled', 'block_reason' => '',
            'target' => ['ipv4' => self::IPV4, 'ipv6' => $ipv6],
            'last_ipv4' => (string) ($updates[0]['new_ip'] ?? ''), 'last_ipv6' => $enabled ? $ipv6 : '',
            'last_update_at' => $last, 'last_attempt_at' => $last, 'next_attempt_at' => 0, 'fail_count' => 0, 'last_error' => '',
            'created_at' => $created, 'updated_at' => $enabled ? $created : self::ms(self::DISABLED_AGO),
        ];
    }

    // --- history ---------------------------------------------------------------------------

    /** @param  array<string, mixed>  $query */
    private function historyPage(array $query): array
    {
        $limit = max(1, min(200, (int) ($query['limit'] ?? 50)));
        $before = (int) ($query['before'] ?? 0);
        $items = array_values(array_filter($this->history(), fn ($h) => ($before <= 0 || $h['id'] < $before)
            && (($query['entry_id'] ?? '') === '' || $h['entry_id'] === (int) $query['entry_id'])
            && (($query['kind'] ?? '') === '' || $h['kind'] === $query['kind'])
            && (($query['result'] ?? '') === '' || $h['result'] === $query['result'])));
        $page = array_slice($items, 0, $limit);

        return ['items' => $page, 'next_before' => count($items) > $limit ? (int) end($page)['id'] : 0];
    }

    private function lastChange(): int
    {
        foreach ($this->history() as $h) {
            if ($h['kind'] === 'ip_change' && $h['family'] === 'ipv4') {
                return $h['at'];
            }
        }

        return self::ms(self::INSTALLED);
    }

    /**
     * Since the installation: the first detection, the entries' first updates, then a new IPv4
     * from the provider every 3 to 5 days (each followed by the updates of the five active
     * names), one provider outage at deSEC with its retry, one update by hand and a night the
     * FRITZ!Box did not answer. Ids rise with time; newest first.
     *
     * @return list<array<string, mixed>>
     */
    private function history(): array
    {
        // built once per request; a long-running worker builds it again as time moves on
        if ($this->history !== null && abs($this->history[0] - self::agoTs(0)) < 30) {
            return $this->history[1];
        }
        $rng = self::rng('dyndns.history');
        $events = [];
        $item = fn (int $ago, string $kind, array $extra) => ['ago' => $ago, 'kind' => $kind] + $extra + [
            'entry_id' => 0, 'hostname' => '', 'provider' => '', 'family' => 'ipv4', 'old_ip' => '', 'new_ip' => '',
            'trigger' => '', 'result' => 'ok', 'code' => '', 'message' => '', 'duration_ms' => 0,
        ];
        $update = function (int $ago, int $id, string $old, string $new, string $trigger, string $result = 'ok', string $code = 'good', string $message = 'Aktualisiert.') use ($item, $rng) {
            $e = self::ENTRIES[$id];

            return $item($ago, 'update', ['entry_id' => $id, 'hostname' => $e[0], 'provider' => self::ACCOUNTS[$e[1]]['provider'], 'family' => $e[2],
                'old_ip' => $old, 'new_ip' => $new, 'trigger' => $trigger, 'result' => $result, 'code' => $code, 'message' => $message,
                'duration_ms' => $rng->getInt(160, 920)]);
        };

        // the IPv4 addresses the line had, oldest first, ending with today's
        $changes = [];
        for ($ago = 20 * 3600 + 740; $ago < self::INSTALLED - 2 * 86400; $ago += $rng->getInt(3 * 86400, 5 * 86400) + $rng->getInt(-5400, 5400)) {
            $changes[] = $ago;
        }
        $ips = [self::IPV4];
        while (count($ips) <= count($changes)) {
            $ip = '198.51.100.'.$rng->getInt(2, 250);
            if (! in_array($ip, $ips, true)) {
                $ips[] = $ip;
            }
        }
        $first = end($ips);

        // installation: first detection and the first update of every name
        $events[] = $item(self::INSTALLED, 'ip_change', ['new_ip' => $first, 'message' => 'Erstmals erkannt.']);
        $events[] = $item(self::INSTALLED - 1, 'ip_change', ['family' => 'ipv6_prefix', 'new_ip' => self::PREFIX64, 'message' => 'Erstmals erkannt.']);
        $events[] = $item(self::INSTALLED - 2, 'ip_change', ['family' => 'ipv6', 'new_ip' => self::IPV6, 'message' => 'Erstmals erkannt.']);
        foreach (array_keys(self::ENTRIES) as $id) {
            $events[] = $update(self::INSTALLED - 3600 - $id * 240 - 9, $id, '', $first, 'change');
        }

        foreach ($changes as $i => $ago) {
            $old = $ips[$i + 1];
            $new = $ips[$i];
            $events[] = $item($ago, 'ip_change', ['old_ip' => $old, 'new_ip' => $new, 'message' => 'Neue IPv4-Adresse.']);
            // the DuckDNS name took part until it was switched off
            $active = array_keys(array_filter(self::ENTRIES, fn ($e) => $e[6] || $ago > self::DISABLED_AGO));
            foreach ($active as $n => $id) {
                $at = $ago - 2 - $n * 2;
                if ($i === 3 && $id === 5) {
                    // deSEC had a short outage: error, then the retry two minutes later
                    $events[] = $update($at, $id, $old, $new, 'change', 'error', 'http_502', 'Störung beim Anbieter (HTTP 502).');
                    $events[] = $update($at - 124, $id, $old, $new, 'retry');

                    continue;
                }
                $events[] = $update($at, $id, $old, $new, 'change');
            }
        }

        // an update by hand after the NAS got a new network card, a night without detection
        $events[] = $update(46 * 3600 + 1260, 3, '', $ips[1], 'manual', 'ok', 'nochg', 'Unverändert (der Anbieter hatte die Adresse schon).');
        if (count($changes) > 4) {
            $events[] = $item($changes[4] + 9 * 3600, 'detect_failed', ['result' => 'error',
                'message' => 'Keine Quelle hat eine IPv4-Adresse geliefert. Nächster Versuch bei der nächsten Prüfung.']);
        }

        usort($events, fn ($a, $b) => $b['ago'] <=> $a['ago']);
        $out = [];
        foreach ($events as $n => $e) {
            $ago = $e['ago'];
            unset($e['ago']);
            $out[] = ['id' => 1201 + $n, 'at' => self::ms($ago)] + $e;
        }

        $this->history = [self::agoTs(0), array_reverse($out)];

        return $this->history[1];
    }

    // --- settings and providers ----------------------------------------------------------------

    /** @return array<string, mixed> */
    private static function settings(): array
    {
        return [
            'check_interval_minutes' => 5, 'force_update_days' => 7, 'max_updates_per_day' => 48, 'dns_verify' => true, 'history_days' => 90,
            'ipv4_sources' => ['fritzbox', 'http'], 'ipv6_sources' => ['interface', 'http'],
            'ipv4_services' => self::SOURCES_V4, 'ipv6_services' => self::SOURCES_V6, 'ipv6_interface' => '',
            'fritzbox' => ['url' => 'http://192.168.10.1:49000', 'mode' => 'tr064', 'username' => 'pk95-dyndns', 'password' => ['set' => true]],
        ];
    }

    /**
     * @param  array<string, mixed>  $new
     * @param  array<string, mixed>  $old
     * @return array<string, mixed>
     */
    private static function fritzbox(array $new, array $old): array
    {
        $set = array_key_exists('password', $new) ? $new['password'] !== null : $old['password']['set'];

        return ['url' => (string) ($new['url'] ?? $old['url']), 'mode' => (string) ($new['mode'] ?? $old['mode']),
            'username' => (string) ($new['username'] ?? $old['username']), 'password' => ['set' => $set]];
    }

    /** @return list<array<string, mixed>> GET /api/providers of PK95 DynDNS 1.0.0, in its order */
    private static function providers(): array
    {
        $both = ['ipv4', 'ipv6'];
        $all = ['ipv4', 'ipv6', 'both'];
        $user = fn (string $label, string $help, bool $required) => ['key' => 'username', 'label' => $label, 'type' => 'string', 'required' => $required] + ($help !== '' ? ['help' => $help] : []);
        $pass = fn (string $label, string $help = '') => ['key' => 'password', 'label' => $label, 'type' => 'string', 'secret' => true, 'required' => true] + ($help !== '' ? ['help' => $help] : []);
        $secret = fn (string $key, string $label, array $extra = []) => ['key' => $key, 'label' => $label, 'type' => 'string', 'secret' => true, 'required' => true] + $extra;
        $p = fn (string $id, string $name, array $extra) => $extra + ['id' => $id, 'name' => $name, 'families' => $both, 'ip_versions' => $all, 'combined' => true,
            'can_create' => false, 'can_test' => false, 'max_entries' => 0, 'hostname_suffix' => '', 'help' => '', 'docs_url' => '', 'account_fields' => [], 'entry_fields' => []];
        $zone = ['key' => 'zone', 'label' => 'Zone', 'type' => 'string', 'required' => false, 'help' => 'Leer lassen, um die Zone aus dem Hostnamen zu ermitteln.'];
        $create = ['key' => 'create_missing', 'label' => 'Eintrag anlegen, falls er fehlt', 'type' => 'bool', 'required' => false, 'default' => false];

        return [
            $p('spdyn', 'spDYN / SPDNS (Securepoint)', ['help' => 'Mit Update-Token: Benutzername leer lassen (der Hostname wird verwendet) und den Token als Passwort eintragen.',
                'docs_url' => 'https://wiki.securepoint.de/SPDyn',
                'account_fields' => [$user('Benutzername', 'Leer = Hostname (bei Anmeldung mit Update-Token).', false), $pass('Passwort oder Update-Token')]]),
            $p('cloudflare', 'Cloudflare', ['combined' => false, 'can_create' => true, 'can_test' => true,
                'help' => 'API-Token mit der Berechtigung „Zone → DNS → Bearbeiten“ für die betroffene Zone.', 'docs_url' => 'https://developers.cloudflare.com/api/',
                'account_fields' => [$secret('token', 'API-Token')],
                'entry_fields' => [$zone,
                    ['key' => 'ttl', 'label' => 'TTL', 'type' => 'int', 'required' => false, 'default' => 0, 'min' => 0, 'max' => 86400, 'help' => '0 = unverändert, 1 = automatisch, sonst 60 bis 86400 Sekunden.'],
                    ['key' => 'proxied', 'label' => 'Über Cloudflare leiten', 'type' => 'select', 'required' => false, 'default' => 'keep',
                        'options' => [['value' => 'keep', 'label' => 'Unverändert'], ['value' => 'on', 'label' => 'Ja'], ['value' => 'off', 'label' => 'Nein']]],
                    $create]]),
            $p('ipv64', 'IPv64.net', ['help' => 'Den DynDNS-Update-Key findet man im IPv64-Konto unter „DynDNS Updater“.', 'docs_url' => 'https://ipv64.net/dyndns_updater_api',
                'account_fields' => [$secret('key', 'DynDNS-Update-Key')]]),
            $p('duckdns', 'DuckDNS', ['ip_versions' => ['ipv4', 'both'], 'hostname_suffix' => '.duckdns.org',
                'help' => 'Hostname vollständig angeben, z. B. beispiel.duckdns.org.', 'docs_url' => 'https://www.duckdns.org/spec.jsp',
                'account_fields' => [$secret('token', 'Token')]]),
            $p('desec', 'deSEC', ['help' => 'Token mit DynDNS-Berechtigung aus dem deSEC-Konto.', 'docs_url' => 'https://desec.readthedocs.io/en/latest/dyndns/update-api.html',
                'account_fields' => [$user('Benutzername', 'Leer = Hostname.', false), $secret('token', 'Token')]]),
            $p('hetzner', 'Hetzner DNS', ['combined' => false, 'can_create' => true, 'can_test' => true,
                'help' => 'API-Token (Lesen & Schreiben) aus dem Projekt der Hetzner Console, in dem die Zone liegt.', 'docs_url' => 'https://docs.hetzner.cloud/reference/cloud#zones',
                'account_fields' => [$secret('token', 'API-Token')],
                'entry_fields' => [$zone,
                    ['key' => 'ttl', 'label' => 'TTL beim Anlegen', 'type' => 'int', 'required' => false, 'default' => 0, 'min' => 0, 'max' => 86400, 'help' => '0 = Standard der Zone. Gilt nur für neu angelegte Einträge.'],
                    $create]]),
            $p('ionos', 'IONOS', ['can_test' => true, 'max_entries' => 1,
                'help' => 'API-Schlüssel im Format „Präfix.Geheimnis“ aus dem IONOS-Entwicklerportal. Pro Schlüssel ist eine DynDNS-Konfiguration möglich: für jeden Hostnamen ein eigenes Konto anlegen.',
                'docs_url' => 'https://developer.hosting.ionos.de/docs/dns',
                'account_fields' => [$secret('api_key', 'API-Schlüssel', ['placeholder' => 'präfix.geheimnis'])]]),
            $p('strato', 'Strato', ['help' => 'DynDNS muss im Strato-Kundenlogin für die Domain aktiviert sein.',
                'docs_url' => 'https://www.strato.de/faq/domains/so-einfach-richten-sie-dyndns-fuer-ihre-domains-ein/',
                'account_fields' => [$user('Benutzername (Domain)', 'Die Domain, z. B. example.com.', true), $pass('DynDNS-Passwort')]]),
            $p('dynu', 'Dynu', ['docs_url' => 'https://www.dynu.com/DynamicDNS/IP-Update-Protocol',
                'account_fields' => [$user('Benutzername', '', true), $pass('Passwort', 'Kontopasswort oder das IP-Update-Passwort.')]]),
            $p('noip', 'No-IP', ['help' => 'Kostenlose Hostnamen müssen bei No-IP alle 30 Tage bestätigt werden.', 'docs_url' => 'https://www.noip.com/integrate/request',
                'account_fields' => [$user('Benutzername', 'Benutzername oder DDNS-Key-Benutzer.', true), $pass('Passwort', 'Passwort oder DDNS-Key-Passwort.')]]),
            $p('allinkl', 'all-inkl (KAS)', ['help' => 'Den DDNS-Benutzer legt man im KAS unter „Tools → DDNS-Einstellungen“ an.',
                'docs_url' => 'https://all-inkl.com/wichtig/anleitungen/kas/tools/ddns-einstellungen/',
                'account_fields' => [$user('DDNS-Benutzer', '', true), $pass('Passwort')]]),
            $p('dyndns2', 'Generisch (DynDNS2)', ['help' => 'Für Anbieter mit dem verbreiteten DynDNS2-Protokoll (/nic/update).',
                'account_fields' => [
                    ['key' => 'server', 'label' => 'Update-Adresse', 'type' => 'url', 'required' => true, 'placeholder' => 'https://dyndns.example.com/nic/update',
                        'help' => 'Vollständige Adresse inklusive /nic/update.'],
                    $user('Benutzername', '', true), $pass('Passwort oder Token'),
                    ['key' => 'ipv6_param', 'label' => 'IPv6-Übergabe', 'type' => 'select', 'required' => false, 'default' => 'combined', 'options' => [
                        ['value' => 'combined', 'label' => 'myip=IPv4,IPv6'], ['value' => 'myipv6', 'label' => 'myip und myipv6'],
                        ['value' => 'myip6', 'label' => 'myip und myip6'], ['value' => 'separate', 'label' => 'Getrennte Anfragen']]],
                ]]),
            $p('url', 'Generisch (URL)', ['help' => 'Ruft eine beliebige Adresse auf. Platzhalter: {hostname}, {ipv4}, {ipv6}, {username}, {password}.',
                'account_fields' => [
                    ['key' => 'url', 'label' => 'Adresse', 'type' => 'url', 'secret' => true, 'required' => true,
                        'placeholder' => 'https://dyndns.example.com/update?host={hostname}&ip={ipv4}&ip6={ipv6}'],
                    ['key' => 'method', 'label' => 'Methode', 'type' => 'select', 'required' => false, 'default' => 'GET',
                        'options' => [['value' => 'GET', 'label' => 'GET'], ['value' => 'POST', 'label' => 'POST']]],
                    ['key' => 'body', 'label' => 'Inhalt (POST)', 'type' => 'text', 'secret' => true, 'required' => false],
                    ['key' => 'content_type', 'label' => 'Content-Type (POST)', 'type' => 'string', 'required' => false, 'placeholder' => 'application/json'],
                    ['key' => 'username', 'label' => 'Benutzername', 'type' => 'string', 'required' => false, 'help' => 'Für {username}; mit Passwort auch als Basic-Auth.'],
                    ['key' => 'password', 'label' => 'Passwort', 'type' => 'string', 'secret' => true, 'required' => false],
                    ['key' => 'success_pattern', 'label' => 'Erfolg, wenn die Antwort passt (regulärer Ausdruck)', 'type' => 'regex', 'required' => false,
                        'help' => 'Leer = jede Antwort mit Status 2xx gilt als Erfolg.'],
                ]]),
        ];
    }

    /** Unix milliseconds of now minus the given seconds. */
    private static function ms(int $seconds): int
    {
        return self::agoTs($seconds) * 1000;
    }
}
