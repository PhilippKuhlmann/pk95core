<?php

namespace App\Modules\Dyndns;

use App\Modules\Concerns\LoadsLazily;
use App\Modules\Dyndns\Concerns\DyndnsPage;
use Livewire\Attributes\Url;
use Livewire\Component;

/**
 * PK95 DynDNS → Einträge: the DNS names kept up to date, each with an account (and so a
 * provider), IPv4/IPv6/both, IPv6 as the LXC's own address or prefix + interface ID (a host
 * behind the router, with a preview of the resulting address from GET /api/interfaces?iid=) and
 * the provider's entry options (entry_fields of GET /api/providers). The provider also sets the
 * allowed IP versions (ip_versions), a fixed hostname ending (hostname_suffix, e.g. DuckDNS:
 * the form holds only the part before it) and the entries per account (max_entries, IONOS: 1).
 * „Jetzt aktualisieren“
 * (202, 409 while blocked or within 60 s), „Sperre zurücksetzen“ for a blocked entry, delete
 * (the record at the provider stays).
 */
class Entries extends Component
{
    use DyndnsPage;
    use LoadsLazily;

    public const PLACEHOLDER = [['header', 'Einträge', 1, 'sub' => 1], ['filters', 2], ['table', 5, 5, 2]];

    #[Url]
    public string $state = '';

    #[Url(as: 'konto')]
    public string $account = '';

    /** null closed, 'new' or the id of the entry being edited */
    public ?string $editing = null;

    /** @var array<string, mixed> */
    public array $form = [];

    public const FILTERS = ['' => 'Alle', 'ok' => 'Aktuell', 'pending' => 'Ausstehend', 'retrying' => 'Neuer Versuch', 'blocked' => 'Angehalten', 'disabled' => 'Ausgeschaltet'];

    public const IPV6_MODES = [
        'host' => 'Adresse dieses Containers (LXC)',
        'prefix' => 'Präfix + Interface-ID (Gerät hinter dem Router)',
    ];

    public function mount(): void
    {
        if (! isset(self::FILTERS[$this->state])) {
            $this->state = '';
        }
    }

    // --- dialog --------------------------------------------------------------------------

    public function create(): void
    {
        $this->resetErrorBag();
        $accounts = $this->accounts();
        [$providers] = $this->providers();
        // the first account that can take another entry
        $first = collect($accounts)->first(fn ($a) => ! self::accountFull($a, $providers)) ?? ($accounts[0] ?? null);
        $this->form = self::blank();
        if ($first !== null) {
            $this->form['account_id'] = (string) $first['id'];
            $this->form['provider'] = (string) ($first['provider'] ?? '');
            $this->form['options'] = $this->optionsFor($this->form['provider'], []);
            $this->form['ip_version'] = self::versionsOf($providers[$this->form['provider']] ?? null)[0];
        }
        $this->editing = 'new';
    }

    public function edit(int $id): void
    {
        $this->resetErrorBag();
        $response = $this->appRequest(fn ($api) => $api->get('/api/entries/'.$id));
        if (! $this->succeeded($response, '')) {
            return;
        }
        $entry = (array) $response->json();
        $provider = (string) ($entry['provider'] ?? '');
        [$providers] = $this->providers();
        $this->form = [
            'hostname' => self::withoutSuffix((string) ($entry['hostname'] ?? ''), self::suffixOf($providers[$provider] ?? null)),
            'account_id' => (string) ($entry['account_id'] ?? ''),
            'provider' => $provider,
            'ip_version' => (string) ($entry['ip_version'] ?? 'ipv4'),
            'ipv6_mode' => (string) (($entry['ipv6_mode'] ?? '') ?: 'host'),
            'ipv6_iid' => (string) ($entry['ipv6_iid'] ?? ''),
            'options' => $this->optionsFor($provider, (array) ($entry['options'] ?? [])),
            'enabled' => (bool) ($entry['enabled'] ?? true),
        ];
        $this->editing = (string) $id;
    }

    /** another account may mean another provider: other options, IP versions and hostname ending */
    public function updatedFormAccountId(): void
    {
        [$providers] = $this->providers();
        $account = collect($this->accounts())->firstWhere('id', (int) ($this->form['account_id'] ?? 0));
        $provider = (string) ($account['provider'] ?? '');
        $old = (string) ($this->form['provider'] ?? '');
        if ($provider !== $old) {
            $full = self::withSuffix((string) $this->form['hostname'], self::suffixOf($providers[$old] ?? null));
            $this->form['hostname'] = self::withoutSuffix($full, self::suffixOf($providers[$provider] ?? null));
            $this->form['provider'] = $provider;
            $this->form['options'] = $this->optionsFor($provider, (array) ($this->form['options'] ?? []));
        }
        $versions = self::versionsOf($providers[$provider] ?? null);
        if (! in_array($this->form['ip_version'], $versions, true)) {
            $this->form['ip_version'] = $versions[0];
        }
    }

    public function cancel(): void
    {
        $this->editing = null;
        $this->resetErrorBag();
    }

    public function save(): void
    {
        if ($this->editing === null) {
            return;
        }
        $this->resetErrorBag();
        [$providers] = $this->providers();
        $provider = $providers[$this->form['provider'] ?? ''] ?? null;
        $body = self::toApi($this->form, (array) ($provider['entry_fields'] ?? []), self::suffixOf($provider));
        $host = $body['hostname'];
        if ($this->editing === 'new') {
            $response = $this->appRequest(fn ($api) => $api->post('/api/entries', $body));
            $text = 'Eintrag '.$host.' angelegt. Er wird in Kürze aktualisiert.';
        } else {
            $response = $this->appRequest(fn ($api) => $api->put('/api/entries/'.(int) $this->editing, $body));
            $text = 'Eintrag '.$host.' gespeichert.';
        }
        if (! $this->succeeded($response)) {
            return;
        }
        $this->done($text);
        $this->editing = null;
    }

    // --- list actions --------------------------------------------------------------------

    public function updateNow(int $id, string $hostname): void
    {
        $response = $this->appRequest(fn ($api) => $api->post('/api/entries/'.$id.'/update'));
        if ($this->succeeded($response, '')) {
            $this->done($hostname.' wird jetzt aktualisiert.');
        }
    }

    public function unblock(int $id, string $hostname): void
    {
        $response = $this->appRequest(fn ($api) => $api->post('/api/entries/'.$id.'/reset'));
        if ($this->succeeded($response, '')) {
            $this->done('Sperre von '.$hostname.' zurückgesetzt. Der Eintrag wird jetzt aktualisiert.');
        }
    }

    public function deleteEntry(int $id, string $hostname): void
    {
        $response = $this->appRequest(fn ($api) => $api->delete('/api/entries/'.$id));
        if ($this->succeeded($response, '')) {
            $this->done('Eintrag '.$hostname.' gelöscht.');
        }
    }

    // --- conversion ----------------------------------------------------------------------

    /** @return array<string, mixed> */
    public static function blank(): array
    {
        return ['hostname' => '', 'account_id' => '', 'provider' => '', 'ip_version' => 'ipv4', 'ipv6_mode' => 'host', 'ipv6_iid' => '', 'options' => [], 'enabled' => true];
    }

    /**
     * POST/PUT body: IPv6 mode only with IPv6, the interface ID only with prefix, the hostname
     * with the provider's fixed ending.
     *
     * @param  array<string, mixed>  $form
     * @param  list<array<string, mixed>>  $fields  entry_fields of the provider
     * @return array<string, mixed>
     */
    public static function toApi(array $form, array $fields, string $suffix = ''): array
    {
        $version = (string) $form['ip_version'];
        $body = [
            'hostname' => self::withSuffix((string) $form['hostname'], $suffix),
            'account_id' => (int) $form['account_id'],
            'ip_version' => $version,
        ];
        if ($version !== 'ipv4') {
            $body['ipv6_mode'] = (string) $form['ipv6_mode'];
            if ($body['ipv6_mode'] === 'prefix') {
                $body['ipv6_iid'] = trim((string) $form['ipv6_iid']);
            }
        }

        return $body + ['options' => (object) self::fieldsToApi($fields, (array) ($form['options'] ?? [])), 'enabled' => (bool) $form['enabled']];
    }

    /**
     * ip_version choices of a provider: its ip_versions (DuckDNS: ipv4, both), in the order
     * ipv4, ipv6, both; never empty.
     *
     * @param  array<string, mixed>|null  $provider
     * @return list<string>
     */
    public static function versionsOf(?array $provider): array
    {
        $out = array_values(array_intersect(['ipv4', 'ipv6', 'both'], array_map('strval', (array) ($provider['ip_versions'] ?? ['ipv4']))));

        return $out ?: ['ipv4'];
    }

    /** the provider's fixed hostname ending (".duckdns.org"), "" = any */
    public static function suffixOf(?array $provider): string
    {
        return mb_strtolower((string) ($provider['hostname_suffix'] ?? ''));
    }

    /** "home" + ".duckdns.org" → "home.duckdns.org"; a name that already ends with it stays */
    public static function withSuffix(string $name, string $suffix): string
    {
        $name = rtrim(mb_strtolower(trim($name)), '.');
        if ($suffix === '' || $name === '' || str_ends_with($name, $suffix)) {
            return $name;
        }

        return $name.$suffix;
    }

    /** "home.duckdns.org" − ".duckdns.org" → "home" (the part typed in front of the fixed ending) */
    public static function withoutSuffix(string $hostname, string $suffix): string
    {
        return $suffix !== '' && str_ends_with($hostname, $suffix) ? substr($hostname, 0, -strlen($suffix)) : $hostname;
    }

    /**
     * Whether an account has reached its provider's max_entries (0 = unlimited).
     *
     * @param  array<string, mixed>  $account  from GET /api/accounts (with "entries")
     * @param  array<string, array<string, mixed>>  $providers
     */
    public static function accountFull(array $account, array $providers): bool
    {
        $max = (int) ($providers[(string) ($account['provider'] ?? '')]['max_entries'] ?? 0);

        return $max > 0 && (int) ($account['entries'] ?? 0) >= $max;
    }

    // --- loading -------------------------------------------------------------------------

    /** @return list<array<string, mixed>> */
    private function accounts(): array
    {
        [$list] = $this->load('/api/accounts');

        return is_array($list) ? array_values(array_filter($list, 'is_array')) : [];
    }

    /** @return array<string, mixed> */
    private function optionsFor(string $provider, array $values): array
    {
        [$providers] = $this->providers();

        return self::fieldsToForm((array) ($providers[$provider]['entry_fields'] ?? []), $values);
    }

    public function render()
    {
        $query = array_filter(['state' => $this->state, 'account_id' => $this->account], fn ($v) => $v !== '');
        [$list, $loadError] = $this->load('/api/entries', $query);
        [$providers, $providerError] = $this->providers();
        $accounts = $this->accounts();

        // null: nothing to show; "": no valid interface ID yet or no prefix known (the app answers 422 for a bad one)
        $preview = null;
        $provider = null;
        if ($this->editing !== null) {
            $provider = $providers[$this->form['provider'] ?? ''] ?? null;
            $iid = trim((string) ($this->form['ipv6_iid'] ?? ''));
            if (($this->form['ip_version'] ?? 'ipv4') !== 'ipv4' && ($this->form['ipv6_mode'] ?? '') === 'prefix' && $iid !== '') {
                [$interfaces] = $this->load('/api/interfaces', ['iid' => $iid]);
                $preview = is_array($interfaces) ? (string) ($interfaces['preview'] ?? '') : '';
            }
        }
        // accounts that cannot take another entry (max_entries); the edited entry's own account stays selectable
        $ownAccount = $this->editing !== null && $this->editing !== 'new' ? (string) ($this->form['account_id'] ?? '') : null;
        $fullAccounts = collect($accounts)
            ->filter(fn ($a) => self::accountFull($a, $providers) && (string) $a['id'] !== $ownAccount)
            ->map(fn ($a) => (string) $a['id'])->values()->all();

        return view('modules.dyndns.entries', [
            'entries' => is_array($list) ? array_values(array_filter($list, 'is_array')) : [],
            'loadError' => $loadError ?? $providerError,
            'providers' => $providers,
            'accounts' => $accounts,
            'accountNames' => collect($accounts)->mapWithKeys(fn ($a) => [(int) $a['id'] => (string) ($a['name'] ?? '')])->all(),
            'provider' => $provider,
            'versions' => self::versionsOf($provider),
            'suffix' => self::suffixOf($provider),
            'fullAccounts' => $fullAccounts,
            'preview' => $preview,
        ]);
    }
}
