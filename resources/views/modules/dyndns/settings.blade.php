@php
    use App\Modules\Dyndns\Settings;
    use Illuminate\Support\Js;
    $card = 'font-DINPro-bold text-gray-900 dark:text-gray-100';
    $intro = 'mt-1 text-sm text-gray-500 dark:text-gray-400';
    $num = 'mt-1 w-36';
    $fritz = (array) ($s['fritzbox'] ?? []);
    $tr064 = ($fritz['mode'] ?? 'igd') === 'tr064';
    $defaultIface = (string) ($interfaces['default_ipv6_interface'] ?? '');
    $ifaceList = array_values(array_filter((array) ($interfaces['interfaces'] ?? []), 'is_array'));
    $shownIface = ($s['ipv6_interface'] ?? '') !== '' ? $s['ipv6_interface'] : $defaultIface;
    $shown = collect($ifaceList)->firstWhere('name', $shownIface);
@endphp

<div>
    <x-page-header title="Einstellungen" />

    @if ($loadError)
        <x-callout title="PK95 DynDNS antwortet nicht" ton="gelb" class="m-3">
            {{ $loadError }}
            <x-slot:aktionen>
                <x-input.button type="button" color="gray" wire:click="retry"><x-icon name="refresh" class="h-4 w-4" />Erneut versuchen</x-input.button>
            </x-slot:aktionen>
        </x-callout>
    @endif

    @if ($loaded)
        <div class="grid grid-cols-1 xl:grid-cols-2">
            {{-- the check --}}
            <x-panel class="m-3" data-section="check">
                <div class="{{ $card }}">Prüfung</div>
                <p class="{{ $intro }}">Wie oft PK95 DynDNS die eigenen Adressen ermittelt. Aktualisiert wird nur, wenn sich eine Adresse geändert hat.</p>
                <form wire:submit="save('check')" class="mt-3 flex flex-col gap-4">
                    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                        <x-field label="Prüfen alle" for="dd-interval" feld="s.check_interval_minutes" hilfe="Minuten, 1 bis 60">
                            <x-input.text id="dd-interval" type="number" min="1" max="60" feld="s.check_interval_minutes" wire:model="s.check_interval_minutes" class="{{ $num }}" />
                        </x-field>
                        <x-field label="Auffrischen nach" for="dd-force" feld="s.force_update_days" hilfe="Tage ohne Änderung, nach denen trotzdem aktualisiert wird; 0 = nie. Manche Anbieter löschen Namen, die nie aufgefrischt werden.">
                            <x-input.text id="dd-force" type="number" min="0" max="60" feld="s.force_update_days" wire:model="s.force_update_days" class="{{ $num }}" />
                        </x-field>
                        <x-field label="Höchstens je Eintrag und Tag" for="dd-max" feld="s.max_updates_per_day" hilfe="4 bis 288 Aktualisierungen. Darüber wird der Eintrag angehalten (Schutz vor einer Sperre beim Anbieter).">
                            <x-input.text id="dd-max" type="number" min="4" max="288" feld="s.max_updates_per_day" wire:model="s.max_updates_per_day" class="{{ $num }}" />
                        </x-field>
                        <x-field label="Verlauf aufbewahren" for="dd-hist" feld="s.history_days" hilfe="Tage, 7 bis 365">
                            <x-input.text id="dd-hist" type="number" min="7" max="365" feld="s.history_days" wire:model="s.history_days" class="{{ $num }}" />
                        </x-field>
                    </div>
                    <x-input.checkbox wire:model="s.dns_verify" label="Im DNS nachsehen"
                        hilfe="Fragt die Namen über einen öffentlichen Resolver ab und aktualisiert neu, wenn dort länger eine andere Adresse steht (z. B. von Hand geändert)." />
                    <div><x-input.button>Speichern</x-input.button></div>
                </form>
            </x-panel>

            {{-- FRITZ!Box --}}
            <x-panel class="m-3" data-section="fritzbox">
                <div class="{{ $card }}">FRITZ!Box</div>
                <p class="{{ $intro }}">Als Quelle für die IPv4-Adresse und das IPv6-Präfix, wenn sie unter „IPv4“ oder „IPv6“ eingeschaltet ist.</p>
                <form x-data="secretFields" wire:submit="save('fritzbox', secrets())" class="mt-3 flex flex-col gap-4">
                    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                        <x-field label="Adresse" for="dd-fb-url" feld="s.fritzbox.url" hilfe="http://fritz.box:49000 oder die Adresse im LAN">
                            <x-input.text id="dd-fb-url" type="url" feld="s.fritzbox.url" wire:model="s.fritzbox.url" autocomplete="off" spellcheck="false" class="mt-1 w-full font-mono" />
                        </x-field>
                        <x-field label="Zugriff" for="dd-fb-mode" feld="s.fritzbox.mode">
                            <x-input.select id="dd-fb-mode" feld="s.fritzbox.mode" wire:model.live="s.fritzbox.mode" class="mt-1">
                                @foreach (Settings::FRITZ_MODES as $v => $l)<option value="{{ $v }}">{{ $l }}</option>@endforeach
                            </x-input.select>
                        </x-field>
                    </div>
                    @if ($tr064)
                        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                            <x-field label="Benutzername" for="dd-fb-user" feld="s.fritzbox.username">
                                <x-input.text id="dd-fb-user" feld="s.fritzbox.username" wire:model="s.fritzbox.username" autocomplete="off" class="mt-1 w-full" />
                            </x-field>
                            <x-field label="Kennwort" for="dd-fb-pass" feld="s.fritzbox.password">
                                <x-input.secret name="password" id="dd-fb-pass" feld="s.fritzbox.password" :set="(bool) ($fritz['password_set'] ?? false)"
                                    :open="$passwordOpen" :cleared="$passwordClear" change="changePassword" remove="clearPassword" restore="keepPassword"
                                    :placeholder="($fritz['password_set'] ?? false) ? 'Neues Kennwort' : null" />
                            </x-field>
                        </div>
                    @else
                        <p class="text-xs text-gray-500 dark:text-gray-400">UPnP braucht in der FRITZ!Box unter Heimnetz → Netzwerk → Netzwerkeinstellungen „Statusinformationen über UPnP übertragen“.</p>
                    @endif
                    <div class="flex flex-wrap items-center gap-2">
                        <x-input.button>Speichern</x-input.button>
                        <x-input.button type="button" color="gray" wire:click="testFritzbox" wire:loading.attr="disabled" wire:target="testFritzbox">Verbindung testen</x-input.button>
                        <span class="text-xs text-gray-500 dark:text-gray-400">Der Test nutzt die gespeicherten Einstellungen.</span>
                    </div>
                    @if ($fritzResult)
                        <div @class(['rounded-lg px-3 py-2 text-sm', 'bg-green-50 text-green-900 dark:bg-green-900/30 dark:text-green-100' => $fritzResult['ok'],
                            'bg-amber-50 text-amber-900 dark:bg-amber-900/30 dark:text-amber-100' => ! $fritzResult['ok']]) data-fritz-result="{{ $fritzResult['ok'] ? 'ok' : 'failed' }}">
                            @if ($fritzResult['ok'])
                                Die FRITZ!Box antwortet.
                                @if ($fritzResult['ipv4'] !== '') IPv4 <span class="font-mono">{{ $fritzResult['ipv4'] }}</span>@endif
                                @if ($fritzResult['ipv6_prefix'] !== '') · IPv6-Präfix <span class="font-mono">{{ $fritzResult['ipv6_prefix'] }}</span>@endif
                            @endif
                            {{ $fritzResult['message'] }}
                        </div>
                    @endif
                </form>
            </x-panel>

            {{-- IPv4 and IPv6 sources --}}
            @foreach (['ipv4' => 'IPv4', 'ipv6' => 'IPv6'] as $family => $title)
                @php
                    $active = array_values((array) ($s[$family.'_sources'] ?? []));
                    $rows = [...$active, ...array_diff(array_keys(Settings::SOURCES[$family]), $active)];
                @endphp
                <x-panel class="m-3" data-section="{{ $family }}">
                    <div class="{{ $card }}">{{ $title }}</div>
                    <p class="{{ $intro }}">
                        @if ($family === 'ipv4')
                            Woher die öffentliche IPv4-Adresse kommt. Gefragt wird der Reihe nach; eine neue Adresse von einem Webdienst muss eine zweite Quelle bestätigen.
                        @else
                            Woher die IPv6-Adresse und das Präfix kommen. Ohne Quelle gibt es kein IPv6. Die Schnittstelle zuerst, weil Webdienste bei Privacy Extensions eine wechselnde Adresse sehen.
                        @endif
                    </p>
                    <form wire:submit="save('{{ $family }}')" class="mt-3 flex flex-col gap-4">
                        <x-field label="Quellen" :feld="'s.'.$family.'_sources'">
                            <ol class="mt-1 divide-y divide-gray-100 rounded-lg border border-gray-200 dark:divide-gray-700 dark:border-gray-700" data-sources="{{ $family }}">
                                @foreach ($rows as $id)
                                    @php $pos = array_search($id, $active, true); @endphp
                                    <li class="flex items-center gap-2 px-3 py-1.5" wire:key="src-{{ $family }}-{{ $id }}" data-source="{{ $id }}" data-on="{{ $pos !== false ? 'true' : 'false' }}">
                                        <input type="checkbox" id="src-{{ $family }}-{{ $id }}" @checked($pos !== false) wire:click="toggleSource({{ Js::from($family) }}, {{ Js::from($id) }})"
                                            class="rounded border-gray-300 text-cerulean-600 focus:ring-cerulean-500 dark:border-gray-600 dark:bg-gray-700">
                                        <label for="src-{{ $family }}-{{ $id }}" @class(['min-w-0 flex-1 text-sm', 'text-gray-900 dark:text-gray-100' => $pos !== false, 'text-gray-500 dark:text-gray-400' => $pos === false])>
                                            @if ($pos !== false)<span class="mr-1 tabular-nums text-gray-500 dark:text-gray-400">{{ $pos + 1 }}.</span>@endif{{ Settings::SOURCES[$family][$id] }}
                                        </label>
                                        @if ($pos !== false && count($active) > 1)
                                            <button type="button" wire:click="moveSource({{ Js::from($family) }}, {{ Js::from($id) }}, -1)" @disabled($pos === 0) aria-label="Nach oben" data-tip="Nach oben"
                                                class="rounded p-1 text-gray-500 hover:bg-gray-100 disabled:opacity-30 dark:text-gray-400 dark:hover:bg-gray-700"><x-icon name="chevron-down" class="h-4 w-4 rotate-180" /></button>
                                            <button type="button" wire:click="moveSource({{ Js::from($family) }}, {{ Js::from($id) }}, 1)" @disabled($pos === count($active) - 1) aria-label="Nach unten" data-tip="Nach unten"
                                                class="rounded p-1 text-gray-500 hover:bg-gray-100 disabled:opacity-30 dark:text-gray-400 dark:hover:bg-gray-700"><x-icon name="chevron-down" class="h-4 w-4" /></button>
                                        @endif
                                    </li>
                                @endforeach
                            </ol>
                        </x-field>
                        <x-field label="Webdienste" :for="'dd-'.$family.'-services'" :feld="'s.'.$family.'_services'" hilfe="Eine https-Adresse pro Zeile, 1 bis 10. Jeder Dienst muss nur die Adresse als Text liefern.">
                            <x-input.textarea :id="'dd-'.$family.'-services'" :feld="'s.'.$family.'_services'" rows="3" wire:model="s.{{ $family }}_services" class="mt-1" />
                        </x-field>
                        @if ($family === 'ipv6')
                            <x-field label="Schnittstelle" for="dd-iface" feld="s.ipv6_interface" hilfe="Für die Quelle „Netzwerkschnittstelle“ und das Präfix der Einträge mit Interface-ID.">
                                <x-input.select id="dd-iface" feld="s.ipv6_interface" wire:model.live="s.ipv6_interface" class="mt-1">
                                    <option value="">Automatisch{{ $defaultIface !== '' ? ' (Standardroute: '.$defaultIface.')' : '' }}</option>
                                    @foreach ($ifaceList as $i)<option value="{{ $i['name'] ?? '' }}">{{ $i['name'] ?? '' }}</option>@endforeach
                                    @if (($s['ipv6_interface'] ?? '') !== '' && ! collect($ifaceList)->contains('name', $s['ipv6_interface']))
                                        <option value="{{ $s['ipv6_interface'] }}">{{ $s['ipv6_interface'] }} (nicht gefunden)</option>
                                    @endif
                                </x-input.select>
                                <x-slot:unten>
                                    @if ($shown && ($shown['ipv6'] ?? []))
                                        <ul class="mt-2 space-y-0.5 text-xs" data-iface-addresses>
                                            @foreach ((array) $shown['ipv6'] as $a)
                                                <li @class(['font-mono break-all', 'text-gray-800 dark:text-gray-200' => $a['usable'] ?? false, 'text-gray-400 dark:text-gray-500' => ! ($a['usable'] ?? false)])>
                                                    {{ $a['address'] ?? '' }}/{{ $a['prefix_len'] ?? '' }}
                                                    <span class="font-sans">{{ ($a['usable'] ?? false) ? '' : '(nicht genutzt'.(($a['flags'] ?? []) ? ': '.implode(', ', array_map(fn ($f) => ['temporary' => 'temporär', 'deprecated' => 'veraltet', 'tentative' => 'vorläufig', 'stable' => 'stabil'][$f] ?? $f, (array) $a['flags'])) : '').')' }}</span>
                                                </li>
                                            @endforeach
                                        </ul>
                                    @elseif ($interfaces !== null)
                                        <p class="mt-2 text-xs text-amber-800 dark:text-amber-300">Diese Schnittstelle hat keine globale IPv6-Adresse.</p>
                                    @endif
                                </x-slot:unten>
                            </x-field>
                        @endif
                        <div><x-input.button>Speichern</x-input.button></div>
                    </form>
                </x-panel>
            @endforeach
        </div>
    @endif
</div>
