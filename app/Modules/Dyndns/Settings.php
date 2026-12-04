<?php

namespace App\Modules\Dyndns;

use App\Modules\Concerns\LoadsLazily;
use App\Modules\Dyndns\Concerns\DyndnsPage;
use Livewire\Attributes\Locked;
use Livewire\Component;

/**
 * PK95 DynDNS → Einstellungen in sections, each PUTs only its own keys (the app takes a partial
 * object): the check (interval, forced refresh, daily limit, DNS cross-check, history), the IPv4
 * and IPv6 sources (ordered: the first that answers wins) with their web services, the IPv6
 * interface (GET /api/interfaces) and the FRITZ!Box (UPnP or TR-064 with a write-only password,
 * „Verbindung testen“ against the saved settings).
 */
class Settings extends Component
{
    use DyndnsPage;
    use LoadsLazily;

    public const PLACEHOLDER = [['header', 'Einstellungen'], ['panels', 4, 'h-64', 'xl:grid-cols-2']];

    /** @var array<string, mixed> form values; services as text (one per line), sources as ordered lists */
    public array $s = [];

    /** True once the settings were read; before that nothing may be saved. */
    #[Locked]
    public bool $loaded = false;

    public ?string $loadError = null;

    /** the FRITZ!Box password: input open to replace a stored one, or clear it on save */
    public bool $passwordOpen = false;

    public bool $passwordClear = false;

    /** @var array{ok: bool, ipv4: string, ipv6_prefix: string, message: string}|null */
    public ?array $fritzResult = null;

    public const SECTIONS = [
        'check' => ['check_interval_minutes', 'force_update_days', 'max_updates_per_day', 'dns_verify', 'history_days'],
        'ipv4' => ['ipv4_sources', 'ipv4_services'],
        'ipv6' => ['ipv6_sources', 'ipv6_services', 'ipv6_interface'],
        'fritzbox' => ['fritzbox'],
    ];

    public const NOTICES = [
        'check' => 'Prüfung gespeichert.', 'ipv4' => 'IPv4-Quellen gespeichert.', 'ipv6' => 'IPv6-Einstellungen gespeichert.', 'fritzbox' => 'FRITZ!Box gespeichert.',
    ];

    public const INTS = ['check_interval_minutes', 'force_update_days', 'max_updates_per_day', 'history_days'];

    /** source id → label, per family (the order of the list is the order they are asked in) */
    public const SOURCES = [
        'ipv4' => ['http' => 'Webdienste', 'fritzbox' => 'FRITZ!Box'],
        'ipv6' => ['interface' => 'Netzwerkschnittstelle des LXC', 'http' => 'Webdienste', 'fritzbox' => 'FRITZ!Box (nur Präfix)'],
    ];

    public const FRITZ_MODES = ['igd' => 'UPnP (ohne Anmeldung)', 'tr064' => 'TR-064 (mit Anmeldung)'];

    public function mount(): void
    {
        $this->retry();
    }

    /** Reads the settings again after a failed first load („Erneut versuchen“). */
    public function retry(): void
    {
        if ($this->loaded) {
            return;
        }
        [$v, $this->loadError] = $this->load('/api/settings');
        if (is_array($v)) {
            $this->s = self::toForm($v);
            $this->loaded = true;
        }
    }

    /**
     * @param  array<mixed>  $secrets  the typed FRITZ!Box password {password: …} (section fritzbox only, never kept)
     */
    public function save(string $section, array $secrets = []): void
    {
        if (! $this->loaded || ! isset(self::SECTIONS[$section])) {
            return;
        }
        $keys = self::SECTIONS[$section];
        $this->forgetErrors($keys);
        $body = array_intersect_key(self::toApi($this->s), array_flip($keys));
        if ($section === 'fritzbox') {
            if ($this->passwordClear) {
                $body['fritzbox']['password'] = null;
            } elseif (is_string($secrets['password'] ?? null) && $secrets['password'] !== '') {
                $body['fritzbox']['password'] = $secrets['password'];
            }
        }
        $response = $this->appRequest(fn ($api) => $api->put('/api/settings', $body));
        if ($this->succeeded($response, 's.')) {
            // only this section: unsaved input elsewhere stays
            $this->s = array_merge($this->s, array_intersect_key(self::toForm((array) $response->json()), array_flip($keys)));
            if ($section === 'fritzbox') {
                $this->passwordOpen = false;
                $this->passwordClear = false;
            }
            $this->done(self::NOTICES[$section]);
        }
    }

    // --- sources -------------------------------------------------------------------------

    public function toggleSource(string $family, string $id): void
    {
        if (! isset(self::SOURCES[$family][$id])) {
            return;
        }
        $key = $family.'_sources';
        $list = (array) ($this->s[$key] ?? []);
        $this->s[$key] = in_array($id, $list, true) ? array_values(array_diff($list, [$id])) : [...$list, $id];
    }

    public function moveSource(string $family, string $id, int $step): void
    {
        $key = $family.'_sources';
        $list = array_values((array) ($this->s[$key] ?? []));
        $at = array_search($id, $list, true);
        $to = $at === false ? false : $at + ($step < 0 ? -1 : 1);
        if ($at === false || $to < 0 || $to >= count($list)) {
            return;
        }
        [$list[$at], $list[$to]] = [$list[$to], $list[$at]];
        $this->s[$key] = $list;
    }

    // --- FRITZ!Box -----------------------------------------------------------------------

    public function changePassword(): void
    {
        $this->passwordOpen = true;
        $this->passwordClear = false;
    }

    public function clearPassword(): void
    {
        $this->passwordClear = true;
        $this->passwordOpen = false;
    }

    public function keepPassword(): void
    {
        $this->passwordOpen = false;
        $this->passwordClear = false;
        $this->resetErrorBag('s.fritzbox.password');
    }

    /** POST /api/settings/fritzbox/test: the saved settings */
    public function testFritzbox(): void
    {
        $this->fritzResult = null;
        $response = $this->appRequest(fn ($api) => $api->post('/api/settings/fritzbox/test'));
        if ($this->succeeded($response, '')) {
            $this->fritzResult = [
                'ok' => (bool) $response->json('ok'),
                'ipv4' => (string) ($response->json('ipv4') ?? ''),
                'ipv6_prefix' => (string) ($response->json('ipv6_prefix') ?? ''),
                'message' => (string) ($response->json('message') ?? ''),
            ];
        }
    }

    // --- conversion ----------------------------------------------------------------------

    /**
     * @param  array<string, mixed>  $v
     * @return array<string, mixed>
     */
    public static function toForm(array $v): array
    {
        $form = [];
        foreach (self::INTS as $key) {
            if (array_key_exists($key, $v)) {
                $form[$key] = (string) $v[$key];
            }
        }
        if (array_key_exists('dns_verify', $v)) {
            $form['dns_verify'] = (bool) $v['dns_verify'];
        }
        foreach (['ipv4', 'ipv6'] as $family) {
            if (array_key_exists($family.'_sources', $v)) {
                $form[$family.'_sources'] = array_values(array_map('strval', (array) $v[$family.'_sources']));
            }
            if (array_key_exists($family.'_services', $v)) {
                $form[$family.'_services'] = implode("\n", array_map('strval', (array) $v[$family.'_services']));
            }
        }
        if (array_key_exists('ipv6_interface', $v)) {
            $form['ipv6_interface'] = (string) $v['ipv6_interface'];
        }
        if (is_array($v['fritzbox'] ?? null)) {
            $f = $v['fritzbox'];
            $form['fritzbox'] = [
                'url' => (string) ($f['url'] ?? ''),
                'mode' => (string) ($f['mode'] ?? 'igd'),
                'username' => (string) ($f['username'] ?? ''),
                // write-only: only whether one is stored
                'password_set' => (bool) (is_array($f['password'] ?? null) ? ($f['password']['set'] ?? false) : false),
            ];
        }

        return $form;
    }

    /**
     * All keys of the form for PUT /api/settings (the caller picks a section); the FRITZ!Box
     * password is added by save() only when it is typed or cleared.
     *
     * @param  array<string, mixed>  $s
     * @return array<string, mixed>
     */
    public static function toApi(array $s): array
    {
        $body = [];
        foreach (self::INTS as $key) {
            $value = trim((string) ($s[$key] ?? ''));
            $body[$key] = preg_match('/^-?\d+$/', $value) ? (int) $value : $value;
        }
        $body['dns_verify'] = (bool) ($s['dns_verify'] ?? false);
        foreach (['ipv4', 'ipv6'] as $family) {
            $body[$family.'_sources'] = array_values((array) ($s[$family.'_sources'] ?? []));
            $body[$family.'_services'] = array_values(array_filter(array_map('trim', preg_split('/[\r\n]+/', (string) ($s[$family.'_services'] ?? '')) ?: []), fn ($l) => $l !== ''));
        }
        $body['ipv6_interface'] = (string) ($s['ipv6_interface'] ?? '');
        $f = (array) ($s['fritzbox'] ?? []);
        $body['fritzbox'] = ['url' => trim((string) ($f['url'] ?? '')), 'mode' => (string) ($f['mode'] ?? 'igd'), 'username' => trim((string) ($f['username'] ?? ''))];

        return $body;
    }

    /** "ipv4_services.2" → the textarea, "ipv6_sources.1" → the source list */
    protected function mapField(string $field): string
    {
        return preg_match('/^(ipv[46]_(?:services|sources))\.\d+$/', $field, $m) ? $m[1] : $field;
    }

    /**
     * Removes the field errors of these keys ("s.<key>" and "s.<key>.…").
     *
     * @param  list<string>  $keys
     */
    private function forgetErrors(array $keys): void
    {
        $bag = $this->getErrorBag();
        foreach (array_keys($bag->messages()) as $field) {
            if (in_array(explode('.', $field)[1] ?? '', $keys, true)) {
                $bag->forget($field);
            }
        }
    }

    public function render()
    {
        $interfaces = null;
        if ($this->loaded) {
            [$interfaces] = $this->load('/api/interfaces');
        }

        return view('modules.dyndns.settings', ['interfaces' => is_array($interfaces) ? $interfaces : null]);
    }
}
