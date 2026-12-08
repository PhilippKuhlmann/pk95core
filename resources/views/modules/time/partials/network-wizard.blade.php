{{--
    PK95 Time: the own server address (Concerns\NetworkWizard). Like PK95 File's server address:
    managed (the app adds it to the interface) or existing (configured in Proxmox), IPv4 required,
    IPv6 optional, each checked with "Prüfen". $submit: Livewire method of the form, $submitLabel,
    $cancel: method that closes it (optional).
--}}
@php
    use App\Modules\Time\Overview;
    $d = $netDefaults;
    $existing = $net['ip_mode'] === 'existing';
    $hostV4 = Overview::hostIps($d, 4);
    $hostV6 = Overview::hostIps($d, 6);
    $prefixes6 = array_values(array_map('strval', (array) ($d['prefixes6'] ?? [])));
    $ok = 'text-green-700 dark:text-green-300';
    $bad = 'text-rose-700 dark:text-rose-300';
    $warnTone = 'text-amber-800 dark:text-amber-300';
@endphp

<form wire:submit="{{ $submit }}" class="grid grid-cols-1 gap-4 sm:grid-cols-2" data-network-form>
    <x-field label="Adresse" for="tm-ipmode" feld="net.ip_mode" class="sm:col-span-2">
        <x-input.select id="tm-ipmode" feld="net.ip_mode" wire:model.live="net.ip_mode" class="mt-1 sm:w-auto">
            @foreach (Overview::IP_MODES as $v => $l)<option value="{{ $v }}">{{ $l }}</option>@endforeach
        </x-input.select>
    </x-field>

    @foreach (['ipv4' => 'IPv4-Adresse des Zeitservers', 'ipv6' => 'IPv6-Adresse (optional)'] as $family => $title)
        @php $check = $ipChecks[$family] ?? null; $list = $family === 'ipv4' ? $hostV4 : $hostV6; @endphp
        <x-field :label="$title" :for="'tm-'.$family" :feld="'net.'.$family" :required="$family === 'ipv4'">
            <div class="mt-1 flex flex-wrap gap-2">
                @if ($existing)
                    <x-input.select :id="'tm-'.$family" :feld="'net.'.$family" wire:model.live="net.{{ $family }}" class="w-full font-mono sm:w-64">
                        @if ($family === 'ipv6')<option value="">Ohne IPv6</option>@endif
                        @forelse ($list as $ip)<option value="{{ $ip }}">{{ $ip }}</option>@empty @if ($family === 'ipv4')<option value="">Keine Adresse im LXC</option>@endif @endforelse
                        @if ($net[$family] !== '' && ! in_array($net[$family], $list, true))<option value="{{ $net[$family] }}">{{ $net[$family] }} (nicht im LXC)</option>@endif
                    </x-input.select>
                @else
                    <x-input.text :id="'tm-'.$family" :feld="'net.'.$family" wire:model.blur="net.{{ $family }}" autocomplete="off" spellcheck="false"
                        :placeholder="$family === 'ipv4' ? '192.168.1.123' : '2001:db8:5:1::123'" class="w-full font-mono sm:w-64" />
                @endif
                <x-input.button type="button" size="feld" color="gray" wire:click="checkIp('{{ $family }}')" wire:loading.attr="disabled" wire:target="checkIp" data-ip-check="{{ $family }}">Prüfen</x-input.button>
            </div>
            <x-slot:unten>
                @if ($check)
                    <p @class(['mt-1 flex items-start gap-1.5 text-sm', $ok => $check['ok'] && ! $check['port_in_use'], $warnTone => $check['ok'] && $check['port_in_use'], $bad => ! $check['ok']])
                        data-ip-result="{{ ! $check['ok'] ? 'taken' : ($check['port_in_use'] ? 'port' : 'ok') }}">
                        <x-icon :name="$check['ok'] && ! $check['port_in_use'] ? 'check' : ($check['ok'] ? 'warn' : 'x')" class="mt-0.5 h-4 w-4 shrink-0" sw="2" />
                        <span>
                            {{ $check['message'] !== '' ? $check['message'] : ($check['ok'] ? 'Die Adresse '.$check['ip'].' ist frei.' : 'Die Adresse '.$check['ip'].' ist nicht frei.') }}
                            @if ($check['ok'] && $check['port_in_use'])
                                Speichern geht trotzdem; der Zeitserver antwortet erst, wenn der Port frei ist (siehe unten).
                            @endif
                        </span>
                    </p>
                @endif
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400" @if ($family === 'ipv4') data-ip-source @endif>
                    @if ($family === 'ipv4')
                        @if ($existing)
                            Eine Adresse, die in Proxmox schon am LXC eingerichtet ist (etwa auf net1).
                        @elseif (($d['ipv4_source'] ?? '') === 'env')
                            Vorschlag aus der Einstellung PK95TIME_DEFAULT_IP von PK95 Core.
                        @elseif (($d['ipv4_source'] ?? '') === 'probe')
                            Vorschlag: die erste freie Adresse nach der des LXC. Sie muss außerhalb des DHCP-Bereichs des Routers liegen.
                        @else
                            Keine freie Adresse gefunden. Trage eine Adresse außerhalb des DHCP-Bereichs ein.
                        @endif
                        @if (($d['subnet4'] ?? '') !== '') Netz {{ $d['subnet4'] }}{{ ($d['interface'] ?? '') !== '' ? ' auf '.$d['interface'] : '' }}. @endif
                    @elseif ($existing)
                        Leer lassen für nur IPv4.
                    @elseif ($prefixes6)
                        Eine freie Adresse in {{ implode(', ', $prefixes6) }}. Leer lassen für nur IPv4.
                    @else
                        Die Schnittstelle hat kein IPv6-Präfix. Leer lassen für nur IPv4.
                    @endif
                </p>
            </x-slot:unten>
        </x-field>
    @endforeach

    <x-field label="DNS-Name (optional)" for="tm-dns" feld="net.dns_name" class="sm:col-span-2"
        hilfe="Erscheint in den Anleitungen unter „Clients einrichten“, z. B. zeit.muster.internal. PK95 Time legt keinen DNS-Eintrag an; das geht dort mit PK95 DNS.">
        <x-input.text id="tm-dns" feld="net.dns_name" wire:model.blur="net.dns_name" maxlength="253" autocomplete="off" spellcheck="false" placeholder="zeit.muster.internal" class="mt-1 w-full font-mono sm:w-96" />
    </x-field>

    <div class="flex flex-wrap justify-end gap-2 sm:col-span-2">
        @if ($cancel ?? null)
            <x-input.button type="button" color="gray" wire:click="{{ $cancel }}">Abbrechen</x-input.button>
        @endif
        <x-input.button type="submit" wire:loading.attr="disabled" wire:target="{{ $submit }}" data-save-network>{{ $submitLabel }}</x-input.button>
    </div>
</form>
