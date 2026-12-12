<?php

namespace App\Modules\Proxy;

use App\Models\InstalledApp;
use App\Modules\Concerns\LoadsLazily;
use App\Modules\Concerns\TalksToApp;
use Livewire\Component;

/**
 * PK95 Proxy: maintenance page in Core mode. Caddy, the panel and the OS come with the
 * image (updated by Core); here remain the country database, the vulnerability check of
 * the panel's libraries and the run history.
 */
class Maintenance extends Component
{
    use LoadsLazily;
    use TalksToApp;

    public const PLACEHOLDER = [['header', 'Wartung', 1, 'sub' => 1], ['panels', 2, 'h-64', 'lg:grid-cols-2'], ['panel', 'h-40']];

    public InstalledApp $installedApp;

    public const ACTIONS = [
        'check' => 'Prüfung', 'security' => 'Sicherheitsupdates', 'all' => 'Alle Updates', 'caddy' => 'Caddy',
        'panel' => 'PK95 Proxy', 'geoip' => 'Länder-Datenbank', 'firewall' => 'Ländersperre',
    ];

    public function request(string $action): void
    {
        if (! in_array($action, ['check', 'geoip'], true)) {
            return;
        }
        if ($this->succeeded($this->appRequest(fn ($api) => $api->post('/api/updates/request', ['action' => $action])))) {
            $this->dispatch('notice', kind: 'success', text: self::ACTIONS[$action].' angestoßen.');
        }
    }

    public function render()
    {
        [$d, $error] = $this->load('/api/updates');
        $d = is_array($d) ? $d : null;
        $agent = $d['agent'] ?? null;
        $busy = $d !== null && (! empty($agent['running']) || ! empty($d['queued']));

        return view('modules.proxy.maintenance', [
            'd' => $d,
            'agent' => $agent,
            'busy' => $busy,
            'components' => $d === null ? [] : self::components($d),
            'loadError' => $error,
        ]);
    }

    /**
     * The vulnerability check per binary: the panel and, from PK95 Proxy 1.12.2, Caddy. Findings
     * without "component" (reports before 1.12.2) belong to the panel.
     *
     * @param  array<string, mixed>  $d  /api/updates
     * @return list<array{name: string, go: string, modules: array, vulns: array, error: string, checked_at: int}>
     */
    public static function components(array $d): array
    {
        $report = is_array($d['vulns'] ?? null) ? $d['vulns'] : [];
        $vulns = collect($report['vulns'] ?? [])->filter(fn ($v) => is_array($v));
        $isCaddy = fn (array $v) => ($v['component'] ?? '') === 'caddy';
        $checkedAt = (int) ($report['checked_at'] ?? 0);

        $out = [[
            'name' => 'PK95 Proxy',
            'go' => (string) ($d['go_version'] ?? ''),
            'modules' => (array) ($d['modules'] ?? []),
            'vulns' => $vulns->reject($isCaddy)->values()->all(),
            'error' => (string) ($report['error'] ?? ''),
            'checked_at' => $checkedAt,
        ]];
        if (! empty($d['caddy_go_version']) || ! empty($report['caddy_checked']) || ! empty($report['caddy_error'])) {
            $out[] = [
                'name' => 'Caddy',
                'go' => (string) ($d['caddy_go_version'] ?? ''),
                'modules' => (array) ($d['caddy_modules'] ?? []),
                'vulns' => $vulns->filter($isCaddy)->values()->all(),
                'error' => (string) ($report['caddy_error'] ?? $report['error'] ?? ''),
                'checked_at' => empty($report['caddy_checked']) ? 0 : $checkedAt,
            ];
        }

        return $out;
    }
}
