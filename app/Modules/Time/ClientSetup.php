<?php

namespace App\Modules\Time;

use App\Models\InstalledApp;
use App\Modules\Concerns\LoadsLazily;
use App\Modules\Time\Concerns\TimePage;
use App\Services\Apps\AppException;
use Livewire\Component;
use Throwable;

/**
 * PK95 Time → Clients einrichten: instructions per system with the server address filled in (GET
 * /api/client-setup: dns_name if set, else the IPv4 address; the texts live here, not in the
 * app). Router and DHCP get the IPv4 address (option 42 carries addresses only). The Proxmox host
 * gets a warning instead: chronyd -x passes the host clock on, so the host must keep its
 * external sources. With PK95 DNS installed, „DNS-Eintrag in PK95 DNS anlegen“ creates the A
 * (and AAAA) record for dns_name there, the way Core's automation does (POST /api/records; the
 * DNS app files it under the matching zone itself). An existing address record of that name
 * is never changed.
 */
class ClientSetup extends Component
{
    use LoadsLazily;
    use TimePage;

    public const PLACEHOLDER = [['header', 'Clients einrichten', 'sub' => 1], ['panel', 'h-32'], ['panels', 4, 'h-48', 'xl:grid-cols-2']];

    public const DNS_TTL = 300;

    /** „DNS-Eintrag in PK95 DNS anlegen“: A for the IPv4, AAAA for the IPv6 address of the server */
    public function createDnsRecords(): void
    {
        [$setup, $error] = $this->load('/api/client-setup');
        if (! is_array($setup)) {
            $this->dispatch('notice', kind: 'error', text: $error ?? 'PK95 Time antwortet nicht.');

            return;
        }
        $name = strtolower(trim((string) ($setup['dns_name'] ?? '')));
        if ($name === '') {
            return;
        }
        $dns = self::dnsApp();
        if ($dns === null || $dns->status !== InstalledApp::RUNNING) {
            $this->dispatch('notice', kind: 'error', text: 'PK95 DNS läuft gerade nicht.');

            return;
        }
        $state = self::dnsState($dns, $name, (string) ($setup['ipv4'] ?? ''), (string) ($setup['ipv6'] ?? ''));
        if ($state['error'] !== null) {
            $this->dispatch('notice', kind: 'error', text: $state['error']);

            return;
        }
        $created = [];
        $problems = [];
        foreach ($state['records'] as $type => $r) {
            if ($r['state'] !== 'missing') {
                if ($r['state'] === 'other') {
                    $problems[] = "{$name} hat in PK95 DNS schon einen Eintrag ({$r['found']}). Core lässt ihn unverändert.";
                }

                continue;
            }
            try {
                $response = $dns->client()->post('/api/records', ['name' => $name, 'type' => $type, 'value' => $r['value'], 'ttl' => self::DNS_TTL, 'enabled' => true]);
            } catch (AppException $e) {
                $problems[] = $e->getMessage();

                continue;
            }
            if ($response->successful()) {
                $created[] = $type.' '.$r['value'];
            } else {
                $problems[] = (string) ($response->json('error') ?? "PK95 DNS antwortet mit HTTP {$response->status()}.");
            }
        }
        if ($created !== []) {
            $this->done('In PK95 DNS angelegt: '.$name.' → '.implode(', ', $created).'.');
        }
        foreach ($problems as $p) {
            $this->dispatch('notice', kind: 'error', text: $p);
        }
        if ($created === [] && $problems === []) {
            $this->done('Die DNS-Einträge für '.$name.' sind schon vorhanden.');
        }
    }

    public static function dnsApp(): ?InstalledApp
    {
        return InstalledApp::query()->where('app_id', 'dns')->first();
    }

    /**
     * The address records of $name in PK95 DNS: per wanted type (A, AAAA when there is an IPv6)
     * missing | ok (points to the server) | other (an A/AAAA/CNAME of that name points elsewhere).
     *
     * @return array{records: array<string, array{state: string, value: string, found: string}>, error: ?string}
     */
    public static function dnsState(InstalledApp $dns, string $name, string $ipv4, string $ipv6): array
    {
        $wanted = array_filter(['A' => $ipv4, 'AAAA' => $ipv6], fn ($v) => $v !== '');
        try {
            $response = $dns->client()->get('/api/records', ['name' => $name]);
        } catch (AppException $e) {
            return ['records' => [], 'error' => $e->getMessage()];
        }
        if ($response->status() === 404) {
            return ['records' => [], 'error' => 'Diese Version von PK95 DNS kennt noch keine DNS-Einträge. Bitte PK95 DNS aktualisieren.'];
        }
        if (! $response->successful()) {
            return ['records' => [], 'error' => (string) ($response->json('error') ?? "PK95 DNS antwortet mit HTTP {$response->status()}.")];
        }
        try {
            $named = collect((array) $response->json())->filter(fn ($r) => is_array($r) && strtolower((string) ($r['name'] ?? '')) === $name);
        } catch (Throwable) {
            $named = collect();
        }
        $cname = $named->first(fn ($r) => ($r['type'] ?? '') === 'CNAME');
        $records = [];
        foreach ($wanted as $type => $value) {
            $same = $named->filter(fn ($r) => ($r['type'] ?? '') === $type);
            $records[$type] = match (true) {
                $cname !== null => ['state' => 'other', 'value' => $value, 'found' => 'CNAME → '.($cname['value'] ?? '?')],
                $same->contains(fn ($r) => strtolower((string) ($r['value'] ?? '')) === strtolower($value)) => ['state' => 'ok', 'value' => $value, 'found' => $value],
                $same->isNotEmpty() => ['state' => 'other', 'value' => $value, 'found' => $type.' → '.($same->first()['value'] ?? '?')],
                default => ['state' => 'missing', 'value' => $value, 'found' => ''],
            };
        }

        return ['records' => $records, 'error' => null];
    }

    public function render()
    {
        [$setup, $loadError] = $this->load('/api/client-setup');
        $setup = is_array($setup) ? $setup : null;
        $dns = null;
        if ($setup !== null && ($setup['ready'] ?? false) && trim((string) ($setup['dns_name'] ?? '')) !== '' && ($app = self::dnsApp()) !== null) {
            $dns = ['app' => $app, 'running' => $app->status === InstalledApp::RUNNING, 'records' => [], 'error' => null];
            if ($dns['running']) {
                $dns = self::dnsState($app, strtolower((string) $setup['dns_name']), (string) ($setup['ipv4'] ?? ''), (string) ($setup['ipv6'] ?? '')) + $dns;
            }
        }
        $ad = InstalledApp::query()->where('app_id', 'ad')->first();

        return view('modules.time.client-setup', [
            'setup' => $setup,
            'loadError' => $loadError,
            'dns' => $dns,
            'adApp' => $ad,
        ]);
    }
}
