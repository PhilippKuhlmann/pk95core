{{-- Top list of the PK95 Proxy overview: name (optionally linked), count and a bar.
     $items: [{key, count}], $topLabel/$topHref: optional closures, $topUnknown: configured hostnames.
     A linked entry is one link over the whole row (name, count and bar) to the filtered requests:
     hover and keyboard focus mark it, a "›" appears. Own names: @include shares the variables of
     the including view. --}}
@php
    $max = collect($items)->max('count') ?: 0;
    $topLabel = $topLabel ?? fn ($k) => $k;
    $topHref = $topHref ?? null;
    $topUnknown = $topUnknown ?? null;
@endphp
<x-panel class="m-3">
    <div class="font-DINPro-bold text-gray-900 dark:text-gray-100">{{ $title }}</div>
    @if (! $items)
        <p class="mt-2 text-sm text-gray-500">Keine Daten</p>
    @else
        <ol class="mt-2 flex flex-col gap-0.5 text-sm">
            @foreach ($items as $it)
                @php
                    $url = $topHref && $it['key'] !== '' ? $topHref($it['key']) : null;
                    $tag = $url ? 'a' : 'div';
                @endphp
                <li>
                    <{{ $tag }} @if ($url) href="{{ $url }}" wire:navigate data-top-link @endif
                        @class(['-mx-2 block rounded-md px-2 py-1',
                            'group transition-colors hover:bg-cerulean-50 focus:outline-hidden focus-visible:ring-2 focus-visible:ring-cerulean-500 dark:hover:bg-gray-700/60' => $url])>
                        <div class="flex items-baseline justify-between gap-3">
                            <div class="flex min-w-0 items-center gap-2">
                                <span data-tip="{{ $it['key'] }}" @class(['truncate', 'text-cerulean-700 group-hover:underline group-focus-visible:underline dark:text-cerulean-300' => $url])>{{ $topLabel($it['key']) }}</span>
                                @if ($topUnknown && $it['key'] !== '' && ! in_array($it['key'], $topUnknown, true))
                                    <span class="shrink-0 rounded bg-gray-100 px-1.5 py-0.5 text-xs text-gray-600 dark:bg-gray-700 dark:text-gray-300" data-tip="Dieser Hostname ist nicht eingerichtet. Solche Anfragen erhalten eine 404.">unbekannt<span class="sr-only">: Dieser Hostname ist nicht eingerichtet. Solche Anfragen erhalten eine 404.</span></span>
                                @endif
                            </div>
                            <span class="flex shrink-0 items-baseline gap-1 tabular-nums text-gray-500">
                                {{ \App\Modules\Proxy\Fmt::num($it['count']) }}
                                @if ($url)
                                    <span aria-hidden="true" class="text-cerulean-600 opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100 dark:text-cerulean-300">›</span>
                                    <span class="sr-only">, Zugriffe anzeigen</span>
                                @endif
                            </span>
                        </div>
                        <div class="mt-1 h-1.5 rounded-full bg-gray-100 dark:bg-gray-700"><div class="h-1.5 rounded-full bg-cerulean-500" style="width: {{ $max ? round($it['count'] / $max * 100, 1) : 0 }}%"></div></div>
                    </{{ $tag }}>
                </li>
            @endforeach
        </ol>
    @endif
</x-panel>
