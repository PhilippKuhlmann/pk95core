@php
    use App\Modules\Time\ClientSetup;
    $card = 'font-DINPro-bold text-gray-900 dark:text-gray-100';
    $intro = 'mt-1 text-sm text-gray-600 dark:text-gray-300';
    $ready = (bool) ($setup['ready'] ?? false);
    $ipv4 = (string) ($setup['ipv4'] ?? '');
    $ipv6 = (string) ($setup['ipv6'] ?? '');
    $dnsName = (string) ($setup['dns_name'] ?? '');
    // names for the systems that resolve them, the IPv4 address for router and DHCP
    $addr = $dnsName !== '' ? $dnsName : $ipv4;
    $allow = array_values(array_map('strval', (array) ($setup['allow'] ?? [])));
    $badge = 'inline-flex items-center rounded px-1.5 py-0.5 text-xs font-medium';
@endphp

<div>
    <x-page-header title="Clients einrichten">
        <x-slot:sub>So holen sich Rechner, Server und Router die Zeit von PK95 Time.</x-slot:sub>
    </x-page-header>

    @if ($loadError)
        <x-callout title="PK95 Time antwortet nicht" ton="gelb" class="m-3">{{ $loadError }}</x-callout>
    @elseif ($setup && ! $ready)
        <x-callout title="Der Zeitserver antwortet noch nicht" ton="gelb" class="m-3" data-not-ready>
            {{ ($setup['message'] ?? '') !== '' ? $setup['message'] : 'Der Zeitserver beantwortet noch keine Anfragen.' }}
            <x-slot:aktionen>
                <x-input.linkbutton :href="route('apps.page', [$installedApp, 'overview'])" wire:navigate size="sm">Zur Übersicht</x-input.linkbutton>
            </x-slot:aktionen>
        </x-callout>
    @elseif ($setup)
        {{-- the server --}}
        <x-panel class="m-3" data-server-address>
            <div class="{{ $card }}">Adresse des Zeitservers</div>
            <dl class="mt-2 grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-[auto_1fr]">
                @if ($dnsName !== '')
                    <dt class="text-gray-500 dark:text-gray-400">DNS-Name</dt><dd><x-copy :value="$dnsName" class="font-mono" /></dd>
                @endif
                <dt class="text-gray-500 dark:text-gray-400">IPv4</dt><dd><x-copy :value="$ipv4" class="font-mono" /></dd>
                @if ($ipv6 !== '')
                    <dt class="text-gray-500 dark:text-gray-400">IPv6</dt><dd><x-copy :value="$ipv6" class="font-mono" /></dd>
                @endif
                <dt class="text-gray-500 dark:text-gray-400">Port</dt><dd class="font-mono">{{ (int) ($setup['port'] ?? 123) }}/udp</dd>
                <dt class="text-gray-500 dark:text-gray-400">Erlaubte Netze</dt>
                <dd class="font-mono text-xs" data-allow>{{ $allow ? implode(', ', $allow) : '–' }}</dd>
            </dl>
            <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
                Nur Clients aus den erlaubten Netzen bekommen eine Antwort (<a href="{{ route('apps.page', [$installedApp, 'settings']) }}" wire:navigate class="text-cerulean-700 hover:underline dark:text-cerulean-300">Einstellungen</a>).
                In den Anleitungen steht {{ $dnsName !== '' ? 'der DNS-Name' : 'die IPv4-Adresse' }}@if ($ipv6 !== ''); statt dessen geht auch die IPv6-Adresse <span class="font-mono">{{ $ipv6 }}</span>@endif.
                @if ($dnsName === '') Mit einem DNS-Namen (Einstellungen → Netzwerk) lassen sich die Clients später leichter umziehen. @endif
            </p>
            @if (! ($setup['synchronized'] ?? true))
                <p class="mt-2 text-sm text-amber-800 dark:text-amber-300" data-not-synced>PK95 Time ist gerade nicht mit einer Zeitquelle synchron (Stratum {{ (int) ($setup['stratum'] ?? 0) }}). Clients bekommen trotzdem eine Antwort, aber keine verlässliche.</p>
            @endif

            {{-- PK95 DNS: Core keeps the records itself (TimeDns) --}}
            @if ($dns)
                @php
                    $dnsLink = route('apps.page', [$dns['app'], 'records']);
                    $adoptable = collect($dns['records'])->contains('adoptable', true);
                @endphp
                <div class="mt-4 rounded-lg border border-gray-200 p-3 text-sm dark:border-gray-700" data-dns data-dns-sync="{{ $dns['state'] }}">
                    <div class="flex flex-wrap items-center gap-2 font-medium text-gray-900 dark:text-gray-100">
                        DNS-Eintrag in PK95 DNS
                        @if ($dns['state'] === 'ok' && ! $adoptable)
                            <span class="{{ $badge }} bg-violet-100 text-violet-800 dark:bg-violet-900/70 dark:text-violet-100" data-tip="Core legt den Eintrag an und passt ihn an, wenn sich Adresse oder Name von PK95 Time ändern">automatisch</span>
                        @endif
                    </div>
                    @if ($dns['state'] === 'off')
                        <p class="mt-1 text-gray-600 dark:text-gray-300">Lokale DNS-Einträge sind unter <a href="{{ route('automation') }}" wire:navigate class="text-cerulean-700 hover:underline dark:text-cerulean-300">Automatik</a> ausgeschaltet. Core legt für {{ $dnsName }} keinen Eintrag an.</p>
                    @elseif (in_array($dns['state'], ['dns_stopped', 'no_dns'], true))
                        <p class="mt-1 text-gray-600 dark:text-gray-300">PK95 DNS läuft gerade nicht. Core legt den Eintrag an, sobald DNS wieder läuft.</p>
                    @elseif ($dns['state'] === 'error')
                        <p class="mt-1 text-amber-800 dark:text-amber-300">{{ $dns['message'] }}</p>
                    @elseif ($dns['records'] !== [])
                        <ul class="mt-1 space-y-0.5">
                            @foreach ($dns['records'] as $type => $r)
                                <li class="flex flex-wrap items-center gap-2" data-dns-record="{{ $type }}" data-dns-state="{{ $r['adoptable'] && $r['state'] === 'ok' ? 'foreign' : $r['state'] }}">
                                    <span class="font-mono">{{ $type }} {{ $dnsName }} → {{ $r['value'] }}</span>
                                    @if ($r['state'] === 'ok' && ! $r['adoptable'])
                                        <span class="{{ $badge }} {{ ClientSetup::TONES['green'] }}">von Core gepflegt</span>
                                    @elseif ($r['state'] === 'ok')
                                        <span class="{{ $badge }} {{ ClientSetup::TONES['gray'] }}" data-tip="Der Eintrag stimmt, wurde aber nicht von Core angelegt: Ändert sich die Adresse, passt Core ihn nicht an">vorhanden, nicht von Core</span>
                                    @elseif ($r['state'] === 'other')
                                        <span class="{{ $badge }} {{ ClientSetup::TONES['amber'] }}">anderer Eintrag: {{ $r['found'] }}</span>
                                    @else
                                        <span class="{{ $badge }} {{ ClientSetup::TONES['gray'] }}">{{ $r['found'] !== '' ? 'zeigt noch auf '.$r['found'] : 'fehlt' }}</span>
                                    @endif
                                </li>
                            @endforeach
                        </ul>
                        @if ($dns['state'] === 'missing')
                            <x-input.button type="button" size="sm" class="mt-2" wire:click="syncDns" wire:loading.attr="disabled" wire:target="syncDns" data-sync-dns>
                                Jetzt abgleichen
                            </x-input.button>
                        @endif
                        @if ($adoptable)
                            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">Diesen Eintrag hat nicht Core angelegt. Übernimmt Core ihn, zeigt er auf {{ $ipv4 }}@if ($ipv6 !== '') bzw. {{ $ipv6 }}@endif und folgt künftig der Adresse von PK95 Time.</p>
                            <x-input.button type="button" size="sm" class="mt-2" wire:click="adoptDns" wire:loading.attr="disabled" wire:target="adoptDns" data-adopt-dns>
                                Von Core pflegen lassen
                            </x-input.button>
                        @elseif ($dns['state'] === 'conflict')
                            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">Einen vorhandenen Eintrag ändert Core nicht; das geht unter <a href="{{ $dnsLink }}" wire:navigate class="text-cerulean-700 hover:underline dark:text-cerulean-300">PK95 DNS → DNS-Einträge</a>.</p>
                        @endif
                    @endif
                </div>
            @endif
        </x-panel>

        {{-- the Proxmox host that runs PK95 Time keeps its own sources: it is the clock --}}
        <div class="m-3 flex gap-3 rounded-xl border border-amber-300 bg-amber-50 p-4 text-sm text-amber-950 dark:border-amber-800 dark:bg-amber-900/20 dark:text-amber-100" data-proxmox-warning>
            <x-icon name="warn" class="mt-0.5 h-5 w-5 shrink-0" sw="2" />
            <div>
                <div class="font-DINPro-bold">Die eine Ausnahme: der Proxmox-Host, auf dem PK95 Time läuft</div>
                <p class="mt-1">
                    Für alle anderen Geräte ist PK95 Time der Zeitserver. Dieser eine Host aber behält seine eigenen Quellen (PTB oder Pool), denn
                    <strong>er ist die Uhr</strong>: PK95 Time läuft als Container auf ihm und hat keine eigene Uhr. Es nimmt die Uhrzeit des Hosts,
                    prüft sie gegen die PTB und verteilt sie im Netz.
                </p>
                <ol class="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs" data-time-chain>
                    <li class="rounded bg-white/70 px-2 py-0.5 dark:bg-gray-900/40">PTB / NTP-Pool</li><li aria-hidden="true">→</li>
                    <li class="rounded bg-white/70 px-2 py-0.5 font-medium dark:bg-gray-900/40">Proxmox-Host (stellt die Uhr)</li><li aria-hidden="true">→</li>
                    <li class="rounded bg-white/70 px-2 py-0.5 font-medium dark:bg-gray-900/40">PK95 Time (verteilt sie)</li><li aria-hidden="true">→</li>
                    <li class="rounded bg-white/70 px-2 py-0.5 dark:bg-gray-900/40">PCs, VMs, PK95 AD, Router …</li>
                </ol>
                <p class="mt-2">
                    Holte sich der Host seine Zeit bei PK95 Time, bekäme er nur seine eigene Uhrzeit zurück, und niemand würde sie mehr korrigieren.
                    Weitere Proxmox-Hosts, auf denen PK95 Time nicht läuft, dürfen PK95 Time ganz normal nutzen.
                </p>
            </div>
        </div>

        {{-- LXC containers share the host clock: nothing to set up --}}
        <div class="m-3 flex gap-3 rounded-xl border border-cerulean-200 bg-cerulean-50 p-4 text-sm text-cerulean-900 dark:border-cerulean-800 dark:bg-cerulean-900/20 dark:text-cerulean-100" data-lxc-note>
            <x-icon name="info" class="mt-0.5 h-5 w-5 shrink-0" sw="2" />
            <div>
                <div class="font-DINPro-bold">LXC-Container auf Proxmox: nichts einrichten</div>
                <p class="mt-1">
                    Container teilen sich die Uhr mit dem Proxmox-Host und dürfen sie nicht stellen. Sie haben die Zeit des Hosts automatisch.
                    chrony und systemd-timesyncd starten in einem Container deshalb gar nicht
                    (<span class="font-mono">ConditionCapability=CAP_SYS_TIME was not met</span> bzw. <span class="font-mono">ConditionVirtualization=!container</span>) – das ist kein Fehler.
                    Wie genau die Uhr ist, hängt allein am Host; seine Abweichung zeigt die <a href="{{ route('apps.page', [$installedApp, 'overview']) }}" wire:navigate class="font-medium underline">Übersicht</a>.
                </p>
                <p class="mt-1">Einrichten lohnt sich bei Geräten mit eigener Uhr: virtuelle Maschinen, PCs, Server, NAS, Router, Drucker.</p>
            </div>
        </div>

        <div class="grid grid-cols-1 xl:grid-cols-2">
            {{-- Windows --}}
            <x-panel class="m-3" data-setup-os="windows">
                <div class="{{ $card }}">Windows (einzelner Rechner)</div>
                <p class="{{ $intro }}">In einer Eingabeaufforderung als Administrator:</p>
                @include('modules.time.partials.command', ['text' => 'w32tm /config /manualpeerlist:"'.$addr.',0x8" /syncfromflags:manual /reliable:no /update'."\n".'w32tm /resync'])
                @include('modules.time.partials.command', ['text' => 'w32tm /query /status', 'caption' => 'Prüfen (Quelle muss '.$addr.' sein):'])
                <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">Der Dienst „Windows-Zeitgeber“ (w32time) muss laufen; sonst vorher <span class="font-mono">net start w32time</span>.</p>
            </x-panel>

            {{-- Windows domain --}}
            <x-panel class="m-3" data-setup-os="windows-domain">
                <div class="{{ $card }}">Windows in einer Domäne</div>
                <p class="{{ $intro }}">
                    Domänenmitglieder holen ihre Zeit vom Domänencontroller, nicht von einem eigenen Server: An ihnen nichts ändern. Den Domänencontroller
                    mit der Rolle PDC-Emulator auf PK95 Time stellen, die anderen DCs und alle Mitglieder folgen ihm.
                </p>
                @if ($adApp)
                    <p class="mt-2 text-sm text-gray-700 dark:text-gray-200" data-ad-hint>
                        Mit PK95 AD: unter <a href="{{ route('apps.page', [$adApp, 'domain']) }}" wire:navigate class="text-cerulean-700 hover:underline dark:text-cerulean-300">PK95 AD → Domäne → Uhrzeit</a>
                        auf „PK95 Time übernehmen“ klicken (oder <span class="font-mono">{{ $ipv4 }}</span> von Hand eintragen). Der DC gibt die Zeit signiert an die Domänenmitglieder weiter.
                    </p>
                @endif
                @include('modules.time.partials.command', ['text' => 'w32tm /config /manualpeerlist:"'.$addr.',0x8" /syncfromflags:manual /reliable:yes /update'."\n".'w32tm /resync /rediscover', 'caption' => 'Auf einem Windows-PDC-Emulator:'])
                <p class="mt-2 text-sm text-gray-600 dark:text-gray-300">
                    Oder per Gruppenrichtlinie, nur für den PDC-Emulator (etwa mit einem WMI-Filter): „Computerkonfiguration → Administrative Vorlagen → System →
                    Windows-Zeitdienst → Zeitanbieter → Windows-NTP-Client konfigurieren“ mit NtpServer <span class="font-mono">{{ $addr }},0x8</span> und Type NTP.
                </p>
            </x-panel>

            {{-- Linux chrony --}}
            <x-panel class="m-3" data-setup-os="chrony">
                <div class="{{ $card }}">Linux mit chrony</div>
                <p class="{{ $intro }}">Eine eigene Quellen-Datei anlegen, dann die Quellen neu laden:</p>
                @include('modules.time.partials.command', ['text' => 'server '.$addr.' iburst', 'caption' => '/etc/chrony/sources.d/pk95.sources'])
                @include('modules.time.partials.command', ['text' => "chronyc reload sources\nchronyc sources"])
                <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">Soll nur PK95 Time gelten, die <span class="font-mono">pool</span>-Zeilen in <span class="font-mono">/etc/chrony/chrony.conf</span> auskommentieren. Auf Red Hat und Fedora steht die Zeile in <span class="font-mono">/etc/chrony.conf</span>.</p>
            </x-panel>

            {{-- systemd-timesyncd (Debian, Ubuntu, Raspberry Pi OS, Arch …) --}}
            <x-panel class="m-3" data-setup-os="timesyncd">
                <div class="{{ $card }}">Linux mit systemd-timesyncd</div>
                <p class="{{ $intro }}">Der Zeitdienst vieler Debian-, Ubuntu- und Raspberry-Pi-Systeme. Die Einstellung kommt in eine eigene Datei, damit ein Paket-Update sie nicht überschreibt.</p>
                <ol class="mt-3 space-y-3 text-sm text-gray-700 dark:text-gray-200">
                    <li data-step="1">
                        <span class="font-medium">1. Einstellung anlegen</span>
                        @include('modules.time.partials.command', ['text' => "sudo mkdir -p /etc/systemd/timesyncd.conf.d\nprintf '[Time]\\nNTP=".$addr."\\nFallbackNTP=de.pool.ntp.org\\n' | sudo tee /etc/systemd/timesyncd.conf.d/pk95.conf"])
                        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400"><span class="font-mono">FallbackNTP</span> greift nur, wenn PK95 Time nicht erreichbar ist. Soll ausschließlich PK95 Time gelten, die Zeile weglassen.</p>
                    </li>
                    <li data-step="2">
                        <span class="font-medium">2. Einschalten und neu starten</span>
                        @include('modules.time.partials.command', ['text' => "sudo timedatectl set-ntp true\nsudo systemctl restart systemd-timesyncd"])
                    </li>
                    <li data-step="3">
                        <span class="font-medium">3. Prüfen</span>
                        @include('modules.time.partials.command', ['text' => 'timedatectl timesync-status'])
                        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">Bei <span class="font-mono">Server:</span> steht {{ $addr }}, <span class="font-mono">Packet count</span> ist größer als 0. Nach ein, zwei Minuten erscheint der Rechner unter <a href="{{ route('apps.page', [$installedApp, 'clients']) }}" wire:navigate class="font-medium text-cerulean-700 hover:underline dark:text-cerulean-300">Clients</a>.</p>
                    </li>
                </ol>
                <div class="mt-4 border-t border-gray-100 pt-3 dark:border-gray-700" data-timesyncd-help>
                    <div class="text-xs font-medium uppercase tracking-wide text-gray-500 dark:text-gray-400">Wenn es nicht klappt</div>
                    <ul class="mt-1 list-disc space-y-1 pl-5 text-xs text-gray-600 dark:text-gray-300">
                        <li><strong>Kein Paket kommt an:</strong> Das Netz des Rechners muss unter <a href="{{ route('apps.page', [$installedApp, 'settings']) }}" wire:navigate class="font-medium text-cerulean-700 hover:underline dark:text-cerulean-300">Einstellungen</a> erlaubt sein, und keine Firewall darf UDP-Port 123 zu {{ $addr }} sperren.</li>
                        <li><strong>Auf dem Rechner läuft chrony oder ntpd:</strong> Dann ist timesyncd meist aus. Den Server dort eintragen (Abschnitt „Linux mit chrony“).</li>
                        <li><strong>Proxmox-Host:</strong> nicht umstellen, siehe Hinweis oben.</li>
                    </ul>
                </div>
            </x-panel>

            {{-- macOS --}}
            <x-panel class="m-3" data-setup-os="macos">
                <div class="{{ $card }}">macOS</div>
                <p class="{{ $intro }}">Im Terminal (oder Systemeinstellungen → Allgemein → Datum & Uhrzeit → Quelle):</p>
                @include('modules.time.partials.command', ['text' => 'sudo systemsetup -setnetworktimeserver '.$addr."\nsudo systemsetup -setusingnetworktime on"])
            </x-panel>

            {{-- FRITZ!Box --}}
            <x-panel class="m-3" data-setup-os="fritzbox">
                <div class="{{ $card }}">FRITZ!Box</div>
                <p class="{{ $intro }}">
                    Heimnetz → Netzwerk → Netzwerkeinstellungen → Zeitsynchronisation: als Zeitserver <x-copy :value="$ipv4" class="font-mono" /> eintragen
                    (die IPv4-Adresse, die FRITZ!Box kennt interne Namen meist nicht). Optional „FRITZ!Box als Zeitserver im Heimnetz bereitstellen“
                    ausschalten, damit die Geräte PK95 Time direkt fragen.
                </p>
            </x-panel>

            {{-- DHCP option 42 --}}
            <x-panel class="m-3" data-setup-os="dhcp">
                <div class="{{ $card }}">DHCP-Option 42 (NTP-Server)</div>
                <p class="{{ $intro }}">
                    Der DHCP-Server kann die Adresse an alle Geräte verteilen. Option 42 enthält nur IP-Adressen: <x-copy :value="$ipv4" class="font-mono" />.
                    Windows wertet die Option nicht aus, Linux (NetworkManager, systemd-networkd) und viele Geräte schon.
                </p>
                @include('modules.time.partials.command', ['text' => 'dhcp-option=42,'.$ipv4, 'caption' => 'dnsmasq (z. B. Pi-hole):'])
            </x-panel>
        </div>
    @endif
</div>
