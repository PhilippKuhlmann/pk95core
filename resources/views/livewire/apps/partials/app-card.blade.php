{{--
    One installed app on the Apps page ($def from the catalog, $app the InstalledApp): logo,
    name, status, version, a calm update line, the actions as icon buttons. The technical part
    (image, container, update rule, network) folds out under "Details"; removing the app is on
    its details page (Gefahrenzone).
--}}
@php
    use App\Models\InstalledApp;
    use App\Services\Updates\UpdateService;
    // an installed app (it has a version) that is being installed again is being updated
    $status = $app->status === InstalledApp::INSTALLING && $app->version ? 'updating' : $app->status;
    $live = in_array($app->status, [InstalledApp::RUNNING, InstalledApp::UNHEALTHY, InstalledApp::STARTING], true);
    $idle = ! $app->isTransitional() || $app->status === InstalledApp::STARTING;
    $open = $openUrls[$def->id] ?? null;
    $hint = $hints[$def->id] ?? null;
    $change = $app->available_version && ! $app->isTransitional() && ! $app->step ? UpdateService::change($app) : null;
    $dt = 'text-gray-500 dark:text-gray-400';
    $dd = 'min-w-0 break-words text-gray-800 dark:text-gray-200';
@endphp

<x-panel class="flex flex-col" wire:key="app-{{ $def->id }}" data-app-card="{{ $def->id }}" x-data="{ details: false }">
    <div class="flex items-start gap-3">
        <x-app-logo :app="$app" :size="44" />
        <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <a href="{{ route('apps.show', $app) }}" wire:navigate
                    class="truncate text-lg font-CoconPro leading-tight text-gray-900 hover:text-cerulean-600 dark:text-gray-100 dark:hover:text-cerulean-400">{{ $def->name }}</a>
                <x-status-pill :status="$status" />
            </div>
            <div class="mt-0.5 text-sm text-gray-500 dark:text-gray-400">{{ $app->version ? 'Version '.ltrim($app->version, 'v') : '„'.$app->tag.'“' }}</div>
        </div>
    </div>
    <p class="mt-3 line-clamp-2 text-sm text-gray-600 dark:text-gray-300">{{ $def->summary }}</p>

    @if ($app->step)
        <div class="mt-3 flex items-center gap-2 text-sm text-cerulean-700 dark:text-cerulean-300">
            <span class="h-2 w-2 shrink-0 animate-pulse rounded-full bg-cerulean-500" aria-hidden="true"></span>{{ $app->step }} …
        </div>
    @elseif ($change)
        {{-- calm: a tinted line, the button small on the right --}}
        <div class="mt-3 flex flex-wrap items-center justify-between gap-x-3 gap-y-2 rounded-lg bg-amber-50 px-3 py-2 text-sm ring-1 ring-amber-200 ring-inset dark:bg-amber-900/20 dark:ring-amber-800/60" data-update-badge>
            <div class="min-w-0">
                <div class="flex items-center gap-1.5 font-DINPro-bold text-amber-900 dark:text-amber-100">
                    <x-icon name="sparkles" class="h-4 w-4 shrink-0" sw="1.8" />Update auf {{ preg_replace('/^Version /', '', $change['to']) }} verfügbar
                </div>
                <div class="text-xs text-amber-800/80 dark:text-amber-200/80">installiert {{ $change['from'] }} → neu {{ $change['to'] }}</div>
            </div>
            @if ($run === null)
                <x-input.button type="button" size="sm"
                    x-on:click="$store.confirm.ask({ title: {{ \Illuminate\Support\Js::from($def->name.' aktualisieren?') }}, tone: 'blue', button: 'Aktualisieren', text: 'Core sichert die Daten, lädt das neue Image und startet die App neu. Klappt die Funktionsprüfung nicht, kehrt Core zur vorigen Version zurück.', ok: () => $wire.updateApp('{{ $def->id }}') })">
                    Aktualisieren
                </x-input.button>
            @endif
        </div>
    @endif
    @if ($hint)
        <p @class(['mt-2 flex items-start gap-1.5 text-xs', 'text-amber-800 dark:text-amber-200' => $hint['tone'] === 'warn',
            'text-cerulean-700 dark:text-cerulean-300' => $hint['tone'] === 'info']) data-update-hint>
            <x-icon :name="$hint['tone'] === 'warn' ? 'warn' : 'info'" class="mt-px h-3.5 w-3.5 shrink-0" sw="2" />{{ $hint['text'] }}
        </p>
    @endif
    @if ($app->error)
        <div class="mt-3 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">{{ $app->error }}</div>
    @endif

    <div x-show="details" x-cloak x-transition.opacity class="mt-3" data-app-details>
        <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 rounded-lg bg-gray-50 px-3 py-2 text-xs dark:bg-gray-900/40">
            <dt class="{{ $dt }}">Image</dt><dd class="{{ $dd }}"><span class="font-mono" data-tip="{{ $def->imageRef($app->tag) }}">{{ $def->image }}</span></dd>
            <dt class="{{ $dt }}">Tag</dt><dd class="{{ $dd }} font-mono">{{ $app->tag }}</dd>
            <dt class="{{ $dt }}">Container</dt><dd class="{{ $dd }} font-mono">{{ $app->container_id ? substr($app->container_id, 0, 12) : '–' }}</dd>
            <dt class="{{ $dt }}">Update-Regel</dt><dd class="{{ $dd }}">{{ InstalledApp::UPDATE_POLICIES[$app->update_policy] ?? $app->update_policy }}</dd>
            <dt class="{{ $dt }}">Netz</dt><dd class="{{ $dd }}">{{ $def->networkMode === 'host' ? 'Host-Netz des LXC' : 'pk95 (intern)' }}</dd>
        </dl>
    </div>

    {{-- lifecycle left (only where a click changes the state), icon actions right --}}
    <div class="mt-auto flex flex-wrap items-center gap-2 pt-4">
        @if ($idle && $app->status === InstalledApp::STOPPED)
            <x-input.button type="button" size="sm" wire:click="start('{{ $def->id }}')">
                <x-icon name="play" class="h-4 w-4" sw="2" />Starten
            </x-input.button>
        @elseif ($idle && $app->status === InstalledApp::FAILED)
            <x-input.button type="button" size="sm" wire:click="activate('{{ $def->id }}')">
                <x-icon name="refresh" class="h-4 w-4" sw="2" />Erneut aktivieren
            </x-input.button>
        @endif
        <div class="ml-auto flex items-center gap-1.5">
            @if ($open)
                <x-input.symbolknopf titel="Öffnen" :href="$open" wire:navigate><x-icon name="external" class="h-4 w-4" sw="1.8" /></x-input.symbolknopf>
            @endif
            @if ($idle && $live)
                <x-input.symbolknopf titel="Neustart" ton="grau" wire:click="restart('{{ $def->id }}')"><x-icon name="refresh" class="h-4 w-4" sw="1.8" /></x-input.symbolknopf>
                <x-input.symbolknopf titel="Stoppen" ton="grau" wire:click="stop('{{ $def->id }}')"><x-icon name="stop" class="h-4 w-4" sw="1.8" /></x-input.symbolknopf>
            @endif
            @if ($app->container_id)
                <x-input.symbolknopf titel="Logs" ton="grau" :href="route('apps.show', ['installedApp' => $app, 'logs' => 1]).'#logs'"><x-icon name="terminal" class="h-4 w-4" sw="1.8" /></x-input.symbolknopf>
            @endif
            <x-input.symbolknopf titel="Details" ton="grau" x-on:click="details = ! details" x-bind:aria-expanded="details"
                x-bind:class="details && 'border-cerulean-300! bg-cerulean-50! text-cerulean-700! dark:border-cerulean-700! dark:bg-cerulean-900/30! dark:text-cerulean-300!'"><x-icon name="info" class="h-4 w-4" sw="1.8" /></x-input.symbolknopf>
        </div>
    </div>
</x-panel>
