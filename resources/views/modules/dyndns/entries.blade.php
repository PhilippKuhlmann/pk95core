@php
    use App\Modules\Dyndns\Entries;
    use Illuminate\Support\Js;
    $badge = 'inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium';
    $isNew = $editing === 'new';
    $dialogTitle = $isNew ? 'Eintrag anlegen' : 'Eintrag '.Entries::withSuffix((string) ($form['hostname'] ?? ''), $suffix ?? '');
    $chosenFull = $editing !== null && in_array((string) ($form['account_id'] ?? ''), $fullAccounts ?? [], true);
    $saveLabel = $isNew ? 'Anlegen' : 'Speichern';
    $withIpv6 = ($form['ip_version'] ?? 'ipv4') !== 'ipv4';
    $prefixMode = $withIpv6 && ($form['ipv6_mode'] ?? '') === 'prefix';
    $filtered = $state !== '' || $account !== '';
@endphp

<div @if ($editing === null) wire:poll.30s @endif>
    <x-page-header title="Einträge">
        <x-slot:sub>Die DNS-Namen, die PK95 DynDNS aktuell hält. Aktualisiert wird nur, wenn sich die Adresse ändert, und regelmäßig zur Auffrischung.</x-slot:sub>
        @if ($editing === null && $accounts)
            <x-input.button type="button" wire:click="create"><x-icon name="plus" class="h-4 w-4" sw="2.2" />Eintrag anlegen</x-input.button>
        @endif
    </x-page-header>

    @if ($loadError)
        <x-callout title="PK95 DynDNS antwortet nicht" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @elseif (! $accounts)
        <x-callout title="Noch kein Konto" class="m-3" data-no-accounts>
            Ein Eintrag braucht ein Konto mit den Zugangsdaten des Anbieters.
            <x-slot:aktionen>
                <x-input.linkbutton :href="route('apps.page', [$installedApp, 'accounts'])" wire:navigate size="sm">Zu den Konten</x-input.linkbutton>
            </x-slot:aktionen>
        </x-callout>
    @endif

    @if ($editing !== null)
        <x-modal wire:key="entry-form-{{ $editing }}" submit="save" size="xl" :save-label="$saveLabel">
            <x-slot:title>{{ $dialogTitle }}</x-slot:title>
            <div class="mt-2 grid grid-cols-1 gap-4 md:grid-cols-2">
                <x-field label="Hostname" for="en-host" feld="form.hostname" :required="true"
                    :hilfe="$suffix !== '' ? 'Nur der Name vor '.$suffix.'.' : 'Der vollständige Name, z. B. home.example.com.'">
                    @if ($suffix !== '')
                        <div class="mt-1 flex" data-hostname-suffix="{{ $suffix }}">
                            <x-input.text id="en-host" feld="form.hostname" wire:model="form.hostname" maxlength="253" autocomplete="off" spellcheck="false" placeholder="home" class="min-w-0 flex-1 rounded-r-none font-mono" />
                            <span class="inline-flex items-center rounded-r-lg border border-l-0 border-gray-300 bg-gray-50 px-3 font-mono text-sm text-gray-600 dark:border-gray-700 dark:bg-gray-800 dark:text-gray-300">{{ $suffix }}</span>
                        </div>
                    @else
                        <x-input.text id="en-host" feld="form.hostname" wire:model="form.hostname" maxlength="253" autocomplete="off" spellcheck="false" placeholder="home.example.com" class="mt-1 w-full font-mono" />
                    @endif
                </x-field>
                <x-field label="Konto" for="en-account" feld="form.account_id" :required="true" :hilfe="$provider ? 'Anbieter: '.($provider['name'] ?? '') : null">
                    <x-input.select id="en-account" feld="form.account_id" wire:model.live="form.account_id" class="mt-1">
                        @foreach ($accounts as $a)
                            @php $full = in_array((string) $a['id'], $fullAccounts, true); @endphp
                            <option value="{{ $a['id'] }}" @disabled($full && (string) $a['id'] !== (string) ($form['account_id'] ?? ''))>{{ $a['name'] ?? '' }} ({{ Entries::providerName($providers, (string) ($a['provider'] ?? '')) }}){{ $full ? ' – kein weiterer Eintrag möglich' : '' }}</option>
                        @endforeach
                    </x-input.select>
                    @if ($chosenFull)
                        <x-slot:unten>
                            <p class="mt-1 text-xs text-amber-800 dark:text-amber-300" data-account-full>Mit einem {{ $provider['name'] ?? '' }}-Konto {{ (int) ($provider['max_entries'] ?? 0) === 1 ? 'ist nur ein Eintrag' : 'sind höchstens '.(int) ($provider['max_entries'] ?? 0).' Einträge' }} möglich. Bitte ein anderes Konto wählen oder ein eigenes anlegen.</p>
                        </x-slot:unten>
                    @endif
                </x-field>
                <x-field label="Adressen" for="en-version" feld="form.ip_version">
                    <x-input.select id="en-version" feld="form.ip_version" wire:model.live="form.ip_version" class="mt-1">
                        @foreach ($versions as $v)<option value="{{ $v }}">{{ Entries::IP_VERSIONS[$v] }}</option>@endforeach
                    </x-input.select>
                </x-field>
                @if ($withIpv6)
                    <x-field label="IPv6-Adresse" for="en-mode" feld="form.ipv6_mode">
                        <x-input.select id="en-mode" feld="form.ipv6_mode" wire:model.live="form.ipv6_mode" class="mt-1">
                            @foreach (Entries::IPV6_MODES as $v => $l)<option value="{{ $v }}">{{ $l }}</option>@endforeach
                        </x-input.select>
                    </x-field>
                @endif
                @if ($prefixMode)
                    <x-field label="Interface-ID des Geräts" for="en-iid" feld="form.ipv6_iid" :required="true" class="md:col-span-2"
                        hilfe="Die hinteren 64 Bit der IPv6-Adresse des Geräts, z. B. ::211:32ff:fe12:3456. Steht in der FRITZ!Box unter Heimnetz → Netzwerk → Gerät → IPv6-Interface-ID.">
                        <x-input.text id="en-iid" feld="form.ipv6_iid" wire:model.live.debounce.500ms="form.ipv6_iid" autocomplete="off" spellcheck="false" placeholder="::211:32ff:fe12:3456" class="mt-1 w-full font-mono" />
                        <x-slot:unten>
                            @if ($preview)
                                <p class="mt-1 text-xs text-gray-600 dark:text-gray-300" data-iid-preview>Mit dem aktuellen Präfix: <span class="font-mono">{{ $preview }}</span></p>
                            @elseif ($preview === '')
                                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400" data-iid-preview>Keine Vorschau: Die Interface-ID ist (noch) ungültig, oder es ist noch kein IPv6-Präfix bekannt.</p>
                            @endif
                        </x-slot:unten>
                    </x-field>
                @endif

                @include('modules.dyndns.partials.fields', ['fields' => Entries::plainFields((array) ($provider['entry_fields'] ?? [])), 'model' => 'form.options', 'idp' => 'en-opt'])

                <div class="md:col-span-2">
                    <x-input.checkbox wire:model="form.enabled" label="Eintrag aktiv" hilfe="Ausgeschaltet schickt PK95 DynDNS keine Aktualisierungen für diesen Namen." />
                </div>
            </div>
        </x-modal>
    @endif

    @if ($accounts && ! $loadError)
        <div class="mx-3 mt-2 flex flex-wrap items-center gap-2">
            <x-segments variant="chips" :options="Entries::FILTERS" :active="$state" model="state" label="Status" />
            @if (count($accounts) > 1)
                <x-input.select wire:model.live="account" aria-label="Konto" class="w-auto min-w-48 py-1.5 text-sm">
                    <option value="">Alle Konten</option>
                    @foreach ($accounts as $a)<option value="{{ $a['id'] }}">{{ $a['name'] ?? '' }}</option>@endforeach
                </x-input.select>
            @endif
        </div>

        <x-loading-area target="state, account">
            @if (! $entries)
                <x-emptystate :message="$filtered ? 'Keine Einträge mit diesem Filter.' : 'Noch keine Einträge.'" />
            @else
                <x-panel class="relative m-3 overflow-x-auto" polster="keins">
                    <table class="w-full text-left text-sm text-gray-900 dark:text-gray-100" data-entries>
                        <thead class="border-b border-gray-200 text-xs uppercase tracking-wide text-gray-500 dark:border-gray-700 dark:text-gray-400">
                            <tr><th class="px-4 py-3">Name</th><th class="hidden px-4 py-3 lg:table-cell">Adresse</th><th class="hidden px-4 py-3 sm:table-cell">Status</th>
                                <th class="hidden px-4 py-3 md:table-cell">Aktualisiert</th><th class="px-4 py-3"><span class="sr-only">Aktionen</span></th></tr>
                        </thead>
                        <tbody class="divide-y divide-gray-100 dark:divide-gray-700">
                            @foreach ($entries as $e)
                                @php
                                    $id = (int) $e['id'];
                                    $host = (string) ($e['hostname'] ?? '');
                                    $entryState = (string) ($e['state'] ?? '');
                                    [$stateLabel, $stateTone] = Entries::badge(Entries::ENTRY_STATES, $entryState);
                                    $reason = (string) ($e['block_reason'] ?? '');
                                    $targets = array_filter([(string) ($e['target']['ipv4'] ?? ''), (string) ($e['target']['ipv6'] ?? '')]);
                                @endphp
                                <tr wire:key="entry-{{ $id }}" data-entry="{{ $id }}">
                                    <td class="min-w-40 px-4 py-3 align-top">
                                        <button type="button" wire:click="edit({{ $id }})" class="text-left font-mono font-medium break-all text-cerulean-700 hover:underline dark:text-cerulean-300">{{ $host }}</button>
                                        <span class="block text-xs text-gray-500 dark:text-gray-400">
                                            {{ $accountNames[(int) ($e['account_id'] ?? 0)] ?? Entries::providerName($providers, (string) ($e['provider'] ?? '')) }} · {{ Entries::IP_VERSIONS[$e['ip_version'] ?? ''] ?? '' }}@if (($e['ipv6_mode'] ?? '') === 'prefix' && ($e['ip_version'] ?? '') !== 'ipv4'), Präfix + Interface-ID @endif
                                        </span>
                                        <span class="mt-1 block font-mono text-xs break-all text-gray-600 lg:hidden dark:text-gray-300">{{ implode(' · ', $targets) }}</span>
                                        <div class="mt-2 sm:hidden">@include('modules.dyndns.partials.entry-state', ['e' => $e, 'entryState' => $entryState, 'stateLabel' => $stateLabel, 'stateTone' => $stateTone, 'reason' => $reason, 'badge' => $badge])</div>
                                    </td>
                                    <td class="hidden px-4 py-3 align-top font-mono text-xs lg:table-cell">
                                        @forelse ($targets as $t)<span class="block break-all">{{ $t }}</span>@empty<span class="text-gray-500">–</span>@endforelse
                                    </td>
                                    <td class="hidden max-w-72 px-4 py-3 align-top sm:table-cell">
                                        @include('modules.dyndns.partials.entry-state', ['e' => $e, 'entryState' => $entryState, 'stateLabel' => $stateLabel, 'stateTone' => $stateTone, 'reason' => $reason, 'badge' => $badge])
                                    </td>
                                    <td class="hidden px-4 py-3 align-top text-xs text-gray-600 md:table-cell dark:text-gray-300" @if ($e['last_update_at'] ?? 0) data-tip="{{ Entries::when($e['last_update_at']) }}" @endif>
                                        {{ ($e['last_update_at'] ?? 0) ? Entries::ago($e['last_update_at']) : 'noch nie' }}
                                    </td>
                                    <td class="px-4 py-3 align-top max-sm:w-24">
                                        <div class="flex flex-wrap justify-end gap-2">
                                            @if ($entryState === 'blocked')
                                                <x-input.button type="button" size="sm" color="gray" class="whitespace-nowrap" wire:click="unblock({{ $id }}, {{ Js::from($host) }})">Sperre zurücksetzen</x-input.button>
                                            @elseif ($entryState !== 'disabled')
                                                <x-input.symbolknopf titel="Jetzt aktualisieren" wire:click="updateNow({{ $id }}, {{ Js::from($host) }})"><x-icon name="refresh" class="h-4 w-4" /></x-input.symbolknopf>
                                            @endif
                                            <x-input.symbolknopf titel="Verlauf" ton="grau" :href="route('apps.page', [$installedApp, 'history']).'?eintrag='.$id" wire:navigate><x-icon name="clock" class="h-4 w-4" /></x-input.symbolknopf>
                                            <x-input.symbolknopf titel="Bearbeiten" wire:click="edit({{ $id }})"><x-icon name="pencil" class="h-4 w-4" /></x-input.symbolknopf>
                                            <x-input.symbolknopf titel="Löschen" ton="rot"
                                                x-on:click="$store.confirm.ask({ title: 'Eintrag löschen?', text: {{ Js::from('PK95 DynDNS hält '.$host.' nicht mehr aktuell. Der DNS-Eintrag beim Anbieter bleibt, wie er ist.') }}, button: 'Löschen', ok: () => $wire.deleteEntry({{ $id }}, {{ Js::from($host) }}) })">
                                                <x-icon name="trash" class="h-4 w-4" />
                                            </x-input.symbolknopf>
                                        </div>
                                    </td>
                                </tr>
                            @endforeach
                        </tbody>
                    </table>
                </x-panel>
            @endif
        </x-loading-area>
    @endif
</div>
