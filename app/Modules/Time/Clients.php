<?php

namespace App\Modules\Time;

use App\Modules\Concerns\LoadsLazily;
use App\Modules\Time\Concerns\TimePage;
use Livewire\Attributes\Url;
use Livewire\Component;

/**
 * PK95 Time → Clients: the devices that asked for the time in a window (GET /api/clients?hours=
 * &search=; from "chronyc clients", polled every 60 s, counters kept across restarts), their
 * requests and rate-limited drops, the requests per period (GET /api/stats → requests) and
 * „Zähler zurücksetzen“ (DELETE /api/clients).
 */
class Clients extends Component
{
    use LoadsLazily;
    use TimePage;

    public const PLACEHOLDER = [['header', 'Clients', 1, 'sub' => 1], ['panel', 'h-52'], ['filters', 2], ['table', 8, 5]];

    /** window of the list in hours (1–720) */
    #[Url(as: 'stunden')]
    public int $hours = 24;

    #[Url(as: 'suche')]
    public string $search = '';

    /** range of the requests chart */
    public string $range = '24h';

    public const WINDOWS = [1 => '1 Stunde', 24 => '24 Stunden', 168 => '7 Tage', 720 => '30 Tage'];

    public const FAMILIES = ['ipv4' => 'IPv4', 'ipv6' => 'IPv6'];

    public function mount(): void
    {
        if (! isset(self::WINDOWS[$this->hours])) {
            $this->hours = 24;
        }
    }

    public function setRange(string $range): void
    {
        $this->range = isset(self::RANGES[$range]) ? $range : '24h';
    }

    public function clearCounters(): void
    {
        $response = $this->appRequest(fn ($api) => $api->delete('/api/clients'));
        if ($this->succeeded($response, '')) {
            $this->done('Zähler der Clients zurückgesetzt.');
        }
    }

    /** "64 s" for chrony's average interval between requests */
    public static function interval(mixed $seconds): string
    {
        return is_numeric($seconds) && (int) $seconds > 0 ? 'alle '.self::seconds((int) $seconds) : '–';
    }

    public function render()
    {
        $hours = isset(self::WINDOWS[$this->hours]) ? $this->hours : 24;
        $query = ['hours' => $hours] + (trim($this->search) !== '' ? ['search' => trim($this->search)] : []);
        [$list, $loadError] = $this->load('/api/clients', $query);
        [$stats, $statsError] = $loadError === null ? $this->load('/api/stats', ['range' => $this->range]) : [null, null];
        $items = is_array($list) ? array_values(array_filter((array) ($list['items'] ?? []), 'is_array')) : [];

        return view('modules.time.clients', [
            'items' => $items,
            'total' => is_array($list) ? (int) ($list['total'] ?? count($items)) : 0,
            'loadError' => $loadError,
            'requests' => is_array($stats) ? array_values(array_filter((array) ($stats['requests'] ?? []), 'is_array')) : [],
            'statsError' => $statsError,
            'sum' => ['requests' => array_sum(array_map(fn ($c) => (int) ($c['requests'] ?? 0), $items)),
                'dropped' => array_sum(array_map(fn ($c) => (int) ($c['dropped'] ?? 0), $items))],
        ]);
    }
}
