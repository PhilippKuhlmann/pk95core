<?php

namespace App\Modules\Time;

use App\Modules\Concerns\LoadsLazily;
use App\Modules\Time\Concerns\NetworkWizard;
use App\Modules\Time\Concerns\TimePage;
use Livewire\Component;

/**
 * PK95 Time → Übersicht: the sync state of chronyd (reference, stratum, offset and jitter of the
 * host clock, frequency, leap, last sync), the server state with its IPv4/IPv6 addresses, the
 * app clock against Core's (skew from "now"), the warnings with a link to the page that fixes
 * them and the offset history (GET /api/stats). While the server has no address yet
 * (server.state unconfigured) the network wizard stands here; chronyd already syncs then.
 */
class Overview extends Component
{
    use LoadsLazily;
    use NetworkWizard;
    use TimePage;

    public const PLACEHOLDER = [['header', 'Übersicht', 'sub' => 1], ['tiles', 3, 'grid-cols-1 md:grid-cols-3', 'h-40'], ['panel', 'h-64']];

    /** range of the offset history */
    public string $range = '24h';

    public function mount(): void
    {
        [$status] = $this->load('/api/status');
        if (is_array($status) && ($status['server']['state'] ?? '') === 'unconfigured') {
            $this->loadNetwork();
        }
    }

    public function setRange(string $range): void
    {
        $this->range = isset(self::RANGES[$range]) ? $range : '24h';
    }

    /** the wizard's "Zeitserver einrichten" */
    public function setup(): void
    {
        $this->saveNetwork();
    }

    public function render()
    {
        [$status, $loadError] = $this->load('/api/status');
        $readAt = now()->getTimestampMs();
        $unconfigured = is_array($status) && ($status['server']['state'] ?? '') === 'unconfigured';
        $networkError = null;
        if ($unconfigured && $this->netDefaults === []) {
            $networkError = $this->loadNetwork();
        }
        [$stats, $statsError] = is_array($status) ? $this->load('/api/stats', ['range' => $this->range]) : [null, null];

        return view('modules.time.overview', [
            'status' => is_array($status) ? $status : null,
            'loadError' => $loadError,
            'unconfigured' => $unconfigured,
            'networkError' => $networkError,
            'skew' => is_array($status) ? self::skew($status['now'] ?? null, $readAt) : null,
            'offsets' => is_array($stats) ? array_values(array_filter((array) ($stats['offset'] ?? []), 'is_array')) : [],
            'statsError' => $statsError,
        ]);
    }
}
