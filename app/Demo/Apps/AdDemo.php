<?php

namespace App\Demo\Apps;

use App\Http\Support\Format;
use Illuminate\Support\Carbon;

/**
 * PK95 AD (Samba Active Directory) in demo mode: the domain ad.muster.example of the Muster GmbH
 * with its OUs, staff accounts, department groups, joined computers, Group Policies (with
 * drive maps, printers, shortcuts and local groups), the AD DNS zones and NETLOGON scripts.
 * Shapes as in pk95ad docs/api.md (1.5.0). Writes succeed without changing anything; the
 * ones whose answer a page reads (password policy, NTP servers, preferences lists, offline
 * domain join for PK95 File) answer in the documented shape.
 */
class AdDemo extends DemoApp
{
    public const VERSION = '1.5.0';

    public const REALM = 'ad.muster.example';

    public const NETBIOS = 'MUSTER';

    public const DC_HOST = 'srv-dc01';

    public const DC_IP = '192.168.10.10';

    public const FILE_SERVER = 'srv-file01';

    /** domain SID; user/group SIDs are this plus the RID */
    public const DOMAIN_SID = 'S-1-5-21-2847163950-1093826457-3920571846';

    private const BASE_DN = 'DC=ad,DC=muster,DC=example';

    private const DAY = 86400;

    /** OUs and containers: path → [type, description, block_inheritance] */
    private const OUS = [
        '' => ['domain', '', false],
        'Benutzer' => ['ou', 'Konten der Mitarbeiterinnen und Mitarbeiter', false],
        'Builtin' => ['builtin', '', false],
        'Computer' => ['ou', 'Arbeitsplätze und Notebooks der Mitarbeiter', false],
        'Computer/Arbeitsplätze' => ['ou', 'Stationäre PCs im Büro', false],
        'Computer/Notebooks' => ['ou', 'Mobile Geräte, auch im Homeoffice', false],
        'Computers' => ['container', '', false],
        'Domain Controllers' => ['ou', '', false],
        'Gruppen' => ['ou', 'Abteilungs- und Berechtigungsgruppen', false],
        'Server' => ['ou', 'Mitgliedsserver (keine Client-Richtlinien)', true],
        'Users' => ['container', '', false],
    ];

    /**
     * Staff accounts in OU Benutzer: username, given name, surname, description, department
     * groups, extras (locked, enabled, must_change, never_logged_on).
     */
    private const PEOPLE = [
        ['a.schmidt', 'Anna', 'Schmidt', 'Geschäftsführerin', ['Geschäftsführung']],
        ['b.koenig', 'Bernd', 'König', 'Prokurist', ['Geschäftsführung']],
        ['m.huber', 'Melanie', 'Huber', 'Assistenz der Geschäftsführung', ['Geschäftsführung']],
        ['s.wagner', 'Sabine', 'Wagner', 'Vertriebsleitung', ['Vertrieb']],
        ['j.weber', 'Jonas', 'Weber', 'Vertrieb, Key Account', ['Vertrieb'], ['locked' => true]],
        ['k.schulz', 'Katrin', 'Schulz', 'Vertrieb Innendienst', ['Vertrieb']],
        ['m.meyer', 'Markus', 'Meyer', 'Vertrieb Außendienst Nord', ['Vertrieb']],
        ['n.wolf', 'Nina', 'Wolf', 'Vertrieb Innendienst', ['Vertrieb']],
        ['s.krueger', 'Stefan', 'Krüger', 'Vertrieb Außendienst Süd', ['Vertrieb']],
        ['t.lange', 'Tobias', 'Lange', 'Angebotswesen', ['Vertrieb']],
        ['r.bauer', 'Ralf', 'Bauer', 'Vertrieb, ausgeschieden zum 30.09.', [], ['enabled' => false]],
        ['l.fischer', 'Lea', 'Fischer', 'Leitung Buchhaltung', ['Buchhaltung']],
        ['j.schaefer', 'Julia', 'Schäfer', 'Lohnbuchhaltung', ['Buchhaltung']],
        ['c.braun', 'Christina', 'Braun', 'Kreditorenbuchhaltung', ['Buchhaltung']],
        ['s.walter', 'Sandra', 'Walter', 'Debitorenbuchhaltung (Teilzeit)', ['Buchhaltung']],
        ['m.hoffmann', 'Michael', 'Hoffmann', 'Leitung Technik', ['Technik']],
        ['d.koch', 'Daniel', 'Koch', 'Projektingenieur', ['Technik']],
        ['a.hartmann', 'Andreas', 'Hartmann', 'Konstruktion', ['Technik']],
        ['j.schmitt', 'Jan', 'Schmitt', 'Konstruktion', ['Technik']],
        ['s.werner', 'Sebastian', 'Werner', 'Servicetechniker', ['Technik']],
        ['m.klein', 'Martin', 'Klein', 'Servicetechniker', ['Technik']],
        ['k.zimmermann', 'Kevin', 'Zimmermann', 'Servicetechniker', ['Technik']],
        ['f.schwarz', 'Frank', 'Schwarz', 'Arbeitsvorbereitung', ['Technik']],
        ['l.krause', 'Lukas', 'Krause', 'Qualitätssicherung', ['Technik']],
        ['p.lehmann', 'Patrick', 'Lehmann', 'Lager und Versand', ['Technik']],
        ['t.becker', 'Thomas', 'Becker', 'IT-Administration', ['IT-Admins', 'Group Policy Creator Owners']],
        ['l.richter', 'Laura', 'Richter', 'Empfang und Zentrale', []],
        ['f.neumann', 'Felix', 'Neumann', 'Auszubildender Fachinformatiker', []],
        ['e.vogel', 'Emily', 'Vogel', 'Auszubildende Kauffrau für Büromanagement', [], ['must_change' => true, 'never_logged_on' => true]],
    ];

    /** custom groups in OU Gruppen: name → [RID, description, email] */
    private const GROUPS = [
        'Geschäftsführung' => [1103, 'Geschäftsführung und Prokura', 'gf@muster.example'],
        'Vertrieb' => [1104, 'Vertrieb Innen- und Außendienst', 'vertrieb@muster.example'],
        'Buchhaltung' => [1105, 'Finanz- und Lohnbuchhaltung', 'buchhaltung@muster.example'],
        'Technik' => [1106, 'Konstruktion, Service und Lager', 'technik@muster.example'],
        'IT-Admins' => [1107, 'IT-Administration, lokale Adminrechte auf allen Clients', 'it@muster.example'],
        'Alle Mitarbeiter' => [1108, 'Alle Beschäftigten der Muster GmbH', 'team@muster.example'],
    ];

    /** built-in groups: name → [RID or S-1-5-32 RID, scope, description, in Builtin] */
    private const BUILTIN_GROUPS = [
        'Domain Admins' => [512, 'global', 'Designated administrators of the domain', false],
        'Domain Users' => [513, 'global', 'All domain users', false],
        'Domain Guests' => [514, 'global', 'All domain guests', false],
        'Domain Computers' => [515, 'global', 'All workstations and servers joined to the domain', false],
        'Domain Controllers' => [516, 'global', 'All domain controllers in the domain', false],
        'Cert Publishers' => [517, 'domain_local', 'Members of this group are permitted to publish certificates to the directory', false],
        'Schema Admins' => [518, 'universal', 'Designated administrators of the schema', false],
        'Enterprise Admins' => [519, 'universal', 'Designated administrators of the enterprise', false],
        'Group Policy Creator Owners' => [520, 'global', 'Members in this group can modify group policy for the domain', false],
        'Read-only Domain Controllers' => [521, 'global', 'Members of this group are Read-Only Domain Controllers in the domain', false],
        'RAS and IAS Servers' => [553, 'domain_local', 'Servers in this group can access remote access properties of users', false],
        'Allowed RODC Password Replication Group' => [571, 'domain_local', 'Members in this group can have their passwords replicated to all read-only domain controllers in the domain', false],
        'Denied RODC Password Replication Group' => [572, 'domain_local', 'Members in this group cannot have their passwords replicated to any read-only domain controllers in the domain', false],
        'Administrators' => [544, 'builtin_local', 'Administrators have complete and unrestricted access to the computer/domain', true],
        'Users' => [545, 'builtin_local', 'Users are prevented from making accidental or intentional system-wide changes', true],
        'Guests' => [546, 'builtin_local', 'Guests have the same access as members of the Users group by default', true],
        'Account Operators' => [548, 'builtin_local', 'Members can administer domain user and group accounts', true],
        'Server Operators' => [549, 'builtin_local', 'Members can administer domain servers', true],
        'Print Operators' => [550, 'builtin_local', 'Members can administer domain printers', true],
        'Backup Operators' => [551, 'builtin_local', 'Backup Operators can override security restrictions for the sole purpose of backing up or restoring files', true],
        'Remote Desktop Users' => [555, 'builtin_local', 'Members in this group are granted the right to logon remotely', true],
        'Event Log Readers' => [573, 'builtin_local', 'Members of this group can read event logs from local machine', true],
    ];

    /** direct memberships besides the department groups of PEOPLE ("u:", "g:" references) */
    private const MEMBERS = [
        'Alle Mitarbeiter' => ['g:Geschäftsführung', 'g:Vertrieb', 'g:Buchhaltung', 'g:Technik', 'g:IT-Admins', 'u:l.richter', 'u:f.neumann', 'u:e.vogel'],
        'IT-Admins' => ['u:ext.itservice'],
        'Domain Admins' => ['u:Administrator', 'g:IT-Admins'],
        'Enterprise Admins' => ['u:Administrator'],
        'Schema Admins' => ['u:Administrator'],
        'Group Policy Creator Owners' => ['u:Administrator'],
        'Administrators' => ['u:Administrator', 'g:Domain Admins', 'g:Enterprise Admins'],
        'Users' => ['g:Domain Users'],
        'Guests' => ['u:Guest', 'g:Domain Guests'],
        'Remote Desktop Users' => ['g:IT-Admins'],
        'Event Log Readers' => ['g:IT-Admins'],
        'Denied RODC Password Replication Group' => ['g:Domain Admins', 'g:Enterprise Admins', 'g:Schema Admins', 'g:Group Policy Creator Owners', 'g:Domain Controllers', 'g:Cert Publishers', 'g:Read-only Domain Controllers'],
    ];

    /** computers: name → [OU path, os, os_version, description, IP, RID] */
    private const COMPUTERS = [
        'SRV-DC01' => ['Domain Controllers', 'Samba', '4.22.3-Debian', 'PK95 AD, Domänencontroller', '192.168.10.10', 1000],
        'SRV-FILE01' => ['Server', 'Samba', '4.22.3-Debian', 'PK95 File', '192.168.10.12', 1150],
        'PC-EMPFANG' => ['Computer/Arbeitsplätze', 'Windows 11 Pro', '10.0 (26100)', 'Empfang, Laura Richter', '192.168.10.101', 1151],
        'PC-BUCHHALTUNG1' => ['Computer/Arbeitsplätze', 'Windows 11 Pro', '10.0 (26100)', 'Buchhaltung, Lea Fischer', '192.168.10.102', 1152],
        'PC-BUCHHALTUNG2' => ['Computer/Arbeitsplätze', 'Windows 11 Pro', '10.0 (26100)', 'Buchhaltung, Julia Schäfer', '192.168.10.103', 1153],
        'PC-TECHNIK1' => ['Computer/Arbeitsplätze', 'Windows 11 Pro', '10.0 (22631)', 'CAD-Arbeitsplatz Konstruktion', '192.168.10.104', 1154],
        'NB-SCHMIDT' => ['Computer/Notebooks', 'Windows 11 Pro', '10.0 (26100)', 'Anna Schmidt', '192.168.10.121', 1155],
        'NB-WEBER' => ['Computer/Notebooks', 'Windows 11 Pro', '10.0 (26100)', 'Jonas Weber', '192.168.10.122', 1156],
        'NB-WAGNER' => ['Computer/Notebooks', 'Windows 11 Pro', '10.0 (26100)', 'Sabine Wagner', '192.168.10.123', 1157],
        'NB-HOFFMANN' => ['Computer/Notebooks', 'Windows 11 Pro', '10.0 (22631)', 'Michael Hoffmann', '192.168.10.124', 1158],
        'NB-KOCH' => ['Computer/Notebooks', 'Windows 11 Pro', '10.0 (26100)', 'Daniel Koch', '192.168.10.125', 1159],
        'MAC-BECKER' => ['Computer/Notebooks', 'macOS', '15.1', 'MacBook Pro, Thomas Becker', '192.168.10.126', 1160],
        'PC-TECHNIK2' => ['Computers', 'Windows 11 Pro', '10.0 (26100)', '', '192.168.10.105', 1161],
    ];

    /** @var array<string, mixed>|null built once per process */
    private ?array $world = null;

    public static function id(string $key): string
    {
        $h = md5('pk95-demo-ad:'.$key);

        return substr($h, 0, 8).'-'.substr($h, 8, 4).'-4'.substr($h, 13, 3).'-a'.substr($h, 17, 3).'-'.substr($h, 20, 12);
    }

    public static function ouId(string $path): string
    {
        return self::id('ou:'.$path);
    }

    public static function userId(string $username): string
    {
        return self::id('user:'.strtolower($username));
    }

    public static function groupId(string $name): string
    {
        return self::id('group:'.$name);
    }

    public static function computerId(string $name): string
    {
        return self::id('computer:'.strtoupper($name));
    }

    public static function gpoId(string $name): string
    {
        return match ($name) {
            'Default Domain Policy' => '31b2f340-016d-11d2-945f-00c04fb984f9',
            'Default Domain Controllers Policy' => '6ac1786c-016f-11d2-945f-00c04fb984f9',
            default => self::id('gpo:'.$name),
        };
    }

    public function manifest(): array
    {
        return [
            'id' => 'ad',
            'name' => 'PK95 AD',
            'version' => self::VERSION,
            'protocol' => 1,
            'icon' => 'key',
            'menu' => [
                ['key' => 'domain', 'label' => 'Domäne', 'icon' => 'server'],
                ['key' => 'users', 'label' => 'Benutzer', 'icon' => 'user'],
                ['key' => 'groups', 'label' => 'Gruppen', 'icon' => 'apps'],
                ['key' => 'computers', 'label' => 'Computer', 'icon' => 'cpu'],
                ['key' => 'ous', 'label' => 'Organisationseinheiten', 'icon' => 'box'],
                ['key' => 'gpo', 'label' => 'Gruppenrichtlinien', 'icon' => 'lock'],
                ['key' => 'dns', 'label' => 'DNS', 'icon' => 'globe'],
                ['key' => 'scripts', 'label' => 'Anmeldeskripte', 'icon' => 'terminal'],
            ],
            'capabilities' => ['events', 'backup'],
            'events' => ['ad.setup.done', 'ad.setup.failed', 'ad.samba.down', 'ad.samba.up', 'ad.user.locked_out', 'ad.dbcheck.failed'],
        ];
    }

    protected function get(string $path, array $query): mixed
    {
        $w = $this->world();

        switch ($path) {
            case '/api/setup':
                return $this->setup();
            case '/api/status':
                return $this->status();
            case '/api/time':
                return $this->time();
            case '/api/domain':
                return $this->domain();
            case '/api/domain/password-policy':
                return self::passwordPolicy();
            case '/api/domain/dbcheck':
                return self::dbcheck();
            case '/api/ous':
                return $this->tree();
            case '/api/users':
                return $this->listOf($w['users'], $query, ['username', 'display_name', 'email', 'upn'], fn ($u) => ($query['all'] ?? '') === '1' || $u['username'] !== 'krbtgt');
            case '/api/groups':
                return $this->listOf($w['groups'], $query, ['name', 'description', 'email'], fn ($g) => (($query['type'] ?? '') === '' || $g['type'] === $query['type'])
                    && (($query['scope'] ?? '') === '' || $g['scope'] === $query['scope']));
            case '/api/computers':
                return $this->listOf($w['computers'], $query, ['name', 'dns_hostname', 'description', 'os']);
            case '/api/gpos':
                return array_values(array_map(fn ($g) => $this->gpoItem($g), $w['gpos']));
            case '/api/gpos/catalog':
                return self::catalog();
            case '/api/dns/zones':
                return $this->zones();
            case '/api/scripts':
                return array_values(array_map(fn ($s) => ['name' => $s['name'], 'size' => strlen($s['content']), 'changed_at' => $s['changed_at']], self::scripts()));
        }

        if (preg_match('#^/api/users/([\w-]+)$#', $path, $m)) {
            return isset($w['users'][$m[1]]) ? $this->userDetails($m[1]) : null;
        }
        if (preg_match('#^/api/groups/([\w-]+)$#', $path, $m)) {
            return isset($w['groups'][$m[1]]) ? $this->groupDetails($m[1]) : null;
        }
        if (preg_match('#^/api/computers/([\w-]+)$#', $path, $m)) {
            return isset($w['computers'][$m[1]]) ? $this->computerDetails($m[1]) : null;
        }
        if (preg_match('#^/api/ous/([\w-]+)/gpo-inheritance$#', $path, $m)) {
            return isset($w['ous'][$m[1]]) ? $this->inheritance($m[1]) : null;
        }
        if (preg_match('#^/api/gpos/([\w-]+)/(drives|local-groups|printers|shortcuts)$#', $path, $m)) {
            return isset($w['gpos'][$m[1]]) ? ['items' => array_values($w['gpos'][$m[1]]['gpp'][$m[2]] ?? [])] : null;
        }
        if (preg_match('#^/api/gpos/([\w-]+)$#', $path, $m)) {
            return isset($w['gpos'][$m[1]]) ? $this->gpoDetails($m[1]) : null;
        }
        if (preg_match('#^/api/dns/zones/([^/]+)/records$#', $path, $m)) {
            return $this->records(rawurldecode($m[1]), $query);
        }
        if (preg_match('#^/api/scripts/(.+)$#', $path, $m)) {
            $name = rawurldecode($m[1]);
            foreach (self::scripts() as $s) {
                if ($s['name'] === $name) {
                    return $s + ['size' => strlen($s['content'])];
                }
            }
        }

        return null;
    }

    protected function write(string $method, string $path, array $body): mixed
    {
        $w = $this->world();

        if ($path === '/api/domain/password-policy') {
            return array_merge(self::passwordPolicy(), array_intersect_key($body, self::passwordPolicy()));
        }
        if ($path === '/api/time') {
            return ['servers' => array_values(array_map('strval', (array) ($body['servers'] ?? [])))] + $this->time();
        }
        if ($path === '/api/domain/dbcheck') {
            return self::created(['running' => true]);
        }
        if ($path === '/api/computers/odj') {
            $name = strtoupper((string) ($body['name'] ?? self::FILE_SERVER));
            $id = self::computerId($name);
            $computer = isset($w['computers'][$id]) ? $this->computerDetails($id) : ['id' => $id, 'name' => $name];

            return [
                'computer' => $computer,
                'created' => ! isset($w['computers'][$id]),
                'odj' => base64_encode('PK95-DEMO-ODJ:'.$name.':'.self::REALM.':'.md5($name)),
                'domain' => ['realm' => self::REALM, 'netbios_domain' => self::NETBIOS, 'dc' => ['hostname' => self::DC_HOST, 'ip' => self::DC_IP]],
            ];
        }
        if ($method === 'PUT' && preg_match('#^/api/gpos/([\w-]+)/(drives|local-groups|printers|shortcuts)$#', $path, $m)) {
            return $this->savedPreferences($m[2], (array) ($body['items'] ?? []));
        }
        if ($method === 'POST' && $path === '/api/ous') {
            $parent = $w['ous'][(string) ($body['parent_id'] ?? '')] ?? $w['ous'][self::ouId('')];
            $name = (string) ($body['name'] ?? '');
            $childPath = ltrim($parent['path'].'/'.$name, '/');

            return self::created(['id' => self::ouId($childPath), 'name' => $name, 'dn' => self::dn('OU='.$name, $parent['path']), 'type' => 'ou',
                'description' => (string) ($body['description'] ?? ''), 'path' => $childPath, 'parent_id' => $parent['id'],
                'protected' => false, 'block_inheritance' => false, 'children' => []]);
        }
        if ($method === 'POST' && $path === '/api/users') {
            $username = (string) ($body['username'] ?? '');

            return self::created(['id' => self::userId($username), 'username' => $username,
                'display_name' => (string) (($body['display_name'] ?? '') ?: trim(($body['given_name'] ?? '').' '.($body['surname'] ?? '')))]);
        }
        if ($method === 'POST' && $path === '/api/groups') {
            return self::created(['id' => self::groupId((string) ($body['name'] ?? '')), 'name' => (string) ($body['name'] ?? '')]);
        }
        if ($method === 'POST' && $path === '/api/gpos') {
            return self::created(['id' => self::gpoId((string) ($body['name'] ?? '')), 'name' => (string) ($body['name'] ?? ''), 'links' => []]);
        }
        if ($method === 'DELETE' || str_ends_with($path, '/unlock') || str_ends_with($path, '/password')) {
            return self::noContent();
        }

        return parent::write($method, $path, $body);
    }

    // ---- domain, status, time -----------------------------------------------------------

    private function setup(): array
    {
        $done = self::agoTs(92 * self::DAY) * 1000;

        return [
            'state' => 'ready', 'error' => '', 'started_at' => $done - 71000, 'finished_at' => $done, 'log' => [],
            'defaults' => ['hostname' => self::DC_HOST, 'host_ips' => [self::DC_IP], 'dns_forwarder' => '127.0.0.1'],
            'domain' => ['realm' => self::REALM, 'netbios_domain' => self::NETBIOS, 'hostname' => self::DC_HOST, 'host_ip' => self::DC_IP],
        ];
    }

    private function status(): array
    {
        $started = self::agoTs(26 * self::DAY) * 1000;

        return [
            'version' => self::VERSION,
            'core_mode' => true,
            'state' => 'ready',
            'started_at' => $started,
            'samba' => ['state' => 'running', 'pid' => 41, 'since' => $started + 3000, 'restarts' => 0, 'last_exit' => '',
                'services' => ['ldap' => true, 'kerberos' => true, 'smb' => true, 'dns' => true]],
            'ntp' => $this->ntp(),
            'domain' => ['realm' => self::REALM, 'netbios_domain' => self::NETBIOS, 'hostname' => self::DC_HOST, 'host_ip' => self::DC_IP],
        ];
    }

    /** ntp object of /api/status and /api/domain, with the compact clock (1.4.0) */
    private function ntp(): array
    {
        $time = $this->time();

        return ['running' => true, 'available' => true, 'message' => '',
            'time' => array_intersect_key($time, array_flip(['now', 'offset_ms', 'source', 'synchronized', 'status', 'message']))];
    }

    private function time(): array
    {
        return [
            'now' => Carbon::now('UTC')->format('Y-m-d\TH:i:s.v\Z'),
            'servers' => ['de.pool.ntp.org', 'ptbtime1.ptb.de'],
            'sources' => [
                ['address' => '192.0.2.123', 'name' => 'de.pool.ntp.org', 'stratum' => 2, 'reachable' => true, 'selected' => true, 'offset_ms' => 1.4, 'last_rx_s' => 33],
                ['address' => '198.51.100.17', 'name' => 'de.pool.ntp.org', 'stratum' => 2, 'reachable' => true, 'selected' => false, 'offset_ms' => 2.9, 'last_rx_s' => 41],
                ['address' => '203.0.113.40', 'name' => 'de.pool.ntp.org', 'stratum' => 3, 'reachable' => true, 'selected' => false, 'offset_ms' => -0.8, 'last_rx_s' => 58],
                ['address' => '192.0.2.108', 'name' => 'ptbtime1.ptb.de', 'stratum' => 1, 'reachable' => true, 'selected' => false, 'offset_ms' => 1.6, 'last_rx_s' => 27],
            ],
            'synchronized' => true,
            'offset_ms' => 1.4,
            'source' => 'de.pool.ntp.org',
            'status' => 'ok',
            'message' => '',
            'serving' => ['running' => true, 'available' => true, 'message' => ''],
        ];
    }

    private function domain(): array
    {
        $w = $this->world();
        $ous = count(array_filter($w['ous'], fn ($o) => $o['type'] === 'ou'));
        $users = count(array_filter($w['users'], fn ($u) => $u['username'] !== 'krbtgt'));

        return [
            'realm' => self::REALM,
            'kerberos_realm' => strtoupper(self::REALM),
            'netbios_domain' => self::NETBIOS,
            'base_dn' => self::BASE_DN,
            'sid' => self::DOMAIN_SID,
            'dc' => ['hostname' => self::DC_HOST, 'fqdn' => self::DC_HOST.'.'.self::REALM, 'ip' => self::DC_IP],
            'domain_level' => '2008_R2',
            'forest_level' => '2008_R2',
            'samba_version' => '4.22.3-Debian',
            'fsmo' => array_fill_keys(['schema', 'naming', 'pdc', 'rid', 'infrastructure', 'domain_dns', 'forest_dns'], self::DC_HOST),
            'upn_suffixes' => [self::REALM],
            'counts' => ['users' => $users, 'groups' => count($w['groups']), 'computers' => count($w['computers']), 'ous' => $ous, 'gpos' => count($w['gpos'])],
            'dns_forwarder' => '127.0.0.1',
            'dns_port' => 5300,
            'ntp' => $this->ntp(),
            'warnings' => [],
            'resolver' => ['ok' => true, 'nameserver' => '127.0.0.1', 'message' => ''],
            'idmap' => ['xid_range' => [20000, 59999], 'rfc2307_range' => [10000, 19999], 'next_xid' => 20087, 'allocated' => 87, 'ok' => true, 'message' => ''],
        ];
    }

    private static function passwordPolicy(): array
    {
        return ['min_length' => 10, 'complexity' => true, 'history_length' => 24, 'max_age_days' => 180, 'min_age_days' => 1,
            'lockout_threshold' => 5, 'lockout_duration_minutes' => 15, 'lockout_window_minutes' => 15];
    }

    /** the daily check at 03:30 local time, last night */
    private static function dbcheck(): array
    {
        $at = Carbon::now(Format::timezone())->setTime(3, 30);
        if ($at->isFuture()) {
            $at->subDay();
        }
        $started = $at->getTimestampMs();

        return ['running' => false, 'fix' => false, 'started_at' => $started, 'finished_at' => $started + 14200, 'ok' => true, 'errors' => 0,
            'output' => "Checking 4127 objects\nChecked 4127 objects (0 errors)\n"];
    }

    // ---- directory ----------------------------------------------------------------------

    /** @return array{ous: array, users: array, groups: array, computers: array, gpos: array, members: array} */
    private function world(): array
    {
        if ($this->world !== null) {
            return $this->world;
        }

        $ous = [];
        foreach (self::OUS as $path => [$type, $description, $block]) {
            $name = $path === '' ? self::REALM : basename($path);
            $parent = $path === '' ? '' : (str_contains($path, '/') ? dirname($path) : '');
            $ous[self::ouId($path)] = [
                'id' => self::ouId($path), 'name' => $name, 'dn' => $path === '' ? self::BASE_DN : self::ouDn($path),
                'type' => $type, 'description' => $description, 'path' => $path, 'parent_id' => $path === '' ? '' : self::ouId($parent),
                'protected' => $type !== 'ou' || $path === 'Domain Controllers', 'block_inheritance' => $block,
            ];
        }

        // direct memberships: group name → member references
        $members = self::MEMBERS;
        $users = [];
        $special = [
            ['Administrator', '', '', 'Built-in account for administering the computer/domain', 'Users', 500, ['builtin' => true, 'display' => 'Administrator']],
            ['Guest', '', '', 'Built-in account for guest access to the computer/domain', 'Users', 501, ['builtin' => true, 'enabled' => false, 'display' => 'Guest', 'never_logged_on' => true]],
            ['krbtgt', '', '', 'Key Distribution Center Service Account', 'Users', 502, ['builtin' => true, 'enabled' => false, 'display' => 'krbtgt', 'never_logged_on' => true]],
            ['svc-scanner', 'Scanner', 'Drucker EG', 'Scan-to-Folder des Multifunktionsgeräts drucker-eg (\\\\srv-file01\\Scans)', 'Benutzer', 1109, ['never_expires' => true, 'display' => 'Scanner Drucker EG']],
            ['ext.itservice', 'IT-Service', 'Nord', 'Externer Dienstleister, Fernwartung nur nach Freigabe aktivieren', 'Benutzer', 1140, ['enabled' => false, 'display' => 'IT-Service Nord (extern)']],
        ];
        foreach ($special as [$username, $given, $surname, $description, $ou, $rid, $extra]) {
            $users[self::userId($username)] = $this->user($username, $given, $surname, $description, $ou, $rid, $extra);
        }
        foreach (self::PEOPLE as $i => $person) {
            [$username, $given, $surname, $description, $groups] = $person;
            $extra = $person[5] ?? [];
            $users[self::userId($username)] = $this->user($username, $given, $surname, $description, 'Benutzer', 1110 + $i, $extra + ['email' => true, 'home' => true]);
            foreach ($groups as $group) {
                $members[$group][] = 'u:'.$username;
            }
        }
        uasort($users, fn ($a, $b) => strcasecmp(self::sortKey($a['display_name']), self::sortKey($b['display_name'])));

        $groups = [];
        foreach (self::GROUPS as $name => [$rid, $description, $email]) {
            $groups[self::groupId($name)] = self::group($name, $rid, 'global', $description, $email, 'Gruppen', false);
        }
        foreach (self::BUILTIN_GROUPS as $name => [$rid, $scope, $description, $inBuiltin]) {
            $groups[self::groupId($name)] = self::group($name, $rid, $scope, $description, '', $inBuiltin ? 'Builtin' : 'Users', true);
        }
        foreach (['DnsAdmins' => [1101, 'domain_local', 'DNS Administrators Group'], 'DnsUpdateProxy' => [1102, 'global', 'DNS clients who are permitted to perform dynamic updates on behalf of some other clients (such as DHCP servers).']] as $name => [$rid, $scope, $description]) {
            $groups[self::groupId($name)] = self::group($name, $rid, $scope, $description, '', 'Users', false);
        }

        $computers = [];
        foreach (self::COMPUTERS as $name => [$ou, $os, $osVersion, $description, , $rid]) {
            $rng = self::rng('ad:computer:'.$name);
            $computers[self::computerId($name)] = [
                'id' => self::computerId($name), 'name' => $name, 'dns_hostname' => strtolower($name).'.'.self::REALM,
                'os' => $os, 'os_version' => $osVersion, 'description' => $description, 'enabled' => true, 'is_dc' => $ou === 'Domain Controllers',
                'ou_id' => self::ouId($ou), 'ou_path' => $ou,
                'last_logon' => self::ms(match ($name) {
                    'SRV-DC01', 'SRV-FILE01' => $rng->getInt(2 * 3600, 5 * self::DAY),
                    'PC-TECHNIK2' => 3 * 3600 + 1200,
                    default => $rng->getInt(15 * 60, 4 * self::DAY),
                }),
                'created_at' => self::ms(match ($name) {
                    'SRV-DC01' => 92 * self::DAY,
                    'SRV-FILE01' => 91 * self::DAY,
                    'PC-TECHNIK2' => 4 * 3600,
                    default => $rng->getInt(60, 88) * self::DAY,
                }),
                'rid' => $rid,
            ];
        }

        $this->world = ['ous' => $ous, 'users' => $users, 'groups' => $groups, 'computers' => $computers, 'members' => $members];
        $this->world['gpos'] = $this->gpos();
        foreach ($this->world['groups'] as $id => $group) {
            $this->world['groups'][$id]['member_count'] = count($this->members($group['name']));
        }

        return $this->world;
    }

    /** @param  array<string, mixed>  $extra */
    private function user(string $username, string $given, string $surname, string $description, string $ou, int $rid, array $extra): array
    {
        $rng = self::rng('ad:user:'.$username);
        $display = $extra['display'] ?? trim($given.' '.$surname);
        $enabled = $extra['enabled'] ?? true;
        $lastLogon = match (true) {
            ! empty($extra['never_logged_on']) => 0,
            ! $enabled => self::ms($rng->getInt(60, 75) * self::DAY),
            $username === 'Administrator' => self::ms(12 * self::DAY + 3600),
            $username === 'svc-scanner' => self::ms($rng->getInt(10 * 60, 3 * 3600)),
            default => self::ms($rng->getInt(20 * 60, 3 * self::DAY)),
        };
        $created = match (true) {
            ! empty($extra['builtin']) => 92 * self::DAY,
            $username === 'e.vogel' => 2 * self::DAY + 5 * 3600,
            default => $rng->getInt(85, 91) * self::DAY,
        };

        return [
            'id' => self::userId($username), 'username' => $username, 'upn' => $username.'@'.self::REALM,
            'display_name' => $display, 'given_name' => $given, 'surname' => $surname,
            'email' => ! empty($extra['email']) ? $username.'@muster.example' : '', 'description' => $description,
            'ou_id' => self::ouId($ou), 'ou_path' => $ou,
            'enabled' => $enabled, 'locked' => (bool) ($extra['locked'] ?? false), 'must_change_password' => (bool) ($extra['must_change'] ?? false),
            'password_never_expires' => (bool) ($extra['never_expires'] ?? ($username === 'Administrator')), 'expires_at' => 0,
            'last_logon' => $lastLogon, 'builtin' => (bool) ($extra['builtin'] ?? false), 'protected' => (bool) ($extra['builtin'] ?? false),
            // details only
            '_rid' => $rid, '_created' => $created, '_home' => (bool) ($extra['home'] ?? false),
        ];
    }

    private static function group(string $name, int $rid, string $scope, string $description, string $email, string $ou, bool $builtin): array
    {
        return [
            'id' => self::groupId($name), 'name' => $name, 'description' => $description, 'email' => $email,
            'type' => 'security', 'scope' => $scope, 'ou_id' => self::ouId($ou), 'ou_path' => $ou, 'member_count' => 0,
            'sid' => $scope === 'builtin_local' ? 'S-1-5-32-'.$rid : self::DOMAIN_SID.'-'.$rid,
            'builtin' => $builtin, 'protected' => $builtin, '_rid' => $rid,
        ];
    }

    /** without the internal "_" fields */
    private static function strip(array $item): array
    {
        return array_filter($item, fn ($key) => ! str_starts_with((string) $key, '_') && $key !== 'rid' && $key !== 'gpp' && $key !== 'settings' && $key !== 'other', ARRAY_FILTER_USE_KEY);
    }

    /**
     * {items, total} with search, ou_id (+ recursive) and an extra filter, as the list routes answer.
     *
     * @param  array<string, array<string, mixed>>  $items
     * @param  array<string, mixed>  $query
     * @param  list<string>  $searchIn
     */
    private function listOf(array $items, array $query, array $searchIn, ?callable $filter = null): array
    {
        $search = mb_strtolower(trim((string) ($query['search'] ?? '')));
        $ouId = (string) ($query['ou_id'] ?? '');
        $ou = $ouId !== '' ? ($this->world()['ous'][$ouId] ?? null) : null;
        $recursive = ($query['recursive'] ?? '') === '1';

        $out = [];
        foreach ($items as $item) {
            if ($filter !== null && ! $filter($item)) {
                continue;
            }
            if ($search !== '' && ! str_contains(mb_strtolower(implode(' ', array_map(fn ($k) => (string) ($item[$k] ?? ''), $searchIn))), $search)) {
                continue;
            }
            if ($ouId !== '') {
                if ($ou === null) {
                    continue;
                }
                $in = $item['ou_path'] === $ou['path'] || ($recursive && ($ou['path'] === '' || str_starts_with($item['ou_path'].'/', $ou['path'].'/')));
                if (! $in) {
                    continue;
                }
            }
            $out[] = self::strip($item);
        }

        return ['items' => $out, 'total' => count($out)];
    }

    /** the OU tree, children sorted by name */
    private function tree(?string $id = null): array
    {
        $ous = $this->world()['ous'];
        $id ??= self::ouId('');
        $node = $ous[$id];
        $children = array_values(array_filter($ous, fn ($o) => $o['parent_id'] === $id && $o['id'] !== $id));
        usort($children, fn ($a, $b) => strcasecmp($a['name'], $b['name']));
        $node['children'] = array_map(fn ($c) => $this->tree($c['id']), $children);

        return $node;
    }

    /**
     * Direct members of a group as references, the primary-group accounts included ("p:" prefix).
     *
     * @return list<string>
     */
    private function members(string $group): array
    {
        $w = $this->world;
        $refs = $w['members'][$group] ?? [];
        $primary = match ($group) {
            'Domain Users' => array_map(fn ($u) => 'p:u:'.$u['username'], array_filter($w['users'], fn ($u) => ! in_array($u['username'], ['Guest'], true))),
            'Domain Guests' => ['p:u:Guest'],
            'Domain Computers' => array_map(fn ($c) => 'p:c:'.$c['name'], array_filter($w['computers'], fn ($c) => ! $c['is_dc'])),
            'Domain Controllers' => array_map(fn ($c) => 'p:c:'.$c['name'], array_filter($w['computers'], fn ($c) => $c['is_dc'])),
            default => [],
        };

        return [...$refs, ...array_values($primary)];
    }

    /** @return array{id: string, name: string, username?: string, kind: string, builtin: bool, primary?: bool}|null */
    private function member(string $ref): ?array
    {
        $w = $this->world();
        $primary = str_starts_with($ref, 'p:');
        $ref = $primary ? substr($ref, 2) : $ref;
        [$kind, $name] = explode(':', $ref, 2);
        $item = match ($kind) {
            'u' => $w['users'][self::userId($name)] ?? null,
            'g' => $w['groups'][self::groupId($name)] ?? null,
            'c' => $w['computers'][self::computerId($name)] ?? null,
            default => null,
        };
        if ($item === null) {
            return null;
        }

        return match ($kind) {
            'u' => ['id' => $item['id'], 'name' => $item['display_name'], 'username' => $item['username'], 'kind' => 'user', 'builtin' => $item['builtin']],
            'g' => ['id' => $item['id'], 'name' => $item['name'], 'kind' => 'group', 'builtin' => $item['builtin']],
            default => ['id' => $item['id'], 'name' => $item['name'], 'username' => $item['name'].'$', 'kind' => 'computer', 'builtin' => false],
        } + ($primary ? ['primary' => true] : []);
    }

    /** @return list<string> names of the groups a reference is a direct (non-primary) member of */
    private function memberOf(string $ref): array
    {
        $out = [];
        foreach ($this->world()['members'] as $group => $refs) {
            if (in_array($ref, $refs, true)) {
                $out[] = $group;
            }
        }
        sort($out);

        return $out;
    }

    private function groupRef(string $name): array
    {
        $g = $this->world()['groups'][self::groupId($name)];

        return ['id' => $g['id'], 'name' => $g['name'], 'scope' => $g['scope'], 'type' => $g['type'], 'builtin' => $g['builtin']];
    }

    private function userDetails(string $id): array
    {
        $u = $this->world()['users'][$id];
        $rng = self::rng('ad:user-details:'.$u['username']);
        $created = self::ms($u['_created']);
        $passwordSet = $u['username'] === 'e.vogel' ? $created : self::ms(min($u['_created'], $rng->getInt(3, 170) * self::DAY));
        $groups = array_map(fn ($g) => $this->groupRef($g), $this->memberOf('u:'.$u['username']));
        $primary = $u['username'] === 'Guest' ? 'Domain Guests' : 'Domain Users';

        return self::strip($u) + [
            'dn' => 'CN='.$u['display_name'].','.self::ouDn($u['ou_path']),
            'sid' => self::DOMAIN_SID.'-'.$u['_rid'],
            'created_at' => $created,
            'changed_at' => self::ms($u['locked'] ? 9 * 3600 : $rng->getInt(1, 20) * self::DAY),
            'password_last_set' => $passwordSet,
            'bad_password_count' => $u['locked'] ? 5 : ($rng->getInt(0, 9) === 0 ? 1 : 0),
            'locked_at' => $u['locked'] ? self::ms(9 * 3600) : 0,
            'profile_path' => '',
            'home_directory' => $u['_home'] ? '\\\\'.self::FILE_SERVER.'\\home\\'.$u['username'] : '',
            'home_drive' => $u['_home'] ? 'H:' : '',
            'script_path' => $u['_home'] ? 'logon.bat' : '',
            'primary_group' => ['id' => self::groupId($primary), 'name' => $primary],
            'groups' => $groups,
        ];
    }

    private function groupDetails(string $id): array
    {
        $g = $this->world()['groups'][$id];
        $members = array_values(array_filter(array_map(fn ($ref) => $this->member($ref), $this->members($g['name']))));
        // groups first, then by name
        usort($members, fn ($a, $b) => [$a['kind'] === 'group' ? 0 : 1, mb_strtolower(self::sortKey($a['name']))]
            <=> [$b['kind'] === 'group' ? 0 : 1, mb_strtolower(self::sortKey($b['name']))]);
        $effective = [];
        $this->collectUsers($g['name'], $effective, []);
        uasort($effective, fn ($a, $b) => strcasecmp(self::sortKey($a['name']), self::sortKey($b['name'])));

        return self::strip($g) + [
            'dn' => 'CN='.$g['name'].','.self::ouDn($g['ou_path']),
            'members' => $members,
            'member_of' => array_map(fn ($n) => ['id' => self::groupId($n), 'name' => $n], $this->memberOf('g:'.$g['name'])),
            'effective_users' => array_values($effective),
        ];
    }

    /** @param  array<string, array{id: string, name: string, username: string}>  $out */
    private function collectUsers(string $group, array &$out, array $seen): void
    {
        if (isset($seen[$group])) {
            return;
        }
        $seen[$group] = true;
        foreach ($this->members($group) as $ref) {
            $ref = str_starts_with($ref, 'p:') ? substr($ref, 2) : $ref;
            [$kind, $name] = explode(':', $ref, 2);
            if ($kind === 'g') {
                $this->collectUsers($name, $out, $seen);
            } elseif ($kind === 'u' && ($u = $this->world['users'][self::userId($name)] ?? null) !== null) {
                $out[$u['id']] = ['id' => $u['id'], 'name' => $u['display_name'], 'username' => $u['username']];
            }
        }
    }

    private function computerDetails(string $id): array
    {
        $c = $this->world()['computers'][$id];
        $groups = $c['is_dc']
            ? [['id' => self::groupId('Domain Controllers'), 'name' => 'Domain Controllers'], ['id' => self::groupId('Denied RODC Password Replication Group'), 'name' => 'Denied RODC Password Replication Group']]
            : [['id' => self::groupId('Domain Computers'), 'name' => 'Domain Computers']];

        return self::strip($c) + [
            'dn' => 'CN='.$c['name'].','.self::ouDn($c['ou_path']),
            'sid' => self::DOMAIN_SID.'-'.$c['rid'],
            'groups' => $groups,
        ];
    }

    // ---- Group Policy -------------------------------------------------------------------

    /** @return array<string, array<string, mixed>> id → GPO with internal settings, preferences and other_settings */
    private function gpos(): array
    {
        $gpp = fn (string $group, bool $not = false) => ['group_id' => self::groupId($group), 'group_name' => $group, 'not' => $not];
        $file = '\\\\'.self::FILE_SERVER;
        $intranet = 'https://wiki.muster.example';

        // name → [links [path, order, enforced, enabled], status, version [computer, user], age days, settings, preferences, other]
        $defs = [
            'Default Domain Policy' => [[['', 2, false, true]], 'enabled', [6, 0], 92, [], [], ['computer' => 3, 'user' => 0, 'extensions' => ['Sicherheit']]],
            'Default Domain Controllers Policy' => [[['Domain Controllers', 1, false, true]], 'enabled', [2, 0], 92, [], [], ['computer' => 11, 'user' => 0, 'extensions' => ['Sicherheit']]],
            'Kennwortrichtlinie' => [[['', 1, true, true]], 'enabled', [9, 2], 41,
                ['screen_lock_minutes' => 10, 'hide_last_username' => true],
                [], ['computer' => 7, 'user' => 0, 'extensions' => ['Sicherheit']]],
            'Basisschutz Clients' => [[['Computer', 1, false, true]], 'user_disabled', [14, 0], 9, [
                'firewall_enabled' => true, 'defender_realtime' => true, 'defender_pua' => true, 'autorun_off' => true,
                'llmnr_off' => true, 'netbios_off' => true, 'rdp_allow' => true, 'rdp_require_nla' => true,
                'consumer_features_off' => true, 'telemetry_level' => 1,
                'edge_homepage' => $intranet, 'edge_startup_urls' => $intranet."\nhttps://nextcloud.muster.example", 'edge_password_manager_off' => true,
                'logon_banner_title' => 'Muster GmbH – Hinweis zur Nutzung',
                'logon_banner_text' => 'Dieses Gerät ist nur für Beschäftigte der Muster GmbH bestimmt. Anmeldungen werden protokolliert. Bei Fragen: IT, Durchwahl -150.',
                'startup_scripts' => [['path' => '\\\\'.self::REALM.'\\NETLOGON\\inventar.ps1', 'parameters' => '-Ziel '.$file.'\\Allgemein\\IT\\Inventar']],
            ], ['local-groups' => [
                ['group' => 'administrators', 'members' => [['g', 'IT-Admins'], ['g', 'Domain Admins']], 'remove_other_users' => true, 'remove_other_groups' => false, 'target' => null, 'age' => 9],
                ['group' => 'remote_desktop_users', 'members' => [['g', 'IT-Admins']], 'remove_other_users' => false, 'remove_other_groups' => false, 'target' => null, 'age' => 30],
            ]], ['computer' => 0, 'user' => 0, 'extensions' => []]],
            'Windows Update' => [[['Computer', 2, false, true], ['Server', 1, false, true]], 'user_disabled', [5, 0], 63,
                ['windows_update_mode' => 'auto', 'windows_update_day' => 0, 'windows_update_hour' => 12],
                [], ['computer' => 0, 'user' => 0, 'extensions' => []]],
            'Energie Notebooks' => [[['Computer/Notebooks', 1, false, true]], 'user_disabled', [3, 0], 55,
                ['display_off_ac_minutes' => 15, 'display_off_dc_minutes' => 5, 'sleep_ac_minutes' => 60, 'sleep_dc_minutes' => 20],
                [], ['computer' => 0, 'user' => 0, 'extensions' => []]],
            'USB-Speicher sperren' => [[['Computer/Arbeitsplätze', 1, false, false]], 'enabled', [2, 0], 17,
                ['removable_storage_deny' => true], [], ['computer' => 0, 'user' => 0, 'extensions' => []]],
            'Netzlaufwerke' => [[['Benutzer', 1, false, true]], 'computer_disabled', [0, 8], 12, [], ['drives' => [
                ['letter' => 'G', 'path' => $file.'\\Allgemein', 'label' => 'Allgemein', 'target' => null, 'age' => 80],
                ['letter' => 'S', 'path' => $file.'\\Scans', 'label' => 'Scans', 'target' => null, 'age' => 80],
                ['letter' => 'B', 'path' => $file.'\\Buchhaltung', 'label' => 'Buchhaltung', 'target' => $gpp('Buchhaltung'), 'age' => 79],
                ['letter' => 'T', 'path' => $file.'\\Technik', 'label' => 'Technik', 'target' => $gpp('Technik'), 'age' => 12],
            ]], ['computer' => 0, 'user' => 0, 'extensions' => []]],
            'Laufwerke Vertrieb' => [[['Benutzer', 2, false, true]], 'enabled', [0, 4], 6, [], ['drives' => [
                ['letter' => 'V', 'path' => $file.'\\Vertrieb', 'label' => 'Vertrieb', 'target' => $gpp('Vertrieb'), 'age' => 78],
                ['letter' => 'P', 'path' => $file.'\\Vertrieb\\Preislisten', 'label' => 'Preislisten', 'target' => $gpp('Vertrieb'), 'age' => 6, 'action' => 'replace'],
            ]], ['computer' => 0, 'user' => 0, 'extensions' => []]],
            'Drucker EG' => [[['Benutzer', 3, false, true]], 'enabled', [0, 3], 21, [], ['printers' => [
                ['path' => $file.'\\Drucker-EG', 'default' => true, 'target' => $gpp('Technik', true), 'age' => 21],
                ['path' => $file.'\\Farbe-EG', 'default' => false, 'target' => null, 'age' => 70],
            ]], ['computer' => 0, 'user' => 0, 'extensions' => []]],
            'Drucker OG' => [[['Benutzer', 4, false, true]], 'enabled', [0, 2], 70, [], ['printers' => [
                ['path' => $file.'\\Drucker-OG', 'default' => true, 'target' => $gpp('Technik'), 'age' => 70],
            ]], ['computer' => 0, 'user' => 0, 'extensions' => []]],
            'Desktop und Verknüpfungen' => [[['Benutzer', 5, false, true]], 'enabled', [0, 11], 2, [
                'wallpaper_path' => '\\\\'.self::REALM.'\\NETLOGON\\hintergrund.jpg', 'wallpaper_style' => 'fill',
                'deny_registry_tools' => true,
                'logon_scripts' => [['path' => '\\\\'.self::REALM.'\\NETLOGON\\logon.bat', 'parameters' => ''], ['path' => '\\\\'.self::REALM.'\\NETLOGON\\signatur.ps1', 'parameters' => '']],
            ], ['shortcuts' => [
                ['name' => 'Intranet', 'target_type' => 'url', 'target_path' => $intranet, 'location' => 'desktop', 'target' => null, 'age' => 75],
                ['name' => 'Nextcloud', 'target_type' => 'url', 'target_path' => 'https://nextcloud.muster.example', 'location' => 'desktop', 'target' => null, 'age' => 75],
                ['name' => 'Passwort-Tresor', 'target_type' => 'url', 'target_path' => 'https://vault.muster.example', 'location' => 'desktop', 'target' => null, 'age' => 40],
                ['name' => 'Allgemein', 'target_type' => 'file', 'target_path' => $file.'\\Allgemein', 'location' => 'desktop', 'target' => null, 'age' => 75],
                ['name' => 'Paperless', 'target_type' => 'url', 'target_path' => 'https://paperless.muster.example', 'location' => 'start_menu', 'target' => $gpp('Buchhaltung'), 'age' => 2],
                ['name' => 'Gitea', 'target_type' => 'url', 'target_path' => 'https://git.muster.example', 'location' => 'start_menu', 'target' => $gpp('Technik'), 'age' => 33],
                ['name' => 'Status der Dienste', 'target_type' => 'url', 'target_path' => 'https://status.muster.example', 'location' => 'start_menu', 'target' => null, 'age' => 33],
            ]], ['computer' => 0, 'user' => 0, 'extensions' => []]],
        ];

        $gpos = [];
        foreach ($defs as $name => [$links, $status, [$vc, $vu], $age, $settings, $prefs, $other]) {
            $id = self::gpoId($name);
            $rng = self::rng('ad:gpo:'.$name);
            $builtin = str_starts_with($name, 'Default Domain');
            $items = [];
            foreach (['drives', 'local-groups', 'printers', 'shortcuts'] as $list) {
                $items[$list] = array_values(array_map(fn ($item, $i) => $this->preference($list, $name, $i, $item), $prefs[$list] ?? [], array_keys($prefs[$list] ?? [])));
            }
            $gpos[$id] = [
                'id' => $id,
                'guid' => '{'.strtoupper($id).'}',
                'name' => $name,
                'status' => $status,
                'builtin' => $builtin,
                'created_at' => self::ms(max($age, $builtin ? 92 : $rng->getInt($age, 88)) * self::DAY),
                'changed_at' => self::ms($age * self::DAY - $rng->getInt(0, 6 * 3600)),
                'version' => ['computer' => $vc, 'user' => $vu],
                'links' => array_map(fn ($l) => $this->link($l), $links),
                'sysvol_ok' => true,
                'settings' => $settings,
                'gpp' => $items,
                'other' => $other,
            ];
        }
        uasort($gpos, fn ($a, $b) => strcasecmp($a['name'], $b['name']));

        return $gpos;
    }

    /** @param  array{0: string, 1: int, 2: bool, 3: bool}  $l */
    private function link(array $l): array
    {
        $ou = $this->world['ous'][self::ouId($l[0])];

        return ['target_id' => $ou['id'], 'target_name' => $ou['name'], 'target_type' => $ou['type'], 'target_path' => $ou['path'],
            'enabled' => $l[3], 'enforced' => $l[2], 'order' => $l[1]];
    }

    /** a preferences item in the API shape */
    private function preference(string $list, string $gpo, int $index, array $item): array
    {
        $base = ['uid' => '{'.strtoupper(self::id('gpp:'.$gpo.':'.$list.':'.$index)).'}'];
        $fields = match ($list) {
            'drives' => ['letter' => $item['letter'], 'first_available' => false, 'path' => $item['path'], 'label' => $item['label'],
                'action' => $item['action'] ?? 'update', 'reconnect' => true, 'visibility' => 'unchanged'],
            'printers' => ['path' => $item['path'], 'action' => 'update', 'default' => $item['default']],
            'shortcuts' => ['name' => $item['name'], 'target_type' => $item['target_type'], 'target_path' => $item['target_path'], 'location' => $item['location'],
                'arguments' => '', 'icon_path' => '', 'icon_index' => 0, 'action' => 'update'],
            default => ['group' => $item['group'],
                'members' => array_map(fn ($m) => ['id' => self::groupId($m[1]), 'name' => self::NETBIOS.'\\'.$m[1], 'kind' => 'group', 'action' => 'add'], $item['members']),
                'remove_other_users' => $item['remove_other_users'], 'remove_other_groups' => $item['remove_other_groups']],
        };

        return $base + $fields + [
            'target' => $item['target'],
            'changed_at' => self::ms($item['age'] * self::DAY + $index * 300),
            'readonly' => false,
            'warning' => '',
        ];
    }

    private function gpoItem(array $gpo): array
    {
        $counts = ['drives' => count($gpo['gpp']['drives']), 'local_groups' => count($gpo['gpp']['local-groups']),
            'printers' => count($gpo['gpp']['printers']), 'shortcuts' => count($gpo['gpp']['shortcuts'])];

        return self::strip($gpo) + ['drive_count' => $counts['drives'], 'preference_counts' => $counts];
    }

    private function gpoDetails(string $id): array
    {
        $gpo = $this->world()['gpos'][$id];

        return $this->gpoItem($gpo) + [
            'settings' => array_merge(array_fill_keys(array_column(self::catalog(), 'key'), null), $gpo['settings']),
            'other_settings' => $gpo['other'],
        ];
    }

    /** resulting GPO order for objects in a container, as the GPMC tab "Gruppenrichtlinienvererbung" */
    private function inheritance(string $ouId): array
    {
        $w = $this->world();
        $chain = [];
        for ($id = $ouId; $id !== ''; $id = $w['ous'][$id]['parent_id']) {
            $chain[] = $w['ous'][$id];
        }
        // links per container, by link order
        $linksOn = function (string $containerId) use ($w): array {
            $out = [];
            foreach ($w['gpos'] as $gpo) {
                foreach ($gpo['links'] as $link) {
                    if ($link['target_id'] === $containerId && $link['enabled'] && $gpo['status'] !== 'disabled') {
                        $out[] = ['gpo' => $gpo, 'link' => $link];
                    }
                }
            }
            usort($out, fn ($a, $b) => $a['link']['order'] <=> $b['link']['order']);

            return $out;
        };

        $enforced = [];
        $normal = [];
        $blocked = false;
        foreach ($chain as $level => $container) {
            foreach ($linksOn($container['id']) as $entry) {
                if ($entry['link']['enforced']) {
                    $enforced[] = [$level, $container, $entry];
                } elseif (! $blocked) {
                    $normal[] = [$level, $container, $entry];
                }
            }
            $blocked = $blocked || $container['block_inheritance'];
        }
        // enforced: the domain first (the highest level), then down
        usort($enforced, fn ($a, $b) => $b[0] <=> $a[0]);

        $items = [];
        foreach ([...$enforced, ...$normal] as $i => [, $container, $entry]) {
            $items[] = ['precedence' => $i + 1, 'gpo_id' => $entry['gpo']['id'], 'name' => $entry['gpo']['name'],
                'from_id' => $container['id'], 'from_name' => $container['name'], 'enforced' => $entry['link']['enforced'], 'enabled' => true];
        }

        return ['block_inheritance' => $w['ous'][$ouId]['block_inheritance'], 'items' => $items];
    }

    /**
     * The answer of PUT /api/gpos/{id}/<list>: the items with uid, group names and changed_at.
     *
     * @param  list<mixed>  $items
     */
    private function savedPreferences(string $list, array $items): array
    {
        $groups = $this->world()['groups'];
        $users = $this->world()['users'];
        $out = [];
        foreach (array_values($items) as $i => $item) {
            $item = (array) $item;
            $item['uid'] = (string) (($item['uid'] ?? '') ?: '{'.strtoupper(self::id('gpp:new:'.$list.':'.$i.':'.json_encode($item))).'}');
            $target = is_array($item['target'] ?? null) ? $item['target'] : null;
            if ($target !== null) {
                $target['group_name'] = (string) ($groups[(string) ($target['group_id'] ?? '')]['name'] ?? '');
            }
            $item['target'] = $target;
            if ($list === 'local-groups') {
                $item['members'] = array_map(function ($m) use ($groups, $users) {
                    $m = (array) $m;
                    $id = (string) ($m['id'] ?? '');
                    $name = isset($groups[$id]) ? $groups[$id]['name'] : ($users[$id]['username'] ?? $id);

                    return ['id' => $id, 'name' => self::NETBIOS.'\\'.$name, 'kind' => isset($groups[$id]) ? 'group' : 'user', 'action' => (string) ($m['action'] ?? 'add')];
                }, (array) ($item['members'] ?? []));
            }
            $item['changed_at'] = (int) (($item['changed_at'] ?? 0) ?: now()->getTimestampMs());
            $item['readonly'] = false;
            $item['warning'] = '';
            $out[] = $item;
        }

        return ['items' => $out, 'version' => ['computer' => 1, 'user' => 1]];
    }

    /** the curated settings of PK95 AD 1.5.0 (pk95ad/gpsettings.py CATALOG) */
    private static function catalog(): array
    {
        $bool = fn (string $key, string $scope, string $group, string $label, string $help, ?array $editions = null) => array_filter(
            ['key' => $key, 'editions' => $editions, 'scope' => $scope, 'group' => $group, 'label' => $label, 'type' => 'bool', 'help' => $help],
            fn ($v) => $v !== null);
        $minutes = fn (string $key, string $label, string $help) => ['key' => $key, 'scope' => 'computer', 'group' => 'Energie', 'label' => $label, 'type' => 'int',
            'min' => 0, 'max' => 600, 'unit' => 'Minuten', 'help' => $help];
        $scripts = fn (string $key, string $scope, string $label, string $help) => ['key' => $key, 'scope' => $scope, 'group' => 'Skripte', 'label' => $label,
            'type' => 'scripts', 'max' => 20, 'help' => $help];
        $weekdays = ['Täglich', 'Sonntag', 'Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag'];
        $pro = ['pro', 'enterprise', 'education'];
        $ent = ['enterprise', 'education'];

        return [
            ['key' => 'screen_lock_minutes', 'scope' => 'user', 'group' => 'Desktop', 'label' => 'Bildschirmsperre nach Inaktivität', 'type' => 'int',
                'min' => 1, 'max' => 600, 'unit' => 'Minuten', 'help' => 'Startet nach dieser Zeit den Bildschirmschoner mit Kennwortschutz.'],
            ['key' => 'wallpaper_path', 'scope' => 'user', 'group' => 'Desktop', 'label' => 'Hintergrundbild', 'type' => 'string', 'max' => 260,
                'help' => 'Pfad zum Bild, am besten eine Freigabe, z. B. \\\\ad.example.com\\NETLOGON\\hintergrund.jpg.'],
            ['key' => 'wallpaper_style', 'scope' => 'user', 'group' => 'Desktop', 'label' => 'Bildanpassung', 'type' => 'enum',
                'options' => [['value' => 'fill', 'label' => 'Füllen'], ['value' => 'fit', 'label' => 'Anpassen'], ['value' => 'stretch', 'label' => 'Strecken'],
                    ['value' => 'center', 'label' => 'Zentrieren'], ['value' => 'tile', 'label' => 'Kacheln'], ['value' => 'span', 'label' => 'Über alle Bildschirme']],
                'help' => 'Nur zusammen mit einem Hintergrundbild.'],
            $bool('deny_control_panel', 'user', 'Einschränkungen', 'Systemsteuerung und Einstellungen sperren',
                'Aktiviert: Systemsteuerung und Einstellungen-App sind gesperrt. Deaktiviert: ausdrücklich erlaubt, auch wenn eine andere Richtlinie sie sperrt.'),
            $bool('deny_cmd', 'user', 'Einschränkungen', 'Eingabeaufforderung sperren',
                'Aktiviert: cmd.exe ist gesperrt, Anmeldeskripte laufen weiter. Deaktiviert: ausdrücklich erlaubt, auch wenn eine andere Richtlinie sie sperrt.'),
            $bool('deny_registry_tools', 'user', 'Einschränkungen', 'Registrierungs-Editor sperren',
                'Aktiviert: regedit ist gesperrt. Deaktiviert: ausdrücklich erlaubt, auch wenn eine andere Richtlinie ihn sperrt.'),
            $scripts('logon_scripts', 'user', 'Anmeldeskripte', 'Dateiname in NETLOGON (z. B. logon.bat) oder UNC-Pfad. .ps1 läuft als PowerShell-Skript.'),
            $scripts('logoff_scripts', 'user', 'Abmeldeskripte', ''),
            $bool('removable_storage_deny', 'computer', 'Geräte', 'Wechseldatenträger sperren (USB-Speicher)',
                'Aktiviert: Lesen und Schreiben auf allen Wechselspeichern (USB-Sticks, externe Platten, SD-Karten) ist gesperrt. Deaktiviert: ausdrücklich erlaubt, auch wenn eine andere Richtlinie sie sperrt.'),
            ['key' => 'windows_update_mode', 'scope' => 'computer', 'group' => 'Windows Update', 'label' => 'Automatische Updates', 'type' => 'enum',
                'options' => [['value' => 'off', 'label' => 'Aus'], ['value' => 'notify', 'label' => 'Vor dem Herunterladen benachrichtigen'],
                    ['value' => 'download', 'label' => 'Herunterladen, vor der Installation benachrichtigen'], ['value' => 'auto', 'label' => 'Automatisch installieren']],
                'help' => ''],
            ['key' => 'windows_update_day', 'scope' => 'computer', 'group' => 'Windows Update', 'label' => 'Installationstag', 'type' => 'enum',
                'options' => array_map(fn ($i) => ['value' => $i, 'label' => $weekdays[$i]], array_keys($weekdays)), 'help' => 'Nur mit „Automatisch installieren“.'],
            ['key' => 'windows_update_hour', 'scope' => 'computer', 'group' => 'Windows Update', 'label' => 'Installationszeit', 'type' => 'int',
                'min' => 0, 'max' => 23, 'unit' => 'Uhr', 'help' => 'Nur mit „Automatisch installieren“.'],
            $bool('hide_last_username', 'computer', 'Anmeldung', 'Letzten Benutzernamen nicht anzeigen',
                'Aktiviert: Der Anmeldebildschirm zeigt den zuletzt angemeldeten Benutzer nicht an. Deaktiviert: Er wird angezeigt.'),
            ['key' => 'logon_banner_title', 'scope' => 'computer', 'group' => 'Anmeldung', 'label' => 'Hinweis vor der Anmeldung: Titel', 'type' => 'string', 'max' => 200, 'help' => ''],
            ['key' => 'logon_banner_text', 'scope' => 'computer', 'group' => 'Anmeldung', 'label' => 'Hinweis vor der Anmeldung: Text', 'type' => 'text', 'max' => 2000, 'help' => ''],
            $scripts('startup_scripts', 'computer', 'Startskripte', ''),
            $bool('firewall_enabled', 'computer', 'Sicherheit', 'Windows-Firewall einschalten (alle Profile)',
                'Aktiviert: Die Firewall ist im Domänen-, privaten und öffentlichen Profil an und lässt sich lokal nicht abschalten. Deaktiviert: Die Firewall ist in allen Profilen aus (nicht empfohlen).'),
            $bool('defender_realtime', 'computer', 'Sicherheit', 'Microsoft Defender: Echtzeitschutz erzwingen',
                'Aktiviert: Der Echtzeitschutz ist immer an. Deaktiviert: Der Echtzeitschutz wird abgeschaltet (nicht empfohlen). Wirkt nur, wenn Microsoft Defender der aktive Virenschutz ist; bei eingeschaltetem Manipulationsschutz ignoriert Windows das Abschalten.'),
            $bool('defender_pua', 'computer', 'Sicherheit', 'Microsoft Defender: potenziell unerwünschte Apps blockieren',
                'Aktiviert: Adware, Bundler und ähnliche Programme werden blockiert. Deaktiviert: kein PUA-Schutz. Nur mit Microsoft Defender als Virenschutz.'),
            $bool('autorun_off', 'computer', 'Sicherheit', 'AutoRun und automatische Wiedergabe abschalten',
                'Aktiviert: Kein AutoRun und keine automatische Wiedergabe für alle Laufwerke und Geräte (USB-Sticks, DVDs, Kameras). Deaktiviert: Windows-Standardverhalten.'),
            $bool('llmnr_off', 'computer', 'Sicherheit', 'Multicast-Namensauflösung (LLMNR) abschalten',
                'Aktiviert: kein LLMNR, das schützt vor dem Abgreifen von Anmeldedaten per Namens-Spoofing. Deaktiviert: LLMNR bleibt an. Namen löst dann nur noch DNS auf.'),
            $bool('netbios_off', 'computer', 'Sicherheit', 'NetBIOS-Namensauflösung abschalten',
                'Aktiviert: keine NetBIOS-Namensauflösung. Deaktiviert: erlaubt. Wirkt erst ab Windows 11 22H2; ältere Windows-Versionen ignorieren die Einstellung.'),
            $bool('rdp_allow', 'computer', 'Remotedesktop', 'Remotedesktop-Verbindungen erlauben',
                'Aktiviert: Remotedesktop ist an, und die Windows-Firewall lässt TCP/UDP 3389 eingehend zu. Wer sich anmelden darf, regelt die lokale Gruppe Remotedesktopbenutzer. Deaktiviert: Remotedesktop ist gesperrt. Nur Windows Pro, Enterprise und Education; Home kann keine Verbindungen annehmen.', $pro),
            $bool('rdp_require_nla', 'computer', 'Remotedesktop', 'Authentifizierung auf Netzwerkebene (NLA) verlangen',
                'Aktiviert: Die Anmeldung wird geprüft, bevor eine Sitzung startet (empfohlen). Deaktiviert: Verbindungen ohne NLA sind erlaubt.', $pro),
            $bool('consumer_features_off', 'computer', 'Datenschutz', 'Microsoft-Verbraucherfeatures abschalten',
                'Aktiviert: keine automatisch installierten Vorschlags-Apps und Werbung im Startmenü. Deaktiviert: erlaubt. Wirkt nur unter Windows Enterprise und Education; Pro ignoriert die Einstellung.', $ent),
            ['key' => 'telemetry_level', 'scope' => 'computer', 'group' => 'Datenschutz', 'label' => 'Diagnosedaten (Telemetrie)', 'type' => 'enum',
                'options' => [['value' => 0, 'label' => 'Sicherheit (nur Enterprise/Education)', 'editions' => $ent], ['value' => 1, 'label' => 'Erforderliche Diagnosedaten'],
                    ['value' => 3, 'label' => 'Optionale Diagnosedaten']],
                'help' => 'Höchste Stufe, die Windows senden darf. Unter Pro und Home wirkt „Sicherheit“ wie „Erforderlich“.'],
            $bool('store_off', 'computer', 'Datenschutz', 'Microsoft Store sperren',
                'Aktiviert: Die Store-App ist gesperrt; installierte Apps bekommen weiter Updates. Deaktiviert: erlaubt. Wirkt nur unter Windows Enterprise und Education; Pro ignoriert die Einstellung.', $ent),
            $minutes('display_off_ac_minutes', 'Bildschirm aus nach (Netzbetrieb)', '0 = nie.'),
            $minutes('display_off_dc_minutes', 'Bildschirm aus nach (Akku)', '0 = nie. Nur bei Geräten mit Akku.'),
            $minutes('sleep_ac_minutes', 'Energiesparmodus nach (Netzbetrieb)', '0 = nie.'),
            $minutes('sleep_dc_minutes', 'Energiesparmodus nach (Akku)', '0 = nie. Nur bei Geräten mit Akku.'),
            ['key' => 'edge_startup_urls', 'scope' => 'computer', 'group' => 'Microsoft Edge', 'label' => 'Beim Start öffnen', 'type' => 'text', 'max' => 4000,
                'help' => 'Eine Adresse pro Zeile (https://…), höchstens 20. Edge öffnet beim Start genau diese Seiten.'],
            ['key' => 'edge_homepage', 'scope' => 'computer', 'group' => 'Microsoft Edge', 'label' => 'Startseite (Home-Schaltfläche)', 'type' => 'string', 'max' => 2000,
                'help' => 'Adresse, z. B. https://intranet.example.com.'],
            $bool('edge_password_manager_off', 'computer', 'Microsoft Edge', 'Passwort-Manager von Edge abschalten',
                'Aktiviert: Edge bietet nicht an, Kennwörter zu speichern. Deaktiviert: erlaubt.'),
            $bool('onedrive_off', 'computer', 'OneDrive', 'OneDrive abschalten',
                'Aktiviert: OneDrive kann nicht für die Dateisynchronisierung genutzt werden. Deaktiviert: erlaubt.'),
        ];
    }

    // ---- DNS ----------------------------------------------------------------------------

    private function zones(): array
    {
        return [
            ['name' => '_msdcs.'.self::REALM, 'partition' => 'forest', 'reverse' => false, 'record_count' => count($this->zoneRecords('_msdcs.'.self::REALM)), 'system' => true],
            ['name' => self::REALM, 'partition' => 'domain', 'reverse' => false, 'record_count' => count($this->zoneRecords(self::REALM)), 'system' => false],
        ];
    }

    /** @param  array<string, mixed>  $query */
    private function records(string $zone, array $query): ?array
    {
        if (! in_array($zone, array_column($this->zones(), 'name'), true)) {
            return null;
        }
        $type = strtoupper((string) ($query['type'] ?? ''));
        $q = mb_strtolower(trim((string) ($query['q'] ?? '')));

        return array_values(array_filter($this->zoneRecords($zone), fn ($r) => ($type === '' || $r['type'] === $type)
            && ($q === '' || str_contains(mb_strtolower($r['name'].' '.$r['value']), $q))));
    }

    /** @return list<array<string, mixed>> sorted by name, type, value */
    private function zoneRecords(string $zone): array
    {
        $realm = self::REALM;
        $dc = self::DC_HOST.'.'.$realm;
        // [name, type, value, ttl, priority, weight, port, dynamic, system]
        $rows = [];
        $srv = fn (string $name, int $port) => [$name, 'SRV', $dc, 900, 0, 100, $port, false, true];

        if ($zone === '_msdcs.'.$realm) {
            $msdcs = '_msdcs.'.$realm;
            $rows = [
                [$msdcs, 'SOA', $dc, 3600, 0, 0, 0, false, true],
                [$msdcs, 'NS', $dc, 900, 0, 0, 0, false, true],
                [self::id('dsa:'.self::DC_HOST).'.'.$msdcs, 'CNAME', $dc, 900, 0, 0, 0, false, true],
                ['gc.'.$msdcs, 'A', self::DC_IP, 900, 0, 0, 0, false, true],
                $srv('_ldap._tcp.dc.'.$msdcs, 389),
                $srv('_kerberos._tcp.dc.'.$msdcs, 88),
                $srv('_ldap._tcp.pdc.'.$msdcs, 389),
                $srv('_ldap._tcp.gc.'.$msdcs, 3268),
                $srv('_ldap._tcp.'.self::id('domain-guid').'.domains.'.$msdcs, 389),
                $srv('_ldap._tcp.Default-First-Site-Name._sites.dc.'.$msdcs, 389),
                $srv('_kerberos._tcp.Default-First-Site-Name._sites.dc.'.$msdcs, 88),
            ];
        } elseif ($zone === $realm) {
            $rows = [
                [$realm, 'SOA', $dc, 3600, 0, 0, 0, false, true],
                [$realm, 'NS', $dc, 900, 0, 0, 0, false, true],
                [$realm, 'A', self::DC_IP, 900, 0, 0, 0, false, true],
                [$dc, 'A', self::DC_IP, 900, 0, 0, 0, false, true],
                ['DomainDnsZones.'.$realm, 'A', self::DC_IP, 900, 0, 0, 0, false, true],
                ['ForestDnsZones.'.$realm, 'A', self::DC_IP, 900, 0, 0, 0, false, true],
                $srv('_ldap._tcp.'.$realm, 389),
                $srv('_kerberos._tcp.'.$realm, 88),
                $srv('_kerberos._udp.'.$realm, 88),
                $srv('_kpasswd._tcp.'.$realm, 464),
                $srv('_kpasswd._udp.'.$realm, 464),
                $srv('_gc._tcp.'.$realm, 3268),
                $srv('_ldap._tcp.Default-First-Site-Name._sites.'.$realm, 389),
                $srv('_kerberos._tcp.Default-First-Site-Name._sites.'.$realm, 88),
                $srv('_gc._tcp.Default-First-Site-Name._sites.'.$realm, 3268),
                ['nas01.'.$realm, 'A', '192.168.10.20', 3600, 0, 0, 0, false, false],
                ['drucker-eg.'.$realm, 'A', '192.168.10.40', 3600, 0, 0, 0, false, false],
                ['drucker-og.'.$realm, 'A', '192.168.10.41', 3600, 0, 0, 0, false, false],
                ['pk95.'.$realm, 'A', '192.168.10.5', 3600, 0, 0, 0, false, false],
                ['intranet.'.$realm, 'CNAME', 'wiki.muster.example', 3600, 0, 0, 0, false, false],
                [$realm, 'TXT', 'Muster GmbH Active Directory, Ansprechpartner it@muster.example', 3600, 0, 0, 0, false, false],
            ];
            foreach (self::COMPUTERS as $name => [, , , , $ip]) {
                if ($name === 'SRV-DC01') {
                    continue;
                }
                // clients register themselves (dynamic); the file server's record came with the domain join
                $rows[] = [strtolower($name).'.'.$realm, 'A', $ip, $name === strtoupper(self::FILE_SERVER) ? 900 : 1200, 0, 0, 0, $name !== strtoupper(self::FILE_SERVER), false];
            }
        }

        $records = array_map(fn ($r) => [
            'id' => substr(md5($r[0].'|'.$r[1].'|'.$r[2]), 0, 16), 'zone' => $zone, 'name' => $r[0], 'type' => $r[1], 'value' => $r[2],
            'ttl' => $r[3], 'priority' => $r[4], 'weight' => $r[5], 'port' => $r[6], 'dynamic' => $r[7], 'system' => $r[8],
        ], $rows);
        usort($records, fn ($a, $b) => [strtolower($a['name']), $a['type'], $a['value']] <=> [strtolower($b['name']), $b['type'], $b['value']]);

        return $records;
    }

    // ---- NETLOGON -----------------------------------------------------------------------

    /** @return list<array{name: string, content: string, changed_at: int}> */
    private static function scripts(): array
    {
        $crlf = fn (string $text) => str_replace("\n", "\r\n", $text);

        return [
            ['name' => 'inventar.ps1', 'changed_at' => self::ms(9 * self::DAY + 4000), 'content' => $crlf(<<<'PS1'
                # Startskript (GPO "Basisschutz Clients"): schreibt die Eckdaten des Rechners
                # in die Inventarliste der IT. Läuft als SYSTEM beim Start.
                param([string]$Ziel = '\\srv-file01\Allgemein\IT\Inventar')

                $os  = Get-CimInstance Win32_OperatingSystem
                $cs  = Get-CimInstance Win32_ComputerSystem
                $bios = Get-CimInstance Win32_BIOS

                [pscustomobject]@{
                    Rechner    = $env:COMPUTERNAME
                    Hersteller = $cs.Manufacturer
                    Modell     = $cs.Model
                    Seriennr   = $bios.SerialNumber
                    Windows    = "$($os.Caption) $($os.Version)"
                    RAM_GB     = [math]::Round($cs.TotalPhysicalMemory / 1GB)
                    Stand      = Get-Date -Format 'yyyy-MM-dd HH:mm'
                } | Export-Csv -Path (Join-Path $Ziel "$env:COMPUTERNAME.csv") -NoTypeInformation -Encoding UTF8
                PS1)],
            ['name' => 'logon.bat', 'changed_at' => self::ms(34 * self::DAY + 7200), 'content' => $crlf(<<<'BAT'
                @echo off
                rem Anmeldeskript der Muster GmbH
                rem Netzlaufwerke und Drucker kommen per Gruppenrichtlinie, hier nur der Rest.

                rem Persönliches Laufwerk H: (falls die Richtlinie noch nicht gegriffen hat)
                if not exist H:\ net use H: \\srv-file01\home\%USERNAME% /persistent:yes >nul 2>&1

                rem Uhrzeit vom Domänencontroller holen
                net time \\srv-dc01 /set /yes >nul 2>&1

                rem Anmeldung protokollieren
                echo %DATE% %TIME% %USERNAME% an %COMPUTERNAME% >> \\srv-file01\Allgemein\IT\Anmeldungen\%USERNAME%.log
                BAT)],
            ['name' => 'signatur.ps1', 'changed_at' => self::ms(21 * self::DAY + 3000), 'content' => $crlf(<<<'PS1'
                # Anmeldeskript: E-Mail-Signatur aus den AD-Daten des Benutzers erzeugen
                $sys  = New-Object -ComObject 'ADSystemInfo'
                $user = [adsi]"LDAP://$($sys.GetType().InvokeMember('UserName', 'GetProperty', $null, $sys, $null))"

                $name    = $user.displayName
                $titel   = $user.description
                $mail    = $user.mail
                $ordner  = Join-Path $env:APPDATA 'Microsoft\Signatures'
                New-Item -ItemType Directory -Force -Path $ordner | Out-Null

                @"
                Mit freundlichen Grüßen
                $name
                $titel

                Muster GmbH · Musterstraße 1 · 12345 Musterstadt
                $mail · www.muster.example
                "@ | Set-Content -Path (Join-Path $ordner 'Muster GmbH.txt') -Encoding UTF8
                PS1)],
            ['name' => 'vertrieb.cmd', 'changed_at' => self::ms(63 * self::DAY), 'content' => $crlf(<<<'CMD'
                @echo off
                rem Zusatz für den Vertrieb: aktuelle Preislisten lokal spiegeln (für unterwegs)
                robocopy \\srv-file01\Vertrieb\Preislisten "%USERPROFILE%\Preislisten" /MIR /R:1 /W:1 /NP /NFL /NDL >nul
                CMD)],
        ];
    }

    // ---- helpers ------------------------------------------------------------------------

    private static function ms(int $secondsAgo): int
    {
        return self::agoTs($secondsAgo) * 1000;
    }

    /** distinguished name of a container path below the domain */
    private static function ouDn(string $path): string
    {
        if ($path === '') {
            return self::BASE_DN;
        }
        $parts = array_reverse(explode('/', $path));
        $rdns = array_map(fn ($p) => (in_array($p, ['Users', 'Computers', 'Builtin'], true) ? 'CN=' : 'OU=').$p, $parts);

        return implode(',', $rdns).','.self::BASE_DN;
    }

    private static function dn(string $rdn, string $parentPath): string
    {
        return $rdn.','.self::ouDn($parentPath);
    }

    /** "Jonas Weber" sorts like Windows (umlauts as their base letter) */
    private static function sortKey(string $name): string
    {
        return strtr($name, ['Ä' => 'A', 'Ö' => 'O', 'Ü' => 'U', 'ä' => 'a', 'ö' => 'o', 'ü' => 'u', 'ß' => 'ss']);
    }
}
