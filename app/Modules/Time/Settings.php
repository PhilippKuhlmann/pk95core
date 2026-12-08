<?php

namespace App\Modules\Time;

use App\Models\InstalledApp;
use App\Modules\Concerns\LoadsLazily;
use App\Modules\Time\Concerns\NetworkWizard;
use App\Modules\Time\Concerns\TimePage;
use Livewire\Attributes\Locked;
use Livewire\Component;

/**
 * PK95 Time → Einstellungen in sections, each PUTs only its own keys (both APIs take partial
 * objects): the NTP server (GET/PUT /api/server: on/off and the allowed and denied networks, the
 * rate limit, the local fallback; "nts.enabled" is reserved and not offered), the own address
 * (GET /api/network, „Adresse ändern“ through the wizard, „Adresse entfernen“ = DELETE
 * /api/network, the DNS name alone) and the app settings (GET/PUT /api/settings).
 */
class Settings extends Component
{
    use LoadsLazily;
    use NetworkWizard;
    use TimePage;

    public const PLACEHOLDER = [['header', 'Einstellungen'], ['panels', 4, 'h-64', 'xl:grid-cols-2']];

    /** @var array<string, mixed> the server form (allow/deny as text, one network per line) */
    public array $server = [];

    /** @var array<string, mixed> the app settings form */
    public array $s = [];

    /** the DNS name form (PUT /api/network with the other values unchanged) */
    public string $dnsName = '';

    /** True once server and settings were read; before that nothing may be saved. */
    #[Locked]
    public bool $loaded = false;

    public ?string $loadError = null;

    /** the address wizard is open */
    public bool $wizardOpen = false;

    public const SERVER_SECTIONS = [
        'access' => ['enabled', 'allow', 'deny'],
        'ratelimit' => ['ratelimit'],
        'local' => ['local'],
    ];

    public const SERVER_NOTICES = ['access' => 'Zugriff gespeichert.', 'ratelimit' => 'Ratenlimit gespeichert.', 'local' => 'Rückfallebene gespeichert.'];

    /** app settings: key → label, help, min, max */
    public const SETTINGS = [
        'min_sources' => ['Mindestens erreichbare Quellen', 'chrony stellt erst, wenn so viele Quellen übereinstimmen (minsources), 1 bis 5.', 1, 5],
        'offset_warn_ms' => ['Warnung ab Abweichung', 'Millisekunden, 1 bis 60000. Gilt für die Uhr des Proxmox-Hosts.', 1, 60000],
        'unsync_grace_minutes' => ['„Nicht synchron“ melden nach', 'Minuten ohne Zeitquelle, 1 bis 1440', 1, 1440],
        'source_unreachable_minutes' => ['„Quelle nicht erreichbar“ melden nach', 'Minuten ohne Antwort, 5 bis 1440', 5, 1440],
        'stats_days' => ['Statistik aufbewahren', 'Tage, 7 bis 365', 7, 365],
    ];

    public function mount(): void
    {
        $this->retry();
    }

    /** Reads server and settings again after a failed first load („Erneut versuchen“). */
    public function retry(): void
    {
        if ($this->loaded) {
            return;
        }
        [$server, $error] = $this->load('/api/server');
        [$settings, $settingsError] = $this->load('/api/settings');
        [$network] = $this->load('/api/network');
        $this->loadError = $error ?? $settingsError;
        if (is_array($server) && is_array($settings)) {
            $this->server = self::serverToForm($server);
            $this->s = self::settingsToForm($settings);
            $this->dnsName = is_array($network) ? (string) ($network['dns_name'] ?? '') : '';
            $this->loaded = true;
        }
    }

    // --- server --------------------------------------------------------------------------

    public function saveServer(string $section): void
    {
        if (! $this->loaded || ! isset(self::SERVER_SECTIONS[$section])) {
            return;
        }
        $keys = self::SERVER_SECTIONS[$section];
        $this->forgetErrors('server', $keys);
        $body = array_intersect_key(self::serverToApi($this->server), array_flip($keys));
        $response = $this->appRequest(fn ($api) => $api->put('/api/server', $body));
        if ($this->succeeded($response, 'server.')) {
            $answer = (array) $response->json();
            $this->server = array_merge($this->server, array_intersect_key(self::serverToForm($answer), array_flip($keys)));
            $this->done(self::SERVER_NOTICES[$section].(($answer['restarted'] ?? false) ? ' chronyd wurde neu gestartet.' : ''));
        }
    }

    // --- network -------------------------------------------------------------------------

    public function openWizard(): void
    {
        $this->resetErrorBag();
        if ($this->loadNetwork() === null) {
            $this->wizardOpen = true;
        }
    }

    public function closeWizard(): void
    {
        $this->wizardOpen = false;
        $this->ipChecks = [];
        $this->resetErrorBag();
    }

    public function saveAddress(): void
    {
        if ($this->saveNetwork()) {
            $this->wizardOpen = false;
            $this->dnsName = $this->net['dns_name'];
        }
    }

    /** DELETE /api/network: back to unconfigured (client only) */
    public function removeNetwork(): void
    {
        $response = $this->appRequest(fn ($api) => $api->delete('/api/network'));
        if ($this->succeeded($response, '')) {
            $this->wizardOpen = false;
            $this->done('Adresse entfernt. PK95 Time gleicht nur noch die Uhr ab und beantwortet keine Anfragen.'.self::dnsNote(TimeDns::syncAndRecord()));
        }
    }

    /** only the DNS name: the other values go along unchanged (the app restarts nothing then) */
    public function saveDnsName(): void
    {
        $this->resetErrorBag('dns_name');
        [$network, $error] = $this->load('/api/network');
        if (! is_array($network)) {
            $this->dispatch('notice', kind: 'error', text: $error ?? 'PK95 Time antwortet nicht.');

            return;
        }
        $name = rtrim(strtolower(trim($this->dnsName)), '.');
        $body = ['ip_mode' => (string) ($network['ip_mode'] ?? 'managed'), 'ipv4' => (string) ($network['ipv4'] ?? ''),
            'ipv6' => (string) ($network['ipv6'] ?? ''), 'dns_name' => $name];
        $response = $this->appRequest(fn ($api) => $api->put('/api/network', $body));
        if ($this->succeeded($response, '')) {
            $this->dnsName = (string) ($response->json('dns_name') ?? $name);
            $this->done(($name === '' ? 'DNS-Name entfernt.' : 'DNS-Name gespeichert.').self::dnsNote(TimeDns::syncAndRecord()));
        }
    }

    // --- app settings --------------------------------------------------------------------

    public function saveSettings(): void
    {
        if (! $this->loaded) {
            return;
        }
        $this->forgetErrors('s', array_keys(self::SETTINGS));
        $response = $this->appRequest(fn ($api) => $api->put('/api/settings', self::settingsToApi($this->s)));
        if ($this->succeeded($response, 's.')) {
            $this->s = self::settingsToForm((array) $response->json());
            $this->done('Einstellungen gespeichert.');
        }
    }

    // --- conversion ----------------------------------------------------------------------

    /**
     * @param  array<string, mixed>  $v  GET /api/server
     * @return array<string, mixed>
     */
    public static function serverToForm(array $v): array
    {
        $form = [];
        if (array_key_exists('enabled', $v)) {
            $form['enabled'] = (bool) $v['enabled'];
        }
        foreach (['allow', 'deny'] as $key) {
            if (array_key_exists($key, $v)) {
                $form[$key] = implode("\n", array_map('strval', (array) $v[$key]));
            }
        }
        if (is_array($v['ratelimit'] ?? null)) {
            $r = $v['ratelimit'];
            $form['ratelimit'] = ['enabled' => (bool) ($r['enabled'] ?? false), 'interval' => (string) ($r['interval'] ?? 3),
                'burst' => (string) ($r['burst'] ?? 8), 'leak' => (string) ($r['leak'] ?? 2)];
        }
        if (is_array($v['local'] ?? null)) {
            $l = $v['local'];
            $form['local'] = ['enabled' => (bool) ($l['enabled'] ?? false), 'stratum' => (string) ($l['stratum'] ?? 10), 'orphan' => (bool) ($l['orphan'] ?? false)];
        }

        return $form;
    }

    /**
     * All keys of the server form for PUT /api/server (the caller picks a section). Never
     * "nts": reserved, the app answers 422 for true.
     *
     * @param  array<string, mixed>  $f
     * @return array<string, mixed>
     */
    public static function serverToApi(array $f): array
    {
        $lines = fn ($text) => array_values(array_filter(array_map('trim', preg_split('/[\s,]+/', (string) $text) ?: []), fn ($l) => $l !== ''));
        $int = fn ($v) => preg_match('/^-?\d+$/', trim((string) $v)) ? (int) trim((string) $v) : trim((string) $v);
        $r = (array) ($f['ratelimit'] ?? []);
        $l = (array) ($f['local'] ?? []);

        return [
            'enabled' => (bool) ($f['enabled'] ?? true),
            'allow' => $lines($f['allow'] ?? ''),
            'deny' => $lines($f['deny'] ?? ''),
            'ratelimit' => ['enabled' => (bool) ($r['enabled'] ?? false), 'interval' => $int($r['interval'] ?? 3), 'burst' => $int($r['burst'] ?? 8), 'leak' => $int($r['leak'] ?? 2)],
            'local' => ['enabled' => (bool) ($l['enabled'] ?? false), 'stratum' => $int($l['stratum'] ?? 10), 'orphan' => (bool) ($l['orphan'] ?? false)],
        ];
    }

    /**
     * @param  array<string, mixed>  $v
     * @return array<string, mixed>
     */
    public static function settingsToForm(array $v): array
    {
        $form = [];
        foreach (array_keys(self::SETTINGS) as $key) {
            $form[$key] = (string) ($v[$key] ?? '');
        }
        $form['resolve_client_names'] = (bool) ($v['resolve_client_names'] ?? false);

        return $form;
    }

    /**
     * @param  array<string, mixed>  $s
     * @return array<string, mixed>
     */
    public static function settingsToApi(array $s): array
    {
        $body = [];
        foreach (array_keys(self::SETTINGS) as $key) {
            $value = trim((string) ($s[$key] ?? ''));
            $body[$key] = preg_match('/^-?\d+$/', $value) ? (int) $value : $value;
        }

        return $body + ['resolve_client_names' => (bool) ($s['resolve_client_names'] ?? false)];
    }

    /** "allow.2" → the textarea */
    protected function mapField(string $field): string
    {
        return preg_match('/^(allow|deny)\.\d+$/', $field, $m) ? $m[1] : $field;
    }

    /**
     * Removes the field errors of these keys ("<form>.<key>" and "<form>.<key>.…").
     *
     * @param  list<string>  $keys
     */
    private function forgetErrors(string $form, array $keys): void
    {
        $bag = $this->getErrorBag();
        foreach (array_keys($bag->messages()) as $field) {
            $parts = explode('.', $field);
            if ($parts[0] === $form && in_array($parts[1] ?? '', $keys, true)) {
                $bag->forget($field);
            }
        }
    }

    public function render()
    {
        [$network] = $this->loaded ? $this->load('/api/network') : [null];
        [$status] = $this->loaded ? $this->load('/api/status') : [null];

        $dnsSync = is_array($network) && trim((string) ($network['dns_name'] ?? '')) !== '' && InstalledApp::query()->where('app_id', 'dns')->exists()
            ? TimeDns::sync(false) : null;

        return view('modules.time.settings', [
            'network' => is_array($network) ? $network : null,
            'dnsSync' => $dnsSync,
            'serverState' => is_array($status) ? (string) ($status['server']['state'] ?? '') : '',
        ]);
    }
}
