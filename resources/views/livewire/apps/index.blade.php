{{--
    Apps: a row of figures with the update buttons, Core as its own card, the installed apps as
    a grid of cards (logo, name, status, version, a calm update line, icon actions; the
    technical details fold out), and the rest of the catalog below as "Verfügbar".
--}}
@php
    $stepState = [
        'waiting' => ['wartet', 'bg-gray-300 dark:bg-gray-600'],
        'running' => ['läuft', 'animate-pulse bg-cerulean-500'],
        'done' => ['fertig', 'bg-green-500'],
        'failed' => ['fehlgeschlagen', 'bg-rose-500'],
    ];
    $tile = 'flex min-w-0 items-center gap-2.5 rounded-xl border border-gray-200 bg-white px-3 py-2.5 shadow-xs dark:border-gray-700 dark:bg-gray-800';
    $tileIcon = 'flex h-8 w-8 shrink-0 items-center justify-center rounded-lg max-sm:hidden';
    $sectionTitle = 'mx-3 mt-6 mb-1 flex items-baseline gap-2 text-lg font-CoconPro text-gray-900 dark:text-gray-100';
@endphp

<div @if ($polling) wire:poll.3s="poll" @endif>
    <x-page-header title="Apps" logo="">
        <x-slot:sub>PK95 Core und die Apps aus dem Katalog. Aktivierte Apps laufen als eigene Container im Core-LXC und erscheinen in der Seitenleiste.</x-slot:sub>
    </x-page-header>

    {{-- figures and the two update buttons: the figures are a grid of their own, the buttons go
         below them and only stand beside them from xl on; labels wrap instead of being cut --}}
    <div class="m-3 grid grid-cols-1 gap-3 xl:grid-cols-[minmax(0,1fr)_auto] xl:items-center" data-app-figures>
        <x-loading-area target="checkAll" :spinner="false" class="grid min-w-0 grid-cols-3 gap-2 sm:gap-3">
            <div class="{{ $tile }}" data-figure="installed">
                <span class="{{ $tileIcon }} bg-cerulean-50 text-cerulean-600 dark:bg-gray-700 dark:text-cerulean-400"><x-icon name="apps" class="h-4 w-4" sw="1.8" /></span>
                <span class="flex min-w-0 flex-col">
                    <span class="text-xl font-bold leading-none text-chathams-blue-800 dark:text-gray-100">{{ $figures['installed'] }}</span>
                    <span class="mt-1 text-xs leading-tight break-words hyphens-auto text-gray-500 dark:text-gray-400" data-figure-label>installiert</span>
                </span>
            </div>
            <div class="{{ $tile }}" data-figure="running">
                <span class="{{ $tileIcon }} bg-green-50 text-green-600 dark:bg-gray-700 dark:text-green-400"><x-icon name="play" class="h-4 w-4" sw="1.8" /></span>
                <span class="flex min-w-0 flex-col">
                    <span class="text-xl font-bold leading-none text-chathams-blue-800 dark:text-gray-100">{{ $figures['running'] }}</span>
                    <span class="mt-1 text-xs leading-tight break-words hyphens-auto text-gray-500 dark:text-gray-400" data-figure-label>laufen</span>
                </span>
            </div>
            <div @class([$tile, 'border-amber-300! dark:border-amber-700/60!' => $figures['updates'] > 0]) data-figure="updates">
                <span @class([$tileIcon,
                    'bg-amber-50 text-amber-600 dark:bg-amber-900/30 dark:text-amber-300' => $figures['updates'] > 0,
                    'bg-gray-50 text-gray-500 dark:bg-gray-700 dark:text-gray-400' => $figures['updates'] === 0])><x-icon name="rocket" class="h-4 w-4" sw="1.8" /></span>
                <span class="flex min-w-0 flex-col">
                    <span class="text-xl font-bold leading-none text-chathams-blue-800 dark:text-gray-100">{{ $figures['updates'] }}</span>
                    <span class="mt-1 text-xs leading-tight break-words hyphens-auto text-gray-500 dark:text-gray-400" data-figure-label>Updates verfügbar</span>
                </span>
            </div>
        </x-loading-area>
        @if ($dockerOk)
            <div class="flex flex-wrap items-center justify-end gap-2 max-sm:*:w-full">
                <x-input.button type="button" color="gray" wire:click="checkAll" wire:loading.attr="disabled" wire:target="checkAll">
                    <x-icon name="refresh" class="h-4 w-4" sw="2" wire:loading.class="animate-spin" wire:target="checkAll" />Nach Updates suchen
                </x-input.button>
                <x-input.button type="button" :disabled="$updateCount === 0 || $run !== null"
                    x-on:click="$store.confirm.ask({ title: 'Alle aktualisieren?', tone: 'blue', button: 'Alle aktualisieren', text: 'Core aktualisiert die Apps nacheinander, jede mit Sicherung vorher und Rückkehr zur vorigen Version, wenn sie danach nicht startet. PK95 Core kommt zuletzt, dann ist die Oberfläche etwa eine Minute nicht erreichbar.', ok: () => $wire.updateAll() })">
                    <x-icon name="rocket" class="h-4 w-4" sw="2" />{{ 'Alle aktualisieren'.($updateCount && ! $run ? " ({$updateCount})" : '') }}
                </x-input.button>
            </div>
        @endif
    </div>

    @if ($run)
        <x-callout :title="($run['automatic'] ?? false) ? 'Automatische Updates laufen' : 'Alle Updates laufen'" class="m-3" data-update-run>
            Eins nach dem anderen, PK95 Core zuletzt. Du kannst die Seite verlassen, Core macht im Hintergrund weiter.
            <ol class="mt-2 flex flex-wrap gap-x-4 gap-y-1">
                @foreach ($progress as $i => $p)
                    <li class="inline-flex items-center gap-1.5">
                        <span class="h-2 w-2 rounded-full {{ $stepState[$p['state']][1] }}" aria-hidden="true"></span>
                        <span class="font-medium">{{ $i + 1 }}. {{ $p['name'] }}</span><span>{{ $stepState[$p['state']][0] }}</span>
                    </li>
                @endforeach
            </ol>
        </x-callout>
    @elseif ($lastRun)
        <x-callout :title="$lastRun['title']" :ton="$lastRun['ok'] ? 'blau' : 'gelb'" class="m-3">
            <span class="whitespace-pre-line">{{ $lastRun['body'] }}</span>
        </x-callout>
    @endif

    @unless ($dockerOk)
        <x-callout title="Docker ist nicht erreichbar" ton="gelb" class="m-3">
            Ohne Zugriff auf den Docker-Socket ({{ config('pk95.docker.socket') }}) kann Core keine Apps starten.
        </x-callout>
    @endunless

    @if ($catalogError)
        <div class="m-3 flex items-start gap-2 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300" role="alert">
            <x-icon name="warn" class="mt-0.5 h-4 w-4 shrink-0" />
            <span>Katalog fehlerhaft: {{ $catalogError }}</span>
        </div>
    @endif

    <div class="m-3">
        @include('livewire.apps.partials.core-card')
    </div>

    @if ($mine->isNotEmpty())
        <h2 class="{{ $sectionTitle }}">Installiert <span class="font-sans text-sm text-gray-400 dark:text-gray-500">{{ $mine->count() }}</span></h2>
        {{-- two columns on desktop (room for the update line), three on wide screens; cards side by side are equally high --}}
        <x-loading-area target="activate, start, stop, restart, updateApp" class="m-3 grid grid-cols-1 gap-3 md:grid-cols-2 2xl:grid-cols-3" data-installed-apps>
            @foreach ($mine as $def)
                @include('livewire.apps.partials.app-card', ['app' => $installed[$def->id]])
            @endforeach
        </x-loading-area>
    @endif

    @if ($more->isNotEmpty())
        <h2 class="{{ $sectionTitle }}">Verfügbar <span class="font-sans text-sm text-gray-400 dark:text-gray-500">{{ $more->count() }}</span></h2>
        <x-loading-area target="activate" class="m-3 grid grid-cols-1 gap-3 md:grid-cols-2 2xl:grid-cols-3" data-available-apps>
            @foreach ($more as $def)
                <x-panel class="flex items-start gap-3" wire:key="more-{{ $def->id }}" data-app-card="{{ $def->id }}">
                    <x-app-logo :app="$def" :size="40" />
                    <div class="flex min-w-0 flex-1 flex-col self-stretch">
                        <div class="flex flex-wrap items-center gap-2">
                            <span class="text-base font-CoconPro text-gray-900 dark:text-gray-100">{{ $def->name }}</span>
                            @if ($def->networkMode === 'host')
                                <span class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-gray-700 dark:text-gray-300" data-tip="Nutzt das Netz des LXC direkt, z. B. für die Ports 80 und 443.">Host-Netz</span>
                            @endif
                        </div>
                        <p class="mt-0.5 text-sm text-gray-600 dark:text-gray-300">{{ $def->summary }}</p>
                        <div class="mt-auto flex justify-end pt-3">
                            <x-input.button type="button" size="sm" wire:click="activate('{{ $def->id }}')" wire:loading.attr="disabled" :disabled="! $dockerOk">
                                <x-icon name="download" class="h-4 w-4" sw="2" />Installieren
                            </x-input.button>
                        </div>
                    </div>
                </x-panel>
            @endforeach
        </x-loading-area>
    @endif

    @if (! $definitions)
        <x-emptystate message="Der Katalog ist leer. Apps liegen als catalog/<id>.yaml vor." />
    @endif
</div>
