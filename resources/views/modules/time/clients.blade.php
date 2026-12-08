@php
    use App\Modules\Time\Clients;
    $card = 'font-DINPro-bold text-gray-900 dark:text-gray-100';
    $filtered = trim($search) !== '';
    $c = $requests ? Clients::requestsChart($requests, $range) : null;
@endphp

<div wire:poll.60s>
    <x-page-header title="Clients">
        <x-slot:sub>Geräte, die PK95 Time nach der Zeit gefragt haben. „Abgewiesen“ sind Anfragen, die das Ratenlimit nicht beantwortet hat.</x-slot:sub>
        @if (! $loadError)
            <x-input.button type="button" color="gray"
                x-on:click="$store.confirm.ask({ title: 'Zähler zurücksetzen?', text: 'Die gespeicherten Anfragen und Abweisungen aller Clients werden gelöscht. Die Statistik der Anfragen bleibt.', button: 'Zurücksetzen', ok: () => $wire.clearCounters() })">
                <x-icon name="trash" class="h-4 w-4" />Zähler zurücksetzen
            </x-input.button>
        @endif
    </x-page-header>

    @if ($loadError)
        <x-callout title="PK95 Time antwortet nicht" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @else
        {{-- requests per period --}}
        <x-panel class="m-3" data-requests-history>
            <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
                <div class="{{ $card }} shrink-0">Anfragen im Zeitverlauf</div>
                <div class="flex flex-wrap items-center gap-3">
                    <div class="flex gap-3 text-xs text-gray-500">
                        <span class="flex items-center gap-1.5"><i class="h-2.5 w-2.5 rounded-sm bg-cerulean-500"></i>Beantwortet</span>
                        <span class="flex items-center gap-1.5"><i class="h-2.5 w-2.5 rounded-sm bg-amber-500"></i>Abgewiesen</span>
                    </div>
                    <x-segments :options="Clients::RANGES" :active="$range" action="setRange" label="Zeitraum" />
                </div>
            </div>
            @if ($statsError)
                <p class="mt-2 text-sm text-amber-800 dark:text-amber-300">{{ $statsError }}</p>
            @elseif (! $c)
                <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">Noch keine Anfragen gezählt.</p>
            @else
                <svg viewBox="0 0 {{ $c['width'] }} {{ $c['height'] }}" class="mt-3 w-full text-gray-400" role="img" aria-label="NTP-Anfragen im Zeitverlauf" data-requests-chart>
                    @foreach ($c['grid'] as $g)
                        <line x1="{{ $c['m']['left'] }}" x2="{{ $c['width'] - $c['m']['right'] }}" y1="{{ $g['y'] }}" y2="{{ $g['y'] }}" @class(['stroke-gray-300 dark:stroke-gray-600' => $g['base'], 'stroke-gray-100 dark:stroke-gray-700' => ! $g['base']]) />
                        <text x="{{ $c['m']['left'] - 8 }}" y="{{ $g['y'] + 4 }}" text-anchor="end" class="fill-current text-[11px]">{{ $g['label'] }}</text>
                    @endforeach
                    @foreach ($c['labels'] as $l)
                        <text x="{{ $l['x'] }}" y="{{ $c['height'] - 6 }}" text-anchor="middle" class="fill-current text-[11px]">{{ $l['text'] }}</text>
                    @endforeach
                    @foreach ($c['bars'] as $bar)
                        @php $p = $bar['p']; @endphp
                        <g class="group" data-tip="{{ Clients::pointTip((int) ($p['at'] ?? 0), $range) }}&#10;{{ Clients::compact((int) ($p['requests'] ?? 0)) }} Anfragen, {{ Clients::compact((int) ($p['dropped'] ?? 0)) }} abgewiesen&#10;{{ (int) ($p['clients'] ?? 0) }} Clients">
                            <rect x="{{ $bar['band']['x'] }}" y="{{ $c['m']['top'] }}" width="{{ $bar['band']['w'] }}" height="{{ $c['plotH'] + 1 }}" class="fill-transparent group-hover:fill-gray-100 dark:group-hover:fill-gray-700/50" />
                            @foreach ($bar['segs'] as $s)
                                <rect x="{{ $s['x'] }}" y="{{ $s['y'] }}" width="{{ $bar['w'] }}" height="{{ $s['h'] }}" class="{{ $s['key'] === 'dropped' ? 'fill-amber-500' : 'fill-cerulean-500' }}" pointer-events="none" />
                            @endforeach
                        </g>
                    @endforeach
                </svg>
            @endif
        </x-panel>

        <div class="mx-3 mt-2 flex flex-wrap items-center gap-2">
            <x-segments variant="chips" :options="Clients::WINDOWS" :active="$hours" model="hours" label="Zeitraum der Liste" />
            <x-input.search wire:model.live.debounce.300ms="search" placeholder="Adresse oder Name suchen …" />
        </div>

        <x-loading-area target="hours, search">
            @if (! $items)
                <x-emptystate :message="$filtered ? 'Kein Client passt zur Suche.' : 'In diesem Zeitraum hat kein Client gefragt.'" />
            @else
                <p class="mx-3 mt-3 text-sm text-gray-600 dark:text-gray-300" data-client-total>
                    {{ $total === 1 ? '1 Client' : $total.' Clients' }} · {{ Clients::compact($sum['requests']) }} Anfragen{{ $sum['dropped'] > 0 ? ', '.Clients::compact($sum['dropped']).' abgewiesen' : '' }}
                </p>
                <x-panel class="relative m-3 overflow-x-auto" polster="keins">
                    <table class="w-full text-left text-sm text-gray-900 dark:text-gray-100" data-clients>
                        <thead class="border-b border-gray-200 text-xs uppercase tracking-wide text-gray-500 dark:border-gray-700 dark:text-gray-400">
                            <tr><th class="px-4 py-3">Client</th><th class="px-4 py-3 text-right">Anfragen</th><th class="hidden px-4 py-3 text-right sm:table-cell">Abgewiesen</th>
                                <th class="hidden px-4 py-3 md:table-cell">Abstand</th><th class="hidden px-4 py-3 text-right lg:table-cell">Insgesamt</th><th class="px-4 py-3">Zuletzt</th></tr>
                        </thead>
                        <tbody class="divide-y divide-gray-100 dark:divide-gray-700">
                            @foreach ($items as $cl)
                                <tr wire:key="client-{{ $cl['address'] ?? $loop->index }}" data-client="{{ $cl['address'] ?? '' }}">
                                    <td class="px-4 py-2.5 align-top">
                                        <span class="font-mono break-all">{{ $cl['address'] ?? '' }}</span>
                                        <span class="block text-xs text-gray-500 dark:text-gray-400">{{ ($cl['name'] ?? '') !== '' ? $cl['name'].' · ' : '' }}{{ Clients::FAMILIES[$cl['family'] ?? ''] ?? '' }}</span>
                                    </td>
                                    <td class="px-4 py-2.5 text-right align-top tabular-nums">{{ Clients::compact((int) ($cl['requests'] ?? 0)) }}</td>
                                    <td @class(['hidden px-4 py-2.5 text-right align-top tabular-nums sm:table-cell', 'text-amber-800 dark:text-amber-300' => (int) ($cl['dropped'] ?? 0) > 0])>{{ Clients::compact((int) ($cl['dropped'] ?? 0)) }}</td>
                                    <td class="hidden px-4 py-2.5 align-top text-gray-600 md:table-cell dark:text-gray-300">{{ Clients::interval($cl['interval_s'] ?? null) }}</td>
                                    <td class="hidden px-4 py-2.5 text-right align-top text-gray-600 tabular-nums lg:table-cell dark:text-gray-300" data-tip="seit {{ Clients::when($cl['first_seen_at'] ?? 0) }}">
                                        {{ Clients::compact((int) ($cl['requests_total'] ?? 0)) }}@if ((int) ($cl['dropped_total'] ?? 0) > 0) <span class="text-xs">({{ Clients::compact((int) $cl['dropped_total']) }} abgewiesen)</span>@endif
                                    </td>
                                    <td class="px-4 py-2.5 align-top text-xs text-gray-600 dark:text-gray-300" @if ($cl['last_seen_at'] ?? 0) data-tip="{{ Clients::when($cl['last_seen_at']) }}" @endif>
                                        {{ is_numeric($cl['last_seen_s'] ?? null) ? 'vor '.Clients::seconds((int) $cl['last_seen_s']) : Clients::ago($cl['last_seen_at'] ?? 0) }}
                                    </td>
                                </tr>
                            @endforeach
                        </tbody>
                    </table>
                </x-panel>
                <p class="mx-3 mb-3 text-xs text-gray-500 dark:text-gray-400">Namen per Rückwärtsauflösung, wenn sie in den Einstellungen eingeschaltet ist.</p>
            @endif
        </x-loading-area>
    @endif
</div>
