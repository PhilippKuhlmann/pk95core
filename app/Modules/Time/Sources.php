<?php

namespace App\Modules\Time;

use App\Modules\Concerns\LoadsLazily;
use App\Modules\Time\Concerns\TimePage;
use Livewire\Component;

/**
 * PK95 Time → Zeitquellen: the configured sources (GET /api/sources) with the live data of their
 * resolved servers (selection state, reach register, offset, last answer), add from a preset
 * (GET /api/sources/presets), as a pool or a single server, edit (kind and preset are fixed),
 * switch on/off (422 on "enabled" for the last enabled source), delete (409 for the last
 * enabled source) and „Testen“ (POST /api/sources/test, chronyd -Q, one per 5 s, 429 otherwise).
 * Changes take effect with "chronyc reload sources": no restart, no gap.
 */
class Sources extends Component
{
    use LoadsLazily;
    use TimePage;

    public const PLACEHOLDER = [['header', 'Zeitquellen', 1, 'sub' => 1], ['panel', 'h-56'], ['panel', 'h-56']];

    /** null closed, 'new' or the id of the source being edited */
    public ?string $editing = null;

    /** @var array<string, mixed> */
    public array $form = [];

    /** @var array<string, mixed>|null the last answer of POST /api/sources/test, with "label" */
    public ?array $tested = null;

    /** warnings of /api/status shown on this page */
    public const WARNINGS = ['mixed_smear', 'few_sources', 'source_unreachable', 'unsynced', 'local'];

    /** poll interval as chrony's log2 seconds → label */
    public const POLLS = [4 => '16 s', 5 => '32 s', 6 => '64 s', 7 => '128 s', 8 => '256 s (4 min)', 9 => '512 s (9 min)', 10 => '1024 s (17 min)',
        11 => '2048 s (34 min)', 12 => '4096 s (68 min)', 13 => '8192 s (2,3 h)', 14 => '16384 s (4,6 h)', 15 => '32768 s (9 h)', 16 => '65536 s (18 h)', 17 => '131072 s (36 h)'];

    // --- dialog --------------------------------------------------------------------------

    public function create(): void
    {
        $this->resetErrorBag();
        [$presets] = $this->presets();
        $used = $this->usedPresets();
        $free = array_values(array_diff(array_keys($presets), $used));
        $this->form = self::blank();
        if ($free !== []) {
            $this->form['preset'] = $free[0];
            $this->form['nts'] = false;
        } else {
            $this->form['kind'] = 'pool';
        }
        $this->editing = 'new';
    }

    public function edit(int $id): void
    {
        $this->resetErrorBag();
        $response = $this->appRequest(fn ($api) => $api->get('/api/sources/'.$id));
        if (! $this->succeeded($response, '')) {
            return;
        }
        $s = (array) $response->json();
        $this->form = [
            'kind' => (string) ($s['kind'] ?? 'server'),
            'preset' => (string) ($s['preset'] ?? ''),
            'address' => (string) ($s['address'] ?? ''),
            'name' => (string) ($s['name'] ?? ''),
            'nts' => (bool) ($s['nts'] ?? false),
            'iburst' => (bool) ($s['iburst'] ?? true),
            'prefer' => (bool) ($s['prefer'] ?? false),
            'max_sources' => (string) (($s['max_sources'] ?? 0) ?: 4),
            'min_poll' => (string) ($s['min_poll'] ?? 6),
            'max_poll' => (string) ($s['max_poll'] ?? 10),
            'enabled' => (bool) ($s['enabled'] ?? true),
        ];
        $this->editing = (string) $id;
    }

    public function updatedFormKind(): void
    {
        if ($this->editing !== 'new') {
            return;
        }
        $this->form['kind'] = in_array($this->form['kind'], array_keys(self::KINDS), true) ? $this->form['kind'] : 'server';
        $this->form['nts'] = false;
        $this->resetErrorBag();
    }

    public function updatedFormPreset(): void
    {
        [$presets] = $this->presets();
        if (! ($presets[$this->form['preset']]['nts'] ?? false)) {
            $this->form['nts'] = false;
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
        [$presets] = $this->presets();
        $new = $this->editing === 'new';
        $body = self::toApi($this->form, $new, $presets);
        $label = self::label($this->form, $presets);
        if ($new) {
            $response = $this->appRequest(fn ($api) => $api->post('/api/sources', $body));
            $text = 'Zeitquelle „'.$label.'“ angelegt. chrony fragt sie gleich ab.';
        } else {
            $response = $this->appRequest(fn ($api) => $api->put('/api/sources/'.(int) $this->editing, $body));
            $text = 'Zeitquelle „'.$label.'“ gespeichert.';
        }
        if (! $this->succeeded($response)) {
            return;
        }
        $this->done($text);
        $this->editing = null;
    }

    // --- list actions --------------------------------------------------------------------

    /** the switch of a row: PUT {enabled}; the last enabled source answers 422 on "enabled" */
    public function toggle(int $id, bool $enabled, string $name): void
    {
        $this->resetErrorBag('toggle.'.$id.'.enabled');
        $response = $this->appRequest(fn ($api) => $api->put('/api/sources/'.$id, ['enabled' => ! $enabled]));
        if ($this->succeeded($response, 'toggle.'.$id.'.')) {
            $this->done('Zeitquelle „'.$name.'“ '.($enabled ? 'ausgeschaltet.' : 'eingeschaltet.'));
        }
    }

    public function deleteSource(int $id, string $name): void
    {
        $response = $this->appRequest(fn ($api) => $api->delete('/api/sources/'.$id));
        if ($this->succeeded($response, '')) {
            $this->done('Zeitquelle „'.$name.'“ gelöscht.');
        }
    }

    /** „Testen“ in a row: the source's address (a preset: its first server) */
    public function test(int $id): void
    {
        $response = $this->appRequest(fn ($api) => $api->get('/api/sources/'.$id));
        if (! $this->succeeded($response, '')) {
            return;
        }
        [$presets] = $this->presets();
        $s = (array) $response->json();
        $address = ($s['kind'] ?? '') === 'preset' ? (string) ($presets[$s['preset'] ?? '']['servers'][0] ?? '') : (string) ($s['address'] ?? '');
        $this->probe($address, (bool) ($s['nts'] ?? false), (string) (($s['name'] ?? '') ?: $address), '');
    }

    /** „Testen“ in the dialog: the typed address, before it is added */
    public function testForm(): void
    {
        [$presets] = $this->presets();
        $address = ($this->form['kind'] ?? '') === 'preset'
            ? (string) ($presets[$this->form['preset'] ?? '']['servers'][0] ?? '')
            : strtolower(trim((string) ($this->form['address'] ?? '')));
        if ($address === '') {
            $this->addError('form.address', 'Bitte einen Namen oder eine IP-Adresse angeben.');

            return;
        }
        $this->probe($address, (bool) ($this->form['nts'] ?? false), $address, 'form.');
    }

    private function probe(string $address, bool $nts, string $label, string $prefix): void
    {
        $this->tested = null;
        if ($address === '') {
            return;
        }
        $response = $this->appRequest(fn ($api) => $api->post('/api/sources/test', ['address' => $address, 'nts' => $nts], 15));
        if ($this->succeeded($response, $prefix)) {
            $this->tested = ['label' => $label, 'host' => $address] + array_intersect_key((array) $response->json(),
                array_flip(['ok', 'address', 'stratum', 'offset_ms', 'delay_ms', 'nts', 'message']));
        }
    }

    public function closeTest(): void
    {
        $this->tested = null;
    }

    // --- conversion ----------------------------------------------------------------------

    /** @return array<string, mixed> */
    public static function blank(): array
    {
        return ['kind' => 'preset', 'preset' => '', 'address' => '', 'name' => '', 'nts' => false, 'iburst' => true, 'prefer' => false,
            'max_sources' => '4', 'min_poll' => '6', 'max_poll' => '10', 'enabled' => true];
    }

    /**
     * POST/PUT body: kind and preset only when creating (they cannot change), the address only
     * for pool/server, max_sources only for pools (a pool preset too). Numbers as ints, anything
     * else as typed (the app answers 422).
     *
     * @param  array<string, mixed>  $form
     * @param  array<string, array<string, mixed>>  $presets
     * @return array<string, mixed>
     */
    public static function toApi(array $form, bool $new, array $presets): array
    {
        $kind = (string) ($form['kind'] ?? 'server');
        $int = fn ($v) => preg_match('/^-?\d+$/', trim((string) $v)) ? (int) trim((string) $v) : trim((string) $v);
        $body = [];
        if ($new) {
            $body['kind'] = $kind;
            if ($kind === 'preset') {
                $body['preset'] = (string) ($form['preset'] ?? '');
            }
        }
        if ($kind !== 'preset') {
            $body['address'] = rtrim(strtolower(trim((string) ($form['address'] ?? ''))), '.');
        }
        $body += [
            'name' => trim((string) ($form['name'] ?? '')),
            'nts' => (bool) ($form['nts'] ?? false),
            'iburst' => (bool) ($form['iburst'] ?? true),
            'prefer' => (bool) ($form['prefer'] ?? false),
        ];
        if (self::isPool($form, $presets)) {
            $body['max_sources'] = $int($form['max_sources'] ?? 4);
        }

        return $body + ['min_poll' => $int($form['min_poll'] ?? 6), 'max_poll' => $int($form['max_poll'] ?? 10), 'enabled' => (bool) ($form['enabled'] ?? true)];
    }

    /**
     * @param  array<string, mixed>  $source  form or source object
     * @param  array<string, array<string, mixed>>  $presets
     */
    public static function isPool(array $source, array $presets): bool
    {
        return ($source['kind'] ?? '') === 'pool' || (($source['kind'] ?? '') === 'preset' && ($presets[$source['preset'] ?? '']['pool'] ?? false));
    }

    /**
     * The name shown for a source: its name, else the address or the preset's name.
     *
     * @param  array<string, mixed>  $source
     * @param  array<string, array<string, mixed>>  $presets
     */
    public static function label(array $source, array $presets): string
    {
        $name = trim((string) ($source['name'] ?? ''));
        if ($name !== '') {
            return $name;
        }

        return ($source['kind'] ?? '') === 'preset' ? (string) ($presets[$source['preset'] ?? '']['name'] ?? $source['preset'] ?? '') : (string) ($source['address'] ?? '');
    }

    /** @return list<string> preset ids that are already sources */
    private function usedPresets(): array
    {
        [$sources] = $this->load('/api/sources');

        return array_values(array_map(fn ($s) => (string) $s['preset'],
            array_filter((array) ($sources['items'] ?? []), fn ($s) => is_array($s) && ($s['kind'] ?? '') === 'preset')));
    }

    public function render()
    {
        [$sources, $loadError] = $this->load('/api/sources');
        [$presets, $presetsError] = $this->presets();
        [$status] = $this->load('/api/status');
        $items = is_array($sources) ? array_values(array_filter((array) ($sources['items'] ?? []), 'is_array')) : [];
        $used = array_map(fn ($s) => (string) ($s['preset'] ?? ''), array_filter($items, fn ($s) => ($s['kind'] ?? '') === 'preset'));
        $ownPreset = $this->editing !== null && $this->editing !== 'new' ? (string) ($this->form['preset'] ?? '') : null;

        return view('modules.time.sources', [
            'items' => $items,
            'minSources' => is_array($sources) ? (int) ($sources['min_sources'] ?? 1) : 1,
            'loadError' => $loadError ?? $presetsError,
            'presets' => $presets,
            'usedPresets' => array_values(array_filter($used, fn ($p) => $p !== $ownPreset)),
            'warnings' => is_array($status) ? array_values(array_filter((array) ($status['warnings'] ?? []), 'is_array')) : [],
            'enabledCount' => count(array_filter($items, fn ($s) => $s['enabled'] ?? false)),
        ]);
    }
}
