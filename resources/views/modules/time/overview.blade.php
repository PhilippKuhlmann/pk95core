@php
    use App\Modules\Time\Overview;
    $badge = 'inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium';
    $label = 'text-xs uppercase tracking-wide text-gray-500 dark:text-gray-400';
    $card = 'font-DINPro-bold text-gray-900 dark:text-gray-100';
    $sync = (array) ($status['sync'] ?? []);
    $server = (array) ($status['server'] ?? []);
    $chronyd = (array) ($status['chronyd'] ?? []);
    $warnings = array_values(array_filter((array) ($status['warnings'] ?? []), 'is_array'));
    [$syncLabel, $syncTone] = Overview::badge(Overview::SYNC_STATES, (string) ($sync['state'] ?? ''));
    [$serverLabel, $serverTone] = Overview::badge(Overview::SERVER_STATES, (string) ($server['state'] ?? ''));
    $chronydState = (string) ($chronyd['state'] ?? '');
@endphp

<div @unless ($unconfigured) wire:poll.30s @endunless>
    <x-page-header title="Übersicht">
        <x-slot:sub>Zeitserver (NTP) für das LAN: wie gut die Uhr abgeglichen ist und ob der Server antwortet.</x-slot:sub>
    </x-page-header>

    @if ($loadError)
        <x-callout title="PK95 Time antwortet nicht" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @elseif ($status)
        @include('modules.time.partials.warnings', ['warnings' => $warnings, 'here' => 'overview'])

        @if ($unconfigured)
            <x-panel class="m-3 max-w-3xl" data-setup>
                <div class="text-lg font-CoconPro text-gray-900 dark:text-gray-100">Zeitserver einrichten</div>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                    PK95 Time beantwortet NTP-Anfragen auf einer eigenen IP-Adresse im LAN, nicht auf der des LXC: Port 123 des LXC
                    kann schon belegt sein (etwa vom chrony in PK95 AD). Bis die Adresse steht, gleicht PK95 Time nur die Uhr ab.
                </p>
                @if ($networkError)
                    <x-callout title="Die Netzwerkdaten fehlen" ton="gelb" class="mt-4">{{ $networkError }}</x-callout>
                @else
                    <div class="mt-4">
                        @include('modules.time.partials.network-wizard', ['submit' => 'setup', 'submitLabel' => 'Zeitserver einrichten'])
                    </div>
                @endif
            </x-panel>
        @endif

        <div class="m-3 grid grid-cols-1 gap-3 md:grid-cols-3">
            {{-- synchronisation --}}
            <x-panel data-sync>
                <div class="flex items-start justify-between gap-2">
                    <span class="{{ $label }}">Synchronisation</span>
                    <span class="{{ $badge }} {{ $syncTone }}" data-sync-state="{{ $sync['state'] ?? '' }}">{{ $syncLabel }}</span>
                </div>
                <p class="mt-2 text-lg font-medium break-all text-gray-900 dark:text-gray-100" data-reference>{{ ($sync['reference'] ?? '') !== '' ? $sync['reference'] : 'Keine Referenz' }}</p>
                @if (($sync['reference_ip'] ?? '') !== '' && ($sync['reference_ip'] ?? '') !== ($sync['reference'] ?? ''))
                    <p class="font-mono text-xs text-gray-500 dark:text-gray-400">{{ $sync['reference_ip'] }}</p>
                @endif
                <dl class="mt-2 space-y-0.5 text-xs text-gray-500 dark:text-gray-400">
                    <div>Stratum {{ (int) ($sync['stratum'] ?? 0) ?: '–' }} · Schaltsekunde: {{ Overview::LEAP[$sync['leap'] ?? ''] ?? ($sync['leap'] ?? '–') }}</div>
                    <div @if ($sync['last_sync_at'] ?? 0) data-tip="{{ Overview::when($sync['last_sync_at']) }}" @endif>Letzter Abgleich: {{ ($sync['last_sync_at'] ?? 0) ? Overview::ago($sync['last_sync_at']) : 'noch keiner' }}</div>
                    @if ($sync['since'] ?? 0)<div data-tip="{{ Overview::when($sync['since']) }}">In diesem Zustand seit {{ Overview::ago($sync['since']) }}</div>@endif
                    <div>chronyd {{ Overview::CHRONYD_STATES[$chronydState] ?? ($chronydState !== '' ? $chronydState : '–') }}{{ ($chronyd['version'] ?? '') !== '' ? ' · Version '.$chronyd['version'] : '' }}</div>
                </dl>
                @if (($chronyd['last_exit'] ?? '') !== '' && $chronydState !== 'running')
                    <p class="mt-2 text-xs text-rose-700 dark:text-rose-300">Zuletzt beendet: {{ $chronyd['last_exit'] }}</p>
                @endif
            </x-panel>

            {{-- the host clock --}}
            <x-panel data-clock>
                <div class="flex items-start justify-between gap-2">
                    <span class="{{ $label }}">Uhr des Proxmox-Hosts</span>
                    @if ($skew !== null)
                        @include('modules.ad.partials.clock', ['skew' => $skew, 'class' => 'text-sm font-DINPro-bold text-gray-900 dark:text-gray-100'])
                    @endif
                </div>
                <p class="mt-2 text-lg font-DINPro-bold text-gray-900 tabular-nums dark:text-gray-100" data-offset>{{ Overview::signedMs($sync['offset_ms'] ?? null) }}
                    <span class="text-sm font-normal text-gray-500 dark:text-gray-400">Abweichung</span></p>
                <dl class="mt-2 space-y-0.5 text-xs text-gray-500 dark:text-gray-400">
                    <div>Schwankung (RMS) {{ Overview::ms((float) ($sync['rms_offset_ms'] ?? 0)) }}</div>
                    <div>Frequenz {{ Overview::ppm($sync['frequency_ppm'] ?? null) }}</div>
                    @if ($skew !== null)
                        <div data-skew="{{ $skew }}">Uhr der App gegenüber PK95 Core: {{ Overview::signedMs($skew) }}</div>
                    @endif
                </dl>
            </x-panel>

            {{-- the server --}}
            <x-panel data-server>
                <div class="flex items-start justify-between gap-2">
                    <span class="{{ $label }}">Zeitserver</span>
                    <span class="{{ $badge }} {{ $serverTone }}" data-server-state="{{ $server['state'] ?? '' }}">{{ $serverLabel }}</span>
                </div>
                <ul class="mt-2 space-y-1.5 text-sm">
                    @foreach (['ipv4' => 'IPv4', 'ipv6' => 'IPv6'] as $family => $name)
                        @php $a = is_array($server[$family] ?? null) ? $server[$family] : null; @endphp
                        @if ($a && ($a['address'] ?? '') !== '')
                            <li data-address="{{ $family }}">
                                <span class="inline-flex items-center gap-1.5">
                                    <span @class(['h-2 w-2 shrink-0 rounded-full', 'bg-green-500' => $a['listening'] ?? false, 'bg-rose-500' => ! ($a['listening'] ?? false)])
                                        data-tip="{{ ($a['listening'] ?? false) ? 'antwortet' : (($a['present'] ?? false) ? 'antwortet nicht' : 'nicht vorhanden') }}"></span>
                                    <span class="text-xs text-gray-500 dark:text-gray-400">{{ $name }}</span>
                                </span>
                                <x-copy :value="$a['address']" class="font-mono break-all text-gray-900 dark:text-gray-100" />
                                @if (($a['error'] ?? '') !== '')
                                    <p class="text-xs text-rose-700 dark:text-rose-300" data-address-error>{{ $a['error'] }}</p>
                                @endif
                            </li>
                        @endif
                    @endforeach
                </ul>
                @if (($server['message'] ?? '') !== '')
                    <p class="mt-2 text-xs text-gray-600 dark:text-gray-300" data-server-message>{{ $server['message'] }}</p>
                @endif
                <dl class="mt-2 space-y-0.5 text-xs text-gray-500 dark:text-gray-400">
                    @if (($server['ip_mode'] ?? '') !== '' && ! $unconfigured)
                        <div>{{ ($server['ip_mode'] ?? '') === 'existing' ? 'Adresse aus Proxmox' : 'Adresse von PK95 Time angelegt' }}{{ ($server['interface'] ?? '') !== '' ? ' · '.$server['interface'] : '' }}</div>
                    @endif
                </dl>
                @if (($server['state'] ?? '') === 'port_in_use')
                    <p class="mt-2 text-xs text-amber-800 dark:text-amber-300" data-port-hint>
                        Meist hält ein anderes chrony Port 123 auf allen Adressen (0.0.0.0:123), etwa das von PK95 AD. Es darf nur die Adresse des
                        Domänencontrollers binden oder gar keinen Server-Port (<span class="font-mono">port 0</span>).
                    </p>
                @endif
            </x-panel>
        </div>

        <p class="mx-3 flex gap-2 text-xs text-gray-500 dark:text-gray-400" data-clock-note>
            <x-icon name="info" class="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>PK95 Time stellt die Uhr nicht (chronyd läuft mit <span class="font-mono">-x</span>, ein LXC darf die Uhr nicht setzen): Die Uhr stellt der
                Proxmox-Host. PK95 Time misst sie gegen die Zeitquellen und gibt die korrigierte Zeit weiter. Die Abweichung zeigt also, wie gut der Proxmox-Host
                seine Uhr hält.</span>
        </p>

        {{-- offset history --}}
        <x-panel class="m-3" data-offset-history>
            <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="{{ $card }}">Abweichung im Zeitverlauf</div>
                <x-segments :options="Overview::RANGES" :active="$range" action="setRange" label="Zeitraum" />
            </div>
            @if ($statsError)
                <p class="mt-2 text-sm text-amber-800 dark:text-amber-300">{{ $statsError }}</p>
            @elseif (! $offsets)
                <p class="mt-2 text-sm text-gray-500 dark:text-gray-400">Noch keine Messwerte.</p>
            @else
                @include('modules.time.partials.offset-chart', ['offsets' => $offsets, 'range' => $range])
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">Positiv: die Uhr des Proxmox-Hosts geht vor. Orange Punkte: ohne Zeitquelle (lokale Uhr oder nicht synchron).</p>
            @endif
        </x-panel>
    @endif
</div>
