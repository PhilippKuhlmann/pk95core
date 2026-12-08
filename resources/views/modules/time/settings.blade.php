@php
    use App\Modules\Time\Settings;
    use Illuminate\Support\Js;
    $card = 'font-DINPro-bold text-gray-900 dark:text-gray-100';
    $intro = 'mt-1 text-sm text-gray-500 dark:text-gray-400';
    $num = 'mt-1 w-32';
    $badge = 'inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium';
    $configured = ($network['ipv4'] ?? '') !== '';
    [$stateLabel, $stateTone] = Settings::badge(Settings::SERVER_STATES, $serverState);
@endphp

<div>
    <x-page-header title="Einstellungen" />

    @if ($loadError)
        <x-callout title="PK95 Time antwortet nicht" ton="gelb" class="m-3">
            {{ $loadError }}
            <x-slot:aktionen>
                <x-input.button type="button" color="gray" wire:click="retry"><x-icon name="refresh" class="h-4 w-4" />Erneut versuchen</x-input.button>
            </x-slot:aktionen>
        </x-callout>
    @endif

    @if ($loaded)
        {{-- the own address --}}
        <x-panel class="m-3" data-section="network">
            <div class="flex flex-wrap items-start justify-between gap-2">
                <div>
                    <div class="{{ $card }}">Netzwerk</div>
                    <p class="{{ $intro }}">Die eigene Adresse, auf der PK95 Time NTP beantwortet. Ändern startet chronyd neu: ein paar Sekunden ohne Antworten.</p>
                </div>
                @if ($serverState !== '')<span class="{{ $badge }} {{ $stateTone }}" data-server-state="{{ $serverState }}">{{ $stateLabel }}</span>@endif
            </div>
            @if ($wizardOpen)
                <div class="mt-4">
                    @include('modules.time.partials.network-wizard', ['submit' => 'saveAddress', 'submitLabel' => 'Adresse speichern', 'cancel' => 'closeWizard'])
                </div>
            @else
                @if ($configured)
                    <dl class="mt-3 grid grid-cols-1 gap-x-6 gap-y-1.5 text-sm sm:grid-cols-[auto_1fr]" data-network>
                        <dt class="text-gray-500 dark:text-gray-400">IPv4</dt><dd class="font-mono">{{ $network['ipv4'] }}</dd>
                        <dt class="text-gray-500 dark:text-gray-400">IPv6</dt><dd class="font-mono">{{ ($network['ipv6'] ?? '') !== '' ? $network['ipv6'] : '–' }}</dd>
                        <dt class="text-gray-500 dark:text-gray-400">Art</dt><dd>{{ ($network['ip_mode'] ?? '') === 'existing' ? 'In Proxmox eingerichtet' : 'Von PK95 Time angelegt' }}{{ ($network['defaults']['interface'] ?? '') !== '' ? ' (Schnittstelle '.$network['defaults']['interface'].')' : '' }}</dd>
                    </dl>
                @else
                    <p class="mt-3 text-sm text-amber-800 dark:text-amber-300" data-network-unconfigured>Noch keine Adresse: PK95 Time gleicht nur die Uhr ab und beantwortet keine Anfragen.</p>
                @endif
                <div class="mt-3 flex flex-wrap gap-2">
                    <x-input.button type="button" color="gray" wire:click="openWizard" data-open-wizard>{{ $configured ? 'Adresse ändern' : 'Adresse einrichten' }}</x-input.button>
                    @if ($configured)
                        <x-input.button type="button" color="gray"
                            x-on:click="$store.confirm.ask({ title: 'Adresse entfernen?', text: {{ Js::from('PK95 Time beantwortet dann keine Anfragen mehr'.(($network['ip_mode'] ?? '') === 'managed' ? ' und nimmt '.$network['ipv4'].' wieder von der Schnittstelle' : '').'. Die Uhr wird weiter abgeglichen.') }}, button: 'Entfernen', ok: () => $wire.removeNetwork() })"
                            data-remove-network>Adresse entfernen</x-input.button>
                    @endif
                </div>
                @if ($configured)
                    <form wire:submit="saveDnsName" class="mt-4 flex flex-wrap items-end gap-2" data-dns-name>
                        <x-field label="DNS-Name" for="tm-dnsname" feld="dns_name" hilfe="Für die Anleitungen unter „Clients einrichten“. Leer: die IPv4-Adresse.">
                            <x-input.text id="tm-dnsname" feld="dns_name" wire:model="dnsName" maxlength="253" autocomplete="off" spellcheck="false" placeholder="zeit.muster.internal" class="mt-1 w-full font-mono sm:w-80" />
                        </x-field>
                        <x-input.button class="mb-6">Speichern</x-input.button>
                        @if ($dnsSync && $dnsName === ($network['dns_name'] ?? ''))
                            @php
                                $foreign = collect($dnsSync['records'])->contains('adoptable', true);
                                [$dnsLabel, $dnsTone, $dnsTip] = match (true) {
                                    $dnsSync['state'] === 'ok' && ! $foreign => ['in PK95 DNS', 'bg-violet-100 text-violet-800 dark:bg-violet-900/70 dark:text-violet-100', 'Core legt den DNS-Eintrag an und passt ihn an, wenn sich Adresse oder Name ändern'],
                                    $dnsSync['state'] === 'ok', $dnsSync['state'] === 'conflict' => ['DNS: Eintrag nicht von Core', 'bg-amber-100 text-amber-800 dark:bg-amber-900/60 dark:text-amber-100', 'Unter „Clients einrichten“ lässt er sich von Core übernehmen'],
                                    $dnsSync['state'] === 'off' => ['DNS: Automatik aus', 'bg-gray-100 text-gray-700 dark:bg-gray-700 dark:text-gray-200', 'Lokale DNS-Einträge sind unter Automatik ausgeschaltet'],
                                    default => ['DNS: noch nicht eingetragen', 'bg-gray-100 text-gray-700 dark:bg-gray-700 dark:text-gray-200', $dnsSync['message'] ?? 'Core trägt den Namen beim nächsten Abgleich in PK95 DNS ein'],
                                };
                            @endphp
                            <span class="mb-8 inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium {{ $dnsTone }}" data-tip="{{ $dnsTip }}" data-dns-badge="{{ $dnsSync['state'] }}">{{ $dnsLabel }}</span>
                        @endif
                    </form>
                @endif
            @endif
        </x-panel>

        <div class="grid grid-cols-1 xl:grid-cols-2">
            {{-- access --}}
            <x-panel class="m-3" data-section="access">
                <div class="{{ $card }}">Zeitserver und Zugriff</div>
                <p class="{{ $intro }}">Welche Netze die Zeit bekommen. Gesperrte Netze gehen vor erlaubten. Gilt sofort, ohne Neustart.</p>
                <form wire:submit="saveServer('access')" class="mt-3 flex flex-col gap-4">
                    <x-input.checkbox wire:model="server.enabled" label="Zeitserver eingeschaltet" hilfe="Aus: PK95 Time gleicht nur die eigene Uhr ab und beantwortet keine Anfragen (startet chronyd neu)." />
                    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                        <x-field label="Erlaubte Netze" for="tm-allow" feld="server.allow" hilfe="Ein Netz pro Zeile (CIDR), höchstens 50. Eine einzelne Adresse gilt als /32 bzw. /128.">
                            <x-input.textarea id="tm-allow" feld="server.allow" rows="6" wire:model="server.allow" class="mt-1" />
                        </x-field>
                        <x-field label="Gesperrte Netze" for="tm-deny" feld="server.deny" hilfe="Ein Netz pro Zeile, höchstens 50.">
                            <x-input.textarea id="tm-deny" feld="server.deny" rows="6" wire:model="server.deny" class="mt-1" />
                        </x-field>
                    </div>
                    <div><x-input.button>Speichern</x-input.button></div>
                </form>
            </x-panel>

            {{-- rate limit --}}
            <x-panel class="m-3" data-section="ratelimit">
                <div class="{{ $card }}">Ratenlimit</div>
                <p class="{{ $intro }}">Schützt vor Clients, die zu oft fragen. Abgewiesene Anfragen stehen unter „Clients“. Speichern startet chronyd neu.</p>
                <form wire:submit="saveServer('ratelimit')" class="mt-3 flex flex-col gap-4">
                    <x-input.checkbox wire:model="server.ratelimit.enabled" label="Ratenlimit eingeschaltet" />
                    <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
                        <x-field label="Abstand" for="tm-rl-int" feld="server.ratelimit.interval" hilfe="Mindestabstand im Mittel als Zweierpotenz in Sekunden, −4 bis 12 (3 = 8 s)">
                            <x-input.text id="tm-rl-int" type="number" min="-4" max="12" feld="server.ratelimit.interval" wire:model="server.ratelimit.interval" class="{{ $num }}" />
                        </x-field>
                        <x-field label="Spitze" for="tm-rl-burst" feld="server.ratelimit.burst" hilfe="Anfragen, die kurz hintereinander erlaubt sind, 1 bis 255">
                            <x-input.text id="tm-rl-burst" type="number" min="1" max="255" feld="server.ratelimit.burst" wire:model="server.ratelimit.burst" class="{{ $num }}" />
                        </x-field>
                        <x-field label="Durchlass" for="tm-rl-leak" feld="server.ratelimit.leak" hilfe="Jede 2^n-te Anfrage wird trotzdem beantwortet, 0 bis 4">
                            <x-input.text id="tm-rl-leak" type="number" min="0" max="4" feld="server.ratelimit.leak" wire:model="server.ratelimit.leak" class="{{ $num }}" />
                        </x-field>
                    </div>
                    <div><x-input.button>Speichern</x-input.button></div>
                </form>
            </x-panel>

            {{-- local fallback --}}
            <x-panel class="m-3" data-section="local">
                <div class="{{ $card }}">Rückfallebene ohne Zeitquelle</div>
                <p class="{{ $intro }}">Ist keine Zeitquelle erreichbar, antwortet PK95 Time aus der eigenen Uhr, damit die Clients sich nicht auseinanderlaufen. Speichern startet chronyd neu.</p>
                <form wire:submit="saveServer('local')" class="mt-3 flex flex-col gap-4">
                    <x-input.checkbox wire:model="server.local.enabled" label="Aus der eigenen Uhr antworten" hilfe="Aus: ohne Zeitquelle bekommen die Clients keine Zeit." />
                    <x-field label="Stratum" for="tm-local-stratum" feld="server.local.stratum" hilfe="1 bis 15, Standard 10: Clients bevorzugen jede echte Quelle.">
                        <x-input.text id="tm-local-stratum" type="number" min="1" max="15" feld="server.local.stratum" wire:model="server.local.stratum" class="{{ $num }}" />
                    </x-field>
                    <x-input.checkbox wire:model="server.local.orphan" label="Orphan-Modus" hilfe="Mehrere Server mit Rückfallebene einigen sich auf eine gemeinsame Zeit." />
                    <div><x-input.button>Speichern</x-input.button></div>
                </form>
            </x-panel>

            {{-- app settings --}}
            <x-panel class="m-3" data-section="settings">
                <div class="{{ $card }}">Meldungen und Statistik</div>
                <p class="{{ $intro }}">Wann PK95 Time Ereignisse meldet und wie lange es Zahlen aufhebt.</p>
                <form wire:submit="saveSettings" class="mt-3 flex flex-col gap-4">
                    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
                        @foreach (Settings::SETTINGS as $key => [$title, $help, $min, $max])
                            <x-field :label="$title" :for="'tm-'.$key" :feld="'s.'.$key" :hilfe="$help">
                                <x-input.text :id="'tm-'.$key" type="number" :min="$min" :max="$max" :feld="'s.'.$key" wire:model="s.{{ $key }}" class="{{ $num }}" />
                            </x-field>
                        @endforeach
                    </div>
                    <x-input.checkbox wire:model="s.resolve_client_names" label="Namen der Clients auflösen" hilfe="Rückwärtsauflösung (DNS) der Client-Adressen, eine Stunde zwischengespeichert." />
                    <div><x-input.button>Speichern</x-input.button></div>
                </form>
            </x-panel>
        </div>
    @endif
</div>
