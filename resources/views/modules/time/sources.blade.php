@php
    use App\Modules\Time\Sources;
    use Illuminate\Support\Js;
    $badge = 'inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium';
    $isNew = $editing === 'new';
    $kind = (string) ($form['kind'] ?? 'preset');
    $preset = $presets[$form['preset'] ?? ''] ?? null;
    $pool = $editing !== null && Sources::isPool($form, $presets);
    $ntsPossible = $kind !== 'preset' || ($preset['nts'] ?? false);
    $freePresets = array_diff_key($presets, array_flip($usedPresets));
@endphp

<div @if ($editing === null) wire:poll.30s @endif>
    <x-page-header title="Zeitquellen">
        <x-slot:sub>Die Server, gegen die PK95 Time die Uhr misst. Mehrere unabhängige Quellen machen die Zeit robust gegen einen falsch gehenden Server.</x-slot:sub>
        @if ($editing === null && ! $loadError)
            <x-input.button type="button" wire:click="create"><x-icon name="plus" class="h-4 w-4" sw="2.2" />Zeitquelle hinzufügen</x-input.button>
        @endif
    </x-page-header>

    @if ($loadError)
        <x-callout title="PK95 Time antwortet nicht" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @else
        @include('modules.time.partials.warnings', ['warnings' => $warnings, 'only' => Sources::WARNINGS, 'here' => 'sources'])
    @endif

    @if ($editing !== null)
        <x-modal wire:key="source-form-{{ $editing }}" submit="save" size="xl" :save-label="$isNew ? 'Hinzufügen' : 'Speichern'">
            <x-slot:title>{{ $isNew ? 'Zeitquelle hinzufügen' : 'Zeitquelle „'.Sources::label($form, $presets).'“' }}</x-slot:title>
            <div class="mt-2 grid grid-cols-1 gap-4 md:grid-cols-2">
                @if ($isNew)
                    <x-field label="Art" for="ts-kind" feld="form.kind" class="md:col-span-2">
                        <x-input.select id="ts-kind" feld="form.kind" wire:model.live="form.kind" class="mt-1 md:w-auto">
                            <option value="preset">Vorlage (bekannte öffentliche Zeitserver)</option>
                            <option value="pool">Pool (ein Name, mehrere wechselnde Server)</option>
                            <option value="server">Einzelner Server (Name oder IP-Adresse)</option>
                        </x-input.select>
                    </x-field>
                @else
                    <p class="text-sm text-gray-600 md:col-span-2 dark:text-gray-300">Art: {{ Sources::KINDS[$kind] ?? $kind }}{{ $kind === 'preset' && $preset ? ' „'.$preset['name'].'“' : '' }}. Art und Vorlage lassen sich nicht ändern.</p>
                @endif

                @if ($kind === 'preset')
                    @if ($isNew)
                        <x-field label="Vorlage" for="ts-preset" feld="form.preset" :required="true" class="md:col-span-2">
                            <x-input.select id="ts-preset" feld="form.preset" wire:model.live="form.preset" class="mt-1">
                                @forelse ($presets as $id => $p)
                                    <option value="{{ $id }}" @disabled(! isset($freePresets[$id]))>{{ $p['name'] ?? $id }}{{ isset($freePresets[$id]) ? '' : ' – schon eingetragen' }}</option>
                                @empty
                                    <option value="">Keine Vorlagen</option>
                                @endforelse
                            </x-input.select>
                        </x-field>
                    @endif
                    @if ($preset)
                        <div class="rounded-lg border border-gray-200 p-3 text-sm md:col-span-2 dark:border-gray-700" data-preset-info="{{ $preset['id'] ?? '' }}">
                            <p class="text-gray-700 dark:text-gray-200">{{ $preset['help'] ?? '' }}</p>
                            <p class="mt-1 font-mono text-xs break-all text-gray-500 dark:text-gray-400">{{ implode(', ', (array) ($preset['servers'] ?? [])) }}</p>
                            @if ($preset['smear'] ?? false)
                                <p class="mt-1 text-xs text-amber-800 dark:text-amber-300" data-smear-hint>Verschmiert Schaltsekunden: nur allein nutzen, nicht zusammen mit anderen Quellen.</p>
                            @endif
                        </div>
                    @endif
                @else
                    <x-field :label="$kind === 'pool' ? 'Pool-Name' : 'Name oder IP-Adresse'" for="ts-address" feld="form.address" :required="true" class="md:col-span-2"
                        :hilfe="$kind === 'pool' ? 'z. B. de.pool.ntp.org. chrony nutzt mehrere Server des Pools.' : 'z. B. ptbtime1.ptb.de oder 192.0.2.1. Nicht die Adresse dieses Zeitservers.'">
                        <div class="mt-1 flex flex-wrap gap-2">
                            <x-input.text id="ts-address" feld="form.address" wire:model="form.address" maxlength="253" autocomplete="off" spellcheck="false"
                                :placeholder="$kind === 'pool' ? 'de.pool.ntp.org' : 'time.example.com'" class="min-w-0 flex-1 font-mono" />
                            <x-input.button type="button" size="feld" color="gray" wire:click="testForm" wire:loading.attr="disabled" wire:target="testForm" data-test-form>Testen</x-input.button>
                        </div>
                    </x-field>
                @endif

                @if ($tested)
                    <div class="md:col-span-2">@include('modules.time.partials.test-result', ['tested' => $tested])</div>
                @endif

                <x-field label="Bezeichnung (optional)" for="ts-name" feld="form.name" hilfe="Höchstens 60 Zeichen. Leer: der Name des Servers oder der Vorlage.">
                    <x-input.text id="ts-name" feld="form.name" wire:model="form.name" maxlength="60" class="mt-1 w-full" />
                </x-field>
                @if ($pool)
                    <x-field label="Server aus dem Pool" for="ts-max" feld="form.max_sources" hilfe="1 bis 16, Standard 4">
                        <x-input.text id="ts-max" type="number" min="1" max="16" feld="form.max_sources" wire:model="form.max_sources" class="mt-1 w-28" />
                    </x-field>
                @endif
                <x-field label="Abfrage höchstens alle" for="ts-minpoll" feld="form.min_poll">
                    <x-input.select id="ts-minpoll" feld="form.min_poll" wire:model="form.min_poll" class="mt-1">
                        @foreach (Sources::POLLS as $v => $l)<option value="{{ $v }}">{{ $l }}</option>@endforeach
                    </x-input.select>
                </x-field>
                <x-field label="Abfrage mindestens alle" for="ts-maxpoll" feld="form.max_poll">
                    <x-input.select id="ts-maxpoll" feld="form.max_poll" wire:model="form.max_poll" class="mt-1">
                        @foreach (Sources::POLLS as $v => $l)<option value="{{ $v }}">{{ $l }}</option>@endforeach
                    </x-input.select>
                </x-field>
                <div class="flex flex-col gap-1 md:col-span-2">
                    <x-input.checkbox wire:model="form.iburst" label="Schneller Start (iburst)" hilfe="Nach dem Start mehrere Anfragen kurz hintereinander, damit die Zeit schneller steht." />
                    <x-input.checkbox wire:model="form.prefer" label="Bevorzugen (prefer)" hilfe="chrony wählt diese Quelle, solange sie gut ist." />
                    @if ($ntsPossible)
                        <x-input.checkbox wire:model="form.nts" label="NTS (gesicherte Zeit)" hilfe="Nur wenn der Server NTS anbietet, etwa time.cloudflare.com. Scheitert der Schlüsselaustausch, wird die Quelle nicht genutzt." />
                    @endif
                    <x-input.fehler feld="form.nts" />
                    <x-input.checkbox wire:model="form.enabled" label="Zeitquelle aktiv" />
                    <x-input.fehler feld="form.enabled" />
                </div>
            </div>
        </x-modal>
    @endif

    @if (! $loadError)
        @if ($tested && $editing === null)
            <div class="m-3">@include('modules.time.partials.test-result', ['tested' => $tested, 'closable' => true])</div>
        @endif

        @if (! $items)
            <x-emptystate message="Noch keine Zeitquelle." />
        @endif

        @foreach ($items as $s)
            @php
                $id = (int) $s['id'];
                $name = Sources::label($s, $presets);
                [$stateLabel, $stateTone] = Sources::badge(Sources::SOURCE_STATES, (string) ($s['state'] ?? ''));
                $servers = array_values(array_filter((array) ($s['servers'] ?? []), 'is_array'));
                $on = (bool) ($s['enabled'] ?? false);
                $sp = $presets[$s['preset'] ?? ''] ?? null;
                $sub = match ($s['kind'] ?? '') {
                    'preset' => 'Vorlage'.($sp ? ': '.implode(', ', (array) ($sp['servers'] ?? [])) : ''),
                    'pool' => 'Pool '.($s['address'] ?? '').' · bis zu '.(int) ($s['max_sources'] ?? 4).' Server',
                    default => 'Server '.($s['address'] ?? ''),
                };
            @endphp
            <x-panel class="m-3" polster="keins" wire:key="source-{{ $id }}" data-source="{{ $id }}">
                <div class="flex flex-wrap items-start justify-between gap-3 px-5 py-3">
                    <div class="flex min-w-0 flex-1 items-start gap-3">
                        <x-proxy.switch :on="$on" :label="$name.' aktiv'" wire:click="toggle({{ $id }}, {{ $on ? 'true' : 'false' }}, {{ Js::from($name) }})" class="mt-0.5" />
                        <div class="min-w-0">
                            <div class="flex flex-wrap items-center gap-2">
                                <button type="button" wire:click="edit({{ $id }})" class="text-left font-DINPro-bold text-gray-900 hover:text-cerulean-700 hover:underline dark:text-gray-100 dark:hover:text-cerulean-300">{{ $name }}</button>
                                <span class="{{ $badge }} {{ $stateTone }}" data-source-state="{{ $s['state'] ?? '' }}">{{ $stateLabel }}</span>
                                @if ($s['prefer'] ?? false)<span class="{{ $badge }} {{ Sources::TONES['blue'] }}">bevorzugt</span>@endif
                                @if ($s['nts'] ?? false)<span class="{{ $badge }} {{ Sources::TONES['gray'] }}">NTS</span>@endif
                                @if ($sp['smear'] ?? false)<span class="{{ $badge }} {{ Sources::TONES['amber'] }}" data-tip="Verschmiert Schaltsekunden">Smear</span>@endif
                            </div>
                            <p class="mt-0.5 text-xs break-all text-gray-500 dark:text-gray-400">{{ $sub }}</p>
                            <x-input.fehler :feld="'toggle.'.$id.'.enabled'" class="mt-1" />
                        </div>
                    </div>
                    <div class="flex flex-wrap justify-end gap-2">
                        <x-input.button type="button" size="sm" color="gray" wire:click="test({{ $id }})" wire:loading.attr="disabled" wire:target="test({{ $id }})" data-test="{{ $id }}">Testen</x-input.button>
                        <x-input.symbolknopf titel="Bearbeiten" wire:click="edit({{ $id }})"><x-icon name="pencil" class="h-4 w-4" /></x-input.symbolknopf>
                        <x-input.symbolknopf titel="Löschen" ton="rot"
                            x-on:click="$store.confirm.ask({ title: 'Zeitquelle löschen?', text: {{ Js::from('PK95 Time fragt „'.$name.'“ nicht mehr ab.') }}, button: 'Löschen', ok: () => $wire.deleteSource({{ $id }}, {{ Js::from($name) }}) })">
                            <x-icon name="trash" class="h-4 w-4" />
                        </x-input.symbolknopf>
                    </div>
                </div>
                @if ($servers)
                    <div class="overflow-x-auto border-t border-gray-100 dark:border-gray-700">
                        <table class="w-full text-left text-sm" data-servers>
                            <thead class="text-xs uppercase tracking-wide text-gray-500 dark:text-gray-400">
                                <tr><th class="px-5 py-2">Server</th><th class="px-2 py-2">Zustand</th><th class="hidden px-2 py-2 sm:table-cell">Stratum</th>
                                    <th class="px-2 py-2">Erreichbar</th><th class="px-2 py-2">Abweichung</th><th class="hidden px-2 py-2 md:table-cell">Letzte Antwort</th><th class="hidden px-5 py-2 lg:table-cell">Abfrage</th></tr>
                            </thead>
                            <tbody class="divide-y divide-gray-100 dark:divide-gray-700">
                                @foreach ($servers as $x)
                                    @php
                                        [$xLabel, $xTone] = Sources::badge(Sources::SERVER_LIVE_STATES, (string) ($x['state'] ?? ''));
                                        $reach = (int) ($x['reach'] ?? 0);
                                        $nts = is_array($x['nts'] ?? null) ? $x['nts'] : null;
                                    @endphp
                                    <tr @class(['bg-cerulean-50/60 dark:bg-cerulean-900/15' => ($x['state'] ?? '') === 'selected']) data-server="{{ $x['name'] ?? '' }}">
                                        <td class="px-5 py-2 align-top">
                                            <span class="font-medium break-all text-gray-900 dark:text-gray-100">{{ $x['name'] ?? '–' }}</span>
                                            @if (($x['address'] ?? '') !== '' && ($x['address'] ?? '') !== ($x['name'] ?? ''))<span class="block font-mono text-xs break-all text-gray-500 dark:text-gray-400">{{ $x['address'] }}</span>@endif
                                            @if ($nts)<span class="block text-xs {{ ($nts['ok'] ?? false) ? 'text-gray-500 dark:text-gray-400' : 'text-rose-700 dark:text-rose-300' }}">NTS {{ ($nts['ok'] ?? false) ? 'in Ordnung ('.(int) ($nts['cookies'] ?? 0).' Cookies)' : 'fehlgeschlagen ('.(int) ($nts['ke_failures'] ?? 0).' Versuche)' }}</span>@endif
                                        </td>
                                        <td class="px-2 py-2 align-top"><span class="{{ $badge }} {{ $xTone }}">{{ $xLabel }}</span></td>
                                        <td class="hidden px-2 py-2 align-top tabular-nums sm:table-cell">{{ (int) ($x['stratum'] ?? 0) ?: '–' }}</td>
                                        <td class="px-2 py-2 align-top">
                                            <span class="inline-flex items-end gap-px" role="img" aria-label="{{ Sources::reachLabel($reach) }}" data-tip="{{ Sources::reachLabel($reach) }}" data-reach="{{ $reach }}">
                                                @foreach (Sources::reachBits($reach) as $bit)<span @class(['h-3 w-1 rounded-sm', 'bg-green-500' => $bit, 'bg-gray-300 dark:bg-gray-600' => ! $bit])></span>@endforeach
                                            </span>
                                        </td>
                                        <td class="px-2 py-2 align-top tabular-nums">
                                            {{ ($x['last_rx_s'] ?? null) === null ? '–' : Sources::signedMs($x['offset_ms'] ?? null) }}
                                            @if (($x['last_rx_s'] ?? null) !== null && is_numeric($x['error_ms'] ?? null))<span class="block text-xs text-gray-500 dark:text-gray-400">± {{ Sources::ms((float) $x['error_ms']) }}</span>@endif
                                        </td>
                                        <td class="hidden px-2 py-2 align-top text-gray-600 md:table-cell dark:text-gray-300" data-last-rx>{{ Sources::lastRx($x['last_rx_s'] ?? null) }}</td>
                                        <td class="hidden px-5 py-2 align-top text-gray-600 lg:table-cell dark:text-gray-300">{{ is_numeric($x['poll_s'] ?? null) ? 'alle '.Sources::seconds((float) $x['poll_s']) : '–' }}</td>
                                    </tr>
                                @endforeach
                            </tbody>
                        </table>
                    </div>
                @elseif ($on)
                    <p class="border-t border-gray-100 px-5 py-2.5 text-sm text-gray-500 dark:border-gray-700 dark:text-gray-400">Noch keine Server aufgelöst.</p>
                @endif
            </x-panel>
        @endforeach

        @if ($items)
            <p class="mx-3 mb-3 flex gap-2 text-xs text-gray-500 dark:text-gray-400">
                <x-icon name="info" class="mt-0.5 h-3.5 w-3.5 shrink-0" />
                <span>Mindestens eine Zeitquelle bleibt eingeschaltet. chrony verlangt {{ $minSources === 1 ? 'eine erreichbare Quelle' : $minSources.' erreichbare Quellen' }} (Einstellungen). Änderungen gelten sofort, ohne Neustart.</span>
            </p>
        @endif
    @endif
</div>
