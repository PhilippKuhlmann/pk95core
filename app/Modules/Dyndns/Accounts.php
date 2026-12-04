<?php

namespace App\Modules\Dyndns;

use App\Modules\Concerns\LoadsLazily;
use App\Modules\Dyndns\Concerns\DyndnsPage;
use Livewire\Attributes\Locked;
use Livewire\Component;

/**
 * PK95 DynDNS → Konten: the credentials per provider. The form is built from GET /api/providers
 * (account_fields with type and secret flag). Secret fields are write-only: the app answers
 * {"set": true}, the page shows „gesetzt“ and „Ändern“, a typed value goes straight into the
 * save call and never into a property. „Verbindung testen“ checks the stored credentials without
 * changing a record. Deleting an account that entries use answers 409. A PUT carries "config"
 * only when it changed: the app treats any config (or secret) as new credentials, sets the
 * account back to „In Ordnung“ and lifts the entries' badauth block.
 */
class Accounts extends Component
{
    use DyndnsPage;
    use LoadsLazily;

    public const PLACEHOLDER = [['header', 'Konten', 1, 'sub' => 1], ['table', 4, 4]];

    /** null closed, 'new' or the id of the account being edited */
    public ?string $editing = null;

    /** @var array{name: string, provider: string, config: array<string, mixed>} */
    public array $form = ['name' => '', 'provider' => '', 'config' => []];

    /** @var array<string, bool> secret field → a value is stored (from the app's {"set": …}) */
    public array $secretSet = [];

    /** @var array<string, bool> secret field → the input to replace it is open */
    public array $secretOpen = [];

    /** @var array<string, bool> secret field → clear it on save (optional secrets only) */
    public array $secretClear = [];

    /** @var array<string, string> the stored config of the account being edited (non-secret) */
    #[Locked]
    public array $original = [];

    /** @var array{account: string, ok: ?bool, message: string}|null result of the last test */
    public ?array $tested = null;

    // --- dialog --------------------------------------------------------------------------

    public function create(): void
    {
        $this->resetErrorBag();
        [$providers] = $this->providers();
        $provider = (string) (array_key_first($providers) ?? '');
        $this->form = ['name' => '', 'provider' => $provider, 'config' => self::fieldsToForm((array) ($providers[$provider]['account_fields'] ?? []), [])];
        $this->original = [];
        $this->resetSecrets();
        $this->editing = 'new';
    }

    public function edit(int $id): void
    {
        $this->resetErrorBag();
        $response = $this->appRequest(fn ($api) => $api->get('/api/accounts/'.$id));
        if (! $this->succeeded($response, '')) {
            return;
        }
        $account = (array) $response->json();
        [$providers] = $this->providers();
        $fields = (array) ($providers[$account['provider'] ?? '']['account_fields'] ?? []);
        $this->form = [
            'name' => (string) ($account['name'] ?? ''),
            'provider' => (string) ($account['provider'] ?? ''),
            'config' => self::fieldsToForm($fields, (array) ($account['config'] ?? [])),
        ];
        $this->original = self::configToApi($fields, $this->form['config']);
        $this->resetSecrets();
        foreach ((array) ($account['secrets'] ?? []) as $key => $state) {
            $this->secretSet[(string) $key] = (bool) (is_array($state) ? ($state['set'] ?? false) : false);
        }
        $this->editing = (string) $id;
    }

    /** a new account: another provider has other fields */
    public function updatedFormProvider(): void
    {
        if ($this->editing !== 'new') {
            return;
        }
        [$providers] = $this->providers();
        $this->form['config'] = self::fieldsToForm((array) ($providers[$this->form['provider']]['account_fields'] ?? []), []);
        $this->resetErrorBag();
    }

    public function changeSecret(string $key): void
    {
        $this->secretOpen[$key] = true;
        $this->secretClear[$key] = false;
    }

    public function clearSecret(string $key): void
    {
        $this->secretClear[$key] = true;
        $this->secretOpen[$key] = false;
    }

    public function keepSecret(string $key): void
    {
        $this->secretClear[$key] = false;
        $this->secretOpen[$key] = false;
        $this->resetErrorBag('form.secrets.'.$key);
    }

    public function cancel(): void
    {
        $this->editing = null;
        $this->resetSecrets();
        $this->resetErrorBag();
    }

    /**
     * @param  array<mixed>  $secrets  typed secret values {key: value}, from the form only (never kept)
     */
    public function save(array $secrets = []): void
    {
        if ($this->editing === null) {
            return;
        }
        $this->resetErrorBag();
        [$providers] = $this->providers();
        $fields = (array) ($providers[$this->form['provider']]['account_fields'] ?? []);
        $config = self::configToApi($fields, (array) $this->form['config']);
        $body = [
            'name' => trim((string) $this->form['name']),
            'config' => (object) $config,
            'secrets' => (object) self::secretsToApi($fields, $secrets, $this->editing === 'new' ? [] : $this->secretClear),
        ];
        if ($this->editing !== 'new' && $config === $this->original) {
            unset($body['config']);
        }
        $name = $body['name'];

        if ($this->editing === 'new') {
            $response = $this->appRequest(fn ($api) => $api->post('/api/accounts', ['name' => $name, 'provider' => $this->form['provider']] + $body));
            $text = 'Konto „'.$name.'“ angelegt.';
        } else {
            $response = $this->appRequest(fn ($api) => $api->put('/api/accounts/'.(int) $this->editing, $body));
            $text = 'Konto „'.$name.'“ gespeichert.';
        }
        if (! $this->succeeded($response)) {
            return;
        }
        $this->done($text);
        $this->cancel();
    }

    /**
     * Account config for the API: the app takes text only ("config.x": "Text erwartet."), so
     * every plain field goes as a string.
     *
     * @param  list<array<string, mixed>>  $fields
     * @param  array<string, mixed>  $form
     * @return array<string, string>
     */
    public static function configToApi(array $fields, array $form): array
    {
        return array_map(fn ($v) => is_bool($v) ? ($v ? 'true' : 'false') : (string) $v, self::fieldsToApi($fields, $form));
    }

    // --- list actions --------------------------------------------------------------------

    public function test(int $id, string $name): void
    {
        $response = $this->appRequest(fn ($api) => $api->post('/api/accounts/'.$id.'/test'));
        if (! $this->succeeded($response, '')) {
            return;
        }
        $ok = $response->json('ok');
        $this->tested = ['account' => $name, 'ok' => is_bool($ok) ? $ok : null, 'message' => (string) ($response->json('message') ?? '')];
    }

    public function closeTest(): void
    {
        $this->tested = null;
    }

    public function deleteAccount(int $id, string $name): void
    {
        $response = $this->appRequest(fn ($api) => $api->delete('/api/accounts/'.$id));
        if ($this->succeeded($response, '')) {
            $this->done('Konto „'.$name.'“ gelöscht.');
        }
    }

    private function resetSecrets(): void
    {
        $this->secretSet = [];
        $this->secretOpen = [];
        $this->secretClear = [];
    }

    public function render()
    {
        [$list, $loadError] = $this->load('/api/accounts');
        [$providers, $providerError] = $this->providers();
        $provider = $providers[$this->form['provider'] ?? ''] ?? null;

        return view('modules.dyndns.accounts', [
            'accounts' => is_array($list) ? array_values(array_filter($list, 'is_array')) : [],
            'loadError' => $loadError ?? $providerError,
            'providers' => $providers,
            'provider' => $provider,
            'fields' => (array) ($provider['account_fields'] ?? []),
        ]);
    }
}
