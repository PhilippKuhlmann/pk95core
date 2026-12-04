<?php

namespace App\Modules\Dyndns;

use App\Modules\Concerns\LoadsLazily;
use App\Modules\Dyndns\Concerns\DyndnsPage;
use Livewire\Attributes\Url;
use Livewire\Component;

/**
 * PK95 DynDNS → Verlauf: every provider request and every detected IP change, newest first,
 * filtered by kind, result and entry, paged over next_before („Ältere laden“). The entries page
 * links here with ?eintrag=<id>. „Verlauf löschen“ empties it (DELETE /api/history).
 */
class History extends Component
{
    use DyndnsPage;
    use LoadsLazily;

    public const PLACEHOLDER = [['header', 'Verlauf', 1], ['filters', 3], ['table', 10, 5, 2]];

    public const PAGE = 50;

    #[Url(as: 'art')]
    public string $kind = '';

    #[Url(as: 'ergebnis')]
    public string $result = '';

    #[Url(as: 'eintrag')]
    public string $entry = '';

    /** @var list<array<string, mixed>> loaded rows, newest first */
    public array $rows = [];

    public int $nextBefore = 0;

    public ?string $loadError = null;

    public const KIND_FILTERS = ['' => 'Alle', 'update' => 'Aktualisierungen', 'ip_change' => 'IP-Wechsel', 'detect_failed' => 'Erkennung fehlgeschlagen'];

    public const RESULT_FILTERS = ['' => 'Alle Ergebnisse', 'ok' => 'Erfolgreich', 'error' => 'Fehler', 'blocked' => 'Angehalten'];

    public function mount(): void
    {
        $this->kind = isset(self::KIND_FILTERS[$this->kind]) ? $this->kind : '';
        $this->result = isset(self::RESULT_FILTERS[$this->result]) ? $this->result : '';
        $this->entry = ctype_digit($this->entry) ? $this->entry : '';
        $this->reload();
    }

    public function updated(string $property): void
    {
        if (in_array($property, ['kind', 'result', 'entry'], true)) {
            $this->reload();
        }
    }

    /** the newest page again (filters changed, „Aktualisieren“) */
    public function reload(): void
    {
        [$d, $this->loadError] = $this->load('/api/history', $this->query());
        $this->rows = is_array($d) ? array_values(array_filter((array) ($d['items'] ?? []), 'is_array')) : [];
        $this->nextBefore = is_array($d) ? (int) ($d['next_before'] ?? 0) : 0;
    }

    public function more(): void
    {
        if ($this->nextBefore <= 0) {
            return;
        }
        [$d, $error] = $this->load('/api/history', ['before' => $this->nextBefore] + $this->query());
        if (! is_array($d)) {
            $this->dispatch('notice', kind: 'error', text: (string) $error);

            return;
        }
        $this->rows = [...$this->rows, ...array_values(array_filter((array) ($d['items'] ?? []), 'is_array'))];
        $this->nextBefore = (int) ($d['next_before'] ?? 0);
    }

    public function resetFilters(): void
    {
        $this->kind = '';
        $this->result = '';
        $this->entry = '';
        $this->reload();
    }

    public function clear(): void
    {
        if ($this->succeeded($this->appRequest(fn ($api) => $api->delete('/api/history')), '')) {
            $this->rows = [];
            $this->nextBefore = 0;
            $this->done('Verlauf gelöscht.');
        }
    }

    /** @return array<string, mixed> */
    private function query(): array
    {
        return ['limit' => self::PAGE] + array_filter(['entry_id' => $this->entry, 'kind' => $this->kind, 'result' => $this->result], fn ($v) => $v !== '');
    }

    public function render()
    {
        [$entries] = $this->load('/api/entries');
        $entries = is_array($entries) ? array_values(array_filter($entries, 'is_array')) : [];
        [$providers] = $this->providers();

        return view('modules.dyndns.history', [
            'entries' => $entries,
            'providers' => $providers,
            'filtered' => $this->kind !== '' || $this->result !== '' || $this->entry !== '',
        ]);
    }
}
