@php
    use App\Modules\Dyndns\Accounts;
    use Illuminate\Support\Js;
    $badge = 'inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium';
    $isNew = $editing === 'new';
    $dialogTitle = $isNew ? 'Konto anlegen' : 'Konto „'.$form['name'].'“';
    $saveLabel = $isNew ? 'Anlegen' : 'Speichern';
    $plain = Accounts::plainFields($fields);
    $secret = Accounts::secretFields($fields);
@endphp

<div>
    <x-page-header title="Konten">
        <x-slot:sub>Die Zugangsdaten je Anbieter. Ein Konto kann mehrere Einträge versorgen, z. B. ein Cloudflare-Token für mehrere Namen.</x-slot:sub>
        @if ($editing === null && $providers)
            <x-input.button type="button" wire:click="create"><x-icon name="plus" class="h-4 w-4" sw="2.2" />Konto anlegen</x-input.button>
        @endif
    </x-page-header>

    @if ($loadError)
        <x-callout title="PK95 DynDNS antwortet nicht" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @endif

    @if ($tested)
        @php $testTone = $tested['ok'] === true ? 'blau' : 'gelb'; @endphp
        <x-callout :title="'Verbindung „'.$tested['account'].'“: '.match ($tested['ok']) { true => 'in Ordnung', false => 'abgelehnt', default => 'nicht prüfbar' }"
            :ton="$testTone" class="m-3" data-test-result="{{ json_encode($tested['ok']) }}">
            {{ $tested['message'] }}
            <x-slot:aktionen>
                <x-input.symbolknopf titel="Hinweis schließen" ton="grau" wire:click="closeTest"><x-icon name="x" class="h-4 w-4" /></x-input.symbolknopf>
            </x-slot:aktionen>
        </x-callout>
    @endif

    @if ($editing !== null)
        <x-modal wire:key="account-form-{{ $editing }}" submit="save" :secrets="true" size="xl" :save-label="$saveLabel">
            <x-slot:title>{{ $dialogTitle }}</x-slot:title>
            <div class="mt-2 grid grid-cols-1 gap-4 md:grid-cols-2">
                <x-field label="Name" for="acc-name" feld="form.name" hilfe="Zum Wiedererkennen, z. B. „Cloudflare privat“." :required="true">
                    <x-input.text id="acc-name" feld="form.name" wire:model="form.name" maxlength="60" class="mt-1 w-full" />
                </x-field>
                <x-field label="Anbieter" for="acc-provider" feld="form.provider" :hilfe="$isNew ? null : 'Lässt sich nicht ändern.'">
                    @if ($isNew)
                        <x-input.select id="acc-provider" feld="form.provider" wire:model.live="form.provider" class="mt-1">
                            @foreach ($providers as $id => $p)<option value="{{ $id }}">{{ $p['name'] ?? $id }}</option>@endforeach
                        </x-input.select>
                    @else
                        <p class="mt-1 flex min-h-[42px] items-center text-sm text-gray-900 dark:text-gray-100">{{ Accounts::providerName($providers, $form['provider']) }}</p>
                    @endif
                </x-field>
                @if (($provider['help'] ?? '') !== '' || ($provider['docs_url'] ?? '') !== '')
                    <p class="text-sm text-gray-600 md:col-span-2 dark:text-gray-300" data-provider-help>
                        {{ $provider['help'] ?? '' }}
                        @if (($provider['docs_url'] ?? '') !== '')
                            <a href="{{ $provider['docs_url'] }}" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-0.5 font-medium text-cerulean-700 hover:underline dark:text-cerulean-300">Anleitung des Anbieters<x-icon name="external" class="h-3.5 w-3.5" /></a>
                        @endif
                    </p>
                @endif

                @include('modules.dyndns.partials.fields', ['fields' => $plain, 'model' => 'form.config', 'idp' => 'acc-config'])

                @foreach ($secret as $f)
                    @php $key = (string) $f['key']; $required = (bool) ($f['required'] ?? false); @endphp
                    <x-field :label="$f['label'] ?? $key" :for="'acc-secret-'.$key" :feld="'form.secrets.'.$key" :required="$required"
                        :hilfe="($f['help'] ?? '') !== '' ? $f['help'] : null" :class="($f['type'] ?? '') === 'text' ? 'md:col-span-2' : ''" wire:key="acc-secret-{{ $editing }}-{{ $key }}">
                        <x-input.secret :name="$key" :id="'acc-secret-'.$key" :feld="'form.secrets.'.$key" :multiline="($f['type'] ?? '') === 'text'"
                            :set="! $isNew && ($secretSet[$key] ?? false)" :open="$secretOpen[$key] ?? false" :cleared="$secretClear[$key] ?? false"
                            :change="'changeSecret('.Js::from($key).')'" :restore="'keepSecret('.Js::from($key).')'"
                            :remove="$required ? null : 'clearSecret('.Js::from($key).')'" :placeholder="! $isNew && ($secretSet[$key] ?? false) ? 'Neuer Wert' : null" />
                    </x-field>
                @endforeach
            </div>
            @unless ($isNew)
                <p class="mt-3 text-xs text-gray-500 dark:text-gray-400">Geänderte Zugangsdaten heben eine Sperre wegen abgelehnter Anmeldung auf; die Einträge werden bei der nächsten Prüfung aktualisiert.</p>
            @endunless
        </x-modal>
    @endif

    @if (! $accounts && ! $loadError)
        <x-emptystate message="Noch keine Konten. Lege zuerst ein Konto mit den Zugangsdaten deines Anbieters an." />
    @elseif ($accounts)
        <x-panel class="relative m-3 overflow-x-auto" polster="keins">
            <table class="w-full text-left text-sm text-gray-900 dark:text-gray-100" data-accounts>
                <thead class="border-b border-gray-200 text-xs uppercase tracking-wide text-gray-500 dark:border-gray-700 dark:text-gray-400">
                    <tr><th class="px-4 py-3">Name</th><th class="hidden px-4 py-3 md:table-cell">Anbieter</th><th class="hidden px-4 py-3 sm:table-cell">Einträge</th>
                        <th class="px-4 py-3">Status</th><th class="px-4 py-3"><span class="sr-only">Aktionen</span></th></tr>
                </thead>
                <tbody class="divide-y divide-gray-100 dark:divide-gray-700">
                    @foreach ($accounts as $a)
                        @php
                            [$stateLabel, $stateTone] = Accounts::badge(Accounts::ACCOUNT_STATES, (string) ($a['state'] ?? ''));
                            $providerName = Accounts::providerName($providers, (string) ($a['provider'] ?? ''));
                            $canTest = (bool) ($providers[$a['provider'] ?? '']['can_test'] ?? false);
                            $count = (int) ($a['entries'] ?? 0);
                        @endphp
                        <tr wire:key="account-{{ $a['id'] }}" data-account="{{ $a['id'] }}">
                            <td class="min-w-40 px-4 py-3 align-top">
                                <button type="button" wire:click="edit({{ (int) $a['id'] }})" class="text-left font-DINPro-bold text-cerulean-700 hover:underline dark:text-cerulean-300">{{ $a['name'] ?? '' }}</button>
                                <span class="block text-xs text-gray-500 md:hidden dark:text-gray-400">{{ $providerName }}</span>
                            </td>
                            <td class="hidden px-4 py-3 align-top md:table-cell">{{ $providerName }}</td>
                            <td class="hidden px-4 py-3 align-top tabular-nums sm:table-cell">{{ $count }}</td>
                            <td class="px-4 py-3 align-top">
                                <span class="{{ $badge }} {{ $stateTone }}" data-state="{{ $a['state'] ?? '' }}">{{ $stateLabel }}</span>
                                @if (($a['state_message'] ?? '') !== '')
                                    <span class="mt-1 block max-w-80 text-xs text-rose-700 dark:text-rose-300">{{ $a['state_message'] }}</span>
                                @endif
                            </td>
                            <td class="px-4 py-3 align-top">
                                <div class="flex justify-end gap-2">
                                    @if ($canTest)
                                        <x-input.button type="button" size="sm" color="gray" wire:click="test({{ (int) $a['id'] }}, {{ Js::from($a['name'] ?? '') }})"
                                            wire:loading.attr="disabled" wire:target="test({{ (int) $a['id'] }}, {{ Js::from($a['name'] ?? '') }})" class="whitespace-nowrap">Verbindung testen</x-input.button>
                                    @endif
                                    <x-input.symbolknopf titel="Bearbeiten" wire:click="edit({{ (int) $a['id'] }})"><x-icon name="pencil" class="h-4 w-4" /></x-input.symbolknopf>
                                    <x-input.symbolknopf titel="Löschen" ton="rot"
                                        x-on:click="$store.confirm.ask({ title: 'Konto löschen?', text: {{ Js::from('Das Konto „'.($a['name'] ?? '').'“ und seine Zugangsdaten werden gelöscht.'.($count > 0 ? ' Es wird noch von '.($count === 1 ? 'einem Eintrag' : $count.' Einträgen').' verwendet.' : '')) }}, button: 'Löschen', ok: () => $wire.deleteAccount({{ (int) $a['id'] }}, {{ Js::from($a['name'] ?? '') }}) })">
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
</div>
