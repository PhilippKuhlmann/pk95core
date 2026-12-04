@php
    use App\Modules\Dyndns\Overview;
    $badge = 'inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium';
    $label = 'text-xs uppercase tracking-wide text-gray-500 dark:text-gray-400';
    $ip = (array) ($status['ip'] ?? []);
    $counts = (array) ($status['entries'] ?? []);
    $scheduler = (array) ($status['scheduler'] ?? []);
    $warnings = array_values(array_filter((array) ($status['warnings'] ?? []), 'is_array'));
    // where a warning is dealt with
    $warningPage = ['auth_failed' => 'accounts', 'blocked' => 'entries', 'retrying' => 'entries', 'detection_failed' => 'settings',
        'sources_disagree' => 'settings', 'no_ipv6' => 'settings'];
    $entryLink = fn (string $state) => route('apps.page', [$installedApp, 'entries']).($state !== '' ? '?state='.$state : '');
@endphp

<div wire:poll.30s>
    <x-page-header title="Übersicht">
        <x-slot:sub>Die öffentlichen Adressen dieses Anschlusses und der Stand der DynDNS-Einträge.</x-slot:sub>
        @if ($status)
            <x-input.button type="button" color="gray" wire:click="detect" loading="detect"><x-icon name="refresh" class="h-4 w-4" />Adressen jetzt ermitteln</x-input.button>
        @endif
    </x-page-header>

    @if ($loadError)
        <x-callout title="PK95 DynDNS antwortet nicht" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @elseif ($status)
        @if (($scheduler['state'] ?? '') === 'paused')
            <x-callout title="Prüfung angehalten" ton="gelb" class="m-3" data-scheduler-paused>Gerade läuft eine Sicherung. Danach prüft PK95 DynDNS wieder wie gewohnt.</x-callout>
        @endif

        @if ($warnings)
            <x-panel class="m-3" polster="eng" data-warnings>
                <ul class="space-y-2">
                    @foreach ($warnings as $w)
                        @php $critical = ($w['level'] ?? '') === 'critical'; $page = $warningPage[$w['code'] ?? ''] ?? null; @endphp
                        <li class="flex flex-wrap items-start gap-x-2 gap-y-1 text-sm" data-warning="{{ $w['code'] ?? '' }}">
                            <x-icon name="warn" @class(['mt-0.5 h-4 w-4 shrink-0', 'text-rose-600 dark:text-rose-400' => $critical, 'text-amber-600 dark:text-amber-400' => ! $critical]) sw="2" />
                            <span class="min-w-0 flex-1 basis-56 text-gray-800 dark:text-gray-200">{{ $w['message'] ?? $w['code'] ?? '' }}</span>
                            @if ($page)
                                <a href="{{ route('apps.page', [$installedApp, $page]) }}" wire:navigate class="ml-6 shrink-0 text-sm font-medium text-cerulean-700 hover:underline sm:ml-0 dark:text-cerulean-300">{{ ['accounts' => 'Zu den Konten', 'entries' => 'Zu den Einträgen', 'settings' => 'Zu den Einstellungen'][$page] }}</a>
                            @endif
                        </li>
                    @endforeach
                </ul>
            </x-panel>
        @endif

        <x-loading-area target="detect, closeDetect">
            <div class="m-3 grid grid-cols-1 gap-3 md:grid-cols-3">
                @foreach (['ipv4' => 'Öffentliche IPv4', 'ipv6' => 'IPv6'] as $family => $title)
                    @php
                        $f = (array) ($ip[$family] ?? []);
                        [$stateLabel, $stateTone] = Overview::badge(Overview::IP_STATES, (string) ($f['state'] ?? ''));
                    @endphp
                    <x-panel data-ip="{{ $family }}">
                        <div class="flex items-start justify-between gap-2">
                            <span class="{{ $label }}">{{ $title }}</span>
                            <span class="{{ $badge }} {{ $stateTone }}" data-ip-state="{{ $f['state'] ?? '' }}">{{ $stateLabel }}</span>
                        </div>
                        @if (($f['address'] ?? '') !== '')
                            <x-copy :value="$f['address']" class="mt-2 font-mono text-lg font-medium break-all text-gray-900 dark:text-gray-100" />
                        @else
                            <p class="mt-2 text-lg text-gray-400 dark:text-gray-500">–</p>
                        @endif
                        @if ($family === 'ipv6' && ($f['prefix'] ?? '') !== '')
                            <p class="mt-1 text-sm text-gray-700 dark:text-gray-200">Präfix <span class="font-mono" data-prefix>{{ $f['prefix'] }}</span></p>
                        @endif
                        <dl class="mt-2 space-y-0.5 text-xs text-gray-500 dark:text-gray-400">
                            @if (($f['source'] ?? '') !== '')<div>Quelle: {{ Overview::source((string) $f['source']) }}</div>@endif
                            @if ($f['since'] ?? 0)<div data-tip="{{ Overview::when($f['since']) }}">Unverändert seit {{ Overview::ago($f['since']) }}</div>@endif
                        </dl>
                        @if (($f['error'] ?? '') !== '')
                            <p class="mt-2 text-xs text-amber-800 dark:text-amber-300">{{ $f['error'] }}</p>
                        @endif
                    </x-panel>
                @endforeach

                <x-panel data-entry-counts>
                    <div class="flex items-start justify-between gap-2">
                        <span class="{{ $label }}">Einträge</span>
                        <a href="{{ $entryLink('') }}" wire:navigate class="text-xs font-medium text-cerulean-700 hover:underline dark:text-cerulean-300">Alle</a>
                    </div>
                    <p class="mt-2 text-lg font-DINPro-bold text-gray-900 dark:text-gray-100">{{ (int) ($counts['ok'] ?? 0) }} <span class="text-sm font-normal text-gray-500 dark:text-gray-400">von {{ (int) ($counts['total'] ?? 0) }} aktuell</span></p>
                    <ul class="mt-2 flex flex-wrap gap-1.5">
                        @foreach (['pending', 'retrying', 'blocked', 'disabled'] as $s)
                            @if ((int) ($counts[$s] ?? 0) > 0)
                                @php [$l, $tone] = Overview::badge(Overview::ENTRY_STATES, $s); @endphp
                                <li><a href="{{ $entryLink($s) }}" wire:navigate class="{{ $badge }} {{ $tone }} hover:underline" data-count="{{ $s }}">{{ (int) $counts[$s] }} {{ $l }}</a></li>
                            @endif
                        @endforeach
                    </ul>
                    <dl class="mt-2 space-y-0.5 text-xs text-gray-500 dark:text-gray-400">
                        <div>Zuletzt geprüft: {{ Overview::ago($scheduler['last_check_at'] ?? 0) }}</div>
                        @if (($scheduler['state'] ?? '') !== 'paused' && ($scheduler['next_check_at'] ?? 0))<div>Nächste Prüfung {{ Overview::ago($scheduler['next_check_at']) }}</div>@endif
                    </dl>
                </x-panel>
            </div>

            @if ($detected)
                <x-panel class="m-3" data-detected>
                    <div class="flex items-start justify-between gap-2">
                        <div>
                            <h2 class="font-DINPro-bold text-gray-900 dark:text-gray-100">Antworten der Quellen</h2>
                            <p class="text-xs text-gray-500 dark:text-gray-400">Nur zur Prüfung: aktualisiert wird bei der nächsten regulären Prüfung.</p>
                        </div>
                        <x-input.symbolknopf titel="Schließen" ton="grau" wire:click="closeDetect"><x-icon name="x" class="h-4 w-4" /></x-input.symbolknopf>
                    </div>
                    <div class="mt-3 overflow-x-auto">
                        <table class="w-full text-left text-sm">
                            <thead class="border-b border-gray-200 text-xs uppercase tracking-wide text-gray-500 dark:border-gray-700 dark:text-gray-400">
                                <tr><th class="px-2 py-2">Familie</th><th class="px-2 py-2">Quelle</th><th class="px-2 py-2">Adresse</th><th class="px-2 py-2">Ergebnis</th><th class="hidden px-2 py-2 text-right sm:table-cell">Zeit</th></tr>
                            </thead>
                            <tbody class="divide-y divide-gray-100 dark:divide-gray-700">
                                @foreach (['ipv4' => 'IPv4', 'ipv6' => 'IPv6'] as $family => $name)
                                    @foreach ((array) ($detected[$family]['sources'] ?? []) as $src)
                                        <tr>
                                            <td class="px-2 py-2 align-top">{{ $name }}</td>
                                            <td class="px-2 py-2 align-top">{{ Overview::source((string) ($src['id'] ?? '')) }}</td>
                                            <td class="px-2 py-2 align-top font-mono text-xs break-all">{{ ($src['address'] ?? '') !== '' ? $src['address'] : '–' }}</td>
                                            <td @class(['px-2 py-2 align-top', 'text-amber-800 dark:text-amber-300' => ($src['code'] ?? '') !== 'ok'])>{{ Overview::sourceCode((string) ($src['code'] ?? '')) }}</td>
                                            <td class="hidden px-2 py-2 text-right align-top tabular-nums sm:table-cell">{{ (int) ($src['ms'] ?? 0) }} ms</td>
                                        </tr>
                                    @endforeach
                                @endforeach
                            </tbody>
                        </table>
                    </div>
                </x-panel>
            @endif
        </x-loading-area>

        <x-panel class="m-3" polster="keins" data-recent>
            <div class="flex items-center justify-between gap-2 border-b border-gray-100 px-5 py-3 dark:border-gray-700">
                <h2 class="font-DINPro-bold text-gray-900 dark:text-gray-100">Letzte Änderungen</h2>
                <a href="{{ route('apps.page', [$installedApp, 'history']) }}" wire:navigate class="text-sm font-medium text-cerulean-700 hover:underline dark:text-cerulean-300">Ganzer Verlauf</a>
            </div>
            @if (! $recent)
                <p class="px-5 py-4 text-sm text-gray-500 dark:text-gray-400">Noch nichts passiert.</p>
            @else
                <ul class="divide-y divide-gray-100 dark:divide-gray-700">
                    @foreach ($recent as $r)
                        @php [$resultLabel, $resultTone] = Overview::badge(Overview::RESULTS, (string) ($r['result'] ?? '')); @endphp
                        <li class="flex flex-wrap items-baseline gap-x-3 gap-y-1 px-5 py-2.5 text-sm" wire:key="recent-{{ $r['id'] ?? $loop->index }}">
                            <span class="w-32 shrink-0 text-xs text-gray-500 dark:text-gray-400">{{ Overview::when($r['at'] ?? 0) }}</span>
                            <span class="min-w-0 flex-1">
                                <span class="font-medium text-gray-900 dark:text-gray-100">{{ ($r['hostname'] ?? '') !== '' ? $r['hostname'] : (Overview::KINDS[$r['kind'] ?? ''] ?? '') }}</span>
                                <span class="text-gray-600 dark:text-gray-300">{{ $r['message'] ?? '' }}</span>
                                @if (($r['new_ip'] ?? '') !== '')<span class="block font-mono text-xs break-all text-gray-500 dark:text-gray-400">{{ ($r['old_ip'] ?? '') !== '' ? $r['old_ip'].' → ' : '' }}{{ $r['new_ip'] }}</span>@endif
                            </span>
                            <span class="{{ $badge }} {{ $resultTone }}">{{ $resultLabel }}</span>
                        </li>
                    @endforeach
                </ul>
            @endif
        </x-panel>
    @endif
</div>
