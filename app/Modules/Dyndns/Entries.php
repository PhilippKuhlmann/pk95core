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
 * the provider's entry options (entry_fields of GET /api/providers). „Jetzt aktualisieren“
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
        $first = $accounts[0] ?? null;
        $this->form = self::blank();
        if ($first !== null) {
            $this->form['account_id'] = (string) $first['id'];
            $this->form['provider'] = (string) ($first['provider'] ?? '');
            $this->form['options'] = $this->optionsFor($this->form['provider'], []);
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
        $this->form = [
            'hostname' => (string) ($entry['hostname'] ?? ''),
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

    /** another account may mean another provider: other options and families */
    public function updatedFormAccountId(): void
    {
        $account = collect($this->accounts())->firstWhere('id', (int) ($this->form['account_id'] ?? 0));
        $provider = (string) ($account['provider'] ?? '');
        if ($provider !== ($this->form['provider'] ?? '')) {
            $this->form['provider'] = $provider;
            $this->form['options'] = $this->optionsFor($provider, (array) ($this->form['options'] ?? []));
        }
        $families = $this->families($provider);
        if (! in_array($this->form['ip_version'], self::versionsFor($families), true)) {
            $this->form['ip_version'] = self::versionsFor($families)[0] ?? 'ipv4';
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
        $body = self::toApi($this->form, (array) ($providers[$this->form['provider'] ?? '']['entry_fields'] ?? []));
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
     * POST/PUT body: IPv6 mode only with IPv6, the interface ID only with prefix.
     *
     * @param  array<string, mixed>  $form
     * @param  list<array<string, mixed>>  $fields  entry_fields of the provider
     * @return array<string, mixed>
     */
    public static function toApi(array $form, array $fields): array
    {
        $version = (string) $form['ip_version'];
        $body = [
            'hostname' => mb_strtolower(trim((string) $form['hostname'])),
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
     * ip_version choices for a provider's families.
     *
     * @param  list<string>  $families
     * @return list<string>
     */
    public static function versionsFor(array $families): array
    {
        $out = array_values(array_intersect(['ipv4', 'ipv6'], $families));

        return count($out) === 2 ? ['ipv4', 'ipv6', 'both'] : ($out ?: ['ipv4']);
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

    /** @return list<string> */
    private function families(string $provider): array
    {
        [$providers] = $this->providers();

        return array_values(array_map('strval', (array) ($providers[$provider]['families'] ?? ['ipv4'])));
    }

    public function render()
    {
        $query = array_filter(['state' => $this->state, 'account_id' => $this->account], fn ($v) => $v !== '');
        [$list, $loadError] = $this->load('/api/entries', $query);
        [$providers, $providerError] = $this->providers();
        $accounts = $this->accounts();

        $preview = null;
        $provider = null;
        if ($this->editing !== null) {
            $provider = $providers[$this->form['provider'] ?? ''] ?? null;
            $iid = trim((string) ($this->form['ipv6_iid'] ?? ''));
            if (($this->form['ip_version'] ?? 'ipv4') !== 'ipv4' && ($this->form['ipv6_mode'] ?? '') === 'prefix' && $iid !== '') {
                [$interfaces] = $this->load('/api/interfaces', ['iid' => $iid]);
                $preview = is_array($interfaces) ? (string) ($interfaces['preview'] ?? '') : null;
            }
        }

        return view('modules.dyndns.entries', [
            'entries' => is_array($list) ? array_values(array_filter($list, 'is_array')) : [],
            'loadError' => $loadError ?? $providerError,
            'providers' => $providers,
            'accounts' => $accounts,
            'accountNames' => collect($accounts)->mapWithKeys(fn ($a) => [(int) $a['id'] => (string) ($a['name'] ?? '')])->all(),
            'provider' => $provider,
            'versions' => self::versionsFor(array_values(array_map('strval', (array) ($provider['families'] ?? ['ipv4'])))),
            'preview' => $preview,
        ]);
    }
}
