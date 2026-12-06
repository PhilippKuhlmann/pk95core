@php
    use App\Modules\Proxy\AccessLog;
    use App\Modules\Proxy\Fmt;
    use App\Modules\Proxy\Overview;
    $input = 'w-full rounded-lg border-gray-300 bg-white py-2 text-sm disabled:cursor-not-allowed disabled:opacity-60 dark:border-gray-700 dark:bg-gray-800 dark:text-gray-300';
    $chip = 'rounded-full border border-gray-200 bg-gray-50 px-2.5 py-1 text-xs text-gray-700 hover:border-rose-300 hover:bg-rose-50 focus:outline-hidden focus-visible:ring-2 focus-visible:ring-cerulean-500 dark:border-gray-700 dark:bg-gray-900 dark:text-gray-200 dark:hover:border-rose-800 dark:hover:bg-rose-950';
    $fieldLabel = 'mb-1 block text-xs font-medium text-gray-600 dark:text-gray-300';
    // shown columns in their fixed order; the "first line" ones stay in the row on small screens, the others move to a second line
    $shown = array_values(array_filter(array_keys(AccessLog::COLUMNS), fn ($k) => in_array($k, $columns, true)));
    $primary = array_values(array_filter($shown, fn ($k) => AccessLog::COLUMNS[$k][2])) ?: [$shown[0]];
    $secondary = array_values(array_diff($shown, $primary));
    $right = ['bytes', 'bytes_in', 'duration'];
    $hint = fn (string $list, string $key) => isset($counts[$list][$key]) ? Fmt::num($counts[$list][$key]) : null;
    // the active filters as chips: key => text
    $chips = array_filter([
        'host' => $host !== '' ? 'Host: '.$host : null,
        'status' => $status !== '' ? 'Status: '.($statuses[$status] ?? $status) : null,
        'proto' => $proto !== '' ? $proto : null,
        'country' => $country !== '' ? trim(Fmt::flag($country).' Land: '.Fmt::country($country)) : null,
        'ip' => trim($ip) !== '' ? 'IP: '.trim($ip) : null,
        'client' => $clientFilter && $client !== '' ? 'Nur Client: '.$client : null,
        'q' => $q !== '' ? 'Pfad enthält: '.$q : null,
        'path' => $path !== '' ? 'Pfad: '.$path : null,
        'referer' => $referer !== '' ? 'Verweis: '.$referer : null,
        'hideBots' => $hideBots ? 'Ohne Bots' : null,
        'range' => $range !== '' ? 'Letzte '.Overview::RANGES[$range] : null,
        'from' => $from !== '' ? 'Seit '.Fmt::at((int) $from)->format('d.m., H:i') : null,
        'day' => $day !== '' ? 'Tag: '.\App\Modules\Proxy\Daily::weekday($day).' '.\App\Modules\Proxy\Daily::label($day) : null,
    ]);
@endphp

<div @if ($live) wire:poll.2s @endif>
    <x-page-header title="Zugriffe">
        <div class="flex items-center gap-2">
            {{-- column choice, per user (users.preferences) --}}
            <div class="relative" x-data="{ open: false }" x-on:click.outside="open = false" x-on:keydown.escape="open = false; $refs.columnsButton.focus()">
                <button type="button" x-ref="columnsButton" x-on:click="open = ! open" :aria-expanded="open.toString()" aria-controls="log-columns" data-columns-button
                    class="inline-flex items-center gap-2 rounded-lg border border-gray-200 bg-white px-3 py-1.5 text-sm text-gray-700 hover:bg-gray-50 focus:outline-hidden focus-visible:ring-2 focus-visible:ring-cerulean-500 dark:border-gray-700 dark:bg-gray-800 dark:text-gray-200 dark:hover:bg-gray-700">
                    <x-icon name="list" class="h-4 w-4" />Spalten
                </button>
                <div id="log-columns" x-show="open" x-cloak x-transition.opacity.duration.100ms role="group" aria-label="Spalten der Tabelle" data-columns
                    class="absolute right-0 z-30 mt-1 w-60 rounded-lg border border-gray-200 bg-white p-2 text-sm shadow-xl dark:border-gray-700 dark:bg-gray-800">
                    @foreach (AccessLog::COLUMNS as $key => [$label])
                        <label class="flex cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 hover:bg-gray-50 dark:hover:bg-gray-700/60" wire:key="col-{{ $key }}">
                            <input type="checkbox" wire:click="toggleColumn('{{ $key }}')" @checked(in_array($key, $columns, true)) data-column="{{ $key }}"
                                class="rounded border-gray-300 text-cerulean-600 focus:ring-cerulean-500 dark:border-gray-600 dark:bg-gray-900">
                            <span class="text-gray-800 dark:text-gray-100">{{ $label }}</span>
                        </label>
                    @endforeach
                    <div class="mt-1 border-t border-gray-100 pt-1 dark:border-gray-700">
                        <button type="button" wire:click="resetColumns" data-columns-reset
                            class="w-full rounded-md px-2 py-1.5 text-left text-cerulean-700 hover:bg-gray-50 focus:outline-hidden focus-visible:ring-2 focus-visible:ring-cerulean-500 dark:text-cerulean-300 dark:hover:bg-gray-700/60">Standard wiederherstellen</button>
                    </div>
                </div>
            </div>
            <button type="button" wire:click="toggleLive" aria-pressed="{{ $live ? 'true' : 'false' }}"
                class="inline-flex items-center gap-2 rounded-lg border border-gray-200 bg-white px-3 py-1.5 text-sm text-gray-700 hover:bg-gray-50 dark:border-gray-700 dark:bg-gray-800 dark:text-gray-200 dark:hover:bg-gray-700">
                <span @class(['h-2 w-2 rounded-full', Fmt::dot($live ? 'good' : 'none'), 'animate-pulse' => $live])></span>{{ $live ? 'Live' : 'Angehalten' }}
            </button>
        </div>
    </x-page-header>

    {{-- the filters: always open from md on, below that a "Filter (n)" button opens them --}}
    <div class="mx-3 mt-2" x-data="{ open: false }">
        <button type="button" x-on:click="open = ! open" :aria-expanded="open.toString()" aria-controls="log-filters" data-filters-toggle
            class="inline-flex items-center gap-2 rounded-lg border border-gray-200 bg-white px-3 py-1.5 text-sm text-gray-700 hover:bg-gray-50 focus:outline-hidden focus-visible:ring-2 focus-visible:ring-cerulean-500 md:hidden dark:border-gray-700 dark:bg-gray-800 dark:text-gray-200">
            <x-icon name="search" class="h-4 w-4" />Filter{{ $activeFilters ? ' ('.$activeFilters.')' : '' }}
            <x-icon name="chevron-down" class="h-4 w-4 text-gray-400 transition-transform" ::class="open && 'rotate-180'" sw="2" />
        </button>
        <div id="log-filters" :class="{ 'max-md:hidden': ! open }" class="max-md:mt-2 max-md:hidden" data-filters>
            <div class="grid grid-cols-1 gap-x-3 gap-y-2 sm:grid-cols-2 md:grid-cols-3 xl:grid-cols-4">
                <div class="sm:col-span-2">
                    <span class="{{ $fieldLabel }}">Zeitraum</span>
                    <div class="flex flex-wrap items-center gap-2">
                        <x-segments :options="['all' => 'Alle'] + Overview::RANGES" :active="$range !== '' ? $range : ($day === '' && $from === '' ? 'all' : null)" action="setRange" label="Zeitraum" size="xs" />
                        <input type="date" wire:model.live="day" aria-label="Tag" data-day-input class="rounded-lg border-gray-300 bg-white py-1 text-sm dark:border-gray-700 dark:bg-gray-800 dark:text-gray-300">
                    </div>
                </div>
                <div>
                    <span class="{{ $fieldLabel }}">Host</span>
                    <x-input.combobox wire:model.live="host" label="Host" :options="array_map(fn ($d) => ['value' => $d, 'label' => $d, 'hint' => $hint('hosts', $d)], $domains)" placeholder="Alle Hosts" reset="Alle Hosts" :search="true" />
                </div>
                <div>
                    <span class="{{ $fieldLabel }}">Status</span>
                    <x-input.combobox wire:model.live="status" label="Status" :options="collect(array_diff_key($statuses, ['' => true]))->map(fn ($l, $k) => ['value' => $k, 'label' => $l, 'hint' => $hint('statuses', (string) $k)])->values()->all()" placeholder="Alle Status" reset="Alle Status" />
                </div>
                <div>
                    <span class="{{ $fieldLabel }}">HTTP-Version</span>
                    @if ($exactSupported)
                        <x-input.combobox wire:model.live="proto" label="HTTP-Version" :options="array_map(fn ($p) => ['value' => $p, 'label' => $p, 'hint' => $hint('protos', $p)], $protos)" placeholder="Alle Versionen" reset="Alle Versionen" :search="false" />
                    @else
                        <input type="text" disabled placeholder="Alle Versionen" aria-label="HTTP-Version" data-proto-disabled class="{{ $input }}" data-tip="Braucht PK95 Proxy {{ AccessLog::EXACT_FILTERS }}">
                    @endif
                </div>
                <div>
                    <label for="log-country" class="{{ $fieldLabel }}">Land</label>
                    <input id="log-country" type="search" list="log-countries" wire:model.live.debounce.400ms="country" placeholder="z. B. DE" autocomplete="off" class="{{ $input }}">
                    <datalist id="log-countries">
                        @foreach ($suggest['countries'] ?? [] as $it)<option value="{{ $it['key'] }}">{{ Fmt::country($it['key']) }} · {{ Fmt::num($it['count']) }}</option>@endforeach
                    </datalist>
                </div>
                <div>
                    <label for="log-ip" class="{{ $fieldLabel }}">IP-Adresse</label>
                    <input id="log-ip" type="search" list="log-ips" wire:model.live.debounce.300ms="ip" placeholder="IP-Adresse" autocomplete="off" class="{{ $input }} font-mono">
                    <datalist id="log-ips">
                        @foreach ($suggest['ips'] ?? [] as $it)<option value="{{ $it['key'] }}">{{ Fmt::num($it['count']) }}</option>@endforeach
                    </datalist>
                </div>
                @if ($clientFilter)
                    <div>
                        <span class="{{ $fieldLabel }}">Client</span>
                        <x-input.combobox wire:model.live="client" label="Nur Client" :options="array_map(fn ($o) => ['label' => $o['value']] + $o, array_values(array_filter($clientOptions, fn ($o) => ! in_array($o['value'], $hidden, true))))"
                            placeholder="Alle Clients" reset="Alle Clients" :search="true" />
                    </div>
                    <div>
                        <span class="{{ $fieldLabel }}">Clients ausblenden</span>
                        {{-- multi-select: checking a client hides it (wire:model.live="hidden" → updatedHidden) --}}
                        <x-input.combobox wire:model.live="hidden" label="Clients ausblenden" :options="$clientOptions" :multiple="true" :search="true"
                            placeholder="Clients ausblenden …" reset="Alle zeigen" many="Clients ausgeblendet" data-client-hide />
                    </div>
                @else
                    <div class="flex items-end">
                        <span class="text-xs text-gray-500 dark:text-gray-400" data-tip="Die installierte Version von PK95 Proxy kann noch nicht nach Client filtern." data-client-filter-missing>
                            Clients ausblenden: braucht PK95 Proxy {{ AccessLog::CLIENT_FILTER }}
                        </span>
                    </div>
                @endif
                <div class="sm:col-span-2 md:col-span-1">
                    <div class="mb-1 flex items-center justify-between gap-2">
                        <label for="log-path" class="text-xs font-medium text-gray-600 dark:text-gray-300">Pfad</label>
                        <label class="flex items-center gap-1.5 text-xs text-gray-600 dark:text-gray-300" @if (! $exactSupported) data-tip="Braucht PK95 Proxy {{ AccessLog::EXACT_FILTERS }}" @endif>
                            <input type="checkbox" @checked($pathExact) @disabled(! $exactSupported) wire:click="setPathExact({{ $pathExact ? 'false' : 'true' }})" data-path-exact
                                class="rounded border-gray-300 text-cerulean-600 focus:ring-cerulean-500 disabled:opacity-50 dark:border-gray-600 dark:bg-gray-900">exakt
                        </label>
                    </div>
                    @if ($pathExact)
                        <input id="log-path" type="search" list="log-paths" wire:model.live.debounce.400ms="path" wire:key="path-exact" placeholder="Pfad genau, z. B. /login" autocomplete="off" class="{{ $input }} font-mono" @disabled(! $exactSupported)>
                    @else
                        <input id="log-path" type="search" list="log-paths" wire:model.live.debounce.300ms="q" wire:key="path-q" placeholder="Pfad enthält …" autocomplete="off" class="{{ $input }} font-mono">
                    @endif
                    <datalist id="log-paths">
                        @foreach ($suggest['paths'] ?? [] as $it)<option value="{{ $it['key'] }}">{{ Fmt::num($it['count']) }}</option>@endforeach
                    </datalist>
                </div>
                <div class="sm:col-span-2 md:col-span-1">
                    <label for="log-referer" class="{{ $fieldLabel }}">Verweis (genau)</label>
                    <input id="log-referer" type="search" list="log-referers" wire:model.live.debounce.400ms="referer" placeholder="https://…" autocomplete="off" class="{{ $input }}"
                        @disabled(! $exactSupported) @if (! $exactSupported) data-tip="Braucht PK95 Proxy {{ AccessLog::EXACT_FILTERS }}" @endif>
                    <datalist id="log-referers">
                        @foreach ($suggest['referers'] ?? [] as $it)<option value="{{ $it['key'] }}">{{ Fmt::num($it['count']) }}</option>@endforeach
                    </datalist>
                </div>
                <div class="flex items-end pb-2">
                    <x-input.checkbox label="Bots ausblenden" wire:model.live="hideBots" />
                </div>
            </div>
            @unless ($exactSupported)
                <p class="mt-2 text-xs text-gray-500 dark:text-gray-400" data-exact-missing>HTTP-Version, exakter Pfad und Verweis brauchen PK95 Proxy {{ AccessLog::EXACT_FILTERS }}.</p>
            @endunless
        </div>
    </div>

    {{-- the active filters, each removable --}}
    @if ($chips || $dayUnsupported || $exactUnsupported)
        <div class="mx-3 mt-2 flex flex-wrap items-center gap-2" data-filter-chips>
            @foreach ($chips as $key => $text)
                <button type="button" wire:click="clearFilter('{{ $key }}')" wire:key="chip-{{ $key }}" data-tip="Filter entfernen" aria-label="Filter {{ $text }} entfernen"
                    data-filter-chip="{{ $key }}" @if ($key === 'day') data-day-filter @endif class="{{ $chip }} max-w-80 truncate">{{ $text }} ×</button>
            @endforeach
            @if (count($chips) > 1)
                <button type="button" wire:click="clearAllFilters" data-clear-filters class="text-xs text-cerulean-700 underline hover:no-underline dark:text-cerulean-300">Alle entfernen</button>
            @endif
            @if ($dayUnsupported)
                <span class="text-xs text-amber-700 dark:text-amber-300" data-day-unsupported>Tagesfilter braucht PK95 Proxy {{ AccessLog::DAY_FILTER }}, gezeigt werden alle Tage.</span>
            @endif
            @if ($exactUnsupported)
                <span class="text-xs text-amber-700 dark:text-amber-300" data-exact-unsupported>Dieser Filter braucht PK95 Proxy {{ AccessLog::EXACT_FILTERS }}, gezeigt werden alle Zugriffe.</span>
            @endif
        </div>
    @endif

    @if ($clientFilter && $hidden)
        <div class="mx-3 mt-2 flex flex-wrap items-center gap-2 text-xs" data-client-chips>
            <span class="text-gray-600 dark:text-gray-300">{{ count($hidden) === 1 ? '1 Client ausgeblendet' : count($hidden).' Clients ausgeblendet' }}:</span>
            @foreach ($hidden as $name)
                <button type="button" wire:click="showClient({{ Js::from($name) }})" data-tip="Wieder zeigen" wire:key="hidden-{{ md5($name) }}"
                    class="max-w-56 truncate rounded-full border border-gray-200 bg-gray-50 px-2.5 py-1 text-gray-700 hover:border-rose-300 hover:bg-rose-50 dark:border-gray-700 dark:bg-gray-900 dark:text-gray-200 dark:hover:border-rose-800 dark:hover:bg-rose-950">
                    {{ $name }} ×
                </button>
            @endforeach
            <button type="button" wire:click="showAllClients" class="text-cerulean-700 underline hover:no-underline dark:text-cerulean-300">Alle zeigen</button>
        </div>
    @elseif (! $clientFilter && $hidden)
        <p class="mx-3 mt-2 text-xs text-amber-800 dark:text-amber-200" data-client-filter-inactive>
            {{ count($hidden) === 1 ? '1 ausgeblendeter Client wirkt' : count($hidden).' ausgeblendete Clients wirken' }} erst mit PK95 Proxy {{ AccessLog::CLIENT_FILTER }}, bis dahin sind alle Zugriffe zu sehen.
        </p>
    @endif

    {{-- dims while a filter or "Ältere laden" loads (not on the live poll) --}}
    <x-loading-area target="host, status, proto, country, ip, q, path, referer, day, hideBots, hidden, client, setRange, setPathExact, clearDay, clearCountry, clearFilter, clearAllFilters, filterBy, hideClient, showClient, showAllClients, onlyClient, clearClient, older">
    @if ($loadError)
        <x-callout title="Zugriffe konnten nicht geladen werden" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @endif

    @if (! $rows && ! $loadError)
        <x-panel class="m-3" polster="weit">
            <div class="text-center">
                <div class="font-DINPro-bold text-gray-900 dark:text-gray-100">Keine passenden Zugriffe</div>
                <p class="mt-2 text-sm text-gray-500">{{ $chips ? 'Entferne einen Filter oder wähle einen längeren Zeitraum.' : 'Hier erscheinen Anfragen, sobald sie über den Proxy laufen.' }}</p>
            </div>
        </x-panel>
    @elseif ($rows)
        {{-- from md on all chosen columns side by side (the panel scrolls if they do not fit); below md the first ones, the rest in a second line --}}
        <x-panel class="m-3 md:overflow-x-auto" polster="keins">
            <table class="w-full text-left text-xs" data-log-table>
                <thead class="border-b border-gray-200 uppercase tracking-wide text-gray-500 dark:border-gray-700 dark:text-gray-400">
                    <tr>
                        @foreach ($shown as $key)
                            <th @class(['px-3 py-2 whitespace-nowrap', 'text-right' => in_array($key, $right, true), 'max-md:hidden' => ! in_array($key, $primary, true)]) data-col="{{ $key }}">{{ AccessLog::COLUMNS[$key][0] }}</th>
                        @endforeach
                    </tr>
                </thead>
                <tbody>
                    @foreach ($rows as $r)
                        @php
                            $isOpen = in_array($r['id'], $open, true);
                            $rowClass = ['cursor-pointer hover:bg-gray-50 dark:hover:bg-gray-700/50', 'bg-cerulean-50/60 dark:bg-cerulean-900/20' => $fresh && $r['id'] > $fresh];
                            $isBot = (bool) ($r['is_bot'] ?? false);
                            $page = $r['is_page'] ?? null;
                        @endphp
                        <tr wire:key="req-{{ $r['id'] }}" wire:click="toggle({{ $r['id'] }})" tabindex="0" aria-expanded="{{ $isOpen ? 'true' : 'false' }}"
                            x-on:keydown.enter.prevent="$wire.toggle({{ $r['id'] }})" x-on:keydown.space.prevent="$wire.toggle({{ $r['id'] }})"
                            @class(array_merge($rowClass, ['border-t border-gray-100 dark:border-gray-700']))>
                            @foreach ($shown as $key)
                                @php $mobileHidden = ! in_array($key, $primary, true); @endphp
                                @switch($key)
                                    @case('time')
                                        <td @class(['whitespace-nowrap px-3 py-1.5 tabular-nums', 'max-md:hidden' => $mobileHidden])>{{ Fmt::stamp($r['ts']) }}</td>
                                        @break
                                    @case('status')
                                        <td @class(['whitespace-nowrap px-3 py-1.5 font-medium '.Fmt::statusTone($r['status']), 'max-md:hidden' => $mobileHidden])>{{ $r['status'] ?: '–' }}</td>
                                        @break
                                    @case('method')
                                        <td @class(['px-3 py-1.5', 'max-md:hidden' => $mobileHidden])>{{ $r['method'] }}</td>
                                        @break
                                    @case('host')
                                        <td @class(['max-w-48 truncate px-3 py-1.5', 'max-md:hidden' => $mobileHidden]) data-tip="{{ $r['host'] }}">{{ $r['host'] ?: '–' }}</td>
                                        @break
                                    @case('path')
                                        {{-- below md the path takes the rest of the row and is cut (max-w-0 + w-full) --}}
                                        <td @class(['max-w-md truncate px-3 py-1.5 font-mono max-md:w-full max-md:max-w-0', 'max-md:hidden' => $mobileHidden]) data-tip="{{ $r['path'] }}">{{ $r['path'] }}</td>
                                        @break
                                    @case('proto')
                                        <td @class(['whitespace-nowrap px-3 py-1.5', 'max-md:hidden' => $mobileHidden])>{{ $r['proto'] ?? '–' }}</td>
                                        @break
                                    @case('ip')
                                        <td @class(['whitespace-nowrap px-3 py-1.5 font-mono', 'max-md:hidden' => $mobileHidden])><span data-tip="{{ $r['country'] ? Fmt::country($r['country']) : '' }}">{{ Fmt::flag($r['country']) }} {{ $r['ip'] }}
                                            @if ($r['country'] && $r['country'] !== 'LAN' && ! in_array('country', $shown, true))<span class="text-gray-500 dark:text-gray-400">{{ $r['country'] }}</span>@endif</span></td>
                                        @break
                                    @case('country')
                                        <td @class(['whitespace-nowrap px-3 py-1.5', 'max-md:hidden' => $mobileHidden])>{{ $r['country'] ? Fmt::flag($r['country']).' '.Fmt::country($r['country']) : '–' }}</td>
                                        @break
                                    @case('client')
                                        <td @class(['group/client max-w-56 px-3 py-1.5', 'max-md:hidden' => $mobileHidden]) data-tip="{{ $r['client'] }}">
                                            <span class="flex items-center gap-1">
                                                <span class="truncate">{{ $r['client'] }}</span>
                                                @if ($isBot && ! in_array('bot', $shown, true))<span class="shrink-0 rounded bg-gray-100 px-1 py-0.5 text-[10px] text-gray-600 dark:bg-gray-700 dark:text-gray-300">Bot</span>@endif
                                                @if ($clientFilter && $r['client'] !== '')
                                                    {{-- quick action: hide this client (visible on hover/focus) --}}
                                                    <button type="button" wire:click.stop="hideClient({{ Js::from($r['client']) }})" data-tip="Client „{{ $r['client'] }}“ ausblenden" aria-label="Client {{ $r['client'] }} ausblenden"
                                                        class="shrink-0 rounded p-0.5 text-gray-400 opacity-0 hover:bg-gray-100 hover:text-gray-700 focus:opacity-100 group-hover/client:opacity-100 dark:hover:bg-gray-700 dark:hover:text-gray-200">
                                                        <x-icon name="eye-off" class="h-3.5 w-3.5" />
                                                    </button>
                                                @endif
                                            </span>
                                        </td>
                                        @break
                                    @case('bot')
                                        <td @class(['whitespace-nowrap px-3 py-1.5', 'max-md:hidden' => $mobileHidden])>{{ $isBot ? 'Bot' : '–' }}</td>
                                        @break
                                    @case('ua')
                                        <td @class(['max-w-xs truncate px-3 py-1.5', 'max-md:hidden' => $mobileHidden]) data-tip="{{ $r['ua'] ?? '' }}">{{ ($r['ua'] ?? '') ?: '–' }}</td>
                                        @break
                                    @case('referer')
                                        <td @class(['max-w-xs truncate px-3 py-1.5', 'max-md:hidden' => $mobileHidden]) data-tip="{{ $r['referer'] ?? '' }}">{{ ($r['referer'] ?? '') ?: '–' }}</td>
                                        @break
                                    @case('bytes')
                                        <td @class(['whitespace-nowrap px-3 py-1.5 text-right tabular-nums', 'max-md:hidden' => $mobileHidden])>{{ Fmt::bytes($r['bytes']) }}</td>
                                        @break
                                    @case('bytes_in')
                                        <td @class(['whitespace-nowrap px-3 py-1.5 text-right tabular-nums', 'max-md:hidden' => $mobileHidden])>{{ Fmt::bytes($r['bytes_in'] ?? 0) }}</td>
                                        @break
                                    @case('duration')
                                        <td @class(['whitespace-nowrap px-3 py-1.5 text-right tabular-nums', 'max-md:hidden' => $mobileHidden])>{{ Fmt::ms($r['duration_ms']) }}</td>
                                        @break
                                    @case('page')
                                        <td @class(['whitespace-nowrap px-3 py-1.5', 'max-md:hidden' => $mobileHidden])>{{ $page === null ? '–' : ($page ? 'Ja' : 'Nein') }}</td>
                                        @break
                                @endswitch
                            @endforeach
                        </tr>
                        @if ($secondary)
                            {{-- small screens: the other chosen columns as a second line of the entry --}}
                            <tr wire:key="req-m-{{ $r['id'] }}" wire:click="toggle({{ $r['id'] }})" @class(array_merge($rowClass, ['md:hidden'])) data-second-line>
                                <td colspan="{{ count($primary) }}" class="px-3 pb-1.5 pt-0">
                                    <div class="flex flex-wrap gap-x-3 gap-y-0.5 text-[11px] text-gray-600 dark:text-gray-300">
                                        @foreach ($secondary as $key)
                                            @php
                                                $value = match ($key) {
                                                    'method' => $r['method'], 'host' => $r['host'] ?: '–', 'proto' => $r['proto'] ?? '–',
                                                    'ip' => trim(Fmt::flag($r['country']).' '.$r['ip']), 'country' => $r['country'] ? Fmt::country($r['country']) : '–',
                                                    'client' => ($r['client'] ?: '–').($isBot && ! in_array('bot', $shown, true) ? ' (Bot)' : ''), 'bot' => $isBot ? 'Ja' : 'Nein',
                                                    'ua' => ($r['ua'] ?? '') ?: '–', 'referer' => ($r['referer'] ?? '') ?: '–',
                                                    'bytes' => Fmt::bytes($r['bytes']), 'bytes_in' => Fmt::bytes($r['bytes_in'] ?? 0), 'duration' => Fmt::ms($r['duration_ms']),
                                                    'page' => $page === null ? '–' : ($page ? 'Ja' : 'Nein'),
                                                    'time' => Fmt::stamp($r['ts']), 'status' => (string) ($r['status'] ?: '–'), 'path' => $r['path'],
                                                };
                                            @endphp
                                            <span class="min-w-0 max-w-full break-all"><span class="text-gray-400 dark:text-gray-500">{{ AccessLog::COLUMNS[$key][0] }}</span> {{ $value }}</span>
                                        @endforeach
                                    </div>
                                </td>
                            </tr>
                        @endif
                        @if ($isOpen)
                            <tr wire:key="req-d-{{ $r['id'] }}" class="bg-gray-50 dark:bg-gray-900/40">
                                <td colspan="{{ count($shown) }}" class="px-3 py-3">
                                    <dl class="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1">
                                        <dt class="text-gray-500">Pfad</dt><dd class="break-all font-mono">{{ $r['path'] }}</dd>
                                        <dt class="text-gray-500">Protokoll</dt><dd>{{ $r['proto'] }}</dd>
                                        <dt class="text-gray-500">Download</dt><dd>{{ Fmt::bytes($r['bytes']) }}</dd>
                                        <dt class="text-gray-500">Upload</dt><dd>{{ Fmt::bytes($r['bytes_in']) }}</dd>
                                        <dt class="text-gray-500">Land</dt><dd>{{ Fmt::flag($r['country']) }} {{ Fmt::country($r['country']) }}</dd>
                                        <dt class="text-gray-500">Client</dt><dd>{{ $r['client'] ?: '–' }}{{ $isBot ? ' (Bot)' : '' }}</dd>
                                        <dt class="text-gray-500">User-Agent</dt><dd class="break-all">{{ $r['ua'] ?: '–' }}</dd>
                                        <dt class="text-gray-500">Verweis</dt><dd class="break-all">{{ $r['referer'] ?: '–' }}</dd>
                                    </dl>
                                    <div class="mt-2 flex flex-wrap gap-2">
                                        <x-input.button type="button" size="sm" color="gray" wire:click.stop="filterBy('ip', {{ Js::from($r['ip']) }})">Nur diese IP-Adresse</x-input.button>
                                        @if ($r['host'])
                                            <x-input.button type="button" size="sm" color="gray" wire:click.stop="filterBy('host', {{ Js::from($r['host']) }})">Nur dieser Host</x-input.button>
                                        @endif
                                        @if ($clientFilter && $r['client'] !== '')
                                            <x-input.button type="button" size="sm" color="gray" wire:click.stop="onlyClient({{ Js::from($r['client']) }})">Nur dieser Client</x-input.button>
                                            <x-input.button type="button" size="sm" color="gray" wire:click.stop="hideClient({{ Js::from($r['client']) }})">
                                                <x-icon name="eye-off" class="h-3.5 w-3.5" />Client „{{ $r['client'] }}“ ausblenden
                                            </x-input.button>
                                        @endif
                                    </div>
                                </td>
                            </tr>
                        @endif
                    @endforeach
                </tbody>
            </table>
            @if ($more)
                <div class="border-t border-gray-100 p-3 text-center dark:border-gray-700">
                    <x-input.button type="button" size="sm" color="gray" wire:click="older" loading="older">Ältere laden</x-input.button>
                </div>
            @endif
        </x-panel>
    @endif
    </x-loading-area>
</div>
