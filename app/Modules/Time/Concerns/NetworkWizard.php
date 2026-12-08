<?php

namespace App\Modules\Time\Concerns;

use App\Modules\Time\TimeDns;

/**
 * The own server address of PK95 Time (like PK95 File's server address): IPv4 required, IPv6
 * optional, the DNS name shown in the client instructions. Pre-filled from GET /api/network
 * (defaults: interface, subnet4, prefixes6, host_ips, the suggested ipv4), each address checked
 * with GET /api/network/check (managed: free in the subnet; existing: present in the LXC; both:
 * whether 123/udp is free), saved with PUT /api/network. Used by the overview (while the server
 * is unconfigured) and the settings ("Adresse ändern").
 *
 * A held port 123 does not stop the save: the app then starts in port_in_use and says so.
 */
trait NetworkWizard
{
    /** @var array{ip_mode: string, ipv4: string, ipv6: string, dns_name: string} */
    public array $net = ['ip_mode' => 'managed', 'ipv4' => '', 'ipv6' => '', 'dns_name' => ''];

    /** @var array<string, mixed> "defaults" of GET /api/network */
    public array $netDefaults = [];

    /** @var array<string, array{ip: string, ok: bool, port_in_use: bool, message: string}> results of "Prüfen" per family */
    public array $ipChecks = [];

    /** Reads the current network and its defaults; an unconfigured server gets the suggestion. */
    protected function loadNetwork(): ?string
    {
        [$network, $error] = $this->load('/api/network');
        if (! is_array($network)) {
            return $error;
        }
        $this->netDefaults = (array) ($network['defaults'] ?? []);
        $this->net = [
            'ip_mode' => ($network['ip_mode'] ?? '') === 'existing' ? 'existing' : 'managed',
            'ipv4' => (string) ($network['ipv4'] ?? ''),
            'ipv6' => (string) ($network['ipv6'] ?? ''),
            'dns_name' => (string) ($network['dns_name'] ?? ''),
        ];
        if ($this->net['ipv4'] === '') {
            $this->net['ipv4'] = $this->suggestedIpv4($this->net['ip_mode']);
        }
        $this->ipChecks = [];

        return null;
    }

    /**
     * managed: the app's suggestion; existing: defaults.existing_ipv4 of PK95 Time 1.0.2+ (an
     * address of the LXC that is neither the main one nor used by another NTP server, "" = none
     * to suggest), before 1.0.2 the first IPv4 address of the LXC.
     */
    private function suggestedIpv4(string $mode): string
    {
        if ($mode !== 'existing') {
            return (string) ($this->netDefaults['ipv4'] ?? '');
        }

        return array_key_exists('existing_ipv4', $this->netDefaults)
            ? (string) $this->netDefaults['existing_ipv4']
            : (self::hostIps($this->netDefaults, 4)[0] ?? '');
    }

    public function updatedNetIpMode(): void
    {
        $mode = $this->net['ip_mode'] === 'existing' ? 'existing' : 'managed';
        $this->net['ip_mode'] = $mode;
        $this->net['ipv4'] = $this->suggestedIpv4($mode);
        $this->net['ipv6'] = '';
        $this->ipChecks = [];
        $this->resetErrorBag(['net.ipv4', 'net.ipv6']);
    }

    public function updatedNetIpv4(): void
    {
        $this->net['ipv4'] = trim($this->net['ipv4']);
        unset($this->ipChecks['ipv4']);
    }

    public function updatedNetIpv6(): void
    {
        $this->net['ipv6'] = trim($this->net['ipv6']);
        unset($this->ipChecks['ipv6']);
    }

    public function updatedNetDnsName(): void
    {
        $this->net['dns_name'] = rtrim(strtolower(trim($this->net['dns_name'])), '.');
    }

    /** "Prüfen" next to an address */
    public function checkIp(string $family): void
    {
        if (! in_array($family, ['ipv4', 'ipv6'], true)) {
            return;
        }
        $this->resetErrorBag('net.'.$family);
        $ip = trim((string) $this->net[$family]);
        if ($ip === '') {
            $this->addError('net.'.$family, 'Bitte eine Adresse angeben.');

            return;
        }
        $check = $this->ipCheckResult($ip, $family);
        if ($check !== null) {
            $this->ipChecks[$family] = $check;
        }
    }

    /**
     * Checks both addresses with the app, then PUT /api/network. True when saved.
     */
    public function saveNetwork(): bool
    {
        $this->resetErrorBag();
        $mode = $this->net['ip_mode'] === 'existing' ? 'existing' : 'managed';
        $ipv4 = trim($this->net['ipv4']);
        $ipv6 = trim($this->net['ipv6']);
        $dns = rtrim(strtolower(trim($this->net['dns_name'])), '.');
        if (! filter_var($ipv4, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            $this->addError('net.ipv4', 'Bitte eine IPv4-Adresse angeben.');
        }
        if ($ipv6 !== '' && ! filter_var($ipv6, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
            $this->addError('net.ipv6', 'Bitte eine IPv6-Adresse angeben oder das Feld leer lassen.');
        }
        if ($this->getErrorBag()->isNotEmpty()) {
            return false;
        }
        // the addresses before the app touches the network (only those that change)
        $current = $this->currentNetwork();
        foreach (['ipv4' => $ipv4, 'ipv6' => $ipv6] as $family => $ip) {
            if ($ip === '' || ($current !== null && ($current[$family] ?? '') === $ip && ($current['ip_mode'] ?? '') === $mode)) {
                continue;
            }
            $check = $this->ipCheckResult($ip, $family);
            if ($check === null) {
                return false;
            }
            $this->ipChecks[$family] = $check;
            if (! $check['ok']) {
                $this->addError('net.'.$family, $check['message'] !== '' ? $check['message'] : 'Die Adresse ist nicht frei.');
            }
        }
        if ($this->getErrorBag()->isNotEmpty()) {
            return false;
        }
        $body = ['ip_mode' => $mode, 'ipv4' => $ipv4, 'ipv6' => $ipv6, 'dns_name' => $dns];
        $response = $this->appRequest(fn ($api) => $api->put('/api/network', $body));
        if (! $this->succeeded($response, 'net.')) {
            return false;
        }
        $this->net = $body;
        $this->ipChecks = [];
        $addressChanged = $current === null || ($current['ipv4'] ?? '') !== $ipv4 || ($current['ipv6'] ?? '') !== $ipv6 || ($current['ip_mode'] ?? '') !== $mode;
        $this->done(($addressChanged
            ? 'Adresse gespeichert. chronyd startet neu, nach wenigen Sekunden antwortet der Zeitserver auf '.$ipv4.'.'
            : 'DNS-Name gespeichert.').self::dnsNote(TimeDns::syncAndRecord()));

        return true;
    }

    /**
     * Sentence for the save toast: what Core changed in PK95 DNS (TimeDns), empty otherwise.
     *
     * @param  array{state: string, changed: list<string>}  $dns
     */
    private static function dnsNote(array $dns): string
    {
        return match (true) {
            $dns['changed'] !== [] => ' In PK95 DNS: '.implode(', ', $dns['changed']).'.',
            $dns['state'] === 'conflict' => ' Den DNS-Eintrag in PK95 DNS hat nicht Core angelegt; er bleibt unverändert.',
            $dns['state'] === 'error' => ' PK95 DNS ließ sich nicht anpassen; Core versucht es erneut.',
            default => '',
        };
    }

    /** @return array<string, mixed>|null the saved network (without defaults) */
    private function currentNetwork(): ?array
    {
        [$network] = $this->load('/api/network');

        return is_array($network) ? $network : null;
    }

    /** @return array{ip: string, ok: bool, port_in_use: bool, message: string}|null null: the check failed (toast) */
    private function ipCheckResult(string $ip, string $family): ?array
    {
        $query = ['ip' => $ip, 'mode' => $this->net['ip_mode'] === 'existing' ? 'existing' : 'managed'];
        $response = $this->appRequest(fn ($api) => $api->get('/api/network/check', $query));
        if (! $this->succeeded($response, 'net.')) {
            return null;
        }

        return ['ip' => (string) ($response->json('ip') ?? $ip), 'ok' => (bool) $response->json('ok'),
            'port_in_use' => (bool) $response->json('port_in_use'), 'message' => (string) $response->json('message')];
    }

    /**
     * Addresses the LXC already has, of one family.
     *
     * @param  array<string, mixed>  $defaults
     * @return list<string>
     */
    public static function hostIps(array $defaults, int $family): array
    {
        $flag = $family === 6 ? FILTER_FLAG_IPV6 : FILTER_FLAG_IPV4;

        return array_values(array_filter(array_map('strval', (array) ($defaults['host_ips'] ?? [])), fn ($ip) => filter_var($ip, FILTER_VALIDATE_IP, $flag) !== false));
    }
}
