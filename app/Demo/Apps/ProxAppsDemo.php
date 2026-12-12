<?php

namespace App\Demo\Apps;

use App\Http\Support\Format;
use DateTimeZone;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Http;

/**
 * PK95 ProxApps in demo mode. Core shows ProxApps' own Livewire components through
 * POST /api/bridge/<component> ({mount|state, call, updated, query, errors} → {state, errors,
 * view, redirect, notices, events}, see App\Modules\ProxApps\Bridged); this class answers those
 * with the view data the original would send (BridgeSerializer: models as attribute arrays,
 * paginators as {__paginator, data, …}).
 *
 * Sample world: one Proxmox cluster (pve1, pve2) and the apps of Muster GmbH as LXC 201–205
 * (deployments 1–5, linked by Core to proxy hosts and monitors), a Stirling-PDF tried and
 * removed again, an Immich that failed and a Jellyfin being rolled out right now.
 */
class ProxAppsDemo extends DemoApp
{
    private const DEMO_NOTICE = 'Demo-Modus: Es wurde nichts verändert.';

    private const STEPS = [
        ['validate', 'Prüfungen'], ['template', 'Debian-Vorlage'], ['create', 'Container anlegen'], ['start', 'Container starten'],
        ['network', 'Netzwerk & SSH'], ['base', 'Grundsystem'], ['install', 'App installieren'], ['verify', 'Funktionsprüfung'],
    ];

    private const REMOVE_STEPS = [['r_check', 'Prüfungen'], ['r_stop', 'Container stoppen'], ['r_destroy', 'Container löschen'], ['r_cleanup', 'Aufräumen']];

    private const TEMPLATE = 'debian-13-standard_13.1-2_amd64.tar.zst';

    private const DAY = 86400;

    public function manifest(): array
    {
        return [
            'id' => 'proxapps',
            'name' => 'PK95 ProxApps',
            'version' => '1.0.0',
            'protocol' => 1,
            'icon' => 'server',
            'menu' => [
                ['key' => 'dashboard', 'label' => 'Start', 'icon' => 'home'],
                ['key' => 'apps', 'label' => 'App-Katalog', 'icon' => 'apps'],
                ['key' => 'deployments', 'label' => 'Deployments', 'icon' => 'rocket'],
                ['key' => 'updates', 'label' => 'Updates', 'icon' => 'refresh'],
                ['key' => 'connections', 'label' => 'Proxmox-Verbindungen', 'icon' => 'server'],
                ['key' => 'settings', 'label' => 'Einstellungen', 'icon' => 'cog'],
            ],
            'capabilities' => ['events', 'backup'],
            'events' => ['deployment.succeeded', 'deployment.failed', 'deployment.cancelled', 'deployment.removed', 'update.succeeded', 'update.failed'],
        ];
    }

    protected function get(string $path, array $query): mixed
    {
        if (preg_match('#^/api/apps/([a-z0-9-]+)/icon$#', $path, $m) === 1 && isset(self::ICONS[$m[1]])) {
            return Http::response(self::ICONS[$m[1]], 200, ['Content-Type' => 'image/svg+xml']);
        }

        return null;
    }

    protected function write(string $method, string $path, array $body): mixed
    {
        if ($method !== 'POST' || preg_match('#^/api/bridge/([a-z-]+)$#', $path, $m) !== 1) {
            return ['ok' => true];
        }
        $handler = match ($m[1]) {
            'dashboard' => 'dashboard',
            'apps' => 'apps',
            'deploy' => 'deploy',
            'deployments' => 'deployments',
            'deployment' => 'deployment',
            'container-status' => 'containerStatus',
            'connections' => 'connections',
            'connection-form' => 'connectionForm',
            'connection-status' => 'connectionStatus',
            'updates' => 'updates',
            'settings' => 'settings',
            'profile-form' => 'profileForm',
            default => null,
        };
        if ($handler === null) {
            return Http::response(['error' => 'Unbekannte Komponente'], 404);
        }
        $request = [
            'mount' => array_key_exists('mount', $body) ? (array) $body['mount'] : null,
            'state' => (array) ($body['state'] ?? []),
            'call' => is_array($body['call'] ?? null) ? $body['call'] : null,
            'updated' => is_string($body['updated'] ?? null) ? $body['updated'] : null,
            'query' => (array) ($body['query'] ?? []),
        ];
        [$state, $view, $notices] = $this->{$handler}($request) + [2 => []];

        return [
            'state' => $state,
            'errors' => [],
            'view' => $view,
            'redirect' => null,
            'notices' => array_map(fn (string $text) => ['kind' => 'success', 'text' => $text], $notices),
            'events' => [],
        ];
    }

    // ---- components -------------------------------------------------------------------

    private function dashboard(array $r): array
    {
        $deployments = array_values($this->allDeployments());
        $counts = [];
        foreach ($deployments as $d) {
            $counts[$d['status']] = ($counts[$d['status']] ?? 0) + 1;
        }

        return [[], [
            'connections' => [$this->connection()],
            'profileCount' => count($this->profiles()),
            'apps' => $this->catalog(),
            'counts' => $counts,
            'recent' => array_slice(array_reverse($deployments), 0, 8),
        ]];
    }

    private function connectionStatus(array $r): array
    {
        $connection = $this->connection();

        return [['connection' => ['__model' => $connection['id']], 'info' => $this->clusterInfo()], ['connection' => $connection]];
    }

    private function apps(array $r): array
    {
        $search = mb_strtolower(trim((string) ($r['state']['search'] ?? '')));
        $apps = array_values(array_filter($this->catalog(), fn (array $a) => $search === ''
            || str_contains(mb_strtolower($a['name'].' '.$a['summary'].' '.$a['category'].' '.implode(' ', $a['tags'])), $search)));
        $counts = [];
        foreach ($this->allDeployments() as $d) {
            if ($d['status'] === 'success') {
                $counts[$d['app_id']] = ($counts[$d['app_id']] ?? 0) + 1;
            }
        }

        return [['search' => (string) ($r['state']['search'] ?? '')], ['apps' => $apps, 'counts' => $counts, 'errors_' => []]];
    }

    private function deployments(array $r): array
    {
        $status = (string) ($r['state']['status'] ?? '');
        $all = array_reverse(array_values($this->allDeployments()));
        $active = fn (array $d) => in_array($d['status'], ['queued', 'running', 'removing'], true);
        $filtered = array_values(array_filter($all, fn (array $d) => match ($status) {
            '' => true,
            'active' => $active($d),
            default => $d['status'] === $status,
        }));
        $steps = [...self::STEPS, ...self::REMOVE_STEPS];
        $view = [
            'deployments' => self::paginator($filtered),
            'hasActive' => array_filter($all, $active) !== [],
            'stepLabels' => array_column($steps, 1, 0),
            'stepOrder' => ['deploy' => array_column(self::STEPS, 0), 'remove' => array_column(self::REMOVE_STEPS, 0)],
            'icons' => array_map(fn () => true, array_column($this->catalog(), 'id', 'id')),
        ];
        if ($status === '') {
            $view += [
                'running' => array_values(array_filter($all, $active)),
                'live' => array_values(array_filter($all, fn (array $d) => $d['status'] === 'success')),
                'history' => self::paginator(array_values(array_filter($all, fn (array $d) => ! $active($d) && $d['status'] !== 'success'))),
            ];
        }

        return [['status' => $status], $view];
    }

    private function deployment(array $r): array
    {
        $id = (int) ($r['mount']['deployment'] ?? $r['state']['deployment']['__model'] ?? 1);
        $d = $this->allDeployments()[$id] ?? $this->allDeployments()[1];
        $showSecrets = (bool) ($r['state']['showSecrets'] ?? false);
        $notices = [];
        $method = $r['call']['method'] ?? null;
        if ($method === 'toggleReveal') {
            $showSecrets = ! $showSecrets;
        } elseif ($method === 'checkUpdates') {
            $notices[] = 'Prüfung gestartet – die Ergebnisse erscheinen gleich.';
        } elseif ($method !== null && $method !== 'refreshLive') {
            $notices[] = self::DEMO_NOTICE;
        }
        $lines = $this->logLines($d);
        $app = $this->app($d['app_id']);
        $secrets = $this->secrets($d);

        return [[
            'deployment' => ['__model' => $d['id']],
            'lastLogId' => (int) (end($lines)['id'] ?? 0),
            'showSecrets' => $showSecrets,
        ], [
            'd' => $d,
            'deployment' => $d,
            'spec' => $d['spec'],
            'result' => $d['result'],
            'app' => $app,
            'steps' => self::STEPS,
            'stepStates' => $this->stepStates($d),
            'removeSteps' => self::REMOVE_STEPS,
            'removeStepStates' => array_fill_keys(array_column(self::REMOVE_STEPS, 0), $d['status'] === 'removed' ? 'done' : 'pending'),
            'initialLines' => $r['mount'] !== null ? $lines : [],
            'hasRootPassword' => false,
            'revealed' => $showSecrets ? ['password' => $secrets, 'root_password' => null] : null,
            'canManage' => $d['status'] === 'success',
            'managed' => $d['status'] === 'success',
            'updateRuns' => $this->updateRuns($d['id']),
            'updateActive' => false,
        ], $notices];
    }

    private function containerStatus(array $r): array
    {
        $id = (int) ($r['mount']['deployment'] ?? $r['state']['deployment']['__model'] ?? 1);
        $d = $this->allDeployments()[$id] ?? $this->allDeployments()[1];
        $st = null;
        if ($d['status'] === 'success') {
            $rng = self::rng('proxapps-ct-'.$d['id']);
            $maxmem = $d['spec']['memory'] * 1024 * 1024;
            $st = [
                'status' => 'running',
                'uptime' => [1 => 9, 2 => 2, 3 => 23, 4 => 2, 5 => 1][$d['id']] * self::DAY + $rng->getInt(600, 20000),
                'mem' => (int) ($maxmem * $rng->getInt(28, 64) / 100),
                'maxmem' => $maxmem,
                'cpu' => $rng->getInt(2, 19) / 100,
                'cpus' => $d['spec']['cores'],
                'name' => $d['hostname'],
            ];
        }

        return [['deployment' => ['__model' => $d['id']], 'st' => $st], ['deployment' => $d]];
    }

    private function connections(array $r): array
    {
        $notices = match ($r['call']['method'] ?? null) {
            'test' => ['Verbindung steht: Proxmox VE 9.1.2, 2 Nodes (pve1, pve2).'],
            null => [],
            default => [self::DEMO_NOTICE],
        };

        return [[], ['connections' => [$this->connection()]], $notices];
    }

    private function connectionForm(array $r): array
    {
        $c = $this->connection();
        if ($r['mount'] !== null) {
            $edit = is_numeric($r['mount']['connection'] ?? null);
            $state = [
                'connectionId' => $edit ? $c['id'] : null,
                'name' => $edit ? $c['name'] : '',
                'url' => $edit ? $c['url'] : '',
                'token_id' => $edit ? $c['token_id'] : '',
                'token_secret' => '',
                'tls_mode' => 'pin',
                'pool' => $edit ? $c['pool'] : '',
                'fingerprint' => $edit ? $c['fingerprint'] : '',
                'fetched' => '',
                'fetchError' => null,
                'hasSecret' => $edit,
            ];

            return [$state, []];
        }
        $state = $r['state'];
        $notices = [];
        switch ($r['call']['method'] ?? null) {
            case 'fetchFingerprint':
                $state['fetched'] = $c['fingerprint'];
                $state['fetchError'] = null;
                break;
            case 'accept':
                $state['fingerprint'] = (string) ($state['fetched'] ?? '');
                break;
            case 'save':
                $notices[] = self::DEMO_NOTICE;
                break;
        }

        return [$state, [], $notices];
    }

    private function updates(array $r): array
    {
        $managed = array_values(array_filter($this->allDeployments(), fn (array $d) => $d['status'] === 'success'));
        $lastRuns = [];
        foreach ($managed as $d) {
            if ($run = $this->updateRuns($d['id'])[0] ?? null) {
                $lastRuns[$d['id']] = $run;
            }
        }
        $state = $r['mount'] !== null ? [
            'auto_update_enabled' => true, 'auto_update_time' => '03:30', 'snapshot_before_update' => true,
            'auto_rollback' => true, 'keep_snapshots' => '3', 'pollUntil' => 0,
        ] : $r['state'];
        $notices = match ($r['call']['method'] ?? null) {
            'checkAll', 'checkOne' => ['Prüfung gestartet – die Ergebnisse erscheinen gleich.'],
            null => [],
            default => [self::DEMO_NOTICE],
        };

        return [$state, [
            'deployments' => $managed,
            'lastRuns' => $lastRuns,
            'poll' => false,
            'pending' => count(array_filter($managed, fn (array $d) => $d['has_updates'])),
            'tz' => 'Europe/Berlin',
        ], $notices];
    }

    private function settings(array $r): array
    {
        $state = $r['mount'] !== null ? [
            'vmid_min' => '200', 'vmid_max' => '299', 'vmid_pattern' => '', 'timezone' => 'Europe/Berlin', 'default_tags' => 'pk95',
            'apt_upgrade' => true, 'destroy_on_failure' => true, 'authorized_keys' => $this->adminKey(),
        ] : $r['state'];

        return [$state, [
            'profiles' => $this->profiles(),
            'pubkey' => $this->deployerKey(),
            'timezones' => DateTimeZone::listIdentifiers(),
        ], ($r['call'] ?? null) !== null ? [self::DEMO_NOTICE] : []];
    }

    private function profileForm(array $r): array
    {
        if ($r['mount'] !== null) {
            $profile = collect($this->profiles())->firstWhere('id', (int) ($r['mount']['profile'] ?? 0));
            $state = ['profileId' => $profile['id'] ?? null];
            foreach (['name' => '', 'bridge' => 'vmbr0', 'vlan' => '', 'cidr' => '', 'gateway' => '', 'dns' => '', 'searchdomain' => '',
                'pool_start' => '', 'pool_end' => '', 'vmid_pattern' => '', 'firewall' => false, 'is_default' => false] as $key => $default) {
                $value = $profile[$key] ?? $default;
                $state[$key] = is_bool($default) ? (bool) $value : (string) $value;
            }
        } else {
            $state = $r['state'];
        }

        return [$state, ['preview' => self::patternPreview($state)], ($r['call'] ?? null) !== null ? [self::DEMO_NOTICE] : []];
    }

    private function deploy(array $r): array
    {
        $profiles = $this->profiles();
        if ($r['mount'] !== null) {
            $app = $this->app((string) ($r['mount']['app'] ?? '')) ?? $this->app('nextcloud');
            $from = $this->allDeployments()[(int) ($r['query']['from'] ?? 0)] ?? null;
            $from = $from !== null && $from['app_id'] === $app['id'] ? $from : null;
            $state = [
                'appId' => $app['id'],
                'v' => $this->deployDefaults($app, $from),
                'nodes' => $this->nodes(),
                'options' => $this->storageOptions(),
                'apiError' => null,
                'checks' => ['vmid' => ['ok' => true, 'msg' => 'frei'], 'ip' => ['ok' => true, 'msg' => 'frei']],
                'showAdvanced' => false,
                'clonedFrom' => $from['id'] ?? null,
            ];
        } else {
            $state = $r['state'];
            $app = $this->app((string) ($state['appId'] ?? '')) ?? $this->app('nextcloud');
        }
        $notices = [];
        $v = &$state['v'];
        $profile = collect($profiles)->firstWhere('id', (int) ($v['profile_id'] ?? 0));
        if ($r['updated'] === 'v.profile_id' && $profile !== null) {
            $v = array_merge($v, ['net_mode' => 'static', 'ip' => self::firstFree($profile), 'prefix' => (string) $profile['prefix'],
                'gateway' => $profile['gateway'], 'bridge' => $profile['bridge'], 'vlan' => (string) ($profile['vlan'] ?? ''),
                'dns' => $profile['dns'], 'searchdomain' => $profile['searchdomain'], 'firewall' => $profile['firewall']]);
            $v['vmid'] = (string) (self::vmidFor($profile, $v['ip']) ?? $v['vmid']);
        }
        switch ($r['call']['method'] ?? null) {
            case 'suggest':
            case 'suggestIp':
            case 'suggestVmid':
                $v['ip'] = $profile !== null ? self::firstFree($profile) : '192.168.10.57';
                $v['vmid'] = (string) (self::vmidFor($profile, $v['ip']) ?? 207);
                $state['checks'] = ['vmid' => ['ok' => true, 'msg' => 'frei'], 'ip' => ['ok' => true, 'msg' => 'frei']];
                break;
            case 'setNetMode':
                $v['net_mode'] = ($r['call']['params']['mode'] ?? 'static') === 'dhcp' ? 'dhcp' : 'static';
                break;
            case 'resetResources':
                foreach (['cores', 'memory', 'swap', 'disk'] as $k) {
                    $v[$k] = $app['resources'][$k];
                }
                break;
            case 'submit':
                $notices[] = 'Demo-Modus: '.$app['name'].' wird nicht wirklich ausgerollt.';
                break;
        }
        unset($v);
        $v = $state['v'];

        $connection = $this->connection();
        $ctx = array_merge((array) ($v['params'] ?? []), ['ip' => $v['ip'] ?: '<IP>', 'hostname' => $v['hostname'], 'vmid' => $v['vmid']]);
        $ports = array_map(fn (array $p) => [
            'port' => preg_replace_callback('/\{(\w+)\}/', fn ($m) => (string) ($ctx[$m[1]] ?? $m[0]), (string) $p['port']),
            'proto' => $p['proto'], 'label' => $p['label'],
        ], $app['ports']);
        $static = ($v['net_mode'] ?? '') === 'static';

        return [$state, [
            'app' => $app,
            'profiles' => $profiles,
            'connections' => [['id' => $connection['id'], 'name' => $connection['name'], 'url' => $connection['url']]],
            'currentConnection' => (int) ($v['connection_id'] ?? 0) === $connection['id'] ? ['id' => $connection['id'], 'name' => $connection['name'], 'url' => $connection['url']] : null,
            'currentProfile' => $profile,
            'vmidPattern' => $static ? (($profile['vmid_pattern'] ?? '') ?: null) : null,
            'templateChoices' => $state['options']['templates'][$v['template_storage'] ?? ''] ?? ['local' => [], 'downloadable' => []],
            'ports' => $ports,
            'pubkey' => $this->deployerKey(),
        ], $notices];
    }

    // ---- Proxmox ------------------------------------------------------------------------

    /** @return array<string, mixed> */
    private function connection(): array
    {
        $hex = strtoupper(bin2hex(self::rng('proxapps-fingerprint')->getBytes(32)));

        return [
            'id' => 1,
            'name' => 'Proxmox-Cluster Musterstadt',
            'url' => 'https://192.168.10.2:8006',
            'token_id' => 'pk95proxapps@pve!pk95',
            'tls_mode' => 'pin',
            'fingerprint' => implode(':', str_split($hex, 2)),
            'pin' => null,
            'pool' => 'pk95-apps',
            'created_at' => self::ago(46 * self::DAY + 4 * 3600),
            'updated_at' => self::ago(46 * self::DAY + 4 * 3600),
            'deployments_count' => count($this->allDeployments()),
            'active_count' => 1,
        ];
    }

    /** @return list<array<string, mixed>> */
    private function nodes(): array
    {
        $gib = 1024 ** 3;

        return [
            ['node' => 'pve1', 'status' => 'online', 'type' => 'node', 'id' => 'node/pve1', 'cpu' => 0.14, 'maxcpu' => 16, 'mem' => (int) (64 * $gib * 0.46),
                'maxmem' => 64 * $gib, 'disk' => (int) (24 * $gib), 'maxdisk' => 94 * $gib, 'uptime' => 38 * self::DAY + 7211, 'level' => ''],
            ['node' => 'pve2', 'status' => 'online', 'type' => 'node', 'id' => 'node/pve2', 'cpu' => 0.09, 'maxcpu' => 12, 'mem' => (int) (48 * $gib * 0.41),
                'maxmem' => 48 * $gib, 'disk' => (int) (19 * $gib), 'maxdisk' => 94 * $gib, 'uptime' => 38 * self::DAY + 6544, 'level' => ''],
        ];
    }

    /** @return array<string, mixed> */
    private function clusterInfo(): array
    {
        return ['ok' => true, 'error' => null, 'version' => '9.1.2', 'nodes' => $this->nodes(), 'guests' => 14];
    }

    /** @return array<string, mixed> */
    private function storageOptions(): array
    {
        $gib = 1024 ** 3;
        $template = ['volid' => 'local:vztmpl/'.self::TEMPLATE, 'name' => self::TEMPLATE, 'size' => 131_498_342];

        return [
            'rootdir' => [
                ['storage' => 'local-zfs', 'type' => 'zfspool', 'avail' => 612 * $gib, 'total' => 860 * $gib],
                ['storage' => 'nvme-thin', 'type' => 'lvmthin', 'avail' => 1340 * $gib, 'total' => 1800 * $gib],
            ],
            'vztmpl' => [
                ['storage' => 'local', 'type' => 'dir'],
                ['storage' => 'nas01-pve', 'type' => 'nfs'],
            ],
            'bridges' => [
                ['iface' => 'vmbr0', 'comments' => 'LAN 192.168.10.0/24', 'vlan_aware' => true],
                ['iface' => 'vmbr1', 'comments' => 'Storage (10 GbE)', 'vlan_aware' => false],
            ],
            'templates' => [
                'local' => ['local' => [$template], 'downloadable' => [['name' => 'debian-13-standard_13.2-1_amd64.tar.zst']]],
                'nas01-pve' => ['local' => [['volid' => 'nas01-pve:vztmpl/'.self::TEMPLATE] + $template], 'downloadable' => []],
            ],
        ];
    }

    /** @return list<array<string, mixed>> */
    private function profiles(): array
    {
        $created = self::ago(46 * self::DAY);

        return [
            ['id' => 1, 'name' => 'Server-LAN', 'bridge' => 'vmbr0', 'vlan' => null, 'cidr' => '192.168.10.0/24', 'gateway' => '192.168.10.1',
                'dns' => '192.168.10.5', 'searchdomain' => 'muster.example', 'pool_start' => '192.168.10.50', 'pool_end' => '192.168.10.99',
                'vmid_pattern' => null, 'firewall' => false, 'is_default' => true, 'prefix' => 24, 'created_at' => $created, 'updated_at' => $created],
            ['id' => 2, 'name' => 'DMZ (VLAN 20)', 'bridge' => 'vmbr0', 'vlan' => 20, 'cidr' => '192.168.20.0/24', 'gateway' => '192.168.20.1',
                'dns' => '192.168.10.5', 'searchdomain' => 'muster.example', 'pool_start' => '192.168.20.10', 'pool_end' => '192.168.20.49',
                'vmid_pattern' => '{o3}{o4:03}', 'firewall' => true, 'is_default' => false, 'prefix' => 24, 'created_at' => $created, 'updated_at' => $created],
        ];
    }

    private static function firstFree(array $profile): string
    {
        return $profile['id'] === 1 ? '192.168.10.57' : (string) $profile['pool_start'];
    }

    /** VMID from the pattern of a profile ({o3}{o4:03}: 192.168.20.10 → 20010); null without a pattern. */
    private static function vmidFor(?array $profile, string $ip): ?int
    {
        $pattern = (string) ($profile['vmid_pattern'] ?? '');
        $octets = explode('.', $ip);
        if ($pattern === '' || count($octets) !== 4) {
            return null;
        }

        return (int) preg_replace_callback('/\{o([1-4])(?::(\d+))?\}/', fn ($m) => str_pad($octets[$m[1] - 1], (int) ($m[2] ?? 0), '0', STR_PAD_LEFT), $pattern);
    }

    private static function patternPreview(array $state): ?string
    {
        $pattern = trim((string) ($state['vmid_pattern'] ?? ''));
        if ($pattern === '') {
            return null;
        }
        $ip = trim((string) ($state['pool_start'] ?? '')) ?: preg_replace('#\.0/\d+$#', '.1', (string) ($state['cidr'] ?? '')) ?: '192.168.10.89';
        $vlan = ctype_digit(trim((string) ($state['vlan'] ?? ''))) ? (int) $state['vlan'] : null;
        $vmid = self::vmidFor(['vmid_pattern' => str_replace('{vlan}', (string) $vlan, $pattern)], $ip);

        return $vmid === null || $vmid < 100
            ? 'Ergibt mit '.$ip.($vlan ? " in VLAN {$vlan}" : '').' keine gültige VMID.'
            : $ip.($vlan ? " in VLAN {$vlan}" : '').' → VMID '.$vmid;
    }

    private function deployerKey(): string
    {
        return 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI'.substr(base64_encode(self::rng('pk95proxapps-deployer')->getBytes(33)), 0, 43).' pk95proxapps-deployer';
    }

    private function adminKey(): string
    {
        return 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI'.substr(base64_encode(self::rng('proxapps-admin-key')->getBytes(33)), 0, 43).' t.becker@MAC-BECKER';
    }

    // ---- catalog ------------------------------------------------------------------------

    /** @return list<array<string, mixed>> AppDefinition, sorted like Catalog::all() (category, name) */
    private function catalog(): array
    {
        $port = fn (string $label, string $default = '8080', string $help = 'Port im Container-LXC (Ziel für den Reverse Proxy).') => self::param('WEB_PORT', 'Port', 'number', $default, $help, ['min' => 1, 'max' => 65535]);
        $admin = fn (string $default = 'admin') => self::param('ADMIN_USER', 'Admin-Benutzer', 'text', $default, 'Name des ersten Administrator-Kontos.', ['required' => true]);
        $password = fn (string $key = 'ADMIN_PASSWORD', string $label = 'Admin-Passwort') => self::param($key, $label, 'password', null,
            'Leer lassen, um ein sicheres Passwort zu erzeugen.', ['required' => true, 'generate' => true, 'min_length' => 12]);
        $web = fn (string $p) => [['port' => '{WEB_PORT}', 'proto' => 'tcp', 'label' => $p]];

        $apps = [
            self::def('adguard-home', 'AdGuard Home', 'Netzwerkweiter Werbe- und Tracker-Blocker mit eigenem DNS-Server.', 'Netzwerk', 'adguard', [1, 512, 512, 4],
                [$port('Web-Oberfläche', '3000')], [...$web('Web-Oberfläche'), ['port' => '53', 'proto' => 'udp', 'label' => 'DNS']],
                'https://adguard.com/adguard-home/overview.html', 'https://github.com/AdguardTeam/AdGuardHome',
                'AdGuard Home filtert Werbung und Tracker für alle Geräte im Netz, ganz ohne Software auf den Clients.'),
            self::def('authentik', 'authentik', 'Single Sign-On und Identitätsanbieter (OIDC, SAML, LDAP, Forward Auth).', 'Sicherheit', 'authentik', [2, 2048, 1024, 16],
                [self::param('ADMIN_EMAIL', 'Admin-E-Mail', 'text', 'admin@example.de', 'Adresse des Kontos akadmin.'), $password('ADMIN_PASSWORD'), $port('Web-Oberfläche', '9000')],
                $web('authentik (HTTP)'), 'https://docs.goauthentik.io', 'https://github.com/goauthentik/authentik',
                'authentik bündelt die Anmeldung an allen selbst betriebenen Diensten: ein Konto, Zwei-Faktor-Anmeldung und zentrale Rechte.'),
            self::def('gitea', 'Gitea', 'Schlanker Git-Server mit Issues, Pull Requests, Paketen und Actions.', 'Entwicklung', 'gitea', [2, 1024, 512, 20],
                [$admin('gitadmin'), $password(), $port('Web-Oberfläche', '3000'), self::param('ROOT_URL', 'Öffentliche Adresse (optional)', 'text', '', 'z. B. https://git.example.de – für Klon-Links und E-Mails.')],
                [...$web('Gitea (HTTP)'), ['port' => '22', 'proto' => 'tcp', 'label' => 'Git über SSH']], 'https://docs.gitea.com', 'https://github.com/go-gitea/gitea',
                "Gitea ist ein selbst gehosteter Git-Dienst in einer einzigen Binärdatei. PK95 ProxApps installiert das offizielle Release mit PostgreSQL,\nlegt das Admin-Konto an und richtet Git über SSH auf Port 22 ein."),
            self::def('forgejo', 'Forgejo', 'Eigener Git-Server mit Issues, Pull Requests, Wiki und CI.', 'Entwicklung', 'forgejo', [2, 1024, 512, 20],
                [$admin('forgejo'), $password(), $port('Web-Oberfläche', '3000')], $web('Forgejo (HTTP)'), 'https://forgejo.org/docs/latest/', 'https://codeberg.org/forgejo/forgejo',
                'Forgejo ist ein gemeinschaftlich entwickelter Git-Server, kompatibel zu Gitea.'),
            self::def('rustdesk-server', 'RustDesk Server', 'Eigener ID- und Relay-Server für RustDesk-Fernwartung.', 'Fernwartung', 'rustdesk', [1, 512, 512, 4],
                [], [['port' => '21115-21119', 'proto' => 'tcp', 'label' => 'ID- und Relay-Server'], ['port' => '21116', 'proto' => 'udp', 'label' => 'NAT-Erkennung']],
                'https://rustdesk.com/docs/de/self-host/', 'https://github.com/rustdesk/rustdesk-server',
                'Fernwartung über den eigenen Server: Verbindungen laufen nicht über fremde Relays.', false),
            self::def('immich', 'Immich', 'Fotos und Videos vom Handy sichern und durchsuchen – der Ersatz für Google Fotos.', 'Medien', 'immich', [4, 6144, 2048, 64],
                [$port('Web-Oberfläche', '2283'), self::param('UPLOAD_PATH', 'Ablage für Fotos', 'text', '/srv/immich/library', 'Pfad im Container, gern ein eingebundenes NAS-Verzeichnis.')],
                $web('Immich (HTTP)'), 'https://immich.app', 'https://github.com/immich-app/immich',
                'Immich sichert Fotos und Videos automatisch vom Smartphone, erkennt Gesichter und Orte und macht die Sammlung durchsuchbar.'),
            self::def('jellyfin', 'Jellyfin', 'Eigener Medienserver für Filme, Serien, Musik und Fotos.', 'Medien', 'jellyfin', [2, 2048, 1024, 16],
                [$port('Web-Oberfläche', '8096'), self::param('MEDIA_PATH', 'Medienverzeichnis', 'text', '/srv/media', 'Wird als Bibliothek angelegt.')],
                $web('Jellyfin (HTTP)'), 'https://jellyfin.org/docs/', 'https://github.com/jellyfin/jellyfin',
                'Jellyfin streamt Filme, Serien und Musik auf Smart-TV, Browser und Smartphone – ohne Abo und ohne Konto beim Hersteller.'),
            self::def('bookstack', 'BookStack', 'Wiki und Dokumentation in Regalen, Büchern, Kapiteln und Seiten.', 'Produktivität', 'bookstack', [1, 1024, 512, 10],
                [self::param('APP_URL', 'Adresse', 'text', '', 'z. B. https://wiki.example.de – BookStack baut damit alle Links.'), $password(), $port('Web-Oberfläche', '80')],
                $web('BookStack (HTTP)'), 'https://www.bookstackapp.com/docs/', 'https://github.com/BookStackApp/BookStack',
                'BookStack ordnet Wissen wie eine Bibliothek: Regale, Bücher, Kapitel, Seiten. Mit WYSIWYG-Editor, Suche und Rechten pro Buch.'),
            self::def('nextcloud', 'Nextcloud', 'Dateien, Kalender, Kontakte, Office und Talk aus einem Guss.', 'Produktivität', 'nextcloud', [4, 6144, 2048, 64],
                [$admin(), $password(), self::param('TRUSTED_DOMAINS', 'Zusätzliche Domains', 'text', '', 'Durch Leerzeichen getrennt, z. B. cloud.example.de.'),
                    self::param('PHP_MEMORY_LIMIT', 'PHP-Speicherlimit', 'select', '1G', 'Mehr für große Uploads und Office.', ['options' => [
                        ['value' => '512M', 'label' => '512 MB'], ['value' => '1G', 'label' => '1 GB (empfohlen)'], ['value' => '2G', 'label' => '2 GB']]])],
                [['port' => '443', 'proto' => 'tcp', 'label' => 'Nextcloud (HTTPS)']], 'https://nextcloud.com', 'https://github.com/nextcloud/server',
                "Nextcloud ist die Kollaborationsplattform für Dateien, Kalender, Kontakte, Office und Videokonferenzen.\nPK95 ProxApps installiert Nextcloud mit PostgreSQL, Redis und PHP-FPM, aktiviert Kalender, Kontakte und Talk\nund richtet die Hintergrundjobs per systemd-Timer ein."),
            self::def('paperless-ngx', 'Paperless-ngx', 'Dokumente scannen, per OCR durchsuchbar machen und automatisch ablegen.', 'Produktivität', 'paperless', [2, 3072, 1024, 32],
                [$admin(), $password(), self::param('OCR_LANGUAGE', 'OCR-Sprachen', 'select', 'deu+eng', 'Sprachen der Texterkennung.', ['options' => [
                    ['value' => 'deu', 'label' => 'Deutsch'], ['value' => 'deu+eng', 'label' => 'Deutsch und Englisch'], ['value' => 'eng', 'label' => 'Englisch']]]),
                    $port('Web-Oberfläche', '8000')],
                $web('Paperless-ngx (HTTP)'), 'https://docs.paperless-ngx.com', 'https://github.com/paperless-ngx/paperless-ngx',
                'Paperless-ngx macht aus Papier ein durchsuchbares Archiv: Scans landen im Eingangsordner, werden per OCR gelesen, verschlagwortet und abgelegt.'),
            self::def('stirling-pdf', 'Stirling-PDF', 'PDF-Werkzeugkasten im Browser – zusammenfügen, teilen, OCR, umwandeln.', 'Produktivität', 'stirling-pdf', [2, 4096, 1024, 16],
                [$port('Web-Oberfläche', '8080')], $web('Stirling-PDF (HTTP)'), 'https://docs.stirlingpdf.com', 'https://github.com/Stirling-Tools/Stirling-PDF',
                'Über 50 PDF-Werkzeuge im Browser, die Dokumente verlassen dabei nie das eigene Netz.'),
            self::def('vaultwarden', 'Vaultwarden', 'Schlanker, Bitwarden-kompatibler Passwort-Server für Familie und Team.', 'Sicherheit', 'vaultwarden', [1, 1024, 512, 8],
                [$password('ADMIN_TOKEN', 'Admin-Token'),
                    self::param('TLS_MODE', 'HTTPS', 'select', 'proxy', 'Die Web-Oberfläche und die Apps funktionieren nur über HTTPS.', ['required' => true, 'options' => [
                        ['value' => 'proxy', 'label' => 'Über meinen Reverse Proxy (empfohlen)'], ['value' => 'self_signed', 'label' => 'Selbstsigniertes Zertifikat (nur LAN)']]]),
                    self::param('DOMAIN', 'Öffentliche Adresse (optional)', 'text', '', 'z. B. https://vault.example.de – wird für Links in E-Mails und für WebAuthn benötigt.'),
                    $port('Web-Oberfläche', '8000'),
                    self::param('SIGNUPS_ALLOWED', 'Registrierung erlauben', 'boolean', true, 'Nach dem Anlegen der Konten in der Admin-Seite abschalten.')],
                $web('Vaultwarden (HTTP oder HTTPS)'), 'https://github.com/dani-garcia/vaultwarden/wiki', 'https://github.com/dani-garcia/vaultwarden',
                "Vaultwarden ist eine ressourcenschonende Server-Implementierung der Bitwarden-API. Alle offiziellen Bitwarden-Apps\nfunktionieren damit. PK95 ProxApps betreibt das offizielle Image im LXC und erzeugt den Admin-Token."),
            self::def('home-assistant', 'Home Assistant', 'Smart Home zentral steuern und automatisieren – lokal, ohne Cloud.', 'Smart Home', 'homeassistant', [2, 2048, 1024, 32],
                [$port('Web-Oberfläche', '8123')], $web('Home Assistant (HTTP)'), 'https://www.home-assistant.io', 'https://github.com/home-assistant/core',
                'Home Assistant verbindet tausende Geräte und Dienste und automatisiert sie lokal im eigenen Netz.'),
            self::def('node-red', 'Node-RED', 'Automationen und Datenflüsse im Browser zusammenklicken – ideal neben Home Assistant.', 'Smart Home', 'nodered', [1, 1024, 512, 8],
                [$port('Editor', '1880')], $web('Node-RED-Editor'), 'https://nodered.org', 'https://github.com/node-red/node-red',
                'Node-RED verbindet Geräte, APIs und Dienste mit grafischen Abläufen.'),
        ];
        usort($apps, fn (array $a, array $b) => [$a['category'], $a['name']] <=> [$b['category'], $b['name']]);

        return $apps;
    }

    private function app(string $id): ?array
    {
        return collect($this->catalog())->firstWhere('id', $id);
    }

    /**
     * @param  array{0: int, 1: int, 2: int, 3: int}  $res  cores, memory, swap, disk
     * @return array<string, mixed>
     */
    private static function def(string $id, string $name, string $summary, string $category, string $hostname, array $res, array $params,
        array $ports, string $website, string $source, string $description, bool $proxy = true): array
    {
        return [
            'id' => $id, 'name' => $name, 'summary' => $summary, 'description' => $description, 'category' => $category, 'version' => 'latest',
            'website' => $website, 'source' => $source, 'hostname' => $hostname, 'template' => 'debian-13-standard',
            'resources' => ['cores' => $res[0], 'memory' => $res[1], 'swap' => $res[2], 'disk' => $res[3]],
            'lxc' => ['unprivileged' => true, 'nesting' => true, 'onboot' => true],
            'tags' => [], 'parameters' => $params, 'ports' => $ports, 'installScript' => 'install.sh',
            'healthcheck' => ['url' => '{HEALTH_URL}'], 'access' => [], 'notes' => '',
            'iconPath' => $id, 'path' => '/app/catalog/'.$id,
            'updates' => ['script' => 'update.sh', 'installed_version' => '', 'latest_version' => ['url' => '', 'json' => '']],
            'proxy' => $proxy ? ['subdomain' => $hostname] : null,
        ];
    }

    /** @return array<string, mixed> one catalog parameter with every key the deploy form reads */
    private static function param(string $key, string $label, string $type, mixed $default, string $help, array $extra = []): array
    {
        return $extra + [
            'key' => $key, 'label' => $label, 'type' => $type, 'default' => $default, 'required' => false, 'help' => $help,
            'generate' => false, 'min_length' => null, 'pattern' => null, 'min' => null, 'max' => null, 'options' => [],
        ];
    }

    /** @return array<string, mixed> the deploy form's values (DeployFormService::defaults) */
    private function deployDefaults(array $app, ?array $from): array
    {
        $params = [];
        foreach ($app['parameters'] as $p) {
            $params[$p['key']] = $p['type'] === 'password' ? '' : ($p['default'] ?? '');
        }
        $v = [
            'connection_id' => '1', 'node' => 'pve2', 'hostname' => $app['hostname'], 'vmid' => '207',
            'cores' => $app['resources']['cores'], 'memory' => $app['resources']['memory'], 'swap' => $app['resources']['swap'], 'disk' => $app['resources']['disk'],
            'rootfs_storage' => 'local-zfs', 'template_storage' => 'local', 'template' => '',
            'profile_id' => '1', 'net_mode' => 'static', 'ip' => '192.168.10.57', 'prefix' => '24', 'gateway' => '192.168.10.1', 'bridge' => 'vmbr0',
            'vlan' => '', 'dns' => '192.168.10.5', 'searchdomain' => 'muster.example', 'firewall' => false,
            'unprivileged' => true, 'nesting' => true, 'onboot' => true, 'tags' => 'pk95', 'root_password' => '', 'ssh_keys' => $this->adminKey(),
            'apt_upgrade' => true, 'destroy_on_failure' => true, 'params' => $params,
            'subdomain' => ! empty($app['proxy']) ? $app['hostname'].'.muster.example' : '', 'proxy' => ! empty($app['proxy']),
        ];
        if ($from !== null) {
            $spec = $from['spec'];
            foreach (['node', 'hostname', 'cores', 'memory', 'swap', 'disk', 'rootfs_storage', 'template_storage', 'tags'] as $k) {
                $v[$k] = $spec[$k];
            }
            $v['params'] = array_merge($params, $spec['params']);
            $v['subdomain'] = $spec['subdomain'] ?? $v['subdomain'];
        }

        return $v;
    }

    // ---- deployments --------------------------------------------------------------------

    /**
     * Deployments by id (BridgeSerializer::model: attributes, connection, is_active, has_updates …).
     *
     * @return array<int, array<string, mixed>>
     */
    private function allDeployments(): array
    {
        $day = self::DAY;
        $list = [
            // [id, app, hostname, vmid, node, ip, status, step, created (s ago), duration (s), subdomain, versions [installed, latest, os], resources]
            [1, 'nextcloud', 'nextcloud', 201, 'pve1', 51, 'success', 'done', 45 * $day + 5 * 3600 + 1260, 734, 'nextcloud', ['34.0.2', '34.0.3', 12]],
            [2, 'vaultwarden', 'vault', 202, 'pve1', 52, 'success', 'done', 44 * $day + 2 * 3600 + 420, 188, 'vault', ['1.35.2', '1.35.2', 0]],
            [3, 'gitea', 'git', 203, 'pve2', 53, 'success', 'done', 38 * $day + 6 * 3600 + 2040, 241, 'git', ['1.26.3', '1.27.0', 3]],
            [4, 'bookstack', 'wiki', 204, 'pve2', 54, 'success', 'done', 31 * $day + 3 * 3600 + 900, 392, 'wiki', ['v26.10.2', 'v26.10.2', 0]],
            [5, 'paperless-ngx', 'paperless', 205, 'pve2', 55, 'success', 'done', 26 * 3600 + 540, 506, 'paperless', ['2.21.4', '2.21.4', 0]],
            [6, 'stirling-pdf', 'pdf', 206, 'pve1', 56, 'removed', 'removed', 22 * 3600 + 1800, 297, 'pdf', null],
            [7, 'immich', 'fotos', 207, 'pve1', 57, 'failed', 'verify', 18 * 3600 + 720, 1023, 'fotos', null, ['memory' => 4096]],
            [8, 'jellyfin', 'medien', 206, 'pve1', 56, 'running', 'install', 190, null, 'medien', null],
        ];
        $out = [];
        foreach ($list as $row) {
            [$id, $appId, $host, $vmid, $node, $ip, $status, $step, $created, $duration, $sub, $versions] = $row;
            $app = $this->app($appId);
            $spec = $this->spec($app, $host, $vmid, $node, '192.168.10.'.$ip, $sub, $row[12] ?? []);
            $finished = match (true) {
                $duration === null => null,
                $status === 'removed' => self::ago(5 * 3600 + 610),
                default => self::ago($created - $duration),
            };
            [$installed, $latest, $os] = $versions ?? [null, null, null];
            $checked = $versions === null ? null : self::ago(2 * 3600 + 1140 + $id * 37);
            $out[$id] = [
                'id' => $id, 'app_id' => $appId, 'app_name' => $app['name'], 'connection_id' => 1, 'node' => $node, 'vmid' => $vmid,
                'hostname' => $host, 'ip' => '192.168.10.'.$ip, 'status' => $status, 'step' => $step, 'spec' => $spec,
                'result' => $this->result($app, $status, '192.168.10.'.$ip, $spec),
                'error' => $status === 'failed' ? 'Funktionsprüfung fehlgeschlagen: http://192.168.10.57:2283/ antwortet nach 600 s nicht (Verbindung abgelehnt). '
                    .'Immich braucht für die Gesichtserkennung mindestens 6144 MB RAM – der Container hatte 4096 MB.' : null,
                'cancel_requested' => false,
                'finished_at' => $finished,
                'created_at' => self::ago($created),
                'updated_at' => $finished ?? self::ago(5),
                'app_version' => $installed, 'latest_version' => $latest, 'os_updates' => $os, 'updates_checked_at' => $checked, 'update_check_error' => null,
                'connection' => ['id' => 1, 'name' => 'Proxmox-Cluster Musterstadt'],
                'is_active' => $status === 'running',
                'has_updates' => $versions !== null && ($installed !== $latest || $os > 0),
                'app_update_available' => $versions !== null && $installed !== $latest,
            ];
        }

        return $out;
    }

    /** @return array<string, mixed> */
    private function spec(array $app, string $host, int $vmid, string $node, string $ip, string $sub, array $override): array
    {
        $params = [];
        foreach ($app['parameters'] as $p) {
            if ($p['type'] !== 'password') {
                $params[$p['key']] = match ($p['key']) {
                    'ROOT_URL', 'APP_URL', 'DOMAIN' => 'https://'.$sub.'.muster.example',
                    'TRUSTED_DOMAINS' => $sub.'.muster.example',
                    'SIGNUPS_ALLOWED' => false,
                    default => $p['default'],
                };
            }
        }

        return array_merge([
            'hostname' => $host, 'vmid' => $vmid, 'node' => $node,
        ], $app['resources'], [
            'rootfs_storage' => 'local-zfs', 'template_storage' => 'local', 'template' => '',
            'unprivileged' => true, 'nesting' => true, 'onboot' => true, 'tags' => 'pk95', 'apt_upgrade' => true, 'destroy_on_failure' => true,
            'net' => ['mode' => 'static', 'ip' => $ip, 'prefix' => 24, 'gateway' => '192.168.10.1', 'bridge' => 'vmbr0', 'vlan' => null,
                'dns' => '192.168.10.5', 'searchdomain' => 'muster.example', 'firewall' => false],
            'profile_id' => 1, 'params' => $params, 'proxy' => true, 'subdomain' => $sub,
        ], $override);
    }

    /** @return array<string, mixed> */
    private function result(array $app, string $status, string $ip, array $spec): array
    {
        $port = $spec['params']['WEB_PORT'] ?? null;
        $url = match ($app['id']) {
            'nextcloud' => 'https://'.$ip.'/',
            'bookstack' => 'http://'.$ip.'/',
            default => 'http://'.$ip.($port ? ':'.$port : '').'/',
        };
        $base = match ($app['id']) {
            'nextcloud' => ['user' => 'admin', 'password_param' => 'ADMIN_PASSWORD',
                'notes' => "Kalender, Kontakte, Talk und Nextcloud Office sind aktiviert.\nHintergrundjobs laufen per systemd-Timer alle 5 Minuten; Redis dient als Cache und für Dateisperren."],
            'vaultwarden' => ['password_param' => 'ADMIN_TOKEN',
                'notes' => "Admin-Seite: /admin (mit dem Admin-Token oben).\nRegistrierung ist abgeschaltet – neue Konten über „Benutzer einladen“ in der Admin-Seite anlegen."],
            'gitea' => ['user' => 'gitadmin', 'password_param' => 'ADMIN_PASSWORD',
                'notes' => "Klonen per SSH: git@git.muster.example:<organisation>/<repository>.git\nActions-Runner sind noch nicht eingerichtet."],
            'bookstack' => ['user' => 'admin@admin.com', 'password_param' => 'ADMIN_PASSWORD',
                'notes' => 'Bitte nach der ersten Anmeldung E-Mail-Adresse und Namen des Admin-Kontos ändern.'],
            'paperless-ngx' => ['user' => 'admin', 'password_param' => 'ADMIN_PASSWORD',
                'notes' => "Eingangsordner: /opt/paperless/consume – dort abgelegte PDFs und Scans werden automatisch verarbeitet.\nOCR-Sprachen: Deutsch und Englisch."],
            default => [],
        };

        return match ($status) {
            'success' => ['url' => $url] + $base,
            'removed' => ['url' => $url, 'container_removed' => true],
            'failed' => ['container_removed' => true],
            default => [],
        };
    }

    /** @return array<string, string> */
    private function stepStates(array $d): array
    {
        $keys = array_column(self::STEPS, 0);
        $pos = array_search($d['step'], $keys, true);
        $states = [];
        foreach ($keys as $i => $key) {
            $states[$key] = match (true) {
                in_array($d['status'], ['success', 'removed'], true), $pos !== false && $i < $pos => 'done',
                $pos === $i && $d['status'] === 'running' => 'active',
                $pos === $i && $d['status'] === 'failed' => 'error',
                default => 'pending',
            };
        }

        return $states;
    }

    /** A made-up password for "Anzeigen" (stable per deployment). */
    private function secrets(array $d): string
    {
        $chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
        $rng = self::rng('proxapps-secret-'.$d['id']);

        return implode('-', array_map(fn () => implode('', array_map(fn () => $chars[$rng->getInt(0, strlen($chars) - 1)], range(1, 5))), range(1, 4)));
    }

    /**
     * Update runs of a deployment, newest first (UpdateRun + is_active, status_label, step_label).
     *
     * @return list<array<string, mixed>>
     */
    private function updateRuns(int $deploymentId): array
    {
        $runs = [
            // [id, deployment, status, trigger, days ago, from, to, packages, error, snapshot kept]
            [9, 2, 'success', 'schedule', 2, '1.35.1', '1.35.2', 7, null, true],
            [8, 4, 'success', 'schedule', 2, 'v26.10.2', 'v26.10.2', 4, null, true],
            [7, 1, 'success', 'manual', 9, '34.0.1', '34.0.2', 21, null, true],
            [6, 3, 'success', 'manual', 23, '1.26.2', '1.26.3', 9, null, true],
            [5, 1, 'rolled_back', 'schedule', 16, '34.0.0', '34.0.1', 14,
                'Funktionsprüfung fehlgeschlagen: https://192.168.10.51/ antwortet mit HTTP 503 (Wartungsmodus). Snapshot wiederhergestellt.', false],
            [4, 2, 'success', 'schedule', 19, '1.35.0', '1.35.1', 11, null, false],
            [3, 4, 'success', 'schedule', 19, 'v26.10.1', 'v26.10.2', 6, null, false],
            [2, 1, 'success', 'schedule', 30, '33.0.4', '34.0.0', 18, null, false],
        ];
        $labels = ['success' => 'Erfolgreich', 'rolled_back' => 'Zurückgerollt', 'failed' => 'Fehlgeschlagen'];
        $out = [];
        foreach ($runs as [$id, $deployment, $status, $trigger, $days, $from, $to, $packages, $error, $kept]) {
            if ($deployment !== $deploymentId) {
                continue;
            }
            $started = Carbon::now('Europe/Berlin')->subDays($days)->setTime($trigger === 'schedule' ? 3 : 17, $trigger === 'schedule' ? 30 : 12, 4 + $id);
            $finished = $started->copy()->addSeconds(180 + $packages * 9);
            $out[] = [
                'id' => $id, 'deployment_id' => $deployment, 'status' => $status, 'trigger' => $trigger, 'step' => $status === 'success' ? 'u_cleanup' : 'u_rollback',
                'snapshot' => 'pk95proxapps_upd_'.$started->format('Ymd_His'), 'snapshot_exists' => $kept,
                'from_version' => $from, 'to_version' => $to, 'os_packages' => $packages, 'error' => $error,
                'started_at' => $started->toIso8601String(), 'finished_at' => $finished->toIso8601String(),
                'created_at' => $started->toIso8601String(), 'updated_at' => $finished->toIso8601String(),
                'is_active' => false, 'status_label' => $labels[$status], 'step_label' => $status === 'success' ? 'Aufräumen' : 'Rollback',
            ];
        }

        return $out;
    }

    private static function paginator(array $rows): array
    {
        return ['__paginator' => true, 'data' => array_slice($rows, 0, 50), 'current_page' => 1, 'last_page' => 1, 'total' => count($rows)];
    }

    // ---- log ----------------------------------------------------------------------------

    /**
     * The deployment's protocol as Show::logLines() sends it.
     *
     * @return list<array{id: int, level: string, step: ?string, message: string, time: string}>
     */
    private function logLines(array $d): array
    {
        $s = $d['spec'];
        $ip = $d['ip'];
        $vmid = $d['vmid'];
        $url = $d['result']['url'] ?? 'http://'.$ip.(isset($s['params']['WEB_PORT']) ? ':'.$s['params']['WEB_PORT'] : '').'/';
        $lines = [
            ['step', 'validate', '── Prüfungen'],
            ['info', 'validate', "Verbindung zu {$d['node']} steht (Proxmox VE 9.1.2)."],
            ['info', 'validate', "VMID {$vmid} ist frei."],
            ['info', 'validate', "IP {$ip} ist frei."],
            ['step', 'template', '── Debian-Vorlage'],
            ['info', 'template', 'Verwende vorhandene Vorlage local:vztmpl/'.self::TEMPLATE],
            ['step', 'create', '── Container anlegen'],
            ['info', 'create', "Lege CT {$vmid} '{$d['hostname']}' auf {$d['node']} an ({$s['cores']} Kerne, {$s['memory']} MB RAM, {$s['disk']} GB auf {$s['rootfs_storage']}) …"],
            ['task', 'create', "extracting archive '/var/lib/vz/template/cache/".self::TEMPLATE."'"],
            ['task', 'create', 'Total bytes read: 539238400 (515MiB, 172MiB/s)'],
            ['task', 'create', 'Detected container architecture: amd64'],
            ['task', 'create', 'TASK OK'],
            ['info', 'create', 'Tags gesetzt: pk95proxapps, pk95'],
            ['step', 'start', '── Container starten'],
            ['info', 'start', 'Container läuft.'],
            ['step', 'network', '── Netzwerk & SSH'],
            ['info', 'network', 'Erwartete SSH-Hostschlüssel: SHA256:'.substr(base64_encode(self::rng('proxapps-hostkey-'.$d['id'])->getBytes(32)), 0, 43)],
            ['info', 'network', "Verbinde per SSH mit root@{$ip} …"],
            ['info', 'network', 'SSH-Verbindung steht.'],
            ['step', 'base', '── Grundsystem'],
            ['out', 'base', 'Hit:1 http://deb.debian.org/debian trixie InRelease'],
            ['out', 'base', 'Get:2 http://security.debian.org/debian-security trixie-security InRelease [43.4 kB]'],
            ['out', 'base', 'Get:3 http://deb.debian.org/debian trixie-updates InRelease [47.1 kB]'],
            ['out', 'base', 'Reading package lists...'],
            ['out', 'base', '14 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.'],
            ['info', 'base', 'Zeitzone Europe/Berlin gesetzt, Pakete aktuell.'],
            ['step', 'install', '── App installieren'],
            ...array_map(fn (string $l) => [str_starts_with($l, '> ') ? 'info' : 'out', 'install', ltrim($l, '> ')], $this->installLines($d)),
        ];
        if ($d['status'] !== 'running') {
            $lines[] = ['step', 'verify', '── Funktionsprüfung'];
            $lines[] = ['info', 'verify', "Prüfe {$url} …"];
        }
        if (in_array($d['status'], ['success', 'removed'], true)) {
            $lines[] = ['info', 'verify', 'Antwort HTTP 200 – Dienst erreichbar.'];
            $lines[] = ['success', 'done', "✔ {$d['app_name']} ist bereit: {$url}"];
        }
        if ($d['status'] === 'failed') {
            $lines[] = ['info', 'verify', 'Noch keine Antwort (Verbindung abgelehnt) – warte …'];
            $lines[] = ['info', 'verify', 'Noch keine Antwort (Verbindung abgelehnt) – warte …'];
            $lines[] = ['error', 'verify', '✖ '.$d['error']];
            $lines[] = ['info', 'verify', "Entferne Container {$vmid} …"];
            $lines[] = ['info', 'verify', 'Container entfernt.'];
        }
        if ($d['status'] === 'removed') {
            array_push($lines,
                ['step', 'r_check', '── Prüfungen'],
                ['info', 'r_check', "CT {$vmid} trägt den Tag pk95proxapps und heißt {$d['hostname']} – passt."],
                ['step', 'r_stop', '── Container stoppen'],
                ['info', 'r_stop', "Fahre CT {$vmid} herunter …"],
                ['task', 'r_stop', 'TASK OK'],
                ['step', 'r_destroy', '── Container löschen'],
                ['info', 'r_destroy', "Lösche CT {$vmid} samt Disks …"],
                ['task', 'r_destroy', "Removing image: 100% complete...done.\nTASK OK"],
                ['step', 'r_cleanup', '── Aufräumen'],
                ['success', 'removed', 'Container entfernt.'],
            );
        }

        // spread over the deployment's run time; the removal at its own time
        $start = Carbon::parse($d['created_at']);
        $end = $d['finished_at'] !== null && $d['status'] !== 'removed' ? Carbon::parse($d['finished_at']) : $start->copy()->addSeconds(185);
        if ($d['status'] === 'removed') {
            $end = $start->copy()->addSeconds(297);
        }
        $span = max(1, $end->getTimestamp() - $start->getTimestamp());
        $removalAt = null;
        $out = [];
        $n = count($lines);
        foreach ($lines as $i => [$level, $step, $message]) {
            if ($step === 'r_check' && $removalAt === null) {
                $removalAt = Carbon::parse($d['finished_at'])->subSeconds(40);
            }
            $at = $removalAt !== null
                ? $removalAt->copy()->addSeconds(($i - ($n - 10)) * 4)
                : $start->copy()->addSeconds((int) round($span * ($i / max(1, $n - 1)) ** 1.4));
            $out[] = ['id' => $d['id'] * 1000 + $i + 1, 'level' => $level, 'step' => $step, 'message' => $message, 'time' => Format::time($at)];
        }

        return $out;
    }

    /** @return list<string> output of the app's install script ("> " = ProxApps' own line) */
    private function installLines(array $d): array
    {
        $secret = $d['app_id'] === 'vaultwarden' ? 'ADMIN_TOKEN' : 'ADMIN_PASSWORD';

        return match ($d['app_id']) {
            'nextcloud' => ["> Geheimer Wert {$secret} übernommen (verschlüsselt gespeichert).",
                'Installiere PostgreSQL 17, Redis und PHP 8.4 …', 'Setting up postgresql-17 (17.6-1) ...', 'Setting up redis-server (5:8.0.2-3) ...',
                'Lade Nextcloud 34.0.2 herunter und prüfe die Signatur …', 'occ maintenance:install --database pgsql --admin-user admin',
                'Nextcloud was successfully installed', 'occ app:enable calendar contacts spreed richdocumentscode',
                'calendar 6.1.2 enabled', 'contacts 8.1.0 enabled', 'spreed 22.0.4 enabled', '> ADMIN_USER = admin'],
            'vaultwarden' => ["> Geheimer Wert {$secret} übernommen (verschlüsselt gespeichert).",
                'Installiere Docker Engine …', 'docker pull vaultwarden/server:1.35.2', '1.35.2: Pulling from vaultwarden/server',
                'Status: Downloaded newer image for vaultwarden/server:1.35.2', 'Admin-Token als Argon2-Hash gespeichert.', 'Container vaultwarden gestartet.'],
            'gitea' => ["> Geheimer Wert {$secret} übernommen (verschlüsselt gespeichert).",
                'Lade gitea 1.26.2 (linux-amd64) herunter …', 'Lege Benutzer git und /var/lib/gitea an …', 'Setting up postgresql-17 (17.6-1) ...',
                'gitea admin user create --admin --username gitadmin', "New user 'gitadmin' has been successfully created!", 'systemctl enable --now gitea'],
            'bookstack' => ["> Geheimer Wert {$secret} übernommen (verschlüsselt gespeichert).",
                'Installiere PHP 8.4, MariaDB und nginx …', 'composer install --no-dev --no-interaction', 'Generating optimized autoload files',
                'php artisan migrate --force', 'INFO  Running migrations.', 'php artisan bookstack:create-admin --email=admin@admin.com'],
            'paperless-ngx' => ["> Geheimer Wert {$secret} übernommen (verschlüsselt gespeichert).",
                'Installiere Docker Engine …', 'docker compose pull', ' broker Pulled', ' db Pulled', ' gotenberg Pulled', ' tika Pulled', ' webserver Pulled',
                'docker compose up -d', 'Superuser admin angelegt.', '> OCR_LANGUAGE = deu+eng'],
            'stirling-pdf' => ['Installiere Docker Engine …', 'docker pull stirlingtools/stirling-pdf:latest', 'Status: Downloaded newer image for stirlingtools/stirling-pdf:latest',
                'Container stirling-pdf gestartet.'],
            'immich' => ['Installiere Docker Engine …', 'docker compose pull', ' database Pulled', ' redis Pulled', ' immich-machine-learning Pulled', ' immich-server Pulled',
                'docker compose up -d', ' Container immich_postgres  Started', ' Container immich_machine_learning  Started', ' Container immich_server  Started'],
            'jellyfin' => ['Füge die Paketquelle repo.jellyfin.org hinzu …', 'Get:5 https://repo.jellyfin.org/debian trixie InRelease [6,126 B]', 'Reading package lists...',
                'apt-get install -y jellyfin', 'The following NEW packages will be installed:', '  jellyfin jellyfin-ffmpeg7 jellyfin-server jellyfin-web',
                'Get:12 https://repo.jellyfin.org/debian trixie/main amd64 jellyfin-ffmpeg7 7.1.2-1 [79.1 MB]'],
            default => ['Installiere …'],
        };
    }

    // ---- icons --------------------------------------------------------------------------

    /** Generic app icons (as in ProxApps' catalog, none is a project's logo). */
    private const ICONS = [
        'adguard-home' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none"><path d="M32 4C21 4 11.5 7.2 6 10.4c0 22.4 6.4 40.6 26 49.6C51.6 51 58 32.8 58 10.4 52.5 7.2 43 4 32 4z" fill="#68BC71"/><path d="M32 4v56C51.6 51 58 32.8 58 10.4 52.5 7.2 43 4 32 4z" fill="#67B279"/><path d="M29.6 41.4 44.8 21a2.4 2.4 0 0 0-3.4-3.3L29.4 29.3l-5-5.6a2.4 2.4 0 0 0-3.6 3.2l7 7.8 1.8 1.9z" fill="#fff"/></svg>',
        'authentik' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#c2410c"/><path d="M32 10l18 6v13c0 12-8 21-18 25-10-4-18-13-18-25V16z" fill="#fff"/><circle cx="32" cy="28" r="6" fill="none" stroke="#c2410c" stroke-width="3.5"/><path d="M32 34v12M32 41h5M32 45h4" fill="none" stroke="#c2410c" stroke-width="3.5" stroke-linecap="round"/></svg>',
        'bookstack' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#0288d1"/><rect x="13" y="40" width="38" height="9" rx="2" fill="#fff"/><rect x="16" y="29" width="34" height="9" rx="2" fill="#b3e0f7"/><rect x="12" y="18" width="36" height="9" rx="2" fill="#fff"/><path d="M17 18v9M21 40v9M45 29v9" stroke="#0288d1" stroke-width="2"/></svg>',
        'forgejo' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#d9480f"/><g fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round"><path d="M22 18v28"/><path d="M42 24c0 10-20 8-20 18"/></g><circle cx="22" cy="16" r="5" fill="#fff"/><circle cx="22" cy="48" r="5" fill="#fff"/><circle cx="42" cy="22" r="5" fill="#fff"/></svg>',
        'gitea' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#609926"/><path d="M13 22h30v13a11 11 0 0 1-11 11h-8a11 11 0 0 1-11-11z" fill="#fff"/><path d="M43 26h3.5a5.5 5.5 0 0 1 0 11H42" fill="none" stroke="#fff" stroke-width="3.5"/><path d="M22 32l5 5 8-9" fill="none" stroke="#609926" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round"/></svg>',
        'home-assistant' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#18bcf2"/><path d="M32 11 10 31h6v21h32V31h6z" fill="#fff"/><circle cx="32" cy="34" r="4.5" fill="#18bcf2"/><path d="M32 38.5V50M32 44l-6-5M32 46l6-6" fill="none" stroke="#18bcf2" stroke-width="2.6" stroke-linecap="round"/></svg>',
        'immich' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#4250af"/><rect x="12" y="16" width="40" height="32" rx="4" fill="#fff"/><circle cx="23" cy="26" r="4" fill="#fa2921"/><path d="M12 44l12-12 9 9 6-6 13 13a4 4 0 0 1-4 0H16a4 4 0 0 1-4-4z" fill="#18c249"/></svg>',
        'jellyfin' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#5b3a9e"/><rect x="12" y="16" width="40" height="32" rx="4" fill="none" stroke="#fff" stroke-width="3.5"/><path d="M28 25l11 7-11 7z" fill="#fff"/></svg>',
        'nextcloud' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none"><rect width="64" height="64" rx="12" fill="#0082C9"/><circle cx="32" cy="32" r="9.5" stroke="#fff" stroke-width="5"/><circle cx="14.5" cy="32" r="5.5" stroke="#fff" stroke-width="4"/><circle cx="49.5" cy="32" r="5.5" stroke="#fff" stroke-width="4"/></svg>',
        'node-red' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#8f0000"/><path d="M22 22h6c5 0 6 4 6 10s1 10 6 10h2" fill="none" stroke="#fff" stroke-width="3" stroke-linecap="round"/><rect x="10" y="17" width="14" height="10" rx="3" fill="#fff"/><rect x="10" y="37" width="14" height="10" rx="3" fill="#fff"/><rect x="40" y="37" width="14" height="10" rx="3" fill="#fff"/></svg>',
        'paperless-ngx' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#17541f"/><path d="M20 12h17l9 9v31a2 2 0 0 1-2 2H20a2 2 0 0 1-2-2V14a2 2 0 0 1 2-2z" fill="#fff"/><path d="M37 12v9h9" fill="#cfe6d2"/><path d="M32 47c-7-3-8-11-2-17 3 6 8 8 7 14-1 2-3 3-5 3z" fill="#2e8b3e"/></svg>',
        'rustdesk-server' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#0b5fa5"/><rect x="12" y="15" width="40" height="27" rx="3" fill="#fff"/><rect x="16" y="19" width="32" height="19" rx="1.5" fill="#cfe2f3"/><path d="M26 42h12l2 6H24z" fill="#fff"/><rect x="20" y="48" width="24" height="3" rx="1.5" fill="#fff"/><path d="M29 23l9 6-9 6z" fill="#0b5fa5"/></svg>',
        'stirling-pdf' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#b91c1c"/><path d="M20 10h17l9 9v33a2 2 0 0 1-2 2H20a2 2 0 0 1-2-2V12a2 2 0 0 1 2-2z" fill="#fff"/><path d="M37 10v9h9" fill="#fecaca"/><text x="32" y="44" text-anchor="middle" font-family="Arial, Helvetica, sans-serif" font-size="11" font-weight="700" fill="#b91c1c">PDF</text></svg>',
        'vaultwarden' => '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none"><rect width="64" height="64" rx="12" fill="#175DDC"/><path d="M32 11 15 17v13c0 11 7.3 19.6 17 23 9.7-3.4 17-12 17-23V17L32 11z" fill="#fff"/><rect x="26" y="29" width="12" height="9" rx="1.5" fill="#175DDC"/><path d="M28.5 29v-3a3.5 3.5 0 0 1 7 0v3" stroke="#175DDC" stroke-width="2.2"/></svg>',
    ];
}
