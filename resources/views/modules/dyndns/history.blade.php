@php
    use App\Modules\Dyndns\History;
    $badge = 'inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium';
@endphp

<div>
    <x-page-header title="Verlauf">
        <x-slot:sub>Jede Anfrage an einen Anbieter und jede erkannte Änderung der eigenen Adressen.</x-slot:sub>
        <x-input.button type="button" color="gray" wire:click="reload" loading="reload"><x-icon name="refresh" class="h-4 w-4" />Aktualisieren</x-input.button>
        @if ($rows)
            <x-input.button type="button" color="gray"
                x-on:click="$store.confirm.ask({ title: 'Verlauf löschen?', text: 'Alle Einträge des Verlaufs werden gelöscht. Die DNS-Einträge selbst bleiben unverändert.', button: 'Löschen', ok: () => $wire.clear() })">
                <x-icon name="trash" class="h-4 w-4" />Verlauf löschen
            </x-input.button>
        @endif
    </x-page-header>

    @if ($loadError)
        <x-callout title="PK95 DynDNS antwortet nicht" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @endif

    <div class="mx-3 mt-2 flex flex-wrap items-center gap-2">
        <x-segments variant="chips" :options="History::KIND_FILTERS" :active="$kind" model="kind" label="Art" />
        <x-input.select wire:model.live="result" aria-label="Ergebnis" class="w-auto min-w-40 py-1.5 text-sm">
            @foreach (History::RESULT_FILTERS as $v => $l)<option value="{{ $v }}">{{ $l }}</option>@endforeach
        </x-input.select>
        @if ($entries)
            <x-input.select wire:model.live="entry" aria-label="Eintrag" class="w-auto min-w-48 py-1.5 text-sm">
                <option value="">Alle Einträge</option>
                @foreach ($entries as $e)<option value="{{ $e['id'] }}">{{ $e['hostname'] ?? '' }}</option>@endforeach
            </x-input.select>
        @endif
        @if ($filtered)
            <button type="button" wire:click="resetFilters" class="text-sm font-medium text-cerulean-700 hover:underline dark:text-cerulean-300">Filter zurücksetzen</button>
        @endif
    </div>

    <x-loading-area target="kind, result, entry, resetFilters, reload">
        @if (! $rows && ! $loadError)
            <x-emptystate :message="$filtered ? 'Nichts mit diesem Filter.' : 'Der Verlauf ist leer.'" />
        @elseif ($rows)
            <x-panel class="relative m-3 overflow-x-auto" polster="keins">
                <table class="w-full text-left text-sm text-gray-900 dark:text-gray-100" data-history>
                    <thead class="border-b border-gray-200 text-xs uppercase tracking-wide text-gray-500 dark:border-gray-700 dark:text-gray-400">
                        <tr><th class="px-4 py-3">Zeit</th><th class="px-4 py-3">Was</th><th class="hidden px-4 py-3 md:table-cell">Adresse</th>
                            <th class="px-4 py-3">Ergebnis</th></tr>
                    </thead>
                    <tbody class="divide-y divide-gray-100 dark:divide-gray-700">
                        @foreach ($rows as $r)
                            @php
                                [$resultLabel, $resultTone] = History::badge(History::RESULTS, (string) ($r['result'] ?? ''));
                                $kindLabel = History::KINDS[$r['kind'] ?? ''] ?? ($r['kind'] ?? '');
                                $old = (string) ($r['old_ip'] ?? '');
                                $new = (string) ($r['new_ip'] ?? '');
                            @endphp
                            <tr wire:key="history-{{ $r['id'] ?? $loop->index }}" data-history-row="{{ $r['kind'] ?? '' }}">
                                <td class="whitespace-nowrap px-4 py-3 align-top text-xs text-gray-600 dark:text-gray-300">{{ History::when($r['at'] ?? 0) }}</td>
                                <td class="min-w-44 px-4 py-3 align-top">
                                    <span class="font-medium">{{ $kindLabel }}</span>
                                    @if (($r['hostname'] ?? '') !== '')
                                        <span class="block font-mono text-xs break-all text-gray-700 dark:text-gray-200">{{ $r['hostname'] }}</span>
                                    @endif
                                    <span class="block text-xs text-gray-500 dark:text-gray-400">
                                        {{ History::FAMILIES[$r['family'] ?? ''] ?? ($r['family'] ?? '') }}@if (($r['provider'] ?? '') !== '') · {{ History::providerName($providers, (string) $r['provider']) }}@endif@if (($r['trigger'] ?? '') !== '') · {{ History::TRIGGERS[$r['trigger']] ?? $r['trigger'] }}@endif
                                    </span>
                                    @if ($old !== '' || $new !== '')
                                        <span class="mt-1 block font-mono text-xs break-all text-gray-600 md:hidden dark:text-gray-300">{{ $old !== '' ? $old.' → ' : '' }}{{ $new }}</span>
                                    @endif
                                </td>
                                <td class="hidden px-4 py-3 align-top font-mono text-xs md:table-cell">
                                    @if ($old !== '')<span class="block break-all text-gray-500 dark:text-gray-400">{{ $old }}</span>@endif
                                    @if ($new !== '')<span class="block break-all">{{ $old !== '' ? '→ ' : '' }}{{ $new }}</span>@endif
                                </td>
                                <td class="max-w-80 px-4 py-3 align-top">
                                    <span class="{{ $badge }} {{ $resultTone }}" data-result="{{ $r['result'] ?? '' }}">{{ $resultLabel }}</span>
                                    @if (($r['code'] ?? '') !== '')<span class="ml-1 font-mono text-xs text-gray-500 dark:text-gray-400">{{ $r['code'] }}</span>@endif
                                    @if (($r['message'] ?? '') !== '')<span class="mt-1 block text-xs text-gray-600 dark:text-gray-300">{{ $r['message'] }}</span>@endif
                                </td>
                            </tr>
                        @endforeach
                    </tbody>
                </table>
            </x-panel>
            @if ($nextBefore > 0)
                <div class="m-3 flex justify-center">
                    <x-input.button type="button" color="gray" wire:click="more" loading="more">Ältere laden</x-input.button>
                </div>
            @endif
        @endif
    </x-loading-area>
</div>
