<?php

namespace App\Modules\Dyndns;

use App\Modules\Concerns\LoadsLazily;
use App\Modules\Dyndns\Concerns\DyndnsPage;
use Livewire\Component;

/**
 * PK95 DynDNS → Übersicht: the current public IPv4, IPv6 and IPv6 prefix with their source and
 * state (GET /api/status), the entries by state, the warnings (CGNAT, detection failed, sources
 * disagree, rejected credentials, blocked entries …), the last changes (GET /api/history) and
 * „Adressen jetzt ermitteln“ (POST /api/ip/detect: the answer of every source, for diagnosis;
 * it triggers no update).
 */
class Overview extends Component
{
    use DyndnsPage;
    use LoadsLazily;

    public const PLACEHOLDER = [['header', 'Übersicht', 1, 'sub' => 1], ['tiles', 3, 'grid-cols-1 md:grid-cols-3', 'h-36'], ['panel', 'h-48']];

    /** @var array<string, mixed>|null the answer of the last POST /api/ip/detect */
    public ?array $detected = null;

    public const SOURCE_CODES = [
        'ok' => 'In Ordnung', 'timeout' => 'Keine Antwort', 'invalid' => 'Keine gültige Adresse', 'private' => 'Private Adresse',
        'cgnat' => 'CGNAT-Adresse', 'wrong_family' => 'Falsche Adressfamilie', 'disagree' => 'Weicht ab', 'no_address' => 'Keine Adresse', 'network' => 'Nicht erreichbar', 'badauth' => 'Anmeldung abgelehnt',
    ];

    public function detect(): void
    {
        $response = $this->appRequest(fn ($api) => $api->post('/api/ip/detect'));
        if ($this->succeeded($response, '')) {
            $this->detected = (array) $response->json();
        }
    }

    public function closeDetect(): void
    {
        $this->detected = null;
    }

    /** „http:api.ipify.org“ → „Webdienst api.ipify.org“, „interface:eth0“ → „Schnittstelle eth0“ */
    public static function source(string $id): string
    {
        [$kind, $name] = array_pad(explode(':', $id, 2), 2, '');

        return match ($kind) {
            'http' => 'Webdienst '.$name,
            'interface' => 'Schnittstelle '.$name,
            'fritzbox' => 'FRITZ!Box',
            '' => '–',
            default => $id,
        };
    }

    public static function sourceCode(string $code): string
    {
        return self::SOURCE_CODES[$code] ?? (str_starts_with($code, 'http_') ? 'HTTP '.substr($code, 5) : $code);
    }

    public function render()
    {
        [$status, $loadError] = $this->load('/api/status');
        [$history] = $this->load('/api/history', ['limit' => 8]);
        [$providers] = $this->providers();

        return view('modules.dyndns.overview', [
            'status' => is_array($status) ? $status : null,
            'loadError' => $loadError,
            'recent' => is_array($history) ? array_values(array_filter((array) ($history['items'] ?? []), 'is_array')) : [],
            'providers' => $providers,
        ]);
    }
}
