{{-- PK95 Time: the offset of the host clock over time (TimePage::offsetChart). $offsets, $range --}}
@php
    use App\Modules\Time\Overview;
    $c = Overview::offsetChart($offsets, $range);
@endphp
<svg viewBox="0 0 {{ $c['width'] }} {{ $c['height'] }}" class="mt-3 w-full text-gray-400" role="img" aria-label="Abweichung der Uhr im Zeitverlauf" data-offset-chart>
    @foreach ($c['grid'] as $g)
        <line x1="{{ $c['m']['left'] }}" x2="{{ $c['width'] - $c['m']['right'] }}" y1="{{ $g['y'] }}" y2="{{ $g['y'] }}" @class(['stroke-gray-300 dark:stroke-gray-600' => $g['base'], 'stroke-gray-100 dark:stroke-gray-700' => ! $g['base']]) />
        <text x="{{ $c['m']['left'] - 8 }}" y="{{ $g['y'] + 4 }}" text-anchor="end" class="fill-current text-[11px]">{{ $g['label'] }}</text>
    @endforeach
    @foreach ($c['labels'] as $l)
        <text x="{{ $l['x'] }}" y="{{ $c['height'] - 6 }}" text-anchor="middle" class="fill-current text-[11px]">{{ $l['text'] }}</text>
    @endforeach
    @if ($c['path'] !== '')
        <path d="{{ $c['path'] }}" fill="none" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" class="stroke-cerulean-500" />
    @endif
    @foreach ($c['dots'] as $dot)
        @php
            $p = $dot['p'];
            [$stateLabel] = Overview::badge(Overview::SYNC_STATES, (string) ($p['state'] ?? ''));
            $tip = Overview::pointTip((int) ($p['at'] ?? 0), $range)."\nAbweichung ".Overview::signedMs($p['offset_ms'] ?? null)
                ."\nSchwankung ".Overview::ms((float) ($p['rms_offset_ms'] ?? 0))."\nFrequenz ".Overview::ppm($p['frequency_ppm'] ?? null)
                ."\nStratum ".(int) ($p['stratum'] ?? 0).' · '.$stateLabel;
        @endphp
        <g class="group" data-tip="{{ $tip }}">
            <rect x="{{ $dot['band']['x'] }}" y="{{ $c['m']['top'] }}" width="{{ $dot['band']['w'] }}" height="{{ $c['plotH'] + 1 }}" class="fill-transparent group-hover:fill-gray-100 dark:group-hover:fill-gray-700/50" />
            @if ($dot['bad'])
                <circle cx="{{ $dot['x'] }}" cy="{{ $dot['y'] }}" r="3" class="fill-amber-500" pointer-events="none" />
            @endif
        </g>
    @endforeach
</svg>
