{{--
    UI kit (php artisan pk95:ui-kit): /account of the standalone interface, the passkeys of the
    signed-in user (ui-kit/templates/account.html). The list, adding and removing run in
    pk95Passkeys (ui-kit/src/passkeys.js) against the paths in ui-kit/README.md → Passkeys.
    The section is the one of Core's account page (livewire/profile/passkeys).
--}}
<x-ui-kit.page :nav="[['Übersicht', 'home', '/'], ['Einstellungen', 'cog', '/einstellungen']]">

    <x-page-header title="Passkeys" logo="">
        <x-slot:sub>Melde dich mit Fingerabdruck, Gesicht oder Geräte-PIN an statt mit dem Passwort. Das Passwort bleibt als Ersatz gültig.</x-slot:sub>
    </x-page-header>

    <section class="m-3 rounded-xl border border-gray-200 bg-white p-5 shadow-xs sm:p-6 dark:border-gray-700 dark:bg-gray-800"
        x-data="pk95Passkeys" data-passkeys>
        <ul x-show="liste.length" x-cloak class="mb-4 divide-y divide-gray-100 rounded-lg border border-gray-200 dark:divide-gray-700 dark:border-gray-700">
            <template x-for="p in liste" :key="p.id">
                <li class="flex items-center gap-3 px-4 py-3" data-passkey>
                    <x-icon name="key" class="h-5 w-5 shrink-0 text-gray-400" sw="1.5" />
                    <div class="min-w-0 flex-1">
                        <div class="truncate text-sm font-medium text-gray-900 dark:text-gray-100" x-text="p.name"></div>
                        <div class="text-xs text-gray-500 dark:text-gray-400" x-text="beschreibung(p)"></div>
                    </div>
                    <x-input.button type="button" size="sm" color="gray" x-bind:disabled="busy" x-bind:aria-label="'Passkey ' + p.name + ' entfernen'"
                        x-on:click="entfernen(p)">
                        <x-icon name="trash" class="h-4 w-4" sw="1.5" />
                    </x-input.button>
                </li>
            </template>
        </ul>

        <p x-show="geladen && !liste.length && verfuegbar" x-cloak class="mb-4 text-sm text-gray-500 dark:text-gray-400">Noch kein Passkey angelegt.</p>

        <p x-show="grund" x-cloak class="mb-4 rounded-lg border border-amber-300 bg-amber-50 px-3 py-2 text-sm text-amber-950 dark:border-amber-800 dark:bg-amber-900/20 dark:text-amber-100"
            data-passkey-hint x-text="grund"></p>

        <form x-show="geladen && bereit && !passwortNoetig" x-cloak class="flex flex-wrap items-end gap-3" x-on:submit.prevent="hinzufuegen()">
            <div class="flex min-w-0 flex-1 flex-col sm:max-w-sm">
                <x-input.label for="passkey-name" value="Name" />
                <x-input.text id="passkey-name" type="text" x-model="name" maxlength="60" required placeholder="z. B. MacBook" autocomplete="off" class="mt-1 w-full" />
            </div>
            <x-input.button size="feld" x-bind:disabled="busy">Passkey hinzufügen</x-input.button>
        </form>

        <form x-show="passwortNoetig" x-cloak class="rounded-lg border border-gray-200 p-4 dark:border-gray-700" x-on:submit.prevent="bestaetigen()" data-passkey-confirm>
            <x-input.label for="passkey-password" value="Zur Sicherheit: aktuelles Passwort" />
            <div class="mt-1 flex flex-wrap items-center gap-3">
                <x-input.text id="passkey-password" type="password" x-ref="passwort" x-model="passwort" autocomplete="current-password" class="min-w-40 flex-1 sm:max-w-sm" />
                <x-input.button size="feld" x-bind:disabled="busy">Bestätigen</x-input.button>
                <x-input.button type="button" size="feld" color="gray" x-on:click="abbrechen()">Abbrechen</x-input.button>
            </div>
        </form>

        <p x-show="fehler" x-cloak x-text="fehler" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400" data-passkey-error></p>
    </section>
</x-ui-kit.page>
