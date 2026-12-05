<?php

namespace App\Demo\Apps;

use App\Http\Support\Format;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Http;
use Random\Randomizer;

/**
 * PK95 DNS of the Muster GmbH in demo mode (pk95dns docs/api.md, version 1.4.0): network-wide
 * filter for ~35 employees in 192.168.10.0/24, a local zone muster.internal, records Core created
 * for the deployed apps, the AD realm forwarded to PK95 AD, a country filter (CN, RU, KP, IR).
 *
 * Statistics come from one function per hour (office hours on weekdays, quiet nights and
 * weekends), so every range, total and chart agrees and stays the same between page loads.
 * The query log is endless: entry N has its own fixed content and time (every 850 ms).
 */
class DnsDemo extends DemoApp
{
    public const VERSION = '1.4.0';

    /** first query log id at this moment (ms); entry N is GAP_MS later than N−1 */
    private const EPOCH_MS = 1_700_000_000_000;

    private const GAP_MS = 850;

    /** how many log ids a filtered page may look through */
    private const SCAN = 9000;

    private const QUAD9 = 'https://dns.quad9.net/dns-query';

    private const CLOUDFLARE = 'https://cloudflare-dns.com/dns-query';

    private const AD_UPSTREAM = '127.0.0.1:5300';

    private const PROXY_IP = '192.168.10.5';

    /** seconds since drucker-eg (down in PK95 Uptime) last asked */
    private const PRINTER_DOWN = 3 * 3600 + 14 * 60;

    /** ip → [reverse-DNS host name, share of the queries, share blocked, kind] */
    private const DEVICES = [
        '192.168.10.114' => ['mac-becker.fritz.box', 13.0, 0.11, 'pc'],
        '192.168.10.101' => ['nb-schmidt.fritz.box', 9.0, 0.16, 'pc'],
        '192.168.10.103' => ['nb-wagner.fritz.box', 8.0, 0.19, 'pc'],
        '192.168.10.102' => ['nb-weber.fritz.box', 7.5, 0.21, 'pc'],
        '192.168.10.104' => ['nb-hoffmann.fritz.box', 7.0, 0.13, 'pc'],
        '192.168.10.105' => ['nb-koch.fritz.box', 6.5, 0.14, 'pc'],
        '192.168.10.110' => ['pc-empfang.fritz.box', 5.5, 0.23, 'pc'],
        '192.168.10.113' => ['pc-technik1.fritz.box', 5.5, 0.12, 'pc'],
        '192.168.10.111' => ['pc-buchhaltung1.fritz.box', 5.0, 0.15, 'pc'],
        '192.168.10.112' => ['pc-buchhaltung2.fritz.box', 4.5, 0.16, 'pc'],
        '192.168.10.150' => ['iphone-schmidt.fritz.box', 4.5, 0.27, 'phone'],
        '192.168.10.151' => ['iphone-weber.fritz.box', 4.0, 0.31, 'phone'],
        '192.168.10.153' => ['iphone-wagner.fritz.box', 3.5, 0.26, 'phone'],
        '192.168.10.152' => ['pixel-becker.fritz.box', 3.0, 0.24, 'phone'],
        '192.168.10.60' => ['homeassistant.fritz.box', 4.0, 0.07, 'iot'],
        '192.168.10.10' => ['srv-dc01.fritz.box', 3.5, 0.02, 'server'],
        '192.168.10.51' => ['nextcloud.fritz.box', 2.5, 0.01, 'server'],
        '192.168.10.12' => ['srv-file01.fritz.box', 1.8, 0.01, 'server'],
        '192.168.10.20' => ['nas01.fritz.box', 1.6, 0.03, 'server'],
        '192.168.10.2' => ['pve1.fritz.box', 1.4, 0.0, 'server'],
        '192.168.10.3' => ['pve2.fritz.box', 1.2, 0.0, 'server'],
        '192.168.10.53' => ['gitea.fritz.box', 0.9, 0.0, 'server'],
        '192.168.10.55' => ['paperless.fritz.box', 0.8, 0.01, 'server'],
        '192.168.10.41' => ['drucker-og.fritz.box', 0.5, 0.04, 'iot'],
        '192.168.10.40' => ['drucker-eg.fritz.box', 0.2, 0.04, 'iot'],
    ];

    /** device kind → letter in the "kinds" of the domains below */
    private const KIND = ['pc' => 'c', 'phone' => 'm', 'server' => 's', 'iot' => 'i'];

    /**
     * Names that are answered: [name, weight, country, IPv4 answer, IPv6 answer, kinds, via].
     * via: '' upstream, 'record'/'zone' own entries, 'ad' forwarded to PK95 AD, 'allow' an allow list.
     */
    private const ALLOWED = [
        ['outlook.office365.com', 62, 'IE', '52.97.183.146, 52.97.201.226', '2603:1026:c0b::2', 'cm', ''],
        ['login.microsoftonline.com', 48, 'IE', '20.190.159.68, 40.126.31.69', '2603:1026:3000:c0::5', 'cm', ''],
        ['teams.microsoft.com', 41, 'NL', '52.113.194.132', '', 'cm', ''],
        ['www.google.com', 36, 'DE', '142.250.185.68', '2a00:1450:4001:829::2004', 'cm', ''],
        ['nextcloud.muster.example', 33, '', self::PROXY_IP, '', 'cm', 'record'],
        ['ad.muster.example', 28, '', '192.168.10.10', '', 'cs', 'ad'],
        ['graph.microsoft.com', 24, 'IE', '20.190.160.20', '', 'cm', ''],
        ['api.datev.de', 21, 'DE', '193.27.50.164', '', 'c', ''],
        ['clients4.google.com', 18, 'DE', '142.250.186.142', '2a00:1450:4001:80b::200e', 'cm', ''],
        ['portal.office.com', 16, 'NL', '52.109.76.240', '', 'c', ''],
        ['update.googleapis.com', 15, 'DE', '172.217.16.195', '', 'c', ''],
        ['ocsp.digicert.com', 14, 'US', '192.229.211.108', '', 'cs', ''],
        ['fonts.gstatic.com', 13, 'DE', '142.250.185.99', '', 'cm', ''],
        ['git.muster.example', 12, '', self::PROXY_IP, '', 'cs', 'record'],
        ['web.whatsapp.com', 11, 'DE', '157.240.0.53', '', 'cm', ''],
        ['www.youtube.com', 11, 'DE', '142.250.181.238', '2a00:1450:4001:81c::200e', 'cm', ''],
        ['wiki.muster.example', 10, '', self::PROXY_IP, '', 'c', 'record'],
        ['gateway.icloud.com', 10, 'US', '17.248.211.67', '', 'm', ''],
        ['de.wikipedia.org', 9, 'NL', '185.15.59.224', '2a02:ec80:300:ed1a::1', 'cm', ''],
        ['www.amazon.de', 9, 'IE', '52.95.115.255', '', 'cm', ''],
        ['deb.debian.org', 8, 'US', '151.101.38.132', '', 's', ''],
        ['download.proxmox.com', 7, 'AT', '212.224.123.70', '', 's', ''],
        ['vault.muster.example', 7, '', self::PROXY_IP, '', 'cm', 'record'],
        ['_ldap._tcp.dc._msdcs.ad.muster.example', 6, '', 'SRV 0 100 389 srv-dc01.ad.muster.example', '', 'c', 'ad'],
        ['api.github.com', 6, 'DE', '140.82.121.6', '', 'cs', ''],
        ['www.elster.de', 6, 'DE', '193.109.238.75', '', 'c', ''],
        ['paperless.muster.example', 6, '', self::PROXY_IP, '', 'c', 'record'],
        ['connectivitycheck.gstatic.com', 6, 'DE', '142.250.185.67', '', 'm', ''],
        ['nas01.muster.internal', 5, '', '192.168.10.20', '', 'cs', 'zone'],
        ['www.tagesschau.de', 5, 'DE', '23.62.226.181', '', 'cm', ''],
        ['mtalk.google.com', 4, 'DE', '142.250.102.188', '', 'm', ''],
        ['services.home-assistant.io', 4, 'US', '104.26.4.238', '', 'i', ''],
        ['de.pool.ntp.org', 4, 'DE', '178.63.9.212', '', 'is', ''],
        ['api.spotify.com', 4, 'US', '35.186.224.25', '', 'm', ''],
        ['www.googleadservices.com', 3, 'DE', '142.250.186.66', '', 'cm', 'allow'],
        ['drucker-og.muster.internal', 2, '', '192.168.10.41', '', 'c', 'zone'],
    ];

    /**
     * Names that are blocked: [name, weight, reason, list id or service id, rule, country, kinds].
     */
    private const BLOCKED = [
        ['self.events.data.microsoft.com', 40, 'list', 2, '||data.microsoft.com^', 'US', 'c'],
        ['settings-win.data.microsoft.com', 26, 'custom', 0, '||settings-win.data.microsoft.com^', 'US', 'c'],
        ['app-measurement.com', 24, 'list', 1, '||app-measurement.com^', 'US', 'm'],
        ['www.googletagmanager.com', 22, 'list', 1, '||googletagmanager.com^', 'DE', 'cm'],
        ['googleads.g.doubleclick.net', 19, 'list', 1, '||doubleclick.net^', 'DE', 'cm'],
        ['mobile.events.data.microsoft.com', 17, 'list', 2, '||data.microsoft.com^', 'IE', 'cm'],
        ['www.google-analytics.com', 15, 'list', 1, '||google-analytics.com^', 'DE', 'cm'],
        ['incoming.telemetry.mozilla.org', 12, 'list', 2, '||telemetry.mozilla.org^', 'US', 'c'],
        ['connect.facebook.net', 11, 'list', 1, '||connect.facebook.net^', 'DE', 'cm'],
        ['metrics.icloud.com', 10, 'list', 2, '||metrics.icloud.com^', 'US', 'm'],
        ['pagead2.googlesyndication.com', 9, 'list', 1, '||googlesyndication.com^', 'DE', 'cm'],
        ['browser.events.data.msn.com', 8, 'list', 2, '||events.data.msn.com^', 'US', 'c'],
        ['bat.bing.com', 7, 'list', 1, '||bat.bing.com^', 'US', 'c'],
        ['px.ads.linkedin.com', 6, 'list', 1, '||ads.linkedin.com^', 'US', 'cm'],
        ['c.amazon-adsystem.com', 6, 'list', 1, '||amazon-adsystem.com^', 'US', 'cm'],
        ['www.tiktok.com', 5, 'service', 'tiktok', '||tiktok.com^', 'DE', 'm'],
        ['sb.scorecardresearch.com', 5, 'list', 1, '||scorecardresearch.com^', 'US', 'cm'],
        ['api.mixpanel.com', 4, 'list', 2, '||mixpanel.com^', 'US', 'm'],
        ['www.temu.com', 4, 'service', 'temu', '||temu.com^', 'US', 'cm'],
        ['api.segment.io', 3, 'list', 2, '||segment.io^', 'US', 'ci'],
        ['analytics.tiktok.com', 3, 'service', 'tiktok', '||tiktok.com^', 'SG', 'm'],
        ['vortex.data.microsoft.com', 3, 'custom', 0, '||vortex.data.microsoft.com^', 'US', 'cs'],
        ['de.shein.com', 2, 'service', 'shein', '||shein.com^', 'US', 'm'],
        ['cdn-telemetry.example-updater.top', 2, 'list', 3, '||example-updater.top^', 'RU', 'c'],
        ['dhl-zustellung-paket.info', 1, 'list', 4, '||dhl-zustellung-paket.info^', 'NL', 'cm'],
    ];

    /** answered, but every address is in a blocked country: [name, country, kinds] */
    private const COUNTRY_BLOCKED = [
        ['www.aliyun.com', 'CN', 'c'],
        ['hm.baidu.com', 'CN', 'cm'],
        ['yandex.ru', 'RU', 'c'],
    ];

    /** list id → [name, url, kind, enabled, rules, updated (minutes ago)] */
    private const LISTS = [
        1 => ['AdGuard DNS filter', 'https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt', 'block', true, 71482, 197],
        2 => ['HaGeZi Multi Normal', 'https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/multi.txt', 'block', true, 248316, 197],
        3 => ['HaGeZi Threat Intelligence Feeds', 'https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/tif.txt', 'block', true, 612047, 196],
        4 => ['Phishing Army', 'https://phishing.army/download/phishing_army_blocklist.txt', 'block', true, 151302, 196],
        5 => ['OISD Big', 'https://big.oisd.nl/', 'block', false, 0, 0],
        6 => ['HaGeZi Allowlist Referral', 'https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/whitelist-referral.txt', 'allow', true, 2184, 197],
    ];

    /** globally blocked services */
    private const BLOCKED_SERVICES = ['tiktok', 'temu', 'shein', 'aliexpress', 'deepseek', 'roblox', '9gag', 'tinder'];

    /** [id, name, group] as built into PK95 DNS (internal/filter/services.go) */
    private const SERVICES = [
        ['facebook', 'Facebook', 'social'], ['instagram', 'Instagram', 'social'], ['tiktok', 'TikTok', 'social'],
        ['twitter', 'X (Twitter)', 'social'], ['snapchat', 'Snapchat', 'social'], ['pinterest', 'Pinterest', 'social'],
        ['reddit', 'Reddit', 'social'], ['linkedin', 'LinkedIn', 'social'], ['tumblr', 'Tumblr', 'social'],
        ['threads', 'Threads', 'social'], ['bluesky', 'Bluesky', 'social'], ['vk', 'VK', 'social'],
        ['whatsapp', 'WhatsApp', 'messenger'], ['telegram', 'Telegram', 'messenger'], ['signal', 'Signal', 'messenger'],
        ['discord', 'Discord', 'messenger'], ['skype', 'Skype', 'messenger'], ['viber', 'Viber', 'messenger'],
        ['wechat', 'WeChat', 'messenger'],
        ['youtube', 'YouTube', 'video'], ['netflix', 'Netflix', 'video'], ['twitch', 'Twitch', 'video'],
        ['disneyplus', 'Disney+', 'video'], ['primevideo', 'Prime Video', 'video'], ['vimeo', 'Vimeo', 'video'],
        ['dailymotion', 'Dailymotion', 'video'],
        ['spotify', 'Spotify', 'music'], ['deezer', 'Deezer', 'music'], ['soundcloud', 'SoundCloud', 'music'],
        ['steam', 'Steam', 'gaming'], ['epicgames', 'Epic Games', 'gaming'], ['roblox', 'Roblox', 'gaming'],
        ['minecraft', 'Minecraft', 'gaming'], ['playstation', 'PlayStation Network', 'gaming'], ['xboxlive', 'Xbox Live', 'gaming'],
        ['battlenet', 'Battle.net', 'gaming'], ['riotgames', 'Riot Games', 'gaming'], ['ea', 'EA', 'gaming'],
        ['amazon', 'Amazon', 'shopping'], ['ebay', 'eBay', 'shopping'], ['temu', 'Temu', 'shopping'],
        ['aliexpress', 'AliExpress', 'shopping'], ['shein', 'SHEIN', 'shopping'],
        ['chatgpt', 'ChatGPT', 'ai'], ['claude', 'Claude', 'ai'], ['gemini', 'Google Gemini', 'ai'],
        ['copilot', 'Microsoft Copilot', 'ai'], ['perplexity', 'Perplexity', 'ai'], ['mistral', 'Mistral AI', 'ai'],
        ['deepseek', 'DeepSeek', 'ai'],
        ['tinder', 'Tinder', 'other'], ['9gag', '9GAG', 'other'],
    ];

    /** configured clients: id → [name, ids, own settings (null: global), own services (null: global), created (days ago)] */
    private const CLIENTS = [
        1 => ['PC-EMPFANG', ['192.168.10.110'], ['filter' => true, 'safesearch' => true],
            ['tiktok', 'instagram', 'facebook', 'netflix', 'twitch', 'steam', 'epicgames', 'roblox', 'temu', 'shein'], 41],
        2 => ['Buchhaltung', ['192.168.10.111', '192.168.10.112'], null,
            ['tiktok', 'temu', 'shein', 'aliexpress', 'deepseek', 'roblox', '9gag', 'tinder', 'netflix', 'twitch', 'steam', 'primevideo'], 38],
        3 => ['Proxmox-Hosts', ['192.168.10.2', '192.168.10.3'], ['filter' => false, 'safesearch' => false], null, 52],
    ];

    /** country → [share of the answers %, share of the list-blocked queries %, clients (max)] */
    private const COUNTRIES = [
        'DE' => [38.0, 14.0, 31], 'US' => [26.5, 49.0, 30], 'IE' => [9.4, 7.5, 27], 'NL' => [7.1, 6.0, 26],
        'FR' => [3.2, 3.1, 19], 'GB' => [2.7, 2.4, 18], 'SE' => [1.5, 0.6, 12], 'CH' => [1.2, 0.3, 9],
        'FI' => [1.0, 0.2, 7], 'AT' => [0.9, 0.2, 8], 'BE' => [0.7, 0.3, 6], 'PL' => [0.6, 0.4, 5],
        'DK' => [0.45, 0.2, 5], 'SG' => [0.35, 2.1, 6], 'JP' => [0.25, 0.9, 4], 'CA' => [0.22, 0.8, 4],
        'IT' => [0.2, 0.3, 4], 'ES' => [0.18, 0.2, 3], 'CN' => [0.12, 3.6, 5], 'NO' => [0.08, 0.05, 3],
        'RU' => [0.06, 1.8, 3], 'AU' => [0.05, 0.1, 2], 'IN' => [0.05, 0.9, 2], 'BR' => [0.04, 0.5, 2],
    ];

    /** the country filter */
    private const GEO_BLOCKED = ['CN', 'IR', 'KP', 'RU'];

    /** queries per hour of a local day: always (servers, phones, IoT) and office work (weekdays) */
    private const NIGHT = [410, 380, 360, 350, 360, 390, 520, 700, 760, 760, 750, 740, 760, 750, 740, 740, 720, 690, 620, 560, 520, 490, 460, 430];

    private const WORK = [0, 0, 0, 0, 0, 0, 380, 1500, 4400, 5400, 5250, 5050, 3550, 4650, 5100, 4800, 3900, 2300, 900, 300, 150, 80, 40, 10];

    /** weekday (ISO) → share of the office work */
    private const WEEKDAY = [1 => 1.0, 2 => 1.04, 3 => 0.98, 4 => 1.02, 5 => 0.86, 6 => 0.18, 7 => 0.08];

    /** @var array<int, array{queries: float, blockedRate: float, cachedRate: float}> */
    private array $hours = [];

    public function manifest(): array
    {
        return [
            'id' => 'dns', 'name' => 'PK95 DNS', 'version' => self::VERSION, 'protocol' => 1, 'icon' => 'shield',
            'menu' => [
                ['key' => 'overview', 'label' => 'Übersicht', 'icon' => 'home'],
                ['key' => 'log', 'label' => 'Abfragen', 'icon' => 'list'],
                ['key' => 'lists', 'label' => 'Blocklisten', 'icon' => 'shield'],
                ['key' => 'rules', 'label' => 'Eigene Regeln', 'icon' => 'pencil'],
                ['key' => 'records', 'label' => 'DNS-Einträge', 'icon' => 'link'],
                ['key' => 'services', 'label' => 'Dienste', 'icon' => 'lock'],
                ['key' => 'countries', 'label' => 'Länder', 'icon' => 'globe'],
                ['key' => 'clients', 'label' => 'Clients', 'icon' => 'user'],
                ['key' => 'settings', 'label' => 'Einstellungen', 'icon' => 'cog'],
            ],
            'capabilities' => ['events', 'backup'],
            'events' => ['upstream.down', 'upstream.up', 'lists.update_failed', 'dns.listen_failed', 'dns.listen_ok'],
        ];
    }

    protected function get(string $path, array $query): mixed
    {
        return match ($path) {
            '/api/status' => $this->status(),
            '/api/stats' => $this->stats((int) ($query['hours'] ?? 24)),
            '/api/querylog' => $this->querylog($query),
            '/api/lists' => $this->lists(),
            '/api/lists/catalog' => self::catalog(),
            '/api/rules' => self::rules(self::RULES),
            '/api/check' => $this->check((string) ($query['name'] ?? ''), (string) ($query['type'] ?? 'A'), (string) ($query['client'] ?? '')),
            '/api/zones' => [$this->zone()],
            '/api/records' => $this->records($query),
            '/api/services' => self::services(self::BLOCKED_SERVICES),
            '/api/clients' => ['clients' => $this->clients(), 'recent' => $this->recent()],
            '/api/settings' => self::settings(),
            '/api/geo' => self::geo(),
            '/api/countries' => $this->countriesList((int) ($query['hours'] ?? 24)),
            default => null,
        };
    }

    protected function write(string $method, string $path, array $body): mixed
    {
        if ($method === 'DELETE') {
            return self::noContent();
        }
        if (preg_match('#^/api/lists(/\d+)?/refresh$#', $path)) {
            return Http::response(['ok' => true], 202);
        }
        if (preg_match('#^/api/(lists|records|zones|clients)/(\d+)$#', $path, $m) && $method === 'PUT') {
            return match ($m[1]) {
                'lists' => $this->listRow((int) $m[2], $body),
                'records' => ['id' => (int) $m[2], 'zone_id' => self::zoneOf((string) ($body['name'] ?? ''))] + $body + ['created_at' => self::ms(86400 * 30)],
                'zones' => ['id' => (int) $m[2]] + $body + ['serial' => self::serial(0), 'created_at' => self::ms(86400 * 60), 'record_count' => 14],
                default => ['id' => (int) $m[2]] + $body + ['created_at' => self::ms(86400 * 30)],
            };
        }

        return match ($method.' '.$path) {
            'POST /api/protection' => ! empty($body['enabled']) ? ['enabled' => true, 'paused_until' => 0]
                : ['enabled' => false, 'paused_until' => (int) ($body['minutes'] ?? 0) > 0 ? self::ms(-60 * (int) $body['minutes']) : 0],
            'PUT /api/rules' => self::rules((string) ($body['text'] ?? '')),
            'POST /api/rules/quick' => self::rules(self::quick((string) ($body['domain'] ?? ''), (string) ($body['action'] ?? ''))),
            'POST /api/lists' => self::created(['id' => 7] + $body + ['rule_count' => 0, 'updated_at' => 0, 'last_error' => '', 'updating' => (bool) ($body['enabled'] ?? true)]),
            'POST /api/records' => self::created(['id' => 140, 'zone_id' => self::zoneOf((string) ($body['name'] ?? ''))] + $body + ['created_at' => self::ms(0)]),
            'POST /api/zones' => self::created(['id' => 2] + $body + ['serial' => self::serial(0), 'created_at' => self::ms(0), 'record_count' => 0]),
            'PUT /api/services' => self::services(array_values((array) ($body['blocked'] ?? []))),
            'POST /api/clients' => self::created(['id' => 4] + $body + ['created_at' => self::ms(0)]),
            'PUT /api/settings' => array_merge(self::settings(), $body),
            'PUT /api/geo' => array_merge(self::geo(), array_intersect_key($body, array_flip(['mode', 'countries', 'resolve_blocked']))),
            'POST /api/upstreams/test' => ['results' => array_map(fn ($u) => ['upstream' => (string) $u, 'ok' => true,
                'ms' => round(self::rng('dns.test.'.$u)->getFloat(7, 24), 1), 'error' => ''], (array) ($body['upstreams'] ?? []))],
            default => ['ok' => true],
        };
    }

    // ---- status and statistics --------------------------------------------------------

    private function status(): array
    {
        $lists = array_filter(self::LISTS, fn ($l) => $l[3]);
        $rules = self::rules(self::RULES);
        $records = array_filter($this->allRecords(), fn ($r) => $r['enabled']);
        $since = $this->stats(168)['totals'];
        $forwarded = (int) round(($since['queries'] - $since['blocked'] - $since['cached']) * 1.31);

        return [
            'version' => self::VERSION, 'core_mode' => true, 'started_at' => self::ms(9 * 86400 + 4 * 3600 + 1260),
            'dns' => ['listen' => '0.0.0.0:53', 'udp' => true, 'tcp' => true, 'error' => ''],
            'protection' => ['enabled' => true, 'paused_until' => 0],
            'rules' => ['lists' => count($lists), 'list_rules' => array_sum(array_column($lists, 4)), 'custom_rules' => $rules['rule_count'],
                'rewrites' => count(array_filter($records, fn ($r) => in_array($r['type'], ['A', 'AAAA', 'CNAME'], true))),
                'zones' => 1, 'records' => count($records), 'services' => count(self::BLOCKED_SERVICES)],
            'cache' => ['enabled' => true, 'entries' => 6824, 'hits' => (int) round($since['cached'] * 1.31), 'misses' => $forwarded],
            'upstreams' => [
                ['address' => self::QUAD9, 'ok' => true, 'avg_ms' => 15.6, 'queries' => (int) round($forwarded * 0.58), 'failures' => 3, 'last_error' => ''],
                ['address' => self::CLOUDFLARE, 'ok' => true, 'avg_ms' => 11.9, 'queries' => (int) round($forwarded * 0.42), 'failures' => 1, 'last_error' => ''],
            ],
        ];
    }

    /**
     * Base values of one UTC hour (stable): queries of the whole hour, blocked and cached share.
     *
     * @return array{queries: float, blockedRate: float, cachedRate: float}
     */
    private function hour(int $start): array
    {
        if (isset($this->hours[$start])) {
            return $this->hours[$start];
        }
        $local = Format::fromMs($start * 1000);
        $h = $local->hour;
        $r = self::rng('dns.hour.'.$start);
        $work = self::WORK[$h] * self::WEEKDAY[$local->dayOfWeekIso];
        $queries = (self::NIGHT[$h] + $work) * $r->getFloat(0.9, 1.12);
        // at night phones and IoT talk home: more of it is tracking
        $blockedRate = ($work > 500 ? 0.148 : 0.172) + $r->getFloat(-0.012, 0.012);

        return $this->hours[$start] = ['queries' => $queries, 'blockedRate' => $blockedRate, 'cachedRate' => $r->getFloat(0.55, 0.64)];
    }

    /**
     * Queries, blocked and cached from $from to $to (seconds), summed over the UTC hours; the
     * running hour only up to now.
     *
     * @return array{queries: int, blocked: int, cached: int}
     */
    private function span(int $from, int $to): array
    {
        $now = Carbon::now()->getTimestamp();
        $q = $b = $c = 0.0;
        for ($t = intdiv($from, 3600) * 3600; $t < $to && $t <= $now; $t += 3600) {
            $hr = $this->hour($t);
            $part = min(1.0, max(0.0, ($now - $t) / 3600));
            $queries = $hr['queries'] * $part;
            $q += $queries;
            $b += $queries * $hr['blockedRate'];
            $c += $queries * (1 - $hr['blockedRate']) * $hr['cachedRate'];
        }

        return ['queries' => (int) round($q), 'blocked' => (int) round($b), 'cached' => (int) round($c)];
    }

    /**
     * @return list<array{t: int, queries: int, blocked: int, cached: int}>
     */
    private function series(int $hours): array
    {
        $now = Carbon::now()->getTimestamp();
        $points = [];
        if ($hours === 720) {
            $today = Carbon::now(Format::timezone())->startOfDay();
            for ($d = 29; $d >= 0; $d--) {
                $day = $today->copy()->subDays($d);
                $points[] = ['t' => $day->getTimestampMs()] + $this->span($day->getTimestamp(), $day->copy()->addDay()->getTimestamp());
            }

            return $points;
        }
        $current = intdiv($now, 3600) * 3600;
        for ($i = $hours - 1; $i >= 0; $i--) {
            $t = $current - $i * 3600;
            $points[] = ['t' => $t * 1000] + $this->span($t, $t + 3600);
        }

        return $points;
    }

    private function stats(int $hours): array
    {
        $hours = in_array($hours, [24, 168, 720], true) ? $hours : 24;
        $series = $this->series($hours);
        $q = array_sum(array_column($series, 'queries'));
        $b = array_sum(array_column($series, 'blocked'));
        $c = array_sum(array_column($series, 'cached'));
        $local = (int) round($q * 0.071);
        $safesearch = (int) round($q * 0.0016);
        $geo = $this->countryRows($hours, $q, $b, $local, $safesearch);
        $r = self::rng('dns.stats.'.$hours);
        $jitter = fn (string $key) => self::rng("dns.top.$hours.$key")->getFloat(0.9, 1.1);

        $allowed = [];
        $weight = array_sum(array_column(self::ALLOWED, 1));
        foreach (self::ALLOWED as [$name, $w]) {
            $allowed[] = ['name' => $name, 'count' => (int) round(($q - $b) * 0.62 * $w / $weight * $jitter($name))];
        }
        $blocked = [];
        $weight = array_sum(array_column(self::BLOCKED, 1));
        foreach (self::BLOCKED as [$name, $w]) {
            $blocked[] = ['name' => $name, 'count' => (int) round($b * 0.8 * $w / $weight * $jitter($name))];
        }
        $byCount = function (array $rows, string $key = 'count'): array {
            usort($rows, fn ($x, $y) => $y[$key] <=> $x[$key]);

            return array_slice(array_values($rows), 0, 20);
        };

        $clients = $this->clientCounts($hours, $q, $b);
        $forwarded = max(0, $q - $b - $c - $local - $safesearch);
        $countries = $geo['rows'];
        $rows = array_map(fn ($row) => ['code' => $row['code'], 'count' => $row['count'], 'list_blocked' => $row['list_blocked'], 'blocked' => $row['blocked'], 'removed' => $row['removed']], $countries);
        $allowedCountries = array_values(array_filter($rows, fn ($row) => $row['count'] - $row['blocked'] > 0));
        usort($allowedCountries, fn ($x, $y) => ($y['count'] - $y['blocked']) <=> ($x['count'] - $x['blocked']));
        $blockedCountries = array_values(array_filter($rows, fn ($row) => $row['list_blocked'] + $row['blocked'] > 0));
        usort($blockedCountries, fn ($x, $y) => ($y['list_blocked'] + $y['blocked']) <=> ($x['list_blocked'] + $x['blocked']));

        return [
            'hours' => $hours,
            'granularity' => $hours === 720 ? 'day' : 'hour',
            'totals' => [
                'queries' => $q, 'blocked' => $b, 'blocked_pct' => $q > 0 ? round($b / $q * 100, 1) : 0.0, 'cached' => $c,
                'safesearch' => $safesearch, 'services' => (int) round($b * 0.064), 'local' => $local,
                'avg_ms' => round($r->getFloat(6.1, 7.4), 1),
                'country_blocked' => $geo['country_blocked'], 'unknown_blocked' => $geo['unknown_blocked'], 'list_blocked_known' => $geo['list_blocked_known'],
            ],
            'series' => $series,
            'top_domains' => $byCount([...$allowed, ...$blocked]),
            'top_blocked' => $byCount($blocked),
            'top_allowed' => $byCount($allowed),
            'top_clients' => $byCount($clients),
            'top_clients_allowed' => array_slice(array_values(array_filter(
                (function () use ($clients) {
                    usort($clients, fn ($x, $y) => ($y['count'] - $y['blocked']) <=> ($x['count'] - $x['blocked']));

                    return $clients;
                })(), fn ($cl) => $cl['count'] - $cl['blocked'] > 0)), 0, 20),
            'top_clients_blocked' => array_values(array_filter($byCount($clients, 'blocked'), fn ($cl) => $cl['blocked'] > 0)),
            'top_upstreams' => [
                ['address' => self::QUAD9, 'count' => (int) round($forwarded * 0.556), 'avg_ms' => round($r->getFloat(14.2, 17.1), 1)],
                ['address' => self::CLOUDFLARE, 'count' => (int) round($forwarded * 0.392), 'avg_ms' => round($r->getFloat(10.8, 12.9), 1)],
                ['address' => self::AD_UPSTREAM, 'count' => (int) round($forwarded * 0.038), 'avg_ms' => round($r->getFloat(0.7, 1.3), 1)],
                ['address' => '192.168.10.1', 'count' => (int) round($forwarded * 0.014), 'avg_ms' => round($r->getFloat(1.6, 2.6), 1)],
            ],
            'top_countries' => array_slice($rows, 0, 20),
            'top_countries_allowed' => array_slice($allowedCountries, 0, 20),
            'top_countries_blocked' => array_slice($blockedCountries, 0, 20),
        ];
    }

    /**
     * Queries and blocked per client in a range; blocked scaled so they add up to the total.
     *
     * @return list<array{ip: string, name: string, count: int, blocked: int}>
     */
    private function clientCounts(int $hours, int $q, int $b): array
    {
        $weight = array_sum(array_column(self::DEVICES, 1));
        $raw = [];
        foreach (self::DEVICES as $ip => [, $w, $br]) {
            $count = $q * $w / $weight * self::rng("dns.client.$hours.$ip")->getFloat(0.9, 1.1);
            $raw[$ip] = [$count, $count * $br];
        }
        $scale = $b / max(1, array_sum(array_column($raw, 1)));
        $rows = [];
        foreach ($raw as $ip => [$count, $blocked]) {
            $rows[] = ['ip' => (string) $ip, 'name' => self::clientName((string) $ip), 'count' => (int) round($count), 'blocked' => (int) round(min($count, $blocked * $scale))];
        }

        return $rows;
    }

    /**
     * Countries of a range (most queries first) and the totals that go with them.
     *
     * @return array{rows: list<array<string, int|string>>, unknown: int, unknown_blocked: int, country_blocked: int, list_blocked_known: int}
     */
    private function countryRows(int $hours, int $q, int $b, int $local, int $safesearch): array
    {
        $public = max(0, $q - $b - $local - $safesearch) * 0.93;
        $unknownBlocked = (int) round($b * 0.055);
        $rows = [];
        $countryBlocked = 0;
        foreach (self::COUNTRIES as $code => [$share, $blockedShare, $clients]) {
            $r = self::rng("dns.country.$hours.$code");
            $count = (int) round($public * $share / 100 * $r->getFloat(0.92, 1.08));
            $filtered = in_array($code, self::GEO_BLOCKED, true) ? (int) round($count * 0.91) : 0;
            $countryBlocked += $filtered;
            $rows[] = ['code' => $code, 'count' => $count,
                'list_blocked' => (int) round(($b - $unknownBlocked) * 0.93 * $blockedShare / 100 * $r->getFloat(0.92, 1.08)),
                'blocked' => $filtered, 'removed' => $code === 'CN' ? (int) round($count * 0.03) : 0,
                'clients' => max(1, (int) round($clients * ($hours === 24 ? 0.8 : 1)))];
        }
        usort($rows, fn ($x, $y) => [$y['count'] + $y['list_blocked'], $x['code']] <=> [$x['count'] + $x['list_blocked'], $y['code']]);

        return ['rows' => $rows, 'unknown' => (int) round($public * 0.011), 'unknown_blocked' => $unknownBlocked,
            'country_blocked' => $countryBlocked, 'list_blocked_known' => array_sum(array_column($rows, 'list_blocked'))];
    }

    private function countriesList(int $hours): array
    {
        $hours = in_array($hours, [24, 168, 720], true) ? $hours : 24;
        $stats = $this->stats($hours)['totals'];
        $geo = $this->countryRows($hours, $stats['queries'], $stats['blocked'], $stats['local'], $stats['safesearch']);

        return ['hours' => $hours, 'countries' => $geo['rows'], 'unknown' => $geo['unknown'], 'unknown_blocked' => $geo['unknown_blocked']];
    }

    private static function geo(): array
    {
        return ['mode' => 'block', 'countries' => self::GEO_BLOCKED, 'resolve_blocked' => true, 'available' => true,
            'db_date' => Carbon::now('UTC')->startOfMonth()->format('Y-m-d'), 'attribution' => 'IP-Geolocation by DB-IP (https://db-ip.com)'];
    }

    // ---- query log -------------------------------------------------------------------

    private function querylog(array $query): array
    {
        $limit = max(1, min(500, (int) ($query['limit'] ?? 50)));
        $head = intdiv(Carbon::now()->getTimestampMs() - self::EPOCH_MS - self::GAP_MS, self::GAP_MS);
        $before = (int) ($query['before'] ?? 0);
        $start = $before > 0 ? min($head, $before - 1) : $head;
        $search = strtolower(trim((string) ($query['search'] ?? '')));
        $client = trim((string) ($query['client'] ?? ''));
        $status = (string) ($query['status'] ?? 'all');
        $statuses = match ($status) {
            'blocked' => ['blocked', 'blocked_service', 'blocked_country'],
            'country' => ['blocked_country'],
            'allowed' => ['ok', 'allowed'],
            'rewritten' => ['rewrite', 'safesearch'],
            'failed' => ['error', 'refused'],
            default => null,
        };
        $filtered = $search !== '' || $client !== '' || $statuses !== null;

        $items = [];
        $id = $start;
        for ($scanned = 0; count($items) < $limit && $id > 0 && ($scanned < self::SCAN || ! $filtered); $id--, $scanned++) {
            $e = $this->entry($id);
            if (($search === '' || str_contains($e['name'], $search))
                && ($client === '' || $client === $e['client_ip'] || $client === $e['client_name'])
                && ($statuses === null || in_array($e['status'], $statuses, true))) {
                $items[] = $e;
            }
        }
        $more = count($items) === $limit && ($scanned < self::SCAN || ! $filtered);

        return ['items' => $items, 'next_before' => $more ? end($items)['id'] : 0];
    }

    /** One query log entry; the same id is always the same query. */
    private function entry(int $id): array
    {
        $r = self::rng('dns.q.'.$id);
        $ts = self::EPOCH_MS + $id * self::GAP_MS + $r->getInt(0, self::GAP_MS - 200);
        $local = Format::fromMs($ts);
        $office = $local->dayOfWeekIso <= 5 && $local->hour >= 7 && $local->hour < 18;
        // drucker-eg is down (Uptime): silent for the last hours
        $down = $ts > self::ms(self::PRINTER_DOWN);
        $weights = [];
        foreach (self::DEVICES as $ip => [, $w, , $kind]) {
            $weights[$ip] = $ip === '192.168.10.40' && $down ? 0 : $w * match ($kind) {
                'pc' => $office ? 1 : 0.03,
                'phone' => $office ? 1 : 0.4,
                default => 1,
            };
        }
        $ip = (string) self::pick($weights, $r);
        [, , $br, $kind] = self::DEVICES[$ip];
        $letter = self::KIND[$kind];
        $e = ['id' => $id, 'ts' => $ts, 'client_ip' => $ip, 'client_name' => self::clientName($ip), 'name' => '', 'qtype' => 'A',
            'status' => 'ok', 'reason' => '', 'rule' => '', 'list_id' => 0, 'list_name' => '', 'service' => '',
            'upstream' => '', 'rcode' => 'NOERROR', 'answer' => '', 'elapsed_ms' => round($r->getFloat(0.04, 0.25), 2), 'cached' => false, 'country' => ''];
        $special = $r->getFloat(0, 1);
        $roll = $r->getFloat(0, 1);
        $filtering = ! in_array($ip, ['192.168.10.2', '192.168.10.3'], true);

        if ($special < 0.0025 && $kind !== 'server') {
            return ['name' => 'muster.example', 'qtype' => 'ANY', 'status' => 'refused', 'reason' => 'any', 'rcode' => 'NOTIMP'] + $e;
        }
        if ($special < 0.0065 && $filtering && in_array($kind, ['pc', 'phone'], true)) {
            $c = self::COUNTRY_BLOCKED[$r->getInt(0, count(self::COUNTRY_BLOCKED) - 1)];

            return ['name' => $c[0], 'status' => 'blocked_country', 'reason' => 'country', 'answer' => '0.0.0.0', 'country' => $c[1]] + $e;
        }
        if ($roll < $br && $filtering) {
            $pool = array_values(array_filter(self::BLOCKED, fn ($d) => str_contains($d[6], $letter))) ?: self::BLOCKED;
            $d = $pool[(int) self::pick(array_column($pool, 1), $r)];
            $qtype = $letter === 'm' && $r->getFloat(0, 1) < 0.3 ? 'AAAA' : 'A';
            $e = ['name' => $d[0], 'qtype' => $qtype, 'rule' => $d[4], 'answer' => $qtype === 'AAAA' ? '::' : '0.0.0.0',
                'country' => $r->getFloat(0, 1) < 0.7 ? $d[5] : ''] + $e;

            return match ($d[2]) {
                'service' => ['status' => 'blocked_service', 'reason' => 'service', 'service' => $d[3]] + $e,
                'custom' => ['status' => 'blocked', 'reason' => 'custom'] + $e,
                default => ['status' => 'blocked', 'reason' => 'list', 'list_id' => $d[3], 'list_name' => self::LISTS[$d[3]][0]] + $e,
            };
        }

        $pool = array_values(array_filter(self::ALLOWED, fn ($d) => str_contains($d[5], $letter)));
        $d = $pool[(int) self::pick(array_column($pool, 1), $r)];
        [$name, , $country, $v4, $v6, , $via] = $d;
        $e['name'] = $name;
        $qtypeRoll = $r->getFloat(0, 1);
        $cachedRoll = $r->getFloat(0, 1);
        $upstream = $r->getFloat(0, 1) < 0.58 ? self::QUAD9 : self::CLOUDFLARE;
        $ms = round($r->getFloat(6.5, 46), 1);

        if ($via === 'record' || $via === 'zone') {
            return ['status' => 'rewrite', 'reason' => $via, 'answer' => $v4] + $e;
        }
        if ($via === 'ad') {
            return ['qtype' => str_starts_with($name, '_') ? 'SRV' : 'A', 'upstream' => self::AD_UPSTREAM, 'answer' => $v4,
                'elapsed_ms' => round($ms / 14, 2)] + $e;
        }
        if ($ip === '192.168.10.110' && in_array($name, ['www.google.com', 'www.youtube.com'], true)) {
            return ['status' => 'safesearch', 'reason' => 'safesearch',
                'answer' => $name === 'www.google.com' ? 'CNAME forcesafesearch.google.com, 216.239.38.120' : 'CNAME restrictmoderate.youtube.com, 216.239.38.119'] + $e;
        }
        if ($v6 !== '' && $qtypeRoll < 0.3) {
            [$e['qtype'], $answer] = ['AAAA', $v6];
        } elseif ($letter === 'm' && $qtypeRoll < 0.42) {
            [$e['qtype'], $answer, $country] = ['HTTPS', 'HTTPS 1 . alpn="h3,h2"', ''];
        } else {
            $answer = $v4;
        }
        $e = ['answer' => $answer, 'country' => $country] + $e;
        if ($via === 'allow') {
            $e = ['status' => 'allowed', 'reason' => 'list', 'list_id' => 6, 'list_name' => self::LISTS[6][0], 'rule' => '@@||'.$name.'^'] + $e;
        }
        if ($cachedRoll < 0.58) {
            return ['cached' => true] + $e;
        }

        return ['upstream' => $upstream, 'elapsed_ms' => $ms] + $e;
    }

    // ---- lists, rules, check ------------------------------------------------------------

    private function lists(): array
    {
        $rows = array_map(fn ($id) => $this->listRow($id), array_keys(self::LISTS));
        usort($rows, fn ($a, $b) => [$a['kind'], strtolower($a['name'])] <=> [$b['kind'], strtolower($b['name'])]);

        return $rows;
    }

    private function listRow(int $id, array $override = []): array
    {
        [$name, $url, $kind, $enabled, $rules, $minutes] = self::LISTS[$id] ?? ['Liste', 'https://example.org/list.txt', 'block', true, 0, 0];

        return array_merge(['id' => $id, 'name' => $name, 'url' => $url, 'kind' => $kind, 'enabled' => $enabled, 'rule_count' => $rules,
            'updated_at' => $minutes > 0 ? self::ms($minutes * 60) : 0, 'last_error' => '', 'updating' => false], $override);
    }

    private static function catalog(): array
    {
        $entry = fn ($name, $url, $kind, $description) => compact('name', 'url', 'kind', 'description');

        return [
            $entry('AdGuard DNS filter', self::LISTS[1][1], 'block', 'Standardliste von AdGuard: Werbung, Tracking und Analyse-Dienste. Gut gepflegt, kaum Fehlalarme.'),
            $entry('OISD Small', 'https://small.oisd.nl/', 'block', 'Kompakte Liste gegen Werbung, Tracking und Schadsoftware. Ziel: nichts kaputt machen.'),
            $entry('OISD Big', 'https://big.oisd.nl/', 'block', 'Große Fassung von OISD mit deutlich mehr Domains. Sehr wenige Fehlalarme trotz hoher Abdeckung.'),
            $entry('StevenBlack Unified Hosts', 'https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts', 'block', 'Bekannte Hosts-Datei aus mehreren Quellen: Werbung und Schadsoftware.'),
            $entry('HaGeZi Light', 'https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/light.txt', 'block', 'Leichte HaGeZi-Liste: Werbung, Tracking, Schadsoftware. Für Geräte, auf denen nichts stören darf.'),
            $entry('HaGeZi Multi Normal', self::LISTS[2][1], 'block', 'Ausgewogene Allround-Liste von HaGeZi: Werbung, Tracking, Metriken, Phishing, Schadsoftware.'),
            $entry('HaGeZi Pro', 'https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/pro.txt', 'block', 'Strengere HaGeZi-Liste mit mehr Tracking-Domains. Gelegentlich muss etwas freigegeben werden.'),
            $entry('HaGeZi Threat Intelligence Feeds', self::LISTS[3][1], 'block', 'Bedrohungsdaten: Schadsoftware, Phishing, Betrug, Krypto-Mining und Command-and-Control-Server.'),
            $entry('1Hosts Lite', 'https://adguardteam.github.io/HostlistsRegistry/assets/filter_24.txt', 'block', 'Ausgewogene Liste gegen Werbung, Tracking und Schadsoftware, ohne den Alltag zu stören.'),
            $entry('AdAway', 'https://adaway.org/hosts.txt', 'block', 'Hosts-Datei von AdAway, ursprünglich für Werbung in mobilen Apps.'),
            $entry('Phishing Army', self::LISTS[4][1], 'block', 'Bekannte Phishing-Seiten aus mehreren Quellen (PhishTank, OpenPhish u. a.).'),
            $entry('Dan Pollock (someonewhocares)', 'https://someonewhocares.org/hosts/zero/hosts', 'block', 'Seit vielen Jahren gepflegte Hosts-Datei gegen Werbung, Tracking und Schadsoftware.'),
            $entry('HaGeZi Allowlist Referral', self::LISTS[6][1], 'allow', 'Freigabeliste: lässt Affiliate- und Weiterleitungslinks aus Mails und Suchergebnissen zu, die strenge Listen sonst sperren.'),
        ];
    }

    private const RULES = <<<'TXT'
        ! Eigene Regeln der Muster GmbH
        ! Gepflegt von der IT (Thomas Becker). Bitte jede Änderung kurz kommentieren.

        ! --- Telemetrie von Windows und Office ---
        ||settings-win.data.microsoft.com^
        ||vortex.data.microsoft.com^
        ||watson.telemetry.microsoft.com^

        ! --- Werbung und Tracking, die die Listen nicht erwischen ---
        ||adclick.g.doubleclick.net^
        ||tracking.newsletter-versand.example^
        /^ads?[0-9]*\.muster-werbenetz\.example$/

        ! --- Freigaben: von Listen fälschlich blockiert ---
        @@||login.datev.de^
        @@||www.elster.de^
        @@||click.linksynergy.com^
        @@||t.co^

        ! --- Nur IPv4 für den alten Scanner im EG ---
        ||scan.muster.internal^$dnstype=AAAA

        ! --- Lokale Namen in Hosts-Schreibweise ---
        192.168.10.20 backup.muster.internal
        TXT;

    /**
     * @return array{text: string, rule_count: int, invalid: list<array{line: int, text: string, error: string}>}
     */
    private static function rules(string $text): array
    {
        $count = 0;
        foreach (preg_split('/\R/', $text) as $line) {
            $line = trim($line);
            if ($line !== '' && ! str_starts_with($line, '!') && ! str_starts_with($line, '#')) {
                $count++;
            }
        }

        return ['text' => $text, 'rule_count' => $count, 'invalid' => []];
    }

    /** The rules after a quick action (POST /api/rules/quick). */
    private static function quick(string $domain, string $action): string
    {
        $domain = strtolower(trim($domain));
        $lines = array_filter(preg_split('/\R/', self::RULES), fn ($l) => ! in_array(trim($l), ['||'.$domain.'^', '@@||'.$domain.'^'], true));
        if ($action === 'block' || $action === 'allow') {
            $lines[] = ($action === 'allow' ? '@@' : '').'||'.$domain.'^';
        }

        return implode("\n", $lines);
    }

    /** GET /api/check: what the filter would do, from the demo's own names, rules and lists. */
    private function check(string $name, string $type, string $client): mixed
    {
        $name = strtolower(rtrim(trim($name), '.'));
        if (! preg_match('/^[a-z0-9_-]+(\.[a-z0-9_-]+)+$/', $name)) {
            return Http::response(['error' => 'Bitte Eingaben prüfen.', 'fields' => ['name' => 'Ungültige Domain']], 422);
        }
        $out = ['name' => $name, 'type' => strtoupper($type) ?: 'A', 'client_ip' => $client, 'client_name' => $client !== '' ? self::clientName($client) : '',
            'status' => 'ok', 'reason' => '', 'rule' => '', 'list_id' => 0, 'list_name' => '', 'service' => '', 'answer' => ''];
        $under = fn (string $rule) => preg_match('/^\|\|([^\^]+)\^$/', $rule, $m) === 1 && ($name === $m[1] || str_ends_with($name, '.'.$m[1]));

        foreach ($this->allRecords() as $r) {
            if ($r['enabled'] && $r['name'] === $name) {
                return ['status' => 'rewrite', 'reason' => $r['zone_id'] ? 'zone' : 'record', 'answer' => $r['type'] === 'A' ? $r['value'] : $r['type'].' '.$r['value']] + $out;
            }
        }
        foreach (preg_split('/\R/', self::RULES) as $line) {
            $line = trim($line);
            if (str_starts_with($line, '@@') && $under(substr($line, 2))) {
                return ['status' => 'allowed', 'reason' => 'custom', 'rule' => $line] + $out;
            }
            if (str_starts_with($line, '||') && ! str_contains($line, '$') && $under($line)) {
                return ['status' => 'blocked', 'reason' => 'custom', 'rule' => $line, 'answer' => '0.0.0.0'] + $out;
            }
        }
        foreach (self::BLOCKED as [$blocked, , $reason, $source, $rule]) {
            if ($name === $blocked || $under($rule)) {
                return match ($reason) {
                    'service' => ['status' => 'blocked_service', 'reason' => 'service', 'service' => $source, 'rule' => $rule, 'answer' => '0.0.0.0'] + $out,
                    'custom' => ['status' => 'blocked', 'reason' => 'custom', 'rule' => $rule, 'answer' => '0.0.0.0'] + $out,
                    default => ['status' => 'blocked', 'reason' => 'list', 'rule' => $rule, 'list_id' => $source, 'list_name' => self::LISTS[$source][0], 'answer' => '0.0.0.0'] + $out,
                };
            }
        }
        if ($name === 'www.google.com' && $client === '192.168.10.110') {
            return ['status' => 'safesearch', 'reason' => 'safesearch', 'answer' => 'CNAME forcesafesearch.google.com'] + $out;
        }

        return $out;
    }

    // ---- zones and records ------------------------------------------------------------

    private function zone(): array
    {
        return ['id' => 1, 'name' => 'muster.internal', 'ttl' => 300, 'primary_ns' => 'ns.muster.internal', 'enabled' => true,
            'serial' => self::serial(2), 'created_at' => self::ms(86400 * 58),
            'record_count' => count(array_filter($this->allRecords(), fn ($r) => $r['zone_id'] === 1))];
    }

    /** Zone serial YYYYMMDDnn of some days ago. */
    private static function serial(int $daysAgo): int
    {
        return (int) (Carbon::now('UTC')->subDays($daysAgo)->format('Ymd').'03');
    }

    private static function zoneOf(string $name): int
    {
        $name = strtolower($name);

        return $name === 'muster.internal' || str_ends_with($name, '.muster.internal') ? 1 : 0;
    }

    /**
     * @return list<array<string, mixed>>
     */
    private function allRecords(): array
    {
        $rec = fn (int $id, string $name, string $type, string $value, array $extra = [], int $days = 30) => array_merge(
            ['id' => $id, 'zone_id' => self::zoneOf($name), 'name' => $name, 'type' => $type, 'value' => $value, 'ttl' => 300,
                'priority' => 0, 'weight' => 0, 'port' => 0, 'ptr' => false, 'enabled' => true, 'managed_by' => '', 'created_at' => self::ms(86400 * $days)],
            $extra);
        $core = ['managed_by' => 'core'];

        return [
            // published apps: Core keeps them pointing at PK95 Proxy, so the LAN does not go out and back in
            // (ids 101-106 = dns_record_id of the app links in the demo seed)
            $rec(101, 'nextcloud.muster.example', 'A', self::PROXY_IP, $core, 47),
            $rec(102, 'vault.muster.example', 'A', self::PROXY_IP, $core, 47),
            $rec(103, 'git.muster.example', 'A', self::PROXY_IP, $core, 39),
            $rec(104, 'wiki.muster.example', 'A', self::PROXY_IP, $core, 39),
            $rec(105, 'paperless.muster.example', 'A', self::PROXY_IP, $core, 26),
            $rec(106, 'status.muster.example', 'A', self::PROXY_IP, $core, 44),
            $rec(107, 'home.muster.example', 'A', self::PROXY_IP, [], 52),
            // muster.internal
            $rec(10, 'router.muster.internal', 'A', '192.168.10.1', ['ptr' => true], 58),
            $rec(11, 'pve1.muster.internal', 'A', '192.168.10.2', ['ptr' => true], 58),
            $rec(12, 'pve2.muster.internal', 'A', '192.168.10.3', ['ptr' => true], 58),
            $rec(13, 'pk95.muster.internal', 'A', self::PROXY_IP, ['ptr' => true], 58),
            $rec(14, 'nas01.muster.internal', 'A', '192.168.10.20', ['ptr' => true], 58),
            $rec(15, 'ap-eg.muster.internal', 'A', '192.168.10.30', [], 57),
            $rec(16, 'ap-og.muster.internal', 'A', '192.168.10.31', [], 57),
            $rec(17, 'drucker-eg.muster.internal', 'A', '192.168.10.40', ['ptr' => true], 57),
            $rec(18, 'drucker-og.muster.internal', 'A', '192.168.10.41', ['ptr' => true], 57),
            $rec(19, 'drucker.muster.internal', 'CNAME', 'drucker-og.muster.internal', ['ttl' => 60], 1),
            $rec(20, 'homeassistant.muster.internal', 'A', '192.168.10.60', ['ptr' => true], 50),
            $rec(21, '_ipp._tcp.muster.internal', 'SRV', 'drucker-og.muster.internal', ['priority' => 0, 'weight' => 0, 'port' => 631], 57),
            $rec(22, 'muster.internal', 'TXT', 'Interne Zone der Muster GmbH, gepflegt in PK95 DNS', [], 58),
            $rec(23, 'test-vm.muster.internal', 'A', '192.168.10.99', ['enabled' => false], 12),
        ];
    }

    private function records(array $query): array
    {
        $rows = array_filter($this->allRecords(), function ($r) use ($query) {
            $q = strtolower(trim((string) ($query['q'] ?? '')));

            return (! isset($query['zone_id']) || $query['zone_id'] === '' || $r['zone_id'] === (int) $query['zone_id'])
                && (($query['type'] ?? '') === '' || $r['type'] === $query['type'])
                && (($query['name'] ?? '') === '' || $r['name'] === strtolower((string) $query['name']))
                && ($q === '' || str_contains($r['name'], $q) || str_contains(strtolower($r['value']), $q));
        });
        usort($rows, fn ($a, $b) => [$a['name'], $a['type'], $a['priority'], $a['value']] <=> [$b['name'], $b['type'], $b['priority'], $b['value']]);

        return array_values($rows);
    }

    // ---- services, clients, settings ------------------------------------------------------

    /**
     * @param  list<string>  $blocked
     */
    private static function services(array $blocked): array
    {
        return ['services' => array_map(fn ($s) => ['id' => $s[0], 'name' => $s[1], 'group' => $s[2]], self::SERVICES), 'blocked' => $blocked];
    }

    /** Configured client name, else the reverse-DNS name, else "". */
    private static function clientName(string $ip): string
    {
        foreach (self::CLIENTS as [$name, $ids]) {
            if (in_array($ip, $ids, true)) {
                return $name;
            }
        }

        return self::DEVICES[$ip][0] ?? '';
    }

    private function clients(): array
    {
        $out = [];
        foreach (self::CLIENTS as $id => [$name, $ids, $own, $services, $days]) {
            $safe = (bool) ($own['safesearch'] ?? false);
            $out[] = ['id' => $id, 'name' => $name, 'ids' => $ids,
                'use_global_settings' => $own === null, 'filtering_enabled' => (bool) ($own['filter'] ?? true),
                'safesearch' => ['enabled' => $safe, 'google' => true, 'bing' => true, 'duckduckgo' => true, 'youtube' => true, 'yandex' => true, 'pixabay' => true],
                'use_global_services' => $services === null, 'blocked_services' => $services ?? [], 'created_at' => self::ms(86400 * $days)];
        }

        return $out;
    }

    /** Clients of the last 24 hours, most queries first. */
    private function recent(): array
    {
        $totals = $this->stats(24)['totals'];
        $rows = [];
        $officeEnd = self::lastOfficeMoment();
        foreach ($this->clientCounts(24, $totals['queries'], $totals['blocked']) as $c) {
            $kind = self::DEVICES[$c['ip']][3];
            $r = self::rng('dns.seen.'.$c['ip']);
            $seen = match (true) {
                $c['ip'] === '192.168.10.40' => self::ms(self::PRINTER_DOWN),
                $kind === 'pc' => $officeEnd - $r->getInt(0, 1500) * 1000,
                $kind === 'phone' => self::ms($r->getInt(30, 2400)),
                default => self::ms($r->getInt(1, 45)),
            };
            $configured = null;
            foreach (self::CLIENTS as $id => [$name, $ids]) {
                $configured ??= in_array($c['ip'], $ids, true) ? [$id, $name] : null;
            }
            $rows[] = ['ip' => $c['ip'], 'hostname' => self::DEVICES[$c['ip']][0], 'client_id' => $configured[0] ?? 0, 'name' => $configured[1] ?? '',
                'queries' => $c['ip'] === '192.168.10.40' ? min($c['count'], 38) : $c['count'], 'blocked' => $c['ip'] === '192.168.10.40' ? 1 : $c['blocked'],
                'last_seen' => $seen];
        }
        usort($rows, fn ($a, $b) => $b['queries'] <=> $a['queries']);

        return $rows;
    }

    /** Now during office hours, else the end of the last office day (ms). */
    private static function lastOfficeMoment(): int
    {
        $t = Carbon::now(Format::timezone());
        for ($i = 0; $i < 24 * 8; $i++) {
            if ($t->dayOfWeekIso <= 5 && $t->hour >= 7 && $t->hour < 18) {
                return $i === 0 ? Carbon::now()->getTimestampMs() : $t->copy()->setTime(17, 59, 0)->getTimestampMs();
            }
            $t = $t->copy()->subHour();
        }

        return Carbon::now()->getTimestampMs();
    }

    private static function settings(): array
    {
        return [
            'upstreams' => [self::QUAD9, self::CLOUDFLARE],
            'fallback' => ['https://9.9.9.9/dns-query', 'https://1.1.1.1/dns-query'],
            'bootstrap' => ['9.9.9.9', '1.1.1.1'],
            'encrypted_only' => true,
            'upstream_mode' => 'load_balance',
            'upstream_timeout_ms' => 4000,
            'conditional' => [
                ['domain' => 'ad.muster.example', 'upstream' => self::AD_UPSTREAM],
                ['domain' => 'fritz.box', 'upstream' => '192.168.10.1'],
            ],
            'private_ptr' => true,
            'private_upstreams' => ['192.168.10.1'],
            'cache_enabled' => true, 'cache_size' => 20000, 'cache_min_ttl' => 60, 'cache_max_ttl' => 86400,
            'blocking_mode' => 'null_ip', 'blocking_ipv4' => '', 'blocking_ipv6' => '', 'blocked_ttl' => 10,
            'ratelimit' => 100, 'refuse_any' => true, 'dnssec' => true, 'disable_ipv6' => false,
            'allowed_clients' => ['192.168.10.0/24', '2001:db8:4711::/48', '127.0.0.0/8', '::1/128', 'fe80::/10'],
            'disallowed_clients' => [],
            'querylog_enabled' => true, 'querylog_hours' => 168, 'anonymize_ip' => false,
            'stats_days' => 30,
            'lists_update_hours' => 24,
            'safesearch' => ['enabled' => false, 'google' => true, 'bing' => true, 'duckduckgo' => true, 'youtube' => true, 'yandex' => true, 'pixabay' => true],
        ];
    }

    // ---- helpers ------------------------------------------------------------------------

    /** Unix milliseconds of now minus the given seconds (negative: in the future). */
    private static function ms(int $secondsAgo): int
    {
        return Carbon::now()->getTimestampMs() - $secondsAgo * 1000;
    }

    /**
     * A key of $weights, chosen with its weight.
     *
     * @param  array<int|string, float|int>  $weights
     */
    private static function pick(array $weights, Randomizer $r): int|string
    {
        $x = $r->getFloat(0, array_sum($weights));
        foreach ($weights as $key => $w) {
            $x -= $w;
            if ($x < 0) {
                return $key;
            }
        }

        return array_key_last($weights);
    }
}
