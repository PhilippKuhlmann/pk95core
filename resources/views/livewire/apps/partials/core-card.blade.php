{{--
    Core itself, as its own card on top of the Apps page: logo, version and build, the update
    line, the self update. Image, start mode and last check fold out under "Details". The
    manual-update hint (no docker compose) is a yellow callout and only shows when there is an
    update to install. $core comes from CoreUpdater::status(). While an update runs the card
    carries data-running; coreRestart (app.js) waits for the restart and reloads the page.
--}}
@php
    use App\Services\Updates\CoreUpdater;
    $running = $core['running'] !== null;
    $available = $core['available'];
    $last = $core['last'];
    $lastBad = $last && in_array($last['result'] ?? '', ['failed', 'rolled_back'], true);
    $lastAt = \App\Http\Support\Format::local($last['at'] ?? null);
    $canUpdate = $available && $core['docker'] && $core['compose'] && ! $running && ! $run;
    $dt = 'text-gray-500 dark:text-gray-400';
    $dd = 'min-w-0 break-words text-gray-800 dark:text-gray-200';
@endphp

<x-panel class="flex flex-col" wire:key="app-core"
    x-data="coreRestart({{ $running ? 'true' : 'false' }})" x-on:core-restarting.window="start()"
    data-core-card :data-running="$running">
    <div class="flex flex-wrap items-center gap-x-4 gap-y-3">
        <div class="flex min-w-0 flex-1 items-center gap-3">
            <x-app-logo app="core" :size="48" />
            <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span class="text-lg font-CoconPro leading-tight text-gray-900 dark:text-gray-100">PK95 Core</span>
                    @if ($running)
                        <x-status-pill status="updating" />
                    @else
                        <x-status-pill status="running" />
                    @endif
                </div>
                <div class="mt-0.5 text-sm text-gray-500 dark:text-gray-400">
                    Version {{ $core['version'] }}
                    @if ($core['revision'])
                        <span class="whitespace-nowrap" data-tip="Commit, aus dem das laufende Image gebaut wurde">· Build <span class="font-mono">{{ $core['revision'] }}</span>@if ($core['built']) vom {{ $core['built']->format('d.m.Y') }}@endif</span>
                    @endif
                </div>
            </div>
        </div>
        <x-input.symbolknopf titel="Details" ton="grau" x-on:click="details = ! details" x-bind:aria-expanded="details"
            x-bind:class="details && 'border-cerulean-300! bg-cerulean-50! text-cerulean-700! dark:border-cerulean-700! dark:bg-cerulean-900/30! dark:text-cerulean-300!'"><x-icon name="info" class="h-4 w-4" sw="1.8" /></x-input.symbolknopf>
    </div>

    <div class="mt-3 text-sm">
        @if (! $core['docker'])
            <p class="text-gray-500 dark:text-gray-400">Läuft nicht als Docker-Container, Updates gibt es hier nicht.</p>
        @elseif ($running)
            <p class="flex items-start gap-2 text-cerulean-700 dark:text-cerulean-300">
                <span class="mt-1.5 h-2 w-2 shrink-0 animate-pulse rounded-full bg-cerulean-500" aria-hidden="true"></span>
                Das neue Image wird geladen, danach startet PK95 Core neu. Die Seite ist kurz nicht erreichbar und lädt dann von selbst neu.
            </p>
        @elseif ($available)
            <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 rounded-lg bg-amber-50 px-3 py-2 ring-1 ring-amber-200 ring-inset dark:bg-amber-900/20 dark:ring-amber-800/60" data-update-badge>
                <div class="min-w-0">
                    <div class="flex items-center gap-1.5 font-DINPro-bold text-amber-900 dark:text-amber-100">
                        <x-icon name="sparkles" class="h-4 w-4 shrink-0" sw="1.8" />{{ ($available['version'] ?? null) ? 'Update auf '.$available['version'].' verfügbar' : 'Update verfügbar' }}
                    </div>
                    <div class="text-xs text-amber-800/80 dark:text-amber-200/80">
                        @if ($available['version'] ?? null)
                            installiert Version {{ $core['version'] }} → neu Version {{ $available['version'] }}
                            ({{ CoreUpdater::describe(['revision' => $available['revision'], 'created' => $available['created']]) }})
                        @else
                            Neu: {{ CoreUpdater::describe($available) }}.
                        @endif
                    </div>
                </div>
                @if ($canUpdate)
                    <x-input.button type="button" size="sm"
                        x-on:click="$store.confirm.ask({ title: 'PK95 Core aktualisieren?', tone: 'blue', button: 'Aktualisieren', text: 'Core lädt das neue Image und startet neu. Die Oberfläche ist etwa eine Minute nicht erreichbar, die Apps laufen weiter. Startet die neue Version nicht, kehrt Core von selbst zur vorigen zurück.', ok: () => $wire.updateCore() })">
                        Aktualisieren
                    </x-input.button>
                @endif
            </div>
            @if (! $core['compose'])
                <x-callout title="Update von Hand" ton="gelb" class="mt-2 p-3!" data-compose-hint>
                    PK95 Core wurde nicht mit docker compose gestartet. Im LXC: <code class="text-xs">docker compose pull &amp;&amp; docker compose up -d</code>
                </x-callout>
            @endif
        @else
            <p class="text-gray-500 dark:text-gray-400">
                Aktuell{{ $core['checked_at'] ? ', zuletzt geprüft '.$core['checked_at']->diffForHumans() : '' }}.
            </p>
        @endif

        @if (! $running && $last && $lastAt && $lastAt->gt(now()->subDay()))
            @if ($lastBad)
                <div class="mt-3 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
                    <span class="font-medium">Letztes Update fehlgeschlagen.</span>
                    {{ ($last['message'] ?? '') ?: ($last['result'] === 'rolled_back' ? 'Die vorige Version läuft weiter.' : '') }}
                    @if ($last['log'] ?? '')
                        <details class="mt-1">
                            <summary class="cursor-pointer text-xs">Protokoll</summary>
                            <pre class="mt-1 max-h-48 overflow-auto whitespace-pre-wrap text-xs">{{ $last['log'] }}</pre>
                        </details>
                    @endif
                </div>
            @elseif ($last['result'] === 'done')
                <p class="mt-1 text-xs text-green-700 dark:text-green-300">Aktualisiert {{ $lastAt->diffForHumans() }}.</p>
            @endif
        @endif
    </div>

    <div x-show="details" x-cloak x-transition.opacity class="mt-3" data-app-details>
        <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 rounded-lg bg-gray-50 px-3 py-2 text-xs dark:bg-gray-900/40">
            @if ($core['image'])
                {{-- the image without its tag (":latest" says nothing), the version is in the head --}}
                <dt class="{{ $dt }}">Image</dt><dd class="{{ $dd }}"><span class="font-mono" data-tip="{{ $core['image'] }}">{{ CoreUpdater::splitRef($core['image'])[0] }}</span></dd>
            @endif
            <dt class="{{ $dt }}">Gestartet</dt>
            <dd class="{{ $dd }}">{{ ! $core['docker'] ? 'ohne Docker' : ($core['compose'] ? 'mit docker compose' : 'ohne docker compose, Updates von Hand') }}</dd>
            <dt class="{{ $dt }}">Geprüft</dt><dd class="{{ $dd }}">{{ $core['checked_at'] ? $core['checked_at']->diffForHumans() : 'noch nie' }}</dd>
        </dl>
    </div>
</x-panel>
