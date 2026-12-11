{{--
    UI kit (php artisan pk95:ui-kit): every building block of a PK95 page on one page
    (ui-kit/templates/components.html), rendered from Core's own components. The apps copy the
    markup from here; the demo data is invented (example.com, 192.0.2.0/24).
--}}
<x-ui-kit.page :nav="[['Übersicht', 'home', '/'], ['Einträge', 'list', '/eintraege'], ['Einstellungen', 'cog', '/einstellungen']]">

    {{-- page header: title, a line below, actions on the right --}}
    <x-page-header title="Übersicht" logo="">
        <x-slot:sub>Eine Zeile, die sagt, was diese Seite zeigt.</x-slot:sub>
        <x-input.button type="button" color="gray" data-tip="Daten neu laden" x-on:click="pk95.notice('success', 'Aktualisiert.')">
            <x-icon name="refresh" class="h-4 w-4" />Aktualisieren
        </x-input.button>
        <x-input.button type="button" x-on:click="$dispatch('open-demo-dialog')">
            <x-icon name="plus" class="h-4 w-4" />Hinzufügen
        </x-input.button>
    </x-page-header>

    {{-- figures --}}
    <div class="m-3 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <x-stat-tile href="#" icon="signal" value="12" label="Clients" />
        <x-stat-tile href="#" icon="check" value="3" label="Quellen erreichbar" ton="gruen" />
        <x-stat-tile href="#" icon="warn" value="1" label="Fehler" ton="rot" />
        <x-stat-tile href="#" icon="clock" value="4 ms" label="Abweichung" />
    </div>

    {{-- notices --}}
    <x-callout title="Hinweis" class="m-3">Eine Information zur Seite, mit einem Knopf rechts.
        <x-slot:aktionen><x-input.button type="button" color="gray" size="sm">Ansehen</x-input.button></x-slot:aktionen>
    </x-callout>
    <x-callout title="Achtung" ton="gelb" class="m-3">Etwas braucht Aufmerksamkeit, zum Beispiel eine Quelle, die nicht antwortet.</x-callout>

    {{-- a detail card --}}
    <x-panel class="m-3">
        <div class="font-DINPro-bold text-gray-900 dark:text-gray-100">Details</div>
        <table class="mt-3 w-full text-sm">
            <tbody>
                <x-kv label="Name" value="ntp.example.com" />
                <x-kv label="Adresse" value="192.0.2.10" mono />
                <x-kv label="Status"><x-status-pill status="running" /></x-kv>
                <x-kv label="Zuletzt" value="" />
            </tbody>
        </table>
    </x-panel>

    {{-- switchers and search above a list --}}
    <div class="mx-3 mt-2 flex flex-wrap items-center gap-2">
        <x-segments :options="['24h' => '24 Stunden', '7d' => '7 Tage', '30d' => '30 Tage']" active="24h" action="setRange" label="Zeitraum" />
        <x-segments variant="chips" :options="['all' => 'Alle', 'errors' => 'Nur Fehler']" active="all" action="setFilter" label="Filter" />
    </div>
    <div class="mx-3 mt-2">
        <x-tabs :tabs="['allgemein' => 'Allgemein', 'erweitert' => 'Erweitert']" active="allgemein" />
    </div>

    {{-- a list --}}
    <x-panel class="relative m-3 overflow-x-auto" polster="keins">
        <table class="w-full text-left text-sm text-gray-900 dark:text-gray-100">
            <thead class="border-b border-gray-200 text-xs uppercase tracking-wide text-gray-500 dark:border-gray-700 dark:text-gray-400">
                <tr><th class="px-4 py-3">Name</th><th class="px-4 py-3">Status</th><th class="hidden px-4 py-3 sm:table-cell">Adresse</th><th class="px-4 py-3 text-right"><span class="sr-only">Aktionen</span></th></tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-gray-700">
                @foreach ([['eins.example.com', 'running', '192.0.2.11'], ['zwei.example.com', 'unhealthy', '192.0.2.12'], ['drei.example.com', 'stopped', '192.0.2.13']] as [$name, $status, $address])
                    <tr>
                        <td class="px-4 py-2.5 align-top">{{ $name }}<span class="block text-xs text-gray-500 dark:text-gray-400">Beispiel</span></td>
                        <td class="px-4 py-2.5 align-top"><x-status-pill :status="$status" /></td>
                        <td class="hidden px-4 py-2.5 align-top font-mono sm:table-cell">{{ $address }}</td>
                        <td class="px-4 py-2.5 text-right align-top">
                            <button type="button" data-tip="Löschen" aria-label="Löschen"
                                x-on:click="$store.confirm.ask({ title: '{{ $name }} löschen?', text: 'Der Eintrag wird entfernt.', button: 'Löschen', ok: () => pk95.notice('success', 'Gelöscht.') })"
                                class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-100 hover:text-red-600 dark:text-gray-400 dark:hover:bg-gray-700">
                                <x-icon name="trash" class="h-4 w-4" />
                            </button>
                        </td>
                    </tr>
                @endforeach
            </tbody>
        </table>
    </x-panel>

    <x-emptystate message="Noch keine Einträge vorhanden." />

    {{-- a settings form --}}
    <x-panel class="m-3">
        <form class="grid gap-5 sm:grid-cols-2" x-on:submit.prevent="pk95.notice('success', 'Gespeichert.')">
            <x-field label="Name" for="demo-name" hilfe="So erscheint der Eintrag in der Liste." required>
                <x-input.text id="demo-name" type="text" class="mt-1.5 block w-full" value="ntp.example.com" />
            </x-field>
            <x-field label="Art" for="demo-kind">
                <x-input.select id="demo-kind" class="mt-1.5"><option>NTP</option><option>NTS</option></x-input.select>
            </x-field>
            <x-field label="Adresse" for="demo-address">
                <x-input.text id="demo-address" type="text" class="mt-1.5 block w-full border-red-500" value="192.0.2" aria-invalid="true" />
                <x-slot:unten><x-input.fehler :messages="['Keine gültige IP-Adresse.']" /></x-slot:unten>
            </x-field>
            <x-field label="Notiz" for="demo-note">
                <x-input.textarea id="demo-note" class="mt-1.5 block w-full" rows="2"></x-input.textarea>
            </x-field>
            <div class="sm:col-span-2">
                <x-input.checkbox label="Aktiv" hilfe="Nur aktive Einträge werden abgefragt." checked />
            </div>
            <div class="flex justify-end gap-2 sm:col-span-2">
                <x-input.button type="reset" color="gray">Zurücksetzen</x-input.button>
                <x-input.button>Speichern</x-input.button>
            </div>
        </form>
    </x-panel>

    {{-- a form dialog: the page opens it, x-modal sends "pk95-close" to close it --}}
    <div x-data="{ open: false }" x-on:open-demo-dialog.window="open = true" x-on:pk95-close="open = false"
        x-on:submit.prevent="open = false; pk95.notice('success', 'Hinzugefügt.')">
        <template x-if="open">
            <x-modal title="Eintrag hinzufügen" size="md">
                <x-field label="Name" for="dialog-name" required>
                    <x-input.text id="dialog-name" type="text" class="mt-1.5 block w-full" placeholder="ntp.example.com" />
                </x-field>
            </x-modal>
        </template>
    </div>
</x-ui-kit.page>
